---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 09
subsystem: infra
tags: [helm, networkpolicy, egress, squid, kubernetes, chart]

# Dependency graph
requires:
  - phase: 57 (plan 57-05)
    provides: images/tide-egress-proxy (pinned Squid image + entrypoint.sh reading TIDE_EGRESS_ALLOWED_HOSTS_FILE/TIDE_EGRESS_PROXY_PORT), already wired into the release build matrix and Makefile
provides:
  - subagent.egress chart config surface (enabled/backend seam, proxy settings, per-class allowedHosts + packageManagers)
  - images.tideLanggraph unified image key (images.tideLanggraphVerifier retained as back-compat alias)
  - the default egress.backend="proxy" renderer: ConfigMap (ACL) + Deployment + Service for a shared forward proxy
  - a deny-all-except-{proxy,DNS} NetworkPolicy for planner/executor/verifier dispatch pods, fanned out across the release namespace + every configured projectNamespaces entry
affects: [57-10, 57-11, 57-12]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Helm fail-closed backend guard: `{{- if ne $backend \"proxy\" }}{{- fail ... }}{{- end }}` nested inside the `enabled` gate (not wrapped by `and enabled (eq backend \"proxy\")`), so an unrecognized backend value fails the render instead of silently producing zero objects"
    - "Named template + dict-context invocation (`{{- define \"tide.dispatchEgressNetworkPolicy\" -}}` called via `include ... (dict \"root\" $ \"namespace\" $ns)`) to render the same NetworkPolicy body into multiple namespaces without duplicating YAML — mirrors per-namespace-rolebinding.yaml's own AUTH-02 catch-up fan-out"

key-files:
  created:
    - hack/helm/egress-proxy.yaml
    - hack/helm/dispatch-egress-networkpolicy.yaml
    - charts/tide/templates/egress-proxy.yaml
    - charts/tide/templates/dispatch-egress-networkpolicy.yaml
  modified:
    - hack/helm/tide-values.yaml
    - charts/tide/values.yaml
    - hack/helm/augment-tide-chart.sh

key-decisions:
  - "Fail-closed backend guard nests inside the `enabled` gate rather than wrapping the whole file in `and enabled (eq backend \"proxy\")` — the literal wrapper form would make an unrecognized backend value render nothing (silently, the exact failure mode the guard exists to prevent) instead of failing the render"
  - "The egress-proxy Deployment/Service stay singular (one shared proxy for the whole install, reachable cross-namespace by cluster DNS) — matches plan 57-10's single TIDE_EGRESS_PROXY_ENDPOINT design; only the NetworkPolicy needs per-namespace duplication, since a NetworkPolicy can only govern pods in its own namespace"
  - "dispatch-egress-networkpolicy.yaml fans out across .Release.Namespace plus every .Values.projectNamespaces entry (deduplicated) rather than rendering only into .Release.Namespace — a NetworkPolicy governs pods solely in its own namespace, so a release-namespace-only render would leave the threat register's T-57-09-01/T-57-09-06 mitigations unenforced for any real multi-Project (namespace-per-project) install"
  - "ConfigMap ships ONE flattened allowed-hosts.txt (the union across all declared classes) for the proxy to actually consume, plus a separate acl-by-class.yaml for per-class audit visibility — this phase's proxy is a single shared Service, so true per-class routing/enforcement is out of scope and documented as a future extension, not a contract this release makes"
  - "packageManagers: true renders a curated, illustrative set of package-registry hostnames (npm, PyPI, Go proxy/sum, crates.io) directly as ConfigMap data rather than a boolean the proxy image interprets itself — keeps the effective ACL auditable via kubectl get cm -o yaml"

patterns-established:
  - "subagent.egress.<class>.{allowedHosts,packageManagers} nested-map-keyed-by-class values shape, sibling to subagent.verify.levels.<level>"
  - "Curated package-manager-host constant list (Claude's Discretion, not upstream-specified) — future plans extending packageManagers coverage should extend this list at its single definition site in hack/helm/egress-proxy.yaml rather than reintroducing it elsewhere"

