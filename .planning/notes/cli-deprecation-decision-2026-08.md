# CLI Runtime Deprecation Decision (MIG-06)

**Dated 2026-08.** Internal `.planning/notes/` record (D-04) — not a public
`docs/` ADR. Public-facing `docs/`/`README.md` updates happen as part of the
removal work itself; this artifact is the recorded decision and its evidence.

## Decision

**Posture: DEPRECATE, with immediate code removal in Phase 63** (D-01/D-02).
Every one of the five migration rungs — plan, phase, milestone, project, and
executor/task — is promoted on floor-cleared billable evidence (Parity Table
below). The `internal/subagent/anthropic/` package and the
`tide-claude-subagent` image are deleted from the tree in this same phase;
chart defaults flip to the LangGraph image at every level.

The posture was operator-locked at the Phase 63 discussion on 2026-08-08. Two
alternatives were considered and rejected:

- **Retain-as-fallback** — keep the CLI image building and chart-selectable
  alongside LangGraph. Rejected: with every rung already promoted, an
  unselected-but-still-built runtime drifts to a zombie — nobody re-verifies
  it, nobody re-pins its dependencies, and it silently rots until the next
  operator who selects it hits a stale surface.
- **Named removal horizon** — schedule the deletion for a later, named phase.
  Rejected: it ships an unbuilt runtime in the release manifest for the
  interval between "no rung selects it" and "the code is gone," which is
  exactly the zombie-runtime risk the retain-as-fallback rejection names,
  just deferred rather than avoided.

The operator override shape is explicit: **immediate removal was chosen over
a named horizon.** This doc records that decision and its evidence; it does
not re-open the question.

## Parity Table

Every promoted rung, in ladder order. All spend figures and verdicts are read
directly from the cited artifact — none are estimated or projected.

