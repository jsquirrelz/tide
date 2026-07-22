---
phase: 54-runtime-selection-foundation-observability-gap-closure
plan: 04
subsystem: infra
tags: [opentelemetry, otlp, helm, kubernetes, langgraph, phoenix, vendor-selection]

# Dependency graph
requires:
  - phase: 54-01
    provides: resolveVendor + vendor registry (pkg/dispatch/vendor_registry.go), CRD Vendor fields, manager vendor env parsing (cmd/manager/env.go resolvePerLevelVendors, main.go TIDE_VERIFIER_VENDOR read + fail-closed ValidateVendor)
  - phase: 54-03
    provides: resolveVerifierVendor, the three verifier sites resolving real vendors, UnsupportedVendor gate
provides:
  - "internal/dispatch/podjob BuildOptions.OTLPEndpoint / OTLPHeadersSecret + conditional env wiring on the verifier/subagent Job (D-11) — mirrors reporter_jobspec.go's endpoint+headers-secretKeyRef+BSP-batch-cap shape exactly"
  - "the three verifier dispatch sites (task_controller.go dispatchVerifier, plan_controller.go plan-check, level_verify.go dispatchLevelVerifier) now forward r.Deps.OTLPEndpoint/OTLPHeadersSecret into the verifier Job — closes the SC3 export path end to end"
  - "chart-tier vendor knobs: subagent.defaults.vendor / subagent.levels.<level>.vendor / subagent.verify.vendor render TIDE_DEFAULT_VENDOR_{MILESTONE,PHASE,PLAN,TASK} + TIDE_VERIFIER_VENDOR, completing the three-tier chain 54-01 built the manager side of"
affects: [54-05, 58, 65]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "OTLP endpoint/headers-secret Job-env wiring (reporter_jobspec.go's shape) ported to a second, longer-lived Job type (podjob.BuildOptions) via a small extracted helper (buildOTLPEnv) to stay under the gocyclo threshold, mirroring buildWorktreeCheckoutContainer's own extraction precedent"
    - "chart deployment.yaml env injection via marker-anchored Python re.sub blocks in hack/helm/augment-tide-chart.sh — new blocks (phase54-vendor-env-injected, phase54-verify-vendor-env-injected) follow the exact TIDE_DEFAULT_MODEL_*/TIDE_VERIFIER_MODEL unconditional-vs-guarded shape"

key-files:
  created: []
  modified:
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - internal/controller/task_controller.go
    - internal/controller/plan_controller.go
    - internal/controller/level_verify.go
    - hack/helm/tide-values.yaml
    - hack/helm/augment-tide-chart.sh
    - charts/tide/values.yaml
    - charts/tide/templates/deployment.yaml
    - test/integration/kind/verify_chart_config_test.go

key-decisions:
  - "charts/tide/values.yaml and templates/deployment.yaml are NOT hand-edited directly — they are helmify-generated + hack/helm/augment-tide-chart.sh-augmented on every `make helm-controller`. Edited the actual source of truth (hack/helm/tide-values.yaml + the augment script) and regenerated via `make helm-controller`, then verified zero drift via `make verify-chart-reproducible`."
  - "Per-level chart vendor defaults are deliberately left UNSET in values.yaml (unlike per-level model, which sets a distinct value per level) — D-02's flat-fallback semantics mean every level resolves to subagent.defaults.vendor (anthropic) by default; --set subagent.levels.<level>.vendor=<value> still works as an override without the key pre-declared."
  - "Extracted buildOTLPEnv() out of podjob.BuildJobSpec — the inline OTLP conditional-append pushed cyclomatic complexity from <=30 to 32, tripping gocyclo. Extraction (mirroring the existing buildWorktreeCheckoutContainer pattern) resolved it cleanly with zero behavior change."
  - "Requirements MIG-03/OBS-05 are NOT marked complete by this plan. 54-05-PLAN.md (wave 4, depends_on this plan) re-declares both requirement IDs and is the live-proof plan (SC3 — a live billable LangGraph dispatch on kind with Phoenix) that actually verifies OBS-05's 'spans verified live parenting correctly' criterion end to end. Marking these complete here, before that live proof runs, would repeat this project's documented 'wired but never ran the shipped path' defect class (STATE.md Accumulated Context)."

patterns-established:
  - "Chart source-of-truth discipline: hack/helm/*.yaml + hack/helm/augment-tide-chart.sh are the files to edit; charts/tide/ is a generated + committed artifact, verified reproducible via `make verify-chart-reproducible`."

requirements-completed: []  # Deferred to 54-05 (live-proof plan, same requirement IDs) — see key-decisions.

# Metrics
duration: 19min
completed: 2026-07-21
---

# Phase 54 Plan 04: OTLP Job-Env Wiring + Chart Vendor Knobs Summary

**Verifier Jobs now carry OTLP export env (endpoint + optional headers-secretKeyRef + BSP batch cap) mirroring the reporter Job's pattern, and the chart renders TIDE_DEFAULT_VENDOR_{MILESTONE,PHASE,PLAN,TASK}/TIDE_VERIFIER_VENDOR — completing the vendor three-tier chain and unblocking SC3's live Phoenix export proof.**

