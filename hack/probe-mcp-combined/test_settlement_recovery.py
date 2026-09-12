from copy import deepcopy
import unittest

from settlement_recovery import acknowledgement_fault, pending_executor, recovered_executor


class SettlementRecoveryTests(unittest.TestCase):
    def setUp(self):
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {
            "costSpentCents": 5, "tokensSpent": 70, "pendingUsage": {"sourceKind": "Task", "sourceName": "task",
                "sourceUID": "task-uid", "dispatchID": "executor", "lane": "executor", "sourceCostCents": 1}}}}
        self.tasks = [{"metadata": {"name": "task", "uid": "task-uid"}, "status": {"phase": "Running"}}]
        self.jobs = [{"metadata": {"name": "executor", "uid": "job-uid", "labels": {
            "tideproject.k8s/role": "executor", "tideproject.k8s/project-uid": "project", "tideproject.k8s/task-uid": "task-uid"}},
            "status": {"conditions": [{"type": "Complete", "status": "True"}]}}]

    def pending(self):
        return pending_executor(self.project, self.tasks, self.jobs)

    def test_actual_pending_identity_and_charge(self):
        result = self.pending()
        self.assertEqual(result["jobUID"], "job-uid")
        self.assertEqual(result["budget"]["costSpentCents"], 5)

    def test_no_pending_or_nonterminal_job_keeps_waiting(self):
        self.jobs[0]["status"] = {}
        self.assertIsNone(self.pending())
        self.project["status"]["budget"].pop("pendingUsage")
        self.assertIsNone(self.pending())

    def test_wrong_pending_identity_is_not_evidence(self):
        for field in ("sourceName", "sourceUID", "dispatchID", "sourceKind", "sourceCostCents"):
            with self.subTest(field=field):
                original = deepcopy(self.project)
                self.project["status"]["budget"]["pendingUsage"][field] = "wrong"
                with self.assertRaises(AssertionError):
                    self.pending()
                self.project = original

    def test_source_cannot_advance_before_ack(self):
        for change in ({"phase": "Succeeded"}, {"executorRolledUpUID": "executor"}):
            self.tasks[0]["status"] = {"phase": "Running", **change}
            with self.assertRaises(AssertionError):
                self.pending()

    def test_unknown_or_duplicate_charge_is_rejected(self):
        for field, value in (("costSpentCents", 6), ("tokensSpent", 80), ("unknownCostDispatches", 1)):
            with self.subTest(field=field):
                original = deepcopy(self.project)
                self.project["status"]["budget"][field] = value
                with self.assertRaises(AssertionError):
                    self.pending()
                self.project = original

    def test_recovery_requires_original_identity_ack_and_exact_total(self):
        boundary = self.pending()
        self.project["status"]["budget"] = {"costSpentCents": 6, "tokensSpent": 80}
        self.tasks[0]["status"] = {"phase": "Succeeded", "executorRolledUpUID": "executor"}
        self.assertTrue(recovered_executor(boundary, self.project, self.tasks, self.jobs))
        for key, value in (("costSpentCents", 7), ("pendingUsage", {"dispatchID": "executor"})):
            original = deepcopy(self.project)
            self.project["status"]["budget"][key] = value
            self.assertFalse(recovered_executor(boundary, self.project, self.tasks, self.jobs))
            self.project = original
        self.jobs[0]["metadata"]["uid"] = "replacement"
        self.assertFalse(recovered_executor(boundary, self.project, self.tasks, self.jobs))

    def test_fault_scope_is_owned_namespace_manager_and_task_status(self):
        policy, binding = acknowledgement_fault("owned")
        rule = policy["spec"]["matchConstraints"]["resourceRules"][0]
        self.assertEqual(rule["resources"], ["tasks/status"])
        self.assertEqual(rule["operations"], ["UPDATE"])
        self.assertIn("system:serviceaccount:owned:manager", policy["spec"]["matchConditions"][0]["expression"])
        self.assertEqual(binding["spec"]["matchResources"]["namespaceSelector"]["matchLabels"], {"kubernetes.io/metadata.name": "owned"})
        self.assertEqual(binding["spec"]["validationActions"], ["Deny"])


if __name__ == "__main__":
    unittest.main()
