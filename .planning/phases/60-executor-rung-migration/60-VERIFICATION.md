---
phase: 60-executor-rung-migration
verified: 2026-08-04T13:30:00Z
status: passed
score: 3/3 must-haves verified
overrides_applied: 0
re_verification:
  previous_status: human_needed
  previous_score: "2/3 (SC3 machinery verified; SC3 clearance-integrity + structural gap routed to human)"
  gaps_closed:
    - "SC3 clearance integrity — the gating floor verdict now clears the diff-correctness MECHANICAL (gate) axis on a captured deterministic PASS (confirm-lap: candidate=PASS reference=PASS, durably recorded in evaluator-out.json AND a non-empty 92-byte pod log), not a fabricated narration."
    - "Structural-dominance gap — deterministic-FAIL-dominance is now code-enforced on the executor-floor path via _apply_executor_floor_gate_dominance (RED-first, 3 tests, proven live in-image), not prompt-only."
  gaps_remaining: []
  regressions: []
---

# Phase 60: Executor Rung Migration Verification Report

**Phase Goal:** The task-executor rung migrates to the LangGraph runtime last, gated on new agent-loop-quality eval dimensions built specifically for it — the hardest parity bet in the ladder, closed as a scheduled build item rather than an assumption.
**Verified:** 2026-08-04T13:30:00Z
**Status:** passed
**Re-verification:** Yes — after gap closure (plan 60-12; operator ruled "Harden and confirm" 2026-08-04)

## Re-verification Summary

The initial verification (2026-08-03) reported `human_needed`: SC1 and SC2 were fully verified and SC3's promotion machinery (flip + post-promotion dispatch + exact rollback) was proven live, but SC3's *clearance integrity* was compromised — the ONE gating floor verdict (relap-5, APPROVED/0-findings) had cleared the diff-correctness mechanical (gate) axis on a narration that contradicted its own deterministic evidence (the gate could only have read FAIL/unavailable, and relap-5's pod log was 0 bytes), while the underlying structural gap (deterministic-FAIL-dominance was prompt-encouraged only on the executor-floor path) let that slip through. Both were routed to the operator.

Gap plan 60-12 (merged `da70d1ba`; fix `d234b6c6`) closed both, verified this session against the codebase and evidence — not against SUMMARY claims:

1. **Structural hardening (code-verified).** `executor_evidence.substitute_executor_evidence` now returns the captured raw candidate/reference gate result (reused from the single `_run_gate_command_against_sibling` call, never re-run), and `__main__.py`'s new `_apply_executor_floor_gate_dominance` structurally downgrades APPROVED/REPAIRABLE → REPAIRABLE (BLOCKED stays BLOCKED) with an explicit `dimension="gate-command"`, `severity="blocker"` finding whenever the captured candidate gate result isn't exactly `"PASS"`; a genuine PASS is preserved untouched. Wired at `__main__.py:786` inside the `env.level=="system"` branch; returns the baseline decision unchanged for non-executor-floor system dispatches (mixed-fleet preserved). This mirrors the Task-loop verifier's existing `_assemble_verdict` command-dominance — the exact hardening item the prior human item 2 specified.
2. **RED-first tests (verified present + green).** Three new end-to-end tests in `test_verdict.py`: `..._forces_non_approved_on_red_candidate_gate`, `..._never_pulls_blocked_back_up`, `..._preserves_genuine_pass_approved`. Full suite 286 passed (up from 283) — I ran `make test-langgraph-verifier` this session.
3. **Live confirmation lap (evidence-verified).** A fresh N=2 task-rung floor lap on kind (HEAD `d234b6c6`, all 5 read-only probes re-run green, dominance-in-image grep confirming the fix is baked into the image that ran the lap) returned APPROVED/0-findings with the gate axis reading a genuine `candidate=PASS reference=PASS` — durably recorded code-side in `evaluator-out.json`'s summary AND a non-empty (92-byte) evaluator pod log. Because the audit annotation is appended *after* the LLM verdict is parsed, and dominance is now in the image, an APPROVED floor verdict now structurally guarantees the gate read PASS. No promotion applied (evidence-only; the operator's prior approval stands). $0.45 tracked spend, cluster torn down.

