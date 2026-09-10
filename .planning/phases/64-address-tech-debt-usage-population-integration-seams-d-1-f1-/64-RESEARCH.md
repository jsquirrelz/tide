# Phase 64: Address Tech Debt (D-1, F1, F2, F3) - Research

**Researched:** 2026-08-13
**Domain:** Go controller internals (budget/reservation accounting, verify-panel verdict reduction, cull cascade) + Python LangGraph image (LangChain usage-metadata extraction, wire-contract envelope writer) + one CRD doc-comment/manifest fix
**Confidence:** HIGH — every root cause below was confirmed by direct code reading (file:line), not inferred from the audit summary. All four items are closed-scope defect fixes against an already-shipped v1.0.10 codebase; no new architecture is being introduced.

## Summary

This phase closes four items the v1.0.10 milestone audit (`.planning/v1.0.10-MILESTONE-AUDIT.md`) recorded as tech debt, not new features. There is no REQUIREMENTS.md mapping — the four audit item IDs (D-1, F1, F2, F3) are the scope contract, confirmed unchanged from the phase description.

**D-1 (usage population)** is confirmed still open: `cmd/tide-langgraph-verifier/verifier/envelope.py`'s `write_envelope_out()` and `write_termination_stub()` have no `usage` parameter at all — every dispatch through the LangGraph image writes a zero-value `Usage{}` onto the wire, even though the Go side (`pkg/dispatch.Usage`, `TerminationStub.Usage`) and every downstream consumer (task_controller.go cost rollups, `SystemExperiment.Status.CostCents`, `SumSettledEvalSpend`) already fully expect and trust a populated value. The wire contract for `usage` is *already pinned* in `pkg/dispatch/testdata/envelope_out_golden.json` (a full `usage` object with real numbers) but the golden-fixture parity test in Python never exercises it — this is the exact RED-first extension point.

**F1 (panel-seat verdict chokepoint)** is confirmed: `ReadVerifierPanelOut` (`internal/dispatch/podjob/backend.go:418-505`) raw-casts `stub.GateDecision` into `pkgdispatch.Verdict` without validating through `pkgdispatch.ClassifyVerdict`, unlike the sibling filter path (`collectFilterDecisions`, `task_controller.go:4404-4434`) which explicitly re-derives. Tracing the data flow proves this is a real (not theoretical) bug: `dominanceVerdict`/`quorumVerdict`/`worstVerdict` (`internal/controller/verify_panel.go`) only test `== VerdictBlocked` and `== VerdictRepairable` — any other string (a garbled/unparseable `gateDecision`) silently falls through as APPROVED-equivalent *during the fold itself*, and the downstream `ClassifyVerdict` re-derivation in `handleVerifierCompletion` (task_controller.go:5266-5277) runs on the *already-folded, already-canonical* result, so it cannot undo the damage.

**F2 (cull × tidepool blind spot)** is confirmed as a three-part defect, not one: (1) `computeTidepoolReadiness` (`tidepool.go:124-143`) never checks `LevelPhaseCulled` in its terminal-phase switch, so culling one sibling of a tidepool group without culling the whole group stalls that group's reduce CR in an infinite 10s-requeue loop; (2) `refundSeed` (`cull_refund.go:521-523`) releases only bare Task-UID reservation keys, never the derived `<uid>-filter` / `<uid>-filter-seat<i>` keys the filter/tournament paths reserve, so those reservations strand permanently in the in-process `ReservationStore` until manager restart; (3) `budget.SubtreeCommittedCents`/`ReservationStore.TotalReservedFor` (exact-match lookups against bare UIDs) structurally cannot see the derived keys, so a node's subtree-scoped "reserved" total under-counts real held reservations whenever a tidepool round has outstanding per-candidate verifier slots — this also corrupts the cull refund's own "committed" measurement (`buildCullRefundPlan` calls `SubtreeCommittedCents` at `cull_refund.go:582`).

**F3 (stale CRD image example)** is a one-line doc-comment fix (`api/v1alpha3/project_types.go:209`) plus `make manifests` to regenerate the two shipped CRD YAMLs that bake the stale example in.

**Primary recommendation:** Fix all four independently (they touch disjoint files/packages and have no dependency on each other) in a single phase, RED-first per CLAUDE.md convention, in this order: F3 (trivial, ships-in-chart urgency) → F1 (small, self-contained, clear regression test) → D-1 (larger, spans Python+Go wire contract, has a genuine open design decision to resolve first — see Open Questions) → F2 (largest, three-part fix, needs a new cull×tidepool test file).

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Token usage extraction (D-1) | LangGraph image (Python, in-pod) | — | Only the pod holds the live `AIMessage`/`usage_metadata` from the LangChain model invocation; nothing upstream can reconstruct it |
| Cost computation from tokens (D-1) | LangGraph image (Python, in-pod) — recommended | Go controller (rejected as primary; ~15 existing call sites already trust `out.Usage.EstimatedCostCents` verbatim with no funnel point) | The wire contract (`envelope_out_golden.json`) already expects a populated `estimatedCostCents` value written by the envelope producer, mirroring every other `write_envelope_out` field (caller assembles, function passes through verbatim) |
| Verdict canonicalization (F1) | K8s controller (`internal/dispatch/podjob`) | — | The controller already owns `ClassifyVerdict` as the single fail-closed parser; the pod-side `classify_verdict` (Python) independently canonicalizes before writing, but the controller must never trust the wire string without re-deriving (defense in depth against corruption/downgrade between pod and controller read) |
| Tidepool readiness / reservation accounting (F2) | K8s controller (`internal/controller`, `internal/budget`) | — | Both the tidepool reduce state machine and the cull cascade are controller-only mechanisms; no pod-side involvement |
| CRD schema doc comments (F3) | CRD type definitions (`api/v1alpha3`) → generated manifests | Helm chart (`charts/tide-crds`) | `api/v1alpha3/project_types.go` is the single source; `make manifests` regenerates both shipped YAMLs — never hand-edit the generated files |

## Project Constraints (from CLAUDE.md)

These bind every task in this phase; the plan must not contradict them:

