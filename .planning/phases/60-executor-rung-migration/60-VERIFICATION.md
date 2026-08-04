---
phase: 60-executor-rung-migration
verified: 2026-08-03T22:15:00Z
status: human_needed
score: 2/3 must-haves fully verified (SC3 machinery verified; SC3 clearance-integrity requires human decision)
overrides_applied: 0
human_verification:
  - test: "Decide whether the executor rung's promotion may stand on the current evidence, OR run a fresh billable floor lap with the WR-01-fixed gate plumbing before this phase is called passed."
    expected: "A fresh N=2 task-rung shadow-pair floor lap on kind, with the post-fix tide-langgraph-verifier image (staged-copy gate execution), produces a floor verdict whose diff-correctness MECHANICAL (gate-command) axis genuinely reads PASS — not a narrated PASS over a FAIL/unavailable gate. The LangGraph candidate then clears all four floor dimensions on real, uncontradicted evidence."
    why_human: "The ONE live floor verdict that gated this promotion (relap-5, APPROVED/0-findings) cleared the diff-correctness gate axis on a FALSE narration: the review's WR-01 reconciliation proved (with an empirical negative-proof run inside the real image) that the substituted CandidateGateResult could only have read FAIL/unavailable at that time — go build ./... writes its binary into the read-only sibling worktree cwd → EROFS — yet the judge emitted 'diff correctly implements the task with passing gate result.' relap-5's own evaluator-pod-log.txt is 0 bytes, so no captured pod-side gate value exists to rehabilitate the axis. The WR-01 fix (commit 59c513e3, staged writable copy) is unit- and probe-verified but has NEVER been exercised in a live floor lap; the Fix Log itself commits to 'the next billable lap on this fixture will exercise the fixed path.' Whether the independently-confirmed diff correctness + 3-of-4 clean dimensions + proven machinery is sufficient, vs. a fresh confirmation lap, is a billable-spend + evidence-sufficiency judgment reserved for the operator under SYS-01 ('evidence informs, the human decides')."
  - test: "Rule on the structural gap: on the executor-FLOOR verdict path, deterministic-FAIL-dominance is prompt-encouraged only, not code-enforced. Decide whether to accept this (relying on the human-approval park + throwaway task-rung branches as the safety net) or schedule a structural fix that downgrades an APPROVED floor verdict when the deterministic gate/commit evidence contradicts it."
    expected: "Either an accepted-as-is decision with recorded rationale, or a scheduled hardening item (e.g. have executor_evidence.py return the substituted gate result in the envelope and have patchRunningTerminal / the pod-side emission downgrade APPROVED→REPAIRABLE when gate != PASS — mirroring the Task-loop verifier's _assemble_verdict command-dominance that already exists at __main__.py for env.verify dispatches but is explicitly NOT applied on the env.level=='system' floor path)."
    why_human: "Code-verified: __main__.py:684-700 takes the System-loop/floor verdict directly ('Trust the LLM's own structured GateDecision directly') and experiment_completion.go:194-273 (patchRunningTerminal) classifies out.Verdict via ClassifyVerdict with no gate cross-check; the gate result is computed pod-side and never returned to the Go controller, so the floor path CANNOT structurally enforce dominance as currently wired. This gap demonstrably manifested live in relap-5. It is WARNING-severity (the floor is a human-gated park that never auto-promotes, task-rung sibling branches are throwaway per D-03, and the diff was independently correct), so its disposition is a human severity/roadmap decision, not a mechanical blocker."
---

# Phase 60: Executor Rung Migration Verification Report

