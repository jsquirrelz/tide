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

// +kubebuilder:validation:XValidation:rule="!has(oldSelf.culled) || (has(self.culled) && self.culled == oldSelf.culled)",message="cull marker is immutable once set (D-06: culled is terminal; rescope the parent to recover)"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.rescope) || (has(self.rescope) && self.rescope.revision >= oldSelf.rescope.revision)",message="rescope revision must not move backwards"

// PlanSpec defines the desired state of Plan.
type PlanSpec struct {
	// PhaseRef is the name of the owning Phase (same namespace).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="parent Phase reference is immutable"
	PhaseRef string `json:"phaseRef"`

	// DependsOn lists hierarchy nodes (Task/Plan/Phase/Milestone names) in this
	// Project that this Plan's Tasks implicitly depend on (DEPS-02). Used at
	// assembly time (Phase 24) for fan-out: a dep on a Plan means "all Tasks in
	// that Plan must complete before any Task in this Plan may dispatch."
	// Progressive refinement (D-03) may narrow this to a specific Task-level dep
	// as planning descends: MB requires MA → MB requires MA-P3 → MB requires
	// MA-P3-PB → MB requires MA-P3-PB-task-07. Resolved in-memory at assembly
	// time (D-05); authored coarse dependsOn is the only persisted truth.
	// +optional
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:XValidation:rule="!self.exists(d, d == '')",message="dependsOn entries must not be empty strings"
	DependsOn []string `json:"dependsOn,omitempty"`

	// SharedContext is the wave-scoped shared context string stamped by the
	// orchestrator at object creation time (Phase 20 D-05). Byte-identical
	// across all siblings in the same wave. Read by BuildPlannerEnvelope when
	// dispatching this object's planner Job (D-07 uniform path).
	// +optional
	SharedContext string `json:"sharedContext,omitempty"`

	// Verification is the plan-check verification contract (Phase 52 D-01),
	// the SAME standalone VerificationSpec type task_types.go defines for
	// Task — zero shape changes, so the type-attached CEL
	// immutable-once-Locked rule travels here automatically. Resolution
	// precedence is Task > Plan > Project (ResolveLoopPolicy); an absent
	// contract here falls back to ProjectSpec.Verification.Plan, else the
	// plan-check stage is off.
	// +optional
	Verification VerificationSpec `json:"verification,omitempty"`

	// GenerateFilter is a generate-and-filter round request (Phase 59
	// FAN-04/D-04) this Plan's parent planner may attach when emitting this
	// child. Presence alone does not fire a round — the chart-config gate
	// (subagent.generateFilter.levels.plan.enabled) plus rails resolution at
	// dispatch admission decide whether it fires, exactly as tidepool.n does
	// not self-admit. Mutually exclusive with Tournament (61-CONTEXT.md
	// D-12) — authoring both on the same child is a config error parked at
	// admission, never a silent precedence pick.
	// +optional
	GenerateFilter *GenerateFilterRequest `json:"generateFilter,omitempty"`

	// Tournament is a tournament-round request (Phase 61 FAN-05/D-10) this
	// Plan's parent planner may attach when emitting this child. Presence
	// alone does not fire a round — the chart-config gate
	// (subagent.tournament.levels.plan.enabled) plus rails resolution at
	// dispatch admission decide whether it fires, exactly as tidepool.n
	// does not self-admit. Mutually exclusive with GenerateFilter
	// (61-CONTEXT.md D-12) — authoring both on the same child is a config
	// error parked at admission, never a silent precedence pick.
	// +optional
	Tournament *TournamentRequest `json:"tournament,omitempty"`

	// --- Oversight command surface (Phase 62 OVR-01/OVR-02/OVR-03) ---
	// Declarative spec fields; `tide cull`/`tide rescope`/`tide budget` are
	// CLI patch-sugar over them, never a separate command queue. Plan has
	// no Budget field — envelopes are Milestone/Phase-scoped only; a Plan's
	// dispatch resolves against the nearest set ancestor's envelope.

	// Culled declares that a human has permanently ended this Plan's
	// subtree (OVR-01). See CullMarker's doc comment for the irreversible-
	// once-set contract (D-06) the CEL rule above enforces.
	// +optional
	Culled *CullMarker `json:"culled,omitempty"`

	// Rescope declares that a human has revised the goal governing this
	// Plan's subtree (OVR-02). The addressed node IS the blast radius
	// (D-62-01a); the edited goal text itself lives in PLAN.md, not here
	// (D-03). The CEL rule above enforces monotonic revisions.
	// +optional
	Rescope *RescopeMarker `json:"rescope,omitempty"`
}

