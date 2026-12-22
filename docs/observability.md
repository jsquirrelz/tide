# TIDE Observability

The env-var, ServiceMonitor and tracing reference for the TIDE
controller-manager and dashboard.

## Three signal types

| Signal  | Where                                              | Notes                                                |
| ------- | -------------------------------------------------- | ---------------------------------------------------- |
| Logs    | controller + subagent pods, JSON via zap-behind-logr | controller-runtime `controller`/`namespace`/`name` keys per reconcile record |
| Metrics | `:8443/metrics` on the controller-manager Service  | Bounded cardinality — no `task` label (Pitfall 17)   |
| Traces  | OTLP gRPC, OpenInference attribute names           | Hand-rolled `pkg/otelai` (no Go OpenInference SDK in 2026) |

## Metrics

Metrics ship live on the controller-manager metrics Service:

```bash
kubectl port-forward -n tide-system svc/tide-controller-manager-metrics-service 8443:8443
curl -k https://localhost:8443/metrics | grep '^tide_'
```

`tide_projects_blocked{reason}` is a gauge of Projects currently holding
dispatch, refreshed wholesale from a periodic List by a leader-elected
manager Runnable (`internal/controller/stuck_gauges.go`). `reason` is one of
`billing_halt`, `failure_halt`, `verify_halt` or `budget_blocked`; a Project
holding for several reasons counts once under each.

`internal/metrics/registry.go` also registers the task, token, cost,
duration, push, integration and dispatch-latency series (`tide_tasks_*`,
`tide_tokens_*`, `tide_cost_cents_total`, `tide_cache_savings_cents_total`,
`tide_task_duration_seconds`, `tide_push_jobs_total`,
`tide_integration_outcomes_total`, `tide_secret_leak_blocked_total`,
`tide_budget_overruns_total`, `tide_pricing_fallback_total`,
`tide_dispatch_latency_seconds`). No Stage code path increments them: they
scrape as absent series. Spend and usage for a Stage run are read from the
Project's `status.budget` (`tide describe-budget`) and the dashboard's
budget view. The dashboard's PromQL proxy and Telemetry panels degrade
gracefully while these series are empty.

### Cardinality

**Per-task Prometheus labels are forbidden.** A single run may contain
thousands of Tasks; adding a `task` label produces unbounded cardinality and
violates Pitfall 17. Per-task detail is available via CRD `.status` fields,
both indexed and queryable without cardinality risk.
`internal/metrics/registry_test.go` pins each series' label arity.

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
  fixture-scale runs (dozens-to-low-hundreds of spans per run) on the ~8 GiB dev VM — the chart's own defaults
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
  note:** the live end-to-end proof exercised the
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
it does.** `parentbased_traceidratio` gates sampling decisions at a trace's
root span only. Once the root is sampled, every descendant span exports in
full — the ratio controls run-level visibility, not per-span volume. A
descendant whose parent context reaches it without the parent's sampling
decision can still export as an **orphaned/rootless trace fragment** in
Phoenix, disconnected from the run it belongs to. The default
`tracesSamplerArg=1.0` never produces such fragments.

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

### System-loop promotion provenance

`internal/systemloop/promotion_span.go` emits the System loop's spans on the
existing `loop.*`/`evaluation.*`/`human_intervention` conventions — no
bespoke instrumentation, no new dashboard endpoint. Query them with Phoenix's
REST list-spans endpoint and its `attribute=key:value` query parameter
(multiple `attribute=` parameters AND together). Phoenix's
`attributes["key"] == "value"` filter-expression syntax is **silently
ignored** on this endpoint: passed as `filter_condition=<expr>`, it returns
the full, unfiltered span set, which can be mistaken for a correctly scoped
result.

A terminalized `SystemExperiment` emits an `evaluation.result`-bearing span
(`loop.kind == "evaluator"`), gated on a non-empty `AttemptID`: a stub
verifier never populates one, so a real verifier dispatch is needed to
observe it. Applying a promotion or a rollback emits a SEPARATE span carrying
`human_intervention=true`, `tide.oversight.verb` (`promote`|`rollback`) and
`tide.oversight.node` naming the target (`<level>/<field>`, e.g.
`task/model`, or `template/prompt` for the git-mechanism candidates that
have no live config toggle). Evidence is necessary, human approval is
sufficient, so every durable promotion write is a human-directed action. The
promotion/rollback span does NOT carry `loop.kind`, so query each
separately:

```
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.oversight.verb:promote
GET /v1/projects/<project_id>/spans?limit=1000&attribute=tide.oversight.verb:rollback
GET /v1/projects/<project_id>/spans?limit=1000&attribute=loop.kind:evaluator
```

## Logs

Structured JSON via zap-behind-logr (~3× the field-heavy throughput of
slog per RESEARCH/STACK.md). Reconcile log lines carry controller-runtime's
`controller`, `namespace` and `name` keys, so a log-aggregator filter on the
object name lines up with its `kubectl` and trace views.
