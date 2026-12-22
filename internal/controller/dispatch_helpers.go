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

// Package controller — dispatch_helpers.go consolidates the three planner
// dispatch helpers that all three up-stack reconcilers (Milestone, Phase,
// Plan) share (Phase 3 D-A1 / D-A2 / D-A4). The helpers exist to keep the
// reconciler bodies from drifting in lockstep — each reconciler is ~80-150
// LOC of NEW code instead of ~230 LOC because the shared bits live here.
//
//   - ResolveProvider walks the Project.Spec.Subagent precedence chain
//     per D-C2: levels.{level}.{model,params} → Project default →
//     Helm-chart default.
//
//   - BuildPlannerEnvelope mirrors task_controller.go buildEnvelopeIn for
//     planner-level dispatch — sets Role="planner", Level=<level>,
//     populates Provider via ResolveProvider, and marshals to []byte.
//
//   - MaterializeChildCRDs server-side-creates child CRDs from
//     EnvelopeOut.ChildCRDs. Enforces the Kind allowlist
//     (T-308 mitigation): only {Milestone, Phase, Plan, Task, Wave} pass.
//     Each child gets a controller-style owner ref pointing at the parent.
//     AlreadyExists is treated as idempotent success (mirrors Phase 2
//     SUB-03 / Pitfall F).
package controller

