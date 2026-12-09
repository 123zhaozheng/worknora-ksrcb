"""Check synthetic input bytes only; not product or browser acceptance."""
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from stage2_fixtures import MAX_RAW_BYTES, SCOPE_LITERAL, generate, scope_documents, uploads


class Stage2FixturesTest(unittest.TestCase):
    def test_byte_boundary_covers_raw_bytes_not_character_count(self):
        items = {x.name: x for x in uploads()}
        at, over = items["controlled-max.txt"], items["controlled-oversize.txt"]
        self.assertEqual((len(at.data), len(over.data)), (MAX_RAW_BYTES, MAX_RAW_BYTES + 1))
        self.assertLess(len(over.data.decode()), len(over.data))
        self.assertEqual(at.expect, "private_draft")
        self.assertEqual(over.expect, "reject_size")

    def test_bom_crlf_and_encoding_boundary(self):
        txt = next(x for x in uploads() if x.name == "controlled-utf8.TXT")
        self.assertTrue(txt.data.startswith(b"\xef\xbb\xbf"))
        self.assertIn(b"\r\n", txt.data)
        actual = txt.data.decode("utf-8-sig").replace("\r\n", "\n").strip()
        self.assertEqual(actual, txt.canonical)
        malformed = next(x for x in uploads() if x.expect == "reject_encoding")
        with self.assertRaises(UnicodeDecodeError):
            malformed.data.decode("utf-8")

    def test_scope_fixtures_prevent_accidental_title_matches(self):
        contract = scope_documents()
        docs = contract["libraries"]
        self.assertEqual(len({x["alias"] for x in docs}), len(docs))
        self.assertTrue(all(SCOPE_LITERAL in x["body"] and SCOPE_LITERAL not in x["title"] for x in docs))
        self.assertEqual(contract["expect_selected_a_b"], ["ordinary-a", "ordinary-b"])
        self.assertEqual(contract["expect_selected_a_with_foreign_or_unknown"], [])

    def test_generator_has_exclusive_scratch_and_reproducible_hashes(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp) / "fixtures"
            meta = json.loads(generate(root).read_text())
            self.assertTrue(meta["synthetic_only"])
            self.assertEqual(len(meta["uploads"]), 9)
            for f in meta["uploads"]:
                data = (root / f["name"]).read_bytes()
                self.assertEqual(f["raw_bytes"], len(data))
                self.assertEqual(f["sha256"], hashlib.sha256(data).hexdigest())
            with self.assertRaises(FileExistsError):
                generate(root)


if __name__ == "__main__":
    unittest.main()
