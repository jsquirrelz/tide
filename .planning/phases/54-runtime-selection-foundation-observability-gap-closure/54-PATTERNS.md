# Phase 54: Runtime Selection Foundation + Observability Gap Closure - Pattern Map

**Mapped:** 2026-07-21
**Files analyzed:** 24
**Analogs found:** 22 / 24

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|--------------------|------|-----------|-----------------|----------------|
| `internal/controller/dispatch_helpers.go` (+`resolveVendor`, `ResolveProvider` edit) | service/utility (config resolver) | transform (precedence walk) | `resolveImage` (same file, :681-704) | exact |
| `internal/controller/task_controller.go:2401` | controller (envelope construction) | request-response (Job dispatch) | `plan_controller.go:1271` / `level_verify.go:410` (sibling inline sites) | exact |
| `internal/controller/plan_controller.go:1271` | controller | request-response | `task_controller.go:2401` / `level_verify.go:410` | exact |
| `internal/controller/level_verify.go:410` | controller | request-response | `task_controller.go:2401` / `plan_controller.go:1271` | exact |
| `internal/controller/unsupported_vendor.go` (NEW) | controller/condition-helper | event-driven (bidirectional condition) | `internal/controller/budget_blocked.go` | exact |
| `internal/controller/unsupported_vendor_test.go` (NEW) | test | event-driven | `internal/controller/budget_blocked_test.go` | exact |
| `pkg/dispatch/provider.go` (doc-comment fix) | model/schema | — | self (existing doc comment) | exact |
| `pkg/dispatch/vendor_capabilities.go` (re-key `SelfInstruments`) | utility | transform (lookup) | self (existing default-safe switch shape) | role-match |
| `pkg/dispatch/vendor_capabilities_test.go` (edit) | test | — | self | exact |
| `pkg/dispatch/vendor_registry.go` (NEW) | config/utility (compiled registry) | transform (lookup) | `pkg/dispatch/verify_defaults.go`'s `verifyLevelKeys` closed-set map (:46-52) + `vendor_capabilities.go`'s default-safe switch | role-match |
| `pkg/dispatch/vendor_registry_test.go` (NEW) | test | — | `pkg/dispatch/vendor_capabilities_test.go` | exact |
| `api/v1alpha3/project_types.go` (+`Vendor` on `SubagentConfig`/`LevelConfig`, CEL enum, `Image` doc fix) | model/schema (CRD types) | — | `ProviderConfig.Name` (:101-105, `+kubebuilder:validation:Enum=anthropic`) + `SubagentConfig`/`LevelConfig` `Model` field (self, :180-239) | exact |
| `internal/dispatch/podjob/jobspec.go` (+`OTLPEndpoint`/`OTLPHeadersSecret` on `BuildOptions`, env wiring) | service (Job builder) | request-response / transform | `internal/controller/reporter_jobspec.go` OTLP env block (:363-396) — cross-file mirror; same file's `TraceParent`/`GateCommand` conditional-append convention (:516-543) | exact |
| `charts/tide/values.yaml` (+`subagent.defaults.vendor`, `subagent.levels.<level>.vendor`, `subagent.verify.vendor`) | config | — | existing `subagent` block (:261-325) | exact |
| `cmd/manager/env.go` (+`resolvePerLevelVendors`) | config/utility | transform | `resolvePerLevelModels` (:61-86) | exact |
| `cmd/manager/main.go` (+vendor wiring into `ProviderDefaults`/`VerifyDefaults`, fail-closed validation) | config/wiring | — | existing `verifierModel`/`verifyDefaults` construction (:229-283) + `ParseVerifyLevelDefaults` fail-closed call (:267-274) | exact |
| `internal/controller/dispatch_helpers_test.go` (+`TestResolveVendor_*`) | test | — | `TestResolveImage_*` (:187-269) | exact |
| `cmd/manager/env_test.go` (+`TestResolvePerLevelVendors_*`) | test | — | `TestResolvePerLevelModels_*` (:78-112) | exact |
| `internal/reporter/tracesynth_test.go` (+golden-fixture consumer for D-10 parity) | test | transform | `pkg/dispatch/verdict_test.go`'s `TestGateDecision_GoldenFixtureRoundTrip` (:25-56) | exact |
| `pkg/dispatch/testdata/message_redaction_golden.json` (NEW) | fixture | — | `pkg/dispatch/testdata/gate_decision_golden.json` | exact |
| `cmd/tide-langgraph-verifier/requirements.in` (+4 pins) | config | — | self (existing patch-exact pin block) | exact |
| `cmd/tide-langgraph-verifier/Dockerfile` (+COPY line, +smoke-test import) | config | file-I/O | self (existing COPY block :45-51, smoke test :68) | exact |
| `cmd/tide-langgraph-verifier/verifier/tracing.py` (NEW) | service/middleware (span processor) | streaming (span export) / transform | `internal/reporter/tracesynth.go` `redactTruncate`/`boundedSpanAttrs` (Go↔Python mirror, D-10) — no direct Python precedent for the exporter-wrapper shape itself | partial (cross-language) |
| `cmd/tide-langgraph-verifier/verifier/redact.py` (NEW) | utility | transform | `internal/harness/redact/patterns.go` + `redact.go`'s `String()` (Go↔Python port, character-for-character) | partial (cross-language) |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` (edit: call `tracing.setup()`, re-key `SUPPORTED_VENDOR`) | controller (entrypoint) | request-response | self (existing structure, :36-40, :188-193) | exact |
| `cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py` (NEW) | test | — | `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py` (golden-fixture consumer shape, :1-47) + `conftest.py`'s `GOLDEN_FIXTURE` resolution (:41-45) | exact |