- **Defect fixes land RED-first** — a regression test reproducing the incident precedes the fix, at the root, never as a workaround. Applies to all four items; concrete RED-test locations are identified below for D-1 and F1 (existing files to extend), and F2 (new test needed — no existing test intersects cull with tidepool).
- **Cross-language wire parity is pinned by ONE Go-emitted golden** read by both `go test` and pytest (`pkg/dispatch/testdata/gate_decision_golden.json`, `envelope_out_golden.json`) — never two independently-typed literals. D-1's fix must extend the EXISTING `envelope_out_golden.json`/`test_envelope_out_golden_fixture_parity` pair, never fork a new fixture.
- **Fail-closed defaults on every parse/verdict/registry path** — unknown role, unparseable verdict, or missing envelope resolves to the safe terminal, never a silent success. F1's fix is a direct instance of this rule.
- **Extend existing test tables and files; don't fork them** (`materialize_test.go`, `worktree_test.go` precedent) — applies to `backend_test.go` (F1), `test_envelope.py` (D-1), `cull_refund_test.go`/`tidepool_test.go` (F2).
- **`charts/tide/values.yaml` is a FIXED contract** — not touched by this phase; F3 only touches `api/v1alpha3/project_types.go` + regenerated CRD YAMLs.
- **Chart is FIXED, binary catches up to it** — not directly relevant here since no chart values change; noted for completeness.
- **Go's `-run` filter silently no-ops on zero matches; `pytest` hard-errors on a missing file target** — cite exact test names below (all grepped, confirmed to exist).

## Standard Stack

No new libraries are introduced by this phase. The relevant already-pinned dependency for D-1:

| Library | Version (pinned, `cmd/tide-langgraph-verifier/requirements.txt`) | Purpose | Why Standard |
|---------|------|---------|--------------|
| `langchain-core` | 1.4.9 | `AIMessage.usage_metadata` / `UsageMetadata` standard type, `get_usage_metadata_callback`/`UsageMetadataCallbackHandler` | LangChain's own provider-agnostic token-usage abstraction — the SAME `init_chat_model` seam PROV-01 already standardized on (Phase 63); no per-vendor branching needed |
| `langchain` | 1.3.14 | `create_agent` (already in use) | Already the image's agent factory; `compiled.invoke(...)`'s returned `messages` list carries the `AIMessage`s whose `usage_metadata` this phase reads |
| `langchain-anthropic` | 1.4.8 | Anthropic provider adapter (already in use) | Populates `usage_metadata.input_token_details.{cache_read,cache_creation}` per Context7 docs |
| `langchain-openai` | 1.3.5 | OpenAI provider adapter (already in use) | Populates `usage_metadata.input_token_details.cache_read` (no `cache_creation` — OpenAI publishes no cache-write fee, matches `internal/pricing/pricing.go`'s existing comment) |

**Version verification:** confirmed via `grep -n "langchain" cmd/tide-langgraph-verifier/requirements.txt` — all four already pinned and installed; no `pip install` / new dependency needed for this phase.

**Installation:** none required.

## Package Legitimacy Audit

**Not applicable — this phase installs zero new external packages.** D-1's fix uses `langchain_core.callbacks.get_usage_metadata_callback`/`UsageMetadataCallbackHandler`, part of the already-pinned `langchain-core==1.4.9` dependency (confirmed via Context7 official docs, see Sources). F1/F2/F3 are internal Go-only fixes. The Package Legitimacy Gate protocol is skipped per its own "Required whenever this phase installs external packages" trigger — it is not triggered here.

## Architecture Patterns

### System Architecture Diagram — D-1's usage-population data flow (current vs. fixed)

```
CURRENT (broken):
  LangChain model.invoke() ──> AIMessage(usage_metadata={...})  [discarded]
        │
        ▼
  agent.run_agent() returns str ONLY (structured_response.model_dump_json() or prose)
        │
        ▼
  __main__.py's write_envelope_out(...)  [NO usage kwarg exists]
        │
        ▼
  out.json / termination stub:  "usage": {}  (zero value, always)
        │
        ▼
  Go: task_controller.go reads out.Usage.EstimatedCostCents == 0 always
        │
        ▼
  SystemExperiment.Status.CostCents = 0 always ──> SumSettledEvalSpend() inert

FIXED (this phase):
  LangChain model.invoke() ──> AIMessage(usage_metadata={input_tokens, output_tokens,
                                          input_token_details: {cache_read, cache_creation}})
        │  (one or more AIMessages per agent loop — create_agent's tool-calling loop
        │   invokes the model once per round; must SUM across all rounds, not take
        │   only the final message)
        ▼
  agent.run_agent() [MODIFIED: also returns/threads aggregated usage]
        │
        ▼
  verifier/pricing.py (NEW, ported from internal/pricing/pricing.go) computes
  estimatedCostCents from the aggregated raw token counts
        │
        ▼
  __main__.py's write_envelope_out(..., usage={...})  [MODIFIED: usage kwarg added]
        │
        ▼
  out.json / termination stub: "usage": {inputTokens, outputTokens, estimatedCostCents,
                                          cacheReadTokens, cacheCreationTokens, iterations}
        │
        ▼
  Go: task_controller.go's EXISTING ~15 call sites (unchanged) read real values
        │
        ▼
  SystemExperiment.Status.CostCents = real cents ──> SumSettledEvalSpend() live
```

### System Architecture Diagram — F1's verdict-chokepoint fix

```
CURRENT (broken):
  K seat pods' termination messages (each carries TerminationStub.GateDecision string)
        │
        ▼
  ReadVerifierPanelOut() [backend.go:481-503]
        │  raw Go type-conversion: pkgdispatch.Verdict(stub.GateDecision)
        │  NO validation — any string passes through unchanged
        ▼
  []PanelSeatResult  (a garbled seat's Verdict is some non-canonical string)
        │
        ▼
  reduceGateDecisions() → dominanceVerdict()/quorumVerdict()/worstVerdict()
        │  these ONLY test `== VerdictBlocked` / `== VerdictRepairable`
        │  a non-canonical string matches NEITHER → silently treated as
        │  APPROVED-equivalent DURING THE FOLD
        ▼
  reduced GateDecision (verdict may be wrongly APPROVED)
        │
        ▼
  handleVerifierCompletion's ClassifyVerdict(raw) [task_controller.go:5277]
        │  operates on the ALREADY-CANONICAL folded result — cannot detect
        │  that a seat's raw input was garbled; too late

FIXED (this phase):
  K seat pods' termination messages
        │
        ▼
  ReadVerifierPanelOut() [MODIFIED]
        │  for each seat: json.Marshal(out.Verdict) then
        │  out.Verdict.Verdict = pkgdispatch.ClassifyVerdict(raw)
        │  — mirrors collectFilterDecisions' EXISTING pattern exactly
        ▼
  []PanelSeatResult  (every seat's Verdict is now GUARANTEED one of the 3 canonical values)
        │
        ▼
  reduceGateDecisions() → correct fold (a garbled seat now classifies BLOCKED,
        which dominanceVerdict's `== VerdictBlocked` branch correctly dominates on)
```

### Recommended Project Structure (new/changed files only)

```
cmd/tide-langgraph-verifier/verifier/
├── agent.py              # MODIFY: run_agent aggregates usage_metadata across the
│                          #   agent loop's AIMessages, returns it alongside result text
├── pricing.py             # NEW (recommended): ported cents/MTok tables + Cost()/
│                          #   CacheSavings() mirroring internal/pricing/pricing.go,
│                          #   hand-transcribed with a doc comment tying it to the Go
│                          #   source (same pattern envelope.py already uses for the
│                          #   wire-shape port)
├── envelope.py            # MODIFY: write_envelope_out() + write_termination_stub()
│                          #   gain a `usage` parameter, joined under the `usage` key
├── __main__.py             # MODIFY: every write_envelope_out/write_termination_stub
│                          #   call site (7 call sites, all within main()/_handle_*)
│                          #   threads the aggregated usage dict through
└── tests/
    └── test_envelope.py    # MODIFY: extend test_envelope_out_golden_fixture_parity
                             #   with usage=golden["usage"] + assert reread["usage"]

internal/dispatch/podjob/
└── backend.go              # MODIFY: ReadVerifierPanelOut re-derives via ClassifyVerdict
    backend_test.go          # MODIFY: add TestReadVerifierPanelOut_NonCanonical...

internal/controller/
├── tidepool.go              # MODIFY: computeTidepoolReadiness adds LevelPhaseCulled
│                            #   to the per-slot terminal-phase switch
├── cull_refund.go           # MODIFY: refundSeed also releases derived filter/
│                            #   tournament reservation keys for culled tidepool siblings
├── cull_refund_test.go      # MODIFY: new test(s) intersecting cull with tidepool
├── tidepool_test.go         # MODIFY: new test for Culled in computeTidepoolReadiness
internal/budget/
└── subtree.go / reservation.go  # POSSIBLE MODIFY: derived-key-aware subtree accounting
    (see Open Questions — scope depends on plan-time decision)

api/v1alpha3/
└── project_types.go:209     # MODIFY: one-line doc-comment fix
config/crd/bases/tideproject.k8s_projects.yaml   # REGENERATE via `make manifests`
charts/tide-crds/templates/project-crd.yaml       # REGENERATE via `make manifests`
```

### Pattern 1: Aggregating token usage across a multi-round agent loop
**What:** `create_agent`'s compiled graph invokes the underlying chat model once per tool-calling round (each round costs 2 graph steps per `agent.py`'s own `RECURSION_LIMIT` comment). A single `AIMessage.usage_metadata` on the LAST message under-counts total spend for any run with ≥1 tool call. LangChain provides two mechanisms to capture the FULL per-invocation usage:
1. `get_usage_metadata_callback()` context manager — wraps `compiled.invoke(...)`, returns a dict keyed by model name, each value a `UsageMetadata`-shaped dict already summed across every invocation inside the `with` block.
2. Iterating `result["messages"]` and manually summing each `AIMessage.usage_metadata` — more code, but avoids introducing the callback machinery into the existing `compiled.invoke(...)` call shape.

