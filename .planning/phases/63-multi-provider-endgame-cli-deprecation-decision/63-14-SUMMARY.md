---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 14
subsystem: infra
tags: [langgraph, reporter, conformance, kind, live-proof, gate-command, sandbox, wire-contract]

# Dependency graph
requires:
  - phase: 63-09
    provides: "The three-leg live conformance driver, kind fixture, and D-13 mechanical gate (TestEnabledVendorsHaveConformanceRecord) — plus the two root-caused-but-unfixed defects this plan closes (ordinary-planner Task-child emission gap; verifier read-only-sandbox gate-command EROFS failure)."
provides:
  - "pkg/dispatch.ChildCRDSpec.Prompt — the model-authored inline Task-child prompt field, the ONLY field beyond kind/name/spec, with a shared Go-emitted golden fixture pinning the wire contract cross-language."
  - "internal/reporter's inline-prompt write path: pre-flight rejections (non-Task Prompt, ambiguous SourcePath+Prompt origin, oversized Prompt), DNS-1123-subdomain name validation, and a deterministic prompts/<taskUID>/<childName>.json artifact the reporter writes before Create."
  - "verifier.childcrd.py's three-way model-authored field split (kind/name/spec/prompt) and verifier.planner_prompt.py's plan-level top-level-prompt directive."
  - "verifier.envelope.write_gate_output — the gate-command output artifact (command/exitCode/output per entry), redacted at capture, persisted beside findings.json/out.json under the same fail-soft posture."
  - "tools.run_command_in_staged_copy — the ONE shared staged-writable-copy gate-command runner used by all three gate-running call sites (executor_evidence, tools.run_gate_command, __main__._run_commands_out_of_band), closing the Task-loop verifier's read-only-sandbox EROFS defect."
  - "A live, honest test/conformance/records/anthropic.md: LEG 1 and LEG 2 now genuinely PASS (up from 1/3 in plan 63-09); LEG 3 root-caused as a fixture-content merge conflict, not a regression."
