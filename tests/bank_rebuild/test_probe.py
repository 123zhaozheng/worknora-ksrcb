"""Probe contract tests with stand-ins only; no native acceptance is implied."""
import json
from pathlib import Path
import tempfile
import unittest

import probe


KB = "aaaaaaaa-0000-4000-8000-000000000001"
DOC = "aaaaaaaa-0000-4000-8000-000000000002"
FIXTURE = {
    "kind": "synthetic-local-bank-rebuild-v1", "origin": "http://127.0.0.1:17855",
    "commit": probe.BASELINE, "edition": "lite",
    "viewer_token": "stub.fixture.invalid", "kb_id": KB, "doc_id": DOC,
}


class ProbeTests(unittest.TestCase):
    def test_matrix_is_complete_and_rejects_duplicate(self):
        data = json.loads(probe.MATRIX.read_text())
        self.assertEqual(probe.validate_matrix(data), len(data["cases"]))
        data["cases"].append(data["cases"][0].copy())
        with self.assertRaises(probe.ProbeError):
            probe.validate_matrix(data)

    def test_fixture_validates_local_origin_exact_commit_and_permissions(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "fixture.json"
            path.touch(mode=0o600)
            path.write_text(json.dumps(FIXTURE))
            self.assertEqual(probe.load_fixture(path, probe.BASELINE)["port"], 17855)
            with self.assertRaises(probe.ProbeError):
                probe.load_fixture(path, "0" * 40)
            path.chmod(0o644)
            with self.assertRaises(probe.ProbeError):
                probe.load_fixture(path, probe.BASELINE)
            path.chmod(0o600)
            alias = path.with_name("alias.json")
            alias.symlink_to(path)
            with self.assertRaises(OSError):
                probe.load_fixture(alias, probe.BASELINE)
            for origin in (
                "http://localhost:17855", "http://127.0.0.1:80",
                "http://127.0.0.1:17855/example", "https://127.0.0.1:17855",
                "http://127.0.0.1:17855@192.0.2.1", "http://192.0.2.1:17855",
                "http://127.0.0.1:65536",
            ):
                with self.subTest(origin=origin):
                    path.write_text(json.dumps(dict(FIXTURE, origin=origin)))
                    with self.assertRaises(probe.ProbeError):
                        probe.load_fixture(path, probe.BASELINE)

    def test_exact_build_gate_blocks_catalogue_calls(self):
        responses = iter(((200, {"status": "ok"}), (200, {"code": 0, "data": {"commit_id": "0" * 40}})))
        out = []
        self.assertEqual(probe.run(dict(FIXTURE, port=17855), lambda *_: next(responses), out.append), 1)
        self.assertEqual([json.loads(s)["result"] for s in out], ["pass", "fail", "blocked", "blocked", "blocked", "blocked"])

    def test_native_active_role_is_not_another_tenants_membership(self):
        identity = {"success": True, "tenant": {"id": 10}, "memberships": [{"tenant_id": 30, "role": "viewer"}, {"tenant_id": 10, "role": "owner"}]}
        self.assertEqual(probe.active_role(identity, "tenant"), "owner")
        identity["memberships"].pop()
        self.assertIsNone(probe.active_role(identity, "tenant"))

    def test_approved_expectations_generate_sanitized_rows(self):
        responses = iter((
            (200, {"status": "ok"}),
            (200, {"code": 0, "data": {
                "commit_id": probe.BASELINE, "edition": "lite", "db_version": "52",
                "db_migration_failed": False, "keyword_index_engine": "sqlite", "vector_store_engine": "sqlite",
            }}),
            (200, {"success": True, "data": {"tenant": {"id": 10}, "memberships": [{"tenant_id": 10, "role": "viewer"}]}}),
            (401, None),
            (200, {"success": True, "data": [{"id": KB}]}),
            (200, {"success": True, "data": {"id": KB}}),
            (200, {"success": True, "data": [{"id": DOC}]}),
        ))
        out, authorization = [], []

        def send(port, path, token):
            self.assertEqual(port, 17855)
            authorization.append(token)
            return next(responses)

        self.assertEqual(probe.run(dict(FIXTURE, port=17855), send, out.append), 0)
        self.assertEqual([json.loads(s)["result"] for s in out], ["pass"] * 6)
        self.assertEqual([bool(t) for t in authorization], [False, True, True, False, True, True, True])
        for secret_or_id in (FIXTURE["viewer_token"], KB, DOC):
            self.assertNotIn(secret_or_id, "".join(out))
