/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha3

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SecretRefs retains the obsolete credential shape for actionable admission errors.
// Deprecated: use providerSecretRef/providers[].secretRef and git.credsSecretRef.
// +kubebuilder:validation:XValidation:rule="!has(self.anthropicAPIKey) || size(self.anthropicAPIKey) == 0",message="secretRefs.anthropicAPIKey is obsolete; use spec.providerSecretRef or spec.providers[].secretRef"
// +kubebuilder:validation:XValidation:rule="!has(self.gitCredentials) || size(self.gitCredentials) == 0",message="secretRefs.gitCredentials is obsolete; use spec.git.credsSecretRef"
type SecretRefs struct {
	// AnthropicAPIKey is the Secret name carrying the LLM API key.
	// +optional
	AnthropicAPIKey string `json:"anthropicAPIKey,omitempty"`
	// GitCredentials is the Secret name carrying git push credentials (PAT or SSH key).
	// +optional
	GitCredentials string `json:"gitCredentials,omitempty"`
}

// GatePolicy is one of "auto" | "approve" | "pause" — per-level human gate.
// Phase 1 ships the field shape; Phase 4 consumes.
// +kubebuilder:validation:Enum=auto;approve;pause
type GatePolicy string

// Gates declares per-level gate policy. Phase 1 ships field; Phase 4 wires.
type Gates struct {
	// +optional
	Milestone GatePolicy `json:"milestone,omitempty"`
	// +optional
	Phase GatePolicy `json:"phase,omitempty"`
	// +optional
	Plan GatePolicy `json:"plan,omitempty"`
	// +optional
	Task GatePolicy `json:"task,omitempty"`
	// +optional
	PauseBetweenWaves bool `json:"pauseBetweenWaves,omitempty"`
}

// VerificationDefaults declares per-level default verification contracts
// (Phase 52 D-01), mirroring Gates' per-level shape exactly. Resolution
// precedence is Task > Plan > Project (ResolveLoopPolicy): an explicit
// contract on the level's own spec (Task.Spec.Verification/
// Plan.Spec.Verification) wins; otherwise the matching field here applies;
// otherwise the stage is off (no contract → no verifier dispatch, today's
// behavior). Fields are pointers (unlike Gates' value strings) so an absent
// default is distinguishable from an explicitly empty VerificationSpec{}.
//
// Pitfall 4 (operator/chart-authoring convention, NOT schema-enforced):
// entries here should be authored at Phase: "Draft" (or left empty), never
// "Locked". VerificationSpec's own CEL rule
// (oldSelf.phase != 'Locked' || self == oldSelf || self.phase ==
// 'Superseded', task_types.go:90) is type-attached and therefore applies
// verbatim to these Project-level defaults too — a Locked default cannot
// later be edited without the Locked->Superseded dance. Flagged explicitly
// for Phase 53's chart-default authoring so the "off on in-place upgrade"
// posture doesn't accidentally ship a Locked default that can't be toggled
// off.
type VerificationDefaults struct {
	// +optional
	Task *VerificationSpec `json:"task,omitempty"`
	// +optional
	Plan *VerificationSpec `json:"plan,omitempty"`
	// +optional
	Phase *VerificationSpec `json:"phase,omitempty"`
	// +optional
	Milestone *VerificationSpec `json:"milestone,omitempty"`
	// +optional
	Project *VerificationSpec `json:"project,omitempty"`
}

// RouteSpec is a (method, path-prefix) tuple used to extend the credproxy
// upstream allowlist for a Project (Phase 04.1 P4.2). The credproxy sidecar
// always enforces the hardcoded baseline (POST /v1/messages and
// POST /v1/messages/count_tokens); RouteSpec entries are additive extensions,
// never replacements.
type RouteSpec struct {
	// Method is the HTTP method. Currently only GET and POST are accepted.
	// +kubebuilder:validation:Enum=GET;POST
	Method string `json:"method"`

	// PathPrefix is the URL path prefix. Must start with "/v1/" — paths
	// outside the Anthropic API surface are rejected at admission.
	// +kubebuilder:validation:Pattern=`^/v1/[a-zA-Z0-9_/-]+$`
	PathPrefix string `json:"pathPrefix"`
}

// ProviderConfig configures one LLM provider (Phase 2+).
type ProviderConfig struct {
	// Name is the provider identifier ("anthropic" or "openai" — Phase 63
	// PROV-03; "amazon"/"google"/"xai" remain unsupported pending their own
	// conformance record, D-13).
	// +kubebuilder:validation:Enum=anthropic;openai
	Name string `json:"name"`

	// SecretRef is the name of a Secret in the Project's namespace whose keys
	// are injected into the credproxy sidecar's environment for THIS
	// provider (Phase 63 D-10). An omitted entry falls through to the
	// Project's singular Spec.ProviderSecretRef. The Secret's key names are
	// the provider's own env-var names (ANTHROPIC_API_KEY, OPENAI_API_KEY);
	// the existing ANTHROPIC_API_KEY key name is a preserved compatibility
	// contract that must never be renamed. Never injected into the subagent
	// container — credproxy-sidecar-only (D-C4).
	// +optional
	SecretRef string `json:"secretRef,omitempty"`

	// RequestsPerMinute optionally caps API requests per minute for this provider.
	// +optional
	RequestsPerMinute *int32 `json:"requestsPerMinute,omitempty"`

	// TokensPerMinute optionally caps token throughput per minute for this provider.
	// +optional
	TokensPerMinute *int32 `json:"tokensPerMinute,omitempty"`

	// AllowedRoutes optionally extends the hardcoded credproxy allowlist
	// (POST /v1/messages + POST /v1/messages/count_tokens) with additional
	// (method, path-prefix) tuples. Use this to grant the subagent access
	// to newly-released LLM endpoints (Files API, Search Tools, prompt
	// caching) without rebuilding the credproxy image.
	// Hardcoded safe defaults ALWAYS apply — operator additions are
	// additive, never restrictive. Admin/billing paths are rejected at
	// admission (defense in depth).
	// +optional
	AllowedRoutes []RouteSpec `json:"allowedRoutes,omitempty"`
}

