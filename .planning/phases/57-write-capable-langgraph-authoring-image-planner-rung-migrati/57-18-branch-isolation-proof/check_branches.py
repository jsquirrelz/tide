#!/usr/bin/env python3
"""check_branches.py — plan 57-18 Task 1's gating checker.

Reads ONLY the captured files in this directory (never live cluster state)
and asserts the plan's required branch-isolation invariants. Exits non-zero
on any failure, printing which assertion failed and why.

Per this plan's own scope stop, a failure here is an ACCEPTABLE outcome to
report (a BLOCKED floor verdict / an honest "not yet proven" is fine) — the
one thing this script must never do is report PASS on evidence that does not
actually satisfy the assertions.
"""
from __future__ import annotations

import json
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent

FAILURES: list[str] = []


def fail(msg: str) -> None:
    FAILURES.append(msg)


def read(name: str) -> str:
    p = HERE / name
    if not p.exists():
        fail(f"missing required artifact: {name}")
        return ""
    return p.read_text(encoding="utf-8")


def main() -> int:
    branches_txt = read("branches.txt")
    sibling_uids_txt = read("sibling-uids.txt")

    # (a) at least two DISTINCT tide/wt-<uid> refs in branches.txt
    wt_refs = sorted(set(re.findall(r"tide/wt-[0-9a-fA-F-]{36}", branches_txt)))
    if len(wt_refs) < 2:
        fail(f"branches.txt shows fewer than 2 distinct tide/wt-<uid> refs: {wt_refs}")

    # (b) each of those UIDs appears in sibling-uids.txt
    for ref in wt_refs:
        uid = ref.removeprefix("tide/wt-")
        if uid not in sibling_uids_txt:
            fail(f"UID {uid} (from {ref}) does not appear in sibling-uids.txt")

    # (c) each branch's git log section shows at least one commit
    # branches.txt format: "=== git log --oneline -5 <ref> ===\n<log lines>\n\n"
    sections = re.split(r"=== git log --oneline -5 (\S+) ===\n", branches_txt)
    # sections[0] is preamble; then alternating (ref, log_block)
    log_by_ref: dict[str, str] = {}
    for i in range(1, len(sections), 2):
        ref = sections[i]
        block = sections[i + 1] if i + 1 < len(sections) else ""
        log_by_ref[ref] = block.strip()

    empty_wt_branches = []
    for ref in wt_refs:
        block = log_by_ref.get(ref, "")
        lines = [l for l in block.splitlines() if l.strip()]
        # A branch with ZERO new commits still shows the run branch's own
        # tip commits (git log walks the whole ref, not a diff) — so an
        # empty-commit sibling branch is NOT distinguishable from a
        # committed one by "log is non-empty" alone. This checker compares
        # each sibling branch's log against the shared run branch's log: if
        # they are byte-identical, the sibling added nothing of its own.
        if not lines:
            empty_wt_branches.append(ref)

    run_ref_match = re.search(r"tide/run-\S+", branches_txt)
    run_block = ""
    if run_ref_match:
        run_ref = run_ref_match.group(0)
        run_block = log_by_ref.get(run_ref, "").strip()

    no_own_commit_branches = []
    for ref in wt_refs:
        block = log_by_ref.get(ref, "").strip()
        if not block:
            continue
        if run_block and block == run_block:
            no_own_commit_branches.append(ref)

    if empty_wt_branches:
        fail(f"branches with NO git log captured at all: {empty_wt_branches}")
    if no_own_commit_branches:
        fail(
            "sibling branch(es) carry ZERO commits of their own (log is "
            f"byte-identical to the shared run branch): {no_own_commit_branches}"
        )

    # (d) both in-sibling-{0,1}.json decode with rung == "plan"
    for n in (0, 1):
        fname = f"in-sibling-{n}.json"
        raw = read(fname)
        if not raw:
            continue
        try:
            doc = json.loads(raw)
        except json.JSONDecodeError as exc:
            fail(f"{fname} does not decode as JSON: {exc}")
            continue
        if doc.get("rung") != "plan":
            fail(f"{fname}: rung == {doc.get('rung')!r}, want 'plan'")

    # (e) baseline-ref.txt's third line equals "tide/wt-" + its second line,
    #     and that exact ref appears in branches.txt with >= 1 own commit.
    baseline_path = HERE / "baseline-ref.txt"
    if not baseline_path.exists():
        fail("missing required artifact: baseline-ref.txt")
    else:
        lines = baseline_path.read_text(encoding="utf-8").strip().splitlines()
        lines = [l.strip() for l in lines if l.strip() and not l.strip().startswith("#")]
        if len(lines) < 3:
            fail(
                "baseline-ref.txt does not carry 3 non-comment lines "
                f"(task name, uid, ref) — got: {lines!r}"
            )
        else:
            task_name, uid, ref = lines[0], lines[1], lines[2]
            want_ref = f"tide/wt-{uid}"
            if ref != want_ref:
                fail(f"baseline-ref.txt line 3 {ref!r} != 'tide/wt-' + line 2 ({want_ref!r})")
            elif ref not in wt_refs:
                fail(f"baseline-ref.txt's ref {ref!r} does not appear in branches.txt at all")
            elif ref in no_own_commit_branches or ref in empty_wt_branches:
                fail(
                    f"baseline-ref.txt's ref {ref!r} exists but carries NO commit of its "
                    "own -- handing this to 57-15 would give the production-tier "
                    "evaluator a vacuous baseline"
                )

    if FAILURES:
        print("check_branches.py: FAIL")
        for f in FAILURES:
            print(f"  - {f}")
        return 1

    print("check_branches.py: PASS")
    print(f"  sibling branches: {wt_refs}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
