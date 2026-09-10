# TIDE Observability

Phase 4 stub — Phase 5 expands with example dashboards, alert rules,
and tail-sampling tuning guidance. Treat this as the env-var + ServiceMonitor
reference for v0.1.x.

## Three signal types

| Signal  | Where                                              | Notes                                                |
| ------- | -------------------------------------------------- | ---------------------------------------------------- |
| Logs    | controller + subagent pods, JSON via zap-behind-logr | Structured `project/phase/plan` labels per record (D-X1) |
| Metrics | `:8443/metrics` on the controller-manager Service  | Bounded cardinality — no `task` label (Pitfall 17)   |
| Traces  | OTLP gRPC, OpenInference attribute names           | Hand-rolled `pkg/otelai` (no Go OpenInference SDK in 2026) |

The same `{project, phase, plan}` label set flows through all three so
grep-correlation across logs/metrics/traces works without bespoke joining.

## Metrics

Metrics ship live on the controller-manager metrics Service:

```bash
kubectl port-forward -n tide-system svc/tide-controller-manager-metrics-service 8443:8443
curl -k https://localhost:8443/metrics | grep '^tide_'
```

The Phase 4 metric set includes:

- `tide_gate_evaluations_total{project, phase, decision}`
- `tide_secret_leak_blocked_total{project, phase, plan}` (D-W1)
- `tide_budget_overruns_total{project}`
- `tide_dispatch_duration_seconds{level}`

### Token, cost, and duration metrics (planned — not yet implemented)

> **Status:** these six metrics are the locked design from milestone-01
> phase-01 (metrics-instrumentation) and are **not yet emitted by the
> controller**. The dashboard's PromQL proxy and Telemetry panels degrade
> gracefully until they land.

Six metrics will be incremented in the `TaskReconciler` terminal-success
branch from the provider Anthropic `Usage` struct. **All six use the
`{project, phase, wave}` label set.** The `wave` label value is the owning
Wave CRD name resolved by walking the Task owner-reference chain (the same
pattern already used for `project` resolution). No new CRD fields and no
`.status` changes are required.

| Metric | Type | Label set | Source / where incremented |
| ------ | ---- | --------- | -------------------------- |
| `tide_tokens_input_total` | Counter | `project`, `phase`, `wave` | `TaskReconciler` terminal-success — `Usage.InputTokens` |
| `tide_tokens_output_total` | Counter | `project`, `phase`, `wave` | `TaskReconciler` terminal-success — `Usage.OutputTokens` |
| `tide_tokens_cache_read_total` | Counter | `project`, `phase`, `wave` | `TaskReconciler` terminal-success — `Usage.CacheReadInputTokens` |
| `tide_tokens_cache_creation_total` | Counter | `project`, `phase`, `wave` | `TaskReconciler` terminal-success — `Usage.CacheCreationInputTokens` |
| `tide_cost_cents_total` | Counter | `project`, `phase`, `wave` | `TaskReconciler` terminal-success — derived from `Usage` token counts and model pricing |
| `tide_task_duration_seconds` | Histogram | `project`, `phase`, `wave` | `TaskReconciler` terminal-success — wall-clock from task dispatch to terminal state |

### Cardinality budget

The approved label dimensions bound time-series growth to four aggregation
levels:

| Aggregation level | Labels present |
| ----------------- | -------------- |
| Project roll-up | `project` |
| Phase roll-up | `project`, `phase` |
| Plan roll-up | `project`, `phase`, `plan` |
| Wave roll-up | `project`, `phase`, `wave` |

**Per-task Prometheus labels are forbidden.** A single run may contain
thousands of Tasks; adding a `task` label produces unbounded cardinality and
violates Pitfall 17. Per-task detail is available via CRD `.status` fields
and OpenTelemetry spans, both indexed and queryable without cardinality risk.

A `cmd/tide-lint` analyzer (Phase 1 POOL-03 extension) forbids metric
definitions with a `task` label so the cardinality bound is enforced at
compile time. See `internal/metrics/cardinality_test.go` for the canonical
allow-list.

### Prometheus ServiceMonitor

The chart ships a `ServiceMonitor` template, **default off** per the
CLAUDE.md anti-pattern:

> "Default the chart's ServiceMonitor to prometheus.enabled=false to avoid
> CRD-not-found on plain clusters."