// BudgetConfig declares cost/token caps for the Project (Phase 2+).
type BudgetConfig struct {
	// AbsoluteCapCents is the hard spending limit in USD cents for the project lifetime.
	// +kubebuilder:validation:Minimum=0
	AbsoluteCapCents int64 `json:"absoluteCapCents"`

	// RollingWindowCapCents caps spending over the rolling window defined by
	// BudgetStatus.WindowStart and BudgetConfig.RollingWindowDuration. When
	// the window elapses, ProjectReconciler.handleBudgetGate resets
	// CostSpentCents + TokensSpent and advances WindowStart.
	// +optional
	RollingWindowCapCents int64 `json:"rollingWindowCapCents,omitempty"`

	// RollingWindowDuration is the window length over which
	// RollingWindowCapCents applies. Default: 24h when unset. Must be >= 1h
	// to prevent inadvertent denial-of-dispatch via tiny windows.
	// Validation: enforced semantically in ProjectReconciler (metav1.Duration
	// is a struct; controller-gen Pattern markers require a string type).
	// +optional
	RollingWindowDuration *metav1.Duration `json:"rollingWindowDuration,omitempty"`

	// EvalCapCents is the System-loop eval/shadow pool cap (Phase 55 SYS-04)
	// — distinct from AbsoluteCapCents/RollingWindowCapCents above.
	// Production dispatch never reads this field; it bounds ONLY
	// SystemExperiment candidate-vs-baseline dispatch cost, accounted by a
	// second, independent budget.ReservationStore instance. Unset or 0 means
	// NO eval budget is allocated and System-loop experiments refuse to
	// dispatch (fail-closed, stamping ConditionEvalBudgetHalt with
	// ReasonEvalBudgetNotConfigured) — the operator allocates eval budget
	// explicitly, per the Oversight reframe's budget-allocation-is-human
	// principle (evidence informs, the human decides).
	// +kubebuilder:validation:Minimum=0
	// +optional
	EvalCapCents int64 `json:"evalCapCents,omitempty"`
}

// PlanAdmissionConfig controls file-touch policy during plan validation (Phase 2+).
type PlanAdmissionConfig struct {
	// FileTouchMode determines how file-touch mismatches are handled:
	//   "strict" — reject plans whose file touches deviate from declarations.
	//   "warn"   — admit but annotate the mismatch on Plan.Status.
	// +kubebuilder:validation:Enum=strict;warn
	// +optional
	FileTouchMode string `json:"fileTouchMode,omitempty"`
}

// SubagentConfig declares per-Project provider+model selection (Phase 3 D-C2).
//
// Resolution chain at dispatch time (in each reconciler before calling
// Dispatcher.Run): Spec.Subagent.Levels.{level}.{image,model} → Spec.Subagent.{image,model}
// → Helm-chart default. Vendor + model are orthogonal axes — Image picks the
// vendor (via the container image's bundled Subagent impl); Model picks the
// model identifier passed to that vendor's CLI/SDK.
//
// Levels.{level} keys name the ARTIFACT the dispatch produces, not the CR
// issuing the dispatch (D-02 artifact-first semantic rename, v1alpha3):
// Levels.Milestone resolves the dispatch that authors MILESTONE.md (issued
// from the Project reconciler); Levels.Phase resolves the dispatch that
// authors phase briefs (issued from the Milestone reconciler); Levels.Plan
// resolves the dispatch that authors PLAN.md and the task DAG (issued from
// both the Phase and Plan reconcilers — two dispatches share this one slot);
// Levels.Task resolves the task-executor dispatch (issued from the Task
// reconciler). Prior schema revisions named each key after the CR issuing
// the dispatch instead (e.g. the MILESTONE.md dispatch resolved under a
// mismatched "project" level string that no Levels key ever named), which
// read backwards from what operators expect — see
// docs/migration/v1alpha2-to-v1alpha3.md.
type SubagentConfig struct {
	// VerifierEndpoint selects a separate profile for all independent verifier seats.
	// +optional
	// +kubebuilder:validation:Pattern="^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$"
	VerifierEndpoint string `json:"verifierEndpoint,omitempty"`

	// Endpoint selects an operator-managed named inference profile.
	// +optional
	// +kubebuilder:validation:Pattern="^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$"
	Endpoint string `json:"endpoint,omitempty"`

	// Image is the default subagent image reference for all levels.
	// Example: "ghcr.io/jsquirrelz/tide-langgraph-verifier:v1.0.9".
	// +optional
	Image string `json:"image,omitempty"`

	// Model is the default model identifier for all levels.
	// Example: "claude-sonnet-4-6" (anthropic), "o1-mini" (openai).
	// +optional
	Model string `json:"model,omitempty"`

	// Vendor is the default LLM provider ENTITY for all levels (Phase 54
	// MIG-03 D-01/D-02) — "anthropic", "openai", "amazon", "google", or
	// "xai". LangGraph is a framework, never a Vendor value: framework/
	// runtime selection is the resolved Image (D-03), an orthogonal axis.
	// Recognized != enabled — every value in the enum admits at
	// `kubectl apply`, but only "anthropic" dispatches until Phase 65's
	// conformance suite (PROV-03) enables the rest (D-05/D-06). Unset falls
	// through the three-tier precedence chain (Levels.<level>.Vendor →
	// Spec.Subagent.Vendor → chart TIDE_DEFAULT_VENDOR_*) to the compiled
	// "anthropic" fallback — existing Projects resolve byte-identically.
	// +optional
	// +kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai
	Vendor string `json:"vendor,omitempty"`

	// Levels carries per-level overrides; any subset is valid.
	// +optional
	Levels LevelOverrides `json:"levels,omitempty"`
}

