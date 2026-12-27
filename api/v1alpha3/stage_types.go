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

// ProjectTopologyMode selects a controller family at Project creation. Only
// "stages" is admitted on create. "legacy" (and absence) identify a Project of
// the removed Milestone/Phase/Plan/Wave hierarchy; the enum keeps the value so
// such stored objects stay readable and deletable, and the controller refuses
// them with ReasonLegacyTopologyUnsupported.
// +kubebuilder:validation:Enum=legacy;stages
type ProjectTopologyMode string

const (
	TopologyModeLegacy ProjectTopologyMode = "legacy"
	TopologyModeStages ProjectTopologyMode = "stages"
)

// Effective treats an absent field as the removed legacy hierarchy, so an
// unset Project is never mistaken for Stage work.
func (mode ProjectTopologyMode) Effective() ProjectTopologyMode {
	if mode == "" {
		return TopologyModeLegacy
	}
	return mode
}

// StageLimits can tighten the qualified product ceilings for future admission.
type StageLimits struct {
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=4
	MaxDepth *int32 `json:"maxDepth,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=16
	MaxChildren *int32 `json:"maxChildren,omitempty"`
	// MaxActiveStages bounds the current Stages of the whole Project, running or
	// not. An accepted Stage keeps its place.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=64
	MaxActiveStages *int32 `json:"maxActiveStages,omitempty"`
	// MaxActiveTasks bounds the current Tasks of the whole Project, running or
	// not. An accepted Task keeps its place. It does not limit how many run at once.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=256
	MaxActiveTasks *int32 `json:"maxActiveTasks,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=32
	MaxDependencies *int32 `json:"maxDependencies,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=4096
	MaxExpandedEdges *int32 `json:"maxExpandedEdges,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=262144
	MaxManifestBytes *int32 `json:"maxManifestBytes,omitempty"`
}

// ScopeRef pins a namespaced resource incarnation. Namespace is local to its referrer.
type ScopeRef struct {
	// +kubebuilder:validation:Enum=Project;Stage;Task
	Kind string `json:"kind"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern="^[a-z0-9]([-a-z0-9]*[a-z0-9])?([.][a-z0-9]([-a-z0-9]*[a-z0-9])?)*$"
	Name string `json:"name"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	UID string `json:"uid"`
}

// StageParentAdmission binds a child to one immutable parent manifest membership.
type StageParentAdmission struct {
	// +kubebuilder:validation:Minimum=1
	Revision int64 `json:"revision"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	PlanDigest string `json:"planDigest"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	ChildKey string `json:"childKey"`
}

// StageArtifactRef identifies committed content. Materializing output is not a valid ref.
type StageArtifactRef struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1024
	// +kubebuilder:validation:Pattern="^([^./][^/]*|[.][^./][^/]*|[.][.][^/]+)(/([^./][^/]*|[.][^./][^/]*|[.][.][^/]+))*$"
	Path string `json:"path"`
	// Repository object format is verified against the actual repository on reads.
	// +kubebuilder:validation:Pattern="^([a-f0-9]{40}|[a-f0-9]{64})$"
	Commit string `json:"commit"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	SHA256 string `json:"sha256"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	SourceUID string `json:"sourceUID"`
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ExecutionID string `json:"executionID,omitempty"`
}

// StagePrerequisite pins the required evidence of a particular scope revision.
// +kubebuilder:validation:XValidation:rule="self.target.kind != 'Project'",message="Project completion cannot be a prerequisite"
// +kubebuilder:validation:XValidation:rule="self.evidence != 'plan' || self.target.kind == 'Stage'",message="plan evidence requires a Stage target"
type StagePrerequisite struct {
	Target ScopeRef `json:"target"`
	// +kubebuilder:validation:Minimum=1
	Revision int64 `json:"revision"`
	// +kubebuilder:validation:Enum=plan;accepted
	Evidence string `json:"evidence"`
}

// StageConcurrency specifies local ceilings; all ancestor ceilings also bind.
type StageConcurrency struct {
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=32
	Executor *int32 `json:"executor,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=32
	Planner *int32 `json:"planner,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=32
	Verifier *int32 `json:"verifier,omitempty"`
}

