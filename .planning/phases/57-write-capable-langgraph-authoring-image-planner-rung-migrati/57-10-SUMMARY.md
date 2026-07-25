---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 10
subsystem: infra
tags: [egress, proxy, networkpolicy, kubernetes, helm, dispatch]

# Dependency graph
requires:
  - phase: 57 (plan 57-09)
    provides: subagent.egress chart config surface, the default proxy backend's Service (`{{ include "tide.fullname" . }}-egress-proxy`, port `subagent.egress.proxy.port`), and the deny-all-except-{proxy,DNS} NetworkPolicy that requires this plan's env wiring to be enforceable
provides:
  - TIDE_EGRESS_PROXY_ENDPOINT manager env, defaulting to empty (proxying off)
  - EgressProxyEndpoint threaded through PlannerReconcilerDeps, TaskReconcilerDeps, and systemloop.ExperimentDeps to all 10 podjob.BuildJobSpec call sites
  - HTTPS_PROXY/HTTP_PROXY/NO_PROXY (+ lowercase) stamped on the subagent container for every JobKind, with the credproxy loopback endpoint (127.0.0.1) explicitly excluded from proxying
affects: [57-11, 57-12]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "buildEgressProxyEnv(opts) extracted-function idiom, mirroring buildOTLPEnv/buildWorktreeCheckoutContainer's existing 'extract to keep BuildJobSpec's gocyclo down' precedent"
    - "chart env-injection marker block (phase57-egress-proxy-endpoint-injected) anchored on the nearest prior marker (phase53-verifier-image-env-injected) in hack/helm/augment-tide-chart.sh's idempotent python heredoc"

key-files:
  created: []
  modified:
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/task_controller.go
    - internal/controller/plan_controller.go
    - internal/controller/milestone_controller.go
    - internal/controller/phase_controller.go
    - internal/controller/project_controller.go
    - internal/controller/level_verify.go
    - internal/systemloop/experiment_controller.go
    - cmd/manager/main.go
    - hack/helm/augment-tide-chart.sh
    - charts/tide/templates/deployment.yaml

key-decisions:
  - "EgressProxyEndpoint threaded onto ALL THREE dual-wiring Deps structs (PlannerReconcilerDeps, TaskReconcilerDeps, systemloop.ExperimentDeps) and all 10 podjob.BuildJobSpec call sites across the codebase (task/plan/milestone/phase/project controllers, level_verify.go, System-loop evaluator dispatch) — not just the 2 sites the plan's interfaces block named — because grepping every BuildJobSpec/BuildOptions call site showed the System-loop evaluator dispatch (JobKindVerifier) and the repair/reduce-CR/planner-dispatch call sites all read from the same r.Deps.CredproxyImage source, so leaving any of them unwired would reproduce the exact T-57-10-05 dual-wiring-miss threat this plan's own threat register calls out"
  - "Extracted the proxy-env block into buildEgressProxyEnv (mirroring buildOTLPEnv) after golangci-lint's gocyclo check flagged BuildJobSpec at complexity 31 (>30) with the block inline — no behavior change, same tests pass"

patterns-established:
  - "buildEgressProxyEnv(opts) as the single source of the six proxy env vars — future JobKinds or dispatch call sites just need to populate opts.EgressProxyEndpoint from their Deps struct"

requirements-completed: [MIG-01]

# Metrics
duration: ~40min
completed: 2026-07-25
---

# Phase 57 Plan 10: Egress-Proxy Env Wiring on Dispatch Pods Summary

**Every dispatch pod (executor, planner, verifier — 10 BuildJobSpec call sites) now routes subprocess HTTP/HTTPS traffic through the chart's egress proxy via HTTPS_PROXY/HTTP_PROXY/NO_PROXY, with the localhost credproxy sidecar explicitly NO_PROXY-excluded so provider credentials never leave the pod.**

## Performance

- **Duration:** ~40 min (commit-to-commit)
- **Completed:** 2026-07-25
- **Tasks:** 3 (all `type="auto"`)
- **Files modified:** 13 (12 modified across two commits plus one chart-generated file, one gocyclo-driven refactor commit)

## Accomplishments

