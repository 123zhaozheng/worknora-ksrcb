"""Offline release checks. Fake Docker records builds; this is not an image-size or boot test."""
from pathlib import Path
import os
import re
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]


class KnowledgeDistributionTest(unittest.TestCase):
    def test_build_all_builds_three_product_images_and_never_a_sandbox(self):
        with tempfile.TemporaryDirectory() as td:
            docker = Path(td) / "docker"
            docker.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$BUILD_LOG"\n')
            docker.chmod(0o750)
            log = Path(td) / "calls"
            env = {**os.environ, "BUILD_LOG": str(log), "PATH": td + ":" + os.environ["PATH"], "WEKNORA_VERSION": "bank-ci"}
            cmd = ["bash", str(ROOT / "scripts/build_images.sh")]
            subprocess.run(cmd + ["--all"], cwd=ROOT, env=env, check=True, capture_output=True)
            builds = [line for line in log.read_text().splitlines() if line.startswith("build ")]
            self.assertEqual(len(builds), 3)
            tags = {re.search(r"(?:^| )-t (\S+)", line).group(1) for line in builds}
            self.assertEqual(tags, {"worknora-ksrcb-app:knowledge-bank-ci", "worknora-ksrcb-ui:bank-ci",
                                    "wechatopenai/weknora-docreader:bank-ci"})
            before = log.read_text()
            self.assertNotEqual(subprocess.run(cmd + ["--sandbox"], env=env, capture_output=True).returncode, 0)
            self.assertEqual(before, log.read_text())

    def test_no_sandbox_service_download_or_publish_path(self):
        for file in ("docker-compose.yml", "docker-compose.dev.yml"):
            source = (ROOT / file).read_text()
            self.assertNotRegex(source, r"(?m)^  sandbox:")
            self.assertRegex(source, r"(?m)^  docreader:")
        for file in ("scripts/start_all.sh", ".github/workflows/docker-image.yml"):
            self.assertNotIn("weknora-sandbox", (ROOT / file).read_text())
        for path in ("docker/Dockerfile.sandbox", "docker/desktop", "docs/poc/docker-sandbox",
                     "frontend/src/views/integrations/ClawSkillLanding.vue"):
            self.assertFalse((ROOT / path).exists(), path)

    def test_knowledge_runtime_only_copies_operational_scripts(self):
        source = (ROOT / "docker/Dockerfile.app").read_text()
        runtime = source.split(" AS knowledge\n")[1]
        self.assertNotIn(" AS full", source)
        self.assertNotIn(" AS browserskill", source)
        self.assertNotIn("grant_docker_sock", (ROOT / "scripts/docker-entrypoint.sh").read_text())
        self.assertNotRegex(runtime, r"COPY [^\n]*/app/scripts\s")
        ops = {name for line in runtime.splitlines() if line.startswith("COPY ")
               for name in re.findall(r"/app/scripts/(\S+)", line)}
        self.assertEqual(ops, {"docker-entrypoint.sh", "migrate.sh"})
        self.assertIn("COPY --from=builder /app/migrations", runtime)
        self.assertIn("COPY --from=builder /app/config", runtime)
        self.assertIn("ffmpeg qpdf", runtime)
