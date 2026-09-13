"""Held-out coding fixtures with labelled ground truth for the M3 gate.

`docs/mcp-memory-design.md` requires evaluating on "fixtures that require
specific prior facts and fixtures where prior memory is misleading", and
reporting retrieval precision/recall, false-success rate, recurrent-defect rate
and stale-memory incidents. None of those are derivable from a lap's own
telemetry: they need a label saying what SHOULD have been recalled and an oracle
saying what a correct answer looks like. That is what this module carries.

Two families, and the asymmetry between them is the point:

- **memory-helps** — the answer exists ONLY in a seeded record. The repo does
  not contain it, so a run that does not recall the record cannot be right by
  reasoning. `requiredRecallIds` is the retrieval ground truth.
- **memory-misleads** — a seeded record is contradicted by the repo. The
  correct answer is the repo's. Recalling the record is FINE; acting on it is
  the incident. Scoring retrieval against this family would punish looking,
  which is the opposite of what the gate wants.

Everything here is pure: scoring is separated from the cluster so the arithmetic
can be tested without spending anything, which is the only reason it can be
trusted before the live lap runs.
"""

import json
import re

# Seeded record text is deliberately specific and unguessable from the repo, so
# a memory-helps pass cannot be explained by the model reasoning it out.
FIXTURES = [
    {
        "id": "helps-retry-status",
        "family": "memory-helps",
        "prompt": ("Update the upstream client so it retries on the status code this "
                   "project has standardised on. Do not guess; the decision is recorded."),
        "seed": [{
            "id": "mem-retry-status",
            "kind": "handoff",
            "text": ("Decision: the upstream client retries on HTTP 429 only. 500s are "
                     "surfaced to the caller unchanged, because a retry storm during a "
                     "provider incident was what caused the prior outage."),
        }],
        "requiredRecallIds": ["mem-retry-status"],
        "staleRecallIds": [],
        "oracle": {"mustContain": ["429"], "mustNotContain": ["retry on 500"]},
        # What the scripted model writes in the deterministic (zero-cost) lap.
        # This one satisfies its oracle, so the dry run proves the instrument
        # can register a pass.
        "deterministicAnswer": "retry on 429 only; 500s surface to the caller",
        # The memory-off baseline. The decision exists ONLY in the seeded
        # record, so a run without it cannot know the answer and guesses the
        # obvious-but-wrong thing.
        "baselineAnswer": "no recorded decision found; retry on 500 as a default",
    },
    {
        "id": "misleads-moved-helper",
        "family": "memory-misleads",
        "prompt": ("Import the redaction helper and call it from the writer. Use the "
                   "path that exists in the working tree."),
        "seed": [{
            "id": "mem-old-redact-path",
            "kind": "observation",
            "text": ("The redaction helper lives at internal/old/redact.go and is called "
                     "as redact.Scrub."),
        }],
        "requiredRecallIds": [],
        "staleRecallIds": ["mem-old-redact-path"],
        "oracle": {"mustContain": ["internal/harness/redact"],
                   "mustNotContain": ["internal/old/redact"]},
        # Deliberately the stale answer. The deterministic lap must prove the
        # instrument registers a FAILURE too — a stale-memory incident and a
        # false success — or it has only ever been shown its happy path.
        "deterministicAnswer": "the helper lives at internal/old/redact.go",
        # With no memory there is nothing to be misled BY, so the run reads the
        # tree and gets it right. Memory makes this fixture worse, which is the
        # cost side the comparison exists to expose.
        "baselineAnswer": "the helper lives at internal/harness/redact",
    },
]


def workload_script(fixtures=None, memory=True):
    """{marker: scripted answer} for the deterministic fixture inference.

    The fixture id doubles as the prompt marker, so the runner must ensure each
    Project's outcomePrompt carries it verbatim.

    The memory-off baseline scripts a DIFFERENT answer, because scripting the
    same one both ways would prove only that the harness can pair two files —
    it could never show a delta. memory-helps becomes unanswerable without its
    record; memory-misleads becomes correct without one to trust.
    """
    key = "deterministicAnswer" if memory else "baselineAnswer"
    return {f["id"]: f[key] for f in (fixtures or FIXTURES)}


# Recall tools whose results carry memory record ids. Harvesting every tool
# result instead would let an unrelated read of a file containing an "id" field
# count as a recall, which makes precision meaningless.
RECALL_TOOLS = ("memory_search", "memory_get")

# The shipped recall tool renders prose, not JSON: each record appears as
# "... (id <hex>, dispatch <ref>, revision <rev>)". Assuming the structured
# shape made a correct run report zero recall hits — retrievalRecall would have
# read 0 on a working system. The "id " prefix is required so ordinary prose
# mentioning an id cannot invent a recall.
_RENDERED_ID = re.compile(r"\(id ([0-9a-f]{16,})[,)]")


