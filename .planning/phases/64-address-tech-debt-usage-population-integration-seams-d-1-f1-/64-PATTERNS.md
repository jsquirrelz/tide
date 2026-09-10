# Phase 64: Address Tech Debt (D-1, F1, F2, F3) - Pattern Map

**Mapped:** 2026-08-13
**Files analyzed:** 17 (6 D-1, 3 F1, 5 F2, 3 F3)
**Analogs found:** 15 / 17 (2 have no external analog — self-referential extension of the same file's own existing parameter/case pattern, noted below)

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|--------------------|------|-----------|-----------------|----------------|
| `cmd/tide-langgraph-verifier/verifier/envelope.py` | utility (wire-contract writer) | transform | itself — existing `run_evidence`/`child_crds` optional-kwarg pattern (same file) | exact (self-pattern) |
| `cmd/tide-langgraph-verifier/verifier/pricing.py` (NEW) | utility (cost table + formula) | transform | `internal/pricing/pricing.go` (Go source being ported) | role-match (cross-language port, precedented by `envelope.py`'s own doc comment) |
| `cmd/tide-langgraph-verifier/verifier/agent.py` | service (agent loop) | event-driven (per-round LLM invocation aggregation) | itself — existing `run_agent`/`compiled.invoke` wrapper | exact (self-pattern) |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` | controller (dispatch entrypoint) | request-response | itself — existing 7 `write_envelope_out`/`write_termination_stub` call sites | exact (self-pattern) |
| `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` | test | transform | `test_envelope_out_golden_fixture_parity` (same file, lines 605–656) | exact |
| `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` | test | event-driven | `test_run_agent_one_tool_call_then_final_answer` (same file, lines 57–74) | exact |
| `internal/dispatch/podjob/backend.go` (`ReadVerifierPanelOut`) | service (envelope reader/adapter) | transform (wire → typed verdict) | `internal/controller/task_controller.go` `collectFilterDecisions` (lines 4404-4434) | exact |
| `internal/dispatch/podjob/backend_test.go` | test | transform | `TestReadVerifierPanelOut_CarriesPerSeatUsage` (same file, lines 605-644) | exact |
| `internal/controller/verify_panel_test.go` | test | transform | `TestReduceGateDecisions_Dominance_AnyBlockedWins` (same file, line 47) | exact |
| `internal/controller/tidepool.go` (`computeTidepoolReadiness`) | controller (state resolver) | event-driven | itself — existing `LevelPhaseFailed` switch case (same function, tidepool.go:124-143) | exact (self-pattern) |
| `internal/controller/cull_refund.go` (`refundSeed`) | controller (reservation/refund) | event-driven | `internal/controller/tidepool_rails.go` `releaseFilterVerifierReservations`/`releaseTournamentVerifierReservations` (lines 515-543) | role-match |
| `internal/controller/cull_refund_test.go` | test | event-driven | `TestCullRefund_MeasureBeforeRelease` (same file, line 95) + `newCull*`/`newTidepoolReduceFixture` builders | role-match (new fixture shape combining two existing builder families) |
| `internal/controller/tidepool_test.go` | test | event-driven | `TestComputeTidepoolReadiness_FailedButTolerated_DispatchesReduce` (same file, line 86) | exact |
| `internal/budget/subtree.go` (POSSIBLE, scope-gated) | service (budget accounting) | transform | itself — existing `SubtreeCommittedCents` (subtree.go:212) | exact (self-pattern, scope-limited per Open Question 2) |
| `api/v1alpha3/project_types.go` | model (CRD type + doc comment) | — | itself — one-line doc-comment fix | trivial |
| `config/crd/bases/tideproject.k8s_projects.yaml` | config (generated manifest) | — | N/A — regenerated via `make manifests`, never hand-edited | generated |
| `charts/tide-crds/templates/project-crd.yaml` | config (generated manifest) | — | N/A — regenerated via `make manifests`, never hand-edited | generated |

## Pattern Assignments

### D-1: `cmd/tide-langgraph-verifier/verifier/envelope.py` (utility, transform)

**Analog:** the file's own existing optional-parameter discipline — every other structured field (`run_evidence`, `verdict`, `child_crds`, `git`, `artifacts`) follows the identical "typed kwarg, `omitempty`-mirrored join" shape.

**Existing pattern to mirror** (`write_envelope_out`, current signature — no `usage` kwarg exists today, confirmed):
```python
def write_envelope_out(
    path: str | os.PathLike[str],
    *,
    exit_code: int,
    result: str,
    reason: str = "",
    terminal_reason: str = "",
    loop_run_id: str = "",
    attempt_id: str = "",
    run_evidence: dict[str, Any] | None = None,
    verdict: dict[str, Any] | None = None,
    child_crds: list[dict[str, Any]] | None = None,
    git: dict[str, str] | None = None,
    artifacts: list[str] | None = None,
    reduce_winner: str = "",
    planning_artifact: str = "",
) -> None:
    ...
    out: dict[str, Any] = {
        "apiVersion": API_VERSION,
        "kind": KIND_OUT,
        "exitCode": exit_code,
        "result": result,
        "terminalReason": terminal_reason,
    }
    if run_evidence is not None:
        out["runEvidence"] = run_evidence
    if verdict is not None:
        out["verdict"] = verdict
    ...
```

**Fix shape:** add `usage: dict[str, Any] | None = None` as a new keyword-only parameter, joined `if usage is not None: out["usage"] = usage` — same optional-when-None discipline as `run_evidence`/`verdict`/`git`. Do the identical thing in `write_termination_stub` (that function's fields are joined *unconditionally* today — e.g. `gate_decision`, `findings_count` — so check whether `usage` should ride the stub at all; TerminationStub's Go struct already carries `Usage` per `ReadVerifierPanelOut`'s own doc comment "Usage shares the 'usage' JSON key across both shapes" — mirror that unconditional-join shape if extending the stub too).

**Target shape — the golden fixture's already-pinned keys** (`pkg/dispatch/testdata/envelope_out_golden.json`, verbatim):
```json
"usage": {
  "inputTokens": 154000,
  "outputTokens": 8200,
  "estimatedCostCents": 42,
  "iterations": 50,
  "cacheReadTokens": 12000,
  "cacheCreationTokens": 4000
}
```
`CacheSavingsCents`/`PricingFallbackModel` are absent from the golden (both `omitempty` zero-value on the Go side, `pkg/dispatch/envelope.go:622,631`) — omit them from the Python dict when zero/empty too, matching the writer's existing omit-when-absent discipline.

---

### D-1: `cmd/tide-langgraph-verifier/verifier/pricing.py` (NEW, utility, transform)

**Analog:** `internal/pricing/pricing.go` (the Go source being hand-ported) — same "Go tags are the frozen contract, Python independently re-implements" pattern `envelope.py`'s own header doc comment already establishes for the wire shapes.

**Go source signatures to port** (`internal/pricing/pricing.go:347,374`):
```go
// Division by 1_000_000 converts from "cents per million" to actual cents;
// the numerator is computed first to preserve precision, then ceiling
// division rounds any sub-cent fraction up to 1 cent (ceil(n/d) = (n + d - 1) / d).
func Cost(table map[string]ModelPrice, vendor, model string, inputTokens, outputTokens, cacheReadTokens, cacheCreationTokens int64) (cents int64, ok bool) {
	price, ok := Lookup(table, vendor, model)
	numerator := inputTokens*price.InputCentsPerMTok +
		outputTokens*price.OutputCentsPerMTok +
		cacheReadTokens*price.CacheReadCentsPerMTok +
		cacheCreationTokens*price.CacheWriteCentsPerMTok
	if numerator == 0 {
		return 0, ok
	}
	const million = int64(1_000_000)
	return (numerator + million - 1) / million, ok
}

// CacheSavings: savings = cacheReadTokens x (inputRate - cacheReadRate) / 1_000_000. Truncation, not ceiling.
func CacheSavings(table map[string]ModelPrice, vendor, model string, cacheReadTokens int64) int64 {
	if cacheReadTokens == 0 {
		return 0
	}
	price, _ := Lookup(table, vendor, model)
	savings := cacheReadTokens * (price.InputCentsPerMTok - price.CacheReadCentsPerMTok)
	const million = int64(1_000_000)
	return savings / million
}
```
Package doc header (`internal/pricing/pricing.go:17-70`) contains the FULL per-model cents/MTok tables (Anthropic + OpenAI rows) with sourcing comments — transcribe those rows verbatim into `pricing.py`'s own tables, and reproduce the "conservative tier on unmatched model" fallback documented at the same header (`Lookup`/`ConservativeTier`, lines 291-346 for exact-ID-then-YYYYMMDD-strip lookup order).

**Fix shape:** a minimal `verifier/pricing.py` with the same table shape + a `cost()`/`cache_savings()` pair matching `Cost()`/`CacheSavings()`'s exact ceiling/truncation-division formulas, doc-commented "ported from internal/pricing/pricing.go, keep values in sync" (per the research's Open Question 1 recommendation, option (a)).

---

### D-1: `cmd/tide-langgraph-verifier/verifier/agent.py` (service, event-driven aggregation)

**Analog:** itself — the existing `run_agent`/`compiled.invoke` wrapper is the one seam every role's LLM invocation already passes through.

**Existing pattern to extend** (`agent.py:263-286`, current — usage is discarded today):
```python
compiled = build_agent_for_role(model, role, system_prompt=resolved_system_prompt)
try:
    result = compiled.invoke(
        {"messages": [{"role": "user", "content": prompt}]},
        config={"recursion_limit": RECURSION_LIMIT},
    )
except GraphRecursionError as exc:
    ...
_, response_format = ROLE_REGISTRY[role]
if response_format is not None:
    expected_type = response_format.schema
    structured = result.get("structured_response")
    if isinstance(structured, expected_type):
        return structured.model_dump_json(by_alias=True)
content = result["messages"][-1].content
return content if isinstance(content, str) else str(content)
```

**Fix shape (per RESEARCH.md Pattern 1, Context7-verified):** wrap the `compiled.invoke(...)` call in `get_usage_metadata_callback()`, sum `cb.usage_metadata.values()` (single-model dispatch means exactly one key), and thread the aggregated dict back to the caller alongside the existing return value — never take only the LAST `AIMessage`'s `usage_metadata` (RESEARCH Anti-Pattern, under-counts every multi-round dispatch).
```python
# Source: RESEARCH.md Pattern 1, Context7 /websites/reference_langchain
from langchain_core.callbacks import get_usage_metadata_callback

with get_usage_metadata_callback() as cb:
    result = compiled.invoke(...)
# cb.usage_metadata: {'<model-name>': {'input_tokens': ..., 'output_tokens': ...,
#   'total_tokens': ..., 'input_token_details': {'cache_read': ..., 'cache_creation': ...},
#   'output_token_details': {...}}}
```

---

### D-1: `cmd/tide-langgraph-verifier/verifier/__main__.py` (controller/entrypoint, request-response)

**Analog:** itself — the existing 7 `write_envelope_out`/`write_termination_stub` call sites, all within `main()`/`_handle_*` helpers.

**Existing call-site pattern** (`__main__.py:513-524`, one of 7 — planner branch, shows the exact shape every call site follows):
```python
envelope.write_children_dir(_children_dir_for(in_path), children=children)
envelope.write_envelope_out(
    _out_path_for(in_path),
    exit_code=0,
    result=_one_line(result_text),
    terminal_reason="completed",
    child_crds=children,
    planning_artifact=emission.planning_markdown,
)
envelope.write_termination_stub(
    stub_path,
    exit_code=0,
    terminal_reason="completed",
    child_count=envelope.expanded_child_count(children),
)
```
All 7 call sites are at `__main__.py:217,221,301,309,348,352,471,480,513,520,1063,1069,1093,1097` (grepped, confirmed) — thread the new `usage=` kwarg through every one once `agent.run_agent` returns the aggregated usage alongside its result text.

---

### D-1: `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` (test)

**Analog:** `test_envelope_out_golden_fixture_parity` (same file, lines 605-656) — RED-first extension point, already identified in RESEARCH.md.

**Existing test to extend, exact current body:**
```python
def test_envelope_out_golden_fixture_parity(tmp_path: Path) -> None:
    golden = json.loads(ENVELOPE_OUT_GOLDEN_FIXTURE.read_bytes())
    ...
    out_path = tmp_path / "out.json"
    envelope.write_envelope_out(
        out_path,
        exit_code=golden["exitCode"],
        result=golden["result"],
        reason=golden.get("reason", ""),
        terminal_reason=golden["terminalReason"],
        loop_run_id=golden["loopRunID"],
        attempt_id=golden["attemptID"],
        run_evidence=run_evidence,
    )
    reread = json.loads(out_path.read_text())
    assert reread["terminalReason"] == golden["terminalReason"]
    assert reread["loopRunID"] == golden["loopRunID"]
    assert reread["attemptID"] == golden["attemptID"]
    assert reread["runEvidence"] == golden["runEvidence"]
```
**RED-first addition** (exact text from RESEARCH.md's Code Examples section — add `usage=golden["usage"]` to the call and `assert reread["usage"] == golden["usage"]` after): the kwarg does not exist today, so this is `TypeError` until D-1's `envelope.py` fix lands — genuine RED-first sequencing.

---

### D-1: `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` (test)

**Analog:** `test_run_agent_one_tool_call_then_final_answer` (same file, lines 57-74) — the existing shape for driving `run_agent` through a fake multi-round tool-calling loop.

**Existing pattern:**
```python
class FakeToolCallingModel(GenericFakeChatModel):
    def bind_tools(self, tools, *, tool_choice=None, **kwargs):  # noqa: ARG002
        return self

def _fake_model(messages: list) -> FakeToolCallingModel:
    return FakeToolCallingModel(messages=iter(messages))

def test_run_agent_one_tool_call_then_final_answer(monkeypatch, fixture_worktree: Path) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[{"name": "run_gate_command", "args": {}, "id": "call-1"}],
            ),
            AIMessage(content="gate passed"),
        ]
    )
    result_text = agent.run_agent(model, "run the gate command")
    assert result_text == "gate passed"