// LevelOverrides carries per-level provider/model overrides (Phase 3 D-C2).
// Each pointer is nil when no override is set for that level. Keys name the
// artifact each level's dispatch produces (D-02 artifact-first semantic
// rename, v1alpha3) — the Go field names and JSON tags are unchanged from
// the prior schema revision; only the meaning attached to each key moved.
type LevelOverrides struct {
	// Stage overrides Stage authoring at every nesting depth. It does not
	// reuse the legacy artifact-level remapping.
	// +optional
	Stage *LevelConfig `json:"stage,omitempty"`

	// Milestone optionally overrides settings for the planner that authors
	// MILESTONE.md (the Project-level planning dispatch).
	// +optional
	Milestone *LevelConfig `json:"milestone,omitempty"`

	// Phase optionally overrides settings for the planner that authors phase
	// briefs.
	// +optional
	Phase *LevelConfig `json:"phase,omitempty"`

	// Plan optionally overrides settings for the planner that authors
	// PLAN.md and the task DAG (two dispatches share this one slot).
	// +optional
	Plan *LevelConfig `json:"plan,omitempty"`

	// Task optionally overrides settings for the task executor (diffs).
	// +optional
	Task *LevelConfig `json:"task,omitempty"`
}

// LevelConfig declares the per-level subagent override (Phase 3 D-C2).
type LevelConfig struct {
	// Endpoint selects an operator-managed named inference profile.
	// +optional
	// +kubebuilder:validation:Pattern="^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$"
	Endpoint string `json:"endpoint,omitempty"`

	// Model identifier for this level (e.g., "claude-haiku-4-5").
	// +optional
	Model string `json:"model,omitempty"`

	// Params carries per-vendor tuning passthrough (temperature, thinking
	// budget, etc.). Validation lives in the provider's Subagent impl.
	// +optional
	Params map[string]string `json:"params,omitempty"`

	// Vendor overrides the LLM provider ENTITY for this level (Phase 54
	// MIG-03 D-01/D-02) — "anthropic", "openai", "amazon", "google", or
	// "xai". LangGraph is a framework, never a Vendor value (D-01); the
	// framework/runtime choice is carried by Image, not Vendor (D-03).
	// Recognized != enabled — an unset field falls through to
	// Spec.Subagent.Vendor → chart default → compiled "anthropic" (D-02/
	// D-05/D-06 — see SubagentConfig.Vendor for the full precedence chain
	// and dispatch-time enabled-registry gate).
	// +optional
	// +kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai
	Vendor string `json:"vendor,omitempty"`

	// Image is the per-level subagent container image override, active
	// since v1.0.1 Phase 13 (resolveImage: Levels.<level>.Image →
	// Spec.Subagent.Image → chart default). The image IS the framework
	// selector (Phase 54 D-03) — e.g. a Claude Code CLI image vs. a
	// LangGraph image — orthogonal to Vendor (the LLM provider entity).
	// +optional
	Image string `json:"image,omitempty"`
}

// FanoutConfig declares the per-Project cost/OOM rails for the tidepool
// fan-out primitive (Phase 56 FAN-02). These rails bound EVERY tidepool
// regardless of shape source — config-declared, planner-emitted, or
// controller-initiated (D-01) — and MUST land in the same phase as the
// first fan-out shape, never retrofitted (the dogfood run-2b OOM lesson).
//
// Pointer fields are load-bearing: nil means unset, falling through the
// precedence chain (Levels.Task.MaxShape → Spec.Fanout.MaxShape → chart env
// default → compiled default), mirroring how SubagentConfig's chain
// semantics work.
//
// NO CLAMPING, ANYWHERE (D-10): a breach is REJECT (a planner-emitted shape
// over the ceiling — routed through the plan-level re-plan loop as
// evaluator feedback), PARK (a config-declared shape over the ceiling —
// benign, mirrors Phase 54's UnsupportedVendor pattern, re-resolves on
// edit), or HOLD (a per-wave aggregate cap breach — capacity backpressure,
// no re-plan). Never silently rewritten to fit.
type FanoutConfig struct {
	// MaxShape is the per-shape ceiling: the project-wide default maximum N
	// a single tidepool may declare (Levels below may override per level).
	// +kubebuilder:validation:Minimum=2
	// +optional
	MaxShape *int32 `json:"maxShape,omitempty"`

	// AggregateCap is the per-wave aggregate cap (D-12): the maximum total
	// fanned sibling Jobs a single derived wave may contain across all
	// tidepools — the queue-depth/etcd-churn/cost-blowup rail, independent
	// of the Phase-32 executorConcurrency pod-memory rail beneath it.
	// +kubebuilder:validation:Minimum=1
	// +optional
	AggregateCap *int32 `json:"aggregateCap,omitempty"`

	// Levels carries per-level fan-out rail overrides; any subset is valid.
	// +optional
	Levels *FanoutLevelOverrides `json:"levels,omitempty"`
}

