import json
import pathlib
import tempfile
import unittest

from workload_compare import collect, compare, emit, summarize_trials
from workload_fixtures import score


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
        # `blockers` replaces the old static `liveOnly` list: same fields, but
        # derived from the runs rather than restated by hand.
        self.assertIn("retrievalPrecision", report["blockers"])

    def test_verdict_is_derived_from_blockers_not_hardcoded(self):
        # A hardcoded BLOCKED can never become anything else, so the report
        # could not tell "we measured and it failed" from "we never measured".
        report = compare(run_fixture(False), run_fixture(True))
        self.assertEqual(report["gate_decision"], "BLOCKED")
        self.assertIn("retrievalPrecision", report["blockers"])
        self.assertTrue(any(b.startswith("repeatedPairedTrials") for b in report["blockers"]),
                        "a single pair cannot disclose uncertainty and must block")

    def test_measured_pairs_over_repeated_trials_stop_blocking(self):
        baseline, candidate = run_fixture(False), run_fixture(True)
        for run in (baseline, candidate):
            run["unmeasured"] = {}
        report = compare(baseline, candidate, trials=3)
        self.assertEqual(report["blockers"], [])
        # Still not an approval: promotion is a human decision, never a
        # harness output.
        self.assertEqual(report["gate_decision"], "MEASURED_PENDING_REVIEW")

    def test_ordering_and_verification_enforced(self):
        with self.assertRaises(AssertionError):
            compare(run_fixture(True), run_fixture(False))
        bad = run_fixture(False)
        bad["independentlyVerifiedCompletion"] = False
        with self.assertRaises(AssertionError):
            compare(bad, run_fixture(True))


def timed_task(created, started, completed, phase="Succeeded"):
    """A Task CR carrying the three timestamps the distributions derive from."""
    def stamp(offset):
        return "2026-09-13T10:%02d:%02dZ" % divmod(offset, 60)
    task = {"metadata": {"creationTimestamp": stamp(created)},
            "status": {"phase": phase}}
    if started is not None:
        task["status"]["startedAt"] = stamp(started)
    if completed is not None:
        task["status"]["completedAt"] = stamp(completed)
    return task


