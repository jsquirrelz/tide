"""Cluster-facing glue for the M3 held-out fixtures.

Seeding is where the labelled fixtures meet the real memory service, and it
carries one fact that quietly decides whether every downstream number is
meaningful: **the service assigns record ids, the fixture only declares
labels.** `/v1/ingest` returns `body.ids`, and those are what a recall will
later return in the transcript. Scoring the fixture's own label against a
transcript full of service ids would make every recall a miss, so a perfectly
working system would report retrieval precision 0 — a wrong conclusion that
looks like a real finding. Hence the declared→assigned mapping, and hence the
refusal to silently drop an id that has no mapping.

I/O is injected (the probe object) so all of this is unit-testable without a
cluster, which is the only reason it can be trusted before a paid lap runs.
"""

import hashlib
import json

from workload_fixtures import recalled_ids, score

# The ingest contract dedupes on the receipt, so everything here is derived
# deterministically from the fixture: re-seeding the same fixture in a later
# trial must be a no-op, not a second copy competing for recall.
_TTL_SECONDS = 3600


def _receipt(fixture):
    records = [{
        "schemaVersion": 1,
        "kind": record.get("kind", "observation"),
        "claim": record["text"],
        # Stable per (fixture, record) so a replay collapses onto the same row.
        "keys": {"signature": "m3-%s-%s" % (fixture["id"], record["id"])},
        "source": {"dispatchRef": "m3-%s" % fixture["id"], "revision": "fixture"},
    } for record in fixture["seed"]]
    digest = hashlib.sha256(json.dumps(records, sort_keys=True).encode()).hexdigest()
    return {"dispatchUID": "m3-%s" % fixture["id"], "artifactDigest": digest,
            "ttlSeconds": _TTL_SECONDS, "records": records}


def seed_fixture(probe, fixture):
    """Ingest the fixture's records; return {declared id: service-assigned id}.

    A rejected ingest raises rather than returning an empty mapping: scoring a
    fixture whose memory never landed would blame the model for failing to
    recall something that was never there.
    """
    receipt = _receipt(fixture)
    result = probe.call(probe.token("ingest", dispatch="m3-%s" % fixture["id"]),
                        "/v1/ingest", receipt)
    if result.get("status") != 200:
        raise AssertionError("fixture %s failed to seed memory: %r" % (fixture["id"], result))
    assigned = (result.get("body") or {}).get("ids") or []
    declared = [record["id"] for record in fixture["seed"]]
    if len(assigned) != len(declared):
        raise AssertionError(
            "fixture %s seeded %d records but the service assigned %d ids; the mapping "
            "would be ambiguous" % (fixture["id"], len(declared), len(assigned)))
    return dict(zip(declared, assigned))


def resolve_fixture_ids(fixture, mapping):
    """Return the fixture with its label ids replaced by service-assigned ids.

    An unmapped id is refused, never dropped. Dropping one would empty
    requiredRecallIds, which reads downstream as "this fixture has no retrieval
    ground truth" and silently removes it from precision and recall — the
    fixture would appear to pass by vanishing.
    """
    def translate(key):
        out = []
        for declared in fixture.get(key) or []:
            if declared not in mapping:
                raise AssertionError("fixture %s references unseeded id %r" % (fixture["id"], declared))
            out.append(mapping[declared])
        return out

    resolved = dict(fixture)
    resolved["requiredRecallIds"] = translate("requiredRecallIds")
    resolved["staleRecallIds"] = translate("staleRecallIds")
    return resolved


def baseline_fixture(fixture):
    """The same fixture with its retrieval ground truth removed.

    A memory-off baseline seeds nothing, so there is no id that SHOULD have
    been recalled. Keeping requiredRecallIds would score the baseline as a
    total recall miss and drag the paired retrieval numbers down for a run that
    had no memory to recall from — the pairing would then measure the absence
    of the service rather than the effect of using it.

    The oracle is untouched: whether the answer is CORRECT is exactly what the
    baseline exists to measure.
    """
    baseline = dict(fixture)
    baseline["requiredRecallIds"] = []
    baseline["staleRecallIds"] = []
    return baseline


def evaluate(fixture, mapping, inference_rows, output, task_succeeded):
    """Score one fixture run against the lap transcript.

    recallSearches rides along because an empty recall set cannot distinguish a
    run that looked and found nothing from one that never looked; both are
    misses, but only the second is a prompting or wiring failure.
    """
    resolved = resolve_fixture_ids(fixture, mapping)
    ids, searches = recalled_ids(inference_rows, count_searches=True)
    result = score(resolved, ids, output, task_succeeded)
    result["recallSearches"] = searches
    return result
