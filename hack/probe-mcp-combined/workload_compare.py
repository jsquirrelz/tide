"""M3 workload comparison harness (deterministic dry-run shape).

Every combined lap emits one workload-metrics record; `compare` pairs a
memory-off baseline with a memory-on run at byte-identical fixed inputs.
The authorized live M3 lap reuses this exact shape — only the inference
endpoint changes. Retrieval precision/recall fields are live-lap-only and
recorded as unmeasured here.
"""
import datetime
import json
import math
import pathlib
import sys

from workload_fixtures import aggregate as aggregate_fixtures

# Gate fields the held-out fixtures can measure. Anything outside this set stays
# unmeasured no matter how many fixtures ran — fixtures say nothing about MCP
# latency or peak resources.
FIXTURE_MEASURED = ("retrievalPrecision", "retrievalRecall", "falseSuccessRate",
                    "staleMemoryIncidents", "recurrentDefectRate")

# Fields only the memory-ON run can speak to. A baseline has no memory, so it
# cannot measure retrieval and must not be held to it.
CANDIDATE_ONLY = ("retrievalPrecision", "retrievalRecall")

# Gate-list fields with no data source yet. Emitting them as a bare None reads
# as "measured, came out empty"; naming the reason keeps a lap from being
# mistaken for having covered them. See docs/mcp-memory-design.md §"Delivery
# sequence and release gates".
UNMEASURED = {
    "retrievalPrecision": "needs held-out fixtures labelled with the memory record ids that SHOULD be recalled",
    "retrievalRecall": "needs held-out fixtures labelled with the memory record ids that SHOULD be recalled",
    "falseSuccessRate": "needs fixtures with a known-correct outcome so a Succeeded Task can be independently judged wrong",
    "recurrentDefectRate": "needs repeated trials plus a defect identity to recur against",
    "staleMemoryIncidents": "needs the memory-misleads fixture family (a seeded record contradicted by the repo)",
    "mcpLatencySeconds": "no per-call timing is recorded; MCPGrant carries issuedAt/expiresAt/spent only",
    "mcpErrors": "no per-call outcome is recorded; needs adapter or gateway instrumentation",
    "peakResources": "needs a metrics source in-cluster; pod status alone does not carry usage",
    # costCentsPerVerifiedTask IS reported, but the gate asks for the FULL cost
    # per verified Task. Claiming the dispatch figure satisfies that would
    # overstate it, so the shortfall is named rather than left implicit.
    "fullCostPerVerifiedTask": ("costCentsPerVerifiedTask is dispatch spend only; the gate also "
                               "requires memory extraction/embedding, MCP fees, idle serving and "
                               "review/repair cost, none of which are attributed per Task"),
}


def _parse_time(stamp):
    if not stamp:
        return None
    try:
        return datetime.datetime.fromisoformat(str(stamp).replace("Z", "+00:00"))
    except ValueError:
        return None


def _percentile(ordered, pct):
    # Nearest-rank, not interpolation: every figure reported is then a duration
    # that actually occurred, which matters at the small N a qualification lap
    # produces.
    rank = max(1, math.ceil(pct / 100.0 * len(ordered)))
    return ordered[rank - 1]


def _distribution(values):
    ordered = sorted(v for v in values if v is not None)
    if not ordered:
        return {"n": 0, "min": None, "max": None, "p50": None, "p95": None}
    return {"n": len(ordered), "min": ordered[0], "max": ordered[-1],
            "p50": _percentile(ordered, 50), "p95": _percentile(ordered, 95)}


