# CLI Runtime Deprecation Decision (MIG-06) — working evidence

Internal `.planning/notes/` record, 2026-08. Task 1 assembles the raw evidence
structures below; Task 2 shapes them into the finished decision record.

## Evidence 1 — Parity rows per promoted rung

Every promoted rung, in ladder order. All spend figures and verdicts are read
directly from the cited artifact — none are estimated.

| Rung | Config slot | Floor verdict | Laps to clear | Recorded spend | Evidence path |
|------|-------------|----------------|----------------|-----------------|-----------------|
| Plan | `Levels.plan` | `APPROVED`, 0 findings | 5 laps (7 defects surfaced and root-fixed across the arc) | ~$1.20 tracked across all 5 laps | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/RESULT.md` and `57-15-SUMMARY.md` |
| Phase | `Levels.plan` (shared slot, same-value confirmation) | `APPROVED`, 0 findings | 1 lap | $2.06 tracked (Task 1), unchanged at Task 3 — the LangGraph verifier image's `EnvelopeOut.Usage` gap means the post-promotion dispatch added no tracked delta | `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-04-phase-rung-billable-proof/RESULT.md` |
| Milestone | `Levels.phase` (genuine transition) | `APPROVED`, 0 findings | 1 lap | $3.54 tracked (Task 1) → $4.02 total (Task 3, +$0.48 real post-promotion dispatch spend) | `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-06-milestone-rung-billable-proof/RESULT.md` |
| Project | `Levels.milestone` (genuine transition) | `APPROVED`, 0 findings | 1 evidence-producing lap (the re-run); a prior attempt was BLOCKED at an external Anthropic account credit-balance gate before any floor evidence was produced ($0.00 spend, not counted as a floor lap) | $1.20 tracked (full Project-level rollup, including the downstream continuation the winner's materialized children triggered) | `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md` |
| Executor (task) | `Levels.task` (genuine transition, first non-null `previousValue` in the ladder) | `APPROVED`, 0 findings — the FIRST verdict in the ladder to be structurally gate-dominance-verified (not narrated) | 6 laps (lap 1 + relap-2..5 in plan 60-07, each surfacing and closing a distinct infrastructure defect, + a dedicated confirmation lap in plan 60-12 after a structural gate-dominance fix) | ~$1.31 across lap 1 + relap-2..5 (plan 60-07's own arc total) + $0.45 for the 60-12 confirmation lap = ~$1.76 total | `.planning/phases/60-executor-rung-migration/60-07-billable-proof/RESULT.md` (relap-5 is the operative Task 1 verdict) and `.planning/phases/60-executor-rung-migration/60-07-billable-proof/confirm-lap/RESULT.md` (60-12) |

## Evidence 2 — Cost-delta note

Per-rung recorded spend (all figures read from the cited `RESULT.md`/`COST.md`
artifacts above, none projected):

- Plan rung: ~$1.20 across 5 laps.
- Phase rung: $2.06 (1 lap).
- Milestone rung: $3.54 → $4.02 (1 lap + post-promotion dispatch).
- Project rung: $1.20 (1 evidence-producing lap, full rollup).
- Executor/task rung: ~$1.76 across 6 laps (the only rung whose laps needed
  more than one attempt at genuine floor evidence beyond a routine
  reduce/build environment fix — see Incident 3 below).

**Structural cost observation:** the CLI dispatch path cannot reach cross-pod
prompt caching. `PROJECT.md`'s CACHE-01 decision record (Phase 20 spike,
3 live runs on `kind-tide-dogfood`) found that `claude -p --bare` front-loads
a per-request-random `cch=<hex>` billing nonce into the system prompt ahead
of all caller content, with no CLI suppression lever
(`--exclude-dynamic-system-prompt-sections` does not recover it) — so every
dispatch re-creates the caller's content from scratch regardless of prefix
overlap across pods. A direct-SDK backend (which the LangGraph/`init_chat_model`
path now is) owns the request body and can place `cache_control` breakpoints
on a shared stable prefix, which the CLI structurally cannot do. This is cited
as evidence only — no savings figure is modeled or projected here; the actual
`cache_control` work is `.planning/todos/pending/cache-f1-direct-sdk-cross-pod-caching.md`,
a deferred Future Requirement (CACHE-F1), not scoped work in this phase.

## Evidence 3 — Incident list

**Incident 1 — the 57-15 six-defect cascade** (surfaced across the plan
rung's 5-lap billable arc; each defect masked the next until fixed):

| Defect | Cascade identity | Root-fixed by |
|--------|-------------------|-----------------|
| Winner-integration false-green (an envelope-only winner's empty branch merges as a silent no-op) | 57-15 lap→Task-2 checkpoint | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-19-SUMMARY.md` |
| Planner emission crash (`GraphRecursionError`, unrendered prompt with no emission contract) | 57-15 lap 1 | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-20-SUMMARY.md` |
| Dispatch-attempt race (`nextAttempt` recount discards a just-succeeded Job) | 57-15 lap 2 | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-21-SUMMARY.md` |
| Floor-evidence owner-UID mismatch (`siblingChildEvidence` never matched real children) | 57-15 lap 3 | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-22-SUMMARY.md` |
| Winner-carry reporter Job-name collision (materializing reporter Job name collided with a rogue trace-only reporter) | 57-15 lap 3 | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-22-SUMMARY.md` |
| Winner-carry `ChildrenAlreadyMaterialized` false positive (idempotency primitive false-positives on a rung-winner target Plan) | 57-15 lap 3 (kind test, non-billable) | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-23-SUMMARY.md` |

**Incident 2 — the CLI-side winner-carrier child-channel defect** (this
session's own laps 4–5): the CLI quorum winner's git-committed children were
invisible to `--winner-carry --require-children` (envelope-only read path),
so every plan-rung shadow pair hit `WinnerCarriedNothing` once the 57-22/23
masking was removed. Root-fixed at quick task
`.planning/quick/260729-lge-fix-winner-carrier-cli-child-channel-so-/`
(commit `de11ef3e`), with two same-arc follow-on fixes: pod-side shadow floor
evidence read (260729-lge2, commit `9b45abb1`) and the D-G1 ordinary-planner
worktree gate (260729-lge3, commit `5c45630a`).

**Incident 3 — the Phase 60 executor-rung lap arc's own findings**: four
distinct infrastructure defects surfaced across the task rung's 6-lap arc,
none of them a defect in the LangGraph candidate's own diff correctness:

| Defect | Surfaced at | Root-fixed by |
|--------|-------------|-----------------|
| Evaluator image has no Go toolchain (gate command reports exit 127) | lap 1 | `.planning/phases/60-executor-rung-migration/60-08-SUMMARY.md` |
| Fixture demo repo missing `go.mod`/`go.sum`/`main_test.go` (`.dockerignore` build-context scoping bug) | relap-2 | `.planning/phases/60-executor-rung-migration/60-09-SUMMARY.md` and `.planning/phases/60-executor-rung-migration/60-10-SUMMARY.md` |
| Evaluator pod `GOCACHE`/`GOPATH` resolve under `/tmp` on a `readOnlyRootFilesystem: true` pod | relap-4 | `.planning/phases/60-executor-rung-migration/60-11-SUMMARY.md` |
| Executor-floor gate-command dominance was prompt-only, not code-enforced — relap-5's `APPROVED` verdict was corroborated by a 0-byte evaluator pod log, i.e. unprovable as gate-grounded | relap-5 (surfaced post-hoc, not a lap failure) | `.planning/phases/60-executor-rung-migration/60-12-SUMMARY.md` (confirmation lap re-proved `APPROVED` with a genuine, logged `PASS` gate result) |

Every cited artifact above is referenced by its repo-relative path so a
reader can re-open the source.
