#!/usr/bin/env python3
"""Actual Chromium ordinary-library smoke; requires a disposable local build."""
import argparse
import datetime as dt
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import sys

import probe

DIGEST = re.compile(r"[0-9a-f]{64}")
ASSET = re.compile(r"/assets/[A-Za-z0-9_.-]+\.js")
VIEW = {"width": 1440, "height": 900}
BROWSER_IDS = ("BANK-BASE-07", "BANK-BASE-08", "BANK-BASE-09")
LIMIT = 16 * 1024 * 1024


def read_local(port, path):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request("GET", path)
        with conn.getresponse() as res:
            if res.status != 200:
                raise probe.ProbeError("Static asset did not return HTTP 200")
            data = res.read(LIMIT + 1)
            if len(data) > LIMIT:
                raise probe.ProbeError("Static asset exceeds evidence bound")
            return data
    finally:
        conn.close()


def hashed(data):
    return hashlib.sha256(data).hexdigest()


def load_browser_fixture(path, api_fixture):
    obj = probe.read_private_json(path)
    keys = {
        "kind", "commit", "origin", "email", "password", "kb_name", "doc_name",
        "index_sha256", "main_asset", "main_sha256"
    }
    if not isinstance(obj, dict) or obj.keys() != keys or not all(isinstance(v, str) and v and len(v) < 256 for v in obj.values()):
        raise probe.ProbeError("Invalid browser fixture schema")
    if obj["kind"] != "synthetic-local-bank-browser-v1" or obj["commit"] != api_fixture["commit"] or obj["origin"] != api_fixture["origin"]:
        raise probe.ProbeError("Browser/API fixture pins differ")
    # Use a reserved domain or local-only example.com for upstream validation.
    # No email is sent: this is only the native loopback login form.
    if not re.fullmatch(r"[A-Za-z0-9._+-]+@(?:[A-Za-z0-9.-]+\.invalid|example\.com)", obj["email"]):
        raise probe.ProbeError("Expected a synthetic sign-in identity")
    if not obj["kb_name"].startswith("BANK-REBUILD-") or not obj["doc_name"].startswith("BANK-REBUILD-"):
        raise probe.ProbeError("Synthetic library and document names require the acceptance marker")
    if not ASSET.fullmatch(obj["main_asset"]) or not all(DIGEST.fullmatch(obj[k]) for k in ("index_sha256", "main_sha256")):
        raise probe.ProbeError("Invalid frontend digest or asset path")
    return obj


