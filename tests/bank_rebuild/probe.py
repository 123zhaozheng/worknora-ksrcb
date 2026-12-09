#!/usr/bin/env python3
"""Read-only HTTP smoke for an operator-provisioned, synthetic local WeKnora."""
import argparse
import datetime
import http.client
import json
import os
from pathlib import Path
import re
import stat
import sys

BASELINE = "71c32af9273482e0dad013d0e3bea2f4d719516c"
MATRIX = Path(__file__).with_name("matrix.json")
SHA = re.compile(r"[0-9a-f]{40}")
UUID = re.compile(r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}")
JWT = re.compile(r"[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+){2}")
ORIGIN = re.compile(r"http://127\.0\.0\.1:([1-9][0-9]{3,4})")
CAP = 512 * 1024
EXECUTABLE = tuple(f"BANK-BASE-{i:02}" for i in range(1, 7))
FIXTURE_KEYS = {"kind", "origin", "commit", "edition", "viewer_token", "kb_id", "doc_id"}


class ProbeError(ValueError):
    """Only fixed, public messages belong in this exception."""


def validate_matrix(matrix):
    if not isinstance(matrix, dict) or matrix.get("schema") != 1 or matrix.get("baseline") != {"tag": "v0.9.1", "commit": BASELINE} or not isinstance(matrix.get("cases"), list):
        raise ProbeError("Invalid matrix schema or baseline")
    ids, executable = set(), []
    for row in matrix["cases"]:
        keys = {"id", "scope", "entry", "role", "support", "expect"}
        if not isinstance(row, dict) or row.keys() != keys or not all(isinstance(v, str) and v.strip() for v in row.values()):
            raise ProbeError("Invalid matrix row")
        case = row["id"]
        if not re.fullmatch(r"BANK-[A-Z]+-[0-9]{2}", case) or case in ids:
            raise ProbeError("Duplicate or malformed matrix case ID")
        ids.add(case)
        if row["scope"] not in {"ordinary", "controlled"} or row["entry"] not in {"native-api", "chromium"} or row["support"] not in {"executable", "planned"}:
            raise ProbeError("Unknown scope, entry, or support value")
        if row["support"] == "executable":
            if (row["scope"], row["entry"]) != ("ordinary", "native-api"):
                raise ProbeError("Unexpected executable case classification")
            executable.append(case)
    if tuple(executable) != EXECUTABLE:
        raise ProbeError("Matrix and HTTP runner cases differ")
    return len(ids)


def read_private_json(path):
    # O_NONBLOCK prevents waiting on untrusted path types; O_NOFOLLOW protects
    # the final path component. The supplying directory is operator-owned.
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as handle:
        meta = os.fstat(handle.fileno())
        if not stat.S_ISREG(meta.st_mode) or meta.st_uid != os.getuid() or meta.st_mode & 0o077:
            raise ProbeError("Fixture must be an owner-only regular file")
        raw = handle.read(8193)
    if len(raw) > 8192:
        raise ProbeError("Fixture size exceeds limit")
    return json.loads(raw)


def load_fixture(path, commit):
    if not SHA.fullmatch(commit):
        raise ProbeError("Expected a full lower-case git commit")
    obj = read_private_json(path)
    if not isinstance(obj, dict) or obj.keys() != FIXTURE_KEYS or not all(isinstance(v, str) for v in obj.values()):
        raise ProbeError("Invalid fixture schema")
    if obj["kind"] != "synthetic-local-bank-rebuild-v1" or obj["commit"] != commit:
        raise ProbeError("Synthetic fixture marker or pinned commit differs")
    match = ORIGIN.fullmatch(obj["origin"])
    if not match or not 1024 <= int(match[1]) <= 65535:
        raise ProbeError("Only an explicit IPv4 loopback origin and unprivileged port are allowed")
    if obj["edition"] not in {"lite", "standard"}:
        raise ProbeError("Unknown intended product edition")
    if not UUID.fullmatch(obj["kb_id"]) or not UUID.fullmatch(obj["doc_id"]) or not JWT.fullmatch(obj["viewer_token"]):
        raise ProbeError("Invalid fixture resource or session format")
    obj["port"] = int(match[1])
    return obj


def request(port, path, token=None):
    # No proxies, redirects, response prints, uploads or changes.
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        headers = {"Accept": "application/json", "User-Agent": "weknora-bank-rebuild-smoke"}
        if token:
            headers["Authorization"] = "Bearer " + token
        conn.request("GET", path, headers=headers)
        with conn.getresponse() as response:
            result = (response.status, None)
            if response.status != 200:
                return result
            if response.headers.get("Content-Type", "").partition(";")[0].strip().lower() != "application/json":
                raise ProbeError("Expected a native JSON response")
            raw = response.read(CAP + 1)
            if len(raw) > CAP:
                raise ProbeError("Native response exceeds fixture bound")
            obj = json.loads(raw)
            if not isinstance(obj, dict):
                raise ProbeError("Expected a native JSON object")
            return (response.status, obj)
    finally:
        conn.close()


