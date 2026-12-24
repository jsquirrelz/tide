---
quick: 260913-ppr
title: Manager binary catches up to the chart's production contract
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
A production-posture audit of the operator surface found four defects where
the SHIPPED BINARY is behind the FIXED chart contract. Per CLAUDE.md's
Phase 02.2 anti-pattern ("chart is FIXED contract — binary catches up to
chart, never reverse"), every fix here is a `cmd/manager` change; no
`charts/tide/values.yaml` key is touched.

All four were verified directly against source before planning:

1. **Chart budget defaults enforce nothing (real money).**
   `values.yaml:675-678` documents `budget.defaults.absoluteCapCents: 10000`
   and `rollingWindowCapCents: 5000` as install-wide defaults. No template
   references them, no flag carries them, and `budget.IsCapExceeded`
   (internal/budget/cap.go:49-62) reads ONLY `project.Spec.Budget.*`. An
   operator who lowers the chart default to bound a first production run
   gets zero enforcement, and `absoluteCapCents: 0` (CEL-admitted,
   Minimum=0) is unlimited spend.
2. **Metrics are silently unscrapeable.** `main.go:477` passes
   `metricsserver.Options{BindAddress: metricsAddr}` — `SecureServing`
   defaults false, so :8443 serves plaintext HTTP. The chart's
   ServiceMonitor scrapes `scheme: https` with `insecureSkipVerify: true`
   against "the self-signed webhook cert" (servicemonitor.yaml:29-36), and
   docs/observability.md documents `curl -k https://…:8443/metrics`. Chart
   and docs agree; only the binary disagrees. Enabling monitoring yields
   silence, which also hides every other failure mode.
3. **`watchNamespace` does not scope the cache.** `values.yaml:31-35`
   states the flag "wires it through to the Manager's cache.ByObject
   namespace filter." `ctrl.NewManager` (main.go:469-479) passes no `Cache:`
   field; the value is used only as a reconciler predicate. A per-namespace
   install still runs full-cluster informers over Secrets/Pods/Jobs — memory
   against a 128Mi limit, and cluster-wide Secret reads that the documented
   one-namespace-per-Project posture never intended.
4. **readyz is a no-op ping.** `main.go:489` registers `healthz.Ping` as
   readyz, so the pod reports Ready before informers sync and before the
   webhook server loads certs. With `failurePolicy: Fail` on all three
   webhooks and `replicas: 1`, every Project/Plan/Wave write cluster-wide is
   rejected during that window — including the manager's own child-CR
   creates. `cmd/dashboard/main.go:234-241` already does this correctly
   (`cacheSyncHealthz`); the more critical binary has the weaker check.
</objective>

<tasks>
<task type="auto">
  <name>1. Enforce chart-tier budget caps (RED-first)</name>
  <files>cmd/manager/main.go; internal/budget/cap.go; charts/tide/templates/deployment.yaml; tests</files>
  <action>
    New `--budget-default-absolute-cap-cents` / `--budget-default-rolling-window-cap-cents`
    flags, rendered from the EXISTING `budget.defaults.*` keys (template-only
    addition; no values key changes). `budget.Defaults` carries them to
    `IsCapExceeded`/reservation admission, applied ONLY where the Project
    leaves its own cap at 0 — an authored per-Project cap always wins, in
    either direction, since that is the documented precedence. Fail closed:
    a Project with no cap and no chart default stays unlimited exactly as
    today (no silent new denial), but a configured chart default now binds.
  </action>
  <verify>Unit table: per-Project cap wins over default; chart default binds
  when Project cap is 0; both-zero preserves today's unlimited behavior.</verify>
</task>

<task type="auto">
  <name>2. Serve metrics over TLS as the chart scrapes them</name>
  <files>cmd/manager/main.go; cmd/manager/metrics_test.go</files>
  <action>
    `SecureServing: true` on metricsserver.Options via an extracted
    `managerMetricsOptions(addr)` helper so it is assertable. No
    FilterProvider: the ServiceMonitor sends no bearer token, so enabling
    authn/authz would break scraping rather than fix it — the unused
    metrics-auth RBAC grant is recorded as a separate finding, not
    "fixed" wrongly here.
  </action>
  <verify>Helper test pins SecureServing=true + the bind address.</verify>
</task>

<task type="auto">
  <name>3. Honor watchNamespace in the manager cache</name>
  <files>cmd/manager/main.go; tests</files>
  <action>
    Extracted `managerCacheOptions(watchNamespace)` returning
    `cache.Options{DefaultNamespaces: {ns: {}}}` when non-empty and a zero
    Options (all-namespace) when empty — the exact semantics values.yaml
    documents. Wire into ctrl.Options.Cache. Reconciler predicates stay as
    defense in depth.
  </action>
  <verify>Helper test: empty → no restriction; set → exactly that key.</verify>
</task>

<task type="auto">
  <name>4. readyz gates on informer cache sync</name>
  <files>cmd/manager/main.go</files>
  <action>
    Mirror cmd/dashboard/main.go's `cacheSyncHealthz` (2s bounded probe
    context): readyz = cache-synced; healthz stays `healthz.Ping` so the
    kubelet can still distinguish "starting" from "deadlocked".
  </action>
  <verify>Builds; wiring test asserts the readyz checker is not Ping.</verify>
</task>

<task type="auto">
  <name>5. Records</name>
  <files>docs/development-findings.md; .planning/</files>
  <action>Finding rows for the four; carry the audit's unfixed items
  (no gauges/PDB/alerting rules, egress-proxy resources, metrics-certs
  placeholders, signing-secret re-render, replicas>1 guard) into the
  handoff as explicitly-recorded posture gaps rather than silence.</action>
  <verify>make test green; full make test-int green; artifacts committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Every change is binary-side and honors the chart as the
fixed contract; the only template edit renders EXISTING documented values
keys that were previously dead. Budget precedence is additive and cannot
introduce a denial where an operator configured none.
</plan_validation>