## Pattern Assignments

### `internal/controller/dispatch_helpers.go` — new `resolveVendor` + `ResolveProvider` edit (service, transform)

**Analog:** `resolveImage`, same file, lines 681-704 — a byte-identical structural copy is the recommended shape (per RESEARCH.md Pattern 1 / Open Question 1).

**The exact copy target:**
```go
// Source: internal/controller/dispatch_helpers.go:681-704
func resolveImage(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) string {
	key := levelOverrideKey(level)
	var levelCfg *tideprojectv1alpha3.LevelConfig
	if project != nil {
		switch key {
		case "milestone":
			levelCfg = project.Spec.Subagent.Levels.Milestone
		case "phase":
			levelCfg = project.Spec.Subagent.Levels.Phase
		case "plan":
			levelCfg = project.Spec.Subagent.Levels.Plan
		case "task":
			levelCfg = project.Spec.Subagent.Levels.Task
		}
	}
	switch {
	case levelCfg != nil && levelCfg.Image != "":
		return levelCfg.Image
	case project != nil && project.Spec.Subagent.Image != "":
		return project.Spec.Subagent.Image
	default:
		return helmDefaults.Image
	}
}
```
`resolveVendor` substitutes `.Vendor` for `.Image` throughout, and the `default:` branch becomes `helmDefaults.Vendor` with an additional fallback to the compiled literal `"anthropic"` when `helmDefaults.Vendor == ""` (D-02's "byte-identical" requirement — `ProviderDefaults.Image` has no compiled fallback today because an empty image is a surfaced config error, but Vendor MUST NOT regress existing Projects to a config error).

**Call site to edit** (the ONE hardcode this phase removes):
```go
// Source: internal/controller/dispatch_helpers.go:379-383 (end of ResolveProvider)
return pkgdispatch.ProviderSpec{
    Vendor: "anthropic",   // ← replace with resolveVendor(project, level, helmDefaults)
    Model:  model,
    Params: params,
}
```

**`ProviderDefaults` struct to extend** (mirrors the existing `Image`/`Models` fields, :148-170):
```go
// Source: internal/controller/dispatch_helpers.go:148-170
type ProviderDefaults struct {
	Image string
	Models map[string]string
	AgentName string
	AgentEmail string
	// ADD: Vendor string (chart default) + PerLevelVendors map[string]string
	// (mirrors Models exactly) — see cmd/manager/env.go pattern below.
}
```

---

### `internal/controller/{task_controller.go:2401, plan_controller.go:1271, level_verify.go:410}` — the three inline sites (controller, request-response)

**Analog:** each other — all three are structurally identical inline `pkgdispatch.ProviderSpec{...}` literals inside a verifier-dispatch `EnvelopeIn` construction.

**Current shape (task_controller.go:2400-2403, byte-identical in the other two files):**
```go
// Source: internal/controller/task_controller.go:2400-2403
Provider: pkgdispatch.ProviderSpec{
    Vendor: "langgraph",
    Model:  resolveVerifierModel(project, "task", r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults),
},
```
Per D-07/D-08, this becomes a call through generalized resolution carrying the REAL provider entity (e.g. `resolveVendor(project, "task", r.Deps.HelmProviderDefaults)` or a new `resolveVerifierVendor` mirroring `resolveVerifierModel`'s own chart-tier-then-fallback shape at :491-496):
```go
// Source: internal/controller/dispatch_helpers.go:491-496 — the exact shape to mirror
// for a new resolveVerifierVendor(project, level, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string
func resolveVerifierModel(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if chartDefaults.Model != "" {
		return chartDefaults.Model
	}
	return ResolveProvider(project, level, helmDefaults).Model
}
```

---

### `internal/controller/unsupported_vendor.go` (NEW) — bidirectional condition (controller, event-driven)

**Analog:** `internal/controller/budget_blocked.go` (full file, 116 lines) — the exact shape D-06 calls for: "recognized-but-not-enabled vendor at resolution → benign park + explicit condition... re-resolves when the Project is edited... never sticky-Failed."

**Set/clear pair to mirror verbatim (substituting Vendor semantics for Budget):**
```go
// Source: internal/controller/budget_blocked.go:50-116 (full set/check/clear triad)
func checkBudgetBlocked(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
}

func setBudgetBlockedIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, reservedCents int64) error {
	if project == nil {
		return nil
	}
	capExceeded := budget.IsCapExceeded(project)
	if capExceeded {
		existing := meta.FindStatusCondition(project.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
		if existing != nil && existing.Status == metav1.ConditionTrue {
			return nil // idempotent
		}
		patch := client.MergeFrom(project.DeepCopy())
		meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
			Type:               tideprojectv1alpha3.ConditionBudgetBlocked,
			Status:             metav1.ConditionTrue,
			Reason:             tideprojectv1alpha3.ReasonBudgetCapReached,
			Message:            fmt.Sprintf("Cost spent %d cents (+ %d reserved) exceeds cap %d cents; dispatch halted project-wide", ...),
			LastTransitionTime: metav1.Now(),
		})
		return c.Status().Patch(ctx, project, patch)
	}
	// Cap NOT exceeded — clear the condition if currently True.
	existing := meta.FindStatusCondition(project.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return nil
	}
	patch := client.MergeFrom(project.DeepCopy())
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetBlocked,
		Status:             metav1.ConditionFalse,
		Reason:             tideprojectv1alpha3.ReasonBudgetCapCleared,
		Message:            "Budget cap is no longer exceeded; dispatch resumed.",
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, project, patch)
}
```
The `UnsupportedVendor` equivalent is set on the DISPATCHING CR (per D-06/RESEARCH Open Question 2 — planner's discretion whether project-wide or per-object; research recommends per-object, NOT a `checkDispatchHolds` project-wide entry), reason `UnsupportedVendor`, checked before Job dispatch instead of before the budget check, and cleared the next reconcile once the vendor resolves to something in the enabled-vendor registry.

---

### `internal/controller/unsupported_vendor_test.go` (NEW) — test coverage (test)

**Analog:** `internal/controller/budget_blocked_test.go` (full file, 238 lines) — covers set/idempotent/clear/nil in that exact order; copy the `fakeSchemeWithAll(t)` + `fake.NewClientBuilder().WithStatusSubresource(...)` harness shape verbatim (see e.g. `TestSetBudgetBlockedIfNeeded_SetsCondition`, `_Idempotent`, `_CapRaised_ClearsCondition`, `_NilProject_NoOp` — four test shapes to mirror one-for-one).

---

### `pkg/dispatch/vendor_capabilities.go` — re-key `SelfInstruments` (utility, transform)

**Analog:** self — the existing default-safe switch shape stays, only the KEY changes from vendor string to image string.

**Current (to be re-keyed per D-03/Pitfall 2):**
```go
// Source: pkg/dispatch/vendor_capabilities.go:38-47
func SelfInstruments(vendor string) bool {
	switch vendor {
	case "langgraph":
		return true // self-instruments via openinference-instrumentation-langchain; reporter skips events.jsonl synthesis
	case "anthropic", "openai", "google", "xai", "opencode":
		return false // CLI/wrapper-shimmed — no in-process OTel SDK
	default:
		return false // fail-closed: unknown vendor never skips synthesis
	}
}
```
Re-key the parameter to an image string (or delegate to the new `vendor_registry.go` companion for an "image implies langgraph framework" lookup) — the default-safe polarity (`false` = synthesize, never silently `true`) is the ONE invariant that must survive the re-key unchanged; the existing doc comment (:17-30) already states this discipline and should be preserved nearly verbatim, only correcting "vendor" → "image"/"framework" language.

**Its pinned test to update:**
```go
// Source: pkg/dispatch/vendor_capabilities_test.go:52-56 — MUST be rewritten, not deleted
func TestSelfInstruments_LangGraphTrue(t *testing.T) {
	if !SelfInstruments("langgraph") {
		t.Error(`SelfInstruments("langgraph") = false, want true (self-instruments via openinference-instrumentation-langchain)`)
	}
}
```
becomes an image-keyed assertion (e.g. `SelfInstruments("ghcr.io/jsquirrelz/tide-langgraph-verifier:...")`), while `TestSelfInstruments_KnownVendorsDefaultFalse` (:26-32) and `TestSelfInstruments_UnknownVendorDefaultsFalse` (:39-46) keep their default-safe assertions but against image-shaped inputs.

**6 call sites to update** (per RESEARCH Pitfall 2 — all currently `SelfInstruments(ResolveProvider(...).Vendor)`, must become `SelfInstruments(resolveImage(...))`): `project_controller.go:1991`, `milestone_controller.go:700`, `phase_controller.go:651`, `plan_controller.go:749`, `task_controller.go:1299`.

---

### `pkg/dispatch/vendor_registry.go` (NEW) — compiled enabled-vendor registry (config/utility, transform)

**Analog:** `pkg/dispatch/verify_defaults.go`'s `verifyLevelKeys` closed-set map (:46-52) — the closest existing "compiled closed-keyspace lookup with a validating error path" precedent in this package; combine with `vendor_capabilities.go`'s default-safe switch shape (fail toward the safe/visible outcome).

**Closed-set map shape to mirror:**
```go
// Source: pkg/dispatch/verify_defaults.go:42-52
var verifyLevelKeys = map[string]bool{
	"task":      true,
	"plan":      true,
	"phase":     true,
	"milestone": true,
	"project":   true,
}
```
D-05's two-tier distinction (recognized ≠ enabled) means TWO such sets are needed: a broader "recognized" set seeding the CEL enum (anthropic, openai, amazon, google, xai — CONTEXT.md Claude's Discretion) and a narrower "enabled" set gating actual dispatch (`{"anthropic"}` only, per D-05/A4, until Phase 65 PROV-03 adds openai). Recommend two exported functions (`IsRecognizedVendor(v string) bool`, `IsEnabledVendor(v string) bool`) rather than exposing the maps directly, matching `verifyLevelKeys`'s access-via-function convention used by `ParseVerifyLevelDefaults`.

---

### `api/v1alpha3/project_types.go` — `Vendor` field + CEL enum (model/schema)

**Analog:** `ProviderConfig.Name`'s existing single-value enum (:101-105) is the WORKING PRECEDENT for `+kubebuilder:validation:Enum` on a vendor-shaped string field in this exact file — extend its enum membership rather than inventing new CEL syntax:
```go
// Source: api/v1alpha3/project_types.go:101-105
type ProviderConfig struct {
	// Name is the provider identifier (only "anthropic" is supported in v1).
	// +kubebuilder:validation:Enum=anthropic
	Name string `json:"name"`
	...
}
```
`SubagentConfig`/`LevelConfig` gain a `Vendor` field mirroring the existing `Model` field exactly (both are `string`, `json:"...,omitempty"`, `+optional`):
```go
// Source: api/v1alpha3/project_types.go:180-194 (SubagentConfig) and :222-239 (LevelConfig)
type SubagentConfig struct {
	Image string `json:"image,omitempty"`
	Model string `json:"model,omitempty"`
	// ADD: Vendor string `json:"vendor,omitempty"` with
	// +kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai
	Levels LevelOverrides `json:"levels,omitempty"`
}

type LevelConfig struct {
	Model string `json:"model,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Image override is schema-present-but-not-enforced in v1.0 (deferred...)  ← STALE per D-03, fix this comment
	Image string `json:"image,omitempty"`
	// ADD: Vendor string `json:"vendor,omitempty"` with the same CEL enum
}
```
The `LevelConfig.Image` doc comment (:233-236, "schema-present-but-not-enforced... deferred to v1.x") is stale (v1.0.1 Phase 13 activated it) and must be corrected in the same commit as the Vendor field addition since both touch this struct.

---

### `internal/dispatch/podjob/jobspec.go` — OTLP env wiring on `BuildOptions` (service, request-response/transform)

**Analog (cross-file, the exact env-block shape to port):** `internal/controller/reporter_jobspec.go:363-396` — endpoint + hardcoded batch-cap literal + optional secretKeyRef-sourced headers.

```go
// Source: internal/controller/reporter_jobspec.go:373-396
var env []corev1.EnvVar
if opts.OTLPEndpoint != "" {
	env = []corev1.EnvVar{
		{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Value: opts.OTLPEndpoint},
		{Name: "OTEL_BSP_MAX_EXPORT_BATCH_SIZE", Value: "6"},
	}
	if opts.OTLPHeadersSecret != "" {
		optionalTrue := true
		env = append(env, corev1.EnvVar{
			Name: ReporterOTLPHeadersSecretKey,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: opts.OTLPHeadersSecret},
					Key:                  ReporterOTLPHeadersSecretKey,
					Optional:             &optionalTrue,
				},
			},
		})
	}
}
```

**In-file convention to follow for where in `BuildJobSpec` to splice it in** (the conditional-append shape every other optional env var in this file already uses):
```go
// Source: internal/dispatch/podjob/jobspec.go:516-543 — the exact append-if-non-empty
// convention (PricingOverridesJSON, GateCommand, TraceParent) the new OTLP fields join
if opts.PricingOverridesJSON != "" {
	subagentEnv = append(subagentEnv, corev1.EnvVar{
		Name:  "TIDE_PRICING_OVERRIDES_JSON",
		Value: opts.PricingOverridesJSON,
	})
}
if opts.GateCommand != "" {
	subagentEnv = append(subagentEnv, corev1.EnvVar{
		Name:  "TIDE_GATE_COMMAND",
		Value: opts.GateCommand,
	})
}
if opts.TraceParent != "" {
	subagentEnv = append(subagentEnv, corev1.EnvVar{
		Name:  "TRACEPARENT",
		Value: opts.TraceParent,
	})
}
// ADD: identical shape for opts.OTLPEndpoint / opts.OTLPHeadersSecret, reusing
// reporter_jobspec.go's ReporterOTLPHeadersSecretKey constant + Optional:true pattern.
```

**`BuildOptions` struct fields to add** (mirrors the doc-comment style of every existing field, e.g. `GateCommand` at :206-215): add `OTLPEndpoint string` and `OTLPHeadersSecret string` with a doc comment citing D-11 and noting this Job type (long-running verifier/subagent) never had this wiring before — a NEW plumbing addition, not a toggle (RESEARCH Pitfall 5).

---

### `charts/tide/values.yaml` — vendor chart config (config)

**Analog:** the existing `subagent` block (:261-325), specifically the `defaults`/`levels`/`verify` three-tier shape already carrying `model`:
```yaml
# Source: charts/tide/values.yaml:261-325
subagent:
  defaults:
    image: ghcr.io/jsquirrelz/tide-claude-subagent
    model: claude-sonnet-4-6
    # ADD: vendor: anthropic
  levels:
    milestone:
      model: claude-opus-4-8
      # ADD: vendor: anthropic  (per-level, optional)
    ...
  verify:
    model: ""
    posture: auto
    # ADD: vendor: ""  (TIDE_VERIFIER_VENDOR — D-08's own vendor knob)
    levels:
      task:
        enabled: true
        maxIterations: 3
        onExhaustion: requireApproval
      ...