import (
	"context"
	"fmt"
	"maps"
	"time"

	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	tidepricing "github.com/jsquirrelz/tide/internal/pricing"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

const (
	// credproxyEndpoint is the in-pod HTTPS address of the tide-credproxy
	// native sidecar (Plan 05). Every dispatch (planner and executor) passes
	// this to the subagent Job as the envelope's ProxyEndpoint so the
	// subagent routes provider calls through the sidecar for token
	// validation (D-C1).
	credproxyEndpoint = "https://127.0.0.1:8443"

	// defaultPlannerIterations is applied when the operator has not set
	// Caps.Iterations on a planner dispatch (the Caps type doesn't carry
	// per-Kind iteration defaults; only the wall-clock floor differs by Kind
	// via podjob.DefaultCaps).
	defaultPlannerIterations = 20

	// rolePlanner is the shared "planner" dispatch-role literal (envelope
	// Role field, tideproject.k8s/role label value, and the span-emission
	// AgentInvocation role — POOL-01 vocabulary). Consolidated to one
	// constant, derived from podjob.JobKindPlanner rather than a second
	// hand-typed literal, after `make lint`'s goconst check flagged the
	// pre-existing 3-occurrence spread across this file, span_emission.go,
	// and task_controller.go (Phase 57 plan 57-12 — closing the confirmed
	// unrun `make lint` CI gap surfaced this finding for the first time).
	rolePlanner = string(podjob.JobKindPlanner)

	// roleExecutor mirrors rolePlanner immediately above — the sibling
	// "executor" dispatch-role literal (span_emission.go's role-attribute
	// synthesis, task_controller.go's executor EnvelopeIn.Role stamp),
	// consolidated to one constant after Phase 61's own `make lint` gate
	// wiring (plan 61-07) surfaced the identical 2-occurrence spread
	// rolePlanner's own doc comment already names as a recurring class.
	roleExecutor = string(podjob.JobKindExecutor)
)

// ProviderDefaults carries the Helm-chart-supplied defaults used as the
// last fallback in ResolveProvider's precedence chain (D-C2).
//
// Image is the default subagent image ref (vendor selection). Models maps
// level name ("milestone"|"phase"|"plan"|"task") to the per-level default
// model identifier. Both are filled at Manager startup from Helm values.
type ProviderDefaults struct {
	Endpoints map[string]pkgdispatch.InferenceEndpoint

	// Image is the default subagent image ref. Empty string means
	// "no Helm default" — caller is responsible for surfacing this
	// at Job creation time (a missing image is a config error).
	Image string

	// Models maps level→model. Missing key means "no Helm default for
	// that level".
	Models map[string]string

	// PerLevelVendors maps level name ("milestone"|"phase"|"plan"|"task")
	// to the chart-default vendor identifier (Phase 54 MIG-03 D-02),
	// filled at Manager startup from TIDE_DEFAULT_VENDOR_* env vars
	// (cmd/manager/env.go resolvePerLevelVendors). Missing key means "no
	// Helm default for that level" — unlike Models, resolveVendor never
	// surfaces this as a config error: it falls through to the compiled
	// "anthropic" literal (D-02 byte-identical resolution for existing
	// Projects).
	PerLevelVendors map[string]string

	// AgentName is the chart-tier committer/author name (D-03 middle tier),
	// populated at Manager startup from the TIDE_AGENT_NAME env var. Empty
	// string means "no Helm default" — resolveAgentIdentity falls through to
	// the pkg/git compiled default. The manager must NOT collapse an unset
	// chart value into the compiled default; defaulting happens once, at
	// resolve time.
	AgentName string

	// AgentEmail is the chart-tier committer/author email (D-03 middle tier),
	// populated from TIDE_AGENT_EMAIL. Same "empty = no Helm default"
	// convention as AgentName; resolves independently of it.
	AgentEmail string
}

// FanoutDefaults carries the Helm-chart-supplied fan-out/reduce (tidepool)
// cost/OOM rails (Phase 56 FAN-02) used as the last-fallback tier in
// ResolveTidepoolRails' precedence chain, mirroring ProviderDefaults' role
// for model/vendor resolution.
//
// MaxShapes maps level name ("task" only this phase — grow-per-consumer,
// OQ-2) to the chart-default per-shape ceiling. AggregateCap is the
// project-wide chart-default per-wave aggregate cap (D-12 — a single
// project-wide value, not per-level, since it bounds total fanned sibling
// Jobs across ALL tidepools sharing a derived wave). Both are filled at
// Manager startup from TIDE_FANOUT_* env vars (cmd/manager/env.go
// resolveFanoutDefaults).
type FanoutDefaults struct {
	// MaxShapes maps level→per-shape ceiling. Missing key means "no Helm
	// default for that level" — ResolveTidepoolRails falls through to the
	// compiled default (5).
	MaxShapes map[string]int

	// AggregateCap is the chart-default per-wave aggregate cap. Zero means
	// "no Helm default" — ResolveTidepoolRails falls through to the compiled
	// default (10).
	AggregateCap int
}

// VerifyDefaults carries the Helm-chart-supplied verify-tier defaults (D-01/
// D-04): the evaluator image/model scalars and the per-level LoopPolicy
// defaults (enabled/maxIterations/onExhaustion), all filled at Manager
// startup from TIDE_VERIFIER_IMAGE / TIDE_VERIFIER_MODEL /
// --verify-levels-json. Mirrors ProviderDefaults' shape and doc-comment
// style — one small struct assigned onto both PlannerReconcilerDeps and
// TaskReconcilerDeps from a single construction site in main.go, never a
// per-reconciler read.
type VerifyDefaults struct {
	// Image is the chart-tier tide-langgraph-verifier image ref. Empty
	// string means "no chart default" — mirrors ProviderDefaults.Image.
	Image string

	// Model is the chart-tier verifier model identifier. Empty string means
	// "no chart default" — the resolver keeps today's borrow-the-level-
	// executor-model fallback (D-02) when this is unset.
	Model string

	// Vendor is the chart-tier verifier vendor identifier (Phase 54 OBS-05/
	// MIG-03 D-08), populated at Manager startup from TIDE_VERIFIER_VENDOR.
	// Empty string means "no chart default" — verification can deliberately
	// run on a different provider than authoring (evaluator-independence
	// doctrine + cross-provider diversity). Consumed by
	// resolveVerifierVendor, landing in plan 54-03 alongside its call
	// sites; this field is deliberately unconsumed by this plan (a private
	// resolver func with no caller would fail golangci-lint's unused
	// check).
	Vendor string

	// Levels maps level name ("task"|"plan"|"phase"|"milestone"|"project")
	// to its chart-supplied verify posture default. Missing key means "no
	// chart default for that level" (treated as disabled by
	// verificationEnabledForLevel).
	Levels map[string]pkgdispatch.LevelVerifyDefault
}

// PlannerReconcilerDeps carries the dispatch-related dependencies shared by
// the four planner-tier reconcilers (Milestone/Phase/Plan/Project). Mirrors
// TaskReconcilerDeps (task_controller.go:90-119) for the up-stack
// reconcilers — plan 41-06 consolidation.
//
// Fields are populated at Manager wiring time (cmd/manager/main.go) and never
// mutated thereafter — copying a small struct at construction is cheaper than
// indirection at every dispatch (RESEARCH.md §P3.2 §Known pitfalls).
//
// Pool fields (ExecutorPool), WatchNamespace, Recorder, and
// SharedPVCName stay as direct fields on each reconciler because they're
// conceptually separate from "what to dispatch with" — they're concurrency
// limiters and per-reconciler config, not dispatch-tier deps.
//
// Project is included here, not just Milestone/Phase/Plan, per RESEARCH
// Pitfall 2: leaving it out would repeat exactly the "forgotten Dispatcher
// field" bug class (cascade-8) this carrier exists to prevent.
type PlannerReconcilerDeps struct {
	// CompletionReader authoritatively binds missing-receipt estimates to Jobs.
	// Also used by verifier admission: production uses the API reader so newly
	// created Jobs count immediately; isolated fixtures may use the client.
	CompletionReader  client.Reader
	EndpointAdmission *podjob.EndpointAdmission

	Dispatcher dispatch.Dispatcher

	// EnvReader reads the EnvelopeOut from the per-Project PVC after the
	// planner Job completes.
	EnvReader podjob.EnvelopeReader

	// SigningKey is the HMAC signing key used to mint per-dispatch tokens
	// for the credproxy sidecar.
	SigningKey []byte

	// CredproxyImage is the image ref for the tide-credproxy sidecar.
	CredproxyImage string

	// TidePushImage is the image ref for the tide-push container used by
	// the W-2 boundary push trigger.
	TidePushImage string

	// HelmProviderDefaults carry Helm-chart provider/model defaults.
	HelmProviderDefaults ProviderDefaults

	// PricingOverridesJSON is the validated D-02 override JSON forwarded
	// opaquely to planner Jobs as TIDE_PRICING_OVERRIDES_JSON.
	PricingOverridesJSON string

	// OTLPEndpoint is the manager's own OTEL_EXPORTER_OTLP_ENDPOINT, forwarded
	// into reporter Job env so the reporter's TracerProvider resolves the same
	// collector (Phase 44 TRACE-03/D-06); empty = tracing dark, reporter env
	// omitted.
	OTLPEndpoint string

	// OTLPHeadersSecret carries the per-project-namespace headers-Secret NAME
	// (never the decoded value) forwarded into reporter Jobs as a
	// secretKeyRef, so the reporter's TracerProvider authenticates to the
	// same auth-enabled collector the manager uses (Phase 47 PHX-02/D-08);
	// empty = no headers env, mirrors OTLPEndpoint's dark-cluster default.
	OTLPHeadersSecret string

	// VerifierImage is the image ref for the tide-langgraph-verifier
	// subagent used by every non-Task verifier dispatch site (plan-check and
	// phase/milestone/project level-verify, Phase 52 D-03/D-07). Mirrors
	// TaskReconcilerDeps.VerifierImage exactly — same env var
	// (TIDE_VERIFIER_IMAGE), same "empty = skip Job creation, park benignly
	// in Verifying" semantics.
	VerifierImage string

	// VerifyDefaults carries the Helm-chart-supplied verify-tier defaults
	// (D-01/D-04) — evaluator model + per-level enablement/LoopPolicy
	// defaults — consumed by verificationEnabledForLevel and the Phase-52
	// resolvers. Assigned from the same construction site in main.go as
	// TaskReconcilerDeps.VerifyDefaults (RESEARCH Assumption A2 — if only
	// one Deps gets it, one dispatch tier silently loses chart enablement).
	VerifyDefaults VerifyDefaults

	// GenerateFilterDefaults carries the Helm-chart-supplied generate-and-
	// filter defaults (Phase 59 D-02/D-14/D-15): per-level enablement/N
	// (candidate count), keyed by plan|phase|milestone|project — Task is
	// deliberately never a key (the generate-filter round fans out PLANNER
	// dispatches, not task execution), so unlike VerifyDefaults above this
	// is planner-tier-only and has no TaskReconcilerDeps twin. Assigned at
	// Manager startup from --generate-filter-levels-json via
	// pkgdispatch.ParseGenerateFilterLevelDefaults (fail-closed: the
	// manager os.Exit(1)s on a malformed value before this field is ever
	// populated). Consumed by the dispatch-admission chain landing in
	// plans 59-06/59-07; deliberately unconsumed within this plan (an
	// exported struct field, not a private resolver func, so it does not
	// trip golangci-lint's unused check — mirrors VerifyDefaults.Vendor's
	// own precedent).
	GenerateFilterDefaults map[string]pkgdispatch.GenerateFilterLevelDefault

	// TournamentDefaults carries the Helm-chart-supplied tournament-selection
	// defaults (Phase 61 D-03/D-11): per-level enablement/N (bracket
	// candidate count)/Panel (K-seat diversity sub-block, reused verbatim
	// from VerifyDefaults.Panel), keyed by plan|phase|milestone|project —
	// Task is deliberately never a key (task-seam/executor tournament is out
	// of scope this phase), so like GenerateFilterDefaults this is
	// planner-tier-only and has no TaskReconcilerDeps twin. Assigned at
	// Manager startup from --tournament-levels-json via
	// pkgdispatch.ParseTournamentLevelDefaults (fail-closed: the manager
	// os.Exit(1)s on a malformed value, including an enabled level with no
	// panel, before this field is ever populated). Consumed by the
	// tournament trigger/dispatch chain landing in later 61-* plans;
	// deliberately unconsumed within this plan (mirrors
	// GenerateFilterDefaults' own precedent for not tripping golangci-lint's
	// unused check).
	TournamentDefaults map[string]pkgdispatch.TournamentLevelDefault

	// Reservations is the in-process budget pre-charge store. MUST be the
	// SAME *budget.ReservationStore instance TaskReconciler receives — D-10/
	// ESC-04 requires one project-wide reservation pool, never a second
	// counter that could undercount spend (T-52-10). Wired in
	// cmd/manager/main.go from the identical variable passed to
	// TaskReconcilerDeps.Reservations.
	Reservations *budget.ReservationStore

	// ReserveEstimateCents is the flat per-dispatch reservation estimate
	// verifier dispatches pre-charge against Reservations (mirrors
	// TaskReconcilerDeps.ReserveEstimateCents). Zero means no pre-charge.
	ReserveEstimateCents int64

	// Recorder is the event recorder used by dispatch chokepoints that have
	// no reconciler-receiver of their own (level_verify.go's shared
	// dispatchLevelVerifier) and by PlanReconciler (which has no top-level
	// Recorder field, unlike Milestone/Phase/Project). Nil-safe — every use
	// is guarded by a nil check, mirroring the existing r.Recorder != nil
	// convention on the other reconcilers (Phase 54 D-06).
	Recorder record.EventRecorder

	// FanoutDefaults carry the Helm-chart-supplied fan-out/reduce (tidepool)
	// cost/OOM rails (Phase 56 FAN-02), the last-fallback tier in
	// ResolveTidepoolRails. Assigned from the same construction site in
	// main.go as TaskReconcilerDeps.FanoutDefaults — one config chokepoint,
	// never a second re-resolution (56-04/56-05 both consume rails resolved
	// through this same struct).
	FanoutDefaults FanoutDefaults

	// EgressProxyEndpoint is the resolved egress-proxy Service URL (Phase 57
	// MIG-01, plan 57-10), threaded onto every planner-tier BuildJobSpec call
	// site's EgressProxyEndpoint option. Assigned from the same construction
	// site in main.go (TIDE_EGRESS_PROXY_ENDPOINT) as TaskReconcilerDeps'
	// identically-named field — mirrors the VerifierImage dual-wiring
	// precedent above. Empty = no proxy env emitted, byte-identical PodSpec.
	EgressProxyEndpoint string
}

// levelOverrideKey maps a dispatch level (the identity string carried in
// EnvelopeIn.Level and the tideproject.k8s/level Job label) to the
// Subagent.Levels override slot it resolves against. "stage" and "task" map to
// themselves; "system" (the System-loop evaluator) resolves through Levels.Task
// because no Levels.system slot exists and the chart wires no system-tier
// default model.
func levelOverrideKey(level string) string {
	if level == "system" {
		return "task"
	}
	return level
}

// levelConfigForDispatch shares the explicit configuration lookup across
// image, provider, endpoint and vendor-model admission. Stage uses its own slot
// at every depth.
func levelConfigForDispatch(project *tideprojectv1alpha3.Project, level string) *tideprojectv1alpha3.LevelConfig {
	if project == nil {
		return nil
	}
	switch levelOverrideKey(level) {
	case "stage":
		return project.Spec.Subagent.Levels.Stage
	case "task":
		return project.Spec.Subagent.Levels.Task
	default:
		return nil
	}
}

// resolveVendor walks Project.Spec.Subagent precedence chain for the given
// dispatch level (Phase 54 MIG-03 D-02), first mapping it to its
// Levels.<overrideKey> slot via levelOverrideKey (D-02), and returns the
// resolved Vendor string (the LLM provider entity):
//
//	Levels.<overrideKey>.Vendor → Spec.Subagent.Vendor → helmDefaults.PerLevelVendors[key] → "anthropic"
//
// The compiled "anthropic" literal fallback is the ONE structural divergence
// from resolveImage's shape: an unresolved Image is a config error the
// caller must surface, but an unresolved Vendor byte-identically preserves
// today's behavior for every existing Project (D-02) — Vendor did not exist
// before Phase 54, so "nothing configured" must mean exactly what it always
// meant.
func resolveVendor(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) string {
	if ref := endpointRef(project, level, false); ref != "" {
		return resolveEndpointProfile(ref, helmDefaults).Vendor
	}
	key := levelOverrideKey(level)
	levelCfg := levelConfigForDispatch(project, level)
	switch {
	case levelCfg != nil && levelCfg.Vendor != "":
		return levelCfg.Vendor
	case project != nil && project.Spec.Subagent.Vendor != "":
		return project.Spec.Subagent.Vendor
	case helmDefaults.PerLevelVendors != nil && helmDefaults.PerLevelVendors[key] != "":
		return helmDefaults.PerLevelVendors[key]
	default:
		return "anthropic"
	}
}

// ResolveProvider walks Project.Spec.Subagent precedence chain for the given
// dispatch level (D-C2), first mapping it to its Levels.<overrideKey> slot via
// levelOverrideKey (D-02). Vendor resolves via resolveVendor (Phase 54 MIG-03
// D-02) — the three-tier chain with a compiled "anthropic" fallback. Model
// and Params resolve via:
//
//	project.Spec.Subagent.Levels.<overrideKey>.Model ->
//	project.Spec.Subagent.Model ->
//	helmDefaults.Models[<overrideKey>] ->
//	"" (caller surfaces missing-config error)
//
// Params merge: level Params copied first, then Project-level Params
// inserted only for keys NOT already set at the level -- i.e., level
// wins on key conflict.
func ResolveProvider(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) pkgdispatch.ProviderSpec {
	key := levelOverrideKey(level)

	// Helper to read per-level overrides.
	levelCfg := levelConfigForDispatch(project, level)

	// A named profile owns model, protocol, auth, pricing and capacity together.
	if ref := endpointRef(project, level, false); ref != "" {
		resolved := resolveEndpointProfile(ref, helmDefaults)
		if project != nil && (levelCfg == nil || levelCfg.Endpoint == "") {
			if project.Spec.Subagent.Model != "" {
				resolved.Model = project.Spec.Subagent.Model
			}
			if project.Spec.Subagent.Vendor != "" {
				resolved.Vendor = project.Spec.Subagent.Vendor
			}
		}
		if levelCfg != nil {
			if levelCfg.Model != "" {
				resolved.Model = levelCfg.Model
			}
			if levelCfg.Vendor != "" {
				resolved.Vendor = levelCfg.Vendor
			}
			if len(levelCfg.Params) > 0 {
				resolved.Params = maps.Clone(levelCfg.Params)
			}
		}
		return resolved
	}

	// Resolve Model.
	var model string
	switch {
	case levelCfg != nil && levelCfg.Model != "":
		model = levelCfg.Model
	case project != nil && project.Spec.Subagent.Model != "":
		model = project.Spec.Subagent.Model
	default:
		if helmDefaults.Models != nil {
			model = helmDefaults.Models[key]
		}
	}

	// Merge Params — level overrides Project defaults on key conflict.
	var params map[string]string
	if levelCfg != nil && len(levelCfg.Params) > 0 {
		params = make(map[string]string, len(levelCfg.Params))
		maps.Copy(params, levelCfg.Params)
	}
	// (Project-level Params are not currently exposed on SubagentConfig
	// — LevelConfig.Params is the per-level extension; if a future
	// schema bump adds a top-level Subagent.Params, merge here with
	// "level wins on conflict" semantics.)

	return pkgdispatch.ProviderSpec{
		Vendor: resolveVendor(project, level, helmDefaults),
		Model:  model,
		Params: params,
	}
}

// vendorOverrideModelSatisfied is the shared D-06 explicit-model tier walk
// behind checkVendorOverrideRequiresModel (primary dispatch sites) and
// checkVerifierSeatVendorRequiresModel (the verifier chain, Phase 63 code
// review WR-01): true iff a model was authored at a tier that counts as
// EXPLICIT operator intent for the resolved non-default vendor — the
// level-config model, the project-tier model, or (WR-03) a chart-tier model
// that forms a provably coherent pair with vendor (see
// chartModelAgreesWithVendor). The chart's baked Anthropic per-level model
// under a non-default vendor still never counts.
func vendorOverrideModelSatisfied(project *tideprojectv1alpha3.Project, level, vendor string, helmDefaults ProviderDefaults) bool {
	key := levelOverrideKey(level)
	levelCfg := levelConfigForDispatch(project, level)

	if (levelCfg != nil && levelCfg.Model != "") ||
		(project != nil && project.Spec.Subagent.Model != "") {
		return true
	}

	// WR-03 (Phase 63 code review): the chart-tier model counts when it
	// forms a coherent pair with the resolved vendor, so a self-consistent
	// chart-level vendor+model default (subagent.levels.<level>: {vendor:
	// openai, model: gpt-5.4-mini} → TIDE_DEFAULT_VENDOR_<LEVEL> +
	// TIDE_DEFAULT_MODEL_<LEVEL>) dispatches instead of parking every
	// object permanently. The incoherent split this walk was built for — a
	// non-default vendor riding the chart's baked Anthropic model — still
	// parks, because claude-* rows never live in another vendor's table.
	if helmDefaults.Models != nil {
		if chartModel := helmDefaults.Models[key]; chartModel != "" && chartModelAgreesWithVendor(vendor, chartModel) {
			return true
		}
	}
	return false
}

// chartModelAgreesWithVendor reports whether model is a KNOWN model of
// vendor's compiled price table (internal/pricing — TIDE's one compiled
// model↔vendor source of truth), resolved the same way billing resolves it:
// exact hit first, then one -YYYYMMDD dated-alias strip, NEVER prefix or
// family guessing (pricing.Lookup's own documented posture). A miss returns
// false — fail-closed: D-06 never admits a chart pair it cannot positively
// attribute to the vendor, and the park message's remediation (an explicit
// CR-tier model) always works regardless of table membership.
func chartModelAgreesWithVendor(vendor, model string) bool {
	table, ok := tidepricing.Table(vendor)
	if !ok {
		return false
	}
	_, hit := tidepricing.Lookup(table, vendor, model)
	return hit
}

// checkVerifierVendorOverrideRequiresModel is the D-06 explicit-model check
// for the VERIFIER dispatch chain (Phase 63 code review WR-01):
// resolveVerifierVendor/resolveVerifierModel resolve through DIFFERENT tiers
// than resolveVendor/ResolveProvider, so checkVendorOverrideRequiresModel
// cannot cover them — it would test the wrong vendor against the wrong
// resolution. Without this check, TIDE_VERIFIER_VENDOR=openai (chart tier)
// with no TIDE_VERIFIER_MODEL borrowed the level executor's chart-default
// Claude model id and dispatched openai:claude-* — a doomed Job the LangGraph
// image's init_chat_model rejects, looping fail-closed BLOCKED verdicts to
// VerifyHalted instead of parking loudly.
//
// The verify tier's own chart model (subagent.verify.model /
// TIDE_VERIFIER_MODEL) counts as explicit here — it is the verify tier's own
// knob, set alongside subagent.verify.vendor (D-08's pair) — and the
// executor-chain explicit tiers (level/project model) count exactly as they
// do for the primary sites.
func checkVerifierVendorOverrideRequiresModel(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) (ok bool, message string) {
	vendor := resolveVerifierVendor(project, level, chartDefaults, helmDefaults)
	return checkVerifierSeatVendorRequiresModel(project, level, vendor, "", chartDefaults, helmDefaults)
}

// checkVerifierSeatVendorRequiresModel is the seat-generic core behind
// checkVerifierVendorOverrideRequiresModel: vendor is the seat's (or the
// single verifier's) already-resolved vendor, and seatExplicitModel is the
// seat's OWN configured model ("" when the seat rides the shared fallback —
// callers pass "" for a resolved seat model that equals the fallback, since
// a borrowed model is exactly what D-06 exists to reject). Panel/tournament
// seat loops call this directly (via verifierSeatVendorGate) because a
// per-seat vendor override with no per-seat model is the same doomed
// cross-vendor pair at seat granularity.
func checkVerifierSeatVendorRequiresModel(project *tideprojectv1alpha3.Project, level, vendor, seatExplicitModel string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) (ok bool, message string) {
	if ref := endpointRef(project, level, true); ref != "" {
		provider := resolveEndpointProfile(ref, helmDefaults)
		if err := provider.ValidateEndpoint(project.Namespace); err != nil {
			return false, err.Error()
		}
		if vendor != provider.Vendor || (seatExplicitModel != "" && seatExplicitModel != provider.Model) {
			return false, "verifier override conflicts with inference endpoint"
		}
		return true, ""
	}

	if vendor == "anthropic" {
		return true, ""
	}
	if seatExplicitModel != "" {
		return true, ""
	}
	if chartDefaults.Model != "" {
		return true, ""
	}
	if vendorOverrideModelSatisfied(project, level, vendor, helmDefaults) {
		return true, ""
	}

	key := levelOverrideKey(level)
	return false, fmt.Sprintf(
		"verifier at level %q resolved vendor %q with no explicit verifier or executor model (D-06); "+
			"a non-default verifier vendor requires an explicit model — set subagent.verify.model "+
			"(TIDE_VERIFIER_MODEL), a per-seat model, Levels.%s.Model, or Spec.Subagent.Model",
		level, vendor, key,
	)
}

// TidepoolRails carries the resolved fan-out/reduce (tidepool) cost/OOM
// rails for a single dispatch level (Phase 56 FAN-02) — the ONE resolved-
// rails source every tidepool materialization and dispatch-admission site
// consumes (56-04's planner ceiling injection, 56-05's admission rails), so
// there is no re-resolution drift between them.
type TidepoolRails struct {
	// MaxShape is the per-shape ceiling: the maximum N a single tidepool at
	// this level may declare.
	MaxShape int

	// AggregateCap is the per-wave aggregate cap (D-12) — project-wide, not
	// per-level (it bounds total fanned sibling Jobs across ALL tidepools
	// sharing a derived wave, regardless of which level materialized them).
	AggregateCap int
}

// ResolveTidepoolRails walks the Project.Spec.Fanout precedence chain for the
// given dispatch level (Phase 56 FAN-02), mirroring ResolveProvider's three-tier chain shape:
//
//	MaxShape:     project.Spec.Fanout.Levels.<level>.MaxShape ->
//	              project.Spec.Fanout.MaxShape ->
//	              helmDefaults.MaxShapes[level] ->
//	              compiled 5
//	AggregateCap: project.Spec.Fanout.AggregateCap ->
//	              helmDefaults.AggregateCap ->
//	              compiled 10
//
// FanoutLevelOverrides carries a Task entry only; any other level resolves
// through the project-wide/helm/compiled tiers directly. nil project and nil
// project.Spec.Fanout both fall through cleanly.
//
// AggregateCap is deliberately project-wide, never per-level (D-12): it
// bounds the total fanned sibling Jobs a single derived wave may contain
// across ALL tidepools sharing that wave, not any one level's contribution.
//
// D-10: this resolver NEVER clamps a Project-authored value — an
// over-ceiling shape is a REJECT/PARK/HOLD decision made by the
// dispatch-site caller, not a silent rewrite here.
func ResolveTidepoolRails(project *tideprojectv1alpha3.Project, level string, helmDefaults FanoutDefaults) TidepoolRails {
	var levelCfg *tideprojectv1alpha3.FanoutLevelConfig
	if level == "task" && project != nil && project.Spec.Fanout != nil && project.Spec.Fanout.Levels != nil {
		levelCfg = project.Spec.Fanout.Levels.Task
	}

	var maxShape int
	switch {
	case levelCfg != nil && levelCfg.MaxShape != nil:
		maxShape = int(*levelCfg.MaxShape)
	case project != nil && project.Spec.Fanout != nil && project.Spec.Fanout.MaxShape != nil:
		maxShape = int(*project.Spec.Fanout.MaxShape)
	case helmDefaults.MaxShapes != nil && helmDefaults.MaxShapes[level] > 0:
		maxShape = helmDefaults.MaxShapes[level]
	default:
		maxShape = 5
	}

	var aggregateCap int
	switch {
	case project != nil && project.Spec.Fanout != nil && project.Spec.Fanout.AggregateCap != nil:
		aggregateCap = int(*project.Spec.Fanout.AggregateCap)
	case helmDefaults.AggregateCap > 0:
		aggregateCap = helmDefaults.AggregateCap
	default:
		aggregateCap = 10
	}

	return TidepoolRails{MaxShape: maxShape, AggregateCap: aggregateCap}
}

// resolveVerifierModel resolves the model identifier a verifier dispatch
// (Task/plan-check/level-verify) uses, per D-02's two-REAL-tier precedence
// (RESEARCH Finding 6 (a)):
//
//	chartDefaults.Model (subagent.verify.model, chart-tier) ->
//	ResolveProvider(project, level, helmDefaults).Model (today's borrow of
//	the level executor's own resolved model)
//
// The FULL intended precedence, per Finding 6, would have added an authored
// name-ref selector ABOVE the chart tier, but that selector (VerificationSpec.
// Evaluator, carried through the loop policy's own evaluator-name-ref field)
// carried no registry and was removed in Phase 62 (OVR-04) as dead config
// with zero resolvers. This function deliberately implements only the two
// REAL tiers below it (a registry is future work, and would slot in ABOVE
// the chart tier without restructuring this function).
//
// When chartDefaults.Model is empty, behavior is byte-identical to every
// pre-Phase-53 call site's inline ResolveProvider(...).Model borrow.
func resolveVerifierModel(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if ref := endpointRef(project, level, true); ref != "" {
		return resolveEndpointProfile(ref, helmDefaults).Model
	}
	if chartDefaults.Model != "" {
		return chartDefaults.Model
	}
	return ResolveProvider(project, level, helmDefaults).Model
}

// resolveVerifierVendor resolves the vendor identifier a verifier dispatch
// (Task/plan-check/level-verify) uses, mirroring resolveVerifierModel's
// exact two-tier precedence (Phase 54 D-07/D-08):
//
//	chartDefaults.Vendor (subagent.verify.vendor, chart-tier, D-08 — the
//	verify tier's own knob for cross-provider evaluator diversity) ->
//	ResolveProvider(project, level, helmDefaults).Vendor (today's borrow of
//	the level executor's own resolved vendor)
//
// D-08: verification can deliberately run on a different provider than
// authoring (evaluator-independence doctrine) — chartDefaults.Vendor is the
// escape hatch for that, exactly like resolveVerifierModel's chart-tier
// Model override. When chartDefaults.Vendor is empty, behavior is
// byte-identical to the level's own ResolveProvider(...).Vendor.
func resolveVerifierVendor(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if ref := endpointRef(project, level, true); ref != "" {
		return resolveEndpointProfile(ref, helmDefaults).Vendor
	}
	if chartDefaults.Vendor != "" {
		return chartDefaults.Vendor
	}
	return ResolveProvider(project, level, helmDefaults).Vendor
}

// resolveImage walks Project.Spec.Subagent precedence chain for the given
// dispatch level, first mapping it to its Levels.<overrideKey> slot via
// levelOverrideKey (D-02), and returns the resolved subagent container image
// reference.
//
//	Levels.<overrideKey>.Image → Spec.Subagent.Image → helmDefaults.Image → ""
//
// An empty return means no image was configured; callers must surface this
// as a config error rather than dispatching a Job with an empty image field.
// Post-D-02, every dispatch level maps to a real Levels.<overrideKey> slot —
// the "project" level's prior silent fall-through (the CRD had no
// Levels.Project) is dead: it now resolves via the Levels.Milestone slot.
func resolveImage(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) string {
	levelCfg := levelConfigForDispatch(project, level)
	switch {
	case levelCfg != nil && levelCfg.Image != "":
		return levelCfg.Image
	case project != nil && project.Spec.Subagent.Image != "":
		return project.Spec.Subagent.Image
	default:
		return helmDefaults.Image
	}
}

// dispatchLevelForTask returns the dispatch level a Task's Job should
// resolve config against: task.Spec.Rung when non-empty, else "task" (the
// pre-Phase-57 default, byte-identical for every Task without a rung).
//
// The rung is read from TaskSpec.Rung ONLY — it is deliberately not a
// DispatchOverride field (plan 57-03, operator ruling: a shadow pair
// compares two runtimes at ONE rung, so a cross-rung pair is structurally
// unrepresentable rather than expressible-then-rejected). Reaching through
// DispatchOverride for a rung is the tell that this placement was misread.
//
// The CRD admits only the "task" rung, which resolves through Levels.Task.
func dispatchLevelForTask(task *tideprojectv1alpha3.Task) string {
	if task != nil && task.Spec.Rung != "" {
		return task.Spec.Rung
	}
	return "task"
}

// resolveTaskImage is resolveImage's override-aware wrapper for a Task
// dispatch (Phase 57 D-01). It leaves resolveImage itself untouched — every
// existing planner call site keeps resolving byte-identically — and adds one
// higher-precedence tier plus rung-aware level selection:
//
//	task.Spec.DispatchOverride.Image → Levels.<levelOverrideKey(dispatchLevel)>.Image →
//	 Spec.Subagent.Image → helmDefaults.Image → ""
//
// An override with an empty Image field falls through to the normal chain —
// a sibling that overrides only Vendor/Model must not blank out its image.
// dispatchLevelForTask supplies the dispatch level: an unmarked Task
// resolves at "task" exactly as before; a rung-marked sibling resolves
// through the rung's own Levels.<key> tier.
func resolveTaskImage(project *tideprojectv1alpha3.Project, task *tideprojectv1alpha3.Task, helmDefaults ProviderDefaults) string {
	if task != nil && task.Spec.DispatchOverride != nil && task.Spec.DispatchOverride.Image != "" {
		return task.Spec.DispatchOverride.Image
	}
	return resolveImage(project, dispatchLevelForTask(task), helmDefaults)
}

// resolveTaskProvider is ResolveProvider's override-aware wrapper for a Task
// dispatch (Phase 57 D-01). It leaves ResolveProvider itself untouched and
// starts from its normal rung-aware result, then overwrites Vendor and/or
// Model from a non-nil DispatchOverride's non-empty fields:
//
//	task.Spec.DispatchOverride.Vendor → Levels.<levelOverrideKey(dispatchLevel)>.Vendor →
//	 Spec.Subagent.Vendor → helmDefaults.PerLevelVendors[key] → "anthropic"
//	task.Spec.DispatchOverride.Model → Levels.<levelOverrideKey(dispatchLevel)>.Model →
//	 Spec.Subagent.Model → helmDefaults.Models[key] → ""
//
// An override that sets only Vendor (or only Model) leaves the other field
// resolved from the normal chain — the partial-override fallthrough. Params
// are untouched by the override; they are not part of DispatchOverride's
// scope (Phase 57 D-01 scope fence).
func resolveTaskProvider(project *tideprojectv1alpha3.Project, task *tideprojectv1alpha3.Task, helmDefaults ProviderDefaults) pkgdispatch.ProviderSpec {
	provider := ResolveProvider(project, dispatchLevelForTask(task), helmDefaults)
	if task != nil && task.Spec.DispatchOverride != nil {
		if task.Spec.DispatchOverride.Vendor != "" {
			provider.Vendor = task.Spec.DispatchOverride.Vendor
		}
		if task.Spec.DispatchOverride.Model != "" {
			provider.Model = task.Spec.DispatchOverride.Model
		}
	}
	return provider
}

// resolveAgentIdentity walks the D-03 precedence chain for the committer/author
// identity TIDE stamps at all three commit sites (SIGN-01), returning the
// resolved (name, email) pair. Each field resolves independently:
//
//	project.Spec.Git.AgentName  → helmDefaults.AgentName  → pkggit.DefaultAgentName
//	project.Spec.Git.AgentEmail → helmDefaults.AgentEmail → pkggit.DefaultAgentEmail
//
// Resolution is pure — it never reads the environment (the manager's job is to
// carry the chart tier into helmDefaults; see cmd/manager/env.go). Both
// project and project.Spec.Git are nil-checked (Spec.Git is *GitConfig,
// Pitfall 7), so a nil project or an absent GitConfig resolves cleanly to the
// chart tier or the compiled default. Non-empty is the override signal at every
// tier, matching resolveImage.
func resolveAgentIdentity(project *tideprojectv1alpha3.Project, helmDefaults ProviderDefaults) (name, email string) {
	name = pkggit.DefaultAgentName
	email = pkggit.DefaultAgentEmail

	if helmDefaults.AgentName != "" {
		name = helmDefaults.AgentName
	}
	if helmDefaults.AgentEmail != "" {
		email = helmDefaults.AgentEmail
	}

	if project != nil && project.Spec.Git != nil {
		if project.Spec.Git.AgentName != "" {
			name = project.Spec.Git.AgentName
		}
		if project.Spec.Git.AgentEmail != "" {
			email = project.Spec.Git.AgentEmail
		}
	}

	return name, email
}

// checkDispatchHolds centralizes the planner-tier project-scoped dispatch-holds
// gate chain shared by MilestoneReconciler, PhaseReconciler, PlanReconciler,
// and (as of Phase 51 D-09) TaskReconciler's gateChecks (item 7, Phase 41 D-07
// — the seed's "finish an extraction the codebase already started"). The
// order — Billing(30s) → Failure(30s) → Verify(30s) → Budget(30s) → Import(5s)
// — and the requeue literals are load-bearing: this is the enforcement point
// that stops dispatch Job creation (and therefore LLM spend) on BillingHalt /
// FailureHalt / VerifyHalt / BudgetBlocked / import-pending. A swap in order
// or interval is a spend-gate bypass or an over-holding regression, not a
// cosmetic change (T-41-05a/b).
//
// Phase 51 D-09 folds two carried-forward todos: TaskReconciler's gateChecks
// now DELEGATES to this helper (previously it checked Import SECOND,
// immediately after parent-approval, before Billing/Failure/Budget — see
// .planning/todos/pending/2026-07-12-task-dispatch-gate-order-divergence.md,
// closed). Task still adds two task-only holds with no planner-tier
// counterpart here — the legacy BudgetExceeded phase fallback and the
// BUDGET-03 reservation-headroom check — both applied by gateChecks AFTER
// calling this helper.
//
// nil-safe: a nil project is not a hold (matches checkBillingHalt /
// checkFailureHalt / checkVerifyHalt / checkBudgetBlocked's own nil-safe
// wrappers).
func checkDispatchHolds(ctx context.Context, project *tideprojectv1alpha3.Project, level, objName string) (held bool, result ctrl.Result) {
	if project == nil {
		return false, ctrl.Result{}
	}

	// Phase 13 HALT-01 / D-05: third dispatch-entry hold (after CheckRejected +
	// parent-approval); park, never fail; cleared by tide resume.
	// Position: BEFORE pool acquire and BEFORE Job creation (Pitfall 2).
	if checkBillingHalt(project) {
		logf.FromContext(ctx).V(1).Info("dispatch held: project billing halt",
			"level", level, "name", objName, "project", project.Name)
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}
	}
	// Phase 25 DISP-02 / D-02b: conservative failure halt hold.
	// Execution-only (not planner) — gates dispatch when ConditionFailureHalt=True.
	// Park (never fail); cleared by `tide resume --retry-failed`.
	if checkFailureHalt(project) {
		logf.FromContext(ctx).V(1).Info("dispatch held: project failure halt (conservative profile)",
			"level", level, "name", objName, "project", project.Name)
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}
	}
	// Phase 51 ESC-02 / D-09: VerifyHalt hold. Gates BOTH tiers (unlike
	// FailureHalt, which is execution-only) — a BLOCKED verify means the
	// artifact tree the next dispatch would build on is suspect, at every
	// level. Park (never fail); cleared by `tide resume`.
	if checkVerifyHalt(project) {
		logf.FromContext(ctx).V(1).Info("dispatch held: project verify halt",
			"level", level, "name", objName, "project", project.Name)
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}
	}
	// Phase 14 BUDGET-02 / D-04: BudgetBlocked hold (operator cap) — separate from
	// BillingHalt (provider billing); both may be true simultaneously.
	if checkBudgetBlocked(project) && !budget.IsBypassed(project, time.Now()) {
		logf.FromContext(ctx).V(1).Info("dispatch held: project budget blocked",
			"level", level, "name", objName, "project", project.Name)
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}
	}

	return false, ctrl.Result{}
}