| Rung | Config slot | Floor verdict | Laps to clear | Recorded spend | Evidence path |
|------|-------------|----------------|----------------|-----------------|-----------------|
| Plan | `Levels.plan` | `APPROVED`, 0 findings | 5 laps (7 defects surfaced and root-fixed across the arc) | ~$1.20 tracked across all 5 laps | `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/RESULT.md` and `57-15-SUMMARY.md` |
| Phase | `Levels.plan` (shared slot, same-value confirmation) | `APPROVED`, 0 findings | 1 lap | $2.06 tracked (Task 1), unchanged at Task 3 — the LangGraph verifier image's `EnvelopeOut.Usage` gap means the post-promotion dispatch added no tracked delta | `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-04-phase-rung-billable-proof/RESULT.md` |
| Milestone | `Levels.phase` (genuine transition) | `APPROVED`, 0 findings | 1 lap | $3.54 tracked (Task 1) → $4.02 total (Task 3, +$0.48 real post-promotion dispatch spend) | `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-06-milestone-rung-billable-proof/RESULT.md` |
| Project | `Levels.milestone` (genuine transition) | `APPROVED`, 0 findings | 1 evidence-producing lap (the re-run); a prior attempt was BLOCKED at an external Anthropic account credit-balance gate before any floor evidence was produced ($0.00 spend, not counted as a floor lap) | $1.20 tracked (full Project-level rollup, including the downstream continuation the winner's materialized children triggered) | `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md` |
| Executor (task) | `Levels.task` (genuine transition, first non-null `previousValue` in the ladder) | `APPROVED`, 0 findings — the FIRST verdict in the ladder to be structurally gate-dominance-verified (not narrated) | 6 laps (lap 1 + relap-2..5 in plan 60-07, each surfacing and closing a distinct infrastructure defect, + a dedicated confirmation lap in plan 60-12 after a structural gate-dominance fix) | ~$1.31 across lap 1 + relap-2..5 (plan 60-07's own arc total) + $0.45 for the 60-12 confirmation lap = ~$1.76 total | `.planning/phases/60-executor-rung-migration/60-07-billable-proof/RESULT.md` (relap-5 is the operative Task 1 verdict) and `.planning/phases/60-executor-rung-migration/60-07-billable-proof/confirm-lap/RESULT.md` (60-12) |

## Cost Deltas

Per-rung recorded spend (all figures read from the cited `RESULT.md`/`COST.md`
artifacts above, none projected):

- Plan rung: ~$1.20 across 5 laps.
- Phase rung: $2.06 (1 lap).
- Milestone rung: $3.54 → $4.02 (1 lap + post-promotion dispatch).
- Project rung: $1.20 (1 evidence-producing lap, full rollup).
- Executor/task rung: ~$1.76 across 6 laps — the only rung whose laps needed
  more than one attempt at genuine floor evidence for reasons beyond routine
  build-environment fixes (see Incident List, Incident 3).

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

## Incident List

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

## Structural Disqualifiers

Three named, non-negotiable reasons the CLI runtime cannot carry the project
forward — independent of the parity evidence above, and independent of
whether a future rung might someday need re-verification:

**(a) The `cch` billing nonce makes cross-pod prompt caching permanently
unreachable on the CLI dispatch surface.** Per the Cost Deltas section above,
this is not a tuning gap — the CLI's per-request nonce sits ahead of caller
content in every request body with no suppression lever the CLI exposes.
CACHE-F1 (`.planning/todos/pending/cache-f1-direct-sdk-cross-pod-caching.md`)
is permanently blocked on this dispatch surface and only becomes reachable on
a direct-SDK path.

**(b) `Provider.Params` is a documented dead-config surface on the CLI
path.** `temperature`/`thinking_budget`/`top_p`/`top_k` are validated by
`paramsAllowList` in `internal/subagent/anthropic/subagent.go`, but the
`claude` CLI exposes no flag to carry any of them (only `--model`/`--effort`)
and `--bare` strips `settings.json`. Four validated params, zero reachable
params — this project's own `CLAUDE.md` names this as a dead end on this
dispatch surface today.

**(c) Anthropic-only lock-in is incompatible with PROV-01's multi-provider
requirement.** The CLI shells out to a vendor-specific `claude` binary; there
is no `init_chat_model`-style provider dispatch available on that surface.
Multi-provider (PROV-01..04, this same phase) requires a runtime that can
resolve vendor as config, not as a hard-coded binary invocation — which is
exactly what the LangGraph image's `init_chat_model` integration provides
and the CLI structurally cannot.

## Removal Scope

The exact delete set:

- `internal/subagent/anthropic/` — the package (CLI shell-out, `paramsAllowList`,
  `pricing.go`).
- `cmd/claude-subagent/` — the binary entry point.
- `images/claude-subagent/` — the Dockerfile and build context.
- The `tide-claude-subagent` release matrix entry
  (`.github/workflows/release.yaml`'s `build-images` job) and the
  `docker-buildx-snapshot` Makefile target's corresponding `buildx build`
  line (`Makefile`, the `-t ghcr.io/jsquirrelz/tide-claude-subagent:$(IMAGE_TAG)`
  invocation).
- `internal/eval/cost_replay_test.go` — the CLI stream-json replay test
  (`TestCostReplay_ParseStream`); its subject `anthropic.ParseStream` is
  CLI-wire-format-specific and dies with the package.
- The `images.claudeSubagent` chart key (`charts/tide/values.yaml`).

**Release image count:** the `.github/workflows/release.yaml` `build-images`
matrix currently carries **10** `- component:` entries (`tide-controller`,
`tide-dashboard`, `tide-stub-subagent`, `tide-credproxy`, `tide-push`,
`tide-claude-subagent`, `tide-reporter`, `tide-import`,
`tide-langgraph-verifier`, `tide-egress-proxy`). Removing the
`tide-claude-subagent` entry drops the matrix to **9** components.

## Survivor Set

The explicit D-03 caveats, each with its reason:

- **The tidepool/shadow-pair + `SystemExperiment` machinery stays.** It is
  runtime-agnostic — future experiments compare LangGraph-vs-LangGraph
  variants, not LangGraph-vs-CLI. Nothing in this machinery references the
  CLI image by name.
- **The stub-subagent image and its test harness usage stay.** `images/stub-subagent/`
  and its consumers (kind fixtures, chaos-resume tests) are independent of
  the real-Claude image being removed.
- **`internal/subagent/common/` and its compiled-in templates stay.** The 13
  templates in `internal/subagent/common/templates/` are not all CLI-only —
  `internal/eval`'s render tests and the eval harness consume them
  regardless of which runtime dispatches a given role.
- **The `Subagent` interface stays.** Pluggable-runtime is a project
  constraint (`CLAUDE.md`: "never hard-coded to Anthropic SDK"). LangGraph
  becomes the sole real implementation beside the stub — the interface
  itself is not CLI-specific and is not touched by this removal.
- **Already-published `ghcr.io/jsquirrelz/tide-claude-subagent` images stay
  pullable.** Historical `SystemExperiment` `PromotionRecord.PreviousValue`
  refs (e.g. the task rung's own recorded `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`
  previous value, `.planning/phases/60-executor-rung-migration/60-07-billable-proof/RESULT.md`)
  must still resolve to runnable images even after the image stops building
  from source and leaves the release manifest.

## Removal Prerequisite

`task_reduce.tmpl` is rendered exclusively in-pod by the CLI subagent today.
The LangGraph image has no reduce-role prompt renderer and no
winner-emission path of its own — every tidepool judge/reduce dispatch in
this project currently depends on the CLI image being present at reduce
time, independent of which rung's own image is promoted for planning or
execution.

**Sequencing (mandatory, in this order): port → prove live → flip chart
default → delete code.** The Python reduce port must land AND be proven live
on a real tidepool reduce dispatch BEFORE the chart default flips away from
the CLI image at the reduce role — otherwise every tidepool judge/reduce
dispatch breaks project-wide the moment the CLI image stops being
dispatchable. Only after the ported reduce path is proven live does deleting
`internal/subagent/anthropic/` become safe.

## Chart-Contract Exception

`charts/tide/values.yaml` is normally a FIXED, additive-only contract
(binary catches up to chart, never reverse — `CLAUDE.md`). Removing the
`images.claudeSubagent` key is a deliberate, recorded exception to that
rule.

The reason is mechanical, not stylistic: `hack/scripts/verify-chart-images-published.sh`
fails CI if the chart references any `ghcr.io/jsquirrelz/*` image absent from
the release `build-images` matrix (its own header: "fails if any
chart-referenced `ghcr.io/jsquirrelz/<name>` is absent from the release
build-images matrix"). Since the Removal Scope above also drops the
`tide-claude-subagent` matrix entry, keeping the `images.claudeSubagent`
chart key while dropping the matrix entry would either trip that gate or
leave the chart pointing at an image build that no longer exists. Both
outcomes are worse than the deliberate key removal.

This is not the first such exception. Phase 13's D-01 dropped the
`--subagent-image` Deployment flag injection from the chart — a comment
still live in `charts/tide/values.yaml` records it: "that flag was silently
forcing the stub in every v1.0.0 install and has been dropped." This
removal is the same class of deliberate, recorded fixed-contract exception,
not a precedent for casually editing `values.yaml` outside a GSD plan.

## Eval-Harness Baselines

The CLI-era token baselines in `internal/eval` (Phase 18's harness, the
Phase 19 reordering results cited in `PROJECT.md`'s v1.0.2 history) become
historical reference once the CLI runtime stops shipping — they measured a
runtime that no longer exists in the release manifest. No new baselines are
generated in this phase; regenerating them against the LangGraph runtime is
out of this phase's scope (not requested by any of MIG-06/PROV-01..04's
requirements) and is left for a future phase if and when eval-harness parity
against the promoted runtime becomes a stated requirement.