// FanoutLevelOverrides carries per-level fan-out rail overrides (Phase 56;
// extended Phase 59 FAN-04 — Phase 59 is the phase that fans out at the
// phase/milestone/project seams, per grow-per-consumer). A nil per-level
// entry falls back to the helm-default maxShape resolved by
// ResolveTidepoolRails.
type FanoutLevelOverrides struct {
	// Task optionally overrides the fan-out rails for Task-level tidepools.
	// +optional
	Task *FanoutLevelConfig `json:"task,omitempty"`

	// Phase optionally overrides the fan-out rails for Phase-level
	// generate-and-filter rounds (Phase 59 FAN-04).
	// +optional
	Phase *FanoutLevelConfig `json:"phase,omitempty"`

	// Milestone optionally overrides the fan-out rails for Milestone-level
	// generate-and-filter rounds (Phase 59 FAN-04).
	// +optional
	Milestone *FanoutLevelConfig `json:"milestone,omitempty"`

	// Project optionally overrides the fan-out rails for Project-level
	// generate-and-filter rounds (Phase 59 FAN-04).
	// +optional
	Project *FanoutLevelConfig `json:"project,omitempty"`
}

// FanoutLevelConfig declares the per-level fan-out rail override (Phase 56).
type FanoutLevelConfig struct {
	// MaxShape overrides the per-shape ceiling for this level.
	// +kubebuilder:validation:Minimum=2
	// +optional
	MaxShape *int32 `json:"maxShape,omitempty"`
}

// GitConfig declares the per-Project git target + creds (Phase 3 D-B6).
// HTTPS+PAT is the primary v1.0 path; SSH is documented with host-key caveats
// per REQUIREMENTS.md ART-05 but defaults to HTTPS+PAT.
type GitConfig struct {
	// RepoURL is the URL of the target git remote. Supports http:// and https://
	// (pure-Go go-git transport, production default) and SSH
	// (git@host:owner/repo.git, documented with host-key caveats).
	// file:// is NOT supported: go-git's file:// transport shells out to a
	// system git binary absent from production images.
	// +kubebuilder:validation:Pattern=`^(https?://|git@).+`
	RepoURL string `json:"repoURL"`

	// CredsSecretRef is the K8s Secret name (same-namespace) carrying the
	// HTTPS PAT in data key GIT_PAT. Cross-namespace Secret refs are NOT
	// permitted in v1.0 (threat-mitigation deferred to push Job — plan 03-06).
	CredsSecretRef string `json:"credsSecretRef"`

	// LeaksConfigRef is an optional ConfigMap name carrying gitleaks rule
	// overrides (D-B3). Default gitleaks rules are embedded in the push image
	// when this is empty.
	// +optional
	LeaksConfigRef string `json:"leaksConfigRef,omitempty"`

	// BaseRef optionally names the ref the run branch is created from: an
	// existing branch name, tag name, full 40-hex commit SHA, or a fully
	// qualified refs/... path. Absent means the remote default branch (HEAD).
	// Resolution happens in the clone Job; an unresolvable value surfaces as
	// CloneFailed/BaseRefUnresolvable. Edits after a successful clone are
	// inert — the run branch is created once (see docs/project-authoring.md).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=250
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9._+@/-]*$`
	// +optional
	BaseRef string `json:"baseRef,omitempty"`

	// AgentName is the committer/author name TIDE stamps at all three commit
	// sites — the harness task commit, the integrate merge commit, and the
	// tide-push boundary commit (SIGN-01). Precedence (D-03): this field →
	// chart agent.name → the compiled-in "TIDE Agent" default. Angle brackets
	// and newlines are rejected because they corrupt git commit headers
	// (T-36-01).
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[^<>\r\n]+$`
	// +optional
	AgentName string `json:"agentName,omitempty"`

	// AgentEmail is the committer/author email paired with AgentName at all
	// three commit sites (SIGN-01). Precedence (D-03): this field → chart
	// agent.email → the compiled-in "tide-agent@tideproject.k8s" default.
	// Operators should choose a real, routable address: deferred commit
	// signing will require the committer email to match a verified
	// machine-account email, so picking one now avoids churn. Angle brackets,
	// whitespace, and non x@y shapes are rejected (T-36-01).
	// +kubebuilder:validation:MaxLength=254
	// +kubebuilder:validation:Pattern=`^[^<>@\s]+@[^<>@\s]+$`
	// +optional
	AgentEmail string `json:"agentEmail,omitempty"`
}

// GitStatus records the per-Project git push state (Phase 3 D-B6).
//
// One branch per Project lifetime: BranchName is fixed at Project creation
// as "tide/run-<project-name>-<unix-epoch>" (Unix epoch keeps refnames
// colon-free per RFC 3987 refname rules). LastPushedSHA + LeaseFailureCount
// drive the --force-with-lease push contract: each push uses lastPushedSHA
// as the lease, increments leaseFailureCount on rejection, and resets to 0
// on success.
type GitStatus struct {
	// BranchName is the lifetime branch fixed at Project creation.
	// Format: "tide/run-<project>-<unix-epoch>".
	// +optional
	BranchName string `json:"branchName,omitempty"`

	// LastPushedSHA is the head SHA recorded on the most recent successful push.
	// Used as the lease for subsequent `git push --force-with-lease`.
	// +optional
	LastPushedSHA string `json:"lastPushedSHA,omitempty"`

	// LeaseFailureCount tallies consecutive push lease rejections; reset to 0
	// on successful push. Reconciler halts (Phase=PushLeaseFailed) when this
	// count exceeds the configured retry budget.
	// +optional
	LeaseFailureCount int32 `json:"leaseFailureCount,omitempty"`

	// CloneComplete is true when the clone Job completed successfully.
	// This durable flag gates clone Job re-dispatch on resume, replacing the
	// TTL-unreliable Job-existence check (BYPASS-02 / Phase 27).
	// +optional
	CloneComplete bool `json:"cloneComplete,omitempty"`

	// BaseSHA is the commit SHA the run branch was created from, stamped on
	// every run (annotated tags record the peeled commit). Provenance only.
	// +optional
	BaseSHA string `json:"baseSHA,omitempty"`
}

