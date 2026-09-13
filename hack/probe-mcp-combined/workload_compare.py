"""M3 workload comparison harness (deterministic dry-run shape).

Every combined lap emits one workload-metrics record; `compare` pairs a
memory-off baseline with a memory-on run at byte-identical fixed inputs.
The authorized live M3 lap reuses this exact shape — only the inference
endpoint changes. Retrieval precision/recall fields are live-lap-only and
recorded as unmeasured here.
"""
import json
import pathlib
import sys


def collect(records, project, tasks, inference_rows, wall_seconds, memory_enabled):
    budget = (project.get("status") or {}).get("budget") or {}
    verified = bool(tasks) and all((t.get("status") or {}).get("phase") == "Succeeded" for t in tasks)
    calls = [c for row in inference_rows for m in [row.get("response", {}).get("choices", [{}])[0].get("message", {})]
             for c in m.get("tool_calls") or []]
    names = [c.get("function", {}).get("name", "") for c in calls]
    return {"schemaVersion": 1, "memoryEnabled": memory_enabled,
            "independentlyVerifiedCompletion": verified and all(r.get("passed") for r in records),
            "costCents": budget.get("costSpentCents"), "tokens": budget.get("tokensSpent"),
            "unknownCostDispatches": budget.get("unknownCostDispatches", 0),
            "inferenceCalls": len(inference_rows), "wallSeconds": round(wall_seconds, 1),
            "recallSearches": names.count("memory_search"), "memoryProposals": names.count("memory_propose"),
            "retrievalPrecision": None, "retrievalRecall": None,
            "scope": "deterministic fixture inference; live-lap-only metrics unmeasured"}


def emit(evidence, records, project, wall_seconds, memory_enabled, warn=None):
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
        metrics = collect(records, project, tasks, rows, wall_seconds, memory_enabled)
        (evidence / "workload-metrics.json").write_text(json.dumps(metrics, indent=2))
        return metrics
    except (OSError, ValueError) as exc:
        warn("WARNING: workload metrics not emitted (%s: %s)" % (type(exc).__name__, exc))
        return None


def compare(baseline, candidate):
    if baseline.get("memoryEnabled") or not candidate.get("memoryEnabled"):
        raise AssertionError("compare expects a memory-off baseline and a memory-on candidate")
    for run in (baseline, candidate):
        if not run.get("independentlyVerifiedCompletion"):
            raise AssertionError("unverified run cannot enter the comparison")
    def delta(field):
        a, b = baseline.get(field), candidate.get(field)
        return {"baseline": a, "withMemory": b,
                "delta": (b - a) if isinstance(a, (int, float)) and isinstance(b, (int, float)) else None}
    return {"schemaVersion": 1, "gate_decision": "BLOCKED",
            "pairedAtFixedInputs": True,
            "completion": {"baseline": True, "withMemory": True},
            "costCents": delta("costCents"), "tokens": delta("tokens"),
            "inferenceCalls": delta("inferenceCalls"), "wallSeconds": delta("wallSeconds"),
            "recallActivity": {"searches": candidate.get("recallSearches"),
                               "proposals": candidate.get("memoryProposals")},
            "liveOnly": ["retrievalPrecision", "retrievalRecall", "recurrentDefectRate", "falseSuccessRate"],
            "scope": ("deterministic dry run proving the harness shape; quality/cost conclusions "
                      "require the authorized live M3 lap at fixed model/repo/prompt versions")}


if __name__ == "__main__":
    with open(sys.argv[1]) as a, open(sys.argv[2]) as b:
        print(json.dumps(compare(json.load(a), json.load(b)), indent=2))
