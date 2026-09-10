# Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision - Pattern Map

**Mapped:** 2026-08-08
**Files analyzed:** 24 (create/modify) across 5 subsystems (Go controller/credproxy, Python LangGraph image, CRD schema, Helm chart, CI/release)
**Analogs found:** 22 / 24 (2 have no close analog — the decision doc and the conformance-suite scaffold, both genuinely new artifact shapes)

**Read carefully before assigning plans:** RESEARCH.md's own finding is that most of the "gate machinery" this phase implies is **already shipped** (Phase 54's `recognizedVendors`/`enabledVendors` split, the full `ResolveProvider`/`resolveVendor` precedence chain, the verify-tier's own `resolveVerifierVendor` knob, `ProviderSpec.Params` already on the wire). Several files in the classification table below need a ONE-LINE change (e.g. `enabledVendors["openai"] = true`), not a rewrite — don't let the planner over-scope these. The genuinely novel work is: (1) `internal/credproxy/server.go`'s single-upstream design, (2) the Python `_build_default_model`/`SUPPORTED_VENDORS` swap, (3) the missing Python reduce-prompt renderer (SEVERE gap per RESEARCH Pitfall 1), (4) `ProviderConfig`'s per-provider `SecretRef` schema addition, (5) the pricing-table relocation, (6) the conformance suite itself, (7) the CLI package deletion.

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `internal/credproxy/server.go` (rewrite) | middleware (reverse-proxy) | request-response | itself (pre-image, D-09 extends) | exact — same file, structural rewrite |
| `internal/credproxy/providers.go` (NEW) | middleware / config-table | request-response | `internal/credproxy/server.go`'s `allowedRoutes`/`isAllowedRoute` | role-match |
| `internal/credproxy/billing_openai.go` (NEW) | utility (classifier) | transform | `internal/credproxy/server.go`'s `isCreditExhaustion` | exact — same shape, new vendor |
| `internal/credproxy/providers_test.go` / extend `server_test.go` | test | request-response | `internal/credproxy/server_test.go` (existing table-driven tests) | exact |
| `internal/credproxy/billing_openai_test.go` (NEW) | test | transform | Anthropic `isCreditExhaustion` tests in `server_test.go` | exact |
| `cmd/credproxy/main.go` | config/cmd entrypoint | request-response | itself | exact — same file, flag/env additions |
| `internal/pricing/pricing.go` (NEW, relocated) | utility (price table) | transform | `internal/subagent/anthropic/pricing.go` | exact — direct relocation |
| `internal/pricing/pricing_test.go` (NEW, relocated) | test | transform | `internal/subagent/anthropic/pricing_test.go` | exact |
| `api/v1alpha3/project_types.go` (`ProviderConfig`, `LevelConfig`) | model (CRD schema) | CRUD | itself — additive field on existing struct | exact |
| `pkg/dispatch/vendor_registry.go` | model (registry/gate) | CRUD (lookup) | itself — one-line map entry flip | exact |
| `pkg/dispatch/testdata/envelope_in_golden.json` + Go/Python paired tests | test fixture | transform | itself — Phase 49/62 golden co-bump precedent | exact |
| `internal/dispatch/podjob/jobspec.go` (credproxy container block) | controller (job builder) | CRUD | itself — `credproxyEnabled`/`EnvFrom` block | exact |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` (`_build_default_model`, `SUPPORTED_VENDORS`) | controller (dispatch entrypoint) | request-response | itself | exact |
| `cmd/tide-langgraph-verifier/verifier/envelope.py` (`EnvelopeIn` + `reduce` field) | model (DTO) | transform | itself — mirrors `provider_vendor`/`provider_model` field-add pattern | exact |
| `cmd/tide-langgraph-verifier/verifier/reduce_prompt.py` (NEW) | utility (prompt renderer) | transform | `cmd/tide-langgraph-verifier/verifier/planner_prompt.py` (`render_planner_system_prompt`) | exact — same compiled-in-Python-string pattern |
| `cmd/tide-langgraph-verifier/verifier/tests/test_reduce_prompt.py` (NEW) | test | transform | `verifier/tests/test_envelope.py` + `internal/subagent/common/prompt_templates_test.go` (Go-side `task_reduce.tmpl` render test) | role-match |
| `cmd/tide-langgraph-verifier/verifier/agent.py` (`ROLE_REGISTRY`, `run_agent`) | service (agent factory) | request-response | itself — `"planner"`/`"executor"` branches in `run_agent` | exact |
| `cmd/tide-langgraph-verifier/requirements.in`/`.txt` | config | batch | itself — existing pin-discipline (`langchain-anthropic==1.4.8`) | exact |
| `charts/tide/values.yaml` (`subagent.defaults.image`, `images.claudeSubagent`, provider blocks) | config | config | itself — additive-only FIXED contract | exact |
| `charts/tide/templates/deployment.yaml` (vendor/image env block) | config (template) | config | itself — `TIDE_DEFAULT_VENDOR_*`/`CLAUDE_SUBAGENT_IMAGE` blocks | exact |
| `test/integration/kind/projects_pvc_test.go` | test | config | itself — existing `CLAUDE_SUBAGENT_IMAGE` assertions | exact |
| `examples/projects/{medium,large}/project.yaml` | config (fixture) | config | itself | exact |
| `.github/workflows/release.yaml` (`build-images` matrix) | CI config | batch | itself — matrix entry removal | exact |
| `hack/check-pricing-drift-openai.sh` (NEW) + `.github/workflows/pricing-drift.yaml` | script / CI config | batch | `hack/check-pricing-drift.sh` | exact — same shape, new provider |
| `internal/eval/cost_replay_test.go` | test | batch | N/A — deletion/re-home decision, not a new-pattern file | n/a |
| `internal/subagent/anthropic/` (whole package) | subagent runtime | request-response | N/A — deletion target | n/a |
| Conformance suite scaffold (make target + fixture layout) | test-harness | batch | Phase-49 golden fixture pattern (`pkg/dispatch/testdata/gate_decision_golden.json`) | role-match, novel harness |
| `.planning/notes/cli-deprecation-decision-2026-08.md` (NEW) | doc/decision record | n/a | No prior `.planning/notes/*deprecation*` doc exists — first of its kind | no analog |

## Pattern Assignments

### `internal/credproxy/server.go` (middleware, request-response) — D-09 provider-prefixed rewrite

**Analog:** itself (pre-image) — the rewrite must preserve every invariant below, only generalizing the single-upstream fields into a per-prefix table.

**Current struct + HMAC-preserved-verbatim contract** (`internal/credproxy/server.go:61-98`):
```go
type Proxy struct {
	SigningKey        []byte // from Secret tide-signing-key (envFrom)
	ExpectedTaskUID   string // from env TIDE_TASK_UID
	UpstreamBaseURL   string // "https://api.anthropic.com"
	RealAPIKey        string // from envFrom secretRef <providerSecretRef>
	ListenAddr        string // "127.0.0.1:8443"
	CertFile, KeyFile string // /etc/tide/proxy/{cert.pem,key.pem}
	ExtraAllowedRoutes []RouteSpec
	TeeBodyDir string
	billingHalted atomic.Bool
	teeMu  sync.Mutex
	teeSeq int
}
```
D-09 replaces `UpstreamBaseURL`/`RealAPIKey`/(the package-level `allowedRoutes`)/`isCreditExhaustion` with a `map[prefix]providerRoute` (see RESEARCH Pattern 2's illustrative shape) — but `SigningKey`/`ExpectedTaskUID`/token-extraction/HMAC `Verify(...)` call MUST stay byte-identical (D-09: "HMAC/token flow preserved verbatim").

**Token verification — preserve verbatim** (`internal/credproxy/server.go:242-252`):
```go
token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
if token == "" {
    token = r.Header.Get("x-api-key")
}
if err := Verify(p.SigningKey, token, p.ExpectedTaskUID); err != nil {
    http.Error(w, "unauthorized: "+err.Error(), http.StatusUnauthorized)
    return
}
```
This block runs BEFORE any route/prefix dispatch — keep it first in the rewritten `Handler()`.

**allowlist pattern to generalize per-prefix** (`internal/credproxy/server.go:123-153`):
```go
var allowedRoutes = []struct {
	method string
	prefix string
}{
	{http.MethodPost, "/v1/messages"},
	{http.MethodPost, "/v1/messages/count_tokens"},
}

func (p *Proxy) isAllowedRoute(method, path string) bool {
	for _, route := range allowedRoutes {
		if method != route.method { continue }
		if path == route.prefix || strings.HasPrefix(path, route.prefix+"/") {
			return true
		}
	}
	for _, r := range p.ExtraAllowedRoutes {
		if method == r.Method && (path == r.PathPrefix || strings.HasPrefix(path, r.PathPrefix+"/")) {
			return true
		}
	}
	return false
}
```
D-09's per-prefix table needs an OpenAI baseline row set too (per RESEARCH's Don't Hand-Roll table: `/v1/chat/completions`, `/v1/responses`, no token-counting route needed — OpenAI has none).

**Billing-halt latch to mirror for OpenAI** (`internal/credproxy/server.go:100-112, 217-240, 280-302`):
```go
func isCreditExhaustion(body []byte) bool {
	return strings.Contains(strings.ToLower(string(body)), "credit balance")
}
// ...ModifyResponse inspects resp.StatusCode == http.StatusBadRequest, calls
// isCreditExhaustion(body), sets p.billingHalted.Store(true) on match.
// ...Handler() short-circuits every subsequent request once billingHalted is set,
// returning a synthetic 400 body WITHOUT contacting the upstream.
```
`billing_openai.go`'s `isOpenAIQuotaExhaustion(statusCode int, body []byte) bool` is the sibling function — D-12 requires structured-field matching (`error.type`/`error.code`), NOT substring matching like Anthropic's, and the trigger status is `429` not `400`. The `atomic.Bool` latch + short-circuit response shape carries over unchanged, but D-11 keeps BillingHalt semantics project-wide — the credproxy-local latch is a fast local defense, the controller's `billing_halt.go` condition is the authoritative project-wide hold (see Shared Patterns below).

**Anti-pattern warning (from RESEARCH):** don't build per-provider credproxy *instances* — one Proxy struct routes by prefix internally.

---

### `internal/credproxy/billing_openai.go` (NEW) — D-12 OpenAI billing-exhaustion matcher

**Analog:** `internal/credproxy/server.go`'s `isCreditExhaustion` (lines 100-112) — same shape (pure function, no SDK import, provider-firewall-legal), different signal source (structured JSON field, not substring).

```go
// Pattern to follow (structured-field matcher, not substring):
func isOpenAIQuotaExhaustion(statusCode int, body []byte) bool {
    if statusCode != http.StatusTooManyRequests { // 429, NOT 400 — Pitfall 3
        return false
    }
    var parsed struct {
        Error struct {
            Type string `json:"type"`
            Code string `json:"code"`
        } `json:"error"`
    }
    if err := json.Unmarshal(body, &parsed); err != nil {
        return false // ambiguous shape → NOT billing (D-12 fail-closed-to-NOT-halt)
    }
    switch parsed.Error.Type {
    case "insufficient_quota":
        return true
    }
    // A generic "rate_limit_exceeded" type (also 429) must return false — D-12.
    return false
}
```
Captured fixture body (RESEARCH Code Examples, MEDIUM confidence — verify against a real captured body per D-12 before shipping):
```json
{"error": {"message": "You exceeded your current quota...", "type": "insufficient_quota", "param": null, "code": "insufficient_quota"}}
```

---

### `internal/dispatch/podjob/jobspec.go` (controller/job-builder, CRUD) — per-provider secretRef merge

**Analog:** itself — the existing `credproxyEnabled`/`EnvFrom` block (lines 511-604) is the exact site to extend from a single `ProviderSecretRef` string to per-`ProviderConfig.SecretRef` merging.

**Current single-secret gate + merge pattern** (`internal/dispatch/podjob/jobspec.go:523-556`):
```go
credproxyEnabled := opts.Project != nil && opts.Project.Spec.ProviderSecretRef != ""

credproxy := corev1.Container{
    ...
    EnvFrom: func() []corev1.EnvFromSource {
        srcs := []corev1.EnvFromSource{
            {SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "tide-signing-key"}}},
        }
        if opts.Project != nil && opts.Project.Spec.ProviderSecretRef != "" {
            srcs = append(srcs, corev1.EnvFromSource{
                SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: opts.Project.Spec.ProviderSecretRef}},
            })
        }
        return srcs
    }(),
    ...
}
```
D-10 extension: iterate `opts.Project.Spec.Providers` and append one `EnvFromSource` per entry's new `SecretRef` field, ADDITIVE to the existing singular `Spec.ProviderSecretRef` (which "keeps working unchanged" per D-10/Runtime State Inventory — do not rename or remove the `ANTHROPIC_API_KEY` key contract).

**Unconditional base-URL env pattern to extend for OpenAI** (`internal/dispatch/podjob/jobspec.go:711-719`, per RESEARCH's explicit anti-pattern warning — set BOTH unconditionally, don't gate on resolved vendor):
```go
if credproxyEnabled {
    env = append(env,
        corev1.EnvVar{Name: "ANTHROPIC_BASE_URL", Value: "https://127.0.0.1:8443"},
        corev1.EnvVar{Name: "SSL_CERT_FILE", Value: "/etc/tide/proxy/ca.crt"},
    )
}
```
Add `OPENAI_BASE_URL` (also `https://127.0.0.1:8443/openai` per D-09's prefix scheme) in the same unconditional block — each SDK only reads its own env var, so setting both is harmless (RESEARCH Anti-Patterns).

**Allowlist-marshaling precedent for per-provider config threading** (`internal/dispatch/podjob/jobspec.go:1063-1094`):
```go
type routeJSON struct {
	Method     string `json:"method"`
	PathPrefix string `json:"pathPrefix"`
}
func marshalAllowedRoutes(providers []tidev1alpha3.ProviderConfig) string {
	var routes []routeJSON
	for _, p := range providers {
		for _, r := range p.AllowedRoutes {
			routes = append(routes, routeJSON{Method: r.Method, PathPrefix: r.PathPrefix})
		}
	}
	if len(routes) == 0 { return "[]" }
	b, err := json.Marshal(routes)
	if err != nil { return "[]" }
	return string(b)
}
```
This is the exact shape for any new per-provider config that needs to flow from `Project.Spec.Providers[]` into a credproxy env var (JSON-serialized, `routeJSON`-style parallel type per the import-firewall note at lines 1063-1067: `jobspec.go` may import `api/v1alpha3`, `credproxy` may not).

---

### `api/v1alpha3/project_types.go` (`ProviderConfig`, `LevelConfig`) — CRD additive schema (D-10, D-06)

**Analog:** itself — additive field on the existing `ProviderConfig` struct, following the exact style already used for `AllowedRoutes`.

**Current `ProviderConfig`** (lines 101-125):
```go
type ProviderConfig struct {
	// Name is the provider identifier (only "anthropic" is supported in v1).
	// +kubebuilder:validation:Enum=anthropic
	Name string `json:"name"`

	RequestsPerMinute *int32 `json:"requestsPerMinute,omitempty"`
	TokensPerMinute *int32 `json:"tokensPerMinute,omitempty"`
	AllowedRoutes []RouteSpec `json:"allowedRoutes,omitempty"`
}
```
D-10 adds a `SecretRef string `json:"secretRef,omitempty"`` field (optional — omitted Providers entries keep resolving through the existing singular `Spec.ProviderSecretRef`). The `Name` enum (currently `+kubebuilder:validation:Enum=anthropic`) widens to `anthropic;openai` **only in the same commit as PROV-03's passing conformance record** (D-13 — this is the actual gate; see `pkg/dispatch/vendor_registry.go` below, which is the resolution-time twin of this admission-time enum). Note `SubagentConfig.Vendor` and `LevelConfig.Vendor` (lines 205-217, 261-271) ALREADY carry the wider `anthropic;openai;amazon;google;xai` enum from Phase 54 — `ProviderConfig.Name`'s narrower `anthropic`-only enum is the one CEL surface this phase still needs to touch.

**`LevelConfig` — where D-06's admission rule would attach** (lines 251-280): `Model` and `Vendor` are independent optional strings on the same struct; RESEARCH's Open Question 2 flags that a clean single-object CEL rule (`!has(self.vendor) || self.vendor=='' || has(self.model)`) can't see the Project-level `Spec.Subagent.Model` fallback tier, so the D-06 "explicit model required on vendor override" check likely needs to land as a `resolveVendor`-style resolution-time check (mirroring `vendorGateCheck`'s park-not-fail pattern in `internal/controller/unsupported_vendor.go`) rather than pure admission CEL — confirm with a CEL spike before committing to shape, per RESEARCH's own recommendation.

---

### `pkg/dispatch/vendor_registry.go` — D-13's gate is ALREADY BUILT; this file is a one-line flip

**Analog:** itself. Do not build new gate machinery here.

```go
// pkg/dispatch/vendor_registry.go — EXISTING (Phase 54), verbatim:
var recognizedVendors = map[string]bool{
	"anthropic": true, "openai": true, "amazon": true, "google": true, "xai": true,
}
var enabledVendors = map[string]bool{
	"anthropic": true,
	// "openai": true,  <- THE ENTIRE D-13 RUNTIME-GATE CHANGE. Land in the SAME
	// commit as the passing conformance-suite record (D-13's fail-closed gate).
}
func IsRecognizedVendor(v string) bool { return recognizedVendors[v] }
func IsEnabledVendor(v string) bool    { return enabledVendors[v] }
```
`vendorGateCheck`/`ConditionUnsupportedVendor` (`internal/controller/unsupported_vendor.go`) is already wired at all five dispatch chokepoints and already parks (never hard-fails) a `vendor: openai` Project set before this flip. **No new CRD field, controller logic, or admission webhook is needed for PROV-03's runtime half** — only the CRD enum widening above (admission-time) and this one map entry (resolution-time).

---

### `cmd/tide-langgraph-verifier/verifier/__main__.py` (controller/dispatch entrypoint) — `init_chat_model` swap

**Analog:** itself — the ONE construction site.

**Current plain `ChatAnthropic` construction** (`__main__.py:403-414`):
```python
def _build_default_model(env: EnvelopeIn) -> Any:
    """Plain ChatAnthropic construction (D-07 REVISED). No defensive
    factory, no pre-flight probe, no subclass..."""
    from langchain_anthropic import ChatAnthropic

    api_key = env.raw.get("signedToken") or os.environ.get("ANTHROPIC_API_KEY")
    return ChatAnthropic(model=env.provider_model, api_key=api_key)
```
Swap to (per RESEARCH Pattern 1, `init_chat_model`'s provider-prefix string form):
```python
from langchain.chat_models import init_chat_model

def _build_default_model(env: EnvelopeIn) -> Any:
    api_key = env.raw.get("signedToken") or os.environ.get(
        "ANTHROPIC_API_KEY" if env.provider_vendor == "anthropic" else "OPENAI_API_KEY"
    )
    return init_chat_model(
        f"{env.provider_vendor}:{env.provider_model}",
        api_key=api_key,
        **env.provider_params,  # NEW field — see envelope.py pattern below
    )
```
`env.provider_vendor` already carries exactly `"anthropic"`/`"openai"` — no vendor-name translation table needed (RESEARCH Anti-Patterns).

**SUPPORTED_VENDORS gate to widen** (`__main__.py:45`, `595-600`):
```python
SUPPORTED_VENDORS = frozenset({"anthropic"})  # widen to frozenset({"anthropic", "openai"})
...
if env.provider_vendor not in SUPPORTED_VENDORS:
    return _fail(resolved_in_path, stub_path,
        f"unsupported-vendor: expected one of {sorted(SUPPORTED_VENDORS)!r}, got {env.provider_vendor!r}")
```
This is the Python-side twin of `pkg/dispatch.IsEnabledVendor` — widen in the SAME commit as the Go `enabledVendors["openai"]=true` flip (both are D-13's gate, on their respective sides of the envelope seam).

---

### `cmd/tide-langgraph-verifier/verifier/envelope.py` (model/DTO, transform) — `params` + `reduce` field threading

**Analog:** itself — mirrors the existing `provider_vendor`/`provider_model` field-extraction pattern in `EnvelopeIn`/`read_envelope_in`.

**Current EnvelopeIn dataclass + reader** (`envelope.py:47-81, 150-176`):
```python
@dataclass
class EnvelopeIn:
    api_version: str
    kind: str
    task_uid: str
    role: str
    level: str
    prompt: str
    provider_vendor: str
    provider_model: str
    rung: str = ""
    verify: dict[str, Any] | None = None
    raw: dict[str, Any] = field(default_factory=dict)
```
```python
provider = raw.get("provider")
...
return EnvelopeIn(
    ...
    provider_vendor=provider.get("vendor", ""),
    provider_model=provider.get("model", ""),
    ...
)
```
D-08 adds `provider_params: dict[str, str] = field(default_factory=dict)` (NEW field, mirroring the pattern above exactly) sourced from `provider.get("params") or {}`. D-14/Pitfall-1 additionally needs a `reduce: dict[str, Any] | None = None` field sourced from `raw.get("reduce")` — the Go wire key is `"reduce"` (`pkg/dispatch/envelope.go:246`, `json:"reduce,omitempty"`), shaped as `{"siblings": [{"name","branch","status","verdict"}], "minSuccess": int, "strategy": string}` (`ReduceDispatchContext`/`ReduceSiblingSummary`, `pkg/dispatch/envelope.go:324-367`) — this dict is exactly what `reduce_prompt.py`'s renderer consumes.

---

### `cmd/tide-langgraph-verifier/verifier/reduce_prompt.py` (NEW) — SEVERE gap closure (RESEARCH Pitfall 1)

**Analog:** `cmd/tide-langgraph-verifier/verifier/planner_prompt.py`'s `render_planner_system_prompt` — the established "compiled-in Python string, not a Go-template render" pattern this project already uses for the planner and executor roles (`executor_prompt.py` is the third sibling, not read in full here but same shape).

**Pattern to follow** (`planner_prompt.py:65-131`, abbreviated):
```python
DEFAULT_LEVEL = "plan"
_LEVEL_CONTRACT: dict[str, tuple[str, str]] = { ... }

def render_planner_system_prompt(level: str = DEFAULT_LEVEL) -> str:
    child_kind, parent_ref_field = _LEVEL_CONTRACT.get(level, _LEVEL_CONTRACT[DEFAULT_LEVEL])
    ...
    return (
        "You are TIDE's write-capable ..."
        ...
    )
```
`reduce_prompt.py`'s `render_reduce_system_prompt(reduce_ctx: dict, task_uid: str) -> str` must reproduce **every semantic constraint** in the Go template it replaces (`internal/subagent/common/templates/task_reduce.tmpl`, read in full):
```
You are TIDE's tidepool reduce judge — selecting exactly one winner among
independent sibling attempts at the same objective (Phase 56 FAN-01's D-04
judge strategy).

You have no tools beyond reading/writing files under your own envelope
directory. Judge from the sibling table below alone — you cannot read any
sibling's worktree, diff, or commit history.

Siblings (choose your winner from EXACTLY these {N} names, no others):
  - name: {Name}
    branch: {Branch}
    status: {Status}
    verdict: {Verdict or "no verdict recorded"}

Group threshold: reduce.minSuccess={MinSuccess}, strategy={Strategy}.

Your job:
  - Pick EXACTLY ONE winner from the sibling names listed above — verbatim,
    no other name, no partial name, no name not in the list.
  - Write your decision to /workspace/envelopes/{TaskUID}/reduce.json as
    exactly: {"winner": "<name>"}
  - Provide your rationale in your final response text (not in reduce.json).
  - Do NOT commit any code changes — you have no worktree and nothing to
    commit; reduce.json is your only output.

TaskUID: {TaskUID}
```
Note the tool-set constraint ("no tools beyond...") is ALREADY correctly enforced Python-side by `agent.py`'s `ROLE_REGISTRY["reduce"] = ([], ToolStrategy(GateDecision))` (zero tools) — the renderer's job is ONLY the prompt text, not tool wiring. `agent.py`'s `run_agent` needs one new branch (mirroring the existing `if role == "planner" / elif role == "executor"` pair at `agent.py:181-186`):
```python
if role == "planner":
    system_prompt = render_planner_system_prompt(level)
elif role == "executor":
    system_prompt = render_executor_system_prompt()
elif role == "reduce":
    system_prompt = render_reduce_system_prompt(env.reduce, env.task_uid)  # NEW
else:
    system_prompt = prompt
```
(Exact call signature is a plan-time decision — `run_agent`'s current signature takes `(model, prompt, role, level)`, not `env`, so threading `env.reduce`/`env.task_uid` through may require a signature change or a pre-computed `reduce_prompt` argument; RESEARCH did not resolve this mechanically, flag it in planning.)

**RED-first regression test target** (`cmd/tide-langgraph-verifier/verifier/tests/test_reduce_prompt.py`, per Wave-0 Gaps): assert a `role="reduce"` dispatch through the LangGraph image produces a non-empty, sibling-table-aware prompt — this is the test that would have caught the gap before it shipped.

---

### `internal/pricing/` (NEW package, relocated) — provider-neutral pricing home (PROV-04)

**Analog:** `internal/subagent/anthropic/pricing.go` (262 lines) — direct relocation, same internal shape (`modelPrice` struct, `priceTable` map, `lookupPrice` date-suffix-strip retry, `conservativeTier` fallback, `estimatedCostCents`/`cacheSavingsCents`).

**Structure to preserve verbatim during relocation** (`internal/subagent/anthropic/pricing.go:76-188`):
```go
type modelPrice struct {
	inputCentsPerMTok      int64
	outputCentsPerMTok     int64
	cacheReadCentsPerMTok  int64
	cacheWriteCentsPerMTok int64
}
var priceTable = map[string]modelPrice{ /* per-model rows, cents/MTok */ }
var conservativeTier = priceTable["claude-fable-5"] // most-expensive-tier fallback (T-09-01)
var dateSuffixRe = regexp.MustCompile(`-\d{8}$`)
func (a *Anthropic) lookupPrice(model string) (modelPrice, bool) { ... } // exact -> date-strip retry -> conservativeTier
```
The provider-neutral home needs an outer `map[vendor]map[model]modelPrice` (or equivalent) so an OpenAI row set (RESEARCH Code Examples pricing snapshot: `gpt-5.4-nano`/`gpt-5.4-mini`/etc.) lives alongside the Anthropic table without a vendor-conditional branch scattered through the lookup — a natural extension of the exact-then-date-strip `lookupPrice` shape. **Fail-closed discipline to preserve:** `estimatedCostCents` (lines 238-262) logs a loud stderr warning and bills at `conservativeTier` on any table miss — never silently returns 0. This method currently hangs off `*Anthropic` (the Subagent impl struct) — relocating to a provider-neutral package means it becomes a free function or hangs off a new per-vendor type; either way, the miss-fallback behavior must be byte-preserved.

**Consumer to keep decoupled (do NOT create a direct import from this file):** `internal/controller/pricing_fallback.go`'s `setPricingFallbackIfNeeded` (lines 59-108) consumes `Usage.PricingFallbackModel` — an envelope-level string stamped by the pricing lookup — NOT a direct call into the pricing package. Its own doc comment states the boundary explicitly: "The Anthropic-specific price-table lookup that SETS the flag lives in internal/subagent/anthropic/pricing.go; this helper is legal in package controller" — update this comment's file path when relocating, but do not add a new cross-package call.

**Drift-check script to extend** (`hack/check-pricing-drift.sh:1-24, 56-75`):
```bash
PRICING_URL="https://platform.claude.com/docs/en/about-claude/pricing.md"
PRICING_GO="${REPO_ROOT}/internal/subagent/anthropic/pricing.go"
COMPILED_MODELS=$(grep -oE '"claude-[a-z0-9-]+"' "${PRICING_GO}" | tr -d '"' | sort -u)
# ...fetch, extract, diff; exit 0=clean, 1=drift, 2=fetch-failed (never file an issue for 2)
```
`hack/check-pricing-drift-openai.sh` mirrors this exactly with `PRICING_URL="https://developers.openai.com/api/docs/pricing"` (RESEARCH Pitfall 4 — the domain moved once already, verified live 2026-08-08) and `PRICING_GO` pointed at the new `internal/pricing/` location; exit-code discipline (2 for fetch failure vs 1 for real drift) must carry over per Pitfall 4's warning.

---

### CLI package removal (`internal/subagent/anthropic/`) — D-02/D-03 discipline

**Analog:** Phase 40 API-crank zero-legacy-refs discipline + Phase 62 Autonomy/EvaluatorRef removal (both cited in CLAUDE.md/CONTEXT.md as the precedent pattern; not independently re-read here — the discipline is: grep for every reference before deleting, delete atomically, verify `go build ./...` + `make lint` clean).

**Confirmed consumer map (from RESEARCH, HIGH confidence, grep-verified):**
- `internal/subagent/anthropic/subagent.go` — the CLI shell-out (`Run()`), `paramsAllowList` (lines 64-74: `temperature`/`thinking_budget`/`top_p`/`top_k` — the Python-side allowlist per Open Question 3 should mirror this shape, provider-scoped, with `thinking_budget` gated to `vendor=="anthropic"` only), `common.LoadPromptTemplate(in.Role, in.Level)` call site — DELETED.
- `internal/subagent/anthropic/pricing.go` — RELOCATES to `internal/pricing/` (not a bare deletion).
- `internal/eval/cost_replay_test.go` (line 25: `subagentanthropic "github.com/jsquirrelz/tide/internal/subagent/anthropic"`) — imports `ParseStream` to replay a captured CLI stream-json fixture. **HIGH severity, only non-obvious hit found** (RESEARCH Assumption A5) — must be deleted or re-homed against a frozen historical fixture before the package deletion, or `go build ./...` breaks.
- `internal/subagent/common/templates/` (13 compiled-in templates) — `task_reduce.tmpl` is the ONE template with NO Python-side renderer yet (closed by `reduce_prompt.py` above); `render_test.go` in `internal/eval` only calls `common.LoadPromptTemplate` (survives — `internal/subagent/common` package itself is NOT deleted, only `internal/subagent/anthropic`).
- **Re-run `grep -rln "subagent/anthropic"` immediately before executing the deletion task** (RESEARCH Assumption A5 explicitly flags this — new consumers could land between research and execution).

**Chart/release/example surface (Runtime State Inventory, all confirmed by RESEARCH grep):**
- `charts/tide/values.yaml:200-203` (`images.claudeSubagent` block) + `:299` (`subagent.defaults.image: ghcr.io/jsquirrelz/tide-claude-subagent`) — chart is additive-only (FIXED contract); favor "retained but pointed at the new default" over hard key deletion for `images.claudeSubagent` (mirrors the `tideLanggraphVerifier` back-compat-alias precedent at `values.yaml:240-245`).
- `charts/tide/templates/deployment.yaml:105-111` (`CLAUDE_SUBAGENT_IMAGE` env, sourced from `.Values.subagent.defaults.image` via a `required` Sprig call) — the default-flip target.
- `test/integration/kind/projects_pvc_test.go:160-176` — asserts `--subagent-image=` flag is ABSENT and `CLAUDE_SUBAGENT_IMAGE` env sources from `.Values.subagent.defaults.image` — must be updated to assert the NEW default image, not the string `claude-subagent`.
- `examples/projects/{medium,large}/project.yaml` — hardcoded `image: ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`, needs repointing.
- `.github/workflows/release.yaml:309-310` — `matrix: - component: tide-claude-subagent, dockerfile: images/claude-subagent/Dockerfile` — remove this ONE matrix entry (image count drops from the current 8 to 7-ish; ADR/decision-doc should record the exact before/after count).
- `Makefile`'s `docker-buildx-snapshot` target — remove the same component.

---

## Shared Patterns

### Provider precedence chain (ALREADY BUILT — apply as-is, do not reinvent)
**Source:** `internal/controller/dispatch_helpers.go:455-556` (`resolveVendor`, `ResolveProvider`)
**Apply to:** Any plan touching per-level provider resolution — this is the existing mechanism, not new code:
```go
// Levels.<overrideKey>.Vendor → Spec.Subagent.Vendor → helmDefaults.PerLevelVendors[key] → "anthropic"
func resolveVendor(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) string { ... }