```
Follow the same comment-block discipline immediately above the `subagent:` key (:231-260) — it documents the FULL precedence chain in prose before the YAML; extend that prose block to include the Vendor axis rather than leaving it undocumented.

---

### `cmd/manager/env.go` — `resolvePerLevelVendors` (config/utility)

**Analog:** `resolvePerLevelModels`, same file, lines 61-86 — exact structural copy.

```go
// Source: cmd/manager/env.go:79-86
func resolvePerLevelModels() map[string]string {
	return map[string]string{
		"milestone": envOrDefault("TIDE_DEFAULT_MODEL_MILESTONE", "claude-opus-4-8"),
		"phase":     envOrDefault("TIDE_DEFAULT_MODEL_PHASE", "claude-sonnet-4-6"),
		"plan":      envOrDefault("TIDE_DEFAULT_MODEL_PLAN", "claude-sonnet-4-6"),
		"task":      envOrDefault("TIDE_DEFAULT_MODEL_TASK", "claude-haiku-4-5"),
	}
}
```
`resolvePerLevelVendors` substitutes `TIDE_DEFAULT_VENDOR_{MILESTONE,PHASE,PLAN,TASK}` env var names and the compiled fallback `"anthropic"` for all four levels (D-02's flat fallback — no per-level vendor differs by default, unlike models). Wire the result into `tideHelmProviderDefaults` (:97-110) exactly where `Models: resolvePerLevelModels()` is assigned today.

---

### `cmd/manager/main.go` — vendor wiring + fail-closed validation (config/wiring)

**Analog for the fail-closed startup validation (D-05 tier 2):**
```go
// Source: cmd/manager/main.go:267-274 — the exact shape to mirror for
// TIDE_DEFAULT_VENDOR_*/TIDE_VERIFIER_VENDOR validation
verifyLevelDefaults, err := pkgdispatch.ParseVerifyLevelDefaults(verifyLevelsJSON)
if err != nil {
	fmt.Fprintf(os.Stderr, "invalid --verify-levels-json: %v\n", err)
	os.Exit(1)
}
```
And the validating function itself to mirror (closed-keyspace, explicit per-field error strings):
```go
// Source: pkg/dispatch/verify_defaults.go:76-106 (ParseVerifyLevelDefaults) — the
// exact "reject with the offending value named" discipline for a new
// ValidateVendor(v string) error in vendor_registry.go, called at manager startup
// for every chart-supplied vendor value (TIDE_DEFAULT_VENDOR_*, TIDE_VERIFIER_VENDOR)
for level, d := range raw {
	if !verifyLevelKeys[level] {
		return nil, fmt.Errorf("verify level defaults: unknown level %q (must be one of task|plan|phase|milestone|project)", level)
	}
	...
}
```

**Dual-wiring call site (RESEARCH Pitfall 4 — touch BOTH Deps structs from the SAME construction site):**
```go
// Source: cmd/manager/main.go:279-283 (VerifyDefaults) and :479-500 (plannerDeps assignment)
verifyDefaults := controller.VerifyDefaults{
	Image:  verifierImage,
	Model:  verifierModel,
	Levels: verifyLevelDefaults,
	// ADD: Vendor: verifierVendor (new TIDE_VERIFIER_VENDOR env, D-08)
}
...
plannerDeps := controller.PlannerReconcilerDeps{
	...
	VerifyDefaults: verifyDefaults, // ← SAME instance TaskReconcilerDeps.VerifyDefaults gets at :594 — grep BOTH assignment sites when adding the Vendor field
}
```

---

### `internal/controller/dispatch_helpers_test.go` — `TestResolveVendor_*` (test)

**Analog:** `TestResolveImage_*`, lines 187-269 — six table tests to mirror one-for-one (`_LevelWins`, `_ProjectDefaultWinsOverHelm`, `_HelmDefaultFallback`, `_NilProject_ReturnsHelmDefault`, `_LevelConfigPresentImageEmpty_FallsThrough`, `_ProjectLevel_NoLevelTier`):
```go
// Source: internal/controller/dispatch_helpers_test.go:187-202 — the exact shape,
// substitute Image→Vendor and ghcr.io/... literals→"anthropic"/"openai"/etc.
func TestResolveImage_LevelWins(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-default",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Image: "ghcr.io/level-override"},
				},
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "plan", defaults); got != "ghcr.io/level-override" {
		t.Errorf("resolveImage = %q, want %q (level override wins)", got, "ghcr.io/level-override")
	}
}
```
Also add a `TestResolveVendor_EmptyEverywhere_ReturnsCompiledAnthropicFallback` case with no direct `resolveImage` analog (Vendor has a compiled fallback; Image does not) — this is the one test shape genuinely new to this axis.

---

### `pkg/dispatch/testdata/message_redaction_golden.json` (NEW) + Go/Python consumer tests — the D-10 shared golden fixture

**Analog:** `pkg/dispatch/testdata/gate_decision_golden.json` + its two consumers — this is the EXACT precedent CONTEXT.md D-10 names explicitly ("the exact house pattern verdict.py and RunEvidence already follow").

**Fixture shape to mirror** (a plain, self-describing JSON document, not wrapped in test-framework boilerplate):
```json
// Source: pkg/dispatch/testdata/gate_decision_golden.json (full file, 20 lines)
{
  "verdict": "REPAIRABLE",
  "summary": "Two deviations found: a missing null check and a stale doc comment.",
  "findings": [ ... ]
}
```
The new `message_redaction_golden.json` should carry a small set of representative input strings (containing at least one of each of the 6 secret patterns from `internal/harness/redact/patterns.go`, plus one over-32KiB string to exercise truncation) paired with their expected redacted+truncated output — a `{"cases": [{"input": "...", "expected": "..."}, ...]}` shape is reasonable; exact schema is Claude's Discretion but MUST be consumable identically by both a Go `[]byte`/`string` test and a Python `str` test (no language-specific types in the fixture itself).

**Go consumer to mirror:**
```go
// Source: pkg/dispatch/verdict_test.go:25-46 (TestGateDecision_GoldenFixtureRoundTrip)
func TestGateDecision_GoldenFixtureRoundTrip(t *testing.T) {
	golden, err := os.ReadFile("testdata/gate_decision_golden.json")
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}
	var decoded GateDecision
	if err := json.Unmarshal(golden, &decoded); err != nil {
		t.Fatalf("unmarshal golden fixture: %v", err)
	}
	// ... field-by-field assertions, NOT a byte-for-byte marshal-compare
	// (Go/Python serializer key order is not guaranteed to match).
}
```
Place the new `TestRedactTruncateGolden` in `internal/reporter/tracesynth_test.go` (calls the existing unexported `redactTruncate`, same package) reading `../../pkg/dispatch/testdata/message_redaction_golden.json`.

**Python consumer to mirror:**
```python
# Source: cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py:24-41
def test_golden_fixture_round_trip() -> None:
    golden_bytes = GOLDEN_FIXTURE.read_bytes()
    decoded = verdict.GateDecision.model_validate_json(golden_bytes)
    assert decoded.verdict == verdict.Verdict.REPAIRABLE
    ...
