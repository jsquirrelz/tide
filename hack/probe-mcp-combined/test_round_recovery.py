import json
import unittest

from round_recovery import (landed_fault, reduce_ack_fault, round_tasks, held_round, tournament_boundary,
                            tournament_landed_once, tournament_settled_snapshot, filter_boundary,
                            filter_acknowledged_once, filter_settled_snapshot, COHORT, SEAT, GROUP,
                            LANDED_POLICY, ACK_POLICY, REGEN_POLICY, REGEN_DECISION, regen_seed_fault,
                            regen_decision, held_regen, regen_tasks_complete, regen_settled_snapshot)
from missing_receipt_recovery import PROFILE


def receipt_pod(job, index, cents=1, tokens_in=8, tokens_out=2):
    message = json.dumps({"gateDecision": "APPROVED", "usage": {"estimatedCostCents": cents, "inputTokens": tokens_in, "outputTokens": tokens_out}})
    return {"metadata": {"uid": "pod-" + job, "name": "pod-" + job, "ownerReferences": [
        {"apiVersion": "batch/v1", "kind": "Job", "name": job, "uid": job, "controller": True}]},
        "status": {"containerStatuses": [{"name": "subagent", "state": {"terminated": {"exitCode": 0, "message": message}}}]}}


def evaluator_job(name, candidate_uid, seat=None):
    labels = {"tideproject.k8s/role": "verifier", "tideproject.k8s/filter-verifier": "true",
              "tideproject.k8s/task-uid": candidate_uid, "tideproject.k8s/project-uid": "project",
              GROUP: "round", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "100"}
    if seat is not None:
        labels[SEAT] = str(seat)
    return {"metadata": {"uid": name, "name": name, "labels": labels,
                         "annotations": {PROFILE: json.dumps({"reserveCents": 10})}},
            "status": {"conditions": [{"type": "Complete", "status": "True"}]}}


