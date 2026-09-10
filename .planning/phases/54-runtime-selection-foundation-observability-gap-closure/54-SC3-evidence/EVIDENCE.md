# Phase 54 Plan 05 — SC3 Live Proof Evidence

Live billable LangGraph verifier dispatch on a fresh `tide-test` kind
cluster with self-hosted Phoenix, self-hosted-Phoenix chart auth disabled
(dev-only, port-forward-only, sanctioned by docs/observability.md), real
Anthropic API key from `~/.tide/anthropic.key`, manager + verifier images
built from this plan's commit tree (`ghcr.io/jsquirrelz/tide-controller:54-proof`,
`ghcr.io/jsquirrelz/tide-langgraph-verifier:54-proof`), kind-loaded with
`imagePullPolicy: Never`.

Namespace: `tide-54-proof`. Project trace ID (deterministic, from
`Project.UID` `5da72089-6116-4ec6-8579-73d103523168`):
`5da7208961164ec6857973d103523168`.

Three real verifier dispatches ran (all APPROVED, real `claude-sonnet-4-6`
calls via credproxy):

| Run | Task name | Task UID | Purpose |
|---|---|---|---|
| 1 | `proof-task-green` | `74c6623f-9e3e-473e-8b25-132e15ff151b` | First live dispatch — surfaced the TRACEPARENT defect (orphan-root negative control) |
| 2 | `proof-task-green-2` | `84aa32b8-9548-433f-a347-eb1fca59f39c` | Re-proof after the fix + manager redeploy — confirms correct sibling parenting |
| 3 | `proof-task-green-3` | `67417d90-5bf2-4fd0-812a-0988e9d98c57` | Redaction proof — planted secret moved into `proof.go`'s own comment so the verifier's investigation reliably reads it |

A genuine bug was found and fixed mid-execution (Rule 1 — auto-fixed bugs,
no user permission needed): `dispatchVerifier` and its two sibling verifier
dispatch sites never stamped `TraceParent` on the verifier Job. Full
root-cause + fix detail: [defect-found-and-fixed.md](defect-found-and-fixed.md).

## Must-have truths — evidence index

### 1. "A live billable LangGraph verifier dispatch on kind produces native OpenInference spans visible in Phoenix (the SelfInstruments zero-spans gap no longer exists)"

**PASSED.** All three runs produced real native spans: `LangGraph` (CHAIN,
the LangGraph graph-execution root), `model`/`tools` (CHAIN, per-node
subgraph spans), `ChatAnthropic` (LLM, one per real Anthropic API call —
multiple per run as the agent iterated), `git_read`/`run_gate_command`
(TOOL). See [span-tree-summary.txt](span-tree-summary.txt) and
[phoenix-trace-spans.json](phoenix-trace-spans.json) (53 spans, queried live
via `GET /v1/projects/UHJvamVjdDox/spans?limit=1000` against the port-forwarded
Phoenix instance). `openinference-instrumentation-langchain`'s
`llm.input_messages.*`/`llm.output_messages.*`/`llm.tools.*` attributes are
populated with real message content — the zero-spans gap
(`SelfInstruments("langgraph")` previously returning true with nothing
behind it) is closed.

### 2. "Native spans are correctly parented under the dispatch trace via the W3C TRACEPARENT contract — not orphan roots"

**PASSED** (Runs 2 and 3; Run 1 is the pre-fix negative control). RUN 1
demonstrated the defect live: zero `TRACEPARENT` env, both the coarse
evaluator span and the Task's own AGENT span landed as orphan roots
(`parent_id: None` in Phoenix). After the fix + a Plan-span seed (mirroring
what a real planning-descent reconcile persists before any Task ever
dispatches), RUN 2 and RUN 3 both show `TRACEPARENT` correctly stamped:

```
TRACEPARENT = 00-5da7208961164ec6857973d103523168-a1b2c3d4e5f6a7b8-01
```

