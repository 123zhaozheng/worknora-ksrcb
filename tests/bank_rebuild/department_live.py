"""Synthetic, offline department acceptance against an actual built native Go server.

CLI: python3 tests/bank_rebuild/department_live.py --binary /path/to/weknora
Optional --dist serves a built frontend. Import fixture(binary, dist) for a
browser in the SAME process tree; use account credentials only in memory.
"""
import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import sqlite3
import subprocess
import tempfile
import time
from urllib.error import HTTPError, URLError
from urllib.request import build_opener, ProxyHandler, Request

REPO = Path(__file__).resolve().parents[2]
SCOPE = "/bank/access/department/libraries"


class Live:
    def __init__(self, origin):
        self.origin = origin
        self.users = {}
        self.steps = []
        self.http = build_opener(ProxyHandler({}))

    def call(self, label, method, path, expected=200, role=None, data=None):
        headers = {"Content-Type": "application/json"}
        if role:
            headers["Authorization"] = "Bearer " + self.users[role]["token"]
        req = Request(self.origin + "/api/v1" + path, method=method, headers=headers,
                      data=None if data is None else json.dumps(data).encode())
        try:
            with self.http.open(req, timeout=20) as res:
                status, body = res.status, res.read()
        except HTTPError as res:
            status, body = res.code, res.read()
        self.steps.append({"step": label, "expected_http": expected, "actual_http": status})
        if status != expected:
            err = json.loads(body).get("error", {})
            detail = err.get("message", "") if isinstance(err, dict) else ""
            raise RuntimeError(f"{label}: expected HTTP {expected}, observed {status}: {detail}")
        return json.loads(body)

    def seed(self, db_path):
        directory = {}
        for role, username, dept in (("manager", "qa-manager", "ops"), ("reader", "qa-reader", "ops"),
                                      ("outside", "qa-other", "credit")):
            email = role + "@example.invalid"
            password = "Qa9!" + secrets.token_urlsafe(16)
            self.call("register " + role, "POST", "/auth/register", 201,
                      data=dict(username=username, email=email, password=password))
            login = self.call("login " + role, "POST", "/auth/login",
                              data=dict(email=email, password=password))
            self.users[role] = dict(email=email, password=password, token=login["token"])
            if role == "manager":
                self.tenant = login["active_tenant"]["id"]
            else:
                self.call("activate " + role, "POST", f"/tenants/{self.tenant}/members", 201, "manager",
                          dict(email=email, role="viewer"))
                switch = self.call("select workspace " + role, "POST", "/auth/switch-tenant", 200, role,
                                   dict(tenant_id=self.tenant))
                self.users[role]["token"] = switch["token"]
            with sqlite3.connect(db_path) as con:
                user_id, = con.execute("SELECT id FROM users WHERE email=?", (email,)).fetchone()
            directory[user_id] = dict(active=True, employee_id="test-" + role, department=dept,
                                      clearance="internal", department_admin=role == "manager")
        # Only operator-owned identity/provisioning input is seeded out of band.
        # All KB creation, grants, renaming and revocation use the actual API.
        p = dict(members=directory, libraries={}, department_labels={"ops": "合成运营部", "credit": "合成授信部"})
        with sqlite3.connect(db_path) as con:
            con.execute("INSERT INTO bank_access_policies(tenant_id,revision,policy_json) VALUES (?,1,?)",
                        (self.tenant, json.dumps(p, ensure_ascii=False)))