No regressions: the 60-12 wave touched only Python (`__main__.py`, `executor_evidence.py`, `test_verdict.py`, deferred-items.md) — zero Go changes, so the prior Go verification (systemloop, controller rung seams, podjob egress pin) stands.

## Goal Achievement

### Observable Truths (ROADMAP Success Criteria)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| SC1 | New eval dimensions (tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery) exist in the harness BEFORE the executor rung is judged | ✓ VERIFIED | `system_shadow_executor.tmpl` encodes all 4 named dimensions; built 60-03 (Wave 1), judged 60-07 (Wave 5). `RenderExecutorShadowFloorPrompt` + `TestRenderExecutorShadowFloorPrompt` pin it. Pod-side deterministic pre-step (`executor_evidence.py`) computes the mechanical halves — now also *captures* the gate result for structural dominance. systemloop Go tests green. |
| SC2 | The LangGraph executor writes a real git commit inside the pod via the existing two-tier git model, unchanged from the CLI executor's contract | ✓ VERIFIED | `commit.py` in-pod commit under TIDE agent identity; deterministic `commit_worktree` sole author (CR-01); `tide-push` keeps remote creds, task-rung branches never integrated (D-03). LIVE (confirm-lap): both siblings committed byte-identical real diffs (`3e41a21` CLI, `1afc297` LangGraph) on distinct `tide/wt-<uid>` branches, reduce converged. Read-only probes (a)(b)(c) confirm mount/credential/rootfs containment (ran this session). |
| SC3 | The executor rung promotes only after clearing the new eval dimensions against the CLI baseline via the Phase-55 promotion machinery — evidence + human approval per SYS-01 — with a tested rollback to the CLI executor | ✓ VERIFIED | MACHINERY (60-07 Task 3): `check_promotion.py` PASS — live flip to the LangGraph image, post-promotion dispatch on it, operator approval (Task 2), exact-`previousValue` rollback (first non-null case). CLEARANCE now GENUINE: confirm-lap APPROVED/0-findings with a captured deterministic gate PASS (`candidate=PASS reference=PASS`), and the clearance is now structurally trustworthy — `_apply_executor_floor_gate_dominance` forces any non-PASS gate to REPAIRABLE (RED-first tested, proven live in-image). |

**Score:** 3/3 truths verified.

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `__main__.py` `_apply_executor_floor_gate_dominance` | Code-level gate dominance on floor path | ✓ VERIFIED | Downgrades non-PASS candidate gate to REPAIRABLE with blocker finding; preserves genuine PASS; None → unchanged (mixed-fleet). Wired at line 786. |
| `executor_evidence.py` `substitute_executor_evidence` | Returns captured gate evidence (reused, not re-run) | ✓ VERIFIED | Returns `(prompt, ExecutorFloorGateEvidence \| None)`; captures raw candidate/reference gate result from the single gate run; None only for non-executor-floor dispatches. |
| `test_verdict.py` dominance tests | RED-first, downgrade + BLOCKED-floor + PASS-preservation | ✓ VERIFIED | 3 tests present and green; 286 total passed. |
| `system_shadow_executor.tmpl` + `RenderExecutorShadowFloorPrompt` | 4 D-05 dimensions, render-pinned | ✓ VERIFIED | Unchanged from initial verification; still pinned. |
| `commit.py` / `_handle_executor_result` (CR-01/WR-01/WR-04 fixes) | In-pod two-tier commit, chokepoint, staged-copy gate | ✓ VERIFIED | Unchanged from initial verification; probes green. |
| `.../confirm-lap/` evidence bundle | Live APPROVED lap, non-empty pod log, dominance-in-image | ✓ VERIFIED | `evaluator-out.json` (gate=PASS annotation), `evaluator-pod-log.txt` (92 bytes), `dominance-in-image-grep.txt`, `sibling-branches.txt`, `final-budget.json` ($0.45) — all read directly, corroborate RESULT.md. |
| `60-HUMAN-UAT.md` | Both items resolved | ✓ VERIFIED | `status: complete`, 2/2 passed, 0 issues. |

### Key Link Verification