def active_role(identity, tenant_key):
    """Read authoritative native membership for the selected tenant, not JWTs."""
    if not isinstance(identity, dict) or identity.get("success") is not True:
        return None
    tenant, members = identity.get(tenant_key), identity.get("memberships")
    if not isinstance(tenant, dict) or not tenant.get("id") or not isinstance(members, list):
        return None
    matches = [m.get("role") for m in members if isinstance(m, dict) and m.get("tenant_id") == tenant["id"]]
    return matches[0] if len(matches) == 1 else None


def run(fixture, send=request, emit=print):
    port, token, kb, doc = (fixture[k] for k in ("port", "viewer_token", "kb_id", "doc_id"))
    kb_path = "/api/v1/knowledge-bases"
    detail = kb_path + "/" + kb

    def reported_build(x):
        d = x.get("data")
        return isinstance(d, dict) and x.get("code") == 0 and d.get("commit_id") == fixture["commit"] and d.get("edition") == fixture["edition"] and d.get("db_migration_failed") is False and bool(re.fullmatch(r"[1-9][0-9]*", str(d.get("db_version", "")))) and "sqlite" in str(d.get("keyword_index_engine", "")).lower() and "sqlite" in str(d.get("vector_store_engine", "")).lower()

    def listing(x, expected):
        d = x.get("data")
        return x.get("success") is True and isinstance(d, list) and any(isinstance(r, dict) and r.get("id") == expected for r in d)

    def detail_matches(x):
        d = x.get("data")
        return x.get("success") is True and isinstance(d, dict) and d.get("id") == kb

    steps = (
        ("/health", "/health", None, 200, lambda x: x.get("status") == "ok"),
        ("/api/v1/system/info", "/api/v1/system/info", token, 200, reported_build),
        (kb_path, kb_path, None, 401, lambda x: True),
        (kb_path, kb_path, token, 200, lambda x: listing(x, kb)),
        ("/api/v1/knowledge-bases/:id", detail, token, 200, detail_matches),
        ("/api/v1/knowledge-bases/:id/knowledge", detail + "/knowledge?page=1&page_size=50", token, 200, lambda x: listing(x, doc)),
    )
    ready, failed = True, False
    for i, (template, path, session, expected, check) in enumerate(steps):
        row = {
            "id": EXECUTABLE[i], "build": fixture["commit"], "evidence": "native-api",
            "role": "ordinary-viewer" if session else "anonymous", "method": "GET",
            "route": template, "utc": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        }
        if not ready:
            row.update(result="blocked", detail="Health or exact build gate failed")
        else:
            try:
                status, obj = send(port, path, session)
                row["http_status"] = status
                passed = status == expected and (expected != 200 or isinstance(obj, dict) and check(obj))
                if passed and i == 1:
                    role_status, whoami = send(port, "/api/v1/auth/me", token)
                    profile = (whoami or {}).get("data")
                    identity = dict(profile, success=whoami.get("success")) if isinstance(profile, dict) else None
                    row["identity_http_status"] = role_status
                    passed = role_status == 200 and active_role(identity, "tenant") == "viewer"
                row.update(result="pass" if passed else "fail", detail="Matched expected response" if passed else "Unexpected HTTP result or native assertion mismatch")
            except (OSError, http.client.HTTPException, ValueError, UnicodeError):
                row.update(result="fail", detail="Local connection or native JSON response invalid; inspect private fixture or server receipt")
            if row["result"] == "fail":
                failed = True
                if i < 2:
                    ready = False
        emit(json.dumps(row, sort_keys=True))
    return 1 if failed else 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group(required=True)
    modes.add_argument("--lint", action="store_true", help="validate matrix only; not native evidence")
    modes.add_argument("--fixture", type=Path, help="owner-only synthetic fixture path, external to Git")
    parser.add_argument("--commit", help="full expected runtime commit for fixture mode")
    args = parser.parse_args()
    try:
        count = validate_matrix(json.loads(MATRIX.read_text(encoding="utf-8")))
        if args.lint:
            if args.commit:
                parser.error("--commit belongs to --fixture mode")
            print(f"Matrix OK: {count} cases, {len(EXECUTABLE)} native-api definitions; no product tests run.")
            return 0
        if not args.commit:
            parser.error("--fixture requires --commit")
        fixture = load_fixture(args.fixture, args.commit)
        return run(fixture)
    except (OSError, ValueError, UnicodeError):
        print("Matrix or private fixture is invalid; no product assertions were executed.", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