class TimingTests(unittest.TestCase):
    """The gate list requires p50/p95 wall time and queue time per Task.

    Both are derivable from evidence every lap already captures: Task
    .status.startedAt is stamped when the reconciler dispatches the Job, so
    queue time is startedAt - creationTimestamp and execution wall time is
    completedAt - startedAt. Reporting only the lap's own wall clock, as the
    harness did, says nothing about either.
    """

    def test_wall_and_queue_distributions_are_reported(self):
        tasks = [timed_task(0, 2, 12), timed_task(0, 4, 24), timed_task(0, 6, 36)]
        metrics = collect([{"passed": True}], {"status": {"budget": {"costSpentCents": 30}}},
                          tasks, [], 100.0, True)
        self.assertEqual(metrics["taskWallSeconds"]["n"], 3)
        self.assertEqual(metrics["taskWallSeconds"]["min"], 10)
        self.assertEqual(metrics["taskWallSeconds"]["max"], 30)
        self.assertEqual(metrics["taskWallSeconds"]["p50"], 20)
        self.assertEqual(metrics["taskQueueSeconds"]["p50"], 4)

    def test_cost_is_reported_per_verified_task(self):
        tasks = [timed_task(0, 1, 11), timed_task(0, 1, 11)]
        metrics = collect([{"passed": True}], {"status": {"budget": {"costSpentCents": 30}}},
                          tasks, [], 100.0, True)
        self.assertEqual(metrics["costCentsPerVerifiedTask"], 15)

    def test_unverified_run_reports_no_per_task_cost(self):
        # Dividing by tasks that were never independently verified would invent
        # a cost-per-success that no evidence supports.
        tasks = [timed_task(0, 1, 11, phase="Failed")]
        metrics = collect([{"passed": True}], {"status": {"budget": {"costSpentCents": 30}}},
                          tasks, [], 100.0, True)
        self.assertIsNone(metrics["costCentsPerVerifiedTask"])

    def test_incomplete_tasks_are_excluded_not_zeroed(self):
        # A Task still running has no completedAt. Treating that as a 0-second
        # task would drag every percentile toward zero.
        tasks = [timed_task(0, 2, 12), timed_task(0, 2, None)]
        metrics = collect([{"passed": True}], {"status": {"budget": {}}},
                          tasks, [], 100.0, True)
        self.assertEqual(metrics["taskWallSeconds"]["n"], 1)
        self.assertEqual(metrics["taskQueueSeconds"]["n"], 2)

    def test_reported_per_task_cost_does_not_claim_to_be_the_full_cost(self):
        # The gate asks for FULL cost per verified Task, including memory
        # extraction, MCP fees, idle serving and review. costCentsPerVerifiedTask
        # is dispatch spend alone, so letting it stand unqualified would overstate
        # what the lap measured.
        tasks = [timed_task(0, 1, 11)]
        metrics = collect([{"passed": True}], {"status": {"budget": {"costSpentCents": 30}}},
                          tasks, [], 1.0, True, fixture_results=[])
        self.assertEqual(metrics["costCentsPerVerifiedTask"], 30)
        self.assertIn("fullCostPerVerifiedTask", metrics["unmeasured"])

    def test_unmeasured_fields_carry_a_reason(self):
        metrics = collect([{"passed": True}], {"status": {"budget": {}}}, [], [], 1.0, True)
        for field in ("retrievalPrecision", "retrievalRecall", "falseSuccessRate",
                      "recurrentDefectRate", "staleMemoryIncidents",
                      "mcpLatencySeconds", "peakResources", "fullCostPerVerifiedTask"):
            self.assertIn(field, metrics["unmeasured"])
            self.assertTrue(metrics["unmeasured"][field],
                            "an unmeasured gate field must say WHY, so a lap is never "
                            "mistaken for having covered it")