class TournamentRecoveryTests(unittest.TestCase):
    def setUp(self):
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {"costSpentCents": 8, "tokensSpent": 80}}}
        cohort = {"sourceUID": "reduce", "projectUID": "project", "attempt": 0, "rung": "plan",
                  "seats": [{"lens": "a"}, {"lens": "b"}, {"lens": "c"}], "reduce": {"strategy": "quorum", "minSuccess": 2},
                  "candidates": [{"name": "round-s0", "uid": "cand0", "phase": "Succeeded"},
                                 {"name": "round-s1", "uid": "cand1", "phase": "Succeeded"}]}
        self.reduce = {"metadata": {"name": "round", "uid": "reduce", "labels": {GROUP: "round", "tideproject.k8s/tidepool-role": "reduce"},
                                    "annotations": {COHORT: json.dumps(cohort)}},
                       "spec": {"tidepool": {"n": 2}}, "status": {"phase": "Verifying", "attempt": 0}}
        self.tasks = [self.reduce]
        self.jobs, self.pods = [], []
        for name, uid in (("round-s0", "cand0"), ("round-s1", "cand1")):
            self.tasks.append({"metadata": {"name": name, "uid": uid,
                                            "labels": {GROUP: "round", "tideproject.k8s/tidepool-role": "sibling"}},
                               "spec": {}, "status": {"phase": "Succeeded"}})
            for i in range(3):
                job = "tide-tourn-panel-%s-s%d" % (uid, i)
                self.jobs.append(evaluator_job(job, uid, i))
                self.pods.append(receipt_pod(job, i))

    def boundary(self):
        found = tournament_boundary(self.project, self.tasks, self.jobs, self.pods)
        if found is not None:
            found["heldBudget"] = {"costSpentCents": 8, "tokensSpent": 80}
        return found

    def settle(self):
        boundary = self.boundary()
        self.pods = [p for p in self.pods if p["metadata"]["uid"] != "pod-tide-tourn-panel-cand1-s2"]
        self.tasks.append({"metadata": {"name": "round-merge", "uid": "merge0", "labels": {}},
                           "spec": {}, "status": {"phase": "Succeeded"}})
        self.reduce["status"].update(tournamentPanelLandedUID="reduce-0", tidepoolWinnerSettledUID="reduce-0",
            reduceRolledUpUID="tide-reduce-reduce-0", tidepoolWinnerCarriedUID="merge0",
            persistedPanelDecisions=[{"candidateName": "round-s0", "verdict": "APPROVED"},
                                     {"candidateName": "round-s1", "verdict": "BLOCKED"}],
            persistedPanelUsage={"estimatedCostCents": 105, "inputTokens": 40, "outputTokens": 10, "costUnknown": True})
        self.project["status"]["budget"] = {"costSpentCents": 113, "tokensSpent": 130, "unknownCostDispatches": 1}
        return boundary

    def snapshot(self, boundary):
        return tournament_settled_snapshot(boundary, "round-s1/2", self.project, self.tasks, self.jobs, self.pods)

    def test_fault_expressions_guard_the_reduce_markers(self):
        landed_policy, landed_binding = landed_fault("owned")
        ack_policy, ack_binding = reduce_ack_fault("owned")
        self.assertIn("tournamentPanelLandedUID", landed_policy["spec"]["validations"][0]["expression"])
        self.assertIn("reduceRolledUpUID", ack_policy["spec"]["validations"][0]["expression"])
        self.assertEqual(landed_binding["spec"]["policyName"], LANDED_POLICY)
        self.assertEqual(ack_binding["spec"]["policyName"], ACK_POLICY)

    def test_boundary_requires_all_six_complete_seats(self):
        self.assertEqual(self.boundary()["seats"]["round-s1/2"]["fallbackCents"], 100)
        self.jobs[5]["status"] = {}
        self.assertIsNone(self.boundary())
        self.jobs[5] = evaluator_job("tide-tourn-panel-other-s2", "cand1", 2)
        with self.assertRaises(AssertionError): self.boundary()

    def test_boundary_requires_pinned_cohort_and_identity(self):
        self.jobs[0]["metadata"]["labels"]["tideproject.k8s/task-uid"] = "other"
        with self.assertRaises(AssertionError): self.boundary()
        self.jobs[0]["metadata"]["labels"]["tideproject.k8s/task-uid"] = "cand0"
        pin = json.loads(self.reduce["metadata"]["annotations"][COHORT]); pin["reduce"]["minSuccess"] = 1
        self.reduce["metadata"]["annotations"][COHORT] = json.dumps(pin)
        with self.assertRaises(AssertionError): self.boundary()

    def test_held_round_rejects_advanced_or_charged_state(self):
        held = {"costSpentCents": 8, "tokensSpent": 80}
        held_round(self.project, self.tasks, held, tournament=True)
        self.project["status"]["budget"]["costSpentCents"] = 9
        with self.assertRaises(AssertionError): held_round(self.project, self.tasks, held, tournament=True)
        self.project["status"]["budget"]["costSpentCents"] = 8
        self.reduce["status"]["tournamentPanelLandedUID"] = "reduce-0"
        with self.assertRaises(AssertionError): held_round(self.project, self.tasks, held, tournament=True)

    def test_landed_once_requires_exact_usage_math(self):
        self.assertFalse(tournament_landed_once(self.boundary(), "round-s1/2", self.project, self.tasks))
        boundary = self.settle()
        self.assertTrue(tournament_landed_once(boundary, "round-s1/2", self.project, self.tasks))
        for cents in (112, 114, 218):
            self.project["status"]["budget"]["costSpentCents"] = cents
            with self.assertRaises(AssertionError): tournament_landed_once(boundary, "round-s1/2", self.project, self.tasks)

    def test_landed_once_waits_out_the_pending_clear(self):
        boundary = self.settle()
        self.project["status"]["budget"]["pendingUsage"] = {"lane": "reduce"}
        self.assertFalse(tournament_landed_once(boundary, "round-s1/2", self.project, self.tasks))
        self.project["status"]["budget"]["pendingUsage"] = None
        self.assertTrue(tournament_landed_once(boundary, "round-s1/2", self.project, self.tasks))

    def test_settled_snapshot_blocks_approved_missing_candidate(self):
        boundary = self.settle()
        self.assertEqual(self.snapshot(boundary)["winner"], "round-s0")
        self.reduce["status"]["persistedPanelDecisions"][1]["verdict"] = "APPROVED"
        with self.assertRaises(AssertionError): self.snapshot(boundary)
        self.reduce["status"]["persistedPanelDecisions"][1]["verdict"] = "BLOCKED"
        self.reduce["status"]["tidepoolWinnerCarriedUID"] = "cand0"
        with self.assertRaises(AssertionError): self.snapshot(boundary)

    def test_settled_snapshot_requires_carried_merge_output(self):
        boundary = self.settle()
        self.assertEqual(self.snapshot(boundary)["carried"], "merge0")
        merge = self.tasks[-1]
        merge["status"]["phase"] = "Failed"
        with self.assertRaises(AssertionError): self.snapshot(boundary)
        merge["status"]["phase"] = "Succeeded"
        self.tasks.pop()
        with self.assertRaises(AssertionError): self.snapshot(boundary)

    def test_settled_snapshot_rejects_replaced_receipts(self):
        boundary = self.settle()
        self.pods[0]["metadata"]["uid"] = "replacement"
        with self.assertRaises(AssertionError): self.snapshot(boundary)
        self.pods[0]["metadata"]["uid"] = "pod-tide-tourn-panel-cand0-s0"
        self.pods.append(receipt_pod("tide-tourn-panel-cand1-s2", 2))
        with self.assertRaises(AssertionError): self.snapshot(boundary)


