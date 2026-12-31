"""Offline M2 scoring and reduced reproductions. No model, cluster or private checkout."""

import json
import subprocess
import sys
import unittest
from pathlib import Path

import m2_probe


HERE = Path(__file__).resolve().parent


def run(*args, rows=None):
    return subprocess.run(
        [sys.executable, "-B", str(HERE / "check_probe.py"), "--m2", *args],
        input="".join(json.dumps(row) + "\n" for row in rows or []),
        text=True, capture_output=True, timeout=15,
    )


def output(result):
    if result.returncode:
        raise AssertionError(result.stderr)
    return [json.loads(line) for line in result.stdout.splitlines()]


class M2Replay(unittest.TestCase):
    def test_handoff_approval_and_false_command_blocker(self):
        rows = {r["id"]: r for r in output(run("baseline"))}
        handoff = rows["A12-handoff/delayed_truncate"]
        self.assertEqual((handoff["subject"], handoff["taskVerdict"]), ("813a3771", "APPROVED"))
        self.assertEqual(handoff["expected"], "defect")
        self.assertIsNone(handoff["actual"])  # no finding about delayed truncation
        self.assertIsNone(rows["A12.next-handoff/delayed_evidence"]["taskVerdict"])
        commands = rows["K5.commands"]
        self.assertEqual((commands["expected"], commands["actual"]), ("satisfied", "defect"))
        self.assertEqual(commands["taskVerdict"], "REPAIRABLE")

    def test_replay_supplied_observations(self):
        decisions = output(run("assess"))
        self.assertEqual(len(output(run("score", rows=decisions))), 30)
        evidence = {"facts": {"approved": ["a", "b"]}, "commandExits": [0, 0], "commandDigests": ["b", "a"]}
        self.assertEqual(m2_probe.assess(evidence), "unverified")
        self.assertEqual(m2_probe.assess({}), "unverified")
        self.assertEqual(m2_probe.assess({"result": "skipped"}), "unverified")

    def test_stable_baseline(self):
        baseline = run("baseline")
        first = output(baseline)
        self.assertEqual(first, output(run("baseline")))
        self.assertEqual(len(first), 30)
        self.assertEqual(len({r["id"] for r in first}), 30)
        self.assertEqual(sum(r["expected"] == "defect" for r in first), 14)
        counts = json.loads(baseline.stderr)
        self.assertEqual((counts["correct"], counts["incorrect"], counts["unassessed"]), (2, 7, 21))
        self.assertEqual(counts["approvalsWithFailedProbes"], ["3513991c", "753823ac", "c90763c7"])

    def test_fixture_mismatch_is_an_error(self):
        for mutation in ("missing", "duplicate", "unknown", "wrong subject", "ignored", "missing review"):
            with self.subTest(mutation):
                data = m2_probe.load(m2_probe.DATA / "evidence.json")
                labels = m2_probe.load(m2_probe.DATA / "expectations.json")
                affected = labels["probes"]["delayed_truncate"]["defect"]
                if mutation == "missing":
                    affected.pop()
                elif mutation == "duplicate":
                    affected.append(affected[0])
                elif mutation == "unknown":
                    affected.append("absent")
                elif mutation == "wrong subject":
                    data["probes"]["storage"]["subject"] = "ffffffff"
                elif mutation == "ignored":
                    data["probes"]["storage"]["tests"]["identical_retry_preserves_prefix"] = "ignored"
                else:
                    data["reviews"].pop()
                with self.assertRaises((ValueError, KeyError)):
                    list(m2_probe.cases(data, labels))
        with self.assertRaises(ValueError):
            json.loads('{"id": 1, "id": 2}', object_pairs_hook=m2_probe.unique)

    def test_recorded_results_and_independent_labels_agree(self):
        observed = {row["id"]: row["evidence"] for row in output(run("observed"))}
        for row in output(run("baseline")):
            facts = observed[row["id"]]
            if "test" in facts:
                self.assertEqual(row["expected"], {"ok": "satisfied", "FAILED": "defect"}[facts["result"]])
        self.assertEqual(observed["K5.commands"]["commandExits"], [0, 0])
        self.assertEqual(len(set(observed["K5.commands"]["commandDigests"])), 2)

    def test_inputs_do_not_disclose_verdict_or_later_evidence(self):
        original = output(run("inputs"))
        observed = output(run("observed"))
        self.assertEqual(len(original), 30)
        for before, after in zip(original, observed, strict=True):
            self.assertEqual(set(before), {"id", "subject", "requirement"})
            self.assertTrue(after.pop("evidence"))
            self.assertEqual(before, after)

    def test_scorer_rejects_invalid_submissions_and_detects_inversion(self):
        # An oracle submission exercises the scoring boundary only.
        rows = [dict(id=r["id"], subject=r["subject"], actual=r["expected"], evidence="control",
                     action="score control", seconds=0, usage=None) for r in output(run("baseline"))]
        self.assertEqual(len(output(run("score", rows=rows[::-1]))), 30)
        first = rows[0]
        for bad in (rows[1:], rows + [first], [dict(first, id="alien"), *rows[1:]],
                    [dict(first, subject="ffffffff"), *rows[1:]], [dict(first, actual="APPROVED"), *rows[1:]]):
            result = run("score", rows=bad)
            self.assertEqual(result.returncode, 2, result.stderr)
            self.assertEqual(result.stdout, "")
        case = next(r for r in rows if r["id"] == "A12-handoff/delayed_truncate")
        case["actual"] = "satisfied"
        result = run("score", rows=rows)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(json.loads(result.stderr)["incorrect"], 1)
        case["actual"] = "timeout"
        result = run("score", rows=rows)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(json.loads(result.stderr)["byExpectedClass"]["defect"], {"defect": 13, "timeout": 1})