// BudgetStatus records running spend tallies for the Project (Phase 2+).
// PERSIST-02 / Pitfall 4: this is a TALLY object, not an aggregate schedule.
// The PERSIST-02 denylist (enforced by `make verify-no-aggregates`) does not
// apply to this struct — it carries only spend counters (tokensSpent,
// costSpentCents, windowStart), not a derived execution plan.
type BudgetStatus struct {
	// PendingUsage is one already-charged cross-object settlement awaiting its
	// source acknowledgement. It is bounded recovery state, not a dispatch log.
	// +optional
	PendingUsage *PendingUsageSettlement `json:"pendingUsage,omitempty"`

	// UnknownCostDispatches counts reports with unknown monetary settlement.
	// Their conservative reservation debit remains in CostSpentCents.
	// +optional
	UnknownCostDispatches int64 `json:"unknownCostDispatches,omitempty"`

	// TokensSpent is the cumulative token count spent since WindowStart.
	// +optional
	TokensSpent int64 `json:"tokensSpent,omitempty"`

	// CostSpentCents is the cumulative cost in USD cents since WindowStart.
	// +optional
	CostSpentCents int64 `json:"costSpentCents,omitempty"`

	// WindowStart marks the beginning of the current rolling budget window.
	// +optional
	WindowStart *metav1.Time `json:"windowStart,omitempty"`

	// PlannerRolledUpUID is the name of the most recent planner Job whose Usage
	// was successfully rolled up into CostSpentCents. Prevents double-counting
	// when the reporter Job has TTL-GC'd during a halt→resume cycle (BYPASS-03 / Phase 27).
	// +optional
	PlannerRolledUpUID string `json:"plannerRolledUpUID,omitempty"`

	// BypassBaselineCents is the CostSpentCents value at the time the most recent
	// budget-exceeded bypass was applied. Re-halt fires only when spend exceeds this
	// acknowledged baseline, preventing instant re-halt on cap-raise (BYPASS-04 / Phase 27).
	// +optional
	BypassBaselineCents int64 `json:"bypassBaselineCents,omitempty"`
}

// PendingUsageSettlement identifies a charge committed in the same Project
// status patch as the tally. The source lives in this Project's namespace.
// Only the manager acknowledges or clears this record; clearing never refunds.
type PendingUsageSettlement struct {
	// +kubebuilder:validation:Enum=Milestone;Phase;Plan;Task;Stage
	SourceKind string `json:"sourceKind"`
	// Lane selects a finite source marker. Omitted means a child planner,
	// preserving recovery of transactions written before Task settlement.
	// +kubebuilder:validation:Enum=executor;verifier;reduce
	// +optional
	Lane string `json:"lane,omitempty"`
	// SourceCostCents is committed with the native execution acknowledgement. Recovery
	// does not depend on the completed Job or its envelope still existing.
	// +kubebuilder:validation:Minimum=0
	// +optional
	SourceCostCents int64 `json:"sourceCostCents,omitempty"`
	// SourceCostRecorded distinguishes a new Stage planner charge, including
	// exact zero, from historical transactions that omitted the source amount.
	// Missing historical charge information holds planner acknowledgement.
	// +optional
	SourceCostRecorded bool `json:"sourceCostRecorded,omitempty"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	SourceName string `json:"sourceName"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	SourceUID string `json:"sourceUID"`
	// DispatchID is the deterministic Job name, verifier panel prefix, or
	// logical filter/tournament aggregate identity (tide-reduce-<UID>-<attempt>).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	DispatchID string `json:"dispatchID"`
	// PreviousDispatchID fences the source acknowledgement against overwriting
	// a different settlement. Empty means this source has never settled.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	PreviousDispatchID string `json:"previousDispatchID,omitempty"`
}

// BoundaryPushStatus records the bounded auto-retry state of the project-level
// boundary push (debug defect #13b). The boundary push lands the already-
// integrated run branch on the remote AFTER the Project reaches Complete; it is
// observability + bounded recovery, NEVER a gate on Complete.
//
// PERSIST-02 / Pitfall 4: this is a per-project retry tally object, NOT an
// aggregate schedule. Attempts is re-derived from .status on every reconcile so
// the bounded retry survives a controller restart (no in-memory counter).
type BoundaryPushStatus struct {
	// Attempts is the number of boundary-push Jobs dispatched so far for this
	// Project's run branch. The controller stops dispatching once Attempts
	// reaches the in-controller cap (maxBoundaryPushAttempts) — bounded retry,
	// no push-loop.
	// +optional
	Attempts int32 `json:"attempts,omitempty"`

	// LastAttemptTime is the timestamp of the most recently dispatched boundary
	// push attempt. Drives the capped exponential requeue backoff.
	// +optional
	LastAttemptTime *metav1.Time `json:"lastAttemptTime,omitempty"`

	// LastError carries the most recent boundary-push failure reason (from the
	// push-result envelope) for operator visibility. Cleared on success.
	// +optional
	LastError string `json:"lastError,omitempty"`
}

// MCPRequest narrows an operator-owned gateway catalog. It cannot supply URLs or credentials.
type MCPRequest struct {
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]{0,62}$`
	GatewayRef string `json:"gatewayRef"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	Servers []MCPServerRequest `json:"servers"`
}