// StagePolicy contains authored overrides, without admission defaults that erase inheritance.
type StagePolicy struct {
	// +optional
	Planning *StagePlanningPolicy `json:"planning,omitempty"`
	// +optional
	Approval *StageApprovalPolicy `json:"approval,omitempty"`
	// +optional
	Verification *StageVerificationPolicy `json:"verification,omitempty"`
	// +optional
	Integration *StageIntegrationPolicy `json:"integration,omitempty"`
}

// StagePlanningPolicy selects a capability independent of containment depth.
type StagePlanningPolicy struct {
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// +optional
	// +kubebuilder:validation:Enum=single;generateAndFilter;tournament
	Strategy *string `json:"strategy,omitempty"`
	// The resolved count is additionally bounded by installation capability rails.
	// +optional
	// +kubebuilder:validation:Minimum=2
	Candidates *int32 `json:"candidates,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxLength=16384
	Prompt *string `json:"prompt,omitempty"`
}

// StageApprovalPolicy requires review of the exact material revision when requested.
type StageApprovalPolicy struct {
	// +optional
	// +kubebuilder:validation:Enum=automatic;required
	Mode *string `json:"mode,omitempty"`
}

// StageVerificationPolicy preserves explicit zero budgets and zero additional repairs.
type StageVerificationPolicy struct {
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4096
	GateCommand *string `json:"gateCommand,omitempty"`
	// Pointer slices distinguish an explicit replacement with [] from inheritance.
	// +optional
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=4096
	Commands *[]string `json:"commands,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=1024
	RequiredArtifacts *[]string `json:"requiredArtifacts,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=5
	MaxRepairAttempts *int32 `json:"maxRepairAttempts,omitempty"`
	// +optional
	// +kubebuilder:validation:XValidation:rule="duration(self) > duration('0s') && duration(self) <= duration('24h')",message="duration must be positive and at most 24 hours"
	MaxDuration *metav1.Duration `json:"maxDuration,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=0
	BudgetCents *int64 `json:"budgetCents,omitempty"`
	// +optional
	// +kubebuilder:validation:Enum=escalate;requireApproval
	OnExhaustion *string `json:"onExhaustion,omitempty"`
}

// StageIntegrationPolicy does not waive independently required acceptance evidence.
type StageIntegrationPolicy struct {
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4096
	GateCommand *string `json:"gateCommand,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=3
	MaxInfrastructureAttempts *int32 `json:"maxInfrastructureAttempts,omitempty"`
}

// StageRevisionKey pins material content independently of display names.
type StageRevisionKey struct {
	// +kubebuilder:validation:Minimum=1
	Revision int64 `json:"revision"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	PlanDigest string `json:"planDigest"`
}

// StageAcceptanceCriterion describes one outcome obligation and its pinned checks.
type StageAcceptanceCriterion struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	ID string `json:"id"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4096
	Description string `json:"description"`
	// +optional
	// +kubebuilder:validation:MaxItems=16
	CheckRefs []StageArtifactRef `json:"checkRefs,omitempty"`
}

// StageNoWork is an explicit proposal that still requires acceptance evidence.
type StageNoWork struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4096
	Reason string `json:"reason"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	EvidenceRefs []StageArtifactRef `json:"evidenceRefs"`
}

// StagePlanBinding binds the proposed outcome, decomposition and acceptance contract.
// Canonical digest verification and revision transitions require authoritative admission.
type StagePlanBinding struct {
	// +kubebuilder:validation:Minimum=1
	Revision int64 `json:"revision"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	Digest           string           `json:"digest"`
	Artifact         StageArtifactRef `json:"artifact"`
	ChildrenManifest StageArtifactRef `json:"childrenManifest"`
	// +kubebuilder:validation:Enum=stages;tasks
	ChildMode string `json:"childMode"`
	// +listType=map
	// +listMapKey=id
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	Acceptance []StageAcceptanceCriterion `json:"acceptance"`
	// +optional
	NoWork *StageNoWork `json:"noWork,omitempty"`
}

// StageAdmissionRecord retains the manifest needed to finish interrupted writes.
// Seal and AdmittedAt are published atomically after every child binding is verified.
// +kubebuilder:validation:XValidation:rule="has(self.seal) == has(self.admittedAt)",message="seal and admittedAt must be published together"
type StageAdmissionRecord struct {
	Key      StageRevisionKey `json:"key"`
	Artifact StageArtifactRef `json:"artifact"`
	Manifest StageArtifactRef `json:"manifest"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	ManifestDigest string `json:"manifestDigest"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	EffectivePolicyDigest string `json:"effectivePolicyDigest"`
	// +kubebuilder:validation:Enum=stages;tasks
	ChildMode string `json:"childMode"`
	// +optional
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	Seal string `json:"seal,omitempty"`
	// +optional
	AdmittedAt *metav1.Time `json:"admittedAt,omitempty"`
}

// StageApprovalRecord is a revision-bound operator signal, not proof of acceptance.
// The controller checks all identity/content bindings before permitting new dispatch.
type StageApprovalRecord struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	ProjectUID string `json:"projectUID"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	StageUID string           `json:"stageUID"`
	Key      StageRevisionKey `json:"key"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	ArtifactHash string `json:"artifactHash"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	EffectivePolicyDigest string      `json:"effectivePolicyDigest"`
	ApprovedAt            metav1.Time `json:"approvedAt"`
	// Actor is provenance. RBAC, not this string, authorizes the write.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Actor string `json:"actor"`
}

