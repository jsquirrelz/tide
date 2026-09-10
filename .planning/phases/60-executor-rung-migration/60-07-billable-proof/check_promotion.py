#!/usr/bin/env python3
"""Plan 60-07 Task 3 — machine checker for the task rung's promotion flip and
the exact-PreviousValue rollback (copied from 57.1-08's own
check_promotion.py, itself copied from 57.1-06's/57-15's, per this plan's own
instruction; evidence paths and the target level adjusted to "task" — the
ONE rung where levelOverrideKey("task")=="task" with NO level-offset:
Levels.task is the SAME config key an ordinary Task dispatch has always
resolved through (project.yaml pins it to the pre-promotion CLI image
directly, unlike the project/milestone/phase rungs' offset slots). Unlike
57.1-08's genuine-null-previousValue case, this rollback's previous_value is
a REAL, non-empty string (the pre-promotion CLI image ref) — criterion (e)'s
non-null/non-empty branch is what this rung exercises for the first time in
the ladder.

Prose in RESULT.md is not evidence for the flip or the rollback; this is.

Criteria (from 60-07-PLAN.md Task 3 acceptance):
  (a) RESULT.md records an approval or a rejection and contains no "stays CLI"
  (b) on approval: image-after-promotion.txt == promotion-values.json.new_value
      == candidate-target-image.txt  (two independent sources)
  (c) levels-after-promotion.txt (raw yaml) contains that same ref
  (d) post-promotion-dispatch.log contains that same ref and a SUCCEEDED dispatch
  (e) image-after-rollback.txt == promotion-values.json.previous_value, with
      null matching ONLY the literal "<unset>", "" matching ONLY an empty
      line, and any other string matching byte-for-byte (this rung's case:
      the pre-promotion CLI image ref)
  (f) rollback.txt does NOT carry the promoted ref on the task image line
  (g) on rejection: (b)-(f) skipped; RESULT.md must name a failing criterion
"""

import json
import re
import sys
from pathlib import Path

D = Path(__file__).resolve().parent
failures: list[str] = []


def fail(msg: str) -> None:
    failures.append(msg)


def read(name: str) -> str:
    p = D / name
    if not p.exists():
        fail(f"missing captured file: {name}")
        return ""
    return p.read_text()


result = read("RESULT.md")

# (a) decision recorded, no "stays CLI"
if not re.search(r"(?i)approv|reject", result):
    fail("(a) RESULT.md records no operator decision")
if "stays CLI" in result:
    fail('(a) RESULT.md contains the forbidden "stays CLI" outcome')

approved = bool(re.search(r'OPERATOR DECISION[^\n]*"Approved"', result))
rejected = bool(re.search(r"(?i)operator decision[^\n]*reject", result))

if not approved and not rejected:
    fail("(a) cannot classify the operator decision as approval or rejection")

if approved:
    values_raw = read("promotion-values.json")
    try:
        values = json.loads(values_raw) if values_raw else {}
    except json.JSONDecodeError as exc:
        fail(f"promotion-values.json unparseable: {exc}")
        values = {}
    new_value = values.get("new_value", "")
    previous_value = values.get("previous_value", "MISSING")

    after = read("image-after-promotion.txt").strip()
    target = read("candidate-target-image.txt").strip()

    # (b) flip matches the candidate's declared target via two independent sources
    if not new_value:
        fail("(b) promotion-values.json.new_value empty")
    if after != new_value:
        fail(f"(b) image-after-promotion {after!r} != new_value {new_value!r}")
    if after != target:
        fail(f"(b) image-after-promotion {after!r} != candidate target {target!r}")

    # (c) the raw live-yaml capture carries the same ref (sidecar cannot drift)
    levels_after = read("levels-after-promotion.txt")
    if new_value and new_value not in levels_after:
        fail("(c) levels-after-promotion.txt does not contain the promoted ref")

    # (d) the shipped path actually ran on it
    dispatch_log = read("post-promotion-dispatch.log")
    if new_value and new_value not in dispatch_log:
        fail("(d) post-promotion-dispatch.log does not contain the promoted ref")
    if "SUCCEEDED" not in dispatch_log:
        fail("(d) post-promotion-dispatch.log does not record a SUCCEEDED dispatch")

    # (e) rollback restored the EXACT recorded PreviousValue (null/empty/real-string strict)
    rollback_img_raw = read("image-after-rollback.txt")
    rollback_line = rollback_img_raw.splitlines()[0] if rollback_img_raw.splitlines() else ""
    if previous_value is None:
        if rollback_line != "<unset>":
            fail(f'(e) previous_value null must restore as literal "<unset>", got {rollback_line!r}')
    elif previous_value == "":
        if rollback_line != "":
            fail(f"(e) previous_value empty-string must restore as an empty line, got {rollback_line!r}")
    elif previous_value == "MISSING":
        fail("(e) promotion-values.json carries no previous_value key")
    else:
        # This rung's expected case: a real, non-empty previous_value (the
        # pre-promotion CLI image ref pinned in project.yaml) — the first
        # rung in the ladder to exercise this branch (57.1-04/06/08 and
        # 57-15 all rolled back to null/unset).
        if rollback_line != previous_value:
            fail(f"(e) image-after-rollback {rollback_line!r} != previous_value {previous_value!r}")

    # (f) the raw rollback yaml no longer carries the promoted ref on the task image line
    rollback_yaml = read("rollback.txt")
    for line in rollback_yaml.splitlines():
        if re.search(r"^\s*image:", line) and new_value and new_value in line:
            # Only the subagent.levels.task block matters, but the promoted ref
            # appearing on ANY spec image line post-rollback is a failed restore.
            fail(f"(f) rollback.txt still carries the promoted ref on an image line: {line.strip()}")

else:  # rejection path
    # (g) a named failing criterion must appear
    if not re.search(
        r"(?i)(fixture_gate_command_result|tool_loop_observability|diff_functional_correctness"
        r"|tool-loop|commit-protocol|diff-correctness|tool-error recovery)",
        result,
    ):
        fail("(g) rejection recorded but RESULT.md names no failing floor criterion")

if failures:
    print("check_promotion: FAIL")
    for f in failures:
        print(f"  - {f}")
    sys.exit(1)

decision = "approval" if approved else "rejection"
print(f"check_promotion: PASS ({decision} path)")
