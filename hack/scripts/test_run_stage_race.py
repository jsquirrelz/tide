"""Offline checks for the retained Go event stream summaries."""

import json
from pathlib import Path
import tempfile
import unittest

if __package__:
    from .run_stage_race import STAGE_IMAGE, stage_command, summarize
else:
    from run_stage_race import STAGE_IMAGE, stage_command, summarize

ROOT = Path(__file__).resolve().parents[2]


class RaceSummary(unittest.TestCase):
    def summary(self, events, code=0, suffix=""):
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "stage.jsonl"
            stderr = Path(directory) / "stage.stderr"
            stderr.write_text("")
            log.write_text("".join(json.dumps(e) + "\n" for e in events) + suffix)
            return summarize(log, stderr, code)

    def test_reports_assertion_after_controller_runtime_stack(self):
        case = "TestStageOutcome/expired"
        ok, details = self.summary([
            {"Action": "output", "Test": case, "Output": "> runtime/debug/stack.go:26 +0x68"},
            {"Action": "output", "Test": "TestOther", "Output": "other_test.go:3: progress"},
            {"Action": "output", "Test": case, "Output": "    outcome_test.go:107: insufficient grace"},
            {"Action": "fail", "Test": case},
            {"Action": "fail", "Test": "TestStageOutcome"},
        ], 1)
        self.assertFalse(ok)
        self.assertIn(f"first error: {case} outcome_test.go:107: insufficient grace", details)
        self.assertIn("failures=1", details)

    def test_requires_completed_package_and_runnable_test(self):
        passed = {"Action": "pass", "Test": "TestStage"}
        skipped = {"Action": "skip", "Test": "TestOptional"}
        complete = {"Action": "pass"}
        for events, status in [([passed], "INCOMPLETE"), ([skipped, complete], "ALL SKIPPED"),
                               ([complete], "NO TESTS")]:
            ok, details = self.summary(events)
            self.assertFalse(ok)
            self.assertTrue(details.startswith(status), details)
        ok, details = self.summary([passed, skipped, complete])
        self.assertTrue(ok)
        self.assertIn("TestOptional", details)

    def test_distinguishes_both_watchdogs_and_truncated_log(self):
        ok, details = self.summary([{"Action": "output", "Output": "panic: test timed out after 20m"}], 1)
        self.assertFalse(ok)
        self.assertIn("TIMEOUT (Go test)", details)
        ok, details = self.summary([], 124, '{"Time":')
        self.assertFalse(ok)
        self.assertIn("TIMEOUT (1500s watchdog)", details)
        self.assertIn("invalid Go test event on line 1", details)


class StageContainer(unittest.TestCase):
    def test_image_is_the_shipping_go_builder(self):
        builder = next(line for line in (ROOT / "Dockerfile").read_text().splitlines()
                       if line.startswith("FROM") and " AS builder" in line)
        self.assertIn(STAGE_IMAGE, builder)
        self.assertRegex(STAGE_IMAGE, r"@sha256:[0-9a-f]{64}$")

    def test_runs_the_same_suite_offline_against_a_read_only_tree(self):
        flags = ["-race", "-count=1", "-v", "-json", "-timeout=20m"]
        command = stage_command("/usr/bin/timeout", flags, Path("/repo"), "/mod", "stage-race-x")
        joined = " ".join(command)
        self.assertEqual(command[:3], ["docker", "run", "--rm"])
        for part in ["--name stage-race-x", "--platform linux/amd64", "--network none",
                     "-v /repo:/src:ro", "-v /mod:/mod:ro", "GOMAXPROCS=4", "GOFLAGS=-p=2 -mod=readonly",
                     "GOPROXY=off", "GOTOOLCHAIN=local", STAGE_IMAGE]:
            self.assertIn(part, joined)
        self.assertEqual(command[-10:], ["timeout", "1500s", "go", "test", *flags, "./internal/stage/..."])
        self.assertNotIn("/usr/bin/timeout", command)

    def test_host_mode_keeps_the_local_command(self):
        flags = ["-race"]
        command = stage_command("/usr/bin/timeout", flags, Path("/repo"), "/mod", "x", host=True)
        self.assertEqual(command, ["/usr/bin/timeout", "1500s", "go", "test", "-race", "./internal/stage/..."])


if __name__ == "__main__":
    unittest.main()