```
**Fix shape:** new test(s) constructing `AIMessage(..., usage_metadata={"input_tokens": N, "output_tokens": M, "total_tokens": N+M})` on 2+ fake messages (mirroring the existing 2-message tool-call-then-answer shape above) and asserting the returned/threaded usage sums across BOTH messages, not just the last. `GenericFakeChatModel`'s interaction with `get_usage_metadata_callback` should be verified empirically (Assumption A2 in RESEARCH.md flags this as low-risk but implementation-detail-dependent) — if the fake model doesn't naturally populate `cb.usage_metadata`, fall back to manually summing `result["messages"]`'s `AIMessage.usage_metadata` fields instead, per RESEARCH.md Pattern 1's alternative mechanism.

---

### F1: `internal/dispatch/podjob/backend.go` — `ReadVerifierPanelOut` (service, transform)

**Analog:** `internal/controller/task_controller.go` `collectFilterDecisions` (lines 4404-4434) — EXACT match, cited directly in RESEARCH.md as the pattern this function must adopt. Different package (`internal/controller` vs `internal/dispatch/podjob`), same fail-closed re-derivation shape.

**Pattern to copy** (`task_controller.go:4420-4429`):
```go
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

**Current code to fix** (`backend.go`, inside the per-seat loop of `ReadVerifierPanelOut`):
```go
if out.Verdict == nil {
    var stub pkgdispatch.TerminationStub
    if err := json.Unmarshal([]byte(entry.msg), &stub); err == nil && stub.GateDecision != "" {
        out.Verdict = &pkgdispatch.GateDecision{
            Verdict: pkgdispatch.Verdict(stub.GateDecision),  // <-- RAW CAST, no validation
            Summary: fmt.Sprintf("verdict relayed via termination stub (%d findings, %d high-severity; full GateDecision on the namespace-local PVC)",
                stub.FindingsCount, stub.HighSeverityCount),
        }
    }
}
if out.Verdict == nil {
    out.Verdict = &pkgdispatch.GateDecision{
        Verdict: pkgdispatch.VerdictBlocked,
        Summary: fmt.Sprintf("verify-panel seat %q carried no readable verdict (fail-closed BLOCKED)", seat),
    }
}
results = append(results, PanelSeatResult{Decision: *out.Verdict, Usage: out.Usage})
```
**Fix shape (per RESEARCH.md Pitfall 2):** insert the `json.Marshal` + `pkgdispatch.ClassifyVerdict` re-derivation ONCE, after BOTH branches above have resolved `out.Verdict` (i.e. right before `results = append(...)`), operating on whatever `out.Verdict` resolved to — never inside either branch individually, and never only in the K==1 fallback.