func endpointRef(project *tideprojectv1alpha3.Project, level string, verifier bool) string {
	if project == nil {
		return ""
	}
	if verifier && project.Spec.Subagent.VerifierEndpoint != "" {
		return project.Spec.Subagent.VerifierEndpoint
	}
	cfg := levelConfigForDispatch(project, level)
	if cfg != nil && cfg.Endpoint != "" {
		return cfg.Endpoint
	}
	return project.Spec.Subagent.Endpoint
}

func resolveEndpointProfile(ref string, defaults ProviderDefaults) pkgdispatch.ProviderSpec {
	e, ok := defaults.Endpoints[ref]
	if !ok {
		return pkgdispatch.ProviderSpec{EndpointRef: ref}
	}
	return pkgdispatch.ProviderSpec{EndpointRef: ref, Endpoint: &e, Vendor: e.Vendor(), Model: e.Model}
}

func resolveVerifierProvider(project *tideprojectv1alpha3.Project, level, vendor, model string, defaults ProviderDefaults) pkgdispatch.ProviderSpec {
	if ref := endpointRef(project, level, true); ref != "" {
		return resolveEndpointProfile(ref, defaults)
	}
	return pkgdispatch.ProviderSpec{Vendor: vendor, Model: model}
}

func resolveVerifierSeatProvider(project *tideprojectv1alpha3.Project, level string, seat pkgdispatch.VerifyPanelSeat, defaults ProviderDefaults) pkgdispatch.ProviderSpec {
	p := resolveVerifierProvider(project, level, seat.Vendor, seat.Model, defaults)
	// A panel cannot silently replace its authored vendor/model with a profile.
	p.Vendor = seat.Vendor
	p.Model = seat.Model
	return p
}