```
And the fixture-path resolution helper to reuse verbatim:
```python
# Source: cmd/tide-langgraph-verifier/verifier/tests/conftest.py:23-45
def _repo_root() -> Path:
    here = Path(__file__).resolve()
    for parent in here.parents:
        if (parent / "go.mod").exists():
            return parent
    raise RuntimeError(f"could not locate repo root (no go.mod found above {here})")

GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "gate_decision_golden.json"
# ADD: MESSAGE_REDACTION_GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "message_redaction_golden.json"
```

---

### `cmd/tide-langgraph-verifier/requirements.in` — 4 new pins (config)

**Analog:** self — the existing patch-exact pin block (18 lines total):
```
# Source: cmd/tide-langgraph-verifier/requirements.in:12-18
langgraph==1.2.9
langchain==1.3.14
langchain-anthropic==1.4.8
langchain-core==1.4.9
anthropic==0.117.0
pydantic==2.13.4
httpx==0.28.1
```
Append (patch-exact, verified live against PyPI per RESEARCH.md §Standard Stack): `openinference-instrumentation-langchain==0.1.67`, `opentelemetry-sdk==1.44.0`, `opentelemetry-api==1.44.0`, `opentelemetry-exporter-otlp-proto-grpc==1.44.0`. Every line MUST match `^[A-Za-z0-9_.-]+==[0-9][0-9A-Za-z.-]*$` — `make verify-langgraph-pins` greps this exactly (Pitfall 8). Also update the stale header comment (:6-11) that currently says instrumentation is explicitly OUT of this file's scope ("Pitfall E / D-02... Adding either now risks double-span emission") — that comment is now obsolete, this phase is exactly when it lands.

---

### `cmd/tide-langgraph-verifier/Dockerfile` — COPY + smoke-test extension (config, file-I/O)

**Analog:** self — the existing explicit per-file COPY list (:45-51) and the build-time import smoke test (:68).
```dockerfile
# Source: cmd/tide-langgraph-verifier/Dockerfile:45-51
COPY cmd/tide-langgraph-verifier/verifier/__init__.py \
     cmd/tide-langgraph-verifier/verifier/__main__.py \
     cmd/tide-langgraph-verifier/verifier/envelope.py \
     cmd/tide-langgraph-verifier/verifier/tools.py \
     cmd/tide-langgraph-verifier/verifier/agent.py \
     cmd/tide-langgraph-verifier/verifier/verdict.py \
     /app/verifier/
