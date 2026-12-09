"""Validate the Chromium runner's synthetic-only fixture checks; no browser evidence."""
import json
from pathlib import Path
import tempfile
import unittest

import browser
import probe


class BrowserFixtureTests(unittest.TestCase):
    def test_reject_wrong_fixture_pins_names_domain_and_asset_path(self):
        release = {"commit": probe.BASELINE, "origin": "http://127.0.0.1:17855"}
        example = {
            "kind": "synthetic-local-bank-browser-v1",
            **release,
            "email": "ordinary-viewer@example.invalid", "password": "test-stub-not-secret",
            "kb_name": "BANK-REBUILD-Ordinary", "doc_name": "BANK-REBUILD-Memo.txt",
            "main_asset": "/assets/index-abcd1234.js", "index_sha256": "1" * 64, "main_sha256": "2" * 64,
        }
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "private.json"
            path.touch(mode=0o600)
            path.write_text(json.dumps(example))
            self.assertEqual(browser.load_browser_fixture(path, release), example)
            cases = {
                "commit": "0" * 40, "origin": "http://127.0.0.1:17856", "email": "real@not-a-reserved-domain.test",
                "kb_name": "unmarked", "doc_name": "unmarked.txt", "main_asset": "/assets/../index.js",
                "main_sha256": "bad",
            }
            for key, bad in cases.items():
                with self.subTest(key=key):
                    path.write_text(json.dumps(dict(example, **{key: bad})))
                    with self.assertRaises(probe.ProbeError):
                        browser.load_browser_fixture(path, release)
