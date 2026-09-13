import json
import pathlib
import tempfile
import unittest

from workload_compare import collect, compare, emit


def run_fixture(memory, cost=6, calls=5):
    rows = [{"response": {"choices": [{"message": {"tool_calls": [
        {"function": {"name": "memory_search" if memory and i == 0 else "alpha_read"}}]}}]}}
        for i in range(calls)]
    metrics = collect([{"passed": True}], {"status": {"budget": {"costSpentCents": cost, "tokensSpent": cost * 10}}},
                      [{"status": {"phase": "Succeeded"}}], rows, 100.0, memory)
    return metrics


class CollectTests(unittest.TestCase):
    def test_metrics_capture_verification_cost_and_recall_activity(self):
        metrics = run_fixture(memory=True)
        self.assertTrue(metrics["independentlyVerifiedCompletion"])
        self.assertEqual((metrics["costCents"], metrics["inferenceCalls"], metrics["recallSearches"]), (6, 5, 1))
        self.assertIsNone(metrics["retrievalPrecision"])

    def test_failed_record_or_task_is_unverified(self):
        metrics = collect([{"passed": False}], {"status": {"budget": {}}},
                          [{"status": {"phase": "Succeeded"}}], [], 1.0, False)
        self.assertFalse(metrics["independentlyVerifiedCompletion"])


class CompareTests(unittest.TestCase):
    def test_paired_report_carries_deltas_and_stays_blocked(self):
        report = compare(run_fixture(False, cost=6), run_fixture(True, cost=7, calls=7))
        self.assertEqual(report["gate_decision"], "BLOCKED")
        self.assertEqual(report["costCents"]["delta"], 1)
        self.assertEqual(report["inferenceCalls"]["delta"], 2)
        self.assertIn("retrievalPrecision", report["liveOnly"])

    def test_ordering_and_verification_enforced(self):
        with self.assertRaises(AssertionError):
            compare(run_fixture(True), run_fixture(False))
        bad = run_fixture(False)
        bad["independentlyVerifiedCompletion"] = False
        with self.assertRaises(AssertionError):
            compare(bad, run_fixture(True))


class EmitTests(unittest.TestCase):
    """Emission is the production path CollectTests never touches.

    CollectTests calls collect() on hand-built dicts, so it says nothing about
    whether a lap actually writes workload-metrics.json, nor what happens when
    an input is missing. That mattered because the inline form buried every
    input problem in a bare `except: pass`: a lap that silently emitted no
    metrics was indistinguishable from one that did. For M3 the metrics are the
    deliverable, so a lost record has to be loud.
    """

    def _evidence(self, with_rows=True):
        tmp = pathlib.Path(tempfile.mkdtemp())
        if with_rows:
            (tmp / "inference-requests.jsonl").write_text(json.dumps(
                {"response": {"choices": [{"message": {"tool_calls": [
                    {"function": {"name": "memory_search"}}]}}]}}) + "\n")
        (tmp / "tasks.json").write_text(json.dumps([{"status": {"phase": "Succeeded"}}]))
        return tmp

    def test_emit_writes_metrics_from_captured_evidence(self):
        evidence = self._evidence()
        metrics = emit(evidence, [{"passed": True}],
                       {"status": {"budget": {"costSpentCents": 9, "tokensSpent": 90}}},
                       12.5, True)
        self.assertIsNotNone(metrics, "a lap with captured evidence must emit metrics")
        written = json.loads((evidence / "workload-metrics.json").read_text())
        self.assertEqual(written["costCents"], 9)
        self.assertEqual(written["recallSearches"], 1)
        self.assertTrue(written["independentlyVerifiedCompletion"])

    def test_missing_capture_warns_instead_of_passing_silently(self):
        evidence = self._evidence(with_rows=False)
        warnings = []
        metrics = emit(evidence, [{"passed": True}], {}, 1.0, False, warn=warnings.append)
        self.assertIsNone(metrics)
        self.assertFalse((evidence / "workload-metrics.json").exists())
        self.assertTrue(warnings, "a lost metrics record must never be silent — for M3 it is the deliverable")
        self.assertIn("inference-requests.jsonl", warnings[0])


if __name__ == "__main__":
    unittest.main()
