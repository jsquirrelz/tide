# Phase 60: Executor Rung Migration - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-08-03
**Phase:** 60-Executor Rung Migration
**Mode:** `--auto` (no user prompts; recommended option selected at every fork; single-pass cap honored)
**Areas discussed:** Shadow-pair mechanism at the task rung, Agent-loop eval dimensions & evidence, Executor role in the unified image, Gate framing + promotion/rollback/proof

---

## Shadow-pair mechanism at the task rung

| Option | Description | Selected |
|--------|-------------|----------|
| Extend rung tidepool (recommended) | `Rung` gains `task`; sibling dispatches Role="executor" via `Levels.Task`; SYS-02 one-mechanism holds; ROLE_REGISTRY comment reserves the entry | ✓ |
| Bespoke executor experiment mechanism | Parallel comparison harness outside the tidepool | |

[auto] Q: "How does the N=2 executor comparison dispatch?" → Selected: "Extend rung tidepool" (recommended default).
**Notes:** Sub-decisions logged: evidence-only posture carried from 57 D-02; `succeededTaskBranches` `Rung != ""` exclusion reused; the winner-carry/child-evidence legs are child-CRD-specific and MUST be gated off for the task rung (named seam hazard — the 57-15 cascade class).

---

## Agent-loop eval dimensions & evidence

| Option | Description | Selected |
|--------|-------------|----------|
| Hybrid deterministic-dominant (recommended) | Deterministic sub-checks (commit exists, headSHA match, DeclaredOutputPaths ⊆, gate command green) computed harness-side; LLM judges the qualitative half from a real evidence packet (diff + RunEvidence + tool-loop trace) | ✓ |
| Pure LLM floor judge | New template only, declared-summary evidence like the planner floor | |
| Pure deterministic checks | No LLM judgment; misses tool-loop/error-recovery quality | |

[auto] Q: "What form do the four MIG-05 dimensions take and what evidence feeds them?" → Selected: "Hybrid deterministic-dominant" (recommended default).
**Notes:** "Deterministic failure dominates LLM approval" is a standing v1.0.9 constraint, not a new choice. Evidence read from the channel each sibling used (57-22 precedent); pod-side delivery (260729-lge2). "The harness" resolved to the `internal/systemloop` evaluator surface + `internal/eval` render-test pinning; SC1 ordering (dimensions before any billable lap) made explicit.

---

## Executor role in the unified image

| Option | Description | Selected |
|--------|-------------|----------|
| Structural-bounds command execution (recommended) | Authoring tools + real command execution bounded by worktree cwd, egress rails, caps, no ambient creds; DeclaredOutputPaths enforced at the commit chokepoint | ✓ |
| Orchestrator-declared commands only | `TIDE_GATE_COMMAND` pattern extended to executor — cannot express "run this repo's build/test", breaks parity | |
| Unrestricted shell parity with CLI | No structural bounds beyond the pod — regresses the D-10 egress posture | |

[auto] Q: "What tool surface does the executor role get and how does the CLI contract map?" → Selected: "Structural-bounds command execution" (recommended default).
**Notes:** Commit stays deterministic in-pod (`commit_worktree` post-step, never model-invoked — Phase 57 lesson). No ChildCRDEmission for the executor role. Fail-closed ROLE_REGISTRY entry named `"executor"` to match the existing Go `IsRepoWriteCapable` gate and `commit.py` guard.

---

## Gate framing + promotion/rollback/proof

| Option | Description | Selected |
|--------|-------------|----------|
| Absolute floor, CLI as reference (recommended) | 57 D-04 carried; roadmap's "against the CLI baseline" read as the reference posture (same wording arc as MIG-04, which shipped floor-framed) | ✓ |
| Comparative match-or-beat vs CLI | Literal baseline-contest reading — the framing 57 D-04's operator reframe explicitly rejected | |

[auto] Q: "Floor or baseline-contest; how do promotion, rollback and proof run?" → Selected: "Absolute floor, CLI as reference" (recommended default).
**Notes:** No escape hatch (57 D-05) and iterate-cheap/promote-billable (57 D-07) carried. Full 57.1 proof shape: billable lap → SYS-01 park → operator approval → live `Levels.Task.Image` flip → post-promotion dispatch → exact-`PreviousValue` rollback. Verified in-code before locking: `PromotionTarget.Level` already enumerates `task`; `levelOverrideKey("task")=="task"` — no schema change needed.

---

## Todo cross-reference

Two pending todos matched (≥ 0.4 auto-fold threshold): `2026-07-03-signed-commits-verified-badge.md` (0.9) and `cache-f1-direct-sdk-cross-pod-caching.md` (0.6). **The auto-fold rule was deliberately overridden for both** — each carries an explicit locked deferral (STATE.md Deferred Items: GPG scope → Future Requirements SIGN-02/03/04; CACHE-F1 → "no v1.0.10 requirement touches it") and Phases 56/57/59 all reviewed-not-folded the same pair. Folding would re-litigate locked decisions and breach the fixed phase boundary (MIG-05 only). Both recorded as Reviewed Todos in CONTEXT.md `<deferred>`.

## Claude's Discretion

- `Rung: task` CRD/CEL/doc mechanics and rung→role typing in dispatch helpers
- Executor floor template wording + render-test pinning
- Evidence-packet format/size/staging (redaction chokepoint applies)
- Command-execution tool mechanics within the structural bounds; typed completion record or none
- Fixture design, cluster naming, cheap-tier model choice
- ci.yaml-only gates wired into verification; `make test-int` cited in MAKE_EXIT + FAIL-grep form

## Deferred Ideas

- Agent-loop dimensions into the standing per-Task verify tier (future item)
- CLI-deprecation + multi-provider (Phase 63)
- CACHE-F1 realization on the completed direct-SDK substrate (re-point todo post-promotion)
- Default MCP servers in the authoring image / custom-image contract doc (carried from 54/57)