requirements-completed: [MIG-01]

# Metrics
duration: ~6min
completed: 2026-07-24
---

# Phase 57 Plan 09: Egress Config Surface + Proxy/NetworkPolicy Templates + Unified Image Key Summary

**Declarative per-class egress allowlisting (`subagent.egress`) backed by a default Squid forward-proxy renderer plus a deny-all-except-{proxy,DNS} NetworkPolicy, and the D-09 unified `images.tideLanggraph` chart key — all authored source-first in `hack/helm/` and regenerated into `charts/tide/` with zero drift.**

## Performance

- **Duration:** ~6 min (commit-to-commit)
- **Completed:** 2026-07-24
- **Tasks:** 3 (all `type="auto"`)
- **Files modified:** 7 (4 created, 3 modified)

## Accomplishments

- `hack/helm/tide-values.yaml` gained a fully-commented `subagent.egress` block (enable switch, named `backend` seam defaulting to `proxy`, proxy image/port/replicas, per-class `allowedHosts`/`packageManagers`) documenting the NetworkPolicy hostname/FQDN limitation (NPEP-133), the Istio alternative-and-why-not, and the credproxy scope fence — plus `images.tideLanggraph` as the canonical unified LangGraph image key (D-09), with `images.tideLanggraphVerifier` retained as a back-compat alias.
- `hack/helm/egress-proxy.yaml` renders a ConfigMap (flattened per-class allowlist union + per-class audit doc), a Deployment (chart security floor applied verbatim, `emptyDir` over Squid's one writable path, readiness/liveness on the proxy port), and a Service — all gated on `subagent.egress.enabled` and fail-closed on any `backend` other than `proxy`.
- `hack/helm/dispatch-egress-networkpolicy.yaml` renders a deny-all-except-{proxy,DNS} `NetworkPolicy` selecting dispatch pods via the manager's existing `tideproject.k8s/role` label (`planner`/`executor`/`verifier`), fanned out across `.Release.Namespace` and every `.Values.projectNamespaces` entry, with deliberate documented omissions for the API server (dispatch pods hold zero K8s verbs) and any LLM endpoint (credproxy sidecar, same pod).
- Both new templates are wired into `hack/helm/augment-tide-chart.sh`'s copy-line block and regenerate byte-identically on every `make helm`.

## Task Commits

Each task was committed atomically:

1. **Task 1: Add the subagent.egress block and unified image key to the canonical values source** - `4a3f55c5` (feat)
2. **Task 2: Author the forward-proxy template source and wire its copy line** - `ed84fd4a` (feat)
3. **Task 3: Author the dispatch egress NetworkPolicy source and wire its copy line** - `1e665fa5` (feat)

_No separate plan-metadata commit — SUMMARY.md is committed as part of the worktree wave-merge protocol; STATE.md/ROADMAP.md updates are owned by the orchestrator._

## Files Created/Modified

- `hack/helm/tide-values.yaml` - `subagent.egress` block + `images.tideLanggraph` unified key
- `hack/helm/egress-proxy.yaml` - ConfigMap + Deployment + Service source for the default proxy backend
- `hack/helm/dispatch-egress-networkpolicy.yaml` - deny-all-except-{proxy,DNS} NetworkPolicy source, namespace-fanned-out
- `hack/helm/augment-tide-chart.sh` - two new copy lines (egress-proxy.yaml, dispatch-egress-networkpolicy.yaml)
- `charts/tide/values.yaml` - regenerated (make helm), zero drift from hack/helm/tide-values.yaml
- `charts/tide/templates/egress-proxy.yaml` - regenerated
- `charts/tide/templates/dispatch-egress-networkpolicy.yaml` - regenerated

## Decisions Made

See `key-decisions` in frontmatter. Highlights:

- The fail-closed `backend` guard structure deliberately diverges from the plan's literal phrasing ("wrap the whole file in `{{- if and enabled (eq backend \"proxy\") }}`") because that literal form would make the negative test (`--set subagent.egress.backend=istio` must FAIL) instead render nothing — the acceptance criterion requires an actual `helm template` failure, which only an `if enabled { if backend != "proxy" { fail } }` structure produces. Verified live: `--set subagent.egress.enabled=true --set subagent.egress.backend=istio` exits 1 with the documented message.
- Added namespace fan-out for the NetworkPolicy (Rule 2 — missing critical functionality): a NetworkPolicy can only govern pods in its own namespace, so restricting the render to `.Release.Namespace` alone would leave the threat register's own T-57-09-01/T-57-09-06 "mitigate" dispositions structurally unenforced on any real multi-Project (namespace-per-project) install. Reused the exact existing `.Values.projectNamespaces` fan-out mechanism from `per-namespace-rolebinding.yaml` (Phase 5 D-X4) rather than inventing a new one; verified live with two `--set projectNamespaces={...}` entries producing 3 total NetworkPolicy documents (release namespace + both project namespaces, deduplicated).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Literal `and enabled (eq backend "proxy")` file-wrap would silently swallow the fail-closed negative test**
- **Found during:** Task 2 (authoring the fail-closed guard)
- **Issue:** The plan's literal instruction to wrap the whole file in `{{- if and .Values.subagent.egress.enabled (eq .Values.subagent.egress.backend "proxy") }}` means an unrecognized `backend` value (e.g. `istio`) makes the `eq` comparison false, so the entire block — including the `fail` guard inside it — never executes. `helm template` would then exit 0 with nothing rendered, exactly the "silently renders no enforcement" failure mode T-57-09-03 exists to prevent, and would fail the plan's own negative acceptance criterion (`--set subagent.egress.backend=istio` must FAIL, not succeed-with-empty-output).
- **Fix:** Restructured to `{{- if .Values.subagent.egress.enabled }}` as the sole outer gate, with an inner `{{- if ne $backend "proxy" }}{{- fail ... }}{{- end }}` check before any object body. Applied identically in both `egress-proxy.yaml` and `dispatch-egress-networkpolicy.yaml` (defense in depth — either file failing closes the whole `helm template` invocation).
- **Files modified:** `hack/helm/egress-proxy.yaml`, `hack/helm/dispatch-egress-networkpolicy.yaml`
- **Verification:** `helm template charts/tide --set subagent.egress.enabled=true --set subagent.egress.backend=istio` exits 1 with the documented fail message (confirmed via explicit `$?` check, not just visual inspection).
- **Committed in:** `ed84fd4a`, `1e665fa5` (part of Task 2 and Task 3 commits respectively)

**2. [Rule 2 - Missing critical] NetworkPolicy scoped only to `.Release.Namespace` would leave multi-Project installs unmitigated**
- **Found during:** Task 3 (authoring the NetworkPolicy)
- **Issue:** A Kubernetes `NetworkPolicy` can only select and govern pods within its own `metadata.namespace` — this is an API-level constraint, not a design choice. Rendering the policy only into `.Release.Namespace` (the chart's own install namespace) would leave dispatch pods running in any OTHER Project namespace (the validated "namespace-per-project tenancy" model) completely outside the deny-all-except-proxy boundary, silently failing the threat register's T-57-09-01 ("mitigate": the deny-all-except-proxy NetworkPolicy) and T-57-09-06 ("mitigate": the selector must cover every dispatch Job kind) dispositions for the common multi-namespace deployment shape.
- **Fix:** Extracted the policy body into a named template (`tide.dispatchEgressNetworkPolicy`) invoked once for `.Release.Namespace` (satisfying the plan's own default-render acceptance criterion with zero extra config) and once per deduplicated `.Values.projectNamespaces` entry — the exact same opt-in fan-out mechanism `per-namespace-rolebinding.yaml` (Phase 5 D-X4/AUTH-02) already established for this chart, not a new mechanism.
- **Files modified:** `hack/helm/dispatch-egress-networkpolicy.yaml`
- **Verification:** `helm template charts/tide --set subagent.egress.enabled=true --set 'projectNamespaces={tide-customer-acme,tide-customer-globex}'` renders 3 NetworkPolicy documents (`default`, `tide-customer-acme`, `tide-customer-globex`), each with the identical deny-all-except-{proxy,DNS} spec; the plan's own default-config acceptance test (no `projectNamespaces` set) still renders exactly 1.
- **Committed in:** `1e665fa5` (Task 3 commit)

**3. [Rule 1 - Bug] Own comment text tripped the plan's `ipBlock` absence check**
- **Found during:** Task 3, running the automated verify command
- **Issue:** `helm template charts/tide --set subagent.egress.enabled=true | grep -c "ipBlock"` returned 1 — not from an actual `ipBlock` field, but from my own explanatory comment inside the rendered NetworkPolicy YAML ("a resolved IP rendered into an ipBlock.cidr here would break..."). The acceptance criterion greps the literal substring anywhere in the rendered output, comments included.
- **Fix:** Reworded the comment to convey the identical rationale (proxy resolves DNS at request time; a CIDR-pinned resolved address would break silently on IP rotation) without the literal substring `ipBlock`.
- **Files modified:** `hack/helm/dispatch-egress-networkpolicy.yaml`
- **Verification:** `helm template charts/tide --set subagent.egress.enabled=true | grep -c "ipBlock"` now returns `0`.
- **Committed in:** `1e665fa5` (Task 3 commit)

---

**Total deviations:** 3 auto-fixed (1 bug in guard structure, 1 missing-critical-functionality gap, 1 self-inflicted grep collision — the second of these is a Rule 1 bug caught by the plan's OWN acceptance test)
**Impact on plan:** All three fixes are necessary for the plan's stated acceptance criteria to actually hold (criteria 1 and 3) or for the threat register's own "mitigate" dispositions to be true in the common multi-Project deployment shape (criterion 2, beyond what the plan's automated checks directly test but squarely within its threat model's stated intent). No scope creep — the multi-namespace fan-out reuses an existing chart mechanism verbatim rather than introducing new architecture.

## Issues Encountered

None beyond the three deviations documented above.

## User Setup Required

None — no external service configuration required. `subagent.egress.enabled` defaults to `false`; operators opt in with `--set subagent.egress.enabled=true` (and, for multi-Project installs, `--set projectNamespaces={...}`) once ready to enforce.

## Next Phase Readiness

- Plan 57-10 depends on this plan's egress-proxy **Service name and port** as a recorded cross-plan contract: `{{ include "tide.fullname" . }}-egress-proxy`, reachable cluster-wide at `<name>.<release-namespace>.svc.cluster.local:<subagent.egress.proxy.port>` (default port `3128`). 57-10 threads this into every dispatch pod's `HTTPS_PROXY`/`HTTP_PROXY` env via a new manager `TIDE_EGRESS_PROXY_ENDPOINT` env var (not added by this plan — Task 1 deliberately left it out since nothing on the Go side consumes it yet).
- Plan 57-11's `test/integration/kind/egress_policy_test.go` can now deploy the real `tide-egress-proxy` image (already built by plan 57-05's Makefile/release-matrix wiring) plus this plan's ConfigMap/Deployment/Service/NetworkPolicy and exercise a live allow/deny boundary on kind.
- No blockers. `make helm && git diff --exit-code charts/`, `make verify-chart-reproducible`, `make helm-lint-validate`, `make verify-chart-images-published`, and `make verify-version-consistency` all pass at HEAD of this plan.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-24*
