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

// BaselineSnapshot declares the trailing baseline a SystemExperiment
// compares its candidate against — a git-committed, versioned snapshot
// (D-B, RESEARCH.md Pitfall 4), never a rolling telemetry query. No
// queryable run store exists to back a "recent N production runs" baseline
// (iteration history lives in traces/artifacts, never CRD status), so the
// baseline is declared, not derived.
type BaselineSnapshot struct {
	// Ref is the git-committed baseline identifier this experiment compares
	// its candidate against (e.g. a tag, SHA, or ratchet-file version).
	// +kubebuilder:validation:MinLength=1
	Ref string `json:"ref"`

	// Summary is bounded prose describing the baseline's behavior/metrics,
	// given to the evaluator as comparison context.
	// +kubebuilder:validation:MaxLength=4096
	// +optional
	Summary string `json:"summary,omitempty"`
}

// PromotionRecord is written AT promotion time so rollback is a lookup,
// never a re-derivation (Pattern 4, RESEARCH.md). PreviousValue is a pointer
// so nil distinguishes "field was unset pre-promotion" from an empty string
// value.
type PromotionRecord struct {
	// AppliedAt is when the promotion was applied.
	// +optional
	AppliedAt *metav1.Time `json:"appliedAt,omitempty"`

	// Mechanism names how the promotion was applied — a live Levels.<level>
	// config patch (config/runtime-kind candidates) or a git-mediated
	// revert/redeploy (template/prompt-kind candidates, RESEARCH.md Pitfall 3).
	// +kubebuilder:validation:Enum=levelsPatch;git
	// +optional
	Mechanism string `json:"mechanism,omitempty"`

	// Level echoes the promoted PromotionTarget.Level.
	// +optional
	Level string `json:"level,omitempty"`

	// Field echoes the promoted PromotionTarget.Field.
	// +optional
	Field string `json:"field,omitempty"`

	// Value echoes the promoted PromotionTarget.Value.
	// +optional
	Value string `json:"value,omitempty"`

	// PreviousValue is the pre-promotion value of Level.Field, recorded so a
	// rollback can restore it exactly. A nil pointer means the field was
	// unset before promotion; a pointer to "" means it was explicitly empty.
	// +optional
	PreviousValue *string `json:"previousValue,omitempty"`
}

// ShadowPairRef names the Phase-56 tidepool group and planner rung a
// shadow-pair SystemExperiment judges (Phase 57 SYS-02/D-01/D-02/D-03). The
// controller derives both siblings' branches, child counts, and images from
// the live sibling Tasks the group names — nothing about the artifacts is
// re-declared here, so there is no second source of truth to drift.
type ShadowPairRef struct {
	// TidepoolGroup is the name of the tidepool group (the reduce Task's own
	// name, which is the group ID stamped as owner.LabelTidepoolGroup on
	// every sibling — internal/owner's D-15 vocabulary) whose N=2 siblings
	// this experiment judges.
	// +kubebuilder:validation:MinLength=1
	TidepoolGroup string `json:"tidepoolGroup"`

	// Rung is the DISPATCH level under judgment — the envelope Level value
	// a rung-marked sibling actually dispatched as (TidepoolSpec.Rung),
	// NOT a PromotionTarget.Level config key. For the four planner rungs
	// the two intentionally differ: internal/controller/dispatch_helpers.go's
	// levelOverrideKey maps a "project" rung's dispatch to the
	// Levels.Milestone config tier (level keys name the artifact each
	// dispatch PRODUCES: project authors MILESTONE.md, so
	// levelOverrideKey("project") == "milestone"), while this field always
	// names the DISPATCH level itself. The "task" rung (Phase 60) has no
	// such divergence — it resolves through Levels.Task like an ordinary
	// executor dispatch.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Enum=project;milestone;phase;plan;task
	Rung string `json:"rung"`
}

