import json
import unittest

from workload_fixtures import FIXTURES
from workload_probe import baseline_fixture, evaluate, resolve_fixture_ids, seed_fixture


class FakeProbe:
    """Stands in for MemoryProbe: records ingests, returns service-assigned ids."""

    def __init__(self, assigned=None, status=200):
        self.calls, self.assigned, self.status = [], assigned, status

    def token(self, role, dispatch="probe", **kwargs):
        return "token-%s-%s" % (role, dispatch)

    def call(self, token, path, body):
        self.calls.append({"token": token, "path": path, "body": body})
        ids = self.assigned or ["assigned-%d" % i for i in range(len(body["records"]))]
        return {"status": self.status, "body": {"ids": ids, "generation": 1}}


def tool_row(call_id, name, content):
    return {"messages": [
        {"role": "assistant", "tool_calls": [
            {"id": call_id, "type": "function", "function": {"name": name, "arguments": "{}"}}]},
        {"role": "tool", "tool_call_id": call_id, "content": content}]}


def search_content(ids):
    return json.dumps({"records": [{"id": i} for i in ids]})


class SeedTests(unittest.TestCase):
    def test_seed_returns_declared_to_assigned_mapping(self):
        # The service assigns ids; the fixture only carries labels. Without the
        # mapping every recall would score as a miss and precision would read 0
        # on a perfectly working system.
        probe = FakeProbe(assigned=["svc-1"])
        fixture = {"id": "f", "seed": [{"id": "mem-a", "kind": "observation", "text": "t"}]}
        self.assertEqual(seed_fixture(probe, fixture), {"mem-a": "svc-1"})

    def test_seed_is_deterministic_so_replay_is_a_no_op(self):
        # The ingest contract dedupes on the receipt; a fixture re-seeded in a
        # later trial must not mint a second copy of the same record.
        fixture = {"id": "f", "seed": [{"id": "mem-a", "kind": "observation", "text": "t"}]}
        first, second = FakeProbe(assigned=["svc-1"]), FakeProbe(assigned=["svc-1"])
        seed_fixture(first, fixture)
        seed_fixture(second, fixture)
        self.assertEqual(first.calls[0]["body"], second.calls[0]["body"])

    def test_seed_sends_a_well_formed_receipt(self):
        probe = FakeProbe(assigned=["svc-1"])
        fixture = {"id": "f", "seed": [{"id": "mem-a", "kind": "handoff", "text": "claimed"}]}
        seed_fixture(probe, fixture)
        body = probe.calls[0]["body"]
        self.assertEqual(len(body["artifactDigest"]), 64)
        self.assertEqual(body["records"][0]["kind"], "handoff")
        self.assertEqual(body["records"][0]["claim"], "claimed")

    def test_a_rejected_ingest_raises_rather_than_scoring_a_phantom_run(self):
        # Scoring a fixture whose memory never landed would attribute the
        # model's failure to recall to the model.
        probe = FakeProbe(status=403)
        fixture = {"id": "f", "seed": [{"id": "mem-a", "kind": "observation", "text": "t"}]}
        with self.assertRaises(AssertionError):
            seed_fixture(probe, fixture)

    def test_id_count_mismatch_is_refused(self):
        probe = FakeProbe(assigned=["svc-1"])
        fixture = {"id": "f", "seed": [{"id": "mem-a", "kind": "observation", "text": "t"},
                                       {"id": "mem-b", "kind": "observation", "text": "u"}]}
        with self.assertRaises(AssertionError):
            seed_fixture(probe, fixture)