// StageCull requests termination of one admitted revision and its subtree.
// The request remains attached to that revision after settlement.
type StageCull struct {
	Target StageRevisionKey `json:"target"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4096
	Reason      string      `json:"reason"`
	RequestedAt metav1.Time `json:"requestedAt"`
}

// StagePlanChanges sends the plan that waits for approval back to its planner
// with an operator's feedback. The target can no longer be approved, and the
// plan that answers the request is the next revision, with its own approval.
type StagePlanChanges struct {
	Target StageRevisionKey `json:"target"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=16384
	Feedback string `json:"feedback"`
	// Actor is provenance. RBAC, not this string, authorizes the write.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Actor       string      `json:"actor"`
	RequestedAt metav1.Time `json:"requestedAt"`
}

// StageRescope binds a reviewed replacement to one sealed revision.
// +kubebuilder:validation:XValidation:rule="self.toRevision > self.from.revision",message="rescope must advance the revision"
type StageRescope struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	RequestID  string           `json:"requestID"`
	From       StageRevisionKey `json:"from"`
	ToRevision int64            `json:"toRevision"`
	// +kubebuilder:validation:Enum=drain;cull
	Mode string `json:"mode"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4096
	Reason      string           `json:"reason"`
	RequestedAt metav1.Time      `json:"requestedAt"`
	Replacement StageArtifactRef `json:"replacement"`
}

// StageRescopeStatus records progress across the spec and status writes.
type StageRescopeStatus struct {
	RequestID  string           `json:"requestID"`
	From       StageRevisionKey `json:"from"`
	ToRevision int64            `json:"toRevision"`
	// +kubebuilder:validation:Enum=Holding;Draining;Superseding;Planning;Complete
	State string `json:"state"`
	// +optional
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`
}

// SupersededStageRevision preserves the sealed membership and its replacement
// request after the Stage advances. It never authorizes new execution.
type SupersededStageRevision struct {
	Request   StageRescope         `json:"request"`
	Admission StageAdmissionRecord `json:"admission"`
	// +optional
	Cull *StageCull `json:"cull,omitempty"`
}

// StageSpec defines immutable membership and authored outcome inputs.
// +kubebuilder:validation:XValidation:rule="self.projectRef.kind == 'Project'",message="projectRef must identify a Project"
// +kubebuilder:validation:XValidation:rule="self.parentRef.kind in ['Project', 'Stage']",message="parentRef must identify a Project or Stage"
// +kubebuilder:validation:XValidation:rule="self.parentRef.kind != 'Project' || (self.parentRef.name == self.projectRef.name && self.parentRef.uid == self.projectRef.uid)",message="root parentRef must equal projectRef"
type StageSpec struct {
	// +optional
	Rescope *StageRescope `json:"rescope,omitempty"`
	// +optional
	Cull *StageCull `json:"cull,omitempty"`
	// PlanChanges is the latest request to revise a plan before its approval.
	// +optional
	PlanChanges *StagePlanChanges `json:"planChanges,omitempty"`
	// +optional
	Plan *StagePlanBinding `json:"plan,omitempty"`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="projectRef is immutable"
	ProjectRef ScopeRef `json:"projectRef"`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="parentRef is immutable"
	ParentRef ScopeRef `json:"parentRef"`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="parent admission membership is immutable"
	ParentAdmission StageParentAdmission `json:"parentAdmission"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=160
	Title string `json:"title"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=16384
	Goal string `json:"goal"`
	// +optional
	// +kubebuilder:validation:MaxItems=32
	ContextRefs []StageArtifactRef `json:"contextRefs,omitempty"`
	// +optional
	Policy *StagePolicy `json:"policy,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxItems=32
	PlanningPrerequisites []StagePrerequisite `json:"planningPrerequisites,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:XValidation:rule="self.all(p, p.evidence == 'accepted')",message="execution dependencies require accepted evidence"
	ExecutionDependencies []StagePrerequisite `json:"executionDependencies,omitempty"`
	// +optional
	Budget *BudgetEnvelope `json:"budget,omitempty"`
	// +optional
	Concurrency *StageConcurrency `json:"concurrency,omitempty"`
}