// WaveIntegrationStatus records the bounded auto-retry state of a single
// wave's integration Job (Phase 34 D-04). Mirrors BoundaryPushStatus's shape
// (project_types.go) so a wave-integration Job failure rides the same
// re-derived-from-.status bounded-retry pattern as the #13b boundary push —
// no in-memory counter, survives a controller restart.
type WaveIntegrationStatus struct {
	// Wave is the 0-indexed Kahn wave number this Attempts counter refers to.
	// The counter resets to 0 whenever the blocking wave changes (a new wave's
	// integration Job gets a fresh retry budget).
	// +optional
	Wave int `json:"wave,omitempty"`

	// Attempts is the number of wave-integration Jobs dispatched so far for
	// Wave. The controller stops dispatching once Attempts reaches
	// maxWaveIntegrationAttempts (Phase 34 D-04) and marks the Plan Failed
	// with ReasonWaveIntegrationFailed.
	// +optional
	Attempts int32 `json:"attempts,omitempty"`

	// LastAttemptTime is the timestamp of the most recently dispatched
	// wave-integration attempt. Drives the capped exponential requeue backoff
	// (boundaryPushRequeue, shared with the #13b machine).
	// +optional
	LastAttemptTime *metav1.Time `json:"lastAttemptTime,omitempty"`

	// LastError carries the most recent wave-integration failure reason (from
	// the push-result envelope) for operator visibility. Cleared on success.
	// +optional
	LastError string `json:"lastError,omitempty"`
}