**Fail-closed classifier being adopted** — confirm signature before use:
```bash
grep -n "func ClassifyVerdict" pkg/dispatch/*.go
```

---

### F1: `internal/dispatch/podjob/backend_test.go` (test)

**Analog:** `TestReadVerifierPanelOut_CarriesPerSeatUsage` and `TestReadVerifierPanelOut_AllKSeatsPresent_ReturnsKDecisions` (same file, lines ~558-644) — existing per-seat test table using `terminatedPod(name, taskUID, msg, labels)` + `testScheme(t)` helpers.

**Fixture pattern to extend:**
```go
func TestReadVerifierPanelOut_CarriesPerSeatUsage(t *testing.T) {
	taskUID := "task-uid-panel-usage"
	stub0, err := json.Marshal(pkgdispatch.TerminationStub{GateDecision: "APPROVED", Usage: pkgdispatch.Usage{InputTokens: 100, EstimatedCostCents: 3}})
	...
	reader := &PodStatusEnvelopeReader{
		Client: fake.NewClientBuilder().
			WithScheme(testScheme(t)).
			WithObjects(
				terminatedPod("verifier-seat-0", taskUID, string(stub0),
					map[string]string{"tideproject.k8s/role": "verifier", owner.LabelVerifySeat: "0"}),
				...
			).
			Build(),
	}
	got, err := reader.ReadVerifierPanelOut(context.Background(), "project-uid", taskUID, 2)
	...
}
```
**New RED test shape (from RESEARCH.md Code Examples, exact text to reuse):** `TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked` — build 2 seat pods with `TerminationStub{GateDecision: "approved"}` (lowercase, non-canonical) and `"APPROVED"`, assert every returned `Decision.Verdict != pkgdispatch.Verdict("approved")` (i.e., re-derived, never raw-passed).

