from copy import deepcopy
import json
import unittest

from missing_receipt_recovery import charge_fault, uncharged_executor, missing_recovery_snapshot, missing_task_terminal, PROFILE


class MissingReceiptRecoveryTests(unittest.TestCase):
    def setUp(self):
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {"costSpentCents": 4, "tokensSpent": 40}}}
        self.tasks = [{"metadata": {"uid": "task"}, "status": {"phase": "Running"}}]
        self.job = {"metadata": {"uid": "job", "name": "executor", "labels": {
            "tideproject.k8s/role": "executor", "tideproject.k8s/project-uid": "project", "tideproject.k8s/task-uid": "task",
            "tideproject.k8s/estimated-cost": "100"}, "annotations": {PROFILE: json.dumps({"reserveCents": 10, "digest": "original"})}},
            "spec": {}, "status": {"conditions": [{"type": "Complete", "status": "True"}]}}
        self.jobs = [self.job] + [{"metadata": {"uid": str(i), "name": f"planner-{i}", "labels": {"tideproject.k8s/role": "planner"}}} for i in range(4)]
        self.pods = [{"metadata": {"name": "pod", "uid": "pod", "ownerReferences": [{"apiVersion": "batch/v1", "kind": "Job", "name": "executor", "uid": "job", "controller": True}]},
                      "status": {"containerStatuses": [{"name": "subagent", "state": {"terminated": {"exitCode": 0, "message": "real receipt"}}}]}}]

    def boundary(self):
        return uncharged_executor(self.project, self.tasks, self.jobs, self.pods)

    def recovered(self, boundary):
        return missing_recovery_snapshot(boundary, self.project, self.tasks, self.jobs, self.pods)

    def settle(self):
        boundary = self.boundary()
        self.project["status"]["budget"] = {"costSpentCents": 104, "tokensSpent": 40, "unknownCostDispatches": 1}
        self.tasks[0]["status"] = {"phase": "Failed", "executorRolledUpUID": "executor", "loopStatus": {"costCents": 100}}
        self.pods = []
        return boundary

    def test_original_estimate_and_profile_are_saved(self):
        boundary = self.boundary()
        self.assertEqual(boundary["estimateCents"], 100)
        self.assertEqual(boundary["profile"], self.job["metadata"]["annotations"][PROFILE])
        self.job["metadata"]["annotations"][PROFILE] = json.dumps({"reserveCents": 150})
        self.assertEqual(self.boundary()["estimateCents"], 150)

    def test_charge_or_prior_ack_cannot_count_as_uncharged(self):
        self.project["status"]["budget"]["costSpentCents"] = 5
        with self.assertRaises(AssertionError): self.boundary()
        self.project["status"]["budget"]["costSpentCents"] = 4
        self.tasks[0]["status"]["executorRolledUpUID"] = "executor"
        with self.assertRaises(AssertionError): self.boundary()

    def test_missing_or_ambiguous_original_pod_is_rejected_before_removal(self):
        self.pods.append(deepcopy(self.pods[0]))
        with self.assertRaises(AssertionError): self.boundary()
        self.pods = []
        with self.assertRaises(AssertionError): self.boundary()

    def test_recovery_requires_unknown_original_estimate_once(self):
        boundary = self.settle()
        self.assertEqual(self.recovered(boundary)["budget"]["costSpentCents"], 104)
        for field, value in (("costSpentCents", 1104), ("costSpentCents", 204), ("tokensSpent", 70), ("unknownCostDispatches", 0), ("pendingUsage", {"dispatchID": "executor"})):
            original = deepcopy(self.project)
            self.project["status"]["budget"][field] = value
            with self.subTest(field=field, value=value), self.assertRaises(AssertionError): self.recovered(boundary)
            self.project = original

    def test_ttl_and_profile_changes_cannot_pass_recovery(self):
        boundary = self.settle()
        self.job["spec"]["ttlSecondsAfterFinished"] = 3600
        with self.assertRaises(AssertionError): self.recovered(boundary)
        self.job["spec"].clear()
        self.job["metadata"]["annotations"][PROFILE] = "new default"
        with self.assertRaises(AssertionError): self.recovered(boundary)

    def test_unavailable_outcome_cannot_approve_or_dispatch_verifier(self):
        boundary = self.settle()
        self.jobs.append({"metadata": {"uid": "verifier", "labels": {"tideproject.k8s/role": "verifier"}}})
        with self.assertRaises(AssertionError): self.recovered(boundary)
        self.assertFalse(missing_task_terminal([]))
        self.assertFalse(missing_task_terminal([{"status": {"phase": "Running"}}]))
        with self.assertRaises(AssertionError): missing_task_terminal([{"status": {"phase": "Succeeded"}}])

    def test_charge_fault_targets_only_owned_project_status(self):
        policy, binding = charge_fault("owned")
        self.assertEqual(policy["spec"]["matchConstraints"]["resourceRules"][0]["resources"], ["projects/status"])
        self.assertEqual(binding["spec"]["policyName"], policy["metadata"]["name"])
        self.assertIn("<= 4", policy["spec"]["validations"][0]["expression"])


if __name__ == "__main__":
    unittest.main()