class ResolveTests(unittest.TestCase):
    def test_declared_ids_are_translated_to_assigned(self):
        fixture = {"id": "f", "family": "memory-helps", "oracle": {"mustContain": ["x"]},
                   "requiredRecallIds": ["mem-a"], "staleRecallIds": []}
        resolved = resolve_fixture_ids(fixture, {"mem-a": "svc-1"})
        self.assertEqual(resolved["requiredRecallIds"], ["svc-1"])

    def test_an_unmapped_id_is_refused_not_silently_dropped(self):
        # Dropping it would leave requiredRecallIds empty, which reads as "this
        # fixture has no ground truth" and quietly removes it from scoring.
        fixture = {"id": "f", "family": "memory-helps", "oracle": {"mustContain": ["x"]},
                   "requiredRecallIds": ["mem-missing"], "staleRecallIds": []}
        with self.assertRaises(AssertionError):
            resolve_fixture_ids(fixture, {"mem-a": "svc-1"})


class BaselineTests(unittest.TestCase):
    def test_the_memory_off_baseline_has_no_retrieval_ground_truth(self):
        # Nothing was seeded, so there is no id that SHOULD have been recalled.
        # Keeping requiredRecallIds would score the baseline as a total recall
        # miss and drag the paired retrieval numbers down for a run that had no
        # memory to recall from.
        fixture = {"id": "f", "family": "memory-helps", "oracle": {"mustContain": ["x"]},
                   "requiredRecallIds": ["mem-a"], "staleRecallIds": ["mem-b"],
                   "seed": [{"id": "mem-a", "kind": "handoff", "text": "t"}]}
        baseline = baseline_fixture(fixture)
        self.assertEqual(baseline["requiredRecallIds"], [])
        self.assertEqual(baseline["staleRecallIds"], [])
        # The oracle is untouched: correctness is exactly what the baseline is
        # there to measure.
        self.assertEqual(baseline["oracle"], fixture["oracle"])

    def test_a_baseline_is_still_scoreable_with_an_empty_mapping(self):
        fixture = {"id": "f", "family": "memory-helps", "oracle": {"mustContain": ["429"]},
                   "requiredRecallIds": ["mem-a"], "staleRecallIds": [],
                   "seed": [{"id": "mem-a", "kind": "handoff", "text": "t"}]}
        result = evaluate(baseline_fixture(fixture), {}, [], "retry on 500", True)
        self.assertFalse(result["outputCorrect"])
        self.assertTrue(result["falseSuccess"])
        self.assertFalse(result["scoresRetrieval"])


class EvaluateTests(unittest.TestCase):
    def _fixture(self):
        return {"id": "f", "family": "memory-helps", "oracle": {"mustContain": ["429"]},
                "requiredRecallIds": ["mem-a"], "staleRecallIds": [],
                "seed": [{"id": "mem-a", "kind": "handoff", "text": "t"}]}

    def test_end_to_end_scoring_uses_assigned_ids_from_the_transcript(self):
        rows = [tool_row("c1", "memory_search", search_content(["svc-1"]))]
        result = evaluate(self._fixture(), {"mem-a": "svc-1"}, rows, "retry on 429", True)
        self.assertEqual(result["recallHits"], 1)
        self.assertTrue(result["outputCorrect"])

    def test_a_run_that_never_searched_is_distinguished_from_one_that_missed(self):
        missed = evaluate(self._fixture(), {"mem-a": "svc-1"},
                          [tool_row("c1", "memory_search", search_content([]))], "retry on 500", True)
        never = evaluate(self._fixture(), {"mem-a": "svc-1"}, [], "retry on 500", True)
        self.assertEqual(missed["recallSearches"], 1)
        self.assertEqual(never["recallSearches"], 0)
        # Both are recall misses, but only one of them looked.
        self.assertEqual((missed["recallMisses"], never["recallMisses"]), (1, 1))


class RealFixtureTests(unittest.TestCase):
    def test_the_shipped_fixtures_survive_a_seed_and_resolve_round_trip(self):
        for fixture in FIXTURES:
            probe = FakeProbe()
            mapping = seed_fixture(probe, fixture)
            resolved = resolve_fixture_ids(fixture, mapping)
            referenced = set(resolved["requiredRecallIds"]) | set(resolved["staleRecallIds"])
            self.assertTrue(referenced <= set(mapping.values()),
                            "%s references an id the seed never assigned" % fixture["id"])


if __name__ == "__main__":
    unittest.main()