def _task_timings(tasks):
    """Queue and execution durations per Task, in seconds.

    status.startedAt is stamped when the reconciler dispatches the Job, so
    startedAt - creationTimestamp is queue time and completedAt - startedAt is
    execution wall time. A Task missing either end is EXCLUDED from that
    distribution rather than counted as zero — a still-running Task scored as a
    0-second one drags every percentile down.
    """
    queue, wall = [], []
    for task in tasks:
        created = _parse_time((task.get("metadata") or {}).get("creationTimestamp"))
        status = task.get("status") or {}
        started = _parse_time(status.get("startedAt"))
        completed = _parse_time(status.get("completedAt"))
        if created and started:
            queue.append((started - created).total_seconds())
        if started and completed:
            wall.append((completed - started).total_seconds())
    return _distribution(queue), _distribution(wall)


def collect(records, project, tasks, inference_rows, wall_seconds, memory_enabled,
            fixture_results=None, prior_trials=None):
    """Roll one lap's evidence into a workload-metrics record.

    fixture_results are per-fixture scores from workload_fixtures. Supplying
    them is what turns retrieval precision, false-success and stale-memory
    incidents from declared-unmeasured into actual evidence: each field the
    fixtures measure is filled in AND dropped from `unmeasured`, so the derived
    gate verdict stops blocking on it. Fields no fixture can speak to stay
    unmeasured regardless.
    """
    budget = (project.get("status") or {}).get("budget") or {}
    verified = bool(tasks) and all((t.get("status") or {}).get("phase") == "Succeeded" for t in tasks)
    calls = [c for row in inference_rows for m in [row.get("response", {}).get("choices", [{}])[0].get("message", {})]
             for c in m.get("tool_calls") or []]
    names = [c.get("function", {}).get("name", "") for c in calls]
    verified_completion = verified and all(r.get("passed") for r in records)
    queue_dist, wall_dist = _task_timings(tasks)
    succeeded = [t for t in tasks if (t.get("status") or {}).get("phase") == "Succeeded"]
    cost = budget.get("costSpentCents")
    # Only meaningful against INDEPENDENTLY VERIFIED successes. Dividing by
    # tasks that were never verified would invent a cost-per-success the
    # evidence does not support.
    per_task = round(cost / len(succeeded), 2) if (verified_completion and succeeded and cost is not None) else None

    unmeasured = dict(UNMEASURED)
    measured = {}
    if fixture_results:
        totals = aggregate_fixtures(fixture_results, prior_trials)
        for field in FIXTURE_MEASURED:
            if totals.get(field) is not None:
                measured[field] = totals[field]
                unmeasured.pop(field, None)
        measured["fixturesEvaluated"] = totals["fixtures"]

    return {"schemaVersion": 2, "memoryEnabled": memory_enabled,
            "independentlyVerifiedCompletion": verified_completion,
            "costCents": cost, "tokens": budget.get("tokensSpent"),
            "unknownCostDispatches": budget.get("unknownCostDispatches", 0),
            # Carried so a later trial summary can compute recurrence without
            # the evidence directories, which are disposable.
            "fixtureResults": list(fixture_results or []),
            "verifiedTasks": len(succeeded) if verified_completion else 0,
            "costCentsPerVerifiedTask": per_task,
            "inferenceCalls": len(inference_rows), "wallSeconds": round(wall_seconds, 1),
            "taskQueueSeconds": queue_dist, "taskWallSeconds": wall_dist,
            "recallSearches": names.count("memory_search"), "memoryProposals": names.count("memory_propose"),
            "retrievalPrecision": measured.get("retrievalPrecision"),
            "retrievalRecall": measured.get("retrievalRecall"),
            **measured,
            "unmeasured": unmeasured,
            "scope": "deterministic fixture inference; fields in `unmeasured` have no data source yet"}


