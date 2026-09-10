"""Offline acceptance-runner regressions. No cluster, credentials or model calls."""
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
LOADER = ROOT / "hack/scripts/load-images-if-needed.sh"
RUNNER = ROOT / "hack/scripts/acceptance-v1.sh"


class AcceptanceTools(unittest.TestCase):
    def test_inventory_matches_release_components_and_build_files(self):
        result = subprocess.run(["bash", str(LOADER), "offline", "test", "--list"], check=True, capture_output=True, text=True)
        inventory = {}
        for line in result.stdout.splitlines():
            image, dockerfile = line.split()
            inventory[image.rsplit("/", 1)[1].removesuffix(":test")] = dockerfile
            self.assertTrue((ROOT / dockerfile).is_file())
        release = (ROOT / ".github/workflows/release.yaml").read_text()
        matrix = dict(re.findall(r"- component: (\S+)\s+dockerfile: (\S+)", release))
        self.assertEqual(inventory, matrix)

    def test_local_mode_builds_and_loads_all_images_from_any_directory(self):
        with tempfile.TemporaryDirectory() as directory:
            temporary = Path(directory)
            log = temporary / "calls"
            for name in ("docker", "kind"):
                executable = temporary / name
                executable.write_text('#!/bin/sh\nprintf "%s\\n" "$0 $*" >> "$TIDE_TEST_CALLS"\n')
                executable.chmod(0o755)
            env = {**os.environ, "PATH": str(temporary) + os.pathsep + os.environ["PATH"], "TIDE_IMAGE_SOURCE": "local", "TIDE_TEST_CALLS": str(log)}
            subprocess.run(["bash", str(LOADER), "tide-test-only", "fixture"], cwd=directory, env=env, check=True, capture_output=True)
            calls = log.read_text().splitlines()
            self.assertEqual(sum("docker build " in line for line in calls), 9)
            self.assertEqual(sum("kind load docker-image " in line for line in calls), 9)
            self.assertFalse(any("manifest inspect" in line for line in calls))
            for line in calls:
                if "docker build " in line:
                    self.assertIn(f"-f {ROOT}/", line)
                else:
                    self.assertIn("--name tide-test-only", line)

    def test_offline_check_and_invalid_mode_never_access_cluster(self):
        env = {**os.environ, "ACCEPTANCE_SAMPLE": "small"}
        result = subprocess.run(["bash", str(RUNNER), "--check"], env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        version = re.search(r'^appVersion:\s*["\']?([^"\'\s]+)', (ROOT / "charts/tide/Chart.yaml").read_text(), re.M)[1]
        self.assertIn(f"tag={version}", result.stdout)
        result = subprocess.run(["bash", str(RUNNER), "--check"], env={**env, "ACCEPTANCE_SAMPLE": "typo"}, capture_output=True, text=True)
        self.assertEqual(result.returncode, 2)
        self.assertIn("small or large", result.stderr)


if __name__ == "__main__":
    unittest.main()