```
Add `cmd/tide-langgraph-verifier/verifier/tracing.py \` and `cmd/tide-langgraph-verifier/verifier/redact.py \` to this list (Pitfall 7 — omitting them here builds successfully but `ImportError`s at container runtime with no build-time signal).
```dockerfile
# Source: cmd/tide-langgraph-verifier/Dockerfile:68
RUN cd / && python -c "import verifier, verifier.__main__"
```
Extend to `import verifier, verifier.__main__, verifier.tracing, verifier.redact` in the same commit — this is the guard that turns a packaging break into a build failure instead of a live-pod crash.

---

### `cmd/tide-langgraph-verifier/verifier/tracing.py` (NEW) — instrumentor + redaction exporter (service/middleware)

**Analog (cross-language, D-10's locked ordering and constants — port verbatim, do not re-derive):**
```go
// Source: internal/reporter/tracesynth.go:56-75, 474-482 — the redact-then-truncate
// chokepoint semantics and size constants to mirror exactly
const maxMessageContentBytes = 32 * 1024   // per-message truncation floor
const maxSpanPayloadBytes = 512 * 1024     // whole-span secondary backstop
const truncationHalf = maxMessageContentBytes / 2

func redactTruncate(s string) string {
	redacted := redact.String(s)          // redact FIRST
	return truncateHeadTail(redacted, maxMessageContentBytes)  // truncate SECOND — D-09 locked order
}
```
```go
// Source: internal/reporter/tracesynth.go:534-567 (boundedSpanAttrs) — the joint
// whole-span budget degrade logic to port ("larger side degrades to role-only first")
func boundedSpanAttrs(inputMsgs, outputMsgs []otelai.Message) (...) {
	inBounded, inTotal := boundMessages(inputMsgs)
	outBounded, outTotal := boundMessages(outputMsgs)
	if inTotal+outTotal > maxSpanPayloadBytes {
		if inTotal >= outTotal {
			inBounded, inTotal = roleOnlyMessages(inputMsgs), 0
			inputDegraded = true
		} else {
			outBounded, outTotal = roleOnlyMessages(outputMsgs), 0
			outputDegraded = true
		}
	}
	// second pass if still over budget — degrade the other side too
	...
}
```
No existing Python file in this repo implements a span-export wrapper — RESEARCH.md's own Code Examples section (§"Registering the instrumentor + redaction-wrapped exporter") is the closest available draft shape (an `Exporter.export()` override, NOT `SpanProcessor.on_end` — see Anti-Patterns) and should be read directly (54-RESEARCH.md lines 471-522) rather than re-derived. TRACEPARENT extraction mirrors the OTel-standard `TraceContextTextMapPropagator` pattern also cited there.

---

### `cmd/tide-langgraph-verifier/verifier/redact.py` (NEW) — secret pattern port (utility)

**Analog:** `internal/harness/redact/patterns.go` (full file, 45 lines) + `internal/harness/redact/redact.go`'s `String()` function (:118-124) — port character-for-character, this is D-09/RESEARCH's explicit "do not re-derive" instruction.

```go
// Source: internal/harness/redact/patterns.go:38-45 — port these 6 patterns verbatim
var SecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`sk-ant-api03-[A-Za-z0-9\-_]{20,}`),
	regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`gh[ps]_[A-Za-z0-9]{36}`),
	regexp.MustCompile(`xox[abp]-[A-Za-z0-9\-]+`),
	regexp.MustCompile(`AKIA[A-Z0-9]{16}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+`),
}
```
```go
// Source: internal/harness/redact/redact.go:118-124 — the single-pass in-memory
// entrypoint to mirror as redact.string(s: str) -> str in Python
func String(s string) string {
	b := []byte(s)
	for _, re := range SecretPatterns {
		b = re.ReplaceAll(b, []byte("[REDACTED]"))
	}
	return string(b)
}
```
Python's `re` module patterns should be the exact same regex source strings (Python and Go regex syntax are compatible for all 6 of these patterns — no lookaheads/backreferences used).

---

### `cmd/tide-langgraph-verifier/verifier/__main__.py` — `tracing.setup()` call + `SUPPORTED_VENDOR` re-key (controller, request-response)

**Analog:** self — the existing entrypoint structure.

**The sentinel that MUST change (Pitfall 1 — a REQUIRED change, not optional):**
```python
# Source: cmd/tide-langgraph-verifier/verifier/__main__.py:36-40, :188-193
SUPPORTED_VENDOR = "langgraph"
...
if env.provider_vendor != SUPPORTED_VENDOR:
    return _fail(
        resolved_in_path, stub_path,
        f"unsupported-vendor: expected {SUPPORTED_VENDOR!r}, got {env.provider_vendor!r}",
    )