def emit(evidence, records, project, wall_seconds, memory_enabled, warn=None,
         fixture_results=None, prior_trials=None):
    """Collect one lap's workload metrics and write workload-metrics.json.

    Depends on inference-requests.jsonl, which the lap exec's out of the
    inference Deployment partway through, and on the cluster still being up so
    the caller can read the Project — so it belongs after those, where the lap
    already calls it.

    Failure stays non-fatal: metrics are additive evidence and must not fail a
    qualification lap. It is no longer SILENT, which is the point of this
    helper. The previous inline form swallowed every input problem into a bare
    `except: pass`, so a lap that lost its metrics looked exactly like one that
    emitted them. For M3 the metrics are the deliverable — a lap that drops
    them has spent its inference budget for nothing, and needs to say so while
    there is still a chance to re-run.

    Returns the metrics dict, or None when the inputs are not available.
    """
    warn = warn or (lambda message: print(message, flush=True))
    evidence = pathlib.Path(evidence)
    rows_path = evidence / "inference-requests.jsonl"
    if not rows_path.exists():
        warn("WARNING: workload metrics not emitted — %s is absent; it is captured "
             "from the inference Deployment earlier in the lap." % rows_path.name)
        return None
    try:
        rows = [json.loads(line) for line in rows_path.read_text().splitlines() if line.strip()]
        tasks_path = evidence / "tasks.json"
        tasks = json.loads(tasks_path.read_text()) if tasks_path.exists() else []
        metrics = collect(records, project, tasks, rows, wall_seconds, memory_enabled,
                          fixture_results=fixture_results, prior_trials=prior_trials)
        (evidence / "workload-metrics.json").write_text(json.dumps(metrics, indent=2))
        return metrics
    except (OSError, ValueError) as exc:
        warn("WARNING: workload metrics not emitted (%s: %s)" % (type(exc).__name__, exc))
        return None


def compare(baseline, candidate, trials=1):
    """Pair a memory-off baseline against a memory-on candidate.

    The verdict is DERIVED from what is still unmeasured, never hardcoded. A
    fixed "BLOCKED" could not distinguish "we measured and it failed" from "we
    never measured", so the report could never change meaning as the harness
    grew. Nor can it ever read as an approval: promotion is the operator's
    decision, so a fully measured pair reports MEASURED_PENDING_REVIEW.
    """
    if baseline.get("memoryEnabled") or not candidate.get("memoryEnabled"):
        raise AssertionError("compare expects a memory-off baseline and a memory-on candidate")
    for run in (baseline, candidate):
        if not run.get("independentlyVerifiedCompletion"):
            raise AssertionError("unverified run cannot enter the comparison")

    def delta(field):
        a, b = baseline.get(field), candidate.get(field)
        return {"baseline": a, "withMemory": b,
                "delta": (b - a) if isinstance(a, (int, float)) and isinstance(b, (int, float)) else None}

    # Retrieval describes the memory-ON run. A memory-off baseline seeds
    # nothing, so precision/recall are unmeasurable there BY CONSTRUCTION —
    # unioning both sides' gaps made the baseline's structural inability a
    # permanent blocker, leaving the gate BLOCKED no matter how good the
    # evidence was. Everything else is measurable on both runs, so a gap on
    # either side is a real gap.
    blockers = sorted(set(candidate.get("unmeasured") or {}) |
                      (set(baseline.get("unmeasured") or {}) - set(CANDIDATE_ONLY)))
    if trials < 2:
        # The gate list requires repeated paired trials with disclosed
        # uncertainty; one pair is a point estimate wearing a conclusion's
        # clothes.
        blockers.append("repeatedPairedTrials: %d pair(s) cannot disclose uncertainty" % trials)
    return {"schemaVersion": 2,
            "gate_decision": "BLOCKED" if blockers else "MEASURED_PENDING_REVIEW",
            "blockers": blockers,
            "trials": trials,
            "pairedAtFixedInputs": True,
            "completion": {"baseline": True, "withMemory": True},
            "costCents": delta("costCents"), "tokens": delta("tokens"),
            "costCentsPerVerifiedTask": delta("costCentsPerVerifiedTask"),
            "inferenceCalls": delta("inferenceCalls"), "wallSeconds": delta("wallSeconds"),
            "taskWallSecondsP50": {"baseline": (baseline.get("taskWallSeconds") or {}).get("p50"),
                                   "withMemory": (candidate.get("taskWallSeconds") or {}).get("p50")},
            "taskWallSecondsP95": {"baseline": (baseline.get("taskWallSeconds") or {}).get("p95"),
                                   "withMemory": (candidate.get("taskWallSeconds") or {}).get("p95")},
            "taskQueueSecondsP50": {"baseline": (baseline.get("taskQueueSeconds") or {}).get("p50"),
                                    "withMemory": (candidate.get("taskQueueSeconds") or {}).get("p50")},
            "recallActivity": {"searches": candidate.get("recallSearches"),
                               "proposals": candidate.get("memoryProposals")},
            "scope": ("quality/cost conclusions require the live M3 lap at fixed model/repo/prompt "
                      "versions AND every field in `blockers` resolved")}