class FilterRecoveryTests(unittest.TestCase):
    def setUp(self):
        pending = {"sourceKind": "Task", "sourceName": "round", "sourceUID": "reduce",
                   "dispatchID": "tide-reduce-reduce-0", "lane": "reduce", "sourceCostCents": 2}
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {"costSpentCents": 10, "tokensSpent": 100, "pendingUsage": pending}}}
        self.reduce = {"metadata": {"name": "round", "uid": "reduce", "labels": {GROUP: "round", "tideproject.k8s/tidepool-role": "reduce"},
                                    "annotations": {}},
                       "spec": {"tidepool": {"n": 2}}, "status": {"phase": "Verifying", "attempt": 0}}
        self.tasks = [self.reduce]
        self.jobs, self.pods = [], []
        for name, uid in (("round-s0", "cand0"), ("round-s1", "cand1")):
            self.tasks.append({"metadata": {"name": name, "uid": uid,
                                            "labels": {GROUP: "round", "tideproject.k8s/tidepool-role": "sibling"}},
                               "spec": {}, "status": {"phase": "Succeeded"}})
            job = "tide-verifier-filter-%s-1" % uid
            self.jobs.append(evaluator_job(job, uid))
            self.pods.append(receipt_pod(job, 0))

    def boundary(self):
        return filter_boundary(self.project, self.tasks, self.jobs, self.pods)

    def settle(self):
        boundary = self.boundary()
        self.reduce["status"].update(reduceRolledUpUID="tide-reduce-reduce-0", tidepoolWinnerSettledUID="reduce-0",
                                     tidepoolWinnerCarriedUID="cand0")
        self.project["status"]["budget"] = {"costSpentCents": 10, "tokensSpent": 100}
        return boundary

    def test_held_boundary_requires_reduce_pending_record(self):
        self.assertEqual(self.boundary()["heldBudget"]["pendingUsage"]["lane"], "reduce")
        self.project["status"]["budget"]["pendingUsage"] = None
        self.assertIsNone(self.boundary())
        self.project["status"]["budget"]["pendingUsage"] = {"lane": "executor"}
        with self.assertRaises(AssertionError): self.boundary()

    def test_acknowledged_once_rejects_recharge_and_waits_out_pending(self):
        boundary = self.settle()
        self.assertTrue(filter_acknowledged_once(boundary, self.project, self.tasks))
        self.project["status"]["budget"]["costSpentCents"] = 12
        with self.assertRaises(AssertionError): filter_acknowledged_once(boundary, self.project, self.tasks)
        self.project["status"]["budget"] = {"costSpentCents": 10, "tokensSpent": 100, "pendingUsage": {"lane": "reduce"}}
        self.assertFalse(filter_acknowledged_once(boundary, self.project, self.tasks))

    def test_settled_snapshot_preserves_winner_and_receipts(self):
        boundary = self.settle()
        snapshot = filter_settled_snapshot(boundary, self.project, self.tasks, self.jobs, self.pods)
        self.assertEqual(snapshot["winner"], "cand0")
        self.project["status"]["budget"]["unknownCostDispatches"] = 1
        with self.assertRaises(AssertionError):
            filter_settled_snapshot(boundary, self.project, self.tasks, self.jobs, self.pods)

    def test_settled_snapshot_rejects_foreign_winner_and_lost_receipt(self):
        boundary = self.settle()
        self.reduce["status"]["tidepoolWinnerCarriedUID"] = "foreign"
        with self.assertRaises(AssertionError):
            filter_settled_snapshot(boundary, self.project, self.tasks, self.jobs, self.pods)
        self.reduce["status"]["tidepoolWinnerCarriedUID"] = "cand0"
        self.pods.pop()
        with self.assertRaises(AssertionError):
            filter_settled_snapshot(boundary, self.project, self.tasks, self.jobs, self.pods)


if __name__ == "__main__":
    unittest.main()