## Performance

- **Duration:** 19 min
- **Started:** 2026-07-21T21:13:18-04:00
- **Completed:** 2026-07-21T21:32:00-04:00
- **Tasks:** 3 (Task 1 was TDD: RED + GREEN)
- **Files modified:** 10

## Accomplishments
- `podjob.BuildOptions` gained `OTLPEndpoint`/`OTLPHeadersSecret` fields with the exact reporter_jobspec.go env-block shape (endpoint + hardcoded `OTEL_BSP_MAX_EXPORT_BATCH_SIZE=6` + optional `Optional:true` secretKeyRef-sourced headers) — the long-running verifier/subagent Job never had OTLP env wiring before this plan.
- All three verifier dispatch sites (task, plan-check, level-verify) now forward `Deps.OTLPEndpoint`/`Deps.OTLPHeadersSecret` into the Job — the Deps structs and main.go dual-wiring were already in place from the reporter-Job work, so only the three call sites needed the two new field assignments.
- Chart vendor knobs land: `subagent.defaults.vendor: anthropic`, `subagent.verify.vendor: ""`, plus deployment.yaml env forwarding for all four per-level defaults and the guarded verifier vendor — default install renders `anthropic` everywhere and zero `TIDE_VERIFIER_VENDOR`, byte-identical to pre-plan behavior.
- Added 4 new helm-template contract tests guarding the new augment blocks against a future helmify regeneration silently dropping them (the v1.0.8 release-cascade lesson CLAUDE.md documents).

## Task Commits

Each task was committed atomically:

1. **Task 1 (RED): failing test for verifier Job OTLP env wiring** - `d7db6880` (test)
2. **Task 1 (GREEN): podjob BuildOptions OTLP fields + env wiring** - `b483363d` (feat)
3. **Task 2: thread OTLP through the three verifier dispatch sites** - `c23866cb` (feat)
4. **Task 3: chart vendor knobs + env forwarding + precedence prose** - `100125a1` (feat)

_Task 1 used TDD (RED → GREEN); Tasks 2 and 3 were plain `type="auto"` with no `tdd="true"` attribute._

## Files Created/Modified
- `internal/dispatch/podjob/jobspec.go` - `BuildOptions.OTLPEndpoint`/`OTLPHeadersSecret` + `buildOTLPEnv()` helper wired into `BuildJobSpec`'s subagent env
- `internal/dispatch/podjob/jobspec_test.go` - 3 new tests: endpoint present, headers-secretKeyRef present, both-absent-when-endpoint-empty
- `internal/controller/task_controller.go` - `dispatchVerifier`'s `BuildOptions` literal now sets `OTLPEndpoint`/`OTLPHeadersSecret` from `r.Deps`
- `internal/controller/plan_controller.go` - plan-check verifier dispatch, same two fields
- `internal/controller/level_verify.go` - `dispatchLevelVerifier`'s shared `BuildOptions` literal, same two fields from `deps`
- `hack/helm/tide-values.yaml` - source of truth: `subagent.defaults.vendor: anthropic`, `subagent.verify.vendor: ""`, precedence prose extended with the Vendor axis
- `hack/helm/augment-tide-chart.sh` - two new deployment.yaml injection blocks (`phase54-vendor-env-injected`, `phase54-verify-vendor-env-injected`)
- `charts/tide/values.yaml` / `charts/tide/templates/deployment.yaml` - regenerated via `make helm-controller` (generated artifacts, not hand-edited)
- `test/integration/kind/verify_chart_config_test.go` - 4 new tests: static-grep augment-block guards (x2) + live `helm template` default-render/override assertions (x2)

## Decisions Made
- Discovered mid-Task-3 that `charts/tide/values.yaml`/`deployment.yaml` are generated artifacts (helmify + `hack/helm/augment-tide-chart.sh`), not hand-editable despite CLAUDE.md's "values.yaml is a FIXED contract" framing referring to *changing the chart's declared surface*, not *which file to edit*. Edited `hack/helm/tide-values.yaml` (confirmed byte-identical to `charts/tide/values.yaml` via `diff` before editing) and the augment script, then ran `make helm-controller` to regenerate, and confirmed zero drift with `make verify-chart-reproducible`. This is the correct-and-only way to keep the chart reproducible per the repo's own CI gate.
- Extracted `buildOTLPEnv()` out of `BuildJobSpec` when the inline conditional-append pushed `gocyclo` from ≤30 to 32 (Task 1) — see Deviations below.
- Left per-level chart vendor values unset in `values.yaml` (D-02's flat-fallback semantics: vendor doesn't differ per level by default, unlike model) — see key-decisions in frontmatter.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Extracted buildOTLPEnv() to fix a gocyclo lint failure**
- **Found during:** Task 1, after the GREEN implementation and passing tests
- **Issue:** The inline OTLP conditional-append block in `BuildJobSpec` pushed the function's cyclomatic complexity from its prior value to 32, tripping golangci-lint's `gocyclo` threshold (>30). `make lint` failed with `cyclomatic complexity 32 of func BuildJobSpec is high (> 30)`.
- **Fix:** Extracted the OTLP env-building logic into a new `buildOTLPEnv(opts BuildOptions) []corev1.EnvVar` helper function, mirroring the file's existing `buildWorktreeCheckoutContainer` extraction (done for the identical gocyclo reason). `BuildJobSpec` now calls `subagentEnv = append(subagentEnv, buildOTLPEnv(opts)...)`.
- **Files modified:** internal/dispatch/podjob/jobspec.go (same commit as the GREEN implementation, not a separate commit)
- **Verification:** `make lint` returns `0 issues`; all three new OTLP tests plus the full existing `podjob` test suite pass unchanged.
- **Committed in:** `b483363d` (Task 1 GREEN commit — the extraction was folded in before committing, since the RED/GREEN boundary is test-pass/fail, not lint-pass/fail)

