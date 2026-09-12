import json
import unittest

from memory_qualification import (executor_memory_evidence, memory_network_policies,
                                  memory_repo_id, recall_expectations)

SCOPE_DIGEST = "d" * 64


def job(role, annotations=None, env=None, pod_labels=None, complete=True):
    container = {"name": "runtime", "env": [{"name": k, "value": v} for k, v in (env or {}).items()]}
    return {"metadata": {"labels": {"tideproject.k8s/role": role}, "annotations": annotations or {}},
            "status": {"conditions": [{"type": "Complete", "status": "True"}] if complete else []},
            "spec": {"template": {"metadata": {"labels": pod_labels or {"tideproject.k8s/role": role}},
                                  "spec": {"containers": [container]}}}}


def fixture_jobs():
    receipt = {"dispatchUID": "task-1", "artifactDigest": "a" * 64, "records": []}
    executor = job("executor", annotations={"tideproject.k8s/memory-scope": SCOPE_DIGEST},
                   env={"TIDE_MEMORY_TOKEN": "t", "TIDE_MEMORY_URL": "https://memory"})
    ingest = job("memory-ingest", env={"TIDE_MEMORY_RECEIPT": json.dumps(receipt)})
    return executor, ingest, receipt


class ExecutorEvidenceTests(unittest.TestCase):
    def test_credentialed_executor_and_single_complete_ingest_pass(self):
        executor, ingest, receipt = fixture_jobs()
        self.assertEqual(executor_memory_evidence([executor, ingest], SCOPE_DIGEST), receipt)

    def test_missing_scope_annotation_or_credential_raises(self):
        executor, ingest, _ = fixture_jobs()
        executor["metadata"]["annotations"] = {}
        with self.assertRaises(AssertionError):
            executor_memory_evidence([executor, ingest], SCOPE_DIGEST)
        executor, ingest, _ = fixture_jobs()
        executor["spec"]["template"]["spec"]["containers"][0]["env"] = []
        with self.assertRaises(AssertionError):
            executor_memory_evidence([executor, ingest], SCOPE_DIGEST)

    def test_duplicate_or_incomplete_ingest_raises(self):
        executor, ingest, _ = fixture_jobs()
        with self.assertRaises(AssertionError):
            executor_memory_evidence([executor, ingest, ingest], SCOPE_DIGEST)
        executor, ingest, _ = fixture_jobs()
        ingest["status"]["conditions"] = []
        with self.assertRaises(AssertionError):
            executor_memory_evidence([executor, ingest], SCOPE_DIGEST)

    def test_ingest_pod_without_policy_label_raises(self):
        executor, ingest, _ = fixture_jobs()
        ingest["spec"]["template"]["metadata"]["labels"] = {}
        with self.assertRaises(AssertionError):
            executor_memory_evidence([executor, ingest], SCOPE_DIGEST)


class RecallExpectationTests(unittest.TestCase):
    def records(self):
        return [{"kind": "handoff", "status": "accepted", "id": "h", "source": {"dispatchRef": "uid-1"}},
                {"kind": "observation", "status": "proposed", "id": "o", "source": {"dispatchRef": "job"}}]

    def test_accepted_handoff_and_proposed_observation_pass(self):
        handoff, observation = recall_expectations(self.records(), "uid-1")
        self.assertEqual((handoff["id"], observation["id"]), ("h", "o"))

    def test_wrong_provenance_or_status_raises(self):
        with self.assertRaises(AssertionError):
            recall_expectations(self.records(), "uid-2")
        rows = self.records()
        rows[1]["status"] = "accepted"
        with self.assertRaises(AssertionError):
            recall_expectations(rows, "uid-1")


class PolicyAndScopeTests(unittest.TestCase):
    def test_only_executor_and_ingest_pods_reach_only_the_memory_pod(self):
        clients, ingress = memory_network_policies("mcp-work")
        values = clients["spec"]["podSelector"]["matchExpressions"][0]["values"]
        self.assertEqual(sorted(values), ["executor", "memory-ingest"])
        self.assertEqual(clients["spec"]["egress"][0]["to"][0]["podSelector"], {"matchLabels": {"app": "memory"}})
        self.assertEqual(ingress["spec"]["podSelector"], {"matchLabels": {"app": "memory"}})
        for policy in (clients, ingress):
            ports = policy["spec"]["egress" if policy is clients else "ingress"][0]["ports"]
            self.assertEqual(ports, [{"protocol": "TCP", "port": 9443}])

    def test_repo_identity_is_stable_and_shaped(self):
        one = memory_repo_id("https://git.example.invalid/fixture.git")
        self.assertEqual(one, memory_repo_id("https://git.example.invalid/fixture.git"))
        self.assertTrue(one.startswith("repo-") and len(one) == 37)
        self.assertNotEqual(one, memory_repo_id("https://git.example.invalid/other.git"))


if __name__ == "__main__":
    unittest.main()