---

### F1: `internal/controller/verify_panel_test.go` (test, defense-in-depth)

**Analog:** `TestReduceGateDecisions_Dominance_AnyBlockedWins` (same file, line 47) — existing table testing `reduceGateDecisions`/`dominanceVerdict` directly against manually-constructed `[]pkgdispatch.GateDecision`.

**Confirm before adding:** grep for an existing non-canonical-input fold test first (RESEARCH.md flags this file needs a plan-time check — "confirm at plan time whether a non-canonical-input fold test already exists"):
```bash
grep -n "non-canonical\|NonCanonical" internal/controller/verify_panel_test.go
```
If absent, add a test feeding `reduceGateDecisions` a `[]GateDecision{{Verdict: "approved"}, ...}` (lowercase, simulating what F1's backend.go fix should now prevent from ever reaching this function) and assert the fold does NOT collapse to `VerdictApproved` — this is documentation/defense-in-depth per RESEARCH.md, not strictly required once F1's `backend.go` fix is in place (since `reduceGateDecisions` only ever receives `ClassifyVerdict`-clean input post-fix).

---

### F2: `internal/controller/tidepool.go` — `computeTidepoolReadiness` (controller, event-driven)

**Analog:** itself — the existing `LevelPhaseFailed` case in the SAME switch statement is the exact shape to mirror for `LevelPhaseCulled`.

**Current code (`tidepool.go:124-143`, exact — missing `Culled`):**
```go
func (r *TaskReconciler) computeTidepoolReadiness(siblings []tideprojectv1alpha3.Task, minSuccess int) (ready, groupFailed bool) {
	if len(siblings) == 0 {
		return false, false
	}
	terminal, succeeded := 0, 0
	for i := range siblings {
		switch siblings[i].Status.Phase {
		case tideprojectv1alpha3.LevelPhaseSucceeded:
			terminal++
			succeeded++
		case tideprojectv1alpha3.LevelPhaseFailed:
			terminal++
		}
	}
	if terminal < len(siblings) {
		return false, false // not all terminal yet — ordinary requeue
	}
	return succeeded >= minSuccess, succeeded < minSuccess
}
```
**Fix shape:** add `case tideprojectv1alpha3.LevelPhaseCulled: terminal++` — same `terminal++`-only shape as `LevelPhaseFailed` (never increments `succeeded` — a culled sibling never counts toward `minSuccess`, per RESEARCH.md's explicit instruction).

---

### F2: `internal/controller/cull_refund.go` — `refundSeed` (controller, event-driven)

**Analog:** `internal/controller/tidepool_rails.go` `releaseFilterVerifierReservations`/`releaseTournamentVerifierReservations` (lines 515-543) — the EXISTING derived-key release functions; `refundSeed` needs to CALL these for culled tidepool siblings, never reimplement the key-derivation formula.

**Current bare-UID-only release (`cull_refund.go:518-523`, exact):**
```go
// Release every culled Task's reservation — including when this seed
// carries no envelope at all (T-62-07-04). Idempotent: Release on a
// missing key is a no-op, so a resumed pass may safely repeat it.
for _, uid := range culledTaskUIDs {
    store.Release(uid)
}
```
**Existing derived-key release functions to call (`tidepool_rails.go:504-543`):**
```go
func filterVerifierReservationKey(siblingUID string) string {
	return siblingUID + filterVerifierEnvelopeSuffix
}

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
**Existing call-site convention** (how these are invoked elsewhere — `tidepool.go:1069,1075`, `tournament.go:191,253`, `task_controller.go:4467,4510`): always `releaseXReservations(r.Deps.Reservations, siblings, ...)` — a `*budget.ReservationStore` plus the live `[]tideprojectv1alpha3.Task` sibling slice (and `k` for the tournament variant). `refundSeed`'s current signature only carries `culledTaskUIDs []string` and `store *budget.ReservationStore` — the fix needs either (a) `refundSeed` fetching the culled siblings' Task objects to pass into the existing release functions, or (b) inlining the equivalent `filterVerifierReservationKey`/`+"-seat"+strconv.Itoa(seat)` derived-key release directly against `culledTaskUIDs` without a full Task fetch (cheaper, avoids widening `refundSeed`'s signature) — a plan-time implementation choice, not a pattern-mapping decision; either shape reuses the SAME key-derivation formula shown above, never a bespoke one (RESEARCH.md's "Don't Hand-Roll" table).

---

### F2: `internal/controller/cull_refund_test.go` (test)

**Analog:** `TestCullRefund_MeasureBeforeRelease` (same file, line 95) for the arithmetic-fixture shape, combined with `internal/controller/tidepool_test.go`'s `newTidepoolReduceFixture` (line 166) and `owner.LabelTidepoolGroup` sibling-labeling convention (tidepool_test.go:453) — this is a genuinely NEW test shape (no existing fixture combines a tidepool group with the cull cascade in one test, confirmed by RESEARCH.md and by grep).

**Existing cull-fixture builder family** (`cull_cascade_test.go:44-88`, referenced by this file's own header comment "reusing its newCull* fixture builders"):
```go
func newCullProject(name string) *tideprojectv1alpha3.Project { ... }
func newCullMilestone(name string) *tideprojectv1alpha3.Milestone { ... }
func newCullPhase(name, msRef string, dependsOn ...string) *tideprojectv1alpha3.Phase { ... }
func newCullPlan(name, phaseRef string, dependsOn ...string) *tideprojectv1alpha3.Plan { ... }
func newCullTask(name, planRef string, dependsOn ...string) *tideprojectv1alpha3.Task { ... }
func newCullFakeClient(t *testing.T, objs ...client.Object) client.Client { ... }
```

**Existing arithmetic test shape to mirror (`cull_refund_test.go:46-79`):**
```go
func TestCullRefund_ArithmeticAndAncestorCredit(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	...
	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()
	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	moved, err := cullRefund(store)(ctx, c, project, res)
	...
}
```
**Fix shape:** construct a tidepool group's N siblings labeled `owner.LabelTidepoolGroup: reduceName` (per `tidepool_test.go:453`'s convention), reserve derived filter/tournament keys on `store` for those siblings BEFORE culling one, drive `cullRefund` (or `refundSeed` directly) against a `cullCascadeResult` whose `CulledTaskUIDs` includes one sibling's UID, then assert: (1) the derived keys are released (`store.TotalReservedFor([]string{derivedKey}) == 0` or equivalent), (2) `computeTidepoolReadiness` no longer stalls on the group (needs `internal/controller/tidepool_test.go`'s own new `Culled`-as-terminal test, see below, to prove this half independently).

---

### F2: `internal/controller/tidepool_test.go` (test)

**Analog:** `TestComputeTidepoolReadiness_FailedButTolerated_DispatchesReduce` (same file, line 86) — the exact table-extension point for a new terminal-phase case.

**Existing pattern to extend:**
```go
func tidepoolSiblingPhase(phase string) tideprojectv1alpha3.Task {
	return tideprojectv1alpha3.Task{Status: tideprojectv1alpha3.TaskStatus{Phase: phase}}
}

func TestComputeTidepoolReadiness_FailedButTolerated_DispatchesReduce(t *testing.T) {
	r := &TaskReconciler{}
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseFailed),
	}
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	if !ready {
		t.Error("expected ready=true: 2 succeeded >= minSuccess=2, the Failed sibling is tolerated")
	}
	if groupFailed {
		t.Error("expected groupFailed=false")
	}
}
```
**New RED test shape:** `TestComputeTidepoolReadiness_Culled_CountsAsTerminal_NeverSucceeded` — same 3-sibling shape but swap the `LevelPhaseFailed` sibling for `LevelPhaseCulled` (use `tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseCulled)`), assert `ready=true` (2 succeeded meets minSuccess=2, culled sibling tolerated) — proving the fix stops the readiness stall the RESEARCH.md documents as the current infinite-10s-requeue bug. Add a second case with ONLY culled siblings below minSuccess to assert `groupFailed=true` without an infinite loop.

---

### F2: `internal/budget/subtree.go` (POSSIBLE MODIFY, scope-gated per Open Question 2)

**Analog:** itself — `SubtreeCommittedCents` (subtree.go:212), the function whose exact-match lookup is blind to derived keys.

**Current signature (do not redesign — RESEARCH.md Pitfall 3 explicitly warns against expanding this):**
```go
func SubtreeCommittedCents(ctx context.Context, c client.Client, store *ReservationStore, ns, kind, name string) (settled, reserved int64, err error) { ... }
```
**Scope guardrail (per RESEARCH.md's explicit recommendation, Open Question 2):** fix ONLY as it affects `buildCullRefundPlan`'s own "measure committed before releasing" call site (`cull_refund.go:582`, `settled, reserved, err := budget.SubtreeCommittedCents(...)`) — have the cull-refund path account for a culled sibling's derived keys when computing what it measures as already-committed, WITHOUT redesigning `SubtreeCommittedCents`/`DescendantTaskUIDs`'s general-purpose traversal (that is a separate, larger decision — escalate rather than expand this phase's blast radius if judged insufficient).

---

### F3: `api/v1alpha3/project_types.go` (model, one-line doc-comment fix)

**Current (stale, `project_types.go:207-211`):**
```go
type SubagentConfig struct {
	// Image is the default subagent image reference for all levels.
	// Example: "ghcr.io/jsquirrelz/tide-claude-subagent:v0.1.0".   // <-- STALE, image removed Phase 63
	// +optional
	Image string `json:"image,omitempty"`
```
**Fix:** replace the example with `ghcr.io/jsquirrelz/tide-langgraph-verifier` (the current image, per RESEARCH.md's Phase 63 CLI-removal context), then run `make manifests` (target confirmed at `Makefile:63`) to regenerate BOTH shipped CRD YAMLs (`config/crd/bases/tideproject.k8s_projects.yaml:501`, `charts/tide-crds/templates/project-crd.yaml:503`) — never hand-edit the generated files. Four test-fixture files and `examples/projects/dogfood/*.yaml` also carry the stale string but are explicitly OUT of F3's scope (not shipped CRD artifacts) per RESEARCH.md — leave them.

## Shared Patterns

### Fail-closed verdict re-derivation (F1)
**Source:** `internal/controller/task_controller.go:4420-4429` (`collectFilterDecisions`)
**Apply to:** `internal/dispatch/podjob/backend.go`'s `ReadVerifierPanelOut` — the ONE remaining call site in the codebase that raw-casts a wire `gateDecision` string instead of re-deriving through `pkgdispatch.ClassifyVerdict`. This is the SAME pattern `handleVerifierCompletion` and `plan_controller.go` already use; F1 closes the last gap, it does not introduce a new mechanism.
```go
raw, mErr := json.Marshal(out.Verdict)
if mErr != nil {
    // fail-closed BLOCKED
}
gd := *out.Verdict
gd.Verdict = pkgdispatch.ClassifyVerdict(raw)
```

### Terminal-phase switch extension (F2, readiness half)
**Source:** `internal/controller/tidepool.go:124-143` (`computeTidepoolReadiness`'s own existing `LevelPhaseFailed` case)
**Apply to:** the same function, adding `LevelPhaseCulled` as a THIRD terminal phase that counts toward `terminal` but never `succeeded` — mirrors `LevelPhaseFailed`'s exact shape, not a new mechanism.

### Derived reservation-key release (F2, refund half)
**Source:** `internal/controller/tidepool_rails.go:504-543` (`filterVerifierReservationKey`, `releaseFilterVerifierReservations`, `releaseTournamentVerifierReservations`)
**Apply to:** `internal/controller/cull_refund.go`'s `refundSeed` — call the EXISTING release functions (or reuse their exact key-derivation formula) for culled tidepool siblings; do not reimplement `<uid>-filter`/`<uid>-filter-seat<i>` key construction a second time.

### Cross-language wire-parity golden (D-1)
**Source:** `pkg/dispatch/testdata/envelope_out_golden.json` (Go-emitted) + `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py::test_envelope_out_golden_fixture_parity` (Python reader)
**Apply to:** D-1's `usage` field — extend the EXISTING fixture/test pair (the `usage` block is already committed in the golden, RESEARCH.md confirms it's simply never asserted today); never fork a second, independently-typed fixture. This is the SAME "one golden, both languages" convention `gate_decision_golden.json`/`envelope_in_golden.json` already establish elsewhere in `pkg/dispatch/testdata/`.

### Optional-field omit-when-absent (D-1, Python writer discipline)
**Source:** `cmd/tide-langgraph-verifier/verifier/envelope.py`'s `write_envelope_out` — every one of `run_evidence`/`verdict`/`child_crds`/`git`/`artifacts`/`reduce_winner`/`planning_artifact` follows `if <param> is not None/truthy: out["<key>"] = <param>`
**Apply to:** the new `usage` kwarg in both `write_envelope_out` and `write_termination_stub` — same join discipline, no exception.

### Existing test-table extension, not forking (all four items)
**Source:** CLAUDE.md convention, confirmed live in `backend_test.go`, `test_envelope.py`, `cull_refund_test.go`, `tidepool_test.go`, `verify_panel_test.go` — each already has 5-12 table-style `TestXxx_Yyy` functions in the same file covering the function under test.
**Apply to:** every RED test in this phase — add a new `TestXxx_Yyy`/`test_yyy` function to the EXISTING file, reusing the existing fixture helpers (`terminatedPod`, `testScheme`, `newCull*`, `tidepoolSiblingPhase`, `_fake_model`/`FakeToolCallingModel`) rather than authoring new ones or new files.

## No Analog Found

| File | Role | Data Flow | Reason |
|------|------|-----------|--------|
| `cmd/tide-langgraph-verifier/verifier/pricing.py` | utility | transform | No existing Python-side pricing precedent in this repo (confirmed via `grep -rln "CentsPerMTok\|pricing" cmd/tide-langgraph-verifier/verifier/*.py` → empty); closest is the CROSS-LANGUAGE port pattern `envelope.py` already established for wire shapes, not a same-language analog. Use `internal/pricing/pricing.go` as the source of truth to transcribe. |
| `internal/controller/cull_refund_test.go`'s new tidepool×cull fixture | test | event-driven | No existing test in the repo intersects a tidepool group's derived reservation keys with the cull cascade in one fixture (confirmed by both RESEARCH.md and this pass's own grep) — combine `cull_cascade_test.go`'s `newCull*` builders with `tidepool_test.go`'s `owner.LabelTidepoolGroup` sibling-labeling convention; budget real design time here, not a copy-paste. |

## Metadata

**Analog search scope:** `internal/controller/`, `internal/dispatch/podjob/`, `internal/budget/`, `internal/pricing/`, `pkg/dispatch/`, `cmd/tide-langgraph-verifier/verifier/`, `api/v1alpha3/`
**Files scanned:** ~20 (targeted reads/greps per RESEARCH.md's cited file:line locations, no blind directory walk)
**Pattern extraction date:** 2026-08-13