// PlanStatus defines the observed state of Plan.
// PERSIST-02 / Pitfall 4: no aggregate wave list, no cached dag, no indegree
// map — see `make verify-no-aggregates` for the enforced field-name denylist.
// Phase 2 adds ValidationState + CycleEdges fields. Phase 1 stays minimal.
type PlanStatus struct {
	// VerifierRolledUpUID identifies the last verifier Job whose usage was
	// durably charged. It is independent of planner and outcome markers.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	VerifierRolledUpUID string `json:"verifierRolledUpUID,omitempty"`

	// +optional
	Phase string `json:"phase,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// ValidationState records the result of the Plan admission webhook's DAG and
	// file-touch validation (Phase 2+). Set by Plan 11's webhook after admission.
	// +kubebuilder:validation:Enum=Pending;Validated;CycleDetected;FileTouchMismatch
	// +optional
	ValidationState string `json:"validationState,omitempty"`

	// CycleEdges holds the human-readable edge representations for any cycle detected
	// during DAG validation (populated when ValidationState=CycleDetected, Phase 2+).
	// +optional
	CycleEdges []string `json:"cycleEdges,omitempty"`

	// IntegratedThroughWave records the highest 1-indexed wave number whose task
	// branches have been fully integrated into the run branch. The per-wave
	// integration trigger in reconcileWaveMaterialization gates on this field
	// to avoid re-firing integration every reconcile cycle (D-02/SC-3).
	// Zero means no waves have been integrated yet.
	// +optional
	IntegratedThroughWave int `json:"integratedThroughWave,omitempty"`

	// PlanRolledUpUID is the name of this Plan's planner Job whose Usage
	// was successfully rolled up into the Project budget. Prevents double-counting
	// when the reporter Job has TTL-GC'd before a reconcile re-observes it.
	// Mirrors the project-level budget rollup marker at the Plan level
	// per the D-03 level-specific marker pattern (D-03a new addition). Phase 31 ADOPT-04 / D-03.
	// +optional
	PlanRolledUpUID string `json:"planRolledUpUID,omitempty"`

	// PlanSpanEmittedUID is the UID of the planner Job whose completion has
	// already had its dispatch span synthesized. Gates one-span-per-Job-attempt
	// emission INDEPENDENT of envReadOK — deliberately not reusing
	// PlanRolledUpUID, whose envReadOK gating would re-emit degraded spans on
	// every reconcile (Pitfall 2). Keyed by Job UID, not name: planner Job names
	// are deterministic, so a deleted-and-recreated attempt reuses the name but
	// never the UID (D-02: each retry attempt produces its own span).
	// Phase 42 D-02/D-04.
	// +optional
	PlanSpanEmittedUID string `json:"planSpanEmittedUID,omitempty"`

	// PlanTraceSpanID is this level's own synthesized dispatch-span OTel
	// SpanID hex, persisted as the durable parent carrier for child-level
	// spans and Phase 46's dashboard deep-link (Phase 43 PROP-02). Never
	// stores the TraceID — always re-derivable from Project.UID via
	// otelai.TraceIDFromUID (D-03/D-04).
	// +optional
	PlanTraceSpanID string `json:"planTraceSpanID,omitempty"`

	// PlanReporterSpawnedUID is the UID of the completed planner Job whose
	// reporter Job has been spawned for this level — the durable gate closing
	// the CR-01 window where the name-only spawn gate re-opens after the
	// reporter Job's 300s TTL-GC and a sustained-reconcile parent re-Creates a
	// duplicate reporter with recomputed options (Phase 47 gap-closure; mirrors
	// PlanRolledUpUID's role for budget rollup). The value is the completed
	// Job's UID, falling back to the deterministic planner-Job name when the
	// caller observes a nil Job object.
	// +optional
	PlanReporterSpawnedUID string `json:"planReporterSpawnedUID,omitempty"`

	// WaveIntegration records the bounded auto-retry state of the current
	// wave-integration Job (Phase 34 D-04). Reset (Wave/Attempts) whenever
	// reconcileWaveBoundary advances to a new blocking wave.
	// +optional
	WaveIntegration WaveIntegrationStatus `json:"waveIntegration,omitempty"`

	// LoopStatus is the plan-check loop's own observed-state contract
	// (Phase 52 D-06). Iteration counts quality re-plans ONLY — it is
	// DISTINCT from WaveIntegration.Attempts (infra-retry ≠ quality-
	// iteration, Phase 51 D-05 applied one level up: a wave-integration Job
	// failure is a transient infra retry, not a plan-check evaluator
	// verdict) and from the planner Job's own attempt identity
	// (tide-plan-<uid>-<attempt>, a dispatch retry counter, not a loop
	// iteration counter). LOOP-03: current-iteration summary only, no
	// accumulating history — see TestLoopStatus_NoForbiddenFields.
	// +optional
	LoopStatus LoopStatus `json:"loopStatus,omitempty"`

	// CullCascadeKey is "<nodeUID>-<cull.requestedAt RFC3339>" once this
	// Plan's own cull-cascade side effect (kill in-flight pods, mark
	// transitive dependents Culled) has fired for the current cull marker —
	// prevents re-firing the cascade on every reconcile (Phase 62 OVR-01),
	// mirroring PlanRolledUpUID's double-counting-prevention pattern.
	// +optional
	CullCascadeKey string `json:"cullCascadeKey,omitempty"`

	// CullRefundKey is "<nodeUID>-<cull.requestedAt RFC3339>" once this
	// Plan's allocated-minus-spent refund to the parent envelope has
	// settled for the current cull marker — prevents double-refunding on
	// re-reconcile (Phase 62 OVR-01/OVR-03).
	// +optional
	CullRefundKey string `json:"cullRefundKey,omitempty"`

	// RescopeAppliedRevision is the last spec.rescope.revision whose
	// hold-and-re-plan side effect (dispatch hold, in-flight kill, planner
	// re-run on the edited artifact) has already fired — prevents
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
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="!has(self.spec.dependsOn) || !(self.metadata.name in self.spec.dependsOn)",message="a plan cannot depend on itself"

// Plan is the Schema for the plans API
type Plan struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of Plan
	// +required
	Spec PlanSpec `json:"spec"`

	// status defines the observed state of Plan
	// +optional
	Status PlanStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// PlanList contains a list of Plan
type PlanList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Plan `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Plan{}, &PlanList{})
}