**Phase Goal:** The task-executor rung migrates to the LangGraph runtime last, gated on new agent-loop-quality eval dimensions built specifically for it — the hardest parity bet in the ladder, closed as a scheduled build item rather than an assumption.
**Verified:** 2026-08-03T22:15:00Z
**Status:** human_needed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths (ROADMAP Success Criteria)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| SC1 | New eval dimensions (tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery) exist in the harness BEFORE the executor rung is judged | ✓ VERIFIED | `internal/subagent/common/templates/system_shadow_executor.tmpl` encodes all 4 named dimensions (lines 45–62). Built in 60-03 (Wave 1); the billable judge ran in 60-07 (Wave 5) — dimensions predate judgment. `RenderExecutorShadowFloorPrompt` + `TestRenderExecutorShadowFloorPrompt` pin the template (evaluator_prompt.go:275, evaluator_prompt_test.go:244). Pod-side deterministic evidence pre-step (`executor_evidence.py` `_run_gate_command_against_sibling` / `_read_sibling_run_evidence` / tool-loop trace) computes the mechanical halves. `go test ./internal/systemloop/...` GREEN (ran this session). |
| SC2 | The LangGraph executor writes a real git commit inside the pod via the existing two-tier git model, unchanged from the CLI executor's contract | ✓ VERIFIED | `commit.py` reads TIDE agent identity from env (`TIDE_AGENT_NAME`/`EMAIL`) and commits in-pod via `git -c user.name -c user.email` (commit.py:42–53, 133–152). The deterministic `commit_worktree` is the sole commit author after the CR-01 fix (agent-created commits reset to base). `tide-push` keeps remote creds; task-rung sibling branches never reach `--integrate-task-branches` (git_writer.go `succeededTaskBranches`, `--integration-only` only — D-03). LIVE: relap-5 both siblings committed byte-identical real diffs (Farewell + TestFarewell, 54 insertions) on distinct `tide/wt-<uid>` branches (sibling-branches.txt); post-promotion dispatch produced commit `5329c93` on the promoted image. Read-only probes (a)(b)(c) confirm mount/credential/rootfs containment holds structurally (ran this session). |
| SC3 | The executor rung promotes only after clearing the new eval dimensions against the CLI baseline via the Phase-55 promotion machinery — evidence + human approval per SYS-01 — with a tested rollback to the CLI executor | ⚠️ UNCERTAIN (machinery verified; clearance-integrity requires human decision) | MACHINERY VERIFIED: `check_promotion.py` PASS; live flip to `tide-langgraph-verifier:test` (promotion-record.txt, levels-after-promotion.txt); post-promotion dispatch on the promoted image (Job `tide-task-0d9bc350-…`, Task Succeeded, real commit); operator approval recorded (Task 2 "Approved"); exact-`previousValue` rollback to the CLI ref (image-after-rollback.txt byte-equal to previousValue — first non-null case in the ladder). CLEARANCE INTEGRITY UNCERTAIN: the gating verdict (relap-5 APPROVED/0-findings) cleared the diff-correctness MECHANICAL (gate) axis on a FALSE narration — WR-01 proved the gate result could only have been FAIL/unavailable, yet the judge narrated "passing gate result"; the WR-01 fix is unproven in a live floor lap. See Human Verification. |

**Score:** 2/3 truths fully verified; SC3 machinery verified, SC3 clearance-integrity routed to human.

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/subagent/common/templates/system_shadow_executor.tmpl` | Executor floor template, 4 D-05 dimensions | ✓ VERIFIED | All 4 dimensions present; "FAIL dominates" framing at lines 51–58, 80–83 (prompt-level — see structural finding). |
| `internal/systemloop/evaluator_prompt.go` (+_test) | `RenderExecutorShadowFloorPrompt` + render pin | ✓ VERIFIED | Renderer + `TestRenderExecutorShadowFloorPrompt` pin; systemloop tests GREEN. |
| `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` | Pod-side worktree-diff + gate + run-evidence + trace | ✓ VERIFIED | WR-01 staged-writable-copy fix present (mkdtemp + copytree + `_ensure_owner_writable`, fail-closed to "unavailable"/"FAIL", never fabricated PASS). |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` (`_handle_executor_result`) | DeclaredOutputPaths commit chokepoint, fail-closed | ✓ VERIFIED | CR-01 root fix: validates full base..HEAD branch delta ∪ uncommitted set BEFORE commit; resets agent commits to base; single TIDE-identity commit; empty-branch fails closed. |
| `cmd/tide-langgraph-verifier/verifier/commit.py` | Two-tier in-pod commit + agent identity | ✓ VERIFIED | `agent_identity()` from env; `committed_delta_paths`/`worktree_base_sha`/`reset_to_base`/`agent_commits` back the CR-01/WR-04/IN-01/IN-02 fixes. |
| `cmd/tide-langgraph-verifier/verifier/tools.py` (`run_command`) | Bounded shell, git-mutation denial (CR-01 defense-in-depth) | ✓ VERIFIED | Forbidden-git-mutation regex present; committed-delta check is the structural guarantee. |
| `api/v1alpha3/task_types.go`, `system_experiment_types.go` | Rung enum widened to include `task` | ✓ VERIFIED | `Enum=project;milestone;phase;plan;task` present; generated + chart CRDs match (IN-03 cosmetic only). |
| `internal/controller/git_writer.go` (`succeededTaskBranches`) | D-03 task-rung branch exclusion | ✓ VERIFIED | Recomputed per trigger; task-rung siblings never integrated. |
| `hack/scripts/test-verifier-readonly.sh` (probes a–e) | Read-only containment + WR-01 staged-copy proof | ✓ VERIFIED | All 5 probes PASS against the post-fix image (ran this session); probe (d) reshaped to representative `package main` fixture. |
| `.../60-07-billable-proof/relap-5/RESULT.md` + evidence | Live billable floor lap, APPROVED verdict | ⚠️ PARTIAL | Verdict + sibling branches real; but gate axis of the verdict is discredited (WR-01) and `evaluator-pod-log.txt` is 0 bytes (no captured substituted gate value). |
| `.../60-07-billable-proof/` Task 3 promotion/rollback | Live flip + post-promo dispatch + exact rollback | ✓ VERIFIED | `check_promotion.py` PASS; captures byte-equal to two independent sources. |