- `cmd/manager/main.go` reads `TIDE_EGRESS_PROXY_ENDPOINT` (empty default = proxying off) and threads it onto `PlannerReconcilerDeps`, `TaskReconcilerDeps`, and `systemloop.ExperimentDeps` — the same 3-site dual-wiring parity `VerifierImage` already establishes.
- `podjob.BuildOptions` gained an `EgressProxyEndpoint` field, populated at all 10 `BuildJobSpec` call sites (task executor/verifier/repair/reduce, plan/milestone/phase/project planner dispatch, plan-check verifier, phase/milestone/project level-verify, System-loop evaluator dispatch) — none silently exempted.
- `internal/dispatch/podjob/jobspec.go`'s new `buildEgressProxyEnv` helper stamps `HTTPS_PROXY`/`https_proxy`, `HTTP_PROXY`/`http_proxy`, and `NO_PROXY`/`no_proxy` (covering `127.0.0.1`, `localhost`, `::1`, `.svc`, `.svc.cluster.local`) on the subagent container only when the endpoint is set — an empty endpoint leaves the PodSpec byte-identical to today.
- `hack/helm/augment-tide-chart.sh` gained a `phase57-egress-proxy-endpoint-injected` marker block rendering `TIDE_EGRESS_PROXY_ENDPOINT` gated on `subagent.egress.enabled`, built from plan 57-09's egress-proxy Service name + `subagent.egress.proxy.port`; `charts/tide/templates/deployment.yaml` regenerated via `make helm` and verified idempotent (identical checksum across repeated runs).
- Table-driven tests in `jobspec_test.go` pin both postures (endpoint empty → byte-identical env; endpoint set → all six vars, correct values, NO_PROXY coverage), the credproxy-exclusion regression (ANTHROPIC_BASE_URL stays loopback, its host appears in NO_PROXY), and per-JobKind coverage (executor/planner/verifier all get the proxy env).

## Task Commits

Each task was committed atomically:

1. **Task 1: Thread a resolved egress-proxy endpoint from chart env into BuildJobSpec options** - `d9390482` (feat)
2. **Task 2: Emit proxy env vars on the subagent container with credproxy excluded** - `f1d280e4` (feat)
3. **Task 3: PodSpec tests for both egress postures** - `1a099dec` (test)

**Follow-up fix (within Task 2/3 scope):** `3cd1d6af` (refactor) — extracted the proxy-env block to `buildEgressProxyEnv` after `make lint`'s gocyclo check flagged `BuildJobSpec` over its complexity-30 limit.

_No separate plan-metadata commit — SUMMARY.md is committed as part of the worktree wave-merge protocol; STATE.md/ROADMAP.md updates are owned by the orchestrator._

## Files Created/Modified

- `internal/dispatch/podjob/jobspec.go` - `EgressProxyEndpoint` BuildOptions field + `buildEgressProxyEnv` helper
- `internal/dispatch/podjob/jobspec_test.go` - 4 new tests covering both postures, credproxy exclusion, and all 3 JobKinds
- `internal/controller/dispatch_helpers.go` - `EgressProxyEndpoint` field on `PlannerReconcilerDeps`
- `internal/controller/task_controller.go` - `EgressProxyEndpoint` field on `TaskReconcilerDeps`; threaded at 4 `BuildJobSpec`/`opts` sites (verifier, executor, repair-attempt, reduce-CR)
- `internal/controller/plan_controller.go` - threaded at planner dispatch + plan-check verifier sites
- `internal/controller/milestone_controller.go`, `phase_controller.go`, `project_controller.go` - threaded at each level's planner dispatch site
- `internal/controller/level_verify.go` - threaded at the shared phase/milestone/project level-verify dispatch site
- `internal/systemloop/experiment_controller.go` - `EgressProxyEndpoint` field on `ExperimentDeps`; threaded at the System-loop evaluator dispatch site
- `cmd/manager/main.go` - `TIDE_EGRESS_PROXY_ENDPOINT` env read + 3-site dual wiring
- `hack/helm/augment-tide-chart.sh` - new marker-guarded env-injection block
- `charts/tide/templates/deployment.yaml` - regenerated via `make helm`

## Decisions Made

See `key-decisions` in frontmatter. Highlights:

- Widened the wiring surface from the plan's 2 explicitly-named sites to all 10 real `BuildJobSpec` call sites (verified by grepping `= podjob.BuildJobSpec(` and `CredproxyImage:` across the whole codebase) — every site reads from the same per-reconciler `Deps` struct's `CredproxyImage`, so any site left unwired would reintroduce the T-57-10-05 dual-wiring-miss threat this plan's own threat register exists to prevent. `internal/dispatch/podjob/backend.go`'s `PodJobBackend` (fixture-only, no `VerifierImage` field either) was deliberately left out — it never participates in the `VerifierImage` dual-wiring pattern this plan mirrors.
- Extracted the runtime env-emission block into its own function (`buildEgressProxyEnv`) rather than leaving it inline, after `make lint` flagged `BuildJobSpec`'s cyclomatic complexity at 31 (>30) — the exact pattern the file's own `buildOTLPEnv`/`buildWorktreeCheckoutContainer` comments already document as precedent.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] BuildJobSpec exceeded gocyclo's complexity-30 limit with the proxy-env block inline**
- **Found during:** Task 2/3, running `make lint` per the plan's own `<verification>` block
- **Issue:** `golangci-lint`'s `gocyclo` check reported `BuildJobSpec` at complexity 31 (> 30) once the `if opts.EgressProxyEndpoint != ""` block landed inline, blocking `make lint`.
- **Fix:** Extracted the block into `buildEgressProxyEnv(opts BuildOptions) []corev1.EnvVar`, called via `subagentEnv = append(subagentEnv, buildEgressProxyEnv(opts)...)` — the identical extraction idiom `buildOTLPEnv` already uses for the same reason.
- **Files modified:** `internal/dispatch/podjob/jobspec.go`
- **Verification:** `go test ./internal/dispatch/podjob/... -count=1` still green; `make lint`'s gocyclo finding on `jobspec.go` cleared (confirmed via re-run).
- **Committed in:** `3cd1d6af`