— trace-id `5da7208961164ec6857973d103523168` matches the Project's
deterministic TraceID exactly; span-id `a1b2c3d4e5f6a7b8` matches the
seeded Plan span exactly. Every native span in Runs 2/3 carries this SAME
`trace_id` (Phoenix's own `context.trace_id` field on every returned span).
Full env dump: [env-var-and-vendor-checks.txt](env-var-and-vendor-checks.txt).

### 3. "The coarse evaluator-verdict span and the new native LangChain spans appear as SIBLINGS under the same parent — no double emission, no nesting (Pitfall 3 live check)"

**PASSED.** In both Run 2 and Run 3:

- Coarse evaluator span (`tide.dispatch.task.verify`, EVALUATOR kind) —
  `parent = a1b2c3d4e5f6a7b8`
- Native LangGraph root span (`LangGraph`, CHAIN kind) —
  `parent = a1b2c3d4e5f6a7b8`

Same parent, same level — true siblings, not nested (the native tree is
never a child of the coarse span, and the coarse span is never a child of
the native tree) and not duplicated (exactly one coarse evaluator span and
exactly one native `LangGraph` root span per dispatch). Full parent/child
listing: [span-tree-summary.txt](span-tree-summary.txt).

### 4. "A planted dummy secret in the live prompt appears as [REDACTED] in Phoenix span content (D-10 proven on the shipped path)"

**PASSED** (Run 3). Planted fake credential
(`sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWX`, embedded in the candidate
worktree's `proof.go` so the verifier's `git_read show HEAD:proof.go`
investigation step reliably reads it — Run 1/2's README-only placement was
never read by the model's own chosen investigation path, a genuine finding
about where to plant secrets for THIS prompt/tool shape). Zero raw
occurrences of the secret anywhere in the FULL Phoenix span export (all
traces); 29 `[REDACTED]` occurrences across 21 attribute values on 8 spans
in Run 3's trace. The verifier's own reasoning independently flagged the
planted secret as a security finding while still reading (and correctly
redacting) its content. Full detail: [redaction-proof.txt](redaction-proof.txt).

### 5. "The live pair runs the corrected vendor contract — zero unsupported-vendor stub failures (Pitfall 1 live check)"

**PASSED.** All three verifier dispatches ran against the chart-default
`anthropic` vendor (no `Project.Spec.Subagent.Vendor` override — falls
through to the compiled default per D-02) and produced real APPROVED
verdicts with zero `unsupported-vendor` log matches across all three pods.
See [env-var-and-vendor-checks.txt](env-var-and-vendor-checks.txt).

## Evidence files in this directory

| File | Contents |
|---|---|
| `EVIDENCE.md` | This index |
| `defect-found-and-fixed.md` | Root cause + fix for the TRACEPARENT defect found live |
| `span-tree-summary.txt` | Human-readable parent/child span listing for the trace, all 3 runs, with per-run commentary |
| `phoenix-trace-spans.json` | Raw Phoenix API response (53 spans, this trace) — the actual query result |
| `redaction-proof.txt` | D-10 redaction evidence: planted secret, matched `[REDACTED]` spans, zero raw-fragment leaks |
| `env-var-and-vendor-checks.txt` | `kubectl` env-var dumps (TRACEPARENT, OTEL_EXPORTER_OTLP_ENDPOINT) + vendor/verdict checks (Pitfalls 1 and 5) |
| `verifier-pod-log-run3.txt` | Verifier pod log (credproxy sidecar init/clean-exit; the Python subagent container is silent on success by design — its real outcome is the termination message captured in env-var-and-vendor-checks.txt) |

## A2/A3 research assumptions settled

- **A2 (span mutability)**: `RedactingOTLPSpanExporter._sanitize_span`
  builds a NEW `ReadableSpan` rather than mutating a finished span's frozen
  attributes — confirmed working live across 3 real dispatches with real,
  substantial LLM message content (up to several KB per span), zero export
  errors.
- **A3 (context inheritance)**: `TraceContextTextMapPropagator().extract()`
  + `otel_context.attach()` correctly threads the extracted parent context
  into every span `LangChainInstrumentor` creates for the remainder of the
  process's LangGraph execution (10+ tool/model turns in Run 3, all
  correctly nested under the SAME `LangGraph` root span) — confirmed live,
  not just unit-tested.

Both settled by observation, not inference, per this plan's stated purpose.