### Key Link Verification

| From | To | Via | Status | Details |
|------|-----|-----|--------|---------|
| Executor dispatch (task rung) | in-pod git commit | `_handle_executor_result` → `commit_worktree` | ✓ WIRED | Chokepoint → deterministic single commit; live commits observed. |
| Fixture gate command | evaluator pod | `TIDE_GATE_COMMAND` env (task-rung arm) | ✓ WIRED | experiment_controller.go:617–628 threads gate command for `floorCtx.Rung=="task"`. |
| Pod-side gate result | LLM floor judge | prompt token `__CANDIDATE_GATE_RESULT__` substituted pod-side | ⚠️ WIRED (prompt-only) | Gate result reaches the judge ONLY as prompt text; never returned to the Go controller. See structural finding. |
| Floor verdict (APPROVED) | promotion | SYS-01 human approval → `tide approve --system` → `ApplyPromotionFromSnapshot` | ✓ WIRED | patchRunningTerminal parks APPROVED at AwaitingApproval; operator approval → live flip; rollback annotation → exact previousValue. |
| Deterministic gate FAIL | non-APPROVED floor verdict | (none — `env.level=="system"` trusts LLM verdict directly) | ✗ NOT_WIRED | __main__.py:684–700 + experiment_completion.go:194–273: no code-level dominance on the floor path. WARNING (see human item 2). |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| LangGraph verifier suite (changed executor modules) | `make test-langgraph-verifier` | 283 passed in 73s | ✓ PASS |
| systemloop (floor renderer, experiment completion) | `go test ./internal/systemloop/... -count=1` | ok 16.9s | ✓ PASS |
| controller rung seams | `go test ./internal/controller/... -run 'TestBuildEnvelopeIn\|TestEnsureRungWinnerCarried\|TestResolveRungWinnerParent\|Rung'` | ok 2.7s | ✓ PASS |
| WR-03 egress NetworkPolicy role-selector pin | `go test ./internal/dispatch/podjob/ -run …EgressNetworkPolicy` | ok 1.5s | ✓ PASS |
| Fix Log commits exist | `git log --oneline -1 <hash>` × 4 | 468e3fb0 / 59c513e3 / 66a04112 / 1feb25cb all present | ✓ PASS |

### Probe Execution

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| (a) commit against :ro mount | `bash hack/scripts/test-verifier-readonly.sh` | exit 128, `/workspace/.git/index.lock: Read-only file system` | ✓ PASS |
| (b) push w/o ambient creds | (same suite) | exit 128, no ambient git credentials | ✓ PASS |
| (c) direct write /workspace + / | (same suite) | both read-only, rc=1/rc=1 | ✓ PASS |
| (d) gate cmd, read-only EVALUATOR contract, staged-copy `package main` | (same suite) | staged copy under TMPDIR → go build+test green | ✓ PASS (WR-01 fix mechanism proven) |
| (e) gate cmd, write-capable EXECUTOR-SIBLING contract | (same suite) | green | ✓ PASS |

Note: probe (d) proves the WR-01 staged-copy MECHANISM in isolation; it does NOT exercise the full live floor evaluator (real sibling-worktree resolution + LLM verdict). See Human Verification item 1.

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| MIG-05 | 60-01 … 60-11 (all) | Task-executor rung migrates last, gated on new agent-loop-quality eval dimensions added BEFORE the rung is judged, promotes only via SYS-01 evidence-plus-human-approval | ⚠️ NEEDS HUMAN | Dimensions built (SC1 ✓), in-pod commit two-tier (SC2 ✓), machinery+approval+rollback (SC3 machinery ✓). Clearance-integrity of the gating verdict's gate axis + structural-dominance gap routed to operator. MIG-05 is the sole Phase 60 requirement; no orphaned IDs. |

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| `cmd/tide-langgraph-verifier/verifier/__main__.py` | 684–700 | Executor-floor verdict "Trust[s] the LLM's own structured GateDecision directly"; command-dominance explicitly NOT applied on `env.level=='system'` | ⚠️ Warning | Deterministic gate FAIL cannot structurally override an LLM APPROVED on the floor path — the exact failure that manifested live in relap-5. Human decision (item 2). |
| (phase source files) | — | Unreferenced debt markers (TBD/FIXME/XXX), TODO/HACK/PLACEHOLDER | ℹ️ None found | Scan of 15 new/changed source files returned zero markers. |

