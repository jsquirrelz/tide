---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 12
subsystem: infra
tags: [egress, networkpolicy, squid, kubernetes, kind, golangci-lint, ci]

# Dependency graph
requires:
  - phase: 57 (plan 57-09)
    provides: subagent.egress chart config surface, the default proxy backend's ConfigMap/Deployment/Service, and the deny-all-except-{proxy,DNS} dispatch-egress NetworkPolicy
  - phase: 57 (plan 57-10)
    provides: TIDE_EGRESS_PROXY_ENDPOINT manager env + HTTPS_PROXY/HTTP_PROXY/NO_PROXY stamped on every dispatch pod
provides:
  - test/integration/kind/egress_policy_test.go — a live-cluster proof that the D-10 egress boundary (proxy ACL + NetworkPolicy) actually enforces deny/allow/direct-egress-denial/localhost-passthrough
  - a fix for a real label-selector bug in hack/helm/egress-proxy.yaml (Deployment/Service selectors silently collapsed to the wrong value) that the live test caught and a rendered-YAML check could not
  - `make lint` wired into ci.yaml's `test` job, closing the confirmed-unrun CI gate gap
  - a shared `rolePlanner` constant in internal/controller, closing the pre-existing goconst finding make lint surfaced
affects: [57-milestone-close]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Plain go test (not a Ginkgo spec) for a live-cluster Layer B check that must be independently filterable via `-run TestEgress` and skip cleanly with no kind cluster — self-contained, does not touch suite_test.go's package-level ctx/kubeconfigPath/k8sClient vars to avoid ordering-dependent flakiness across Test functions in the same package"
    - "curlimages/curl (pinned by digest) as the Layer B throwaway-pod HTTP client where NO_PROXY-aware behavior is required — busybox wget (the suite's existing convention) only reads http_proxy/ftp_proxy and never NO_PROXY"

key-files:
  created:
    - test/integration/kind/egress_policy_test.go
  modified:
    - .github/workflows/ci.yaml
    - hack/helm/egress-proxy.yaml
    - charts/tide/templates/egress-proxy.yaml
    - Makefile
    - internal/controller/dispatch_helpers.go
    - internal/controller/span_emission.go
    - internal/controller/task_controller.go
    - internal/controller/plan_controller_test.go

key-decisions:
  - "egress_policy_test.go is deliberately self-contained (its own kind-cluster ensure/kubeconfig/CRD-apply/cert-manager-install helpers, all taking an explicit ctx) rather than reusing suite_test.go's global ctx/kubeconfigPath — Go does not guarantee this file's Test function runs before, after, or instead of TestIntegrationKind in the same `go test` invocation, and those package vars are nil until BeforeSuite runs (or already cancelled after AfterSuite). Sharing them would be exactly the ordering-dependent hidden coupling CLAUDE.md's NO-FLAKE-TOLERANCE doctrine forbids."
  - "pypi.org (a real, curated package-registry host already in the chart's own packageManagers list), not example.com/example.org, is the test's one allowlisted host — this sandboxed dev environment's containers DNS-sinkhole the IANA example domains to an unreachable local address, which would misreport a network-environment quirk as a policy failure; pypi.org/registry.npmjs.org both resolve and respond for real."
  - "Fixed the Deployment/Service selector bug at its root in hack/helm/egress-proxy.yaml (reordering `tide.selectorLabels`'s include before the literal `app.kubernetes.io/name: tide-egress-proxy`/`control-plane: egress-proxy` labels, so the specific literal wins the YAML duplicate-key collapse) rather than changing the NetworkPolicy's (already-correct) podSelector to match the buggy collapsed value — this makes the label mean what it says everywhere (Deployment matchLabels, pod template labels, Service selector), not just at the one call site that happened to need it."
  - "Consolidated the pre-existing goconst 'planner' finding (make lint's first-ever run on this tree) onto one `rolePlanner = string(podjob.JobKindPlanner)` constant rather than a second hand-typed literal, reusing the existing typed JobKind rather than inventing a parallel string constant."

patterns-established:
  - "hack/helm/*.yaml selector-critical label blocks (Deployment matchLabels/pod template labels/Service selector) must order tide.selectorLabels' include BEFORE any literal label sharing a key with it (app.kubernetes.io/name) — otherwise the include silently wins the YAML duplicate-key collapse and the literal is dead code. Left an explanatory comment at each of the three fixed sites."

requirements-completed: [MIG-01]

# Metrics
duration: ~2h
completed: 2026-07-25
---

# Phase 57 Plan 12: Live Egress-Policy Proof + make lint CI Gate Summary

