from copy import deepcopy
import unittest

from receipt_recovery import manager_uid, receipt_snapshot


class ReceiptRecoveryTests(unittest.TestCase):
    def setUp(self):
        self.jobs, self.pods = [], []
        for i, role in enumerate(["planner"] * 4 + ["executor", "verifier"]):
            name, uid = f"job-{i}", f"uid-{i}"
            self.jobs.append({"metadata": {"name": name, "uid": uid, "labels": {"tideproject.k8s/role": role}},
                "spec": {}, "status": {"completionTime": "2026-09-12T00:00:00Z", "conditions": [{"type": "Complete", "status": "True"}]}})
            self.pods.append({"metadata": {"uid": f"pod-{i}", "ownerReferences": [
                {"apiVersion": "batch/v1", "kind": "Job", "name": name, "uid": uid, "controller": True}]},
                "status": {"containerStatuses": [{"name": "subagent", "state": {"terminated": {"exitCode": 0, "message": '{"exitCode":0,"usage":{}}'}}}]}})
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {"costSpentCents": 6, "tokensSpent": 80}}}

    def snapshot(self):
        return receipt_snapshot(self.jobs, self.pods, self.project)

    def test_snapshot_is_order_independent_and_binds_receipt_bytes(self):
        before = self.snapshot()
        self.jobs.reverse()
        self.pods.reverse()
        self.assertEqual(before, self.snapshot())
        self.pods[0]["status"]["containerStatuses"][0]["state"]["terminated"]["message"] += " "
        self.assertNotEqual(before, self.snapshot())

    def test_missing_duplicate_and_replaced_pods_are_detected(self):
        before = self.snapshot()
        self.pods[0]["metadata"]["uid"] = "replacement"
        self.assertNotEqual(before, self.snapshot())
        self.pods.append(deepcopy(self.pods[0]))
        with self.assertRaisesRegex(AssertionError, "duplicate"):
            self.snapshot()
        self.pods = self.pods[1:-1]
        with self.assertRaisesRegex(AssertionError, "missing"):
            self.snapshot()

    def test_expiry_and_changed_accounting_fail(self):
        self.jobs[0]["spec"]["ttlSecondsAfterFinished"] = 600
        with self.assertRaisesRegex(AssertionError, "expiry"):
            self.snapshot()
        self.jobs[0]["spec"].clear()
        for field, value in [("costSpentCents", 7), ("tokensSpent", 81), ("pendingUsage", {"dispatchID": "pending"}), ("unknownCostDispatches", 1)]:
            with self.subTest(field=field):
                original = deepcopy(self.project)
                self.project["status"]["budget"][field] = value
                with self.assertRaises(AssertionError):
                    self.snapshot()
                self.project = original

    def test_missing_job_or_owner_mismatch_fail(self):
        self.pods[0]["metadata"]["ownerReferences"][0]["name"] = "wrong"
        with self.assertRaisesRegex(AssertionError, "owner"):
            self.snapshot()
        self.jobs.pop()
        with self.assertRaisesRegex(AssertionError, "six"):
            self.snapshot()

    def test_manager_must_be_unique_and_ready(self):
        pod = {"metadata": {"uid": "manager-1", "labels": {"app": "manager"}},
               "status": {"conditions": [{"type": "Ready", "status": "True"}]}}
        self.assertEqual(manager_uid([pod]), "manager-1")
        for pods in ([], [pod, pod], [{**pod, "status": {}}]):
            with self.assertRaises(AssertionError):
                manager_uid(pods)


if __name__ == "__main__":
    unittest.main()