**When to use:** Any place `run_agent`/`compiled.invoke` runs (every role: verifier, planner, executor, reduce). The reduce role has zero tools (one round, one message) — a degenerate case of the same code path, no special-casing needed.

**Example (Context7-verified, HIGH confidence):**
```python
# Source: https://reference.langchain.com/python/langchain-core/callbacks/usage/get_usage_metadata_callback
from langchain.chat_models import init_chat_model
from langchain_core.callbacks import get_usage_metadata_callback

llm_1 = init_chat_model(model="openai:gpt-5.5")
llm_2 = init_chat_model(model="anthropic:claude-haiku-4-5-20251001")

with get_usage_metadata_callback() as cb:
    llm_1.invoke("Hello")
    llm_2.invoke("Hello")
    print(cb.usage_metadata)
# {'gpt-5.5': {'input_tokens': ..., 'output_tokens': ..., 'total_tokens': ...,
#              'input_token_details': {...}, 'output_token_details': {...}},
#  'claude-haiku-4-5-20251001': {...}}
```
`UsageMetadata`'s exact shape (Context7, `/websites/reference_langchain`):
```json
{
    "input_tokens": 350,
    "output_tokens": 240,
    "total_tokens": 590,
    "input_token_details": {"audio": 10, "cache_creation": 200, "cache_read": 100},
    "output_token_details": {"audio": 10, "reasoning": 200}
}
```
Anthropic rows populate `input_token_details.{cache_read,cache_creation}`; OpenAI rows populate `input_token_details.cache_read` only (no `cache_creation` key — matches `internal/pricing/pricing.go`'s existing "OpenAI publishes no cache-write fee" comment, so `CacheCreationTokens` stays 0 for OpenAI dispatches by construction, not by special-casing).

**A single-model dispatch (this image's actual shape — ONE `init_chat_model` call per pod, per `_build_default_model`)** means `cb.usage_metadata` will have exactly one key; summing over `.values()` is safe and future-proof without hardcoding the model string.

### Pattern 2: Fail-closed verdict re-derivation (F1's fix, existing precedent)
**What:** Never trust a decoded `Verdict` string directly from JSON — always re-marshal and pass through `pkgdispatch.ClassifyVerdict`, which is the ONLY function permitted to produce a canonical `Verdict` value.
**When to use:** Any code path that reads a `GateDecision.Verdict` off a wire document (JSON unmarshal does NOT enforce Go's 3-value string-enum — a Go `type Verdict string` accepts any string).
**Example (existing pattern, `task_controller.go:4420-4429`, ALREADY in the codebase — this is what `ReadVerifierPanelOut` needs to adopt):**
```go
// Source: internal/controller/task_controller.go collectFilterDecisions
raw, mErr := json.Marshal(out.Verdict)
if mErr != nil {
    decisions[s.Name] = pkgdispatch.GateDecision{
        Verdict: pkgdispatch.VerdictBlocked,
        Summary: "filter-verifier verdict marshal failed (fail-closed BLOCKED)",
    }
    continue
}
gd := *out.Verdict
gd.Verdict = pkgdispatch.ClassifyVerdict(raw)
decisions[s.Name] = gd
```

### Anti-Patterns to Avoid
- **A second, independently-typed pricing table that silently drifts from `internal/pricing/pricing.go`:** if D-1's Python cost computation is implemented, its numbers MUST trace back to the Go table with an explicit doc comment (mirroring `envelope.py`'s own "the Go tags are the frozen contract, not this module" precedent) and ideally a cross-language consistency test. Do not invent new price rows independently.
- **Passing only the LAST `AIMessage`'s `usage_metadata`:** under-counts every multi-round dispatch (verifier/planner/executor all use tools). Must sum across the full agent loop.
- **Re-deriving `ClassifyVerdict` only in the K==1 fallback branch of `readVerifierPanelEnvelopes`:** the bug is in the K>1 production path (`ReadVerifierPanelOut`), not the fallback. Fixing the wrong branch leaves F1 open in production.
- **Adding `LevelPhaseCulled` only to `computeTidepoolReadiness` without also fixing `refundSeed`'s reservation release:** the readiness stall and the reservation strand are two independent effects of the same missing-Culled-handling root; fixing one without the other leaves a partial repair (group stops stalling but its reservations still leak).

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Cross-provider token usage extraction | Manual per-vendor response parsing (Anthropic `usage.cache_read_input_tokens` vs OpenAI `usage.prompt_tokens_details.cached_tokens`) | `AIMessage.usage_metadata` (LangChain's standard, provider-normalized `UsageMetadata` type) | Already the abstraction `init_chat_model`/PROV-01 standardized on; hand-parsing raw API responses would reintroduce the exact per-vendor branching PROV-01 eliminated |
| Verdict enum validation | A second ad-hoc string-comparison switch | `pkgdispatch.ClassifyVerdict` (already exists, already the canonical fail-closed parser used at 4 other call sites) | F1 is not "build a validator" — it's "call the ONE validator that already exists at the one call site that forgot to" |
| Cull-aware reservation release | A new bespoke release function for the cull path | `releaseFilterVerifierReservations`/`releaseTournamentVerifierReservations` (already exist in `tidepool_rails.go`, already used by the round's own natural-exhaustion terminal) | These functions already compute the exact derived-key formula (`filterVerifierReservationKey`, `+"-seat"+strconv.Itoa(seat)`); `refundSeed` needs to CALL them for culled siblings, not reimplement the key derivation |

**Key insight:** All four items are "an existing, correct mechanism exists elsewhere in the codebase but this one call site never adopted it" — not missing capability. This should make every fix small and low-risk; the main design work is in D-1 (see Open Questions) and F2's three-part coordination (see below).

## Common Pitfalls

### Pitfall 1: D-1's cost computation site is a genuine open design decision, not a mechanical fix
**What goes wrong:** Assuming "just populate `usage.estimatedCostCents` in Python" is a trivial addition without deciding WHERE the price table lives.
**Why it happens:** `internal/pricing/pricing.go` is deliberately stdlib-only, Go-only (its own doc comment: "This package has NO imports outside the standard library... must stay importable from any current or future provider implementation without becoming an LLM-SDK import site"). The Python image CANNOT import it. There is no existing Python-side pricing precedent to copy (confirmed: `grep -rln "CentsPerMTok\|pricing" cmd/tide-langgraph-verifier/verifier/*.py` returns nothing).
**How to avoid:** Resolve this explicitly at plan time — see Open Question 1 below. Do not let the implementing task silently invent a design.
**Warning signs:** A plan task that says "add usage to write_envelope_out" without specifying where `estimatedCostCents` is computed is underspecified.

### Pitfall 2: F1's fix must not be validated against only the stub-graft branch
**What goes wrong:** `ReadVerifierPanelOut` has TWO code paths that populate `out.Verdict` per seat — (a) unmarshal `bestMsg` directly as a full `EnvelopeOut` (the "future-proof" shape, line ~481-484), and (b) the stub-graft fallback when (a) leaves `out.Verdict == nil` (lines 486-494, the actual shipped verifier image's shape). A fix that only re-derives inside branch (b) misses branch (a) — though in practice today ALL production verifier images write TerminationStub shape (never a full EnvelopeOut to the 4KB termination message), so branch (a) is currently dead for the panel path. Still, the correct fix re-derives AFTER both branches have resolved `out.Verdict` (i.e., once per seat, unconditionally, right before appending to `results`), not inside either branch individually — this is also more robust if a future image ever writes the full-EnvelopeOut shape.
**How to avoid:** Place the `ClassifyVerdict` re-derivation once, after line 502's nil-check block, operating on whatever `out.Verdict` resolved to.

### Pitfall 3: F2's fix scope can silently balloon into a SubtreeCommittedCents redesign
**What goes wrong:** The audit's third F2 sub-finding ("SubtreeCommittedCents doesn't see derived keys") is NOT cull-specific — it's a latent gap in normal (non-cull) mid-round subtree accounting too, since `TotalReservedFor` does exact-match lookups regardless of whether a cull ever happens. Fully "fixing" this could mean teaching `SubtreeCommittedCents`/`DescendantTaskUIDs` to expand every task UID into its possible derived-key variants — a broader, riskier change than the cull-cascade bug the audit flagged.
**How to avoid:** Scope the F2 fix to what the audit actually asks for: (1) `computeTidepoolReadiness` recognizes `Culled` as terminal (stops the stall), (2) `refundSeed` releases derived keys for culled tidepool siblings (stops the permanent strand). Treat "make `SubtreeCommittedCents` derived-key-aware in general" as a SEPARATE, larger decision — flag it explicitly rather than silently expanding scope. See Open Question 2.
**Warning signs:** A task diff touching `DescendantTaskUIDs` or `SubtreeSettledCents`'s core traversal logic is a sign scope has grown beyond the audit's stated finding.

### Pitfall 4: The golden fixture's `usage` shape already exists — don't invent a new one
**What goes wrong:** Designing a fresh `usage` JSON shape for the Python writer without first reading `pkg/dispatch/testdata/envelope_out_golden.json`'s existing `usage` block, which already pins the exact expected keys (`inputTokens`, `outputTokens`, `estimatedCostCents`, `iterations`, `cacheReadTokens`, `cacheCreationTokens`) with a concrete example (`estimatedCostCents: 42`).
**How to avoid:** The `usage` parameter's dict shape for `write_envelope_out` must exactly match this golden's keys — no renaming, no restructuring. `CacheSavingsCents` and `PricingFallbackModel` are absent from the golden (both `omitempty` on the Go side, zero-value in this fixture) — the Python writer should omit them too when zero/empty, matching `write_envelope_out`'s existing omit-when-absent discipline for every other optional field.

## Code Examples

### D-1: existing golden fixture (the target shape, already pinned)
```json
// Source: pkg/dispatch/testdata/envelope_out_golden.json (already committed, Go-emitted)
"usage": {
  "inputTokens": 154000,
  "outputTokens": 8200,
  "estimatedCostCents": 42,
  "iterations": 50,
  "cacheReadTokens": 12000,
  "cacheCreationTokens": 4000
}
```

### D-1: the exact RED-first extension point (test already exists, just doesn't cover usage)
```python
# Source: cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py:605-656
# test_envelope_out_golden_fixture_parity already round-trips the golden's
# OTHER fields through write_envelope_out. It currently omits `usage`
# entirely from both the write call and the assertions. Adding:
envelope.write_envelope_out(
    out_path,
    exit_code=golden["exitCode"],
    result=golden["result"],
    reason=golden.get("reason", ""),
    terminal_reason=golden["terminalReason"],
    loop_run_id=golden["loopRunID"],
    attempt_id=golden["attemptID"],
    run_evidence=run_evidence,
    usage=golden["usage"],  # <-- does not exist as a kwarg today; TypeError = RED
)
reread = json.loads(out_path.read_text())
assert reread["usage"] == golden["usage"]  # <-- currently would fail (key absent)
```

### F1: existing per-seat test table to extend (backend_test.go)
```go
// Source: internal/dispatch/podjob/backend_test.go:559-644 (existing helpers:
// terminatedPod(name, taskUID, msg, labels), testScheme(t))
// New RED test, following TestReadVerifierPanelOut_CarriesPerSeatUsage's shape:
func TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked(t *testing.T) {
	taskUID := "task-uid-panel-garbled"
	// A garbled/non-canonical gateDecision string (simulates corruption or a
	// pod-side bug bypassing classify_verdict).
	stub0, _ := json.Marshal(pkgdispatch.TerminationStub{GateDecision: "approved"}) // lowercase, non-canonical
	stub1, _ := json.Marshal(pkgdispatch.TerminationStub{GateDecision: "APPROVED"})

	reader := &PodStatusEnvelopeReader{Client: fake.NewClientBuilder().WithScheme(testScheme(t)).
		WithObjects(
			terminatedPod("verifier-seat-0", taskUID, string(stub0),
				map[string]string{"tideproject.k8s/role": "verifier", owner.LabelVerifySeat: "0"}),
			terminatedPod("verifier-seat-1", taskUID, string(stub1),
				map[string]string{"tideproject.k8s/role": "verifier", owner.LabelVerifySeat: "1"}),
		).Build()}

	got, err := reader.ReadVerifierPanelOut(context.Background(), "project-uid", taskUID, 2)
	if err != nil {
		t.Fatalf("ReadVerifierPanelOut() error = %v", err)
	}
	for _, d := range got {
		if d.Decision.Verdict == pkgdispatch.Verdict("approved") {
			t.Fatalf("seat verdict %q was NOT re-derived through ClassifyVerdict — "+
				"a non-canonical string must classify BLOCKED, never pass through raw", d.Decision.Verdict)
		}
	}
	// Fold through the real reduce path and assert it does NOT collapse to APPROVED:
	decisions := make([]pkgdispatch.GateDecision, len(got))
	for i, r := range got {
		decisions[i] = r.Decision
	}
	reduced := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyDominance, 0) // package controller
	if reduced.Verdict == pkgdispatch.VerdictApproved {
		t.Fatalf("dominance fold treated a non-canonical seat verdict as approved-equivalent")
	}
}
```
(`reduceGateDecisions` lives in `internal/controller`, a different package than `internal/dispatch/podjob` — the fold-level assertion belongs in `internal/controller/verify_panel_test.go` instead, feeding it a manually-constructed `[]GateDecision{{Verdict: "approved"}, ...}` directly, which is simpler and doesn't need the podjob fake client at all. Recommend splitting into two RED tests: one in `backend_test.go` proving `ReadVerifierPanelOut` itself re-derives, one in `verify_panel_test.go` (if not already covered) proving the fold's `== VerdictBlocked`/`== VerdictRepairable` checks correctly reject a hypothetical non-canonical value — though `reduceGateDecisions` only ever receives ClassifyVerdict-clean input once F1 is fixed, so this second test is defense-in-depth documentation, not strictly required.)

### F2: the release pattern to reuse (already exists, just not called from the cull path)
```go
// Source: internal/controller/tidepool_rails.go:515-543 (EXISTING functions —
// refundSeed needs to call these for culled tidepool siblings, not reimplement them)
func releaseFilterVerifierReservations(reservations *budget.ReservationStore, siblings []tideprojectv1alpha3.Task) {
	for i := range siblings {
		reservations.Release(filterVerifierReservationKey(string(siblings[i].UID)))
	}
}
func releaseTournamentVerifierReservations(reservations *budget.ReservationStore, siblings []tideprojectv1alpha3.Task, k int) {
	for i := range siblings {
		uid := string(siblings[i].UID)
		for seat := range k {
			reservations.Release(filterVerifierReservationKey(uid) + "-seat" + strconv.Itoa(seat))
		}
	}
}
```

### F2: the missing Culled case (exact fix location)
```go
// Source: internal/controller/tidepool.go:124-143 — computeTidepoolReadiness
// CURRENT (missing Culled):
for i := range siblings {
    switch siblings[i].Status.Phase {
    case tideprojectv1alpha3.LevelPhaseSucceeded:
        terminal++
        succeeded++
    case tideprojectv1alpha3.LevelPhaseFailed:
        terminal++
    }
}
// FIX: add a LevelPhaseCulled case that increments `terminal` (never `succeeded`
// — a culled sibling never counts toward minSuccess) — mirrors LevelPhaseFailed's
// shape exactly.
```

### F3: the exact fix location
```go
// Source: api/v1alpha3/project_types.go:207-211
type SubagentConfig struct {
	// Image is the default subagent image reference for all levels.
	// Example: "ghcr.io/jsquirrelz/tide-claude-subagent:v0.1.0".   // <-- STALE, image removed Phase 63
	// +optional
	Image string `json:"image,omitempty"`
```
Replace the example with the current image (`ghcr.io/jsquirrelz/tide-langgraph-verifier`), then run `make manifests` (confirmed target exists: `Makefile:63`) to regenerate `config/crd/bases/tideproject.k8s_projects.yaml:501` and `charts/tide-crds/templates/project-crd.yaml:503` — both currently carry the identical stale string. Note: three test-fixture files (`internal/reporter/materialize_test.go`, `internal/controller/winner_carry_mixed_fleet_test.go`, `internal/systemloop/evaluator_prompt_test.go`, `pkg/dispatch/vendor_capabilities_test.go`) and several `examples/projects/dogfood/*.yaml` also reference the string — these are NOT shipped CRD artifacts and are outside F3's stated scope ("baked into BOTH shipped CRD YAMLs"); leave them unless the plan explicitly wants adjacent cleanup.

## Runtime State Inventory

Not applicable — this phase is a defect-fix/cleanup phase touching only source code, generated manifests, and tests. No rename/refactor/migration of stored data, service config, OS-registered state, secrets, or build artifacts is involved. Confirmed by re-reading the phase description: all four items are logic/doc-comment fixes, not renames.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | D-1's cost computation should live in the Python image (via a ported/mirrored price table), not be recomputed Go-side after ingestion | Architectural Responsibility Map, Open Question 1 | If wrong, the plan builds a Python pricing port that then gets bypassed/overridden by a later Go-side recompute, wasting the work — or worse, two disagreeing cost numbers ship simultaneously. This is flagged as an explicit Open Question for the plan/discuss-phase to resolve, not asserted as locked. |
| A2 | `get_usage_metadata_callback`/`UsageMetadataCallbackHandler` (LangChain's aggregation mechanism) is the right primitive rather than manually summing `result["messages"]` | Pattern 1 | Low risk — both are Context7-verified as available at the pinned `langchain-core==1.4.9`; this is an implementation-detail choice the plan/executor can make either way without re-researching. |
| A3 | F2's fix scope is limited to (1) `computeTidepoolReadiness` + (2) `refundSeed`'s derived-key release, and does NOT require redesigning `SubtreeCommittedCents`'s general accounting | Pitfall 3, Open Question 2 | If the plan or a reviewer decides the broader `SubtreeCommittedCents` gap must close too, the phase scope and risk profile grow significantly (touches `DescendantTaskUIDs`, `SubtreeSettledCents`, `SubtreeReservedFromJobs` — three additional functions). Flagged explicitly so this isn't silently discovered mid-execution. |

## Open Questions (RESOLVED)

> All three were resolved by locked decisions in the phase plan set (planning round 1, 2026-08-13). Each question keeps its original research below, with the resolution and the plan that locked it recorded inline. Nothing here is still open.

1. **Where should D-1's `EstimatedCostCents` be computed — Python (ported price table) or Go (post-ingestion recompute)?**
   - What we know: The wire contract (`envelope_out_golden.json`) already expects a non-zero `estimatedCostCents` value written directly by the envelope producer (the pattern every other `write_envelope_out` field follows: caller assembles a value, the function passes it through verbatim, no computation inside the writer). `internal/pricing/pricing.go` is deliberately Go-stdlib-only and cannot be imported by the Python image. There is no existing Python-side pricing precedent. ~15 Go call sites already read `out.Usage.EstimatedCostCents` directly with no shared funnel point where a Go-side recompute could be inserted without touching all of them individually (or wrapping the `EnvelopeReader` interface, a larger change).
   - What's unclear: Whether the project prefers (a) hand-porting the price table into a new `verifier/pricing.py`, mirroring the established "Go source is the frozen contract, Python independently re-implements" pattern `envelope.py` already uses for wire shapes — simplest, most precedented, but a second hand-maintained table; or (b) a build-time-generated JSON data file emitted from `internal/pricing` (extending the existing "Go-emitted golden fixture" convention from `pkg/dispatch/testdata/` to a pricing table) — avoids hand-transcription drift but introduces new tooling with no existing precedent; or (c) leaving `estimatedCostCents` as 0 from Python and adding a NEW Go-side funnel point (e.g., a wrapping `EnvelopeReader` decorator that recomputes cost once, immediately after every `ReadOut`/`ReadVerifierOut`/`ReadVerifierPanelOut` call, before the ~15 consumers ever see it) — keeps ONE price table but is architecturally the largest change of the three options.
   - Recommendation: (a) — hand-port a minimal `verifier/pricing.py` mirroring `internal/pricing/pricing.go`'s tables and `Cost()`/`CacheSavings()` formula, with an explicit "ported from internal/pricing/pricing.go, keep values in sync — see hack/check-pricing-drift*.sh precedent for the accepted drift-monitoring posture" doc comment, plus raw token counts always populated regardless (so a future Go-side override remains possible without re-plumbing). This is the lowest-risk, most-precedented option and unblocks D-1 without a larger architecture change; if the project wants option (b) or (c) instead, that should be a discuss-phase decision, not an implementation-time surprise.
   - **RESOLVED (plan 64-04, locked decision DEC-1):** option (a) — cost is computed IN THE POD from a price table hand-ported into `verifier/pricing.py`, pinned in both directions by a NEW Go-emitted golden that `go test` and pytest both read (extending the one-golden convention from `pkg/dispatch/testdata/`). Options (b) and (c) were explicitly rejected in 64-04's objective: (b) requires shipping a Go testdata path into the image and gives the entrypoint a new missing-file failure mode; (c) needs an EnvelopeReader decorator across three read methods, the largest change of the three. Decisive additional finding recorded at plan time: in-pod cost was the ORIGINAL design — `TIDE_PRICING_OVERRIDES_JSON` is already stamped on the dispatch pod (`internal/dispatch/podjob/jobspec.go:667`) and has been silently ignored since the CLI runtime was removed; 64-04 Task 3 makes that shipped operator knob work again.

2. **Does F2's fix need to make `SubtreeCommittedCents` derived-key-aware, or is releasing the derived keys on cull sufficient?**
   - What we know: The audit's third F2 sub-finding is a real, confirmed gap (`TotalReservedFor`'s exact-match lookup against bare UIDs cannot see `<uid>-filter`/`<uid>-filter-seat<i>` keys), but it is NOT specific to the cull path — it exists any time a tidepool round has outstanding derived reservations, cull or not. The project-wide `TotalReserved()` (used by the global cap check) is NOT affected (it sums the whole map unconditionally) — only the SUBTREE-scoped check (`SubtreeCommittedCents`, used by OVR-03's per-node budget envelopes and by `buildCullRefundPlan`'s own "measure committed before releasing" step) is blind to derived keys.
   - What's unclear: Whether closing this fully (teaching subtree accounting to expand each descendant UID into its possible derived-key variants) is in scope for a tech-debt phase, or whether the audit intends only "stop the cull-path strand" (items 1 and 2 of F2) with item 3 noted but not structurally closed.
   - Recommendation: Scope to items 1+2 (readiness + release) as the phase's committed fix, and fix item 3 (`SubtreeCommittedCents` blind spot) ONLY as it specifically affects `buildCullRefundPlan`'s committed-measurement correctness (i.e., have the cull-refund path itself account for the sibling's derived keys when computing what it releases and what it measures as already-committed, without redesigning the general-purpose `SubtreeCommittedCents`/`DescendantTaskUIDs` traversal). If the plan-checker or reviewer judges this insufficient, escalate to a follow-up phase rather than expanding this one's blast radius — matches Pitfall 3's guidance.
   - **RESOLVED (plan 64-03, scope decision locked in its objective; assumption A3 confirmed):** scope to the cull path. `internal/budget` gains `ReleaseDerived` + `TotalReservedForIncludingDerived` (Task 1) and a cull-path-only `SubtreeCommittedCentsIncludingDerived` variant (Task 2); `buildCullRefundPlan` switches to the variant and `refundSeed` sweeps derived keys (Task 3). The general-purpose `SubtreeCommittedCents` / `DescendantTaskUIDs` traversal KEEPS its exact-match semantics, so OVR-03 per-node envelopes, `tide describe-budget`, and the dashboard see no headroom change; the deferral is recorded in the code doc-comments and will be restated in 64-03's SUMMARY. The no-cap-bypass safety property is locked by an explicit test asserting `TotalReserved()` still counts a derived key (threat T-64-12).
   - **Scope correction during plan-check (revision round 1):** the checker traced a THIRD Culled-blind site the original F2 split missed — `ensureTidepoolGroupReservation` (`tidepool_rails.go:433,437,444`) re-adds a culled sibling's bare AND derived keys on every co-sibling admission reconcile, live-reversing this plan's release. Closed by plan 64-02 Task 3 (threat T-64-29), not by widening 64-03's scope.

3. **Iterations count for `Usage.Iterations` — count agent-loop rounds or LLM invocations?**
   - What we know: `Usage.Iterations` is documented as "the actual number of agent loop iterations completed" (`pkg/dispatch/envelope.go:634`). `agent.py`'s `RECURSION_LIMIT` comment states "each tool round costs 2 graph steps" — so "iterations" could mean graph steps, tool-calling rounds, or raw LLM invocation count (which for a tool-using loop equals rounds, since each round is exactly one model call).
   - What's unclear: No existing Python-side code computes this today (confirmed: `grep -rn "Iterations\|iteration" cmd/tide-langgraph-verifier/verifier/*.py` finds no computation, only a prose reference in `executor_prompt.py`).
   - Recommendation: Count LLM invocations (equivalently, `len(cb.usage_metadata)`-summed-invocation-count, or the number of `AIMessage`s in `result["messages"]`) — this is the natural unit `get_usage_metadata_callback` already tracks per-call, requires no additional instrumentation, and is consistent with what "iterations" meant for the removed CLI subagent (each stream-json turn was one iteration). Low-stakes field (informational only, not used in any cap/gate logic found in this research) — the plan can finalize this without further research.
   - **RESOLVED (plan 64-05, locked decision DEC-3):** count LLM invocations — the number of `AIMessage` instances in the returned message list. This matches what "iterations" meant for the removed CLI runtime (one stream turn per iteration) and needs no extra instrumentation. Confirmed informational: no cap or gate reads the field.

## Environment Availability

Skip — this phase has no new external tool/service dependencies. Existing dependencies (Go 1.26, kind, Python 3.x + the pinned langgraph-verifier venv) are already required by the existing `make test`/`make test-int`/`make test-langgraph-verifier` targets and confirmed present (these targets already run in this repo's CI and local dev per `CLAUDE.md`'s pre-push hook note).

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework (Go) | Go stdlib `testing` + Ginkgo v2.28/Gomega (envtest/kind layers) |
| Framework (Python) | pytest, via `cmd/tide-langgraph-verifier`'s pinned venv |
| Config file | `Makefile` (targets: `test`, `test-int`, `test-langgraph-verifier`) |
| Quick run command (Go, unit) | `go test ./internal/dispatch/podjob/... ./internal/controller/... -run <TestName> -v` |
| Quick run command (Python) | `cd cmd/tide-langgraph-verifier && .venv/bin/pytest verifier/tests/test_envelope.py -k usage -v` (after `make test-langgraph-verifier` has created `.venv` once) |
| Full suite command (Go) | `make test` (unit/envtest tier) then `make test-int` (kind Layer B) |
| Full suite command (Python) | `make test-langgraph-verifier` |

### Phase Requirement → Test Map

No REQUIREMENTS.md IDs map to this phase (tech-debt phase; per the orchestrator's phase scope, "none mapped" — the four audit item IDs D-1/F1/F2/F3 ARE the scope contract, tracked in the item table below instead of a REQ-ID table).

| Item | Behavior | Test Type | Automated Command | File Exists? |
|------|----------|-----------|-------------------|-------------|
| D-1 | `write_envelope_out`/`write_termination_stub` accept and round-trip a `usage` dict matching the golden fixture | unit (pytest) | `cd cmd/tide-langgraph-verifier && .venv/bin/pytest verifier/tests/test_envelope.py::test_envelope_out_golden_fixture_parity -v` | ✅ (extend existing test) |
| D-1 | `run_agent`/the agent loop aggregates real `usage_metadata` across multiple tool-calling rounds | unit (pytest) | `cd cmd/tide-langgraph-verifier && .venv/bin/pytest verifier/tests/test_agent.py -k usage -v` | ❌ Wave 0 (new test, extend `test_agent.py`, reuse `FakeToolCallingModel`/`AIMessage(usage_metadata=...)`) |
| F1 | `ReadVerifierPanelOut` re-derives each seat's verdict through `ClassifyVerdict`, never trusts the raw wire string | unit (Go) | `go test ./internal/dispatch/podjob/... -run TestReadVerifierPanelOut -v` | ❌ Wave 0 (new test in existing `backend_test.go`) |
| F1 | A non-canonical seat verdict does not fold to APPROVED-equivalent under dominance/quorum | unit (Go) | `go test ./internal/controller/... -run TestReduceGateDecisions -v` | ❌ Wave 0 (new test in existing `verify_panel_test.go`, if one doesn't already assert this — confirm at plan time) |
| F2 | `computeTidepoolReadiness` treats `Culled` as terminal, never counts it toward `succeeded` | unit (Go) | `go test ./internal/controller/... -run TestComputeTidepoolReadiness -v` | ❌ Wave 0 (new test in existing `tidepool_test.go`) |
| F2 | `refundSeed`/`cullRefund` releases derived filter/tournament reservation keys for culled tidepool siblings | unit (Go) | `go test ./internal/controller/... -run TestCullRefund -v` | ❌ Wave 0 (new test in existing `cull_refund_test.go` — first test in the repo to intersect cull with tidepool) |
| F3 | `make manifests` regenerates both shipped CRD YAMLs with the corrected example, no other diff | manual/automated diff check | `make manifests && git diff --stat config/crd/bases/tideproject.k8s_projects.yaml charts/tide-crds/templates/project-crd.yaml` | N/A (generation + diff check, not a pytest/go-test target) |

### Sampling Rate
- **Per task commit:** the relevant quick-run command from the table above (Go `-run <TestName>` or pytest `-k <keyword>`).
- **Per wave merge:** `make test-langgraph-verifier` (Python) + `make test` (Go unit/envtest).
- **Phase gate:** `make test-int` full suite green (Layer A envtest + Layer B kind) before `/gsd:verify-work` — per CLAUDE.md's `MAKE_EXIT` + `^--- FAIL|^FAIL\s` discipline (Ginkgo "SUCCESS!" alone is not sufficient; the package also bundles plain go-tests).

### Wave 0 Gaps
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` — new test(s) asserting multi-round usage aggregation (D-1)
- [ ] `internal/dispatch/podjob/backend_test.go` — new test asserting `ReadVerifierPanelOut` re-derives via `ClassifyVerdict` (F1)
- [ ] `internal/controller/verify_panel_test.go` — confirm at plan time whether a non-canonical-input fold test already exists; add if not (F1, defense-in-depth)
- [ ] `internal/controller/tidepool_test.go` — new test asserting `Culled` counts as terminal in `computeTidepoolReadiness` (F2)
- [ ] `internal/controller/cull_refund_test.go` — new test(s) intersecting cull with a tidepool group's derived reservation keys (F2) — this is a genuinely new test shape (no existing fixture builds a tidepool group AND drives it through the cull cascade in the same test); the plan should budget real design time for this fixture, not assume it's a copy-paste of an existing test.
- [ ] No framework install needed — all four test suites already exist and run via `make test`/`make test-int`/`make test-langgraph-verifier`.

## Security Domain

`security_enforcement` is absent from `.planning/config.json` — treated as enabled per protocol.

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | No | Phase touches no auth surface |
| V3 Session Management | No | N/A |
| V4 Access Control | No | N/A |
| V5 Input Validation | Yes | F1 IS an input-validation fix — untrusted wire strings (pod termination messages, which cross a namespace/trust boundary the manager cannot fully control) must pass through `ClassifyVerdict`'s allowlist-style enum validation before being used in any authorization-adjacent decision (a verify verdict gates whether a Task is allowed to proceed to `Succeeded`) |
| V6 Cryptography | No | N/A |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Verdict downgrade / spoofing via a corrupted or adversarial termination message (a crashed, buggy, or compromised verifier pod writes a non-canonical `gateDecision` string) | Tampering | `ClassifyVerdict`'s fail-closed allowlist (F1's fix) — this phase closes the ONE remaining call site (`ReadVerifierPanelOut`) that bypassed it. Already the standard control everywhere else in the codebase (`handleVerifierCompletion`, `collectFilterDecisions`, `plan_controller.go`) |
| Reservation/budget accounting drift enabling unbounded spend past a configured cap | Denial of Service (resource exhaustion, inverted — actually a *fail-safe-too-conservative* direction here, not an exploit) | F2's stranded reservations make the system MORE conservative (blocks legitimate future spend), not less safe from an attacker's perspective — confirmed via code reading: `TotalReserved()` (the project-wide cap check) sums the whole map including stranded derived keys, so a cull-induced strand cannot be used to authorize spend past the cap. The `SubtreeCommittedCents` blind spot (Open Question 2) is a correctness/consistency gap for per-node OVR-03 envelopes, not a cap-bypass — worth confirming this conclusion holds once the fix is implemented (add an explicit test asserting a stranded reservation still counts against the PROJECT-wide cap, to lock in this safety property) |

## Sources

### Primary (HIGH confidence)
- Direct codebase reading (all file:line references above), confirmed via `grep`/`Read` against the current `main` branch, 2026-08-13.
- Context7 `/websites/reference_langchain` — `UsageMetadata` class definition, `get_usage_metadata_callback` example, confirms provider-agnostic shape and `input_token_details`/`output_token_details` sub-keys.
- Context7 `/websites/langchain_oss_python_langchain` — `UsageMetadataCallbackHandler` example, `AIMessage.usage_metadata` access pattern, confirms both Anthropic and OpenAI models populate the same standard attribute via `init_chat_model`.
- `pkg/dispatch/testdata/envelope_out_golden.json` + `pkg/dispatch/testdata/README.md` — the existing, committed wire-contract fixture and its documented "one-golden" convention.
- `cmd/tide-langgraph-verifier/requirements.txt` — confirmed pinned versions (langchain 1.3.14, langchain-core 1.4.9, langchain-anthropic 1.4.8, langchain-openai 1.3.5, langgraph 1.2.9).

### Secondary (MEDIUM confidence)
- None — every claim in this research traces to either direct code reading or Context7-verified official documentation.

### Tertiary (LOW confidence)
- None.

## Metadata

**Confidence breakdown:**
- D-1 root cause and fix shape: HIGH — confirmed by reading `envelope.py`'s actual function signatures (no `usage` param exists) and cross-checking against the already-committed golden fixture that expects one.
- D-1 cost-computation-location decision: MEDIUM — the mechanism (LangChain `usage_metadata`) is HIGH confidence; WHERE to compute `estimatedCostCents` is a genuine open design decision (Open Question 1), not something research can unilaterally resolve without risking prescribing an architecture the project didn't ask for.
- F1 root cause and fix shape: HIGH — traced the full data flow from `ReadVerifierPanelOut` through `dominanceVerdict`/`quorumVerdict`/`worstVerdict` to `handleVerifierCompletion`'s downstream `ClassifyVerdict`, confirming the re-derivation gap is real and not masked by any downstream check.
- F2 root cause and fix shape: HIGH for the three confirmed sub-findings (all read directly in `tidepool.go`, `cull_refund.go`, `reservation.go`, `subtree.go`); MEDIUM for the exact scope boundary of a "sufficient" fix (Open Question 2 — the audit itself frames this as a WARNING with a self-healing property, not a BLOCKER).
- F3 root cause and fix shape: HIGH — trivial, fully confirmed, one-line + regeneration.

**Research date:** 2026-08-13
**Valid until:** 30 days (stable Go/Python codebase, no fast-moving external dependency in scope) — but re-verify LangChain pinned versions if `requirements.txt` changes before this phase executes, since `usage_metadata`'s exact shape is version-sensitive across LangChain's frequent minor releases.