**A new live-cluster kind test proves the D-10 egress boundary (Squid ACL + deny-all-except-proxy NetworkPolicy) actually enforces deny/allow/direct-egress-denial/localhost-passthrough — and the live run immediately caught a real Deployment/Service label-selector bug in plan 57-09's chart templates that black-holed 100% of proxy traffic, which no rendered-YAML check had detected. `make lint` is now wired into CI and passes cleanly after fixing the 3 findings its first-ever run surfaced.**

## Performance

- **Duration:** ~2h (commit-to-commit ~11 min across the two task commits; the bulk of the time was live-cluster investigation, a root-cause fix, and full-suite verification, not authoring)
- **Completed:** 2026-07-25
- **Tasks:** 2 (both `type="auto"`)
- **Files modified:** 9 (1 created, 8 modified)

## Accomplishments

- `test/integration/kind/egress_policy_test.go`: `TestEgressPolicyBoundary`, a plain go test (filterable via `-run TestEgress`, skips cleanly on a machine with no kind/docker/helm/kubectl) that installs the chart with `subagent.egress.enabled=true`, waits for the `tide-egress-proxy` Deployment to become Ready, and runs four subtests from a throwaway two-container pod (a `curlimages/curl` probe carrying the same `tideproject.k8s/role` label the NetworkPolicy selects, plus a `busybox` loopback sidecar standing in for credproxy):
  - **Deny**: a non-allowlisted host is rejected by the proxy's CONNECT ACL (curl exit 56, "CONNECT tunnel failed, response 403") — explicitly NOT a DNS failure (exit 6), proving the proxy is reachable and actually enforcing.
  - **Allow**: the one allowlisted host (`pypi.org`) succeeds through the proxy (HTTP 200).
  - **Direct-egress denial**: the same allowlisted host fails (curl exit 28, timeout) when the proxy env vars are unset for that one exec — proving the NetworkPolicy, not just the proxy ACL, is doing the work (T-57-12-02).
  - **Localhost passthrough**: a request to the same-pod loopback sidecar succeeds unproxied even with the proxy env vars set, the credproxy-topology regression guard observed live.