def _spread(values):
    present = [v for v in values if isinstance(v, (int, float))]
    if not present:
        return {"n": 0, "min": None, "max": None, "mean": None}
    return {"n": len(present), "min": min(present), "max": max(present),
            "mean": round(sum(present) / len(present), 4)}


def summarize_trials(pairs):
    """Combine N (baseline, candidate) pairs into one report with its spread.

    A single pair is a point estimate wearing a conclusion's clothes, so the
    gate list asks for repeated trials AND disclosed uncertainty. Every figure
    here is reported as min/max/mean across trials rather than a single number:
    two trials that disagree must stay visibly uncertain, and a mean alone
    would hide that one run behaved differently.

    An empty trial set is refused rather than summarised, which would otherwise
    produce a clean-looking verdict over no evidence at all.
    """
    if not pairs:
        raise AssertionError("no trials to summarise; a verdict over zero evidence is not a verdict")
    reports = [compare(baseline, candidate, trials=len(pairs)) for baseline, candidate in pairs]
    blockers = {b for report in reports for b in report["blockers"]}

    # Recurrence is a property of the trial SET: a defect cannot recur inside a
    # single lap, which is why collect() reports it unmeasured. Computed here
    # against every EARLIER trial. Trials carrying no fixture results leave it
    # unmeasured rather than reporting 0.0, which would read as "no defect ever
    # recurred" on evidence that cannot support it.
    per_trial = [candidate.get("fixtureResults") or [] for _, candidate in pairs]
    recurrence = None
    if all(per_trial) and len(per_trial) > 1:
        rates = [aggregate_fixtures(results, per_trial[:i])["recurrentDefectRate"]
                 for i, results in enumerate(per_trial) if i]
        recurrence = _spread(rates)
        blockers.discard("recurrentDefectRate")
    blockers = sorted(blockers)
    return {"schemaVersion": 1, "trials": len(pairs),
            "gate_decision": "BLOCKED" if blockers else "MEASURED_PENDING_REVIEW",
            "blockers": blockers,
            "costCentsDelta": _spread([r["costCents"]["delta"] for r in reports]),
            "tokensDelta": _spread([r["tokens"]["delta"] for r in reports]),
            "wallSecondsDelta": _spread([r["wallSeconds"]["delta"] for r in reports]),
            "candidateFalseSuccessRate": _spread([p[1].get("falseSuccessRate") for p in pairs]),
            "baselineFalseSuccessRate": _spread([p[0].get("falseSuccessRate") for p in pairs]),
            "candidateRetrievalPrecision": _spread([p[1].get("retrievalPrecision") for p in pairs]),
            "candidateRetrievalRecall": _spread([p[1].get("retrievalRecall") for p in pairs]),
            "candidateStaleMemoryIncidents": _spread([p[1].get("staleMemoryIncidents") for p in pairs]),
            "recurrentDefectRate": recurrence,
            "scope": ("spread across %d paired trial(s) at fixed inputs; a verdict is evidence for "
                      "an operator decision, never an approval" % len(pairs))}


if __name__ == "__main__":
    with open(sys.argv[1]) as a, open(sys.argv[2]) as b:
        print(json.dumps(compare(json.load(a), json.load(b)), indent=2))
