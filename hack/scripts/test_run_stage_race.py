"""Offline checks for the retained Go event stream summaries."""

import json
from pathlib import Path
import tempfile
import unittest

if __package__:
    from .run_stage_race import summarize
else:
    from run_stage_race import summarize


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


if __name__ == "__main__":
    unittest.main()