class FixtureWiringTests(unittest.TestCase):
    """Scoring existing is not the same as a lap reporting it.

    workload_fixtures can compute retrieval precision, false-success and the
    rest, but until collect() accepts those results the lap still reports them
    as unmeasured — and the derived verdict still blocks on them. This is the
    seam that turns the scoring into evidence.
    """

    def _scored(self, correct=True):
        fixture = {"id": "h", "family": "memory-helps", "requiredRecallIds": ["mem-1"],
                   "oracle": {"mustContain": ["429"]}}
        return [score(fixture, ["mem-1"], "retry on 429" if correct else "retry on 500", True)]

    def test_fixture_results_replace_the_unmeasured_placeholders(self):
        metrics = collect([{"passed": True}], {"status": {"budget": {}}}, [], [], 1.0, True,
                          fixture_results=self._scored())
        self.assertEqual(metrics["retrievalPrecision"], 1.0)
        self.assertEqual(metrics["retrievalRecall"], 1.0)
        self.assertEqual(metrics["falseSuccessRate"], 0.0)
        for field in ("retrievalPrecision", "retrievalRecall", "falseSuccessRate",
                      "staleMemoryIncidents"):
            self.assertNotIn(field, metrics["unmeasured"],
                             "a measured field must stop claiming to be unmeasured")

    def test_fields_with_no_source_stay_unmeasured_even_with_fixtures(self):
        # Fixtures say nothing about MCP latency or peak resources; those still
        # need instrumentation that does not exist.
        metrics = collect([{"passed": True}], {"status": {"budget": {}}}, [], [], 1.0, True,
                          fixture_results=self._scored())
        self.assertIn("mcpLatencySeconds", metrics["unmeasured"])
        self.assertIn("peakResources", metrics["unmeasured"])

    def test_recurrence_stays_unmeasured_without_prior_trials(self):
        metrics = collect([{"passed": True}], {"status": {"budget": {}}}, [], [], 1.0, True,
                          fixture_results=self._scored())
        self.assertIn("recurrentDefectRate", metrics["unmeasured"])
        with_prior = collect([{"passed": True}], {"status": {"budget": {}}}, [], [], 1.0, True,
                             fixture_results=self._scored(correct=False),
                             prior_trials=[self._scored(correct=False)])
        self.assertNotIn("recurrentDefectRate", with_prior["unmeasured"])
        self.assertEqual(with_prior["recurrentDefectRate"], 1.0)

    def test_the_baseline_cannot_block_on_retrieval_it_structurally_lacks(self):
        # A memory-off baseline seeds nothing, so retrieval precision/recall are
        # unmeasurable there BY CONSTRUCTION. Unioning both runs' unmeasured
        # sets therefore left the gate permanently BLOCKED no matter how good
        # the evidence was -- the baseline's inability became a blocker forever.
        # Retrieval describes the memory-on run; take it from the candidate.
        baseline = run_fixture(False)
        candidate = run_fixture(True)
        baseline["unmeasured"] = {"retrievalPrecision": "no memory in a baseline",
                                  "retrievalRecall": "no memory in a baseline"}
        candidate["unmeasured"] = {}
        report = compare(baseline, candidate, trials=2)
        self.assertEqual(report["blockers"], [])
        self.assertEqual(report["gate_decision"], "MEASURED_PENDING_REVIEW")

    def test_the_candidate_still_blocks_on_retrieval_it_did_not_measure(self):
        baseline, candidate = run_fixture(False), run_fixture(True)
        baseline["unmeasured"] = {}
        candidate["unmeasured"] = {"retrievalPrecision": "not measured"}
        report = compare(baseline, candidate, trials=2)
        self.assertIn("retrievalPrecision", report["blockers"])

    def test_non_retrieval_gaps_still_block_from_either_side(self):
        # Cost, timing and correctness are measurable on both runs, so a gap in
        # either is a real gap.
        baseline, candidate = run_fixture(False), run_fixture(True)
        baseline["unmeasured"] = {"falseSuccessRate": "not measured"}
        candidate["unmeasured"] = {}
        report = compare(baseline, candidate, trials=2)
        self.assertIn("falseSuccessRate", report["blockers"])

    def test_measured_fixtures_shrink_the_compare_blockers(self):
        runs = []
        for memory in (False, True):
            # A verified run is a precondition of comparison, so the pair needs
            # a Succeeded Task as well as fixture scores.
            runs.append(collect([{"passed": True}], {"status": {"budget": {}}},
                                [timed_task(0, 1, 11)], [], 1.0, memory,
                                fixture_results=self._scored()))
        report = compare(runs[0], runs[1], trials=2)
        self.assertNotIn("retrievalPrecision", report["blockers"])
        # Still blocked: instrumentation-backed fields remain unmeasured.
        self.assertEqual(report["gate_decision"], "BLOCKED")
        self.assertIn("mcpLatencySeconds", report["blockers"])


