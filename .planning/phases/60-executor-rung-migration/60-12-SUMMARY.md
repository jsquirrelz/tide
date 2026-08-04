---
phase: 60-executor-rung-migration
plan: 12
subsystem: infra
tags: [langgraph, verifier, system-loop, gate-dominance, kind, billable-proof]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: task-rung shadow-pair fixture (60-06), executor-floor evidence pre-step (60-05), WR-01 staged-copy gate fix (60-07 review), GOCACHE read-only-rootfs fix (60-11)
provides:
  - Structural (code-enforced) executor-floor gate-command dominance, closing the relap-5 fabricated-PASS gap
  - A fresh billable confirmation lap proving the gate axis genuinely reads PASS on the hardened image
  - Both Phase 60 human-verification items closed with recorded evidence
affects: [60-executor-rung-migration verification/milestone close, any future SystemExperiment executor-floor evaluator work]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Structural gate-command dominance on the SystemExperiment floor path: capture the deterministic result once, downgrade the LLM verdict code-side, never trust prompt-level 'FAIL dominates' framing alone"
    - "Bounded stdout audit line + summary annotation as a dual, independently-recoverable durable record of a captured deterministic evidence value"

key-files:
  created:
    - .planning/phases/60-executor-rung-migration/60-07-billable-proof/confirm-lap/RESULT.md
  modified:
    - cmd/tide-langgraph-verifier/verifier/executor_evidence.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
    - .planning/phases/60-executor-rung-migration/deferred-items.md
    - .planning/phases/60-executor-rung-migration/60-HUMAN-UAT.md

key-decisions:
  - "Dominance enforced in __main__.py's env.level=='system' branch via a new _apply_executor_floor_gate_dominance helper, mirroring _assemble_verdict's existing Task-loop command-dominance rather than inventing a parallel mechanism"
  - "Controller-side backstop deferred (would need a new EnvelopeOut/GateDecision wire-schema field) per the operator's own pre-recorded 'only if no new wire schema' gate — recorded in deferred-items.md, not built"
  - "Confirm-lap is evidence-only: no tide approve --system, no promotion — the operator's existing prior approval (relap-5 + Task 2 flip/rollback) stands unmodified"

patterns-established:
  - "Pattern: RED-first structural-dominance tests inject the captured deterministic evidence by monkeypatching the pre-step function's return value, isolating verdict-assembly logic from the worktree/subprocess machinery already covered by narrower unit tests"

requirements-completed: [MIG-05]

# Metrics
duration: ~70min
completed: 2026-08-04
---

# Phase 60 Plan 12: Structural Gate Dominance + Confirmation Lap Summary

**Made the executor-floor gate-command dominance code-enforced (not prompt-only) and proved it live: a fresh billable lap on the hardened image returned APPROVED with a genuine PASS gate result and a non-empty evaluator pod log — closing both Phase 60 human-verification items.**

## Performance

- **Duration:** ~70 min
- **Started:** 2026-08-04T08:07:54-04:00 (worktree base commit)
- **Completed:** 2026-08-04T09:13:30-04:00
- **Tasks:** 2
- **Files modified:** 4 code/test files + 2 planning docs; 1 new evidence directory (23 files)

## Accomplishments

- Closed the relap-5 defect class structurally: an executor-floor `level=='system'` verdict can no longer be a fabricated APPROVED narrated over a deterministic gate result that could only have read FAIL/unavailable — `_apply_executor_floor_gate_dominance` forces it down to REPAIRABLE (or keeps it BLOCKED) whenever the captured candidate gate result isn't exactly `"PASS"`.
- Made the captured gate result durably auditable in TWO independent places: the floor verdict's own `summary` annotation (`[gate-command: candidate=... reference=...]`) and a new bounded stdout line on the evaluator pod — relap-5's own evaluator pod log was 0 bytes; this lap's was 92 bytes and recorded `candidate=PASS reference=PASS`.
- Ran a fresh billable N=2 task-rung floor lap on the hardened image: both siblings committed byte-identical real diffs, the quorum reduce converged, and the floor evaluator returned `APPROVED, 0 findings` with the gate axis genuinely PASS (not narrated) — $0.45 spent, well under the $5 cap.
- Verified live, not just unit-tested, that the hardened code is actually baked into the image that ran the lap (pre-spend gate extracted and grepped the in-image `executor_evidence.py`/`__main__.py`).
- Updated `60-HUMAN-UAT.md`: both previously-`[pending]` items are now `[confirmed]`/`[shipped]` with recorded rationale and evidence pointers.

## Task Commits

