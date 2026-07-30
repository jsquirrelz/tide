---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 15
subsystem: system-loop-live-proof
tags: [billable-proof, shadow-pair, promotion, rollback, sys-01, plan-rung]
status: complete
requires:
  - 57-16/57-17/57-18 (branch-isolation gap closure)
  - 57-19..57-23 (winner-integration + shadow-pair defect closures)
provides:
  - "The plan rung PROMOTED: Levels.plan.image flipped to the LangGraph image via the operator-approved SYS-01 path, proven by a real post-promotion dispatch, with exact-PreviousValue rollback proven live"
  - ".planning/phases/57-.../57-15-rung1-billable-proof/ — the operator-approved evidence bundle (check_promotion.py-asserted)"
  - "Three same-arc root fixes landed with regression tests: CLI worktree child-CRD lift (de11ef3e), pod-side shadow floor evidence (39c3596b..9b45abb1), ordinary-planner worktree gate (5c45630a)"
affects:
  - "Phase 57.1 — carries the phase/milestone/project rungs; MUST read the levelOverrideKey blast-radius note (this flip also routes phase-level dispatch to Levels.Plan)"
key-files:
  created:
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/check_promotion.py
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/RESULT.md
    - cmd/tide-langgraph-verifier/verifier/shadow_evidence.py
    - internal/subagent/anthropic/childcrd_worktree_lift_test.go
  modified:
    - internal/subagent/anthropic/subagent.go
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/evaluator_prompt.go
    - internal/subagent/common/templates/system_shadow.tmpl
    - internal/dispatch/podjob/jobspec.go
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/Dockerfile
    - cmd/manager/main.go
decisions:
  - "D-04/D-05 honored: five laps, zero incumbent-stays outcomes, every non-clearing lap routed to a root-fix (7 defects total across the arc), floor never relaxed"
  - "Evidence gathering moved INTO the evaluator pod (size×locality rule): the manager structurally cannot read project-namespace PVCs — the #11/#12 lesson re-confirmed at a fourth surface"
  - "D-G1's write-capability discriminant (Rung != \"\") now gates all FOUR sites incl. the LangGraph image's worktree pre-step and post-loop commit"
metrics:
  duration: "~1 session (laps 4+5 + three root fixes + promotion/rollback proof)"
  cost: "29¢ tracked on the final cluster (~$1.2 across all 5 laps); caps never hit"
  completed: "2026-07-30"
---

# Phase 57 Plan 15: The Plan Rung's Billable Promotion — Summary

**The plan rung is PROMOTED and proven.** A real billable N=2 shadow-pair ran on the
production tier (`claude-sonnet-4-6`), the floor-semantics judge returned **APPROVED
(0 findings)** on real evidence, the operator explicitly approved at the SYS-01 park
("Approved", 2026-07-30), `Levels.plan.Image` flipped live to
`ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, a REAL post-promotion plan-level
dispatch ran on the promoted image and emitted 2 schema-constrained children, rollback
restored the exact recorded `PreviousValue` live, and the cluster was re-promoted (the
evaluator independently APPROVED a second time) before teardown. All headline claims
are machine-asserted by `check_promotion.py` (PASS, approval path), not prose.

## The arc: 5 laps, 7 defects, every one root-fixed

This plan's standing rule — every loop-closing path gets a live billable proof —
earned its keep 7 times. Laps 1–3 (prior sessions): LangGraph recursion crash (→57-20),
attempt-count race (→57-21), reporter name collision + evaluator child-count blindness
(→57-22/23). This session's laps 4–5 surfaced and root-fixed three more, each invisible
until the previous fix unmasked the next shipped-path surface:

5. **Winner-carrier envelope-only read** (lap 4, 38¢): the CLI quorum winner's
   git-committed children were invisible to `--winner-carry --require-children` →
   `WinnerCarriedNothing` on every plan-rung pair. Fix: the CLI sibling's envelope
   assembler lifts worktree-committed `children/*.json` into `ChildCRDs`
   (`de11ef3e` + Dockerfile guard `959c5b73`, TDD).
6. **Manager-side cross-namespace evidence read** (lap 5 first evaluator run): the
   floor prompt claimed 0/0 children while both envelopes carried 2 —
   `FilesystemEnvelopeReader` in the manager reads the tide-system PVC, never the
   project's. Fix: deterministic pod-side pre-step (`shadow_evidence.py`) reads both
   siblings' envelopes off the PVC the evaluator pod mounts; sibling UIDs cross via
   Job env vars; manager-side reader deleted (`39c3596b`..`9b45abb1`).
7. **Ordinary-planner worktree gate** (Task 3's post-promotion dispatch — the first
   ordinary-planner run this image ever had): `ensure_worktree` gated on
   `role=="planner"` alone → every rung-less planner died on "empty branch". Fix:
   D-G1's `env.rung` gate on both worktree steps (`5c45630a`, 185/185).

Defect #7 is the exact class the post-promotion-dispatch requirement exists to catch:
a promotion verified only by reading a CRD field would have shipped an image that
crashes on every ordinary plan-level dispatch.

## Firsts this plan proved end-to-end

- First lap where the reduce reached `Succeeded` with a real winner-carry: the
  winner's decomposition materialized as real Task CRDs under the Plan, which then
  dispatched (stub) and integrated their branches.
- First legitimate floor verdict (APPROVED on real evidence) — reproduced twice.
- First operator-approved promotion through `tide approve --system`, first live
  rollback to an exact recorded `PreviousValue`, first post-promotion dispatch on a
  promoted config.

## Task Commits

1. **Task 1 (billable lap + evidence)** — `c9e00414`/`e160e9f8` (lap 4), `6494993c` (lap 5)
2. **Task 2 (operator decision)** — recorded in RESULT.md (this commit)
3. **Task 3 (promotion/rollback proof)** — this commit (bundle + check_promotion.py)
4. **Root fixes** — `87fbdafc`/`de11ef3e` (lift), `959c5b73` (Dockerfile),
   `39c3596b`/`c9b5bc67`/`73d1e113`/`9b45abb1` (pod-side evidence), `5c45630a` (rung gate)

## Verification

- `check_promotion.py`: **PASS (approval path)** — criteria (a)–(f) machine-asserted
- Plan Task-1 automated verify: PASS (`verdict APPROVED children 2 baseline tide/wt-57b44acc-…`)
- `make test-langgraph-verifier`: 185/185 · `go build ./...` + `go vet` clean ·
  systemloop/podjob/anthropic/claude-subagent/dispatch suites green · `make lint`: 0 issues
- Secret scan of the committed bundle: 0 matches
- Cluster `tide-test` deleted; `kind get clusters` → "No kind clusters found"

## Handoff to Phase 57.1

The phase, milestone, and project rungs remain. The `levelOverrideKey` note is
load-bearing: this flip already routes phase-level dispatch through `Levels.Plan` (=
the LangGraph image), but 57.1 still owes the phase rung its own evidence + approval.
The fixture is rung-parameterized (three values change); the shadow-evidence pre-step,
winner-carry, and worktree-lift paths proven here apply to every remaining rung.

## Self-Check: PASSED

- FOUND: 57-15-rung1-billable-proof/{RESULT.md,check_promotion.py,floor-verdict.json,baseline-ref-applied.txt,promotion-record.txt,promotion-values.json,levels-after-promotion.txt,image-after-promotion.txt,post-promotion-dispatch.log,post-promotion-children/,rollback.txt,image-after-rollback.txt,levels-final.txt,COST.md}
- check_promotion.py exit 0 · commits verified in git log · cluster teardown confirmed
