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

// CandidateIdentity mirrors the RunEvidence identity substrate
// (pkg/dispatch/run_evidence.go) verbatim — Model/PromptVersion/RuntimeVersion
// are already produced by every dispatch (Phase 50); SystemCandidate persists
// a reference to them on a first-class, resumable object rather than
// inventing new field names.
type CandidateIdentity struct {
	// Model is the model identifier this candidate runs under, mirroring
	// pkg/dispatch.RunEvidence.Model.
	// +optional
	Model string `json:"model,omitempty"`

	// PromptVersion is the compiled-in prompt-template version this candidate
	// renders, mirroring pkg/dispatch.RunEvidence.PromptVersion.
	// +optional
	PromptVersion string `json:"promptVersion,omitempty"`

	// RuntimeVersion is the executor runtime (CLI/image) version this
	// candidate runs under, mirroring pkg/dispatch.RunEvidence.RuntimeVersion.
	// +optional
	RuntimeVersion string `json:"runtimeVersion,omitempty"`
}

// PromotionTarget names the config precedence-chain tier a promoted
// candidate writes to (Pattern 4, RESEARCH.md) — the same three-tier chain
// ResolveProvider/resolveVendor/ResolveLoopPolicy already resolve through.
// Field/Level enums are deliberately restricted (T-55-01): a candidate
// cannot name an arbitrary Project.Spec path to patch, only the three
// LevelConfig fields already exposed at the four Levels keys.
type PromotionTarget struct {
	// Level names which Levels.<level> tier a promoted candidate patches.
	// +kubebuilder:validation:Enum=milestone;phase;plan;task
	Level string `json:"level"`

	// Field names which LevelConfig field a promoted candidate patches.
	// +kubebuilder:validation:Enum=model;vendor;image
	Field string `json:"field"`

	// Value is the candidate's proposed value for Field at Level, applied on
	// promotion approval.
	// +kubebuilder:validation:MinLength=1
	Value string `json:"value"`
}

// SystemCandidateSpec declares a candidate change to TIDE's own runtime,
// prompt templates, model/vendor selection, or config — the generic subject
// of the System loop's eval-gated promotion machinery (SYS-01/SYS-02). The
// type stays generic over {template, prompt, runtime, config} per the phase
// goal's own enumeration — SYS-02 (Phase 57)'s shadow-pair reuses this same
// candidate shape rather than a MIG-specific parallel type; do not narrow
// Kind to a single candidate class. Grows per future consumer (D-06), never
// ships a speculative superset ahead of one.
// +kubebuilder:validation:XValidation:rule="self.kind in ['config','runtime'] ? has(self.target) : true",message="candidates of kind config or runtime require a promotion target"
type SystemCandidateSpec struct {
	// ProjectRef is the name of the Project this candidate is evaluated
	// under (same namespace). SystemCandidate is Project-scoped like every
	// other kind in this repo — the System loop conceptually spans TIDE's
	// own shared runtime/templates, but v1 ties experiments to the Project
	// that triggers them (RESEARCH.md Open Question 3, resolved).
	// +kubebuilder:validation:MinLength=1
	ProjectRef string `json:"projectRef"`

	// Kind classifies what kind of change this candidate represents.
	// +kubebuilder:validation:Enum=template;prompt;runtime;config
	Kind string `json:"kind"`

	// Version is the candidate's own version identifier — e.g. a git SHA or
	// semver — distinct from CandidateIdentity's runtime-echoed fields.
	// +kubebuilder:validation:MinLength=1
	Version string `json:"version"`

	// Description is optional bounded prose describing the candidate change.
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	Description string `json:"description,omitempty"`

	// Identity mirrors the RunEvidence Model/PromptVersion/RuntimeVersion
	// substrate this candidate is expected to run under.
	// +optional
	Identity CandidateIdentity `json:"identity,omitempty"`

	// ChangedPaths is the candidate's declared changed-file manifest — the
	// SYS-03 anti-gaming manifest a SystemExperiment intersects against its
	// protected-path set BEFORE any eval dispatch. MinItems=1 forces a
	// declared manifest (an empty manifest cannot dodge the SYS-03
	// intersection); MaxItems=100 mirrors
	// pkg/dispatch.MaxRunEvidenceChangedFiles, bounding etcd object size
	// (T-55-02).
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=100
	// +kubebuilder:validation:items:MinLength=1
	ChangedPaths []string `json:"changedPaths"`

	// Target names the config precedence-chain tier a promoted candidate of
	// kind config or runtime writes to. Required for those two kinds (CEL
	// rule below); template/prompt-kind candidates promote via git
	// revert+redeploy instead (RESEARCH.md Pitfall 3) and leave Target unset.
	// +optional
	Target *PromotionTarget `json:"target,omitempty"`
}

// SystemCandidateStatus defines the observed state of SystemCandidate.
// Carries ONLY Phase + Conditions — WaveStatus discipline (PERSIST-02 /
// verify-no-aggregates): no accumulating experiment history lives here. A
// candidate's experiments are looked up by CandidateRef on SystemExperiment,
// never cached back onto the candidate.
type SystemCandidateStatus struct {
	// +optional
	Phase string `json:"phase,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:storageversion
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Kind",type=string,JSONPath=".spec.kind"
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// SystemCandidate is the Schema for the systemcandidates API
type SystemCandidate struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of SystemCandidate
	// +required
	Spec SystemCandidateSpec `json:"spec"`

	// status defines the observed state of SystemCandidate
	// +optional
	Status SystemCandidateStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// SystemCandidateList contains a list of SystemCandidate
type SystemCandidateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []SystemCandidate `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SystemCandidate{}, &SystemCandidateList{})
}