### Human Verification Required

**1. Confirmation-lap decision (SC3 clearance integrity).**
The promotion rode on relap-5's APPROVED/0-findings floor verdict. Its diff-correctness MECHANICAL (gate) axis was cleared on a fabricated signal: the review's WR-01 reconciliation proved — with an empirical negative-proof run inside the real image — that `go build ./...` writing its binary into the read-only sibling worktree cwd fails EROFS, so the substituted CandidateGateResult could only have read FAIL/unavailable; the judge nonetheless narrated "diff correctly implements the task with passing gate result." relap-5's `evaluator-pod-log.txt` is 0 bytes, so no captured pod-side gate value exists to rehabilitate the axis. The other three dimensions (tool-loop behavior, commit-protocol fidelity, tool-error recovery) and the LLM diff-review half were judged from real evidence, and the underlying diff is independently confirmed correct (byte-identical to the CLI baseline winner; lap-1's advisory high-confidence diff finding). The WR-01 fix (commit `59c513e3`, staged writable copy) is unit- and probe-verified (probe (d) green this session) but has NEVER run in a live floor lap.
- **Decide:** accept the promotion on the current corroborating evidence, OR run a fresh N=2 task-rung floor lap on the post-fix image and confirm the gate axis genuinely reads PASS before calling the phase passed. This is a billable-spend + evidence-sufficiency call under SYS-01. The phase's own Fix Log states "the next billable lap on this fixture will exercise the fixed path."

**2. Structural-dominance gap disposition (WARNING).**
On the executor-floor verdict path, "deterministic failure dominates the LLM judge" is prompt-encouraged only (template lines 80–83), not code-enforced. Verified in code: the gate result is computed pod-side and never returned to the Go controller; `__main__.py:684–700` trusts the LLM's GateDecision directly on `env.level=='system'`; `experiment_completion.go` `patchRunningTerminal` classifies `out.Verdict` with no gate cross-check. Contrast: the Task-loop verifier path DOES enforce it (`_assemble_verdict`, T-51-02, `test_verdict.py`). WARNING-severity because the floor is a human-gated park (never auto-promotes), task-rung sibling branches are throwaway (D-03), and the diff was independently correct.
- **Decide:** accept as-is (human approval + throwaway branches as the safety net), or schedule a hardening item (return the substituted gate result in the envelope and downgrade APPROVED→REPAIRABLE when gate ≠ PASS, mirroring the verifier path's existing dominance).

### Gaps Summary

This is not a rubber-stamp and not a wholesale failure. SC1 and SC2 are solidly verified — in code, in green unit/probe suites I ran this session, and in live billable evidence. SC3's promotion machinery (flip, post-promotion dispatch on the promoted image, operator approval, exact-`previousValue` rollback) is genuinely proven live and is the first ladder rung to exercise the non-null rollback branch. The code review's CRITICAL (CR-01 chokepoint bypass) and all four warnings were root-fixed post-execution; the commits exist and the 283-test Python suite, the touched Go packages, the WR-03 egress pin, and all five read-only probes are green independently.

The single unresolved crack is the integrity of the ONE live floor verdict that gated this promotion. relap-5's APPROVED verdict cleared the diff-correctness mechanical (gate) dimension on a narration that contradicted its own deterministic evidence — a fabricated PASS over a gate that could only have been FAIL/unavailable. The fix that makes that axis honest is unproven in a live floor lap, and the underlying reason it slipped through is structural: the executor-floor path takes the LLM verdict at face value with no code-level gate-result dominance. The goal frames the executor rung as "the hardest parity bet, closed as a scheduled build item rather than an assumption" — and on the gate axis specifically, the gating clearance rested on the judge's assumption rather than a machinery-verified signal. Whether the strong corroborating evidence suffices, or a fresh confirmation lap is owed, is an operator decision under SYS-01; and the structural gap warrants an explicit accept-or-harden ruling. Both are surfaced above.

---

_Verified: 2026-08-03T22:15:00Z_
_Verifier: Claude (gsd-verifier)_
