#!/usr/bin/env python3
"""Plan 57.1-04 Task 3 — machine checker for the promotion flip and the
exact-PreviousValue rollback (copied from 57-15's check_promotion.py and
adjusted for the phase rung's evidence paths + ADDED the phase-rung
same-value confirmation criterion per the plan's own Task 3 action text:
reads ONLY captured files in this directory, exits non-zero on any failure.
Prose in RESULT.md is not evidence for the flip or the rollback; this is.

Criteria (from 57.1-04-PLAN.md Task 3 acceptance):
  (a) RESULT.md records an approval or a rejection and contains no "stays CLI"
  (b) on approval: image-after-promotion.txt == promotion-values.json.new_value
      == candidate-target-image.txt  (two independent sources)
  (c) levels-after-promotion.txt (raw yaml) contains that same ref
  (d) post-promotion-dispatch.log contains that same ref AND a SUCCEEDED dispatch
  (e) image-after-rollback.txt == promotion-values.json.previous_value, with
      null matching ONLY the literal "<unset>" and "" matching ONLY an empty line
  (f) rollback.txt does NOT carry the promoted ref on the plan.image line
  (g) on rejection: (b)-(f) skipped; RESULT.md must name a failing criterion
  (h) PHASE-RUNG ADDITION: if image-before-promotion.txt == promotion-values.json.new_value,
      RESULT.md MUST disclose "same-value confirmation" and new_value == previous_value
      is EXPECTED (not a failure) for this rung. If image-before-promotion.txt !=
      new_value, this is a genuine transition ON THIS EVIDENCE RUN and the
      same-value criterion does not apply — RESULT.md must instead record
      which case held (disclosed explicitly, not silently assumed).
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

    # (e) rollback restored the EXACT recorded PreviousValue (null-vs-empty strict)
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
        if rollback_line != previous_value:
            fail(f"(e) image-after-rollback {rollback_line!r} != previous_value {previous_value!r}")

    # (f) the raw rollback yaml no longer carries the promoted ref on the plan image line
    rollback_yaml = read("rollback.txt")
    for line in rollback_yaml.splitlines():
        if re.search(r"^\s*image:", line) and new_value and new_value in line:
            # Only the subagent.levels.plan block matters, but the promoted ref
            # appearing on ANY spec image line post-rollback is a failed restore.
            fail(f"(f) rollback.txt still carries the promoted ref on an image line: {line.strip()}")

    # (h) PHASE-RUNG ADDITION: same-value confirmation vs. genuine transition
    before_raw = read("image-before-promotion.txt")
    before = before_raw.strip()
    if not before_raw:
        fail("(h) image-before-promotion.txt missing or empty — cannot classify same-value vs transition")
    elif before == new_value:
        # This IS the expected steady-state shape in a persistent production
        # cluster where the plan rung already promoted the shared Levels.plan
        # slot: new_value == previous_value == the LangGraph ref. Disclosure
        # is mandatory, and new_value == previous_value is EXPECTED here, not
        # a contradiction of (e)'s strict check above (both sides already
        # equal the same ref by construction in that case).
        if "same-value confirmation" not in result:
            fail('(h) image-before-promotion.txt == new_value but RESULT.md does not disclose "same-value confirmation"')
    else:
        # Genuine transition ON THIS EVIDENCE RUN (e.g. a fresh, never-
        # previously-promoted kind cluster, as opposed to a persistent
        # production cluster where 57-15's plan-rung promotion already
        # landed). The same-value criterion does not apply; RESULT.md must
        # say so explicitly rather than silently assume the persistent-
        # cluster framing.
        if "genuine transition" not in result and "genuine CLI" not in result.lower().replace("→", "-").replace("->", "-"):
            fail('(h) image-before-promotion.txt != new_value (a genuine transition on this evidence run) but RESULT.md does not disclose which case held')

else:  # rejection path
    # (g) a named failing criterion must appear
    if not re.search(
        r"(?i)(schema validity|decomposition faithfulness|dependency coherence|catastrophic regression)",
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
