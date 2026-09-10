# Deferred Items — Phase 63

Out-of-scope discoveries logged during plan execution, per the executor's
scope-boundary rule (pre-existing issues in unrelated files are logged, not
fixed).

## From plan 63-07

- **`internal/subagent/anthropic/subagent.go:471` goconst (repo-wide `make lint`)**
  — `string "planner" has 6 occurrences, make it a constant (goconst)`.
  Pre-existing at this plan's base commit (`300add98`), introduced by sibling
  plan 63-05 ("relocate price table to internal/pricing with OpenAI rows",
  commit `4c6be75c`). Zero diff from plan 63-07 touches this file
  (`git diff --stat -- internal/subagent/anthropic/subagent.go` is empty on
  this plan's branch). `./bin/golangci-lint run ./internal/controller/...
  ./internal/dispatch/podjob/... ./api/...` (every package this plan
  modifies) returns 0 issues — the plan's own `make lint` acceptance
  criterion is satisfied at that scope. The repo-wide `make lint` will not
  go green until this pre-existing finding is fixed, likely as part of
  Phase 63's CLI-deprecation removal work (D-02/D-03 — this file's package
  is slated for deletion) or a small unrelated cleanup.

## From plan 63-09

- **RESOLVED by gap-closure plan 63-14 (2026-08-12), confirmed LIVE.**
  Originally: plan 63-09's live conformance run discovered that the
  LangGraph unified image's ORDINARY (non-rung) plan-level planner cannot
  emit materializable Task children: `pkg/dispatch.ChildCRDSpec.SourcePath`
  (which `internal/reporter/materialize.go` copies onto the mandatory
  `Task.Spec.PromptPath`) has no LangGraph-side producer — the Python
  `ChildCRDSpec` model had no `source_path` field, and an ordinary planner
  has no worktree/file-write tool to set one via. Fix: a new model-authored
  inline `ChildCRDSpec.Prompt` field, written to a PVC prompt artifact by
  the trusted in-namespace reporter (never the model) before Create.
  Confirmed live in plan 63-14's re-lap: the ordinary planner emitted
  Task/add-salute-function with a real inline prompt, the reporter
  materialized it with `spec.promptPath` stamped to
  `prompts/<planner-uid>/add-salute-function.json`, and the Task's own
  dispatch read the prompt and committed real, correct work — see
  `test/conformance/records/anthropic.md`'s LEG 2 entry (PASS) and
  `63-14-SUMMARY.md`. `TestEnabledVendorsHaveConformanceRecord` for
  anthropic remains RED only because of a SEPARATE, newly-surfaced defect
  (the merge-conflict entry below), not this one.
- **RESOLVED by gap-closure plan 63-14 (2026-08-12).** Root-caused with
  captured evidence (hack/scripts/test-verifier-readonly.sh probes (f)/(g)):
  `__main__._run_commands_out_of_band` and `tools.run_gate_command` both ran
  the gate command with `cwd=worktree_dir` DIRECTLY inside the pod's
  read-only `/workspace` mount (`internal/dispatch/podjob/jobspec.go`'s
  `opts.ReadOnly` variant). For the conformance fixture's single-`package
  main` module, `go build ./...` writes its output binary into cwd, which
  fails `EROFS`: `open <module>: read-only file system` — CONFIRMED the
  original read-only-cwd hypothesis exactly, live, via probe (g) against the
  pre-fix image (`exit_code=1`, the identical error probe (f) reproduces
  directly). Phase 60 WR-01 had already fixed this exact defect class for
  ONE call site (`executor_evidence._run_gate_command_against_sibling`, the
  executor-floor evaluation path) but never generalized it to the Task-loop
  verifier's own gate path — this plan closes that gap. Fix: the
  staged-copy-run-cleanup body is now ONE shared implementation
  (`tools.run_command_in_staged_copy` + `tools._ensure_owner_writable`),
  used by all three gate-running call sites
  (`executor_evidence._run_gate_command_against_sibling`,
  `tools.run_gate_command`, `__main__._run_commands_out_of_band`). Probe (g)
  now returns `exit_code=0` against the same read-only mount. This was the
  cause of LEG 3's branch (real, confirmed via direct PVC/bare-repo
  inspection) never being pushed to the remote — the Task loop never
  reached `Succeeded`.

## From plan 63-14

- **RESOLVED by gap-closure relap 63-14-relap (2026-08-12), confirmed LIVE.**
  Once plan 63-14's Tasks 1-3 fixes let BOTH of the conformance fixture's
  Tasks (`conformance-fixture-task` and the materialized
  `add-salute-function`) reach `Succeeded` in the SAME run for the first
  time, the boundary-push AND both per-Plan wave-push Jobs all failed
  identically: `tide-push: merge conflict integrating tide/wt-<uid> into
  tide/run-conformance-fixture-project-<n>`. Root-caused via direct
  bare-repo inspection: both Tasks' commits independently add a NEW
  function immediately after `Greeting` AND insert a NEW `fmt.Println` line
  at the EXACT SAME anchor point in `func main()` — a false independence
  declaration in the FIXTURE, not a TIDE product bug. Fixed by making both
  Tasks' targets structurally disjoint (each creates its OWN new file —
  `conform.go` / `salute.go`, each with its own `func init()` print —
  instead of sharing an anchor point in `main.go`). Confirmed live: both
  Task branches merged locally with ZERO conflict for the first time in
  this fixture's history (`main.go` byte-identical to base; both new files
  present and correct; both per-Plan wave-push Jobs printed `merged 2 task
  branch(es) ... locally`, exit 0). Full evidence in
  `test/conformance/records/anthropic.md`'s LEG 3 entry,
  `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-14-relap/RESULT.md`,
  and `63-14-SUMMARY.md`'s Next Phase Readiness.

## From plan 63-14-relap

- **NEW, root-caused, NOT fixed (architectural — out of this relap's
  declared scope, which was the fixture-content collision above).** Once
  the disjoint-file fix let `conformance-fixture-planner-plan`'s real
  LangGraph planner materialize a child AND survive long enough for a
  boundary push to attempt staging its envelope, the project-level boundary
  push (`tide-push-<project-uid>`) failed deterministically on all 5 retry
  attempts (`Project.Status.boundaryPush.attempts=5`,
  `lastError=artifact-stage-failed`): `tide-push: stage-envelopes: no *.md
  under /workspace/envelopes/<project-uid> or
  /workspace/worktrees/<project-uid> (a planner-completed level must have
  at least one)`. Root cause (code-verified): `internal/controller/artifact_push.go`'s
  `plannerMaterialized` predicate's own doc comment asserts an invariant —
  "a level's planner has completed and its planning *.md envelope is
  GUARANTEED present on the shared PVC" — that Phase 63's MIG-06 migration
  broke for ordinary (non-rung) planners: `render_planner_system_prompt`
  (`cmd/tide-langgraph-verifier/verifier/planner_prompt.py`) explicitly
  instructs the LangGraph planner role to terminate ONLY via structured
  `ChildCRDEmission`, never via `write_file` — so an ordinary LangGraph
  planner never writes any file, markdown or otherwise. Direct PVC
  inspection confirmed both the real Plan-level planner's envelope and a
  rogue project-level planner dispatch's envelope (matching 63-09/63-14's
  already-documented `Project.Spec.OutcomePrompt` rogue-dispatch class)
  carry `in.json`/`out.json`/`children/*.json` but no `*.md`. Vendor-
  independent; blocks LEG 3 (executor-smoke) from PASS and therefore
  `TestEnabledVendorsHaveConformanceRecord` from green for anthropic, even
  though the original fixture-collision defect is now fixed. **Recommended
  fix** (dedicated follow-up plan, NOT a `/gsd-quick`/`/gsd-debug` — this is
  an architectural decision): pick one of (1) relax `cmd/tide-push`'s
  stage-envelopes `*.md` requirement for LangGraph-dispatched ordinary
  planner levels, (2) have the reporter synthesize a placeholder planning
  `*.md` at materialization time, or (3) extend the planner's tool/prompt
  contract to author a minimal one. Full evidence in
  `test/conformance/records/anthropic.md`'s LEG 3 entry and
  `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-14-relap/RESULT.md`.

## From plan 63-12

- **Pre-existing, unrelated to this plan's diff.** `.github/workflows/release.yaml`'s
  own prose ("Gate 4 — build and push all 8 component images", "8 matrix
  jobs" — three occurrences) has been stale since `tide-import`,
  `tide-langgraph-verifier`, and `tide-egress-proxy` were added to the
  `build-images` matrix without updating the count. The real count was 10
  before this plan (matching the decision doc's Removal Scope), and is 9
  after this plan's `tide-claude-subagent` removal — not 8. This plan's own
  two touched comments (the QEMU-rationale ones) were corrected to no
  longer cite the removed image by name; the pre-existing "8" miscount in
  the surrounding job-header comments is separate, unrelated drift, left
  untouched.
- **Pre-existing, cosmetic, unrelated to this plan's diff.**
  `api/v1alpha3/project_types.go:209`'s `SubagentConfig.Image` doc comment
  still cites `Example: "ghcr.io/jsquirrelz/tide-claude-subagent:v0.1.0"`.
  Purely an illustrative doc-comment string (not a functional default; the
  real default is `subagent.defaults.image`, already flipped to the
  LangGraph image in plan 63-11), not in this plan's `files_modified`, and
  not caught by this plan's own `.go`-file acceptance grep (which targets
  the `subagent/anthropic` package-path substring, not the
  `tide-claude-subagent` image-name substring). Left for a future
  doc-polish pass.
- **Pre-existing, unrelated to this plan's diff.**
  `test/integration/kind/testdata/{verify-panel-fixture,billable-judge-fixture}/*.yaml`
  (4 files) and `hack/check-pricing-drift.sh` still name
  `internal/subagent/anthropic/subagent.go:readPromptArtifact` in comments
  describing a pattern now implemented by the LangGraph image instead —
  accurate in spirit, stale in the specific file citation. Not `.go` files,
  not in `files_modified`, left untouched.
- **Pre-existing, unrelated to this plan's diff.**
  `examples/projects/{large,dogfood}/*.yaml` (5 files) contain
  historical/example `outcomePrompt` text instructing a past or example run
  to mirror `internal/subagent/anthropic/`'s layering for a hypothetical
  Codex/OpenAI subagent. Point-in-time example artifacts, not live specs,
  not `.go` files, not in `files_modified`, left untouched.

## From plan 63-13

- **Pre-existing, architectural, out of this plan's declared repoint scope.**
  `examples/projects/large/project.yaml`'s `outcomePrompt` (and its
  duplicate in `docs/project-authoring.md`'s large-sample walkthrough
  snippet) instructs TIDE to author `internal/subagent/openai/` "mirroring
  the existing `internal/subagent/anthropic/` layout" — a directory this
  same phase's plan 63-12 deleted. This plan's Task 1/Task 2 scope was
  narrowly the `subagent.image` pin and its immediately-adjacent comment
  (per the plan's own `read_first`/`action` text); it did not extend to
  the outcomePrompt's content, because "what should the acceptance/large
  sample author now that its mirror target is gone" is a genuine design
  decision (a new scaffold target, a different multi-provider
  demonstration, or a rewritten outcome entirely), not a mechanical
  repoint. Left for a future doc/sample-content plan.
- **Pre-existing, larger than this plan's declared scope.**
  `docs/INSTALL.md`'s "Maintainer: image-publish pipeline" image-to-
  Dockerfile table and its surrounding prose ("The 6 TIDE component
  images...", "for each of the 6 images", "for each of the 7 images") were
  already internally inconsistent and stale before this plan — the table
  never listed `tide-reporter`, `tide-import`, `tide-langgraph-verifier`,
  or `tide-egress-proxy` even though all four are real, chart-referenced,
  release-matrix images (confirmed by this plan's own `make
  verify-chart-images-published` gate: 9 images). This plan's Task 1
  action was narrowly "remove the row for the deleted image and confirm
  every remaining row's Dockerfile path exists" — done, and the 5
  remaining rows all resolve. Completing the table (adding the 4 missing
  rows, reconciling the "6"/"7" counts against the real 9) is a separate,
  larger INSTALL.md-freshness pass, not a CLI-removal repoint.

## From the Phase 63 code review (WR-04 — tracked, not code-fixed)

- **OpenAI billing-halt classifier + price rows await first-live-incident
  calibration (accepted residual of the recorded D-12/D-15 operator
  decisions).** `internal/credproxy/billing_openai.go`'s
  `isOpenAIQuotaExhaustion` matches only HTTP 429 +
  `error.type == "insufficient_quota"` or the four documented `error.code`
  values, and every `internal/pricing/pricing.go` OpenAI row is
  docs-transcribed 2026-08-08 with no console-verified replay — both
  deliberately fail-closed, both unverified against a real incident/invoice.
  Follow-up, first time a real OpenAI 429/403 quota body or invoice is
  captured live: widen `openAIQuotaExhaustionCodes`/the status check to
  match the observed shape (mirror how the Anthropic "credit balance"
  string earned its match), and replay-verify the price rows against the
  console actuals (the D-15 posture the Anthropic table earned in Phase 18).
  Until then the weekly `hack/check-pricing-drift-openai.sh` job is the
  standing guard — keep it scheduled and monitored.

## From the Phase 63 code review (IN-04 — conscious carry)

- **`internal/reporter/tracesynth.go` is fully dormant post-CLI-removal**
  (no in-tree subagent image emits the events.jsonl stream-json format it
  parses; LangGraph self-instruments via `SelfInstruments`, the stub emits
  none). Retention is intentional — it is the ADAPT-01 adapter contract for
  a future non-self-instrumenting Subagent implementation, and
  `synthesizeSpans` tolerates the missing file silently. Carried
  consciously: if no such adapter materializes by the next cleanup pass,
  this file is a removal candidate.

## From the 63-14-relap-2 gap closure (this plan)

- **Not a defect — resolved by the standard build flow.** A bare `go build
  ./...` fails on `cmd/tide-demo-init/main.go:112:12: pattern all:fixture:
  no matching files found` in a fresh worktree checkout: `//go:embed
  all:fixture` needs `cmd/tide-demo-init/fixture/` materialized first via
  `make demo-fixture` (`go generate ./cmd/tide-demo-init/...`), which the
  gitignored source-of-truth lock never checks in. `make lint`/`make vet`
  both depend on `demo-fixture` and run clean. Noted here only because it
  briefly looked like a regression before `make lint`'s dependency chain
  resolved it — zero diff from this plan touches `cmd/tide-demo-init/`.
