from copy import deepcopy
import json
import unittest

from panel_recovery import panel_configuration, panel_charge_fault, held_panel, panel_boundary, panel_recovery_snapshot, panel_task_terminal, without_pod_list, panel_read_denials, COHORT, SEAT, PROFILE


class PanelRecoveryTests(unittest.TestCase):
    def setUp(self):
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {"costSpentCents": 5, "tokensSpent": 70}}}
        pin = {"sourceUID": "task", "projectUID": "project", "panel": panel_configuration()["task"]["panel"]}
        self.tasks = [{"metadata": {"uid": "task", "annotations": {COHORT: json.dumps(pin)}}, "status": {"phase": "Verifying"}}]
        self.jobs, self.pods = [], []
        for i in range(3):
            name = f"verifier-seat{i}"
            self.jobs.append({"metadata": {"uid": name, "name": name, "labels": {"tideproject.k8s/role": "verifier", SEAT: str(i),
                "tideproject.k8s/task-uid": "task", "tideproject.k8s/project-uid": "project", "tideproject.k8s/estimated-cost": "100"},
                "annotations": {PROFILE: json.dumps({"reserveCents": 10})}},
                "status": {"conditions": [{"type": "Complete", "status": "True"}]}})
            self.pods.append({"metadata": {"uid": f"pod-{i}", "name": f"pod-{i}", "ownerReferences": [
                {"apiVersion": "batch/v1", "kind": "Job", "name": name, "uid": name, "controller": True}]},
                "status": {"containerStatuses": [{"name": "subagent", "state": {"terminated": {"exitCode": 0, "message": json.dumps({
                    "gateDecision": "APPROVED", "usage": {"estimatedCostCents": 1, "inputTokens": 8, "outputTokens": 2}})}}}]}})

    def boundary(self):
        return panel_boundary(self.project, self.tasks, self.jobs, self.pods)

    def recovered(self, boundary):
        return panel_recovery_snapshot(boundary, self.project, self.tasks, self.jobs, self.pods)

    def settle(self):
        boundary = self.boundary()
        self.project["status"]["budget"] = {"costSpentCents": 41, "tokensSpent": 90, "unknownCostDispatches": 1}
        self.tasks[0]["status"] = {"phase": "VerifyHalted", "verifierRolledUpUID": "verifier", "loopStatus": {"costCents": 37, "lastEvaluation": {"decision": "BLOCKED"}},
            "conditions": [{"type": "Failed", "status": "True", "reason": "VerifyBlocked", "message": "completed verifier panel has unavailable outcome receipts"}]}
        self.pods.pop()
        return boundary

    def test_all_original_seats_required_before_faults(self):
        self.assertEqual(self.boundary()["seats"]["2"]["fallbackCents"], 34)
        self.jobs[0]["status"] = {}
        self.assertIsNone(self.boundary())

    def test_checkpoint_and_original_identity_are_required(self):
        self.jobs[0]["metadata"]["labels"]["tideproject.k8s/task-uid"] = "other"
        with self.assertRaises(AssertionError): self.boundary()
        self.jobs[0]["metadata"]["labels"]["tideproject.k8s/task-uid"] = "task"
        pin = json.loads(self.tasks[0]["metadata"]["annotations"][COHORT]); pin["panel"]["k"] = 1
        self.tasks[0]["metadata"]["annotations"][COHORT] = json.dumps(pin)
        with self.assertRaises(AssertionError): self.boundary()

    def test_mixed_receipts_preserve_readable_usage(self):
        boundary = self.settle()
        self.assertEqual(self.recovered(boundary)["sourceCostCents"], 37)
        for cost in (8, 39, 107):
            self.project["status"]["budget"]["costSpentCents"] = cost
            with self.assertRaises(AssertionError): self.recovered(boundary)

    def test_unavailable_outcome_and_new_receipts_cannot_pass(self):
        boundary = self.settle()
        self.tasks[0]["status"]["phase"] = "Succeeded"
        with self.assertRaises(AssertionError): self.recovered(boundary)
        self.tasks[0]["status"]["phase"] = "VerifyHalted"
        self.pods[0]["metadata"]["uid"] = "replacement"
        with self.assertRaises(AssertionError): self.recovered(boundary)

    def test_held_state_rejects_partial_charge_and_ack(self):
        held_panel(self.project, self.tasks)
        self.project["status"]["budget"]["costSpentCents"] = 6
        with self.assertRaises(AssertionError): held_panel(self.project, self.tasks)
        self.project["status"]["budget"]["costSpentCents"] = 5
        self.tasks[0]["status"]["verifierRolledUpUID"] = "verifier"
        with self.assertRaises(AssertionError): held_panel(self.project, self.tasks)

    def test_only_pod_list_permission_is_removed(self):
        rules = [{"apiGroups": [""], "resources": ["pods", "secrets"], "verbs": ["get", "list", "watch"]},
                 {"apiGroups": ["batch"], "resources": ["jobs"], "verbs": ["list", "create"]}]
        original = deepcopy(rules)
        changed = without_pod_list(rules)
        self.assertEqual(rules, original)
        self.assertIn({"apiGroups": [""], "resources": ["pods"], "verbs": ["get", "watch"]}, changed)
        self.assertIn({"apiGroups": [""], "resources": ["secrets"], "verbs": ["get", "list", "watch"]}, changed)
        self.assertIn(original[1], changed)

    def test_api_denial_evidence_requires_panel_read_error(self):
        text = 'list completed panel Pods: pods is forbidden: cannot list resource "pods"'
        self.assertEqual(panel_read_denials(text), 1)
        self.assertEqual(panel_read_denials(json.dumps({"error": text})), 1)
        self.assertEqual(panel_read_denials('cannot list resource "pods"'), 0)
        self.assertEqual(panel_read_denials('list completed panel Pods: no resources'), 0)

    def test_fault_allows_planners_and_executor_but_holds_panel(self):
        policy, binding = panel_charge_fault("owned")
        self.assertIn("<= 5", policy["spec"]["validations"][0]["expression"])
        self.assertEqual(binding["spec"]["policyName"], policy["metadata"]["name"])

    def test_configured_seats_have_required_diversity(self):
        panel = panel_configuration()["task"]["panel"]
        self.assertEqual(len(panel["seats"]), panel["k"])
        self.assertGreater(len({json.dumps(s, sort_keys=True) for s in panel["seats"]}), 1)

    def test_unrelated_halt_cannot_pass_missing_outcome_check(self):
        self.settle()
        self.assertTrue(panel_task_terminal(self.tasks))
        self.tasks[0]["status"]["conditions"][0]["message"] = "different failure"
        with self.assertRaises(AssertionError): panel_task_terminal(self.tasks)
        self.assertFalse(panel_task_terminal([]))


if __name__ == "__main__":
    unittest.main()