affects: [63-11, 63-12, 63-13 (CLI-deprecation removal plans — LEG 2's fix is their explicit unblock condition), any future fixture touching this project's tiny conformance main.go]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Model-authored inline content is written to the PVC by the trusted orchestrator (reporter), never the model — the same in-namespace-writer precedent Plan 59-14 established for round prompts, applied to a second write site."
    - "A reporter-owned, workspace-ROOT-level directory (prompts/<uid>/) avoids cross-UID PVC permission conflicts that a directory NESTED under a different pod's own uid-owned tree (envelopes/<uid>/) cannot avoid, even with a shared FSGroup — group-write requires the DIRECTORY's own mode bits to include it, which FSGroup does not retroactively grant."
    - "One shared staged-writable-copy helper (tools.run_command_in_staged_copy) now backs every gate-command execution site in the LangGraph image — a fix generalized from Phase 60 WR-01's single call site to all three, via a STAGING_FAILED_EXIT_CODE sentinel that lets each caller preserve its own pre-existing return contract."
    - "redact.redact_truncate is applied at the point of CAPTURE (subprocess completion), never at persistence time — the D-09 locked ordering, now also governing the new gate_output.json artifact."

key-files:
  created: []
  modified:
    - pkg/dispatch/childcrd.go
    - pkg/dispatch/childcrd_test.go
    - pkg/dispatch/testdata/envelope_out_golden.json
    - pkg/dispatch/terminal_reason_test.go
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go
    - cmd/tide-reporter/main.go
    - cmd/tide-reporter/main_test.go
    - test/integration/envtest/reporter_materialize_test.go
    - cmd/tide-langgraph-verifier/verifier/childcrd.py
    - cmd/tide-langgraph-verifier/verifier/planner_prompt.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/verifier/tools.py
    - cmd/tide-langgraph-verifier/verifier/executor_evidence.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_childcrd.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_planner_prompt.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_tools.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py
    - hack/scripts/test-verifier-readonly.sh
    - test/conformance/records/anthropic.md
    - .planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md

key-decisions:
  - "childPromptDir is a fresh, reporter-OWNED, workspace-ROOT-level directory (prompts/<taskUID>/), NOT nested under envelopes/<taskUID>/ as originally planned — a live-discovered cross-UID PVC permission conflict (subagent uid 1000 creates envelopes/<uid>/ with mode 0755, no group-write; the reporter runs uid 65532 and cannot create a subdirectory there even as an FSGroup member)."
  - "STAGING_FAILED_EXIT_CODE (-1) is a deliberate out-of-band sentinel in tools.run_command_in_staged_copy, letting each of the three gate-running callers distinguish 'staging itself failed' from 'the command ran and failed' while sharing one implementation and preserving each caller's pre-existing return shape exactly."
  - "LEG 3 is recorded FAIL, root-caused as a genuine git merge conflict between the fixture's own two Tasks (both insert new content at the identical anchor line in a 12-line main.go) — NOT fixed, per the plan's explicit instruction not to adjust the fixture to manufacture a green. This is the plan's one incomplete success criterion; see Next Phase Readiness."

requirements-completed: [PROV-03, MIG-06]

# Metrics
duration: ~1h20m
completed: 2026-08-12
---

# Phase 63 Plan 14: Gap-Closure — Inline Child Prompt, Gate-Output Evidence, Sandbox Root-Fix, Live Re-Lap Summary

**Closed both defects plan 63-09 root-caused but could not fix (ordinary-planner Task-child emission; verifier read-only-sandbox EROFS), proved both live on a fresh kind cluster (LEG 1 + LEG 2 now genuinely PASS), and root-caused — but did not fix, per the plan's own explicit instruction — a third, previously-invisible defect the two fixes exposed for the first time: a real git merge conflict between the fixture's own two Tasks.**

## Performance

- **Duration:** ~1h20m (10:10–11:27 local, git commit timestamps)
- **Completed:** 2026-08-12
- **Tasks:** 4/4 executed
- **Files modified:** 25 (0 created)

## Accomplishments

- **LEG 2 (planner-child-crd-roundtrip) genuinely PASSES, live, for the first time in this project's history.** An ordinary (non-rung) plan-level LangGraph planner emitted a Task child carrying a real inline `prompt`; the reporter wrote the promptArtifact file and stamped `spec.promptPath`; the materialized Task dispatched and committed correct, real work. Both independent evidence channels (the live `spec.promptPath` value and the file content read back off the PVC) confirmed live.
- **LEG 1 (verifier-golden-verdict) genuinely PASSES, live, for the first time.** The verifier's real `go build ./... && grep -q 'func Conform' main.go` gate command returned exit 0 inside the read-only evaluator pod's mount, producing a genuine `APPROVED` `GateDecision` — confirming the staged-copy sandbox fix.
- **A real, previously-invisible defect surfaced and was root-caused with full evidence** (a git merge conflict between the fixture's own two Tasks) — exposed only because both prior fixes let both Tasks reach `Succeeded` simultaneously for the first time. Recorded honestly as FAIL per the plan's explicit instruction, not papered over.
- **A live-discovered Rule-1 bug (cross-UID PVC directory-permission conflict) was found and fixed mid-lap**, with the fix re-verified both by a clean `make test-int-fast` (58/58) and a second, successful live re-lap.
- **The read-only-sandbox root cause was captured verbatim, live, against the pre-fix image** — the exact compiler error 63-09's own investigation could never obtain, now permanently pinned by `hack/scripts/test-verifier-readonly.sh` probes (f)/(g).

## Task Commits

Each task was committed atomically:

1. **Task 1: Inline child prompt on the wire contract, written by the reporter, read at dispatch** - `d17e7bb0` (feat)
2. **Task 2: Persist the gate command's real stdout/stderr as a retrievable artifact** - `56438b65` (feat)
3. **Task 3: Reproduce and root-fix the read-only-sandbox gate-command failure** - `6d8014e8` (fix)
4. **Task 4: Live conformance re-lap on anthropic and commit the all-PASS record** - `79d9738f` (test)

_No plan-metadata commit — this is a worktree-isolated parallel executor; STATE.md/ROADMAP.md updates are orchestrator-owned after merge._

## Files Created/Modified

- `pkg/dispatch/childcrd.go` - `ChildCRDSpec.Prompt` field (`prompt,omitempty`), the only model-authored field beyond kind/name/spec.
- `pkg/dispatch/testdata/envelope_out_golden.json` - `childCRDs` array with one Task child carrying a non-empty `prompt`; the shared Go↔Python parity anchor.
- `pkg/dispatch/terminal_reason_test.go`, `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` - both golden readers assert on the new field.
- `internal/reporter/materialize.go` - pre-flight rejections for the new field (non-Task Prompt, ambiguous origin, oversized Prompt); `buildChildMembers`' Task branch validates the child name, writes the promptArtifact via the configured writer/dir, and stamps `PromptPath`; `WithChildPromptDir` option; `generateFilterPromptFile`/`Spec` renamed to `promptArtifactFile`/`Spec` (now serves two write sites).
- `cmd/tide-reporter/main.go` - wires `WithChildPromptDir("prompts/" + cfg.TaskUID)` at the existing materialize call site (Step 8) — a workspace-root-level directory the reporter itself creates and owns, avoiding the cross-UID permission conflict `envelopes/<uid>/prompts` hit live.
- `cmd/tide-langgraph-verifier/verifier/childcrd.py` - `ChildCRDSpec.prompt` field + `MAX_PROMPT_BYTES` ceiling + Task-scoped validator; `serialize_children` omits an empty prompt key (mirrors Go's `omitempty`).
- `cmd/tide-langgraph-verifier/verifier/planner_prompt.py` - the plan-level contract now directs every Task child to also set the top-level `prompt` field.
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - promptPath read now recognizes the promptArtifact JSON shape (`.spec.prompt`), falls back to raw text for non-JSON files; `_run_commands_out_of_band` widened to a 3-tuple and delegates to the shared staged-copy helper; `write_gate_output` wired at the findings.json write site under the same fail-soft posture.
- `cmd/tide-langgraph-verifier/verifier/envelope.py` - `write_gate_output`, mirroring `write_findings`'s writer idiom exactly.
- `cmd/tide-langgraph-verifier/verifier/tools.py` - `run_command_in_staged_copy` (+ `_ensure_owner_writable`, moved here) — the ONE shared staged-copy implementation; `run_gate_command` now delegates to it.
- `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` - `_run_gate_command_against_sibling` delegates to the shared helper instead of its own (now-removed) copy of the staging logic.
- `hack/scripts/test-verifier-readonly.sh` - probes (f) (environmental fact, pins permanently) and (g) (the fix, was RED before/GREEN after).
- `test/conformance/records/anthropic.md` - the live, honest 2/3-PASS record, superseding 63-09's incomplete 1/3.
- `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md` - 63-09's LEG-2 entry marked RESOLVED; a new entry logs the LEG-3 merge-conflict finding with a recommended fix shape.
- 12 test files extended (not forked) across both languages: `pkg/dispatch/childcrd_test.go`, `internal/reporter/materialize_test.go`, `cmd/tide-reporter/main_test.go`, `test/integration/envtest/reporter_materialize_test.go`, `test_childcrd.py`, `test_planner_prompt.py`, `test_planner_dispatch.py`, `test_envelope.py`, `test_findings_artifact.py`, `test_verdict.py`, `test_tools.py`, `test_executor_evidence.py`.

## Decisions Made

- **`prompts/<taskUID>/` (workspace-root-level), not `envelopes/<taskUID>/prompts/` (nested).** Live-discovered: the planner subagent pod (`RunAsUser=1000`) creates `envelopes/<uid>/` itself with mode `0755` (owner rwx, group r-x, other r-x — no group write, despite `FSGroup=1000` nominally making the reporter's uid 65532 a supplemental member of group 1000: FSGroup does not retroactively widen a directory's own mode bits). The workspace root itself is `drwxrwxrwx`, so a fresh top-level directory the reporter creates and owns (mirroring `generate-filter/`/`tournament/`'s existing convention) sidesteps the conflict entirely.
- **`STAGING_FAILED_EXIT_CODE = -1`** as an out-of-band sentinel in the shared `tools.run_command_in_staged_copy`, so all three callers can distinguish "staging failed" from "the command ran and failed" while sharing one implementation and each preserving its own pre-existing return contract (model-facing labelled string / PASS-FAIL-unavailable summary / three-tuple).
- **LEG 3 recorded FAIL, not fixed.** The plan's own explicit instruction ("do not adjust the fixture ... to manufacture a green") and Task 4's declared file scope (`test/conformance/records/anthropic.md` only) both preclude editing `hierarchy.yaml`'s prompts, which is the only in-scope way to avoid the merge conflict. Recorded honestly with full root-cause evidence and a specific recommended fix for a follow-up plan.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Placement correction: the "neither SourcePath nor Prompt still fails at Create" pinning test belongs against a REAL API server, not the fake client**
- **Found during:** Task 1, before writing the test
- **Issue:** The plan's behavior bullet asked for this pinning test in `materialize_test.go` (fake client). Empirically verified via a throwaway scratch test that `sigs.k8s.io/controller-runtime`'s fake client does NOT enforce CRD OpenAPI/CEL validation (a Task with an empty required `PromptPath` `Create`s successfully against it) — so the assertion cannot be true where the plan asked for it.
- **Fix:** Added TC-5 to `test/integration/envtest/reporter_materialize_test.go` (a real envtest apiserver, which DOES enforce `MinLength=1`), alongside a new TC-4 for the inline-prompt success path the plan's own read_first also flagged as needing a real-API-server proof.
- **Files modified:** `test/integration/envtest/reporter_materialize_test.go`
- **Verification:** `make test-int-fast` — TC-4 and TC-5 both pass; TC-5's error message contains `promptPath` (the real CRD validation error).
- **Committed in:** `d17e7bb0`

**2. [Rule 3 - Blocking] `internal/reporter/materialize.go` import-shadowing lint failure**
- **Found during:** Task 1, `make lint`
- **Issue:** Importing the stdlib `"path"` package shadowed two existing local parameters also named `path` (`isRoundPromptPath(path string)`, `PromptWriter func(path, content string) error`) — `revive`'s import-shadowing rule failed.
- **Fix:** Removed the `"path"` import; composed the artifact path with `fmt.Sprintf` + `strings.TrimSuffix`, matching this file's own existing literal-path convention (e.g. `hosting_chain.go`'s `fmt.Sprintf("generate-filter/%s/prompt.md", ...)`).
- **Files modified:** `internal/reporter/materialize.go`
- **Verification:** `./bin/golangci-lint run` → 0 issues.
- **Committed in:** `d17e7bb0`

**3. [Rule 1 - Bug, live-discovered] Cross-UID PVC directory-permission conflict blocked the reporter's own new write path**
- **Found during:** Task 4's live re-lap (first attempt) — `tide-reporter` Job failed 3/3 attempts (`backoffLimit` exhausted) with `mkdir .../envelopes/<uid>/prompts: permission denied`.
- **Issue:** `envelopes/<uid>/prompts` (Task 1's original design) nests under a directory the SUBAGENT pod (`RunAsUser=1000`) creates with mode `0755` — no group write, despite `FSGroup=1000`. The reporter Job runs `uid 65532` (distroless nonroot) and cannot create a new subdirectory there.
- **Fix:** Changed `cmd/tide-reporter/main.go`'s `childPromptDir` to `prompts/<taskUID>` — a fresh workspace-ROOT-level directory (confirmed `drwxrwxrwx` live) the reporter creates and owns itself, mirroring the existing `generate-filter/`/`tournament/` convention. Updated the one test asserting the exact path shape (`cmd/tide-reporter/main_test.go`) and the envtest TC-4 literal (`test/integration/envtest/reporter_materialize_test.go`) plus `internal/reporter/materialize_test.go`'s example literals for consistency.
- **Files modified:** `cmd/tide-reporter/main.go`, `cmd/tide-reporter/main_test.go`, `internal/reporter/materialize_test.go`, `test/integration/envtest/reporter_materialize_test.go`
- **Verification:** Rebuilt `tide-reporter:test`, `kind load`'d it, deleted and re-applied the fixture namespace, re-ran the live lap — the reporter Job succeeded and `add-salute-function` materialized with a real `spec.promptPath`. Re-ran `make test-int-fast` (58/58) to confirm no regression.
- **Committed in:** `79d9738f` (grouped with Task 4's commit since it was discovered and fixed entirely within Task 4's live lap)

---

**Total deviations:** 3 auto-fixed (2 Rule 1, 1 Rule 3). One further finding (the LEG-3 merge conflict) was root-caused but deliberately NOT auto-fixed — see "Not auto-fixed" below, per the plan's own explicit instruction.

**Impact on plan:** All three fixes were necessary for the live proof to work at all (or to correctly interpret CRD-validation semantics) and none weakened any assertion. The reporter directory-permission fix in particular is a genuine, load-bearing production-code correction a unit-test-only development loop could never have caught (it depends on real cross-UID PVC ownership semantics on a real cluster) — exactly what this plan's live-lap discipline exists to surface.

### NOT auto-fixed (out of Task 4's declared scope, and explicitly prohibited by the plan)

**4. [Real finding, root-caused, deliberately not fixed] Git merge conflict between the fixture's own two Tasks**
- **Found during:** Task 4, second (successful) live lap — both `tide-push-<project-uid>` and both per-Plan `tide-push-wave-*` Jobs failed identically.
- **Issue:** Once both the hand-authored `conformance-fixture-task` (adds `func Conform`) and the newly-materialized `add-salute-function` (adds `func Salute`) reached `Succeeded` in the SAME run for the first time, both commits' diffs insert a new function AND a new `fmt.Println` line at the IDENTICAL anchor point in the fixture's tiny 12-line `main.go` (both prompts independently say "immediately after the existing Greeting print"). A 3-way git merge cannot reconcile two insertions at the same line without a real conflict.
- **Why not fixed:** Task 4's declared file scope is `test/conformance/records/anthropic.md` only, and the plan's own action text explicitly states: "do not adjust the fixture, the driver's assertions, or the gate command to manufacture a green." The only in-scope fix (editing `hierarchy.yaml`'s prompts) is therefore prohibited by the plan itself, not merely out of scope.
- **Significance:** This is NOT a regression in `tide-push`'s merge/integration mechanism — it correctly detected the conflict and failed loudly (`tide-push: merge conflict integrating tide/wt-<uid> into tide/run-...`) rather than silently corrupting the run branch or force-overwriting either commit. It is a fixture-content collision, invisible until this plan's Task 1 and Task 3 fixes let both Tasks reach `Succeeded` simultaneously for the first time.
- **Recommendation:** A follow-up plan should adjust one prompt's insertion instruction to target a non-colliding location (e.g. append the new `Println` at the END of `func main()` rather than "immediately after the existing Greeting print"), OR declare an explicit Task-level `dependsOn` in `hierarchy.yaml` serializing the two Tasks.
- **Logged:** `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md`, `test/conformance/records/anthropic.md`'s LEG 3 entry (full commit SHAs, diffs, and conflict messages).

## Issues Encountered

- The live re-lap required two attempts on the SAME kind cluster (deviation #3 above) — deleted and re-applied only the `tide-conformance-fixture` namespace between attempts (not the whole cluster), consistent with the constrained-VM recipe's spirit while avoiding a redundant image-build/cluster-recreate cycle.
- Two rogue dispatches recurred in this lap, matching 63-09's own documented "Levels.plan resolves for ANY plan-level dispatch" / "Project.Spec.OutcomePrompt triggers the Project's own dispatch" class: a plan-level dispatch against `conformance-fixture-verifier-task-plan` (17s, haiku-tier) and a project-level dispatch against the Project itself (17s, haiku-tier). Both completed cheaply and neither invalidated any leg assertion — the same operational, cost-only class already logged by 63-09, not a new finding.

## Known Stubs

None — every artifact this plan created or modified is directly exercised by either the automated test suites or the live driver run.

## Threat Flags

None — the new surface (`ChildCRDSpec.Prompt`, `write_gate_output`, `run_command_in_staged_copy`) is fully covered by this plan's own `<threat_model>` register (T-63-14-01 through T-63-14-SC), and no additional trust-boundary-relevant surface was introduced beyond what the plan declared. The live-lap debug Pod (`conformance-debug-gitpvc`) mounted the fixture's own PVC read/write for root-cause inspection only, was never part of any committed artifact, and was deleted before cluster teardown.

## User Setup Required

None — no external service configuration required (the Anthropic key at `~/.tide/anthropic.key` was already present per this project's durable host convention; never printed, committed, or copied anywhere).

## Next Phase Readiness

- **UPDATE (63-14-relap, 2026-08-12): the LEG-3 fixture-collision defect this plan recorded above is CLOSED and confirmed live.** A follow-up relap (`.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-14-relap/RESULT.md`, `test/conformance/records/anthropic.md`) made the two same-wave Tasks' targets structurally disjoint (`conform.go` / `salute.go`, each its own new file with its own `func init()`, instead of sharing an anchor point in `main.go`) and re-ran the live lap on a fresh kind cluster. Confirmed live: both Task branches merged locally with ZERO conflict for the first time in this fixture's history (`main.go` byte-identical to base; both new files present and correct).
- **`TestEnabledVendorsHaveConformanceRecord` remains RED for anthropic — but for a NEW, deeper, previously-invisible reason**, exposed only once the LEG-3 merge-conflict fix let an ordinary LangGraph planner's materialization survive long enough for a boundary push to attempt staging its envelope: `internal/controller/artifact_push.go`'s `plannerMaterialized` predicate assumes every planner-completed level's envelope is "GUARANTEED" to carry a planning `*.md` file (true for the pre-MIG-06 CLI-dispatched planner) — but Phase 63's MIG-06 migration moved ordinary (non-rung) planners to the LangGraph image, whose system prompt (`cmd/tide-langgraph-verifier/verifier/planner_prompt.py`) explicitly forbids the model from writing ANY file. `cmd/tide-push`'s stage-envelopes step therefore fails deterministically (5/5 retries, `no *.md under ... (a planner-completed level must have at least one)`) before the project-level boundary push can ever commit+push the run branch. Root-caused code-verified, NOT fixed — architectural (candidate fix shapes: relax the stage-envelopes `*.md` requirement for LangGraph-dispatched ordinary planners, synthesize a placeholder `*.md` at reporter-materialization time, or extend the planner's tool/prompt contract to author one), out of the relap's declared scope, and vendor-independent (a controller/tide-push contract gap, not an Anthropic-model conformance issue). Full evidence in `test/conformance/records/anthropic.md`'s LEG 3 entry and the relap's `RESULT.md`.
- **MIG-06's stated LEG-2 blocker is CLOSED and confirmed live**: the CLI subagent is no longer the only runtime that can emit materializable Task children for an ordinary planner — the LangGraph image now does this correctly, proven end-to-end (emission → materialization → dispatch → real commit). Plans 63-11/12/13 (CLI-deprecation removal) can proceed on THIS specific concern.
- **Recommended immediate next step**: a dedicated follow-up plan (not a `/gsd-quick`/`/gsd-debug` — this touches an architectural invariant in `internal/controller/artifact_push.go` and/or `cmd/tide-push`'s staging contract and/or the LangGraph planner's prompt contract) should pick one of the three candidate fix shapes recorded above, close the `plannerMaterialized`/stage-envelopes contract gap, and re-run `make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5 RECORD_OUT=test/conformance/records/anthropic.md` to produce a genuinely all-PASS record and flip `TestEnabledVendorsHaveConformanceRecord` green.
- Once anthropic's record is genuinely 3/3, plan 63-10's OpenAI conformance lap can reuse this SAME driver/fixture unmodified.
- **UPDATE (63-14-relap-2 gap closure, 2026-08-12): the `plannerMaterialized`/stage-envelopes architectural gap recorded above is CLOSED and confirmed live.** Locked fix shape (operator decision): the model authors the planning-artifact CONTENT inline on the envelope (new `EnvelopeOut.PlanningArtifact` / `ChildCRDEmission.planning_markdown`, gated to ordinary planners only); the trusted in-namespace reporter (`internal/reporter.WritePlanningArtifact`) writes it to a fresh, reporter-owned PVC location (`workspace/planning/<uid>/<filename>.md`), and `cmd/tide-push`'s `stageEnvelopeArtifacts` gained this as a THIRD `*.md` fallback (after `envelopes/<uid>/` and `worktrees/<uid>/`) — the `plannerMaterialized` invariant itself is unchanged, never relaxed. RED-first regression (`TestStageEnvelopesFallsBackToPlanningArtifactDirForOrdinaryPlanner`, `cmd/tide-push/main_test.go`) reproduced the exact defect deterministically before any fix landed. Re-ran the live lap on a fresh kind cluster: **the project-level boundary push succeeded with ZERO retries for the first time in this fixture's history** (`Project.Status.boundaryPush` empty, `BoundaryPushed=True`); direct inspection of the pushed run branch confirmed both an ordinary plan-level planner's `PLAN.md` and a rogue project-level planner's `MILESTONES.md` — real, coherent, LLM-authored Markdown — present under `.tide/planning/`.
- **A SEPARATE, PRE-EXISTING driver-script limitation now blocks LEG 3** (confirmed via git archaeology NOT a regression from this gap closure — the SAME `git ls-remote tide/wt-<uid>` check has failed identically on every prior live run since plan 63-09's first): `tide/wt-<uid>` is a branch local to the shared bare repo by design (`pkg/git.IntegrateTaskBranches` merges it in-place; only the merged run branch is ever pushed to origin). Direct inspection of the pushed run branch confirmed the underlying work IS correct (both Tasks' commits present, correctly merged, `conform.go`/`salute.go` both correct, `main.go` untouched). Recorded honestly per this round's own "no manufactured greens" instruction rather than expanding scope to redefine LEG 3's acceptance criterion (a fix-shape decision, not a bug fix) — see `test/conformance/records/anthropic.md`'s full LEG 3 entry for the recommended follow-up (verify the pushed run branch's tree instead of a remote ref the product never creates). `TestEnabledVendorsHaveConformanceRecord` remains RED for anthropic on this ONE leg alone.
- **CLOSED (63-14-relap-3, 2026-08-12): LEG 3's driver-script limitation is fixed and the anthropic record is now genuinely ALL-PASS.** `hack/scripts/conformance-provider.sh`'s LEG 3 was rewritten to wait for `Project.Status.Conditions[type=BoundaryPushed].status=True` and assert the product's actual contract against the pushed run branch (both `conform.go`/`salute.go` present with exact instructed content, >=2 task-authored commits as ancestors) instead of the never-provided `tide/wt-<uid>`-on-remote contract. A second, narrower bug surfaced live during this round's own first attempt under the new assertion (`kubectl run --rm -i`'s streaming attach dropped real container stdout, returning only kubectl's banner text) — root-caused via direct `kubectl exec` + a standalone repro (both proved the underlying work and assertion logic correct), then fixed by switching to the same create→poll→`kubectl logs`→delete pattern LEG 1/LEG 2 already use. Re-ran the full live lap on a fresh kind cluster: **LEG 1 PASS, LEG 2 PASS, LEG 3 PASS** — `go test ./pkg/dispatch/ -run TestEnabledVendorsHaveConformanceRecord -count=1` confirmed **GREEN** for anthropic, the first genuine 3/3 in this fixture's history. Full evidence: `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-14-relap/RESULT.md`'s "Third relap" section, `test/conformance/records/anthropic.md`. Cluster torn down post-run; no key material committed or echoed. **Plan 63-10's OpenAI conformance lap can now reuse this SAME driver/fixture unmodified to reach its own all-PASS record.**

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-12*

## Self-Check: PASSED

All declared modified files verified present on disk. All 4 commit hashes (`d17e7bb0`, `56438b65`, `6d8014e8`, `79d9738f`) confirmed present in `git log --oneline`.