// SystemExperimentSpec declares a candidate-vs-baseline comparison run — the
// SYS-01 evidence-gated promotion unit. References a SystemCandidate rather
// than embedding it, so the same candidate identity can be re-evaluated
// across multiple experiments (e.g. re-eval after an eval-budget halt
// clears) without re-declaring the candidate.
type SystemExperimentSpec struct {
	// ProjectRef is the name of the owning Project (same namespace).
	// +kubebuilder:validation:MinLength=1
	ProjectRef string `json:"projectRef"`

	// CandidateRef is the name of the SystemCandidate (same namespace) this
	// experiment evaluates.
	// +kubebuilder:validation:MinLength=1
	CandidateRef string `json:"candidateRef"`

	// Baseline declares the trailing baseline this experiment compares the
	// candidate against. Stays REQUIRED and keeps its meaning even for a
	// shadow-pair experiment: Baseline.Ref is the CLI sibling's committed
	// branch (D-02), which satisfies Phase 55's declared-baseline contract —
	// a git-committed ref plus prose, deliberately never a rolling
	// telemetry query.
	Baseline BaselineSnapshot `json:"baseline"`

	// ShadowPair, when set, marks this experiment as a Phase-57 shadow-pair
	// rung judgment: it renders the floor-semantics evaluator prompt
	// (RenderShadowFloorPrompt / templates/system_shadow.tmpl) instead of
	// the comparative candidate-vs-baseline one (D-03/D-04 — the gate is an
	// absolute floor, never a contest; the incumbent CLI runtime is
	// disqualified on structural grounds a quality judge cannot measure).
	// When unset, behavior is byte-identical to today.
	// +optional
	ShadowPair *ShadowPairRef `json:"shadowPair,omitempty"`
}

// SystemExperimentStatus defines the observed state of SystemExperiment.
// Carries ONLY the current-experiment summary — no accumulating history
// (PERSIST-02 / verify-no-aggregates), mirroring LoopStatus's LOOP-03
// discipline.
type SystemExperimentStatus struct {
	// +optional
	Phase string `json:"phase,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Evaluation embeds the existing Phase-49 EvaluationSummary contract
	// verbatim — never a parallel verdict schema. The candidate-vs-baseline
	// judgment produces the same shape every other TIDE evaluator does.
	// +optional
	Evaluation *EvaluationSummary `json:"evaluation,omitempty"`

	// CandidateIdentity echoes the candidate's recorded identity at dispatch
	// time — SYS-01's recorded identity requirement.
	// +optional
	CandidateIdentity *CandidateIdentity `json:"candidateIdentity,omitempty"`

	// CandidateVersion echoes SystemCandidate.Spec.Version at dispatch time.
	// +optional
	CandidateVersion string `json:"candidateVersion,omitempty"`

	// CandidateKind echoes SystemCandidate.Spec.Kind at dispatch time.
	// Together with CandidateTarget it snapshots the exact promotable
	// surface the evidence covers: promotion applies THIS snapshot, never a
	// re-read of the live SystemCandidate at approval time — a candidate
	// mutated between the AwaitingApproval park and the human approve
	// (bait-and-switch on Target.Value) can no longer ride through the gate
	// on evidence that never covered it.
	// +optional
	CandidateKind string `json:"candidateKind,omitempty"`

	// CandidateTarget echoes SystemCandidate.Spec.Target at dispatch time
	// (nil for template/prompt kinds, which have no live toggle). See
	// CandidateKind for the snapshot-promotion rationale.
	// +optional
	CandidateTarget *PromotionTarget `json:"candidateTarget,omitempty"`

	// CostCents is the settled actual evaluator cost for this experiment —
	// the derived eval-pool input (SYS-04): the pool spend is DERIVED by
	// summing SystemExperiment.Status.CostCents across experiments, never
	// cached elsewhere.
	// +kubebuilder:validation:Minimum=0
	// +optional
	CostCents int64 `json:"costCents,omitempty"`

	// ExitReason records why this experiment stopped (mirrors the loop
	// ExitReason vocabulary conceptually; free-form here since the System
	// loop's exit vocabulary is not yet consumed by ResolveLoopPolicy).
	// +optional
	ExitReason string `json:"exitReason,omitempty"`

	// Promotion is written AT promotion time so a rollback is a lookup, not
	// a re-derivation.
	// +optional
	Promotion *PromotionRecord `json:"promotion,omitempty"`

	// RolledBackAt is when this experiment's promotion was rolled back, if
	// ever.
	// +optional
	RolledBackAt *metav1.Time `json:"rolledBackAt,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:storageversion
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Candidate",type=string,JSONPath=".spec.candidateRef"
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// SystemExperiment is the Schema for the systemexperiments API
type SystemExperiment struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of SystemExperiment
	// +required
	Spec SystemExperimentSpec `json:"spec"`

	// status defines the observed state of SystemExperiment
	// +optional
	Status SystemExperimentStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// SystemExperimentList contains a list of SystemExperiment
type SystemExperimentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []SystemExperiment `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SystemExperiment{}, &SystemExperimentList{})
}