class TrialSummaryTests(unittest.TestCase):
    """Repeated paired trials, with the uncertainty actually disclosed.

    A single pair is a point estimate wearing a conclusion's clothes. The gate
    list asks for repeated trials AND disclosed uncertainty, so the summary
    reports the spread across trials rather than one number, and refuses to
    imply more precision than the trial count supports.
    """

    def pair(self, base_cost=6, cand_cost=7):
        baseline, candidate = run_fixture(False, cost=base_cost), run_fixture(True, cost=cand_cost)
        baseline["unmeasured"] = {}
        candidate["unmeasured"] = {}
        return baseline, candidate

    def test_spread_is_reported_not_a_single_number(self):
        summary = summarize_trials([self.pair(6, 7), self.pair(6, 11)])
        cost = summary["costCentsDelta"]
        self.assertEqual((cost["min"], cost["max"]), (1, 5))
        self.assertEqual(cost["n"], 2)

    def test_the_trial_count_reaches_the_verdict(self):
        one = summarize_trials([self.pair()])
        self.assertTrue(any(b.startswith("repeatedPairedTrials") for b in one["blockers"]))
        two = summarize_trials([self.pair(), self.pair()])
        self.assertFalse(any(b.startswith("repeatedPairedTrials") for b in two["blockers"]))
        self.assertEqual(two["gate_decision"], "MEASURED_PENDING_REVIEW")

    def test_recurrence_is_computed_across_trials_not_within_one(self):
        # A defect cannot "recur" inside a single lap -- recurrence is a
        # property of the trial SET. The metrics record therefore carries its
        # per-fixture results so a later summary can look across trials without
        # the (disposable) evidence directories.
        def trial(correct):
            fixture = {"id": "h", "family": "memory-helps", "requiredRecallIds": ["mem-1"],
                       "oracle": {"mustContain": ["429"]}}
            results = [score(fixture, ["mem-1"], "retry on 429" if correct else "retry on 500", True)]
            baseline = run_fixture(False)
            baseline["unmeasured"] = {}
            candidate = collect([{"passed": True}], {"status": {"budget": {}}},
                                [{"status": {"phase": "Succeeded"}}], [], 1.0, True,
                                fixture_results=results)
            candidate["unmeasured"] = {}
            return baseline, candidate

        repeated = summarize_trials([trial(False), trial(False)])
        self.assertEqual(repeated["recurrentDefectRate"]["max"], 1.0)
        self.assertNotIn("recurrentDefectRate", repeated["blockers"])

        clean = summarize_trials([trial(True), trial(True)])
        self.assertEqual(clean["recurrentDefectRate"]["max"], 0.0)

    def test_recurrence_stays_blocked_when_trials_carry_no_fixture_results(self):
        # A lap leaves recurrence unmeasured (it cannot recur within one run).
        # Records carrying no fixture results give the summary nothing to look
        # across, and inventing 0.0 would read as "no defect ever recurred" on
        # evidence that cannot support it.
        def bare():
            baseline, candidate = self.pair()
            candidate["unmeasured"] = {"recurrentDefectRate": "needs repeated trials"}
            candidate["fixtureResults"] = []
            return baseline, candidate

        summary = summarize_trials([bare(), bare()])
        self.assertIn("recurrentDefectRate", summary["blockers"])
        self.assertIsNone(summary["recurrentDefectRate"])

    def test_an_empty_trial_set_is_refused(self):
        # Summarising nothing would report a clean verdict over no evidence.
        with self.assertRaises(AssertionError):
            summarize_trials([])

    def test_a_disagreeing_trial_widens_the_spread_rather_than_averaging_it_away(self):
        # Two trials that disagree must stay visibly uncertain; reporting only
        # a mean would hide that one run behaved differently.
        summary = summarize_trials([self.pair(6, 6), self.pair(6, 20)])
        self.assertNotEqual(summary["costCentsDelta"]["min"], summary["costCentsDelta"]["max"])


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

    def test_emit_carries_fixture_scores_into_the_written_record(self):
        # The runner scores the fixture and hands the result to emit; if that
        # did not reach collect, the written record would still claim the
        # metrics were unmeasured on a lap that measured them.
        fixture = {"id": "h", "family": "memory-helps", "requiredRecallIds": ["mem-1"],
                   "oracle": {"mustContain": ["429"]}}
        evidence = self._evidence()
        emit(evidence, [{"passed": True}], {"status": {"budget": {}}}, 1.0, True,
             fixture_results=[score(fixture, ["mem-1"], "retry on 429", True)])
        written = json.loads((evidence / "workload-metrics.json").read_text())
        self.assertEqual(written["retrievalPrecision"], 1.0)
        self.assertNotIn("retrievalPrecision", written["unmeasured"])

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