```
Per D-01/D-03/Pitfall 1: once the Go side sends the REAL vendor (`"anthropic"`) instead of `"langgraph"`, this check as-written will `_fail()` every live dispatch. Either re-key `SUPPORTED_VENDOR` to the enabled-vendor set, or drop the check entirely (the image itself is now the framework selector per D-03 — RESEARCH's recommended option (b), since the envelope's `Role`/`Level` fields plus the image tag are already sufficient proof of correct routing).

**Where `tracing.setup()` is called** — mirror the `main()` function's existing "resolve config, then act" ordering (:178-208): call it once, early, before `build_model`/`run_agent_fn` — i.e. right after `envelope.read_envelope_in` succeeds, using an OTLP endpoint value the envelope or env carries (D-11: `OTEL_EXPORTER_OTLP_ENDPOINT` is a pod env var, read the same way the manager's own `otelinit` reads it, not something the envelope needs to carry).

---

### `cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py` (NEW) — instrumentor + redaction tests (test)

**Analog:** `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py` (golden-fixture consumer shape, full pattern above) + `conftest.py`'s fixture-path-resolution convention (:23-45). Also worth reading `test_findings_artifact.py` (grepped this session for its own golden-fixture cross-reference) for the "write vs. compare" test shape if `test_tracing.py` needs to prove the redaction wrapper's OUTPUT rather than just round-trip an input.

## Shared Patterns

### Three-tier precedence resolver (the house pattern)
**Source:** `internal/controller/dispatch_helpers.go` — `resolveImage` (:681-704), `resolveVerifierModel` (:491-496), `resolvePerLevelModels`/`tideHelmProviderDefaults` (`cmd/manager/env.go` :79-110)
**Apply to:** `resolveVendor`, `resolvePerLevelVendors`, and (if the verify-tier gets its own precedence — D-08) a `resolveVerifierVendor`. Every one of these is: authored per-level CRD override → Project-level default → chart/Helm env default → compiled fallback (Vendor's fallback is `"anthropic"`; Image has none — this is the ONE structural divergence to keep in mind, not a template to copy blindly).

### Bidirectional set/clear condition
**Source:** `internal/controller/budget_blocked.go` (full file) + `internal/controller/budget_blocked_test.go` (full file)
**Apply to:** `internal/controller/unsupported_vendor.go` — set True on config-error, clear False on operator fix, idempotent on repeat calls, nil-project-safe, never terminal/Failed.

### OTLP endpoint/headers-secret Job-env wiring
**Source:** `internal/controller/reporter_jobspec.go:363-396` (the reporter Job's existing implementation)
**Apply to:** `internal/dispatch/podjob/jobspec.go`'s `BuildOptions`/`BuildJobSpec` (new plumbing, D-11) — same three elements every time: `OTEL_EXPORTER_OTLP_ENDPOINT` (plain value), `OTEL_BSP_MAX_EXPORT_BATCH_SIZE=6` (hardcoded literal, not a Helm value), and an `Optional: true` `secretKeyRef` for headers that degrades to unauthenticated export rather than blocking dispatch.

### Redact-before-truncate chokepoint (D-09/D-10, Go↔Python mirror)
**Source:** `internal/reporter/tracesynth.go:56-75, 455-482, 534-567` (constants, `truncateHeadTail`, `redactTruncate`, `boundedSpanAttrs`) + `internal/harness/redact/patterns.go` (the 6 regex patterns) + `internal/harness/redact/redact.go:104-124` (`String`)
**Apply to:** `cmd/tide-langgraph-verifier/verifier/redact.py` + `verifier/tracing.py`'s exporter wrapper — locked ordering (redact FIRST, truncate SECOND), identical byte constants (32 KiB/message, 512 KiB/span), identical degrade-to-role-only-first logic when the joint span budget is exceeded.

### Shared Go↔Python golden fixture, value-equivalence not byte-compare
**Source:** `pkg/dispatch/testdata/gate_decision_golden.json` + `pkg/dispatch/verdict_test.go:25-56` + `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py:24-47` + `conftest.py:41-45`
**Apply to:** `pkg/dispatch/testdata/message_redaction_golden.json` + `internal/reporter/tracesynth_test.go`'s new `TestRedactTruncateGolden` + `verifier/tests/test_tracing.py`'s golden-fixture test. Both language sides read the SAME file from `pkg/dispatch/testdata/`; assertions compare decoded/computed VALUES, never raw re-serialized bytes (key order is not cross-language-stable).

### Fail-closed chart-config startup validation
**Source:** `pkg/dispatch/verify_defaults.go:64-106` (`ParseVerifyLevelDefaults`) + its call site `cmd/manager/main.go:267-274`
**Apply to:** a new `ValidateVendor`/`IsRecognizedVendor` check called at manager startup against every chart-supplied `TIDE_DEFAULT_VENDOR_*`/`TIDE_VERIFIER_VENDOR` value — closed keyspace, explicit per-field error string naming the offending value, `os.Exit(1)` on failure (D-05 tier 2).

### CEL enum on a vendor-shaped CRD string field
**Source:** `api/v1alpha3/project_types.go:101-105` (`ProviderConfig.Name`, `+kubebuilder:validation:Enum=anthropic`)
**Apply to:** the new `Vendor` fields on `SubagentConfig`/`LevelConfig` — same annotation mechanism, broader enum membership (`anthropic;openai;amazon;google;xai`, per CONTEXT.md Claude's Discretion) so Phase 65 enabling openai needs no schema bump (recognized ≠ enabled, per D-05).

### Dual-Deps wiring discipline (avoid the "one tier silently loses config" bug class)
**Source:** `cmd/manager/main.go:275-283` (comment explicitly names this risk) + the `plannerDeps`/`TaskReconcilerDeps` construction sites (:479-500, :594)
**Apply to:** every new vendor-config field added to `ProviderDefaults`/`VerifyDefaults` — grep for EVERY existing `HelmProviderDefaults`/`VerifyDefaults` assignment site and confirm the new field reaches all of them from the SAME construction site (RESEARCH Pitfall 4).

## No Analog Found

| File | Role | Data Flow | Reason |
|------|------|-----------|--------|
| `cmd/tide-langgraph-verifier/verifier/tracing.py` (the `RedactingOTLPSpanExporter.export()` override specifically) | service/middleware | streaming | No prior Python file in this repo wraps an OTel exporter — RESEARCH.md's own synthesized Code Example (54-RESEARCH.md lines 471-522, cross-referencing OpenInference's own JS-package documented pattern) is the best available draft; treat it as a starting shape to validate against the pinned `opentelemetry-sdk==1.44.0`'s actual mutability semantics (RESEARCH Assumption A2 flags this as MEDIUM-confidence — write a small spike test before committing to the `span._attributes` mutation approach) |
| `pkg/dispatch/vendor_registry.go` (the specific "image implies self-instrumenting framework" derivation, D-03/Pattern 3) | config/utility | transform | RESEARCH's own Assumption A1 states no existing "image → capability" registry pattern was found in the codebase to copy verbatim; the closed-keyspace map shape (`verifyLevelKeys`) is the nearest structural precedent but the KEY (image ref, potentially digest-qualified) is a different shape than any existing closed-set key (level name, vendor name) — planner discretion on exact matching mechanism (substring vs. compiled registry vs. `resolveImage` delegation), constrained only by default-safe-false-on-unknown (D-03) |

## Metadata

**Analog search scope:** `internal/controller/`, `pkg/dispatch/`, `internal/dispatch/podjob/`, `internal/reporter/`, `internal/harness/redact/`, `api/v1alpha3/`, `cmd/manager/`, `charts/tide/`, `cmd/tide-langgraph-verifier/` (Go + Python)
**Files scanned:** 24 target files classified; ~20 additional codebase files read directly this session to extract analogs (dispatch_helpers.go, budget_blocked.go + test, reporter_jobspec.go, podjob/jobspec.go, tracesynth.go, redact/{patterns,redact}.go, vendor_capabilities.go + test, provider.go, verdict.go + test, verify_defaults.go, project_types.go, values.yaml, cmd/manager/{env,main}.go + env_test.go, dispatch_helpers_test.go, task_controller.go/plan_controller.go/level_verify.go inline sites, tide-langgraph-verifier/{__main__.py, Dockerfile, requirements.in}, verifier/tests/{conftest.py, test_verdict.py})
**Pattern extraction date:** 2026-07-21