@contextmanager
def fixture(binary, dist=None):
    binary = Path(binary).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="weknora-dept-") as temp:
        run = Path(temp)
        shutil.copytree(REPO / "config", run / "config")
        (run / "migrations").symlink_to(REPO / "migrations", target_is_directory=True)
        (run / "storage").mkdir()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        conf = run / "config/config.yaml"
        conf.write_text(conf.read_text().replace("port: 8080", f"port: {port}", 1)
                        .replace('host: "0.0.0.0"', 'host: "127.0.0.1"', 1))
        env = {key: val for key, val in os.environ.items()
               if key in ("PATH", "LANG", "TZ", "SYSTEMROOT", "LD_LIBRARY_PATH")}
        env.update(HOME=temp, TMPDIR=temp, SYSTEM_AES_KEY=secrets.token_hex(16), JWT_SECRET=secrets.token_urlsafe(48),
                   DB_DRIVER="sqlite", DB_PATH=str(run / "new.db"), RETRIEVE_DRIVER="sqlite", STREAM_MANAGER_TYPE="memory",
                   STORAGE_TYPE="local", LOCAL_STORAGE_BASE_DIR=str(run / "storage"), STORAGE_ALLOW_LIST="local",
                   AUTO_MIGRATE="true", WEKNORA_BANK_ENABLED="true", WEKNORA_TENANT_ENABLE_RBAC="true",
                   WEKNORA_TENANT_ENABLE_CROSS_TENANT_ACCESS="false", WEKNORA_SANDBOX_MODE="disabled",
                   WEKNORA_AUTH_DEFAULT_TENANT_MODE="create_personal", GIN_MODE="release", LOG_LEVEL="error",
                   DOCREADER_ADDR="127.0.0.1:1", OLLAMA_BASE_URL="http://127.0.0.1:1", REDIS_ADDR="",
                   GOLANG_PROTOBUF_REGISTRATION_CONFLICT="warn", ENABLE_GRAPH_RAG="false", NEO4J_ENABLE="false")
        if dist:
            env["WEKNORA_WEB_DIR"] = str(Path(dist).resolve(strict=True))
        live = Live(f"http://127.0.0.1:{port}")
        with (run / "server.log").open("wb") as log:
            process = subprocess.Popen([binary], cwd=run, env=env, stdout=log, stderr=log)
        try:
            for _ in range(200):
                if process.poll() is not None:
                    raise RuntimeError("native server exited during startup")
                try:
                    with live.http.open(live.origin + "/health", timeout=.5) as r:
                        if r.status == 200:
                            break
                except (URLError, TimeoutError):
                    pass
                time.sleep(.2)
            else:
                raise RuntimeError("native server did not report healthy")
            live.seed(run / "new.db")
            yield live
        finally:
            process.terminate()
            try:
                process.wait(8)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()


def verify(v):
    def c(label, method, path, exp=200, role="manager", data=None):
        return v.call(label, method, path, exp, role, data).get("data")
    assert c("real interactive identity", "GET", "/bank/access/whoami")["department_administrator"] is True
    initial = c("scoped admin directory", "GET", SCOPE)
    assert initial["libraries"] == [] and initial["department"]["name"] == "合成运营部"
    assert [m["employee_id"] for m in initial["members"]] == ["test-reader"]
    c("viewer cannot manage", "GET", SCOPE, 403, "reader")
    new = c("create protected native KB", "POST", SCOPE, data=dict(revision=1, name="合成运营资料"))
    kb = new["kb_id"]
    assert new["revision"] == 2
    assert c("creation not implicit content grant", "GET", "/bank/access/workspaces") == []
    assert not any(row["id"] == kb for row in (c("not visible in ordinary catalog", "GET", "/knowledge-bases") or []))
    path = SCOPE + "/" + kb
    c("reject stale rename", "PATCH", path, 409, data=dict(revision=1, name="旧名"))
    c("rename native KB", "PATCH", path, data=dict(revision=2, name="合成运营制度库"))
    assert c("rename persisted", "GET", SCOPE)["libraries"][0]["name"] == "合成运营制度库"
    c("no self grant", "PUT", path + "/readers", 403, data=dict(revision=3, employee_id="test-manager", enabled=True))
    c("no foreign department grant", "PUT", path + "/readers", 403, data=dict(revision=3, employee_id="test-outside", enabled=True))
    c("assign basic reading", "PUT", path + "/readers", data=dict(revision=3, employee_id="test-reader", enabled=True))
    assert c("assigned membership", "GET", path + "/readers")["employee_ids"] == ["test-reader"]
    rows = c("assigned viewer sees exact KB", "GET", "/bank/access/workspaces", role="reader")
    assert [(r["kb_id"], r["can_read"], r["can_author"], r["can_review"]) for r in rows] == [(kb, True, False, False)]
    assert c("other department no catalog leak", "GET", "/bank/access/workspaces", role="outside") == []
    c("revoke basic reading", "PUT", path + "/readers", data=dict(revision=4, employee_id="test-reader", enabled=False))
    assert c("access disappears without re-login", "GET", "/bank/access/workspaces", role="reader") == []


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--binary", required=True)
    ap.add_argument("--dist")
    args = ap.parse_args()
    with fixture(args.binary, args.dist) as live:
        verify(live)
        print(json.dumps({"result": "passed", "backend": "native Go / real JWT / temporary SQLite",
                          "real_model": False, "checks": live.steps}, ensure_ascii=False, indent=2))