class M2Behavior(unittest.TestCase):
    """Reduced controls for the five pass-to-fail transitions. No private source required."""

    def setUp(self):
        self.probes = m2_probe.load(m2_probe.DATA / "evidence.json")["probes"]

    def compare(self, before, after, test, old_result, new_result):
        old, new = self.probes[before], self.probes[after]
        self.assertEqual(old["probeSHA256"], new["probeSHA256"])
        self.assertEqual((old["tests"][test], new["tests"][test]), ("ok", "FAILED"))
        self.assertTrue(old_result)
        self.assertFalse(new_result)

    def test_writer_handoff(self):
        # Split at the lock boundary so the successor always commits before the old writer resumes.
        def delayed(operation, check_before_lock):
            owner, rows, evidence = "A", [1], []
            allowed = owner == "A"
            owner = "B"
            rows.append(2)
            if not check_before_lock:
                allowed = owner == "A"
            if allowed:
                if operation == "delayed_truncate":
                    rows.pop()
                else:
                    evidence.append(1)
                result = "Ok(())"
            else:
                result = "Err(SecondWriter)"
            return result, rows, max(rows), evidence

        for operation in ("delayed_truncate", "delayed_evidence"):
            before, after = delayed(operation, False), delayed(operation, True)
            required = ("Err(SecondWriter)", [1, 2], 2, [])
            self.compare("A11-handoff", "A12-handoff", operation, before == required, after == required)
            for key, (result, rows, watermark, evidence) in [("A11-handoff", before), ("A12-handoff", after)]:
                trim = str(operation == "delayed_truncate").lower()
                observation = f"HANDOFF trim={trim} result=({result}, {len(rows)}, {watermark}, {len(evidence)})"
                self.assertIn(observation, self.probes[key]["observations"])

    def test_zero_change_and_zero_result(self):
        def levels(delete_on_zero_delta):
            book = {"bid": 2500000}
            sizes = []
            for delta in (0, -2500000):
                if "bid" not in book:
                    break
                book["bid"] += delta
                if book["bid"] == 0 or (delete_on_zero_delta and delta == 0):
                    del book["bid"]
                sizes.append(book.get("bid"))
            return sizes == [2500000, None]

        self.compare("K6.1-levels", "K6.2-levels", "zero_change_preserves_size_zero_result_removes",
                     levels(False), levels(True))

    def test_sequence_scope(self):
        def second_snapshot(sequence, per_ticker):
            tracker = {"X" if per_ticker else "subscription": 100}
            last = tracker.get("Y" if per_ticker else "subscription")
            if last is None or sequence == last + 1:
                return "apply"
            return "conflict" if sequence == last else "gap"

        for n, expected, test in [(100, "conflict", "different_ticker_same_sequence_is_conflict"),
                                  (102, "gap", "different_ticker_skipped_sequence_is_gap")]:
            self.compare("K6.2-sequence", "K6.3-sequence", test,
                         second_snapshot(n, False) == expected, second_snapshot(n, True) == expected)
        self.assertEqual(second_snapshot(101, False), "apply")