class RegenRecoveryTests(unittest.TestCase):
    def setUp(self):
        self.plan = {"status": {"loopStatus": {"iteration": 1}}}
        decision = {"settleKey": "reduce-0", "kind": "regenerate", "round": "round-regen1", "iteration": 1, "rung": "plan"}
        self.reduce = {"metadata": {"name": "round", "uid": "reduce",
                                    "annotations": {REGEN_DECISION: json.dumps(decision)}},
                       "spec": {"tidepool": {"n": 2}},
                       "status": {"phase": "Verifying", "tidepoolWinnerSettledUID": "reduce-0"}}
        self.tasks = [self.reduce]
        self.project = {"metadata": {"uid": "project"}, "status": {"budget": {"costSpentCents": 7, "tokensSpent": 70}}}

    def held(self, budget=None):
        return held_regen(self.plan, self.reduce, self.tasks, budget, self.project)

    def test_seed_fault_denies_only_regen_task_creates(self):
        policy, binding = regen_seed_fault("owned")
        rule = policy["spec"]["matchConstraints"]["resourceRules"][0]
        self.assertEqual(rule["operations"], ["CREATE"])
        self.assertEqual(rule["resources"], ["tasks"])
        self.assertIn("'-regen'", policy["spec"]["validations"][0]["expression"])
        self.assertEqual(binding["spec"]["policyName"], REGEN_POLICY)

    def test_held_requires_recorded_decision_and_single_iteration(self):
        self.assertTrue(self.held())
        self.plan["status"]["loopStatus"]["iteration"] = 2
        with self.assertRaises(AssertionError): self.held()
        self.plan["status"]["loopStatus"]["iteration"] = 1
        self.tasks.append({"metadata": {"name": "round-regen1"}})
        with self.assertRaises(AssertionError): self.held()
        self.tasks.pop()
        self.reduce["metadata"]["annotations"] = {}
        self.assertFalse(self.held())

    def test_held_rejects_budget_drift_and_terminal_reduce(self):
        self.assertTrue(self.held({"costSpentCents": 7, "tokensSpent": 70}))
        with self.assertRaises(AssertionError):
            self.held({"costSpentCents": 6, "tokensSpent": 70})
        self.reduce["status"]["phase"] = "Failed"
        with self.assertRaises(AssertionError): self.held()

    def test_terminal_predicate_tolerates_only_the_parked_reduce(self):
        parked = {"metadata": {"name": "round"}, "status": {"phase": "Pending", "conditions": [
            {"type": "Reconciling", "reason": "AwaitingDispatch", "message": "re-generation round \"round-regen1\" triggered"}]}}
        rest = [{"metadata": {"name": "round-regen1"}, "status": {"phase": "Succeeded"}},
                {"metadata": {"name": "combined-task"}, "status": {"phase": "Succeeded"}}]
        self.assertTrue(regen_tasks_complete([parked] + rest, "round"))
        parked["status"]["conditions"] = []
        self.assertFalse(regen_tasks_complete([parked] + rest, "round"))
        parked["status"] = {"phase": "Succeeded"}
        with self.assertRaises(AssertionError):
            regen_tasks_complete([parked] + rest, "round")
        with self.assertRaises(AssertionError):
            regen_tasks_complete(rest, "round")

    def test_settled_snapshot_requires_completed_round_and_original_decision(self):
        decision = regen_decision(self.reduce)
        state = {"reduceName": "round", "decision": decision}
        self.reduce["status"]["phase"] = "Pending"
        round_task = {"metadata": {"name": "round-regen1", "uid": "regen"},
                      "status": {"phase": "Succeeded", "reduceRolledUpUID": "tide-reduce-regen-0",
                                 "tidepoolWinnerSettledUID": "regen-0", "tidepoolWinnerCarriedUID": "rc0"}}
        candidates = [{"metadata": {"name": "round-regen1-s%d" % i, "uid": "rc%d" % i,
                                    "labels": {GROUP: "round-regen1", "tideproject.k8s/tidepool-role": "sibling"}}} for i in range(2)]
        jobs = [evaluator_job("eval-%d" % i, "any") for i in range(4)]
        tasks = [self.reduce, round_task] + candidates
        snapshot = regen_settled_snapshot(state, self.project, tasks, jobs, [])
        self.assertEqual(snapshot["winner"], "rc0")
        round_task["status"]["tidepoolWinnerCarriedUID"] = "foreign"
        with self.assertRaises(AssertionError):
            regen_settled_snapshot(state, self.project, tasks, jobs, [])
        round_task["status"]["tidepoolWinnerCarriedUID"] = "rc0"
        self.reduce["metadata"]["annotations"] = {}
        with self.assertRaises(AssertionError):
            regen_settled_snapshot(state, self.project, tasks, jobs, [])