**2. [Rule 2 - Missing Critical] Added 4 helm-template contract tests not explicitly required by the plan's `<action>` text**
- **Found during:** Task 3, after confirming the plan's own required verification commands passed
- **Issue:** The plan's `<read_first>` for Task 3 explicitly directs greeping `test/integration/kind` for existing `TestHelm*` contract tests "to know which render assertions exist" — implying awareness of the pattern — but the `<action>` text doesn't explicitly instruct adding new ones. CLAUDE.md documents the exact failure class this guards against: a helmify regeneration silently dropping an augment block, caught only at release pre-flight (the v1.0.8 cascade). The two new blocks this plan adds (`phase54-vendor-env-injected`, `phase54-verify-vendor-env-injected`) had zero regression coverage without new tests.
- **Fix:** Added `TestHelmDeploymentTemplateRendersVendorEnv`, `TestHelmDeploymentTemplateRendersVerifierVendorEnv` (static grep, mirroring `TestHelmDeploymentTemplateRendersVerifierModelEnv`), plus `TestHelmDeploymentTemplateVendorDefaultRenderIsAnthropic` and `TestHelmDeploymentTemplateVerifyLevelVendorOverride` (live `helm template` invocations, mirroring `TestHelmDeploymentTemplateVerifyPostureInstallVsUpgrade`'s shape).
- **Files modified:** test/integration/kind/verify_chart_config_test.go
- **Verification:** `go test ./test/integration/kind/ -run TestHelm -count=1 -v` — all 4 new tests plus the full existing suite pass (17 tests, 0 failures).
- **Committed in:** `100125a1` (Task 3 commit)

---

**Total deviations:** 2 auto-fixed (1 bug/lint, 1 missing critical test coverage)
**Impact on plan:** Both auto-fixes are scoped entirely within this plan's own new code (buildOTLPEnv refactor) or its own new chart augment blocks (the new contract tests). No scope creep into unrelated files.

## Issues Encountered
- `go test ./internal/controller/...` initially failed with `fork/exec .../etcd: no such file or directory` — the envtest control-plane binaries were not yet provisioned in this worktree and `KUBEBUILDER_ASSETS` needs to be an ABSOLUTE path (go test changes cwd to the package directory, so a relative `bin/k8s/...` path resolves against `internal/controller/`, not the repo root). Resolved via `make setup-envtest` + exporting an absolute `KUBEBUILDER_ASSETS`. Not a code defect — an environment-provisioning step. Full suite then passed 284/284 in ~147s.

## User Setup Required
None - no external service configuration required. (The live Phoenix export proof itself is 54-05's scope, not this plan's.)

## Next Phase Readiness
- The SC3 export path (verifier Job → OTLP collector) is now complete end to end at the wiring layer: manager env → `Deps.OTLPEndpoint`/`OTLPHeadersSecret` → all three verifier dispatch sites → `podjob.BuildOptions` → the Job's subagent container env.
- The chart tier of the vendor three-tier chain is live: `subagent.defaults.vendor`/`subagent.levels.<level>.vendor`/`subagent.verify.vendor` render through to the manager-read env vars 54-01 already parses and validates fail-closed.
- **Blocker/concern for 54-05:** none identified from this plan's own surface — 54-05's live billable LangGraph dispatch on kind with Phoenix should now have a real OTLP endpoint reaching the verifier pod (assuming the operator sets `otel.exporter.endpoint` at install time, which was already a pre-existing chart lever, unrelated to this plan).

## Self-Check: PASSED

Verified file existence and commit hashes:
- FOUND: internal/dispatch/podjob/jobspec.go (OTLPEndpoint/OTLPHeadersSecret fields + buildOTLPEnv present)
- FOUND: internal/controller/task_controller.go, plan_controller.go, level_verify.go (OTLPEndpoint: sites present)
- FOUND: charts/tide/values.yaml, charts/tide/templates/deployment.yaml (vendor knobs + TIDE_DEFAULT_VENDOR_*/TIDE_VERIFIER_VENDOR present)
- FOUND: test/integration/kind/verify_chart_config_test.go (4 new tests present, all green)
- Commits verified in `git log --oneline`: d7db6880, b483363d, c23866cb, 100125a1

---
*Phase: 54-runtime-selection-foundation-observability-gap-closure*
*Completed: 2026-07-21*