// StagePlannerReservation retains the financial obligation independently of Jobs.
type StagePlannerReservation struct {
	// +kubebuilder:validation:Minimum=1
	Cents      int64       `json:"cents"`
	ReservedAt metav1.Time `json:"reservedAt"`

	// LimitCents is what the Project's budget had left when this was reserved, this
	// reservation included and those of other running attempts deducted. The worker
	// stops before it spends more. Absent without a budget, or while it is bypassed.
	// +optional
	// +kubebuilder:validation:Minimum=1
	LimitCents *int64 `json:"limitCents,omitempty"`
}

// StagePlannerExecution is one durable authoring attempt, not a material plan.
// Input binds the exact immutable authoring envelope before a final plan exists.
// +kubebuilder:validation:XValidation:rule="self.input.sourceUID == self.ownerUID",message="input must belong to the execution owner"
// +kubebuilder:validation:XValidation:rule="!has(self.output) || (self.output.sourceUID == self.ownerUID && has(self.output.executionID) && self.output.executionID == self.id)",message="output must bind this execution"
// +kubebuilder:validation:XValidation:rule="(self.state in ['Completed', 'Failed', 'Unknown']) == has(self.finishedAt)",message="terminal state requires finishedAt and active state forbids it"
// +kubebuilder:validation:XValidation:rule="self.state != 'Completed' || has(self.output)",message="completed authoring requires output evidence"
// +kubebuilder:validation:XValidation:rule="!has(self.output) || self.state in ['Completed', 'Failed', 'Unknown']",message="only terminal executions carry output"
// +kubebuilder:validation:XValidation:rule="!has(self.settled) || !self.settled || self.state in ['Completed', 'Failed', 'Unknown']",message="active execution cannot be settled"
// +kubebuilder:validation:XValidation:rule="!has(self.settledCostCents) || (has(self.settled) && self.settled)",message="charged cost requires settlement acknowledgement"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.settledCostCents) || (has(self.settledCostCents) && self.settledCostCents == oldSelf.settledCostCents)",message="charged cost cannot change"
// +kubebuilder:validation:XValidation:rule="self.state != 'Running' || has(self.jobUID)",message="running execution requires an observed Job UID"
// +kubebuilder:validation:XValidation:rule="self.state != 'Requested' || !has(self.jobUID)",message="requested execution cannot have an observed Job UID"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || self.finishedAt >= self.requestedAt",message="completion cannot precede request"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || (self.ownerUID == oldSelf.ownerUID && self.input == oldSelf.input && self.targetRevision == oldSelf.targetRevision && self.attempt == oldSelf.attempt && self.jobName == oldSelf.jobName && self.requestedAt == oldSelf.requestedAt)",message="execution inputs are immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.jobUID) || (has(self.jobUID) && self.jobUID == oldSelf.jobUID)",message="observed Job identity is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !(oldSelf.state in ['Completed', 'Failed', 'Unknown']) || (self.state == oldSelf.state && self.finishedAt == oldSelf.finishedAt && has(self.output) == has(oldSelf.output) && (!has(oldSelf.output) || self.output == oldSelf.output))",message="terminal receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || oldSelf.state != 'Running' || self.state != 'Requested'",message="running execution cannot rewind"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.settled) || !oldSelf.settled || (has(self.settled) && self.settled)",message="settlement acknowledgement cannot rewind"
// +kubebuilder:validation:XValidation:rule="self.id == oldSelf.id || (oldSelf.state in ['Completed', 'Failed', 'Unknown'] && has(oldSelf.settled) && oldSelf.settled && self.state == 'Requested' && !has(self.dispatchStartedAt) && self.attempt == oldSelf.attempt + 1 && self.targetRevision >= oldSelf.targetRevision && self.ownerUID == oldSelf.ownerUID)",message="replacement requires a settled terminal attempt and next counter"
// +kubebuilder:validation:XValidation:rule="!has(self.reservation) || self.reservation.reservedAt >= self.requestedAt",message="reservation cannot precede request"
// +kubebuilder:validation:XValidation:rule="!has(self.dispatchStartedAt) || (has(self.reservation) && self.dispatchStartedAt >= self.reservation.reservedAt)",message="dispatch requires a prior reservation"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || !has(self.reservation) || self.finishedAt >= self.reservation.reservedAt",message="completion cannot precede reservation"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || !has(self.dispatchStartedAt) || self.finishedAt >= self.dispatchStartedAt",message="completion cannot precede dispatch"
// +kubebuilder:validation:XValidation:rule="!has(self.reservation) || self.state != 'Running' || has(self.dispatchStartedAt)",message="reserved running execution requires dispatch receipt"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.reservation) || (has(self.reservation) && self.reservation == oldSelf.reservation)",message="reservation receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || has(oldSelf.reservation) || !has(self.reservation) || (oldSelf.state == 'Requested' && self.state == 'Requested')",message="reservation must be recorded before execution"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.dispatchStartedAt) || (has(self.dispatchStartedAt) && self.dispatchStartedAt == oldSelf.dispatchStartedAt)",message="dispatch receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || has(oldSelf.dispatchStartedAt) || !has(self.dispatchStartedAt) || (oldSelf.state == 'Requested' && self.state == 'Requested' && has(oldSelf.reservation))",message="dispatch must be recorded after durable reservation and before execution"
type StagePlannerExecution struct {
	// Reservation is absent for an unreserved prepared intent.
	// +optional
	Reservation *StagePlannerReservation `json:"reservation,omitempty"`
	// DispatchStartedAt means Job creation may have been attempted. Missing Job
	// evidence after this point must be recovered conservatively, never recreated.
	// +optional
	DispatchStartedAt *metav1.Time `json:"dispatchStartedAt,omitempty"`

	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ID string `json:"id"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	OwnerUID string `json:"ownerUID"`
	// +kubebuilder:validation:Minimum=1
	TargetRevision int64            `json:"targetRevision"`
	Input          StageArtifactRef `json:"input"`
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=2147483647
	Attempt int32 `json:"attempt"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern="^[a-z0-9]([-a-z0-9]*[a-z0-9])?$"
	JobName string `json:"jobName"`
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	JobUID string `json:"jobUID,omitempty"`
	// +kubebuilder:validation:Enum=Requested;Running;Completed;Failed;Unknown
	State       string      `json:"state"`
	RequestedAt metav1.Time `json:"requestedAt"`
	// +optional
	FinishedAt *metav1.Time `json:"finishedAt,omitempty"`
	// Output is the terminal envelope artifact, not an admitted plan or usage acknowledgement.
	// +optional
	Output *StageArtifactRef `json:"output,omitempty"`
	// Settled is written only after durable Project accounting acknowledges this attempt.
	// +optional
	Settled bool `json:"settled,omitempty"`
	// SettledCostCents retains the exact Project transaction charge. Historical
	// planner receipts may lack it; missing cost never supplies archive authority.
	// +optional
	// +kubebuilder:validation:Minimum=0
	SettledCostCents *int64 `json:"settledCostCents,omitempty"`
}