| From | To | Via | Status | Details |
|------|-----|-----|--------|---------|
| Pod-side gate result | floor verdict | captured `ExecutorFloorGateEvidence` → `_apply_executor_floor_gate_dominance` | ✓ WIRED | Was NOT_WIRED (prompt-only) at initial verification; now code-enforced. A non-PASS gate structurally forces REPAIRABLE regardless of LLM narration. |
| Captured gate PASS | durable audit | `summary` annotation (out.json) + stdout audit line (pod log) | ✓ WIRED | Both artifacts independently record `[gate-command: candidate=PASS reference=PASS]`; appended code-side after verdict parse. |
| Floor verdict (APPROVED) | promotion | SYS-01 human approval → `tide approve --system` → rollback annotation → exact previousValue | ✓ WIRED | Unchanged from initial verification; machinery proven live. |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| LangGraph verifier suite (incl. 3 new dominance tests) | `make test-langgraph-verifier` | 286 passed in 44s | ✓ PASS |
| Fix commit real + RED-first | `git show d234b6c6` | present; commit msg documents RED-first + negative-preservation | ✓ PASS |
| 60-12 wave has zero Go changes | `git diff --name-only 4cee8442..b12336ad \| grep .go` | none | ✓ PASS (no Go re-test needed) |
| Confirm-lap image carries the fix | `dominance-in-image-grep.txt` | `_apply_executor_floor_gate_dominance` + capture symbols present | ✓ PASS |
| Confirm-lap gate axis genuine PASS | `evaluator-out.json` / `evaluator-pod-log.txt` | `candidate=PASS reference=PASS`; pod log 92 bytes (non-empty) | ✓ PASS |

### Probe Execution

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| (a)–(e) read-only containment + WR-01 staged-copy | `bash hack/scripts/test-verifier-readonly.sh` | ALL PASSED (ran this session, prior round) + re-run green in confirm-lap pre-spend gate | ✓ PASS |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| MIG-05 | 60-01 … 60-12 (all) | Task-executor rung migrates last, gated on new agent-loop-quality eval dimensions added BEFORE the rung is judged, promotes only via SYS-01 evidence-plus-human-approval | ✓ SATISFIED | SC1 (dimensions built + pinned), SC2 (in-pod two-tier commit, live), SC3 (machinery + approval + rollback proven; clearance now genuine + structurally enforced). Sole Phase 60 requirement; no orphans. (REQUIREMENTS.md matrix still reads "Pending" — a tracking-doc field for the orchestrator to flip, not an implementation gap.) |

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| (phase source files) | — | Debt markers / prompt-only integrity gap | ✓ None outstanding | Prior WARNING (`env.level=="system"` trusted LLM verdict directly) is resolved by `_apply_executor_floor_gate_dominance`. Zero unreferenced debt markers across the changed files. |

### Human Verification Required

None — both prior items closed by plan 60-12 (60-HUMAN-UAT.md: 2/2 passed). The remaining controller-side backstop (a redundant Go-layer gate cross-check) would require a new EnvelopeOut/GateDecision wire-schema field and is recorded in deferred-items.md per the operator's own "only if it doesn't require new wire schema" gate — it is a belt-and-suspenders redundancy, not a gap: the pod-side dominance is now the structural guarantee.

### Gaps Summary

No gaps remain. The phase goal is achieved and, on the one axis that was compromised at initial verification, is now closed at the root. The hardest parity bet — the executor rung — is gated on eval dimensions that genuinely exist (SC1), writes real in-pod commits via the unchanged two-tier git model (SC2), and promoted only after clearing those dimensions against the CLI baseline through the Phase-55 machinery with human approval and a tested rollback (SC3). The specific integrity crack from the first pass — an APPROVED floor verdict narrated over a gate that could not have passed — is now structurally impossible on the executor-floor path: a non-PASS deterministic gate code-forces the verdict down (RED-first tested), and the fresh confirmation lap proved the fixed path yields a genuine gate PASS with durable, independently-auditable evidence (out.json annotation + non-empty pod log) on an image verified to carry the fix. This closes the phase as a scheduled build item, exactly as the goal demands — not on an assumption.

---

_Re-verified: 2026-08-04T13:30:00Z_
_Verifier: Claude (gsd-verifier)_
_Initial verification: 2026-08-03 (human_needed) — both items closed by plan 60-12_
