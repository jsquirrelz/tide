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
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	tidepricing "github.com/jsquirrelz/tide/internal/pricing"
	"github.com/jsquirrelz/tide/internal/reporter"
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

// spawnReporterIfNeeded idempotently spawns the tide-reporter reader Job for a
// planner-level Job completion (Option C / T-09-13: AlreadyExists on Create is
// success; a pre-existing reporter Job means this completion was already
// observed). Returns a non-nil error only when the Get/Create against the API
// fails; a missing ReporterImage (stub/test path) or an unresolved parent
// Project is a no-op success (mirrors the prior inline blocks in
// milestone_controller.go / phase_controller.go).
//
// pvcName is the caller's configured shared-PVC name (r.sharedPVCName()) so
// the reporter mounts the same claim the planner Job wrote out.json to;
// BuildReporterJob falls back to defaultSharedPVCName when empty.
//
// opts is passed through to BuildReporterJob unmodified (46 D-05: the caller
// constructs the full ReporterOptions — ReporterImage, TraceParent,
// OTLPEndpoint, SkipMessageSpans (Phase 45/ADAPT-01 — the caller's fresh
// vendor capability lookup), and the SessionID/MetadataJSON/Tags enrichment
// triple — rather than this function taking six-plus trailing positional
// params; the struct-parameter shape was adopted in Phase 46 to keep this
// signature from growing unreadable as ReporterOptions gains fields).
// opts.ReporterImage == "" is the skip signal, checked first.
func spawnReporterIfNeeded(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	parent metav1.Object,
	project *tideprojectv1alpha3.Project,
	parentKind string,
	pvcName string,
	opts ReporterOptions,
) error {
	logger := logf.FromContext(ctx)
	if opts.ReporterImage == "" {
		logger.V(1).Info("skipping reporter Job spawn: ReporterImage not configured",
			"parentKind", parentKind, "parent", parent.GetName())
		return nil
	}
	if project == nil {
		return nil
	}
	reporterJobName := fmt.Sprintf("tide-reporter-%s", parent.GetUID())
	var existing batchv1.Job
	if gErr := c.Get(ctx, types.NamespacedName{Name: reporterJobName, Namespace: parent.GetNamespace()}, &existing); gErr != nil {
		if !apierrors.IsNotFound(gErr) {
			return fmt.Errorf("get reporter job %s: %w", reporterJobName, gErr)
		}
		// Not found — spawn it (first completion observation).
		reporterJob := BuildReporterJob(parent, project, pvcName, string(parent.GetUID()), parentKind, opts, scheme)
		if cErr := c.Create(ctx, reporterJob); cErr != nil {
			if !apierrors.IsAlreadyExists(cErr) {
				return fmt.Errorf("create reporter job %s: %w", reporterJobName, cErr)
			}
		} else {
			logger.Info("spawned reporter Job", "job", reporterJobName,
				"parentKind", parentKind, "parent", parent.GetName())
		}
		return nil
	}
	logger.V(1).Info("reporter Job already exists; skipping spawn (T-09-13)", "job", reporterJobName)
	return nil
}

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
// Pool fields (PlannerPool, ExecutorPool), WatchNamespace, Recorder, and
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

	// ReporterImage is the image ref for the tide-reporter reader Job. When
	// empty, spawning the reader Job is skipped.
	ReporterImage string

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