**2. [Rule 2 - Missing critical] Widened wiring to all 10 BuildJobSpec call sites, not just the 2 named in the plan's interfaces block**
- **Found during:** Task 1
- **Issue:** The plan's interfaces block named `cmd/manager/main.go` and `internal/controller/dispatch_helpers.go` as "the reconciler Deps structs," but `TaskReconcilerDeps` actually lives in `task_controller.go`, and grepping `= podjob.BuildJobSpec(` surfaced 11 total call sites (10 real dispatch sites + 1 fixture-only `PodJobBackend`) across 6 files, all reading from one of three Deps structs.
- **Fix:** Added the `EgressProxyEndpoint` field to all three Deps structs (`PlannerReconcilerDeps`, `TaskReconcilerDeps`, `systemloop.ExperimentDeps`) and threaded it at every real call site.
- **Files modified:** `internal/controller/task_controller.go`, `plan_controller.go`, `milestone_controller.go`, `phase_controller.go`, `project_controller.go`, `level_verify.go`, `internal/systemloop/experiment_controller.go`, `cmd/manager/main.go`
- **Verification:** `grep -c "EgressProxyEndpoint:" cmd/manager/main.go` = 3, matching `VerifierImage:`'s own 3-site count; `go build ./internal/... ./cmd/manager/...` exits 0.
- **Committed in:** `d9390482`

---

**Total deviations:** 2 auto-fixed (1 blocking lint gate, 1 missing-critical-functionality wiring gap)
**Impact on plan:** Both fixes are necessary for the plan's own stated success criteria ("An egress-proxy endpoint flows from chart values to every dispatch PodSpec") and its own `<verification>` block (`make lint` exits 0) to actually hold. No scope creep — the extraction reuses an existing in-file pattern verbatim, and the wider wiring reuses the existing per-reconciler Deps mechanism rather than introducing new architecture.

## Issues Encountered

- `go test ./internal/controller/... -run TestControllers` intermittently failed one unrelated spec (`project_boundary_push_test.go:685`, a W-2 TidePush boundary-push retry test with a tight 5s `Eventually` bound) on isolated re-runs while this worktree shared the host with concurrent `make lint`/`make test` invocations and other active agent worktrees. The same suite passed green (`ok`, 125.8s, 76.3% coverage) in the full `make test` run earlier in this session, after all three task commits had landed. The failing spec never references `BuildJobSpec`, `EgressProxyEndpoint`, or any symbol this plan touches. Logged to `deferred-items.md` as a CPU-contention flake matching the pre-existing, already-tracked "layer-a-envtest-flakes-pr9" issue in STATE.md — not fixed here (unrelated code path).
- `make lint` exits non-zero solely due to the pre-existing `span_emission.go:206` `goconst` finding (last touched by an unrelated Phase 54 commit, already documented by plan 57-07 as pre-existing and out of scope). This plan's own gocyclo contribution to `make lint` was fixed (see deviation 1 above).

## Known Stubs

None — no stub patterns introduced by this plan.

## User Setup Required

None — `subagent.egress.enabled` defaults to `false` (inherited from plan 57-09); `TIDE_EGRESS_PROXY_ENDPOINT` only renders when an operator opts in.

## Next Phase Readiness

- Plan 57-11's kind test (`test/integration/kind/egress_policy_test.go`) can now deploy a real dispatch pod with `subagent.egress.enabled=true` and observe live HTTPS_PROXY/NO_PROXY env on the subagent container, closing the loop plan 57-09 (NetworkPolicy) and this plan (env wiring) opened together.
- No blockers. `go build ./internal/... ./cmd/manager/... ./pkg/...`, `go vet` (same scope), `go test ./internal/dispatch/podjob/...`, `make test` (Layer A envtest, full run), `make helm && git diff --exit-code charts/`, `make helm-lint-validate`, and `make verify-chart-reproducible` all pass at HEAD of this plan. `make lint` is red only on the pre-existing, out-of-scope `span_emission.go` finding documented above.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-25*

## Self-Check: PASSED