- The live run against a real kind cluster (default kindnet CNI, empirically confirmed to enforce NetworkPolicy egress rules on the pinned kind v0.31/kindest-node v1.33.7 — no Calico/Cilium needed) immediately failed all three network-dependent subtests with the SAME symptom (curl exit 28 timeout even on the "allow" case), which live debugging traced to a genuine bug: `hack/helm/egress-proxy.yaml`'s Deployment/Service selectors declared a literal `app.kubernetes.io/name: tide-egress-proxy` BEFORE including `tide.selectorLabels` (which also sets `app.kubernetes.io/name`, to the generic chart name `tide`) — YAML's silent duplicate-key-last-wins behavior discarded the literal, so the real proxy pod carried `app.kubernetes.io/name=tide` while the NetworkPolicy's independently-authored `podSelector` looked for `tide-egress-proxy`, matching zero pods and black-holing all dispatch-pod egress including the allowed path. Fixed by reordering the include before the literal at all three selector-critical sites (Deployment `matchLabels`, pod template labels, Service `selector`), with an explanatory comment at each. Regenerated `charts/tide/templates/egress-proxy.yaml` via `make helm`.
- `.github/workflows/ci.yaml`: added a `golangci-lint + import firewalls` step (`make lint`) to the `test` job next to the existing `make tide-lint` step, and recorded the new coverage in the header comment block.
- Running `make lint` on this tree for the first time (per the workflow's own stated purpose — closing the confirmed unrun-gate gap) surfaced 3 findings, all fixed at the root rather than suppressed: the pre-existing `goconst` finding on `span_emission.go`'s `"planner"` literal (consolidated onto a new `rolePlanner` constant reused across `dispatch_helpers.go`/`span_emission.go`/`task_controller.go`), a pre-existing `staticcheck` QF1008 in `plan_controller_test.go` (simplified `r.Client.Get` to `r.Get`), and a `modernize` finding in this plan's own new test file (simplified a membership loop to `slices.Contains`). `make lint` now exits 0 with 0 issues.

## Task Commits

Each task was committed atomically:

1. **Task 1: Live egress-policy test on kind** - `019b27d3` (feat) — includes the root-cause chart selector fix (`hack/helm/egress-proxy.yaml`, `charts/tide/templates/egress-proxy.yaml`) discovered while making the test pass, and a stale plan-number comment fix in the Makefile
2. **Task 2: Wire make lint into CI** - `bdf8b362` (feat) — includes the 3 make-lint-surfaced fixes (`internal/controller/{dispatch_helpers,span_emission,task_controller,plan_controller_test}.go`) and the modernize fix to `egress_policy_test.go`

_No separate plan-metadata commit — SUMMARY.md is committed as part of the worktree wave-merge protocol; STATE.md/ROADMAP.md updates are owned by the orchestrator._

## Files Created/Modified

- `test/integration/kind/egress_policy_test.go` - the new live egress-boundary test (created)
- `hack/helm/egress-proxy.yaml` - fixed the Deployment/Service label-selector duplicate-key bug (3 sites) with explanatory comments
- `charts/tide/templates/egress-proxy.yaml` - regenerated via `make helm`
- `Makefile` - fixed a stale "Plan 57-11" comment reference to "Plan 57-12" next to `test-int-kind-prep`'s egress-proxy build step
- `.github/workflows/ci.yaml` - added the `make lint` step + header comment coverage line
- `internal/controller/dispatch_helpers.go` - added the shared `rolePlanner` constant, used at 2 call sites
- `internal/controller/span_emission.go` - uses `rolePlanner` (goconst fix)
- `internal/controller/task_controller.go` - uses `rolePlanner` (goconst fix)
- `internal/controller/plan_controller_test.go` - `r.Client.Get` → `r.Get` (staticcheck QF1008 fix)

## Decisions Made

See `key-decisions` in frontmatter. Highlights:

- Chose to root-fix the chart's selector bug (reorder the include) rather than patch the NetworkPolicy to match the buggy collapsed label — makes the intended label actually true everywhere, not just where the live test happened to probe it.
- Chose `pypi.org` over the plan's implicit assumption of a generic "reachable host" — `example.com`/`example.org` are silently DNS-sinkholed in this sandboxed dev environment, which would have produced a false negative unrelated to policy correctness.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Deployment/Service label-selector duplicate-key collapse black-holed all dispatch-pod egress through the proxy**
- **Found during:** Task 1, running the new live test against the real kind cluster (first live run: all three network-dependent subtests failed with curl exit 28 timeout, including the "allow" case that should have succeeded)
- **Issue:** `hack/helm/egress-proxy.yaml`'s Deployment `spec.selector.matchLabels`, pod template `metadata.labels`, and Service `spec.selector` each declared a literal `app.kubernetes.io/name: tide-egress-proxy` immediately followed by `{{- include "tide.selectorLabels" . }}`, which ALSO sets `app.kubernetes.io/name` (to the generic chart name `tide`). YAML mappings silently keep only the LAST occurrence of a duplicate key, so the literal was dead code — the real proxy pod carried `app.kubernetes.io/name=tide`, while the NetworkPolicy's independently-authored `podSelector` (correctly written against the INTENDED value `tide-egress-proxy`) matched zero real pods, closing off the only permitted egress destination.
- **Fix:** Reordered each of the three blocks so the `tide.selectorLabels` include comes first and the literal `app.kubernetes.io/name: tide-egress-proxy` / `control-plane: egress-proxy` labels come last (winning the duplicate-key collapse), with a comment at each site explaining why the order is load-bearing. Regenerated `charts/tide/templates/egress-proxy.yaml` via `make helm` (zero drift).
- **Files modified:** `hack/helm/egress-proxy.yaml`, `charts/tide/templates/egress-proxy.yaml`
- **Verification:** `helm template` confirms Service selector, Deployment matchLabels, Deployment pod labels, and the NetworkPolicy's destination podSelector all now resolve to the identical `{app.kubernetes.io/name: tide-egress-proxy, control-plane: egress-proxy}`. Live on kind: deleted the stale (immutable-selector) Deployment, re-applied, and re-ran all four subtests — deny=curl exit 56 (CONNECT 403), allow=HTTP 200, direct-egress=curl exit 28 (NetworkPolicy block), localhost=200 unproxied. Confirmed again end-to-end via a full `make test-int` run (Layer B: 30 of 30 specs, 0 failed).
- **Committed in:** `019b27d3` (Task 1 commit)

**2. [Rule 1 - Bug] Stale plan-number reference in the Makefile**
- **Found during:** Task 1
- **Issue:** `test-int-kind-prep`'s comment above the `tide-egress-proxy` build step said "Plan 57-11's egress_policy_test.go needs the real proxy running in-cluster" — the file is this plan's (57-12), not 57-11's.
- **Fix:** Changed "Plan 57-11's" to "Plan 57-12's".
- **Files modified:** `Makefile`
- **Committed in:** `019b27d3` (Task 1 commit)

**3. [Rule 1 - Bug] `make lint`'s first-ever run on this tree surfaced 3 findings — fixed per this task's own explicit instruction**
- **Found during:** Task 2, running the automated verify command
- **Issue:** `golangci-lint run` reported: (a) a pre-existing `goconst` finding on `internal/controller/span_emission.go:206` (the `"planner"` literal, already logged as pre-existing/out-of-scope by plans 57-07 and 57-10, since neither touched that file), (b) a pre-existing `staticcheck` QF1008 in `internal/controller/plan_controller_test.go` (an unrelated file this plan never otherwise touches), and (c) a `modernize` finding in this plan's own new `egress_policy_test.go` (a manual membership loop simplifiable to `slices.Contains`).
- **Fix:** (a)+(planner call sites) consolidated onto one `rolePlanner = string(podjob.JobKindPlanner)` constant in `dispatch_helpers.go`, used at all 3 real call sites across `dispatch_helpers.go`/`span_emission.go`/`task_controller.go`; (b) simplified `r.Client.Get(...)` to `r.Get(...)` via the embedded `client.Client` selector; (c) replaced the loop with `slices.Contains`.
- **Files modified:** `internal/controller/dispatch_helpers.go`, `internal/controller/span_emission.go`, `internal/controller/task_controller.go`, `internal/controller/plan_controller_test.go`, `test/integration/kind/egress_policy_test.go`
- **Verification:** `make lint` exits 0 with 0 issues. `go build`/`go vet` clean. The affected `plan_controller_test.go` tests (`TestPlanEmissionMiss`, `TestPlanReEmitExhaustion`) pass. Full `internal/controller` envtest suite: 264/265 passed (the 1 failure is `project_boundary_push_test.go:685`, the pre-existing, already-documented "layer-a-envtest-flakes-pr9" CPU-contention flake — re-ran in isolation and all 9 boundary-push specs passed cleanly, confirming it is not a regression from this plan's changes).
- **Committed in:** `bdf8b362` (Task 2 commit)

---

**Total deviations:** 3 auto-fixed (2 bugs discovered live by this plan's own new test, 1 CI-hygiene fix set required by this task's own explicit "fix rather than suppress" instruction)
**Impact on plan:** All three are necessary for the plan's own stated success criteria (a genuinely enforcing egress boundary; `make lint` passing cleanly with no suppressions) to actually hold. No scope creep — deviation 1 is the exact class of defect this plan's threat model (T-57-09-06/T-57-12-02) exists to catch, and deviation 3's fixes are all one-line-class root fixes at the specific findings `make lint` reported, not a broader sweep.

## Issues Encountered

- This sandboxed dev environment's Docker containers cannot reach `example.com`/`example.org` (DNS-resolves to an unreachable local address, apparently deliberately sinkholed) even though general internet egress works fine for other public hosts (verified `registry.npmjs.org`, `pypi.org`, `raw.githubusercontent.com` all resolve and respond normally). This is why the test uses `pypi.org` rather than the more obvious `example.com` for its one allowlisted host — not a defect in the implementation, an environment quirk worth flagging for anyone reusing this pattern.
- `make test-int` and `make test` both took ~28-30 min end-to-end in this environment (multiple concurrent sibling worktree agents were active on the same host during this session, per CLAUDE.md's documented resource-contention notes on the ~7.65 GiB Docker VM) — well past the plan's own "~10-20 min" estimate, though still within the intentional Layer-B-exception the plan itself calls out. Verified anyway per this plan's explicit instruction not to substitute a faster check.
- `make test` (the broader unit-tier target, run separately from `make test-int` to close out the plan's own `<verification>` block) failed on the exact same pre-existing `project_boundary_push_test.go:685` flake described above — confirmed pre-existing/environmental via isolated re-run (9/9 passed), not fixed here (unrelated code path, already tracked in STATE.md's Deferred Items as "layer-a-envtest-flakes-pr9").

## User Setup Required

None — no external service configuration required. `subagent.egress.enabled` defaults to `false`; this plan only adds test coverage and a CI gate, no new runtime config surface.

## Next Phase Readiness

- MIG-01's egress boundary (plans 57-05/57-09/57-10/57-12) is now proven live end-to-end, not just by rendered-YAML assertions — and the live proof caught a real defect the earlier plans' own automated checks could not see.
- `make lint` runs in CI going forward; any new golangci-lint/import-firewall offense will now fail the per-push gate rather than accumulating silently.
- `make lint`, `make test-int` (Layer A envtest 56/56, Layer B kind 30/30, both 0 failures), `go vet ./...`, and `go build ./internal/... ./pkg/... ./cmd/manager/... ./test/integration/kind/...` all pass at HEAD of this plan. `make test` is red only on the pre-existing, already-tracked `project_boundary_push_test.go:685` CPU-contention flake (re-verified in isolation as unrelated to this plan's changes).
- No blockers for phase 57 close-out.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-25*

## Self-Check: PASSED

All claimed created/modified files exist (`test/integration/kind/egress_policy_test.go`, `hack/helm/egress-proxy.yaml`, `charts/tide/templates/egress-proxy.yaml`, `.github/workflows/ci.yaml`) and both task commit hashes (`019b27d3`, `bdf8b362`) are present in `git log --oneline --all`.