// MCPServerRequest grants explicitly named tools only to the listed dispatch roles.
type MCPServerRequest struct {
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]{0,62}$`
	Server string `json:"server"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=3
	// +kubebuilder:validation:items:Enum=planner;executor;verifier
	// +listType=set
	Roles []string `json:"roles"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:Pattern=`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`
	// +listType=set
	Allow []string `json:"allow"`
}

// MemoryRequest opts a Project into the independent scoped memory service
// (docs/mcp-memory-design.md, M2). It cannot name service URLs, stores or
// credentials; the operator configures the service and trust once per
// installation. Absent disables memory entirely.
type MemoryRequest struct {
	// Mode selects the memory scope. Only project-scoped memory exists;
	// "off" is equivalent to omitting the field and keeps the shape
	// forward-compatible with narrower modes.
	// +kubebuilder:validation:Enum=project;off
	Mode string `json:"mode"`

	// Recall declares whether missing memory fails the dispatch. Optional
	// recall degrades with a visible receipt when the service is
	// unavailable; required recall fails closed.
	// +kubebuilder:validation:Enum=optional;required
	// +kubebuilder:default=optional
	// +optional
	Recall string `json:"recall,omitempty"`

	// MaxPromptTokens caps recalled content offered to the model per
	// dispatch. The runtime may cap further from the model context budget.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=8192
	// +kubebuilder:default=1500
	// +optional
	MaxPromptTokens int `json:"maxPromptTokens,omitempty"`
}

// ProjectSpec defines the desired state of Project.
// +kubebuilder:validation:XValidation:rule="self.targetRepo.startsWith('http://') || self.targetRepo.startsWith('https://') || self.targetRepo.startsWith('git@')",message="targetRepo must be an http(s) or SSH (git@) URL; file:// is not a supported production transport (go-git's file:// transport requires a system git binary absent from production images)"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.rescope) || (has(self.rescope) && self.rescope.revision >= oldSelf.rescope.revision)",message="rescope revision must not move backwards"
// +kubebuilder:validation:XValidation:rule="(has(self.topologyMode) ? self.topologyMode : 'legacy') == (has(oldSelf.topologyMode) ? oldSelf.topologyMode : 'legacy')",message="Project topology mode is immutable"
// +kubebuilder:validation:XValidation:rule="(!has(self.stageDefaults) && !has(self.stageLimits) && !has(self.stageRootManifest)) || (has(self.topologyMode) && self.topologyMode == 'stages')",message="Stage inputs require Stage topology mode"
type ProjectSpec struct {
	// TopologyMode is immutable; absence retains legacy execution semantics.
	// +optional
	TopologyMode ProjectTopologyMode `json:"topologyMode,omitempty"`
	// +optional
	StageDefaults *StagePolicy `json:"stageDefaults,omitempty"`
	// +optional
	StageLimits *StageLimits `json:"stageLimits,omitempty"`
	// +optional
	StageRootManifest *StageArtifactRef `json:"stageRootManifest,omitempty"`

	// MCP requests scoped third-party tools through an operator-approved gateway.
	// Absent disables MCP. Requires an explicitly qualified runtime image.
	// +optional
	MCP *MCPRequest `json:"mcp,omitempty"`

	// Memory opts into the independent scoped memory service. Absent
	// disables memory; the gateway and inference paths never depend on it.
	// +optional
	Memory *MemoryRequest `json:"memory,omitempty"`

	// SchemaRevision identifies the v1alpha3 schema shape. Required in
	// v1alpha3; its absence on a reconciled object signals a Project
	// authored under a prior schema revision that slipped into etcd before
	// the CRD upgrade. The Project reconciler head guard checks this field:
	// if SchemaRevision != "v1alpha3" the reconciler fail-closes with
	// RequiresReinstall condition + reconcile.TerminalError (no requeue).
	// Reinstall: kubectl delete project <name> && kubectl apply -f
	// <project.yaml> (with SchemaRevision: v1alpha3 set). This field is
	// absent from pre-v1alpha3 ProjectSpec shapes, making it the clean
	// discriminator for D-09. See docs/migration/v1alpha2-to-v1alpha3.md.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=v1alpha3
	SchemaRevision string `json:"schemaRevision"`

	// TargetRepo is the URL of the repo this Project operates on. Supports
	// http:// and https:// (pure-Go go-git transport, production default) and
	// SSH (`git@host:owner/repo.git`, documented with host-key caveats).
	// file:// is NOT supported: go-git's file:// transport requires a system
	// git binary absent from production images.
	// +kubebuilder:validation:MinLength=1
	TargetRepo string `json:"targetRepo"`

	// OutcomePrompt is the human-authored outcome statement that TIDE turns
	// into a phase brief + PLAN.md + tasks (Phase 5 BOOT-04). The planner
	// subagent reads this verbatim from .spec; the v1.0 stub-subagent ignores
	// it (small samples can leave it empty for the smoke-test path).
	// Multi-line YAML literals (`|`) are the conventional shape.
	// +optional
	OutcomePrompt string `json:"outcomePrompt,omitempty"`

	// SecretRefs is obsolete. Nonempty values are rejected at admission.
	// Deprecated: use ProviderSecretRef/Providers and Git.CredsSecretRef.
	// +optional
	SecretRefs SecretRefs `json:"secretRefs,omitempty"`

	// Gates declares per-level human gate policy (Phase 4).
	// +optional
	Gates Gates `json:"gates,omitempty"`

	// Verification declares per-level default verification contracts
	// (Phase 52 D-01). Task/Plan resolve their own Spec.Verification field
	// first; an absent field falls back to the matching entry here. See
	// VerificationDefaults' doc comment for the Pitfall-4 Draft-only
	// authoring convention.
	// +optional
	Verification VerificationDefaults `json:"verification,omitempty"`

	// ProviderSecretRef is the name of the K8s Secret carrying provider credentials (Phase 2+).
	// +optional
	ProviderSecretRef string `json:"providerSecretRef,omitempty"`

	// Providers lists per-provider configuration (rate limits, etc.) (Phase 2+).
	// +optional
	Providers []ProviderConfig `json:"providers,omitempty"`

	// Budget declares cost/token caps for this project (Phase 2+).
	// +optional
	Budget BudgetConfig `json:"budget,omitempty"`

	// PlanAdmission controls file-touch policy during plan validation (Phase 2+).
	// +optional
	PlanAdmission PlanAdmissionConfig `json:"planAdmission,omitempty"`

	// MaxAttemptsPerTask caps the number of dispatch attempts per Task before
	// the Task is marked failed (Phase 2+, consumed by TaskReconciler in Plan 09).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10
	// +optional
	MaxAttemptsPerTask int32 `json:"maxAttemptsPerTask,omitempty"`

	// Subagent declares provider+model selection for planner/executor dispatch
	// (Phase 3 D-C2). When empty, Helm-chart defaults apply.
	// +optional
	Subagent SubagentConfig `json:"subagent,omitempty"`

	// Git declares the per-Project target repo + creds for artifact push
	// (Phase 3 D-B6). Required for any Project whose lifecycle reaches push;
	// optional in v1.0 only for purely transient/test Projects.
	// Pointer so omitempty fully elides the field when absent — value-type
	// GitConfig{} would serialize as `git: {repoURL: ""}` and trip the
	// RepoURL pattern validation on existing Phase 2 test fixtures.
	// +optional
	Git *GitConfig `json:"git,omitempty"`

	// FailureProfile controls how a task execution failure affects non-dependent
	// work in later waves. strict (default): non-dependents continue dispatching
	// (enforced automatically by the indegree model — a failed task never reaches
	// Succeeded, so only its dependents are blocked). conservative: first failure
	// stamps ConditionFailureHalt and halts all new dispatch project-wide until
	// `tide resume --retry-failed` is run.
	// +kubebuilder:validation:Enum=strict;conservative
	// +kubebuilder:default=strict
	// +optional
	FailureProfile FailureProfileType `json:"failureProfile,omitempty"`

	// ImportSource declares envelope salvage source for this Project.
	// When non-nil, ImportController runs the one-shot UID-rewrite import
	// state machine and all five planner-dispatch sites park until
	// ImportComplete=True (Phase 28 D-01/D-02).
	// +optional
	ImportSource *ImportSourceRef `json:"importSource,omitempty"`

	// Fanout declares the cost/OOM rails for the tidepool fan-out primitive
	// (Phase 56 FAN-02) — the precedence-chain source every fan-out
	// dispatch site resolves against, mirroring how Subagent/Verification
	// declare their own per-level default chains. When empty, chart/compiled
	// defaults apply.
	// +optional
	Fanout *FanoutConfig `json:"fanout,omitempty"`

	// --- Oversight command surface (Phase 62 OVR-02) ---
	// Declarative spec field; `tide rescope` is CLI patch-sugar over it,
	// never a separate command queue. Project has no Culled field — a
	// Project-level cull is the existing `tide cancel` (delete), and no
	// Budget field — Budget above is already the project-wide cap.

	// Rescope declares that a human has revised the outcome goal governing
	// this Project (OVR-02). The Project IS the whole tree, so this is the
	// widest possible blast radius (D-62-01a); the edited goal text itself
	// lives in OutcomePrompt (D-03/D-05), not here. The CEL rule above
	// enforces monotonic revisions.
	// +optional
	Rescope *RescopeMarker `json:"rescope,omitempty"`
}

// Project Phase constants for Project.Status.Phase (Plan 10 — init Job + budget gate).
const (
	// PhasePending is the initial phase before any reconcile has run.
	PhasePending = "Pending"
	// PhaseInitialized is set when the init Job completes successfully.
	PhaseInitialized = "Initialized"
	// PhaseInitFailed is set when the init Job exits non-zero.
	PhaseInitFailed = "InitFailed"
	// PhaseBudgetExceeded is set when the project's absolute cost cap is exceeded.
	PhaseBudgetExceeded = "BudgetExceeded"
	// PhaseRunning is set when dispatch is actively proceeding.
	PhaseRunning = "Running"
	// PhasePushLeaseFailed is set when a push Job rejects due to --force-with-lease
	// mismatch (Phase 3 D-B6). Recovery: kubectl annotate project
	// tideproject.k8s/bypass-push-lease=true (mirrors D-D4 bypass-budget pattern).
	PhasePushLeaseFailed = "PushLeaseFailed"
	// PhasePushLeakBlocked is set when a push Job exits with code 10 (gitleaks
	// finding — envelope.reason=leak-detected). Distinct from PhasePushLeaseFailed
	// (exit-11) so the project_controller switch can fire
	// tide_secret_leak_blocked_total only on the leak-class outcome (Phase 4 D-W1).
	// Recovery: operator inspects the diff and either drops the leaked secret
	// artifact or rotates the leaked credential, then clears the phase.
	PhasePushLeakBlocked = "PushLeakBlocked"
	// PhaseComplete is the terminal success phase — set when all Milestones
	// reach Succeeded and the final push Job lands (Phase 3 D-B2 #4).
	PhaseComplete = "Complete"
)

// ProjectStatus defines the observed state of Project.
// PERSIST-02 / Pitfall 4: NO aggregate schedule fields here.
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.stageRootAdmission) || has(self.stageRootAdmission)",message="root admission evidence cannot be removed"
type ProjectStatus struct {
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.childMode == 'stages' && !has(self.seal)",message="root pending admission must contain unsealed Stages"
	StageRootPending *StageAdmissionRecord `json:"stageRootPending,omitempty"`
	// Root sets are immutable; subsequent changes use Stage rescope or a new Project.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.childMode == 'stages' && has(self.seal) && has(self.admittedAt)",message="root admission requires sealed Stages"
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="root admission is immutable"
	StageRootAdmission *StageAdmissionRecord `json:"stageRootAdmission,omitempty"`

	// VerifierRolledUpUID identifies the last verifier Job whose usage was
	// durably charged. It is independent of planner and outcome markers.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	VerifierRolledUpUID string `json:"verifierRolledUpUID,omitempty"`

	// Phase is a high-level state label ("Pending", "Running", "Complete", "Failed").
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions follow the standard K8s convention.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Budget records running spend tallies (Phase 2+).
	// PERSIST-02 / Pitfall 4: BudgetStatus is a tally object, not an aggregate schedule.
	// +optional
	Budget BudgetStatus `json:"budget,omitempty"`

	// Git records per-Project push state — branch name, last pushed SHA, and
	// lease failure counter (Phase 3 D-B6). PERSIST-02 / Pitfall 4: this is a
	// per-project tally object, NOT an aggregate schedule.
	// +optional
	Git GitStatus `json:"git,omitempty"`

	// BoundaryPush records the bounded auto-retry state of the project-level
	// boundary push (debug defect #13b). NEVER gates Complete — surfaced via the
	// non-terminal BoundaryPushed condition for observability + bounded recovery.
	// +optional
	BoundaryPush BoundaryPushStatus `json:"boundaryPush,omitempty"`

	// PlannerSpanEmittedUID is the UID of the planner Job whose completion has
	// already had its dispatch span synthesized. Gates one-span-per-Job-attempt
	// emission INDEPENDENT of envReadOK — deliberately not reusing
	// Budget.PlannerRolledUpUID, whose envReadOK gating would re-emit degraded
	// spans on every reconcile (Pitfall 2). Keyed by Job UID, not name: planner
	// Job names are deterministic, so a deleted-and-recreated attempt reuses the
	// name but never the UID (D-02: each retry attempt produces its own span).
	// Placed directly on ProjectStatus (NOT Budget-nested): budget rollup is
	// cost bookkeeping, span emission is telemetry bookkeeping with no budget
	// relationship. Phase 42 D-02/D-04.
	// +optional
	PlannerSpanEmittedUID string `json:"plannerSpanEmittedUID,omitempty"`

	// ProjectTraceSpanID is this level's own synthesized dispatch-span OTel
	// SpanID hex, persisted as the durable parent carrier for child-level
	// spans and Phase 46's dashboard deep-link (Phase 43 PROP-02). Never
	// stores the TraceID — always re-derivable from Project.UID via
	// otelai.TraceIDFromUID (D-03/D-04). Placed directly on ProjectStatus
	// (NOT Budget-nested), mirroring PlannerSpanEmittedUID's placement: span
	// identity is telemetry bookkeeping with no budget relationship.
	// +optional
	ProjectTraceSpanID string `json:"projectTraceSpanID,omitempty"`

	// ProjectReporterSpawnedUID is the UID of the completed planner Job whose
	// reporter Job has been spawned for this level — the durable gate closing
	// the CR-01 window where the name-only spawn gate re-opens after the
	// reporter Job's 300s TTL-GC and a sustained-reconcile parent re-Creates a
	// duplicate reporter with recomputed options (Phase 47 gap-closure; mirrors
	// Budget.PlannerRolledUpUID's role for budget rollup). Placed directly on
	// ProjectStatus (NOT Budget-nested), mirroring PlannerSpanEmittedUID's
	// placement: spawn identity is telemetry bookkeeping with no budget
	// relationship. The value is the completed Job's UID, falling back to the
	// deterministic planner-Job name when the caller observes a nil Job object.
	// +optional
	ProjectReporterSpawnedUID string `json:"projectReporterSpawnedUID,omitempty"`

	// LoopStatus is the level-verify loop's observed-state contract at the
	// Project boundary (Phase 52 D-07). Project runs with MaxIterations:0
	// (LOOP-03-compliant, D-02's resolver), so in practice only
	// LastEvaluation + ExitReason are populated — there is no repair branch
	// at this level, any non-APPROVED verdict escalates immediately.
	// +optional
	LoopStatus LoopStatus `json:"loopStatus,omitempty"`

	// RescopeAppliedRevision is the last spec.rescope.revision whose
	// hold-and-re-plan side effect (dispatch hold, in-flight kill, planner
	// re-run on the edited OutcomePrompt) has already fired — prevents
	// re-triggering the hold on every reconcile of the same revision
	// (Phase 62 OVR-02).
	// +optional
	RescopeAppliedRevision int64 `json:"rescopeAppliedRevision,omitempty"`

	// RescopeSupersededRevision is the last spec.rescope.revision whose
	// supersede-on-approval side effect (old subtree atomically culled, new
	// children materialized, D-01) has already fired — prevents
	// double-superseding the same revision.
	// +optional
	RescopeSupersededRevision int64 `json:"rescopeSupersededRevision,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:storageversion
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// Project is the Schema for the projects API
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || !has(oldSelf.status.stageRootAdmission) || (has(self.spec.stageRootManifest) == has(oldSelf.spec.stageRootManifest) && (!has(self.spec.stageRootManifest) || self.spec.stageRootManifest == oldSelf.spec.stageRootManifest))",message="root manifest is immutable once admitted"
type Project struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of Project
	// +required
	Spec ProjectSpec `json:"spec"`

	// status defines the observed state of Project
	// +optional
	Status ProjectStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// ProjectList contains a list of Project
type ProjectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Project `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Project{}, &ProjectList{})
}
