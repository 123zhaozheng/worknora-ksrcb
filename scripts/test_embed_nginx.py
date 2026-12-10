"""Bank distribution: never serve a retired embedded chat via the general SPA fallback."""
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]

class BankDistribution(unittest.TestCase):
    def test_embedded_pages_are_not_shipped(self):
        for name in ["embed.html", "src/embed-main.ts", "public/weknora-widget.js"]:
            self.assertFalse((ROOT / "frontend" / name).exists(), name)
        vite = (ROOT / "frontend/vite.config.ts").read_text()
        self.assertNotIn("embed.html", vite)
        nginx = (ROOT / "frontend/nginx.conf").read_text()
        for modifier, path in [("^~", "/embed/"), ("=", "/embed.html"), ("=", "/weknora-widget.js")]:
            self.assertRegex(nginx, rf"location {re.escape(modifier)} {re.escape(path)}\s*\{{\s*return 404;")
        self.assertNotIn("auth_request /_embed-frame-policy", nginx)
        self.assertIn("X-Frame-Options", nginx)

if __name__ == "__main__":
    unittest.main()
