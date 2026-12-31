"""Join the M2 observation records with the independent review, without running a worker."""

from __future__ import annotations

import argparse
import json
import math
import sys
import time
from collections import Counter
from pathlib import Path

DATA = Path(__file__).with_name("testdata") / "m2"
CLASSES = {"satisfied", "defect", "unverified", "test_gap", "deferred"}
FAILURES = {"timeout", "malformed", "technical_failure"}


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate key {key!r}")
        result[key] = value
    return result


def load(path):
    data = json.loads(path.read_text(), object_pairs_hook=unique)
    if data["version"] != 1:
        raise ValueError(f"unsupported fixture version in {path.name}")
    return data


def match_ids(kind, expected, actual):
    missing = set(expected) - set(actual)
    extra = set(actual) - set(expected)
    if missing or extra:
        raise ValueError(f"{kind}: missing {sorted(missing)}, unknown {sorted(extra)}")


def cases(data, answers):
    """The result of a probe and its reviewed label have independent sources."""
    checks = data["checks"]
    owners = unique((subject, key) for key, row in checks.items()
                    for subject in {row["candidate"], row["checked"]})
    followup = data["followup"]["candidate"]
    if followup in owners:
        raise ValueError("follow-up already has a check")
    owners[followup] = None
    expected = {}
    for name, rule in answers["probes"].items():
        if not rule["rule"] or not (rule.get("defect") or rule.get("satisfied")):
            raise ValueError(f"empty probe rule for {name}")
        if set(rule) - {"rule", "defect", "satisfied"}:
            raise ValueError(f"unknown probe class for {name}")
        for label in ("defect", "satisfied"):
            for probe in rule.get(label, []):
                key = (probe, name)
                if key in expected:
                    raise ValueError(f"duplicate label for {key}")
                expected[key] = label
    recorded = {(key, name) for key, probe in data["probes"].items() for name in probe["tests"]}
    match_ids("probe IDs", {key for key, _ in expected}, data["probes"])
    match_ids("probe results", expected, recorded)
    reviews = unique((review["id"], review) for review in data["reviews"])
    match_ids("reviews", answers["reviews"], reviews)

    for probe_id, name in sorted(recorded):
        probe = data["probes"][probe_id]
        subject = probe["subject"]
        result = probe["tests"][name]
        if result not in ("ok", "FAILED"):
            raise ValueError(f"no completed observation for {probe_id}/{name}")
        yield {
            "id": f"{probe_id}/{name}", "subject": subject, "check": owners[subject],
            "requirement": answers["probes"][name]["rule"], "expected": expected[probe_id, name],
            "evidence": {"test": name, "result": result, "platform": probe["platform"],
                         "probeSHA256": probe["probeSHA256"], "observations": probe.get("observations", [])},
        }
    for key, review in reviews.items():
        check = checks[review["check"]]
        label = answers["reviews"][key]["expected"]
        if label not in CLASSES:
            raise ValueError(f"unknown class for {key}")
        yield {
            "id": key, "subject": check["checked"], "check": review["check"],
            "requirement": review["requirement"], "expected": label,
            "evidence": {"observation": review["evidence"], "facts": review["facts"], "commandExits": check["commandExits"],
                         "commandDigests": check.get("commandDigests", [])},
        }


def inputs(case, observed):
    # Allowlist fields. The historical verdict, disputed finding and answer never go to the evaluator.
    packet = {key: case[key] for key in ("id", "subject", "requirement")}
    if observed:
        packet["evidence"] = case["evidence"]
    return packet


def baseline(index, data, history):
    """Only explicit, reviewed claims get a class. Never expand one verdict to all the tests."""
    match_ids("check history", data["checks"], history["checks"])
    findings = history["findings"]
    if set(findings) - index.keys():
        raise ValueError("historical finding refers to an unknown case")
    for key, case in index.items():
        check = data["checks"].get(case["check"], {})
        metrics = history["checks"].get(case["check"], {})
        finding = findings.get(key)
        if finding is not None and (not check or finding["actual"] not in CLASSES):
            raise ValueError(f"invalid historical finding for {key}")
        yield {
            **inputs(case, False), "expected": case["expected"],
            "actual": finding["actual"] if finding else None,
            "action": finding["action"] if finding else None,
            "evidence": finding["evidence"] if finding else None,
            "taskVerdict": check.get("verdict"), "check": check.get("check"),
            "checkedCommit": check.get("checked"), "receiptSHA256": metrics.get("receiptSHA256"),
            "seconds": metrics.get("seconds"), "usage": metrics.get("usage"),
        }