// levelOverrideKey maps a dispatch level (the 5-valued identity string
// carried in EnvelopeIn.Level, the tideproject.k8s/level Job label, and the
// subagent template-selection switch) to the Subagent.Levels override slot it
// resolves against (D-02 semantic rename, folded todo
// 2026-07-03-project-level-subagent-override-slot.md). Each Levels.X key now
// means "level X is planned by this model" (the reading operators already
// had) rather than "the model the X-named CR's OWN dispatch uses":
//
//	project   (authors MILESTONE.md) -> Levels.Milestone
//	milestone (authors phase briefs) -> Levels.Phase
//	phase     (authors PLAN.md)      -> Levels.Plan
//	plan      (authors the task DAG) -> Levels.Plan (D-11 collapse: same slot
//	                                     as "phase" -- both are "planning the
//	                                     plan's content")
//	task      (task execution)       -> Levels.Task (unchanged -- was never
//	                                     off-by-one)
//	system    (System-loop evaluator, -> Levels.Task (the other verifier
//	           Phase 55)                 tier: no Levels.system slot exists
//	                                     and the chart wires no system-tier
//	                                     default model, so resolving
//	                                     "system" to itself left Model ""
//	                                     on per-level-model installs and
//	                                     every system dispatch failed
//	                                     opaquely in the Python verifier)
//
// This is an override-key remap only -- dispatch identity (the level string
// itself) is untouched; every call site keeps passing its existing literal.
// Any level not in this table (none exist in production) resolves to itself.
func levelOverrideKey(level string) string {
	switch level {
	case "project":
		return "milestone"
	case "milestone":
		return "phase"
	case "phase":
		return "plan"
	case "plan":
		return "plan"
	case "task":
		return "task"
	case "system":
		return "task"
	default:
		return level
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

// checkVendorOverrideRequiresModel implements the D-06 resolution-time
// fail-closed check (Phase 63 PROV-01): selecting a NON-default vendor at a
// level with no explicit model anywhere in the chain must park the object
// loudly instead of dispatching against a wrong-vendor model id.
//
// Distinguishing "the resolved model came from the chart's Anthropic
// per-level default" from "the operator set an explicit model" requires
// knowing WHICH tier the model came from — a single-object CEL rule cannot
// see the Project-level Spec.Subagent.Model fallback tier (63-RESEARCH Open
// Question 2), so this check walks the SAME tiers ResolveProvider walks and
// treats the tiers ABOVE the chart default (level model, then project
// model) as satisfying the requirement when the vendor is non-default. The
// chart-default model tier counts ONLY when it forms a provably coherent
// pair with the resolved vendor — the chart model is a known model of that
// vendor's compiled price table (WR-03, Phase 63 code review: a
// self-consistent chart-level vendor+model default like
// subagent.levels.task {vendor: openai, model: gpt-5.4-mini} must dispatch,
// not park permanently). An UNKNOWN or wrong-family chart model still never
// counts, even though ResolveProvider itself happily falls through to it
// for dispatch purposes — an Anthropic model id silently reaching an OpenAI
// dispatch is precisely the misconfiguration D-06 exists to reject.
//
// ok=true means no D-06 violation (dispatch may proceed unmodified). This is
// also the answer whenever the resolved vendor is the compiled default
// ("anthropic"): the chart's own per-level Anthropic default model covers
// that case by construction, so no explicit-model requirement applies.
// ok=false means a violation: message names the offending level and vendor,
// mirroring vendorGateCheck's park-not-fail message shape
// (unsupported_vendor.go) for a caller to wire into
// ConditionUnsupportedVendor with a distinct, D-06-naming reason string —
// this function itself does not set any condition.
func checkVendorOverrideRequiresModel(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) (ok bool, message string) {
	if ref := endpointRef(project, level, false); ref != "" {
		provider := ResolveProvider(project, level, helmDefaults)
		if err := provider.ValidateEndpoint(project.Namespace); err != nil {
			return false, err.Error()
		}
		return true, ""
	}
	vendor := resolveVendor(project, level, helmDefaults)
	if vendor == "anthropic" {
		return true, ""
	}

	if vendorOverrideModelSatisfied(project, level, vendor, helmDefaults) {
		return true, ""
	}

	key := levelOverrideKey(level)
	return false, fmt.Sprintf(
		"level %q resolved vendor %q with no explicit model set at the level or project tier, "+
			"and no chart-tier model known to belong to that vendor (D-06); a non-default vendor "+
			"requires an explicit model — set Levels.%s.Model or Spec.Subagent.Model",
		level, vendor, key,
	)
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
// given dispatch level (Phase 56 FAN-02; level-generic extension Phase 59
// FAN-04), mirroring ResolveProvider's three-tier chain shape:
//
//	MaxShape:     project.Spec.Fanout.Levels.<level>.MaxShape ->
//	              project.Spec.Fanout.MaxShape ->
//	              helmDefaults.MaxShapes[level] ->
//	              compiled 5
//	AggregateCap: project.Spec.Fanout.AggregateCap ->
//	              helmDefaults.AggregateCap ->
//	              compiled 10
//
// FanoutLevelOverrides carries Task/Phase/Milestone/Project entries (Phase 56
// shipped Task-only; Phase 59 FAN-04 extended it to the three seams a
// generate-and-filter round dispatches at — grow-per-consumer, OQ-2). Any
// other level string — notably "plan", which carries NO Levels entry of its
// own (IN-01, Phase 59 code review: it does NOT share the phase entry's
// ceiling) — resolves through the project-wide/helm/compiled tiers
// directly, same as an unset per-level override would; a plan-level
// generate-filter round therefore cannot be capped independently of the
// project-wide MaxShape today (add a Plan *FanoutLevelConfig +
// case "plan" here if that asymmetry ever bites). nil project and nil
// project.Spec.Fanout both fall through cleanly (no panics — mirrors
// ResolveProvider's nil-guards). This resolver is the ONE level-generic
// entry point every dispatch-admission site (task-sibling rails, the
// generate-filter round trigger) calls — no second per-level resolution
// path.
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
	if project != nil && project.Spec.Fanout != nil && project.Spec.Fanout.Levels != nil {
		switch level {
		case "task":
			levelCfg = project.Spec.Fanout.Levels.Task
		case "phase":
			levelCfg = project.Spec.Fanout.Levels.Phase
		case "milestone":
			levelCfg = project.Spec.Fanout.Levels.Milestone
		case "project":
			levelCfg = project.Spec.Fanout.Levels.Project
		}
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

// resolveTaskFanoutMaxShape resolves the per-shape fan-out ceiling that
// governs the Task children a "plan"-level planner dispatch MAY emit
// (Phase 56 D-11) — the SAME resolved value the reporter's
// TIDE_FANOUT_MAXSHAPE_TASK enforcement env is stamped with at the same
// dispatch site (T-56-04-03: one resolution point, so the planner's prompt
// promise and the reporter's enforcement can never drift). "task" is
// hardcoded: only Task children ever carry a tidepool block this phase
// (OQ-2 — Task-level tidepools only), and the plan level is the only
// planner tier that emits Task children.
func resolveTaskFanoutMaxShape(project *tideprojectv1alpha3.Project, fanoutDefaults FanoutDefaults) int {
	return ResolveTidepoolRails(project, "task", fanoutDefaults).MaxShape
}

// projectLevelVerificationDefault returns the Project's per-level
// verification default for the given dispatch level ("task"|"plan"|
// "phase"|"milestone"|"project"), or nil when the Project is nil or the
// matching VerificationDefaults field is unset. Mirrors resolveImage's
// per-level-key switch (above) over the D-01 Project.Spec.Verification map
// instead of Subagent.Levels — unlike model/image selection, which keys
// through levelOverrideKey's planning-role remap, verification is authored
// per dispatch level directly (Gates precedent: project_types.go:39-51).
func projectLevelVerificationDefault(project *tideprojectv1alpha3.Project, level string) *tideprojectv1alpha3.VerificationSpec {
	if project == nil {
		return nil
	}
	switch level {
	case "task":
		return project.Spec.Verification.Task
	case "plan":
		return project.Spec.Verification.Plan
	case "phase":
		return project.Spec.Verification.Phase
	case "milestone":
		return project.Spec.Verification.Milestone
	case "project":
		return project.Spec.Verification.Project
	default:
		return nil
	}
}

// resolveAuthoredVerification walks the D-01 Task > Plan > Project
// precedence chain and returns the authored VerificationSpec for the given
// level, or the zero value when nothing was authored anywhere (the "stage is
// off" signal — an empty GateCommand). "Authored" is tested by
// GateCommand != "", the same activation key hasVerificationContract
// (task_controller.go) already uses, so a Draft contract with no GateCommand
// never activates a stage.
//
// This is the SINGLE shared precedence walk both ResolveVerificationSpec and
// ResolveLoopPolicy build on (SC3 — one resolver, not per-level variants).
func resolveAuthoredVerification(project *tideprojectv1alpha3.Project, plan *tideprojectv1alpha3.Plan, task *tideprojectv1alpha3.Task, level string) tideprojectv1alpha3.VerificationSpec {
	switch {
	case level == "task" && task != nil && task.Spec.Verification.GateCommand != "":
		return task.Spec.Verification
	case level == "plan" && plan != nil && plan.Spec.Verification.GateCommand != "":
		return plan.Spec.Verification
	default:
		if lvl := projectLevelVerificationDefault(project, level); lvl != nil {
			return *lvl
		}
		return tideprojectv1alpha3.VerificationSpec{}
	}
}

// ResolveVerificationSpec is a thin exported wrapper over
// resolveAuthoredVerification. Dispatch sites call this (not
// ResolveLoopPolicy) when they need the raw contract fields
// (GateCommand/Commands/RequiredArtifacts) to build a verifier envelope —
// ResolveLoopPolicy's job is turning the same authored spec into loop-repeat
// parameters (MaxIterations/EscalationPolicy), not carrying the contract
// fields themselves.
func ResolveVerificationSpec(project *tideprojectv1alpha3.Project, plan *tideprojectv1alpha3.Plan, task *tideprojectv1alpha3.Task, level string) tideprojectv1alpha3.VerificationSpec {
	return resolveAuthoredVerification(project, plan, task, level)
}

// verificationEnabledForLevel is the SINGLE chokepoint (D-04) that decides
// whether verification is enabled for a dispatch level, given the Project's
// authored per-level default and the chart-supplied VerifyDefaults.
// Precedence: an authored Project-scope entry
// (projectLevelVerificationDefault != nil) is explicitly ON — operator
// intent on the CR outranks the install default; otherwise the chart's
// per-level Enabled flag applies; otherwise off.
//
// This phase deliberately has no authored-but-disabled knob (CONTEXT
// Deferred: per-Project opt-out) — an authored entry always means ON. The
// gate applies at dispatch (this helper), never at planner contract
// authoring (D-04): planners keep authoring verification contracts
// unconditionally, and flipping the chart posture on later activates
// already-authored contracts without re-planning.
func verificationEnabledForLevel(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults) bool {
	if projectLevelVerificationDefault(project, level) != nil {
		return true
	}
	if chartDefaults.Levels == nil {
		return false
	}
	return chartDefaults.Levels[level].Enabled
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

// resolveVerifyPanelSeats resolves the K-seat adversarial-verification
// judge panel (Phase 58 FAN-03) for level's chart-configured Panel
// (chartDefaults.Levels[level].Panel), applying the SAME two-tier
// chart-then-ResolveProvider precedence resolveVerifierVendor/
// resolveVerifierModel already use, per seat.
//
// No panel configured (nil) or a configured K<=1 both resolve to exactly
// one seat with NO overrides — the zero pkgdispatch.VerifyPanelSeat value
// (Assumption A3). Callers gate on len(seats)<=1 to mean "run today's
// single-verifier dispatch path unchanged" and never read this degenerate
// seat's fields at all, so leaving them unresolved is intentional, not an
// oversight.
//
// For a real K>1 panel (already validated by pkgdispatch.
// ParseVerifyLevelDefaults/validateVerifyPanel at chart-parse time — every
// K>1 panel carries exactly K configured seats), each seat's empty
// Vendor/Model falls through to resolveVerifierVendor/resolveVerifierModel's
// existing single-verifier resolution (chart tier -> ResolveProvider
// borrow); Lens carries through verbatim regardless of vendor/model source
// (empty Lens renders the byte-identical prompt per 58-02's
// {{if .Verify.Lens}} block).
func resolveVerifyPanelSeats(project *tideprojectv1alpha3.Project, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) []pkgdispatch.VerifyPanelSeat {
	panel := chartDefaults.Levels["task"].Panel
	if panel == nil || panel.K <= 1 {
		return []pkgdispatch.VerifyPanelSeat{{}}
	}

	fallbackVendor := resolveVerifierVendor(project, "task", chartDefaults, helmDefaults)
	fallbackModel := resolveVerifierModel(project, "task", chartDefaults, helmDefaults)

	seats := make([]pkgdispatch.VerifyPanelSeat, panel.K)
	for i := 0; i < panel.K; i++ {
		var configured pkgdispatch.VerifyPanelSeat
		if i < len(panel.Seats) {
			configured = panel.Seats[i]
		}
		seat := configured
		if seat.Vendor == "" {
			seat.Vendor = fallbackVendor
		}
		if seat.Model == "" {
			seat.Model = fallbackModel
		}
		seats[i] = seat
	}
	return seats
}

// distinctSeatVendors returns the unique, order-stable set of a panel's
// resolved seat vendors — resolveVerifyPanelSeats has already filled every
// seat's Vendor (the configured override, or the base fallback vendor when
// unset), so this is the full electorate dispatchVerifyPanel is about to
// dispatch under. WR-03 (Phase 58 code review): every distinct vendor a
// seat could dispatch under must pass the same D-06 enabled-vendor gate
// every other dispatch chokepoint runs, not just the panel's base resolved
// vendor — an unsupported per-seat override must park (UnsupportedVendor)
// before any Job is created, never burn a real, billable, permanently-BLOCKED
// dispatch attempt.
func distinctSeatVendors(seats []pkgdispatch.VerifyPanelSeat) []string {
	seen := make(map[string]bool, len(seats))
	vendors := make([]string, 0, len(seats))
	for _, s := range seats {
		if s.Vendor == "" || seen[s.Vendor] {
			continue
		}
		seen[s.Vendor] = true
		vendors = append(vendors, s.Vendor)
	}
	return vendors
}

// effectiveVerifierConcurrencyCap returns the whole-panel admission
// ceiling — max(defaultVerifierConcurrencyCap, k) — so a K>2 panel is
// never strangled by a cap its own K seats alone exceed (RESEARCH Pitfall
// 1, Open Q3: raise the ceiling to the panel's own size rather than a
// per-seat defer that would starve seat 3+ indefinitely). A k<=1
// (non-panel) caller gets exactly defaultVerifierConcurrencyCap back,
// byte-identical to today.
func effectiveVerifierConcurrencyCap(k int) int {
	if k > defaultVerifierConcurrencyCap {
		return k
	}
	return defaultVerifierConcurrencyCap
}

// panelAdmissionInFlight mirrors verifierInFlightCount's exact List +
// terminal-exclusion logic (same role/project label match, same
// DeletionTimestamp + isJobTerminal exclusions), but excludes every Job
// whose name carries sharedPrefix instead of a single excludeJobName —
// Pitfall 1's whole-panel atomic admission needs "every OTHER verifier
// Job in flight," not "every Job but one," since a K-seat panel's own
// seats all share sharedPrefix (VerifierJobName(...)) and must never
// count against their OWN panel's admission (idempotent re-reconcile
// after a partial dispatch must not self-block).
func panelAdmissionInFlight(ctx context.Context, c client.Reader, ns, projectName, sharedPrefix string) (int, error) {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs,
		client.InNamespace(ns),
		client.MatchingLabels{
			"tideproject.k8s/role": "verifier",
			owner.LabelProject:     projectName,
		},
	); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		if strings.HasPrefix(jobs.Items[i].Name, sharedPrefix) {
			continue
		}
		if jobs.Items[i].DeletionTimestamp != nil {
			continue
		}
		if !isJobTerminal(&jobs.Items[i]) {
			n++
		}
	}
	return n, nil
}

// ResolveLoopPolicy is the phase's centerpiece (SC3): the ONE resolver
// function, keyed on level (not CRD kind), that every reconciler calls to
// decide gate policy — none of the five reconcilers may switch on CRD kind
// to pick verification behavior after this phase.
//
// It walks the same Task > Plan > Project precedence chain as
// ResolveVerificationSpec (resolveAuthoredVerification), then layers on
// level-default parameterization (D-02), with the Phase 53 chart tier
// (chartDefaults, subagent.verify.levels) sitting BELOW authored values and
// ABOVE the compiled fallbacks below:
//
//   - task:  MaxIterations resolves exactly as authored when set
//     (behavior-preserving — this is how the Phase 51 Task loop already
//     worked). When unset (0 — 0-at-repair-levels has always meant "unset",
//     never a legitimate authored zero), the chart's Levels["task"].
//     MaxIterations feeds in when > 0; otherwise MaxIterations stays 0 (the
//     pre-Phase-53 compiled default — no floor at task level).
//   - plan:  MaxIterations defaults to 1 when the authored spec leaves it
//     unset (an authored value still wins) — plan-check gets exactly one
//     re-plan by default. The chart tier slots in BETWEEN those two: when
//     unset AND the chart's Levels["plan"].MaxIterations > 0, the chart
//     value applies instead of the floor-to-1 compiled default.
//   - phase/milestone/project: MaxIterations is CLAMPED to 0
//     UNCONDITIONALLY, even when an authored contract OR the chart sets it
//     higher. D-07: there is no repair branch at these levels (REQUIREMENTS'
//     Out-of-Scope explicitly excludes auto-repair at Phase/Milestone/
//     Project) — the resolver encodes that as a structural clamp here, not
//     as a level-specific if-statement repeated at every dispatch call
//     site. The chart must not be able to re-open this clamp at any level.
//
// EscalationPolicy: an authored OnExhaustion always wins when set. When
// unset, the chart's Levels[level].OnExhaustion applies (any level — unlike
// MaxIterations, the escalation POLICY is a legitimate chart-configurable
// knob even at the MaxIterations:0 levels, since it still decides
// requireApproval vs. escalate on the single always-immediate exhaustion).
// When BOTH are unset, the compiled default differs by level — task/plan
// default to EscalationEscalate (preserves Phase 51's uniform Task-loop
// behavior at defaults, D-02's no-regression bar); phase/milestone/project
// default to EscalationRequireApproval (ROADMAP SC2: these levels "escalate
// straight to requireApproval").
//
// Level is stamped unconditionally from the level parameter (SC3's
// "loop-level field on LoopPolicy" is exactly this stamp — the authored
// VerificationSpec has no Level concept of its own).
//
// A level with no authored contract anywhere still returns level-default
// MaxIterations/EscalationPolicy values — callers gate dispatch on
// ResolveVerificationSpec(...).GateCommand != "" (the "stage is off" signal),
// not on this function's return value alone.
//
// chartDefaults with a nil/empty Levels map (no chart config) is
// byte-identical to every pre-Phase-53 caller's behavior.
func ResolveLoopPolicy(project *tideprojectv1alpha3.Project, plan *tideprojectv1alpha3.Plan, task *tideprojectv1alpha3.Task, level string, chartDefaults VerifyDefaults) tideprojectv1alpha3.LoopPolicy {
	spec := resolveAuthoredVerification(project, plan, task, level)
	chartLevel := chartDefaults.Levels[level]

	maxIter := spec.MaxIterations
	switch level {
	case "task":
		if maxIter == 0 && chartLevel.MaxIterations > 0 {
			maxIter = chartLevel.MaxIterations
		}
	case "plan":
		if maxIter == 0 && chartLevel.MaxIterations > 0 {
			maxIter = chartLevel.MaxIterations
		} else if maxIter == 0 {
			maxIter = 1
		}
	case "phase", "milestone", "project":
		// D-07: no repair branch at these levels — clamp unconditionally,
		// even when an authored contract OR the chart set MaxIterations > 0.
		maxIter = 0
	}

	escalation := tideprojectv1alpha3.EscalationPolicy(spec.OnExhaustion)
	if escalation == "" && chartLevel.OnExhaustion != "" {
		escalation = tideprojectv1alpha3.EscalationPolicy(chartLevel.OnExhaustion)
	}
	if escalation == "" {
		switch level {
		case "phase", "milestone", "project":
			escalation = tideprojectv1alpha3.EscalationRequireApproval
		default: // "task", "plan"
			escalation = tideprojectv1alpha3.EscalationEscalate
		}
	}

	return tideprojectv1alpha3.LoopPolicy{
		Level:            tideprojectv1alpha3.LoopLevel(level),
		MaxIterations:    maxIter,
		EscalationPolicy: escalation,
	}
}

// BuildPlannerEnvelope constructs and marshals an EnvelopeIn for a
// planner-level dispatch. Mirrors task_controller.go:buildEnvelopeIn
// (Phase 2) but at the planner level: sets Role="planner",
// Level=<level>, populates Provider via ResolveProvider, and reuses the
// Caps / ProxyEndpoint / SignedToken parameters supplied by the caller.
//
// parent is the up-stack CRD whose UID stamps EnvelopeIn.TaskUID (the
// field is named TaskUID for backward-compat with Phase 2's envelope
// schema, but it carries the parent's UID at the planner level — the
// semantic is "the dispatch this envelope drives" regardless of level).
//
// prompt is the level-appropriate prompt body the dispatching reconciler
// supplies; it is assigned verbatim to EnvelopeIn.Prompt so the real
// subagent's template render has the actual outcome to author against
// (defect #4: prior to this the field was never set and the real Claude
// planner saw an empty prompt). token and prompt are DISTINCT params —
// token is the credproxy HMAC, prompt is the authoring instruction. The
// project planner passes Project.Spec.OutcomePrompt; deeper planners pass
// the same outcome (the parent artifact context — MILESTONE.md, the phase
// brief, PLAN.md — lives on the PVC and the template instructs reading it,
// and ParentName flows through EnvelopeIn.Dispatch).
// outcomePromptOf returns project.Spec.OutcomePrompt, nil-safe: the deeper
// reconcilers resolve the owning Project by walking the parent chain
// (resolveProject / resolveProjectForPlan), which returns nil on a not-yet-
// visible chain. A nil project yields "" — the same empty-prompt shape the
// real subagent already guards (EMPTY_PROMPT warning) rather than a panic.
func outcomePromptOf(project *tideprojectv1alpha3.Project) string {
	if project == nil {
		return ""
	}
	return project.Spec.OutcomePrompt
}

// BuildPlannerEnvelope constructs and marshals an EnvelopeIn for a
// planner-level dispatch. The sharedContext parameter (Phase 20 D-07) is
// stamped byte-identically into EnvelopeIn.SharedContext for all wave siblings
// dispatched with the same parent-curated blob (CACHE-02 uniform population).
// Callers pass the parent CRD's Spec.SharedContext; test fixtures pass "".
func BuildPlannerEnvelope(level string, parent metav1.Object, project *tideprojectv1alpha3.Project, attempt int, token, prompt string, caps pkgdispatch.Caps, proxyEndpoint string, helmDefaults ProviderDefaults, sharedContext string) (pkgdispatch.EnvelopeIn, []byte, error) {
	envIn := pkgdispatch.EnvelopeIn{
		APIVersion:    pkgdispatch.APIVersionV1Alpha1,
		Kind:          pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:       string(parent.GetUID()),
		Role:          rolePlanner,
		Level:         level,
		Prompt:        prompt,
		Caps:          caps,
		ProxyEndpoint: proxyEndpoint,
		SignedToken:   token,
		Provider:      ResolveProvider(project, level, helmDefaults),
		SharedContext: sharedContext, // D-07: uniform stamp; empty for executor path (CACHE-02 lock)
	}

	// Stamp parentName into the dedicated Dispatch metadata field so the stub
	// planner can populate the child *Ref field (e.g. milestoneRef, phaseRef)
	// without querying the K8s API — parent.GetName() is the authoritative
	// source (T-07-03-03: parentName is metadata, not a secret). This is kept
	// out of Provider.Params (model-parameters-only) so the anthropic runner's
	// strict param allow-list is not tripped by dispatch metadata.
	envIn.Dispatch = &pkgdispatch.DispatchMeta{ParentName: parent.GetName()}

	data, err := json.Marshal(envIn)
	if err != nil {
		return pkgdispatch.EnvelopeIn{}, nil, fmt.Errorf("marshal planner envelope: %w", err)
	}
	return envIn, data, nil
}

// MaterializeChildCRDs delegates to reporter.MaterializeChildCRDs.
// The materialization machinery lives in internal/reporter so cmd/tide-reporter
// can import it without a back-edge to internal/controller (plan 09-04).
func MaterializeChildCRDs(ctx context.Context, c client.Client, scheme *runtime.Scheme, parent metav1.Object, children []pkgdispatch.ChildCRDSpec) error {
	return reporter.MaterializeChildCRDs(ctx, c, scheme, parent, children)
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
// The rung value feeds levelOverrideKey (see that function's doc comment
// for the full table), reproduced here verbatim so this call site's
// mapping is legible without cross-referencing:
//
//	project   -> Levels.Milestone
//	milestone -> Levels.Phase
//	phase     -> Levels.Plan
//	plan      -> Levels.Plan (D-11 collapse: same slot as "phase")
//	task      -> Levels.Task
//
// A Rung: "project" dispatch therefore resolves through Levels.Milestone —
// no project-named Levels key exists, and adding one is the tell that this
// convention was misread.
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

// plannerInFlightCount returns the count of non-terminal planner Jobs currently
// visible in the informer cache. Used by the D3 concurrency cap gate before
// PlannerPool.Acquire at each of the four planner dispatch sites.
//
// An empty watchNamespace counts across all namespaces (cluster-scoped install
// posture — mirrors pool.PreCharge and project_controller.go:949). When
// watchNamespace is non-empty, the list is restricted to that namespace so the
// namespace-scoped informer cache is not asked for cross-namespace entries.
//
// Returns (0, err) on List failure; callers treat this as a transient error and
// return ctrl.Result{}, fmt.Errorf("planner in-flight count: %w", err).
func plannerInFlightCount(ctx context.Context, c client.Client, watchNamespace string) (int, error) {
	var jobs batchv1.JobList
	opts := []client.ListOption{
		client.MatchingLabels{"tideproject.k8s/role": rolePlanner},
	}
	if watchNamespace != "" {
		opts = append(opts, client.InNamespace(watchNamespace))
	}
	if err := c.List(ctx, &jobs, opts...); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		// A Job being deleted (DeletionTimestamp set) is on its way out — its pod
		// is terminating — so it must not hold a cap slot. A stalled-GC Job would
		// otherwise linger non-terminal and throttle dispatch across all namespaces
		// (global cap). Skip it; count only live, non-terminal planner Jobs.
		if jobs.Items[i].DeletionTimestamp != nil {
			continue
		}
		if !isJobTerminal(&jobs.Items[i]) {
			n++
		}
	}
	return n, nil
}

// Verifier admission shares a lock across all verifier tiers for each project.
// Hold it from the authoritative Job read through creation of the whole group.
// Jobs hold capacity durably; no in-memory slot needs release or restart repair.
// The chart enforces leader election for multiple manager replicas.
var verifierAdmissionLocks = struct {
	sync.Mutex
	scopes map[types.NamespacedName]*verifierAdmissionScope
}{scopes: make(map[types.NamespacedName]*verifierAdmissionScope)}

type verifierAdmissionScope struct {
	sync.Mutex
	users int
}

func lockVerifierAdmission(namespace, project string) func() {
	key := types.NamespacedName{Namespace: namespace, Name: project}
	verifierAdmissionLocks.Lock()
	scope := verifierAdmissionLocks.scopes[key]
	if scope == nil {
		scope = &verifierAdmissionScope{}
		verifierAdmissionLocks.scopes[key] = scope
	}
	scope.users++
	verifierAdmissionLocks.Unlock()
	scope.Lock()
	return func() {
		scope.Unlock()
		verifierAdmissionLocks.Lock()
		scope.users--
		if scope.users == 0 {
			delete(verifierAdmissionLocks.scopes, key)
		}
		verifierAdmissionLocks.Unlock()
	}
}

// verifierInFlightCount returns the count of non-terminal verifier Jobs
// (label tideproject.k8s/role=verifier, tideproject.k8s/project=projectName)
// in namespace ns, EXCLUDING the Job named excludeJobName. Mirrors
// gitWriterInFlightCount's shape (the excludeJobName self-exclusion variant,
// NOT plannerInFlightCount, per 51-PATTERNS.md Analog A) — the verifier
// dispatch/consume sub-state-machine re-observes its own deterministic Job
// name (podjob.VerifierJobName) on every reconcile, so it must not count
// that same Job as "another" verifier in flight (Pitfall 7 self-exclusion).
//
// D-10 (ESC-04): verifier pods are a DISTINCT, separately-sized pool —
// deliberately never folded into plannerInFlightCount. Project-scoped (not
// global) matching the git-writer precedent, so one Project's verifier
// fan-out cannot starve another Project's cap headroom.
//
// Same DeletionTimestamp + isJobTerminal exclusions as plannerInFlightCount /
// gitWriterInFlightCount: a Job on its way out (GC-pending) must not hold a
// cap slot, and only non-terminal Jobs count.
func verifierInFlightCount(ctx context.Context, c client.Reader, ns, projectName, excludeJobName string) (int, error) {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs,
		client.InNamespace(ns),
		client.MatchingLabels{
			"tideproject.k8s/role": "verifier",
			owner.LabelProject:     projectName,
		},
	); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		if jobs.Items[i].Name == excludeJobName {
			continue
		}
		if jobs.Items[i].DeletionTimestamp != nil {
			continue
		}
		if !isJobTerminal(&jobs.Items[i]) {
			n++
		}
	}
	return n, nil
}

// checkParentApproval implements the D-02 descent hold — children materialize
// but dispatch waits for parental approval (tidal lock pending).
//
// Returns (true, nil) when the direct parent is parked at AwaitingApproval,
// signalling that the child reconciler must hold Job dispatch with a 5s requeue.
// Returns (false, nil) when parentName is empty (root level — no parent to check)
// or when the parent is not found (client.IgnoreNotFound — NotFound is transient
// informer lag; callers continue dispatch and the next reconcile re-checks).
// Non-NotFound Get errors propagate to the standard requeue-on-error path.
//
// The parentKind switch covers "Milestone", "Phase", and "Plan" — the three
// parent kinds that can park at AwaitingApproval. Unknown kinds return (false, nil)
// (permissive default: unknown parent kind should not block dispatch).
//
// Design note: held children stay at Status.Phase="" — this helper writes NO
// status so tide approve's findAwaiting* cannot target a held child instead of
// the parked parent (Pitfall 5 from 12-RESEARCH.md).
func checkParentApproval(ctx context.Context, c client.Client, ns, parentName, parentKind string) (bool, error) {
	if parentName == "" {
		return false, nil
	}
	switch parentKind {
	case "Milestone":
		var ms tideprojectv1alpha3.Milestone
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: parentName}, &ms); err != nil {
			return false, client.IgnoreNotFound(err)
		}
		return ms.Status.Phase == tideprojectv1alpha3.LevelPhaseAwaitingApproval, nil
	case "Phase":
		var ph tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: parentName}, &ph); err != nil {
			return false, client.IgnoreNotFound(err)
		}
		return ph.Status.Phase == tideprojectv1alpha3.LevelPhaseAwaitingApproval, nil
	case "Plan":
		var plan tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: parentName}, &plan); err != nil {
			return false, client.IgnoreNotFound(err)
		}
		// Phase 52 D-03: a Plan mid-plan-check (Verifying) holds child Task
		// dispatch the SAME way an AwaitingApproval park does — no child Task
		// dispatches until the plan-check verdict is APPROVED. This is the
		// sole hold mechanism; no new call site is needed since gateChecks
		// already calls checkParentApproval at Task dispatch time.
		return plan.Status.Phase == tideprojectv1alpha3.LevelPhaseAwaitingApproval ||
			plan.Status.Phase == tideprojectv1alpha3.LevelPhaseVerifying, nil
	}
	return false, nil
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
	// Phase 28 IMPORT-01: park planner dispatch until import completes.
	// Position: BEFORE pool acquire (Pitfall 2 — parking after acquire leaks a slot).
	if project.Spec.ImportSource != nil {
		switch importStateOf(project) {
		case importStateComplete:
			// Import landed; nothing to hold.
		case importStateFailed:
			// Terminal, not pending. Park at the same 30s as the other holds
			// that only an operator can clear, and say so — "import pending"
			// implied progress that will never come, while the 5s cadence
			// re-reconciled every child of the project forever.
			logf.FromContext(ctx).V(1).Info(
				"dispatch held: project import failed terminally; annotate the Project with retry-import to restart it",
				"level", level, "name", objName, "project", project.Name)
			return true, ctrl.Result{RequeueAfter: 30 * time.Second}
		default:
			logf.FromContext(ctx).V(1).Info("import pending; holding planner dispatch",
				"level", level, "name", objName, "project", project.Name)
			return true, ctrl.Result{RequeueAfter: 5 * time.Second}
		}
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
	var cfg *tideprojectv1alpha3.LevelConfig
	switch levelOverrideKey(level) {
	case "milestone":
		cfg = project.Spec.Subagent.Levels.Milestone
	case "phase":
		cfg = project.Spec.Subagent.Levels.Phase
	case "plan":
		cfg = project.Spec.Subagent.Levels.Plan
	case "task":
		cfg = project.Spec.Subagent.Levels.Task
	}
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