def run(api, data, chromium, chromium_digest, output):
    from playwright.sync_api import Error, sync_playwright

    def receipt(case, result, reason, version=None, png=None):
        row = {
            "id": case, "build": api["commit"], "result": result, "detail": reason,
            "evidence": "chromium", "role": "ordinary-viewer", "utc": dt.datetime.now(dt.timezone.utc).isoformat(),
            "platform": sys.platform, "browser": version, "viewport": VIEW,
            "browser_sha256": chromium_digest, "frontend_main_sha256": data["main_sha256"],
        }
        if png is not None:
            name = case + ".png"
            png_digest = hashed(png)
            if png_digest in seen:
                raise probe.ProbeError("Duplicate browser screenshot")
            with (output / name).open("xb") as f:
                f.write(png)
            seen.add(png_digest)
            row["png"] = {"file": name, "sha256": png_digest}
        print(json.dumps(row, sort_keys=True), flush=True)

    def dismiss(page):
        skip = page.locator('.guide[aria-modal="true"] .guide__skip')
        if skip.is_visible():
            skip.click()
            page.locator('.guide[aria-modal="true"]').wait_for(state="hidden")

    output.mkdir(mode=0o700)
    seen, version, cursor = set(), None, 0
    stage, failure_png = "Product readiness and identity verification", None
    try:
        if probe.run(api, emit=lambda _: None):
            raise probe.ProbeError("Native fixture preflight failed")
        index = read_local(api["port"], "/login")
        if hashed(index) != data["index_sha256"] or data["main_asset"].encode() not in index or hashed(read_local(api["port"], data["main_asset"])) != data["main_sha256"]:
            raise probe.ProbeError("Served index or main frontend digest differs")
        with sync_playwright() as p:
            browser = p.chromium.launch(executable_path=str(chromium), args=["--disable-background-networking", "--disable-component-update", "--no-first-run"])
            page, authenticated = None, False
            try:
                version = browser.version
                if not re.fullmatch(r"[0-9]+(?:\.[0-9]+){3}", version):
                    raise probe.ProbeError("Actual Chromium version unavailable")
                context = browser.new_context(viewport=VIEW, service_workers="block", accept_downloads=False)
                origin = api["origin"]
                context.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())
                ws_origin = origin.replace("http://", "ws://", 1) + "/"
                context.route_web_socket("**/*", lambda r: r.connect_to_server() if r.url.startswith(ws_origin) else r.close())
                page = context.new_page()
                page.set_default_timeout(12000)
                catalog = origin + "/platform/knowledge-bases"
                stage = "Normal login did not confirm the active Viewer role"
                page.goto(origin + "/login", wait_until="domcontentloaded")
                page.locator('input[autocomplete="email"]').fill(data["email"])
                page.locator('input[autocomplete="current-password"]').fill(data["password"])
                with page.expect_response(lambda r: r.url == origin + "/api/v1/auth/login" and r.request.method == "POST") as login:
                    page.locator('button[type="submit"].submit-button').click()
                if login.value.status != 200 or probe.active_role(login.value.json(), "active_tenant") != "viewer":
                    raise probe.ProbeError("Native sign-in did not confirm the active Viewer role")
                authenticated = True
                stage = "Ordinary catalogue did not show its expected native card"
                page.wait_for_url(origin + "/platform/**")
                page.goto(catalog, wait_until="domcontentloaded")
                card = page.get_by_role("link").filter(has_text=data["kb_name"])
                card.wait_for(state="visible")
                dismiss(page)
                receipt(BROWSER_IDS[cursor], "pass", "Actual sign-in and visible ordinary catalogue card", version, page.screenshot(animations="disabled"))
                cursor += 1
                stage = "Click did not navigate to the expected ordinary library"
                card.click()
                page.wait_for_url(catalog + "/" + api["kb_id"])
                stage = "Ordinary library did not display the expected fixture document"
                doc = page.locator('[data-select-id="' + api["doc_id"] + '"]').get_by_text(data["doc_name"], exact=True)
                doc.wait_for(state="visible")
                dismiss(page)
                receipt(BROWSER_IDS[cursor], "pass", "Clicked ordinary catalogue card; seeded native document listed", version, page.screenshot(animations="disabled"))
                cursor += 1
                stage = "Click did not open the expected native document drawer"
                doc.click()
                page.locator(".doc-drawer-header-title").filter(has_text=data["doc_name"]).wait_for(state="visible")
                dismiss(page)
                receipt(BROWSER_IDS[cursor], "pass", "Opened native ordinary document drawer from the visible result", version, page.screenshot(animations="disabled"))
                cursor += 1
                context.close()
            except (Error, ValueError, OSError):
                # No sign-in or credential forms in evidence. A nonpassing
                # post-login result still merits its own actual screenshot.
                if authenticated and page is not None:
                    try:
                        if page.url.startswith(origin + "/platform/") and not page.locator('input[type="password"]:visible').count():
                            candidate = page.screenshot(animations="disabled", timeout=3000)
                            if hashed(candidate) not in seen:
                                failure_png = candidate
                    except Error:
                        pass
                raise
            finally:
                browser.close()
    except (OSError, http.client.HTTPException, ValueError, Error):
        for i in range(cursor, len(BROWSER_IDS)):
            kind = "blocked" if version is None or i > cursor else "fail"
            reason = "Prerequisite or preceding assertion not satisfied" if kind == "blocked" else stage
            receipt(BROWSER_IDS[i], kind, reason, version, failure_png if kind == "fail" else None)
        return 1
    return 0


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--fixture", required=True, type=Path)
    ap.add_argument("--browser-fixture", required=True, type=Path)
    ap.add_argument("--commit", required=True)
    ap.add_argument("--chromium", required=True, type=Path)
    ap.add_argument("--chromium-sha256", required=True)
    ap.add_argument("--output", required=True, type=Path, help="new run directory, outside the checkout")
    args = ap.parse_args()
    try:
        os.umask(0o077)
        target = args.output.resolve()
        checkout = Path(__file__).resolve().parents[2]
        if target.is_relative_to(checkout):
            raise probe.ProbeError("Evidence path must be outside the checkout")
        api = probe.load_fixture(args.fixture, args.commit)
        data = load_browser_fixture(args.browser_fixture, api)
        chromium = args.chromium.resolve(strict=True)
        if not DIGEST.fullmatch(args.chromium_sha256) or not chromium.is_file() or not os.access(chromium, os.X_OK):
            raise probe.ProbeError("Use a verified Chromium executable with its digest")
        with chromium.open("rb") as f:
            if hashlib.file_digest(f, "sha256").hexdigest() != args.chromium_sha256:
                raise probe.ProbeError("Chromium digest differs")
        return run(api, data, chromium, args.chromium_sha256, target)
    except (OSError, ImportError, ValueError):
        print("Invalid private fixture, trusted Chromium or evidence directory; no browser result.", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