// StageOutcomeExecution is an independent check of one sealed Stage revision.
// It shares the durable receipt mechanics with authoring, but has a separate
// status slot, input, Job, reservation, output and exact charge acknowledgement.
// The inline StagePlannerExecution supplies its rules, including charged-cost
// immutability; repeating one here duplicates it in the generated list.
// +kubebuilder:validation:XValidation:rule="self.targetRevision == self.revision.revision",message="outcome execution must bind its exact revision"
// +kubebuilder:validation:XValidation:rule="self.id.matches('^tide-stage-outcome-[a-f0-9]{40}$') && self.jobName == self.id",message="outcome execution requires a separate deterministic Job identity"
// +kubebuilder:validation:XValidation:rule="self.state != 'Running' || (has(self.reservation) && has(self.dispatchStartedAt))",message="running outcome execution requires reservation and dispatch receipts"
// +kubebuilder:validation:XValidation:rule="self.id == oldSelf.id || !has(self.reservation)",message="replacement outcome intent must be unreserved"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || self.revision == oldSelf.revision",message="outcome revision is immutable within an attempt"
// +kubebuilder:validation:XValidation:rule="(has(self.settled) && self.settled) == has(self.settledCostCents)",message="outcome settlement requires its exact charged cost"
type StageOutcomeExecution struct {
	StagePlannerExecution `json:",inline"`
	Revision              StageRevisionKey `json:"revision"`
}