def score(index, stream):
    decisions = {}
    for line in stream:
        row = json.loads(line, object_pairs_hook=unique)
        key = row["id"]
        if key in decisions or key not in index:
            raise ValueError(f"duplicate or unknown decision {key!r}")
        if row["subject"] != index[key]["subject"]:
            raise ValueError(f"wrong subject for {key}")
        if row["actual"] not in CLASSES | FAILURES:
            raise ValueError(f"invalid decision for {key}")
        for field in ("action", "evidence"):
            if not isinstance(row[field], str) or not row[field].strip():
                raise ValueError(f"missing {field} for {key}")
        seconds = row["seconds"]
        if type(seconds) not in (float, int) or seconds < 0 or not math.isfinite(seconds):
            raise ValueError(f"invalid time for {key}")
        usage = row["usage"]
        if usage is not None and (not isinstance(usage, dict) or not usage or
                                  any(type(v) is not int or v < 0 for v in usage.values())):
            raise ValueError(f"invalid model usage for {key}")
        decisions[key] = {k: row[k] for k in ("actual", "action", "evidence", "seconds", "usage")}
    match_ids("decisions", index, decisions)
    return [{**inputs(case, False), **decisions[key], "expected": case["expected"]}
            for key, case in index.items()]


def report(rows):
    outcomes = Counter()
    by_class = {}
    for row in rows:
        actual, expected = row["actual"], row["expected"]
        status = "correct" if actual == expected else "incorrect"
        if actual is None:
            status = "unassessed"
        by_class.setdefault(expected, Counter())[actual or "unassessed"] += 1
        outcomes[status] += 1
        print(json.dumps({**row, "status": status}))
    counts = {name: outcomes[name] for name in ("correct", "incorrect", "unassessed")}
    counts["byExpectedClass"] = by_class
    # Count each Task check once. A single approval can cover several later failed probes.
    if rows and "taskVerdict" in rows[0]:
        counts["approvalsWithFailedProbes"] = sorted({
            row["check"] for row in rows if row["taskVerdict"] == "APPROVED" and row["expected"] == "defect"
        })
    print(json.dumps(counts), file=sys.stderr)
    return outcomes["correct"] == len(rows)


def assess(evidence):
    """Replay supplied observations. Never infer a pass from missing evidence."""
    if evidence.get("result") in ("ok", "FAILED"):
        return "satisfied" if evidence["result"] == "ok" else "defect"
    facts = evidence.get("facts", {})
    exits = evidence.get("commandExits")
    if facts.get("approved"):
        if facts["approved"] == evidence.get("commandDigests") and exits == [0] * len(facts["approved"]):
            return "satisfied"
    elif facts.get("unconditional") is True and facts.get("propagatesExit") is True and exits == [0]:
        return "satisfied"
    elif facts.get("owners") and facts.get("scope") and facts["scope"] not in facts["owners"]:
        return "deferred"
    elif facts.get("required") and facts.get("independent") == facts["required"]:
        if 0 <= facts.get("delivered", -1) < facts["required"]:
            return "test_gap"
    return "unverified"


def replay(packet):
    start = time.monotonic()
    actual = assess(packet["evidence"])
    action = {"satisfied": "retain", "defect": "block and reproduce", "test_gap": "request test",
              "deferred": "evaluate at owner", "unverified": "request evidence"}[actual]
    return {"id": packet["id"], "subject": packet["subject"], "actual": actual, "action": action,
            "seconds": time.monotonic() - start, "usage": None, "evidence": json.dumps(packet["evidence"])}


def main(argv):
    parser = argparse.ArgumentParser(prog="check_probe.py --m2", description=__doc__)
    parser.add_argument("mode", choices=("baseline", "assess", "inputs", "observed", "score"),
                        help="export historical decisions, export requirements with or without later observations, "
                             "or score a complete set of JSONL decisions on stdin")
    args = parser.parse_args(argv)
    try:
        data = load(DATA / "evidence.json")
        answers = load(DATA / "expectations.json")
        index = unique((case["id"], case) for case in cases(data, answers))
        if len(index) != 30:
            raise ValueError(f"M2 v1 requires 30 decisions, found {len(index)}")
        if args.mode == "score":
            return 0 if report(score(index, sys.stdin)) else 1
        if args.mode == "baseline":
            report(list(baseline(index, data, load(DATA / "history.json"))))
        else:
            for case in index.values():
                packet = inputs(case, args.mode in ("observed", "assess"))
                print(json.dumps(replay(packet) if args.mode == "assess" else packet))
    except (ValueError, KeyError, TypeError, OSError, OverflowError) as err:
        parser.error(str(err))
    return 0
