import unittest

from workload_compare import collect, compare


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


if __name__ == "__main__":
    unittest.main()