// Model/Params resolve the same 3-tier shape; Params ALREADY merges
// (level wins on key conflict) and is ALREADY on ProviderSpec's wire —
// D-08's "wired through init_chat_model this phase" work is PYTHON-side only.
func ResolveProvider(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) pkgdispatch.ProviderSpec { ... }
```

### Verify-tier's own vendor knob (ALREADY BUILT — D-07)
**Source:** `internal/controller/dispatch_helpers.go:774-793` (`resolveVerifierVendor`)
**Apply to:** Any plan describing D-07 ("the verify tier gets its own provider knob") — this is done:
```go
func resolveVerifierVendor(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if chartDefaults.Vendor != "" {
		return chartDefaults.Vendor
	}
	return ResolveProvider(project, level, helmDefaults).Vendor
}
```
Chart wiring: `charts/tide/values.yaml:343-353` (`subagent.verify.vendor`) → `charts/tide/templates/deployment.yaml:173` (`TIDE_VERIFIER_VENDOR` env) — also already wired.

### Recognized-vs-enabled vendor gate (ALREADY BUILT — D-13)
**Source:** `pkg/dispatch/vendor_registry.go` (full file, 84 lines)
**Apply to:** PROV-03's entire runtime-gate requirement — see the dedicated section above. Do not add a webhook, CRD field, or new Condition type.

### Billing-halt project-wide semantics (D-11 — preserve, do not scope per-provider)
**Source:** `internal/controller/billing_halt.go` (`checkBillingHalt`, `setBillingHaltIfNeeded`, `AnnotationBillingResumedAt` time-fence)
**Apply to:** Any credproxy/controller work touching billing exhaustion — the credproxy latch (per-instance, prefix-aware internally) is a FAST LOCAL defense; the controller condition is the single project-wide authoritative hold. Both matchers (Anthropic substring, OpenAI structured-field) feed the SAME project-wide condition type — do not create a second, provider-scoped Condition.

### Go↔Python golden co-bump discipline (Phase 49/62 precedent)
**Source:** `pkg/dispatch/testdata/envelope_in_golden.json` + `pkg/dispatch/envelope_test.go:1588-1618` (`TestEnvelopeIn_RungGoldenFixtureRoundTrip`) + `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py:115-137` (`test_envelope_in_rung_golden_fixture_parity`)
**Apply to:** Every envelope schema change this phase makes (`params` under `provider`, `reduce` block). One JSON fixture, read by BOTH a Go test and a pytest test in the SAME commit as the schema change — never author two independently-typed literals:
```go
// pkg/dispatch/envelope_test.go pattern:
golden, err := os.ReadFile("testdata/envelope_in_golden.json")
var decoded EnvelopeIn
json.Unmarshal(golden, &decoded)
// assert decoded.Provider.Vendor/Model/Params match, etc.
```
```python
# verifier/tests/test_envelope.py pattern:
env = envelope.read_envelope_in(GOLDEN_FIXTURE_PATH)
assert env.provider_vendor == payload["provider"]["vendor"]
assert env.provider_model == payload["provider"]["model"]
```

### Compiled-in Python prompt renderer (not a Go-template render)
**Source:** `cmd/tide-langgraph-verifier/verifier/planner_prompt.py` (full file, 131 lines) — `render_planner_system_prompt(level)`, a plain function returning an f-string/concatenated prompt, keyed on a small dict-of-tuples contract table.
**Apply to:** `reduce_prompt.py` (new) — same pattern, not a Jinja/Go-template port. Keep the docstring's "why compiled-in, not templated" rationale (mirrors the existing file's own framing at lines 35-44).

### Chart is a FIXED, additive-only contract
**Source:** `charts/tide/values.yaml:174-245` (image block back-compat-alias precedent: `tideLanggraphVerifier` retained alongside canonical `tideLanggraph`)
**Apply to:** `images.claudeSubagent` removal decision (D-02/D-03 caveat) — favor "retained key, default flipped elsewhere" over hard deletion, matching this exact precedent comment: "Back-compat alias for tideLanggraph above (Phase 57 D-09) — do not remove; charts/tide/values.yaml is a FIXED contract, additive-only."

## No Analog Found

| File | Role | Data Flow | Reason |
|------|------|-----------|--------|
| `.planning/notes/cli-deprecation-decision-2026-08.md` (MIG-06 D-04) | doc/decision record | n/a | First `.planning/notes/` decision doc of this shape in the repo — no prior internal-ADR-style artifact to pattern-match against. Content spec is fully given in CONTEXT.md D-04 (parity table, cost deltas, incident list, structural disqualifiers, CACHE-F1 citation) — author from that spec directly, not from a code analog. |
| Conformance suite scaffold (make target + fixture layout + committed record location) | test-harness | batch | Genuinely novel harness shape — RESEARCH's closest precedent is the Phase-49 golden-fixture PATTERN (one committed JSON, read by both Go and Python tests), but the conformance suite is a live-dispatch harness (3 legs: verifier golden-verdict replay, planner child-CRD round-trip, executor smoke), not a static fixture comparison. Claude's Discretion item — no existing `make conformance-*`-style target exists to copy structurally. |

## Metadata

**Analog search scope:** `internal/credproxy/`, `internal/subagent/anthropic/`, `internal/pricing/` (target, does not yet exist), `internal/controller/` (dispatch_helpers.go, billing_halt.go, pricing_fallback.go, unsupported_vendor.go), `internal/dispatch/podjob/`, `api/v1alpha3/`, `pkg/dispatch/`, `cmd/credproxy/`, `cmd/tide-langgraph-verifier/verifier/`, `charts/tide/`, `test/integration/kind/`, `examples/projects/`, `.github/workflows/`, `hack/`
**Files scanned:** ~30 read/grepped directly this session (see individual Read/Bash calls); RESEARCH.md's own grep-verified findings reused where re-reading would duplicate a range already surfaced there (per the no-re-read rule)
**Pattern extraction date:** 2026-08-08

---

*Phase: 63-Multi-Provider Endgame + CLI-Deprecation Decision*
*Patterns mapped: 2026-08-08*