Enable explicitly once the prometheus-operator CRDs are present:

```bash
helm upgrade tide ./charts/tide -n tide-system \
  --set prometheus.serviceMonitor.enabled=true
```

Tunables (`charts/tide/values.yaml`):

| Helm value                                        | Default | Purpose                |
| ------------------------------------------------- | ------- | ---------------------- |
| `prometheus.serviceMonitor.enabled`               | `false` | Toggle ServiceMonitor  |
| `prometheus.serviceMonitor.interval`              | `30s`   | Scrape interval        |
| `prometheus.serviceMonitor.scrapeTimeout`         | `10s`   | Scrape timeout         |
| `prometheus.retentionTime`                        | `15d`   | TSDB retention — maps to `--storage.tsdb.retention.time` on the operator-managed Prometheus |
| `prometheus.endpoint`                             | `""`    | Prometheus base URL — injected server-side as `PROM_ENDPOINT` into the dashboard process (see [PromQL proxy](#promql-proxy)); no effect when empty |

The ServiceMonitor selects the existing controller metrics Service
(`control-plane: controller-manager`) on port `https` (8443) with
`insecureSkipVerify: true` against the self-signed webhook cert. Phase 5
issues a proper CA bundle via cert-manager.

> **Note:** the chart ships a `ServiceMonitor` only — it does **not** bundle
> a Prometheus server. `prometheus.retentionTime` and `prometheus.endpoint`
> are consumed by an operator-managed Prometheus instance that the cluster
> administrator provides separately.

#### Retention sizing

`prometheus.retentionTime` maps directly to the
`--storage.tsdb.retention.time` flag on the operator-managed Prometheus. The
`15d` default is sized for a single multi-day run plus a one-week
post-completion analysis window. For organizations tracking cost trends
across **multiple runs**, `30d` or longer is recommended — extend the value
accordingly:

```bash
helm upgrade tide ./charts/tide -n tide-system \
  --set prometheus.retentionTime=30d
```

### PromQL proxy

The TIDE dashboard proxies all Prometheus queries through the existing
[chi](https://github.com/go-chi/chi) HTTP server rather than having the
browser contact Prometheus directly. Two routes are registered:

| Route | Query type |
| ----- | ---------- |
| `GET /api/v1/query` | Instant query |
| `GET /api/v1/query_range` | Range query |

This design provides:

- **Single-origin semantics** — the browser talks only to the dashboard
  origin; no cross-origin requests to Prometheus are required.
- **Zero CORS reconfiguration** — the Prometheus instance needs no
  `--web.cors.origin` flags or middleware changes.
- **Endpoint confinement** — the Prometheus URL (`prometheus.endpoint`) is
  stored server-side and never exposed to the client.

`prometheus.endpoint` is injected as the `PROM_ENDPOINT` environment
variable into the dashboard process **only when non-empty**. When the value
is empty the proxy routes return HTTP `200` with the
`{"status":"unavailable"}` sentinel (deliberately not a 5xx, so the UI can
distinguish not-configured from broken — see the graceful-degradation table
in [docs/dashboard.md](dashboard.md)), and clusters without a Prometheus
instance remain functional for all non-metrics features.

## Tracing

OpenTelemetry tracing is **env-driven** (per Pitfall 24: never bake a
sampler into Go code; let `OTEL_TRACES_SAMPLER` env vars govern). Empty
exporter endpoint → no-op `TracerProvider` (zero overhead, default).

| Env var                          | Helm value                       | Default                          |
| -------------------------------- | -------------------------------- | -------------------------------- |
| `OTEL_EXPORTER_OTLP_ENDPOINT`    | `otel.exporter.endpoint`         | `""` (→ no-op)                   |
| `OTEL_EXPORTER_OTLP_HEADERS`     | `otel.exporter.headersSecretRef` | `""` (→ no headers sent)         |
| `OTEL_TRACES_SAMPLER`            | `otel.tracesSampler`             | `parentbased_traceidratio`       |
| `OTEL_TRACES_SAMPLER_ARG`        | `otel.tracesSamplerArg`          | `1.0`                            |
| `OTEL_SERVICE_NAME`              | `otel.serviceName`               | `tide-controller-manager`        |

`otel.exporter.headersSecretRef` is a `{name, key}` pair (Secret-sourced only —
never a literal value in the chart, mirroring `providerSecretRef`/`GIT_PAT`).
Setting `headersSecretRef.name` wires a `valueFrom: secretKeyRef` env entry
onto both the manager and dashboard Deployment containers, both in
`tide-system`. Reporter Jobs, however, run in each **Project's namespace** —
so they reference the headers via their own `valueFrom: secretKeyRef` against
a Secret named `tide-otlp-headers` (key `OTEL_EXPORTER_OTLP_HEADERS`)
mirrored into that namespace, the same fixed-name cross-namespace mirror
convention as `tide-signing-key`. The manager itself never forwards the
decoded value — it reads `OTEL_EXPORTER_OTLP_HEADERS` only to learn whether
headers are configured, and threads the Secret NAME through
`ReporterOptions.OTLPHeadersSecret`; the reporter Job resolves the value
itself at runtime. This means the Job spec exposes only the Secret NAME —
reading the token requires `get` on Secrets in that namespace, so Job-read
RBAC alone never sees the credential.
The `secretKeyRef` is Optional: if the per-namespace mirror is missing, the
reporter runs without auth headers and an auth-ON Phoenix silently rejects
its spans (dark traces, visible only in the reporter pod's own logs), while
child-CRD materialization proceeds unaffected. See [docs/INSTALL.md § Enable
tracing (Phoenix)](INSTALL.md#enable-tracing-phoenix) for the exact mirror
command.

Enable a real exporter by pointing the chart at an OTLP collector:

```bash
helm upgrade tide ./charts/tide -n tide-system \
  --set otel.exporter.endpoint=otel-collector.observability.svc:4317
```

The same env vars wire into the dashboard Deployment (with
`OTEL_SERVICE_NAME=tide-dashboard` hardcoded so traces from the two
processes are distinguishable in collectors).

### Self-hosted Phoenix

[Arize Phoenix](https://phoenix.arize.com/) is the concrete instance of the
bare-`host:port` pattern above, not a new one — `otel.exporter.endpoint`
targets Phoenix's OTLP gRPC port (`4317`) exactly like any other collector.
It's a separate `helm install` of Phoenix's own official OCI chart
(`oci://registry-1.docker.io/arizephoenix/phoenix-helm`) into its own
namespace — TIDE never bundles it as a subchart (the same documented-install
posture as the Prometheus ServiceMonitor: TIDE ships the wiring value, never
the external system). [docs/INSTALL.md § Enable tracing
(Phoenix)](INSTALL.md#enable-tracing-phoenix) is the copy-pasteable
quickstart; this section is the reference depth behind it.

**Storage — pick exactly one of the chart's own two strategies, never a
third:**

- **Quickstart (SQLite-on-PVC)** — `persistence.enabled=true`,
  `postgresql.enabled=false`. The chart's own `server.maxSpansQueueSize`
  comment gives a concrete sizing heuristic: ~50KiB/span, so 20,000 queued
  spans ≈ 1GiB. A `persistence.size=2Gi` PVC with
  `database.defaultRetentionPolicyDays=7` comfortably holds several
  fixture-scale runs (dozens-to-low-hundreds of spans per five-level
  dispatch tree) on the ~8 GiB dev VM — the chart's own defaults
  (`persistence.size=20Gi`, `defaultRetentionPolicyDays=0` i.e. **never
  expire**) are both being deliberately overridden down: infinite retention
  of full (redacted, but still substantial) message-array content is not an
  acceptable default. Fold Phoenix's own pod footprint (`resources.requests
  1Gi`/`limits 2Gi`) into the existing one-heavy-workload-at-a-time VM
  discipline — don't run Phoenix alongside another heavy `make test-int`
  pass on the same box.
- **Durable (bundled Postgres)** — `postgresql.enabled=true` is the
  **chart's own default** (20Gi PVC via the bundled `groundhog2k/postgres`
  subchart) — the chart's tested, production-shaped happy path. **Honesty
  note:** this milestone's live end-to-end proof exercised the
  SQLite-on-PVC path only; the Postgres path is documented, not
  live-proven, on the constrained dev VM. Before using it, override
  `PHOENIX_POSTGRES_PASSWORD` — the chart's own default is the literal
  plaintext string `"postgres"` (set via `auth.secret[]`, alongside the
  `admin` initial-admin-password fallback below) — both are values to
  override, never accept as-shipped. The two storage strategies are
  mutually exclusive and the chart enforces it itself: a
  `phoenix.validatePersistence` `fail` guard refuses `helm install` /
  `helm template` outright if both `persistence.enabled` and
  `postgresql.enabled` are true (or any other conflicting combination) —
  no TIDE-side hand-holding is needed to avoid the mistake.

**Auth posture** — the chart defaults `auth.enableAuth=true`, the *opposite*
of the raw Phoenix container image's default (which ships auth off); the
recipe keeps it on. Credentials are entirely Secret-sourced by the chart
itself (`auth.createSecret=true` autogenerates a `phoenix-secret` Secret with
`randAlphaNum 32` values, except `PHOENIX_DEFAULT_ADMIN_INITIAL_PASSWORD`,
whose fallback is the weak literal `admin` — change it at first login). The
flow from there: log in with that password → **Settings → API Keys** → mint
a System API key → `Authorization: Bearer <key>` header, exactly the flow
[docs/INSTALL.md](INSTALL.md#enable-tracing-phoenix) walks step-by-step. A
dev-only `--set auth.enableAuth=false` override exists and may be reached
for on a throwaway cluster, but only under the same exposure framing as
everything else in this section: **port-forward-only access, never
NodePort/LoadBalancer.** The chart's own `service.type` default is
`NodePort` and `ingress.enabled` defaults to `true` with no host set —
both more exposed than the recipe needs; override to
`service.type=ClusterIP` and `ingress.enabled=false` and reach Phoenix the
same way every other TIDE surface is reached, `kubectl port-forward`. A
LAN-reachable, unauthenticated Phoenix holds full
(redacted-but-substantial) prompt/completion history — nothing else in
TIDE's threat model covers that exposure surface.

### Opting down from 100% sampling

The chart defaults `otel.tracesSamplerArg` to `1.0` (v1.0.8 OBS-01) — TIDE's
dispatch volume is dozens-to-hundreds of spans per run, not web-service QPS,
so full sampling is the right default and a demo run no longer has a 90%
per-run chance of an empty Phoenix. High-volume installs can opt down:

```bash
helm upgrade tide ./charts/tide -n tide-system \
  --set otel.tracesSamplerArg=0.1
```

**Read this before opting down — the ratio does not do what it sounds like
it does.** `parentbased_traceidratio` gates sampling decisions at the
Project-level root span only. Once a run's root span IS sampled, every
descendant level's AGENT spans (Milestone, Phase, Plan, Task) export in
full — the ratio controls run-level visibility, not per-span volume. If the
root is NOT sampled, descendant-level spans still export as an
**orphaned/rootless trace fragment** in Phoenix: they carry no parent to
attach to, so they show up disconnected from the run they belong to rather
than simply not appearing.

There is one coherent path within this limitation: each level's
reporter-emitted LLM message spans (Phase 44) follow the `sampled` flag of
the traceparent the manager hands that level's reporter Job. After this
phase (Plan 46-04's D-02 fix), that flag carries the emitting span's real
sampling decision whenever the reporter spawn happens in the same reconcile
as the span emission — the common path — so a ratio-dropped Project root
also drops its own reporter's LLM spans: no orphaned LLM-message fragment
from the root level. If the root's reporter spawn is retried on a later
reconcile (a transient Job-create failure, or a crash between emission and
spawn), the flag defaults to sampled and the root-level fragment can still
appear — a bounded exception, root level only, inert at the default
`tracesSamplerArg=1.0`. The deeper cross-level cascade (a Milestone/Phase/Plan/Task AGENT
span whose *own* sampling state doesn't propagate coherently to its child
level's reporter) remains a documented limitation, not a bug fix candidate:
closing it would require persisting a sampled bit durably across
reconciler/controller boundaries (a schema change disproportionate to a
case that's fully inert at the 1.0 default) and is deliberately out of
scope.

### OpenInference attribute names

Spans use the OpenInference vocabulary (Phoenix, LangSmith, Arize all
consume it natively). Helpers in `pkg/otelai/`:

- `LLMInputMessages`, `LLMOutputMessages` — flattened message arrays
- `TokenCount` — input/output token totals
- `AgentInvocation` — agent + version on the parent dispatch span
- `ArtifactPath` — PVC reference (never inline LLM payload as a span attr — D-O5)

D-O5 is **enforced at the public API surface** via
`TestNoPayloadHelperOnPublicSurface`: any future helper that accepts inline
LLM payload bytes as a top-level attribute value fails CI. See
`pkg/otelai/doc.go` for the spec citation.

### Dashboard deep link to Phoenix (`phoenix.baseURL`)

`phoenix.baseURL` is the base URL of a self-hosted Arize Phoenix instance —
see [§ Self-hosted Phoenix](#self-hosted-phoenix) above for the full install
recipe and [docs/INSTALL.md § Enable tracing
(Phoenix)](INSTALL.md#enable-tracing-phoenix) for the copy-pasteable
quickstart; this section covers only the config value and what it wires up.
Set it and the dashboard's `GET
/api/v1/config` reports the value as `phoenixBaseURL`, which the SPA uses to
render a deep-link affordance from a span/trace in the TIDE dashboard
straight to its Phoenix view:

```bash
helm upgrade tide ./charts/tide -n tide-system \
  --set phoenix.baseURL=http://phoenix.observability.svc:6006
```

The default is `""`. Empty means `phoenixBaseURL` reports `""` and the SPA
renders **no deep-link affordance at all** — no dead buttons pointing at a
Phoenix instance that doesn't exist.

The deep link targets Phoenix's shareable-URL redirect routes,
`/redirects/traces/{trace_id}` and `/redirects/spans/{span_id}`, which
require **Phoenix >= 14.2.0**. These routes are project-agnostic — TIDE
never needs to resolve or set a Phoenix project name for the deep link to
work. The § Self-hosted Phoenix recipe's pinned chart (`10.0.1`) ships
`appVersion: 18.1.0` — freshly re-verified live at doc-authoring time —
clearing this floor with room to spare.

One related footnote: TIDE sets no `openinference.project.name` resource
attribute on any span, so all TIDE traces land in Phoenix's default
project. This only matters to an operator browsing Phoenix's project list
directly instead of following the dashboard's deep link — the deep link
itself needs no project name.

### Oversight, System-loop, and fan-out provenance (OBS-06)

Three shapes this milestone shipped are queryable in Phoenix on the
existing `loop.*`/`evaluation.*`/`human_intervention` conventions — no
bespoke instrumentation, no new dashboard endpoint. All three recipes use
the same `GET /v1/projects/<project_id>/spans?limit=1000` form the Phase 54
SC3 evidence bundle proved live against a port-forwarded Phoenix instance
(`54-SC3-evidence/EVIDENCE.md`); swap the query string per recipe below.
D-15 verifies all three live once, against the same kind cluster as the
OVR-05 proof run — nothing in this section depends on that verification to
be correct, since every span-emission behavior is pinned by a deterministic
test first (`internal/controller/oversight_span_test.go`,
`internal/systemloop/promotion_span_test.go`).

**D-15 correction (62-14 live proof):** the three recipes below originally
documented Phoenix's `attributes["key"] == "value"` filter-expression syntax
as the query string to append. Verified live against a real Phoenix instance
(chart 10.0.1) that this syntax is **silently ignored** on the
`GET /v1/projects/{id}/spans` REST endpoint used here — passing it as
`filter_condition=<expr>` returns the full, unfiltered span set every time
(confirmed with a deliberately-nonexistent attribute key, which still
returned all spans rather than zero) — a worse failure mode than an error,
since the unfiltered result can be mistaken for a correctly-scoped one. The
REST list-spans endpoint's real, live-verified filter mechanism is the
`attribute=key:value` query parameter (multiple `attribute=` params AND
together); the recipes below use that form.

**1. Oversight decisions.** Every cull, rescope, budget breach, and scoped
budget-park resume the operator triggers emits one span carrying
`human_intervention=true`, `tide.oversight.node` (`kind/name`, e.g.
`phase/23-foo`), `tide.oversight.verb` (`cull`|`rescope`|`budget`|`resume`,
widened to include `promote`|`rollback` by the System-loop spans in recipe 4),
`tide.oversight.reason` (the machine condition reason — `CulledByOperator`
vs `SupersededByRescope` is what distinguishes an operator-direct cull from a
rescope supersede; omitted where the verb already IS the classification), and
— for a cull with a positive refund — `tide.oversight.refund_cents`. Filter on
`tide.oversight.verb` to list every decision of one kind; group by
`session.id` (the Project UID) to see one run's full oversight history in
order:

```
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.oversight.verb:cull
```

Read `tide.oversight.node`, `tide.oversight.reason`, and
`tide.oversight.refund_cents` off each matching span for the "what was culled,
why, and how much came back" triple — D-16's audit trail is these spans and
nothing else; there is no separate decision log to cross-reference.

**`resume` (Phase 62 Plan 16 gap closure — the 62-14 live proof finding is
resolved):** `tide resume <kind>/<name>` (`cmd/tide/resume.go`'s
`resumeNodeScoped`) still clears `ConditionBudgetExhausted` and stamps
`AnnotationBudgetEnvelopeResumedAt` entirely CLI-side — the `tide` binary
still has no OTel exporter of its own, and D-62-16a keeps it that way. The
span is instead minted by the manager, one reconcile later: both the
Milestone and Phase reconcilers now call `emitBudgetResumeSpanIfNeeded`
(`internal/controller/oversight_resume_span.go`) immediately after their own
budget-envelope evaluation step, which detects the resume edge (the resume
annotation present, `ConditionBudgetExhausted` no longer `True`) and emits
exactly once per resume instant, gated by the durable
`Status.BudgetResumeSpanKey` marker. Because emission is manager-side, the
span appears within one reconcile of the CLI command completing, not
synchronously with it:

```
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.oversight.verb:resume
```

**2. System-loop promotions and rollbacks.** `internal/systemloop` emitted
zero spans before this plan (`promotion_span.go` is its first). A
terminalized `SystemExperiment` emits an `evaluation.result`-bearing span
(`loop.kind == "evaluator"`, mirroring the Task loop's own EVALUATOR-kind
span, gated on a non-empty `AttemptID` — the D-14 stub verifier used for
this milestone's proof tier never populates one, so this span does not
appear on a stub-only run; a real verifier dispatch is needed to observe
it); applying a promotion or a rollback emits a SEPARATE span reusing the
`tide.oversight.*` family with `tide.oversight.verb` in `("promote",
"rollback")` and `tide.oversight.node` naming the target
(`<level>/<field>`, e.g. `milestone/model`, or `template/prompt` for the
git-mechanism candidates that have no live config toggle). Both promotion
and rollback spans always carry `human_intervention=true` — evidence is
necessary, human approval is sufficient, so every durable promotion write
is by construction a human-directed action. The promotion/rollback span
does NOT carry `loop.kind` — it is a distinct span from the evaluation span
above, not the same span with both attributes, so query each separately:

```
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.oversight.verb:promote
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.oversight.verb:rollback
GET /v1/projects/<project_id>/spans?limit=1000&attribute=loop.kind:evaluator
```

**3. Fan-out sibling groups.** A tidepool sibling or reduce Task's span
carries `tide.tidepool.group` (the reduce CR's own name — the group ID),
`tide.tidepool.role` (`sibling`|`reduce`), and `tide.tidepool.index`
(`"0".."N-1"`, absent on the reduce CR itself). Filter on
`tide.tidepool.group` to retrieve one fan-out group's siblings and its
reduce span together in a single query — the low-cardinality `tidepool` tag
(`tag.tags` contains `"tidepool"`) makes a cheap first-pass filter when the
exact group name isn't known yet:

```
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.tidepool.group:<reduce-cr-name>
```

Cross-pod clock skew (STATE.md Blockers/Concerns) remains an open,
unverified pitfall for this specific query: a single-node kind cluster
cannot surface a child span whose wall-clock timestamp lands outside its
parent's window, so a multi-node live run is the only environment that
would expose it. Nothing in the query shape above depends on timestamp
ordering — the group filter matches on the `tide.tidepool.group` attribute
value, not span timing — so the query itself is unaffected either way.

## Logs

Structured JSON via zap-behind-logr (~3× the field-heavy throughput of
slog per RESEARCH/STACK.md). Every reconcile log line carries the
canonical `{project, phase, plan}` label set so log-aggregator filters
align with metric/trace queries.

## What's coming

Phase 5 expands this doc with:

- Example Grafana dashboards (controller + dashboard + per-Project)
- Prometheus alert rule starter set (`SecretLeakBlockedBurst`,
  `BudgetExceededRate`, `DispatchLatencyP99`)
- OpenTelemetry collector deployment recipe (tail-sampling on by default)
- Trace-driven debugging walkthroughs for the four reconciler dispatch sites