// StageStatus contains current observations, never an authored schedule or child inventory.
type StageStatus struct {
	// +optional
	Rescope *StageRescopeStatus `json:"rescope,omitempty"`
	// +optional
	Superseded []SupersededStageRevision `json:"superseded,omitempty"`
	// LoopStatus projects the current independent evaluation and its original
	// limit. The immutable verification loop remains authoritative for admission.
	// +optional
	LoopStatus *LoopStatus `json:"loopStatus,omitempty"`
	// LoopStartedAt is the first evaluator request time across repair revisions.
	// +optional
	LoopStartedAt *metav1.Time `json:"loopStartedAt,omitempty"`

	// +optional
	PlannerExecution *StagePlannerExecution `json:"plannerExecution,omitempty"`
	// VerificationExecution never establishes Stage success by itself. Accepted
	// outcome publication must additionally retain the exact independent checks,
	// child dispositions, integration and current revision/policy evidence.
	// +optional
	VerificationExecution *StageOutcomeExecution `json:"verificationExecution,omitempty"`

	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.seal)",message="pending revision cannot carry an admission seal"
	PendingRevision *StageAdmissionRecord `json:"pendingRevision,omitempty"`
	// +optional
	// +kubebuilder:validation:XValidation:rule="has(self.seal) && has(self.admittedAt)",message="admitted revision requires its seal and admission timestamp"
	AdmittedRevision *StageAdmissionRecord `json:"admittedRevision,omitempty"`
	// +optional
	Approval *StageApprovalRecord `json:"approval,omitempty"`

	// +optional
	// +kubebuilder:validation:Minimum=0
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=32
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status

// Stage is the Schema for the stages API
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || !has(oldSelf.status.plannerExecution) || (has(self.status) && has(self.status.plannerExecution))",message="durable planner execution cannot be erased"
// +kubebuilder:validation:XValidation:rule="(has(oldSelf.status) && has(oldSelf.status.plannerExecution)) || !has(self.status) || !has(self.status.plannerExecution) || (self.status.plannerExecution.attempt == 1 && self.status.plannerExecution.state == 'Requested' && !has(self.status.plannerExecution.dispatchStartedAt))",message="first planner execution must be requested attempt one"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || !has(oldSelf.status.verificationExecution) || (has(self.status) && (has(self.status.verificationExecution) || (has(oldSelf.status.verificationExecution.settled) && oldSelf.status.verificationExecution.settled && has(oldSelf.status.rescope) && oldSelf.status.rescope.state == 'Superseding' && has(self.status.rescope) && self.status.rescope.state == 'Planning')))",message="durable outcome execution cannot be erased, except when a rescope replaces the revision it settled"
// +kubebuilder:validation:XValidation:rule="(has(oldSelf.status) && has(oldSelf.status.verificationExecution)) || !has(self.status) || !has(self.status.verificationExecution) || (self.status.verificationExecution.attempt == 1 && self.status.verificationExecution.state == 'Requested' && !has(self.status.verificationExecution.reservation) && !has(self.status.verificationExecution.dispatchStartedAt))",message="first outcome execution must be unreserved requested attempt one"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.verificationExecution) || (has(oldSelf.status) && has(oldSelf.status.verificationExecution) && self.status.verificationExecution.id == oldSelf.status.verificationExecution.id) || (has(self.spec.plan) && has(self.status.admittedRevision) && self.status.verificationExecution.revision.revision == self.status.admittedRevision.key.revision && self.status.verificationExecution.revision.planDigest == self.status.admittedRevision.key.planDigest && self.status.verificationExecution.revision.revision == self.spec.plan.revision && self.status.verificationExecution.revision.planDigest == self.spec.plan.digest)",message="new outcome execution requires the current sealed revision"
type Stage struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of Stage
	// +required
	Spec StageSpec `json:"spec"`

	// status defines the observed state of Stage
	// +optional
	Status StageStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// StageList contains a list of Stage
type StageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Stage `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Stage{}, &StageList{})
}