1. **Task 1: Structurally enforce deterministic-FAIL-dominance on the executor-floor verdict path (RED-first)** - `d234b6c6` (feat)
2. **Task 2: Confirmation lap — fresh billable N=2 task-rung floor lap on the hardened image** - `7a3e0966` (docs)

**Plan metadata:** (this commit, pending) — docs: complete plan

_Note: Task 1 is TDD-flavored (RED confirmed via a temporary local revert-and-restore cycle around a single `pytest -k` run, not separate RED/GREEN commits — the plan's own `<task type="auto" tdd="true">` framing didn't require split commits, and the executor's TDD protocol's RED-then-GREEN discipline was honored via the git-apply/pytest sequence documented in the commit message)._

## Files Created/Modified

- `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` — `substitute_executor_evidence` now returns `(prompt, ExecutorFloorGateEvidence | None)`, capturing the raw candidate/reference gate result exactly once per sibling (no re-run of the gate subprocess)
- `cmd/tide-langgraph-verifier/verifier/__main__.py` — new `_apply_executor_floor_gate_dominance` + `_executor_floor_gate_audit_line` helpers, wired into the `env.level=='system'` verdict-emission branch; new stdout audit line
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py` — mechanical unpack of the new tuple return at all 19 call sites, plus targeted capture assertions on the PASS and FAIL-never-PASS paths
- `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py` — 3 new end-to-end dominance tests (RED-confirmed, then GREEN): forced-downgrade, BLOCKED-stays-BLOCKED, PASS-preserved negative test
- `.planning/phases/60-executor-rung-migration/deferred-items.md` — records the deferred controller-side backstop and its new-wire-schema rationale
- `.planning/phases/60-executor-rung-migration/60-07-billable-proof/confirm-lap/` — 23-file live evidence bundle (pre-spend gate, sibling branches, evaluator envelope/findings/pod-log, budget, watcher log, full RESULT.md narrative)
- `.planning/phases/60-executor-rung-migration/60-HUMAN-UAT.md` — both items resolved, frontmatter `status: complete`

## Decisions Made

- Mirrored the existing `_assemble_verdict` Task-loop command-dominance shape for the new executor-floor dominance helper rather than inventing a parallel mechanism — same "pulls down, never up" semantics, same Finding shape.
- Deferred the controller-side (Go) backstop cross-check rather than building it: it would require a new field on the `EnvelopeOut`/`GateDecision` wire contract (crossing the Go↔Python golden-fixture seam), which the operator's own prior decision explicitly gated out-of-scope for this plan ("include it only if it doesn't require new wire schema; if it does, document as deferred").
- Kept the confirm-lap strictly evidence-only per the plan's hard rule: no `tide approve --system`, no promotion — even though the verdict came back cleanly APPROVED, the operator's existing prior approval stands and this lap only adds corroborating evidence.

## Deviations from Plan

None — plan executed exactly as written. The plan-checker correction in `<parallel_execution>` (Task 2's "Reuse check_promotion.py unchanged" not applicable to this evidence-only lap) was honored: `check_promotion.py` was not run, and its inapplicability is noted in `confirm-lap/RESULT.md`'s own "Plan-checker correction applied" section.

## Issues Encountered

- `go test ./internal/systemloop/...` initially failed with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory` — not a code defect; the plan's literal verify command omits the `KUBEBUILDER_ASSETS` env wiring `make test`/`make test-int-fast` normally provide. Resolved locally by running `make setup-envtest` and exporting `KUBEBUILDER_ASSETS` as an ABSOLUTE path (a relative path fails because `go test` executes with cwd set to the package directory, not the repo root) — confirmed GREEN (16.9s, matching the phase's own recorded baseline). No files changed; purely a local environment-invocation detail.
- The CLI sibling's real dispatch (s0) took noticeably longer this lap (~8 min from container start to Succeeded) than relap-5's own laps — no error signals observed (readiness-probe warnings against the credproxy sidecar's loopback-only listener are a known, non-fatal, cosmetic pattern across every lap in this ladder); both siblings ultimately succeeded with byte-identical real diffs.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

Both Phase 60 human-verification items (`60-VERIFICATION.md`'s SC3 clearance-integrity and the structural-dominance gap) are closed with recorded evidence. `60-HUMAN-UAT.md` carries `status: complete`. Phase 60 (Executor Rung Migration, MIG-05) is ready for milestone-level closeout — no further gap-closure plans are anticipated for this phase. `tide-test` kind cluster torn down; no cluster state or spend left running.

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-04*

## Self-Check: PASSED

- All 8 claimed files (4 code/test, 2 planning docs, RESULT.md, this SUMMARY.md) verified present via `[ -f ... ]`.
- Both claimed commits (`d234b6c6`, `7a3e0966`) verified present via `git log --oneline --all | grep`.
