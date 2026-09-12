import unittest

from negative_matrix import (JOB_DENIAL, battery_captures, battery_ledger, held_retry_ready,
                             job_create_fault, restart_snapshot, retry_ledger_settled,
                             verifier_jobs_ungranted)


def grant(name, spent=0):
    return {"metadata": {"name": name}, "status": {"spent": spent}}


def job(role, name="job", env=None, annotations=None):
    container = {"name": "runtime"}
    if env:
        container["env"] = env
    return {"metadata": {"name": name, "uid": name + "-uid", "labels": {"tideproject.k8s/role": role},
                         "annotations": annotations or {}},
            "spec": {"template": {"spec": {"containers": [container]}}}}


def forward(key, mode="alpha", headers=None):
    return {"mode": mode, "method": "tools/call", "params": {"name": "read", "arguments": {"key": key}},
            "headers": {"Authorization": "Bearer fixture-" + mode, **(headers or {})}}


NAMES = {"exhaust": "g-exhaust", "error": "g-error", "overlap": "g-overlap",
         "expired": "g-expired", "unregistered": "g-unregistered",
         "foreign-project": "g-foreign-project", "foreign-namespace": "g-foreign-namespace"}


class JobCreateFaultTests(unittest.TestCase):
    def test_fault_denies_only_manager_created_executor_jobs(self):
        policy, binding = job_create_fault("mcp-work")
        expression = policy["spec"]["validations"][0]["expression"]
        self.assertIn("tideproject.k8s/role", expression)
        self.assertIn("!= 'executor'", expression)
        self.assertEqual(policy["spec"]["validations"][0]["message"], JOB_DENIAL)
        self.assertIn("system:serviceaccount:mcp-work:manager", policy["spec"]["matchConditions"][0]["expression"])
        self.assertEqual(policy["spec"]["matchConstraints"]["resourceRules"][0]["operations"], ["CREATE"])
        self.assertEqual(binding["spec"]["validationActions"], ["Deny"])


class HeldRetryTests(unittest.TestCase):
    def test_two_unspent_candidates_and_no_executor_job_is_held(self):
        self.assertTrue(held_retry_ready([grant("a"), grant("b")], [job("planner")], [{"status": {"phase": "Running"}, "metadata": {"name": "t"}}]))

    def test_one_candidate_is_not_yet_held(self):
        self.assertFalse(held_retry_ready([grant("a")], [], []))

    def test_executor_job_during_hold_raises(self):
        with self.assertRaises(AssertionError):
            held_retry_ready([grant("a"), grant("b")], [job("executor")], [])

    def test_failed_task_during_hold_raises(self):
        with self.assertRaises(AssertionError):
            held_retry_ready([grant("a"), grant("b")], [], [{"status": {"phase": "Failed"}, "metadata": {"name": "t"}}])

    def test_debited_candidate_during_hold_raises(self):
        with self.assertRaises(AssertionError):
            held_retry_ready([grant("a", spent=1), grant("b")], [], [])


class RetryLedgerTests(unittest.TestCase):
    def test_exactly_one_fresh_spent_grant_settles(self):
        self.assertTrue(retry_ledger_settled([grant("held-1"), grant("held-2"), grant("fresh", spent=1)], ["held-1", "held-2"]))

    def test_spent_held_candidate_raises(self):
        with self.assertRaises(AssertionError):
            retry_ledger_settled([grant("held-1", spent=1), grant("fresh")], ["held-1"])

    def test_zero_or_double_spent_raises(self):
        with self.assertRaises(AssertionError):
            retry_ledger_settled([grant("held-1")], ["held-1"])
        with self.assertRaises(AssertionError):
            retry_ledger_settled([grant("a", spent=1), grant("b", spent=1)], [])
        with self.assertRaises(AssertionError):
            retry_ledger_settled([grant("fresh", spent=2)], [])


class BatteryLedgerTests(unittest.TestCase):
    def ledger(self, **overrides):
        spent = {"exhaust": 2, "error": 1, "overlap": 1, "expired": 0, **overrides}
        return [grant(NAMES[f], s) for f, s in spent.items()]

    def test_exact_expected_debits_pass(self):
        self.assertTrue(battery_ledger(self.ledger(), NAMES))

    def test_unregistered_grant_in_ledger_raises(self):
        for family in ("unregistered", "foreign-project", "foreign-namespace"):
            with self.assertRaises(AssertionError):
                battery_ledger(self.ledger() + [grant(NAMES[family])], NAMES)

    def test_route_denied_overlap_call_debits_exactly_once(self):
        # Commit-before-pass: the adapter debits the in-snapshot beta call and
        # the route authorization then denies it; zero or two debits both fail.
        with self.assertRaises(AssertionError):
            battery_ledger(self.ledger(overlap=0), NAMES)
        with self.assertRaises(AssertionError):
            battery_ledger(self.ledger(overlap=2), NAMES)

    def test_missing_registered_family_raises(self):
        with self.assertRaises(AssertionError):
            battery_ledger(self.ledger()[1:], NAMES)


class BatteryCaptureTests(unittest.TestCase):
    def alpha(self):
        return [forward("combined"), forward("exhaust"), forward("exhaust"), forward("error")]

    def test_exact_alpha_forwards_and_clean_beta_pass(self):
        self.assertTrue(battery_captures(self.alpha(), [{"method": "initialize"}]))

    def test_any_beta_call_raises(self):
        with self.assertRaises(AssertionError):
            battery_captures(self.alpha(), [forward("combined", mode="beta")])

    def test_unexpected_alpha_key_raises(self):
        with self.assertRaises(AssertionError):
            battery_captures(self.alpha() + [forward("stray")], [])

    def test_caller_scope_header_reaching_upstream_raises(self):
        rows = self.alpha()
        rows[1]["headers"]["X-Tenant"] = "untrusted"
        with self.assertRaises(AssertionError):
            battery_captures(rows, [])

    def test_unreplaced_credential_raises(self):
        rows = self.alpha()
        rows[2]["headers"]["Authorization"] = "Bearer worker-jwt"
        with self.assertRaises(AssertionError):
            battery_captures(rows, [])


class VerifierGrantTests(unittest.TestCase):
    def test_clean_verifier_passes(self):
        self.assertTrue(verifier_jobs_ungranted([job("verifier"), job("executor", env=[{"name": "TIDE_MCP_TOKEN", "value": "t"}])]))

    def test_verifier_with_token_env_raises(self):
        with self.assertRaises(AssertionError):
            verifier_jobs_ungranted([job("verifier", env=[{"name": "TIDE_MCP_TOKEN", "value": "t"}])])

    def test_verifier_with_grant_annotation_raises(self):
        with self.assertRaises(AssertionError):
            verifier_jobs_ungranted([job("verifier", annotations={"tideproject.k8s/mcp-grant": "d" * 64})])

    def test_absent_verifier_raises(self):
        with self.assertRaises(AssertionError):
            verifier_jobs_ungranted([job("executor")])


class RestartSnapshotTests(unittest.TestCase):
    def test_snapshot_detects_spend_and_job_changes(self):
        project = {"status": {"budget": {"costSpentCents": 6, "tokensSpent": 80}}}
        before = restart_snapshot(project, [grant("a", 1)], [job("executor")])
        self.assertEqual(before, restart_snapshot(project, [grant("a", 1)], [job("executor")]))
        self.assertNotEqual(before, restart_snapshot(project, [grant("a", 2)], [job("executor")]))
        self.assertNotEqual(before, restart_snapshot(project, [grant("a", 1)], [job("executor"), job("verifier")]))


if __name__ == "__main__":
    unittest.main()