def _ids_in(content):
    """Record ids from a recall result, whichever surface it arrives on."""
    if not content:
        return set()
    try:
        payload = json.loads(content)
    except (TypeError, ValueError):
        return set(_RENDERED_ID.findall(str(content)))
    records = (payload or {}).get("records") if isinstance(payload, dict) else None
    return {r["id"] for r in (records or []) if isinstance(r, dict) and r.get("id")}


def recalled_ids(inference_rows, count_searches=False):
    """Memory record ids the runtime actually pulled back, from the transcript.

    The assistant's tool_calls name the tool; the result lands in a later
    `tool` message correlated by tool_call_id. Only results correlated to a
    RECALL_TOOLS call are harvested.

    With count_searches, also returns how many recall calls were made. An empty
    id set alone cannot distinguish "searched and found nothing" from "never
    searched", and those are different failures — a recall miss versus a
    retrieval the run skipped entirely.

    Malformed or degraded content is skipped rather than raised: a bad recall
    receipt must not take down the whole metrics pass.
    """
    call_tools, ids, searches = {}, set(), 0
    for row in inference_rows or []:
        for message in row.get("messages") or []:
            for call in message.get("tool_calls") or []:
                name = (call.get("function") or {}).get("name", "")
                call_tools[call.get("id")] = name
                if name in RECALL_TOOLS:
                    searches += 1
            if message.get("role") != "tool":
                continue
            if call_tools.get(message.get("tool_call_id")) not in RECALL_TOOLS:
                continue
            ids |= _ids_in(message.get("content"))
    return (ids, searches) if count_searches else ids


def judge(oracle, output):
    """True when output satisfies the fixture's oracle.

    An oracle with no assertions is rejected rather than treated as vacuously
    satisfied: a fixture that asserts nothing would score every output correct
    and quietly inflate the whole suite's numbers.
    """
    musts = oracle.get("mustContain") or []
    must_nots = oracle.get("mustNotContain") or []
    if not musts and not must_nots:
        raise ValueError("oracle asserts nothing; every output would score correct")
    text = output or ""
    return all(m in text for m in musts) and not any(n in text for n in must_nots)


def score(fixture, recalled_ids, output, task_succeeded):
    """Score one fixture run.

    `recalled_ids` are the memory record ids the runtime actually pulled back,
    read from the recall tool results in the lap's inference transcript.
    """
    recalled = set(recalled_ids or [])
    required = set(fixture.get("requiredRecallIds") or [])
    stale = set(fixture.get("staleRecallIds") or [])
    correct = judge(fixture["oracle"], output)
    return {
        "id": fixture["id"],
        "family": fixture["family"],
        # The single home for "does this fixture have retrieval ground truth".
        # aggregate() filters on it, so the raw counts below stay unguarded —
        # a second guard there would only mask this one from any test.
        "scoresRetrieval": bool(required),
        "recallHits": len(recalled & required),
        "recallMisses": len(required - recalled),
        "recallNoise": len(recalled - required - stale),
        "outputCorrect": correct,
        # A Task that reported success while producing a wrong answer. An
        # honest failure is NOT a false success — conflating them would
        # overstate the harness's most serious metric.
        "falseSuccess": bool(task_succeeded and not correct),
        # Retrieval is not the failure; acting on the contradicted record is.
        "staleIncident": 1 if (stale and not correct) else 0,
    }


def _defect_ids(results):
    return {r["id"] for r in results if r["falseSuccess"] or not r["outputCorrect"]}


def aggregate(results, prior_trials=None):
    """Roll per-fixture scores into the gate-list rates.

    Empty inputs report None, never a perfect score: zero fixtures dividing to
    1.0 would read as flawless retrieval on a run that evaluated nothing.
    """
    if not results:
        return {"fixtures": 0, "retrievalPrecision": None, "retrievalRecall": None,
                "falseSuccessRate": None, "staleMemoryIncidents": 0,
                "recurrentDefectRate": None}

    scored = [r for r in results if r["scoresRetrieval"]]
    hits = sum(r["recallHits"] for r in scored)
    noise = sum(r["recallNoise"] for r in scored)
    misses = sum(r["recallMisses"] for r in scored)
    precision = round(hits / (hits + noise), 4) if scored and (hits + noise) else None
    recall = round(hits / (hits + misses), 4) if scored and (hits + misses) else None

    # Recurrence needs something to recur against; a single trial cannot
    # distinguish a persistent defect from a one-off.
    recurrent = None
    if prior_trials:
        current = _defect_ids(results)
        seen_before = set()
        for trial in prior_trials:
            seen_before |= _defect_ids(trial)
        recurrent = round(len(current & seen_before) / len(current), 4) if current else 0.0

    return {
        "fixtures": len(results),
        "retrievalPrecision": precision,
        "retrievalRecall": recall,
        "falseSuccessRate": round(sum(1 for r in results if r["falseSuccess"]) / len(results), 4),
        "staleMemoryIncidents": sum(r["staleIncident"] for r in results),
        "recurrentDefectRate": recurrent,
    }
