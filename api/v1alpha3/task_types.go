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

// Caps declares resource caps applied to the subagent pod executing a Task (Phase 2+).
//
// Design note: api/v1alpha3.Caps and pkg/dispatch.Caps are intentionally two
// separate types that serve different layers — this struct is CEL-validated at
// the CRD admission boundary, while pkg/dispatch.Caps is the Go-only public API
// used by the dispatcher. Plan 09's TaskReconciler.buildEnvelopeIn translates
// one to the other at dispatch time, keeping the CRD schema and the dispatch
// interface decoupled.
type Caps struct {
	// WallClockSeconds is the maximum wall-clock time for the subagent execution.
	// +kubebuilder:validation:Minimum=1
	// +optional
	WallClockSeconds int32 `json:"wallClockSeconds,omitempty"`

	// Iterations caps the number of agentic iterations (tool-call loops).
	// +kubebuilder:validation:Minimum=1
	// +optional
	Iterations int32 `json:"iterations,omitempty"`

	// InputTokens caps the number of input (prompt) tokens consumed per dispatch.
	// +kubebuilder:validation:Minimum=0
	// +optional
	InputTokens int64 `json:"inputTokens,omitempty"`

	// OutputTokens caps the number of output (completion) tokens produced per dispatch.
	// +kubebuilder:validation:Minimum=0
	// +optional
	OutputTokens int64 `json:"outputTokens,omitempty"`
}

// TaskDev carries developer/test-only overrides for the stub subagent (Phase 2+).
// This field mirrors the pkg/dispatch.Dev contract: keep rigidly scoped to
// dev/test namespaces — a future CEL rule can enforce the restriction (see
// Pitfall 9 / T-02-03-03).
type TaskDev struct {
	// TestMode overrides the stub subagent's exit behaviour (used by integration tests).
	// The wait-for-signal mode (Phase 3 D-D3) pins the stub at Running until the
	// orchestrator touches /workspace/envelopes/{task-uid}/release — required by
	// the chaos-resume Layer B spec to observe mid-wave leader handoff. See
	// cmd/stub-subagent/main.go:dispatchWaitForSignal for the polling contract.
	// +kubebuilder:validation:Enum=success;fail-exit-1;hang;exceed-output-paths;wait-for-signal
	// +optional
	TestMode string `json:"testMode,omitempty"`
}

// VerificationSpec is the planner-authored, immutable-once-locked
// verification contract for a Task (Phase 51 TASK-01/D-01). Mirrors the
// Gates/Caps standalone-type precedent — NOT inline TaskSpec fields — so the
// identical VerificationSpec shape generalizes to Plan.Spec/Project.Spec with
// a Task > Plan > Project precedence in Phase 52 (this phase is Task-scoped
// only; Plan/Project fields are OUT OF SCOPE here).
//
// Design note (RESEARCH Pitfall 2 / Open Question 1): the governing Phase/
// Version fields live HERE on spec — not on TaskStatus — because a CEL
// x-kubernetes-validations transition rule reading oldSelf can only see the
// prior state of its own spec subtree; a spec-level rule cannot reference
// status. Only the observed LockedSHA (a coarse dispatch-time anchor) lives on
// TaskStatus.
//
// Scope of the CEL rule below (LO-04): it enforces the CORE invariant — a
// Locked contract cannot be silently mutated while staying Locked. It does NOT
// enforce version monotonicity (the `version > oldSelf.version` bump is
// documented but unchecked), and it permits changing the pass-criteria fields
// in the SAME update that flips phase to 'Superseded' (no content-freeze across
// the Locked->Superseded transition). Those are edge gaps in the supersede
// lifecycle, not the core no-silent-mutation guarantee.
//
// +kubebuilder:validation:XValidation:rule="oldSelf.phase != 'Locked' || self == oldSelf || self.phase == 'Superseded'",message="verification is immutable once Locked; supersede to a new version to change it"
type VerificationSpec struct {
	// Phase is the lifecycle state governing immutability: Draft is freely
	// editable, Locked is immutable except for a Locked->Superseded
	// transition (which mints a new version to carry further edits),
	// Superseded is a terminal historical record. Transition rules are
	// skipped on CREATE (no oldSelf) — a Draft-at-create is unconstrained.
	// +kubebuilder:validation:Enum=Draft;Locked;Superseded
	// +optional
	Phase string `json:"phase,omitempty"`

	// Version is the monotonic version number, incremented each time a
	// Locked contract is superseded by a new Draft.
	// +kubebuilder:validation:Minimum=1
	// +optional
	Version int32 `json:"version,omitempty"`

	// GateCommand is the single canonical primary pass-criterion command —
	// resolves onto pkg/dispatch.VerifyContext.GateCommand at verifier
	// dispatch time (Plan 06). This is planner-authored data EXECUTED FOR
	// REAL downstream, NOT decorative/status text: the independent verifier
	// runs it and parses the exit code (TASK-04); a non-zero exit dominates
	// any LLM judge's APPROVED verdict.
	// +optional
	GateCommand string `json:"gateCommand,omitempty"`

	// Commands lists additional acceptance-signal commands beyond
	// GateCommand. Plan 06 resolves this list onto the transported
	// VerifyContext.Commands list; the Plan 02 verifier executes EACH
	// command out-of-band (exit codes parsed, any non-zero dominates any
	// LLM APPROVED — TASK-04). Not decorative.
	// +optional
	Commands []string `json:"commands,omitempty"`

	// RequiredArtifacts lists workspace-relative paths the verifier
	// confirms exist.
	// +optional
	RequiredArtifacts []string `json:"requiredArtifacts,omitempty"`

	// MaxIterations bounds the Task loop's repeat policy: the maximum
	// number of evaluator-driven fresh attempts the loop may dispatch
	// before halting (D-07/TASK-05).
	//
	// NOT omitempty, with an explicit default of 0: 0 is a MEANINGFUL value
	// (the Phase/Milestone/Project escalate-levels resolve to maxIterations:0),
	// not "unset". With omitempty a stored 0 vanishes on a controller's Go
	// round-trip Update() while the apiserver's stored copy keeps it, so the
	// VerificationSpec CEL `self == oldSelf` immutability rule below sees
	// present-0 vs absent and fails "verification is immutable once Locked" on
	// every reconcile — blocking a Locked phase/milestone/project contract
	// from ever progressing (a live-proof finding; envtest's fake client does
	// not enforce CEL). The default forces the apiserver to store a present 0
	// even when the field is omitted at apply time, so stored and
	// round-tripped forms are byte-identical and the rule holds.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:default=0
	// +optional
	MaxIterations int32 `json:"maxIterations"`

	// OnExhaustion declares the bounded exit path once MaxIterations is
	// reached without an APPROVED evaluation. In Phase 51 BOTH enum values
	// resolve IDENTICALLY to ConditionVerifyHalt + await `tide resume` —
	// per-value differentiation (a future LoopPolicy.EscalationPolicy) is
	// Phase 52 scope. Declared-but-uniform-now, never unenforced: both
	// values halt dispatch today.
	// +kubebuilder:validation:Enum=escalate;requireApproval
	// +optional
	OnExhaustion string `json:"onExhaustion,omitempty"`
}

// TidepoolSpec declares this Task as a member of an N-way fan-out group
// converging on a pluggable reduce step (Phase 56 FAN-01/FAN-02). A
// "tidepool" reuses the spec's existing water-metaphor vocabulary
// ("Tidepool = sub-DAG developed in parallel isolation", D-15): siblings are
// ordinary same-Kind CRs materialized like any planner child — no new CRD
// Kind, waves re-derived over them (D-02) — and the reduce step is one more
// DAG node with dependsOn = all N siblings, so the global indegree map
// handles convergence for free (D-03). Spec.Tidepool.Reduce != nil is the
// reduce-CR discriminator the Task reconciler consults to tell a sibling
// apart from the group's convergence node.
//
// Scope (OQ-2 resolution): the tidepool block lands on TaskSpec ONLY this
// phase, per loop_types.go's own grow-per-consumer doctrine — Plan/Phase/
// Milestone/Wave specs do NOT gain this field here. Phase 57's shadow-pair
// (literal N=2) and FAN-03/04/05's wider shapes reuse this exact mechanism
// via the same internal machinery, not new schema.
//
// T-56-01-01 (DoS mitigation): N's floor is CEL-enforced (Minimum=2) but its
// CEILING is deliberately NOT expressed in CEL — the maxShape rail is
// config-resolved and enforced at materialization/dispatch admission
// (D-10), never a hard-coded CEL max. Do not "helpfully" add one later.
//
// +kubebuilder:validation:XValidation:rule="!has(self.reduce) || self.reduce.minSuccess <= self.n",message="reduce.minSuccess cannot exceed tidepool n"
// +kubebuilder:validation:XValidation:rule="!has(self.siblingOverrides) || size(self.siblingOverrides) == self.n",message="siblingOverrides must declare exactly n entries when present"
type TidepoolSpec struct {
	// N is the fan-out width: the number of sibling Tasks in this tidepool
	// group. Fixed at materialization (D-09) — a genuinely failed sibling is
	// never replaced/topped-up; reduce.minSuccess absorbs tolerated losses,
	// keeping cost pre-computable.
	// +kubebuilder:validation:Minimum=2
	N int32 `json:"n"`

	// Reduce declares the pluggable convergence strategy for this group. A
	// nil Reduce means this Task is an ordinary sibling; a non-nil Reduce
	// marks this Task as the group's reduce CR — the discriminator the Task
	// reconciler consults to apply tidepool-readiness gating (D-03) instead
	// of ordinary dependsOn indegree gating.
	// +optional
	Reduce *ReduceSpec `json:"reduce,omitempty"`

	// Rung makes EVERY sibling in this group dispatch at the named rung
	// (Phase 57 D-01 operator-approved extension, widened by Phase 60
	// D-02) — but the resulting Role is rung-TYPED, not uniformly
	// planner: the four planner rungs (project/milestone/phase/plan)
	// dispatch Role="planner", Level=<rung>, planner caps, so a
	// shadow-pair sibling exercises the SHIPPED planner path rather than
	// an executor look-alike; the "task" rung dispatches Role="executor",
	// Level="task" instead, so a task-rung shadow-pair sibling exercises
	// the SHIPPED executor path (the "wired but never ran the shipped
	// path" defect class this milestone exists to stop repeating).
	//
	// This field sits on the GROUP, deliberately, never on
	// DispatchOverride: a shadow pair compares two runtimes at ONE rung, so
	// a cross-rung pair is structurally unrepresentable here rather than
	// expressible-then-rejected — which is why there is deliberately NO CEL
	// uniformity rule, and adding one later would be a regression in the
	// wrong direction.
	//
	// Rung names the DISPATCH level, not the config key: a "plan" rung
	// resolves through Levels.Plan, and a "project" rung through
	// Levels.Milestone, per levelOverrideKey (internal/controller/
	// dispatch_helpers.go) — adding a Levels.Project key is the tell that
	// this convention was misread. The "task" rung resolves through
	// Levels.Task like an ordinary executor dispatch — no new config key.
	// +optional
	// +kubebuilder:validation:Enum=project;milestone;phase;plan;task
	Rung string `json:"rung,omitempty"`

	// SiblingOverrides is an optional, index-aligned per-sibling dispatch
	// override — SiblingOverrides[i] materializes onto sibling i's
	// Task.Spec.DispatchOverride. CEL enforces that when present it
	// declares exactly N entries.
	//
	// Scope fence: this exists for Phase 57's shadow-pair (literal N=2,
	// sibling-0 CLI image, sibling-1 LangGraph image); FAN-03's general
	// per-sibling diversity (distinct prompts/lenses/model seats) is Phase
	// 58 and MUST NOT be pre-built here.
	// +optional
	SiblingOverrides []DispatchOverride `json:"siblingOverrides,omitempty"`
}

// DispatchOverride carries the per-sibling divergence a tidepool group's
// shadow-pair needs (Phase 57 D-01) — ONLY what genuinely differs BETWEEN
// siblings. The group-level planner Rung is deliberately NOT a field here
// (see TidepoolSpec.Rung's doc comment for why); this struct stays scoped to
// runtime identity. Scope fence: this exists for Phase 57's shadow-pair
// (literal N=2, sibling-0 CLI image, sibling-1 LangGraph image) — FAN-03's
// general per-sibling diversity (distinct prompts/lenses/model seats) is
// Phase 58 and MUST NOT be pre-built here.
type DispatchOverride struct {
	// Image overrides resolveImage's result for THIS Task's dispatch — per
	// Phase 54 D-03, the image is the framework selector, so a LangGraph
	// image ref here is what makes a sibling the LangGraph half of a
	// shadow-pair. Deliberately carries no CEL enum: an image ref is
	// free-form, mirroring TidepoolSpec.N's "its CEILING is deliberately NOT
	// expressed in CEL" non-constraint.
	// +optional
	Image string `json:"image,omitempty"`

	// Vendor overrides the LLM provider ENTITY for THIS Task's dispatch,
	// byte-identical to LevelConfig.Vendor's enum. Repeats the Phase 54 D-01
	// invariant: LangGraph is a framework, never a Vendor value.
	// +optional
	// +kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai
	Vendor string `json:"vendor,omitempty"`

	// Model overrides the model identifier for THIS Task's dispatch.
	// +optional
	Model string `json:"model,omitempty"`
}

// ReduceSpec declares the convergence policy for a tidepool's reduce step
// (Phase 56 D-04/D-05). Strategy selects one of two execution classes:
// deterministic strategies (e.g. quorum) complete in-controller with no
// billable Job; LLM strategies (e.g. judge) dispatch a normal subagent Job
// through the existing envelope seam. Phase 56 ships one of each class,
// Phase 59 adds "filter" (generate-and-filter's per-candidate verdict
// pick), and Phase 61 adds "tournament" (FAN-05's score-seeded bracket +
// graft merge) — the last of the grow-per-consumer slots this doc comment
// originally reserved.
type ReduceSpec struct {
	// Strategy names the reduce policy this group converges with.
	// +kubebuilder:validation:Enum=quorum;judge;filter;tournament
	Strategy string `json:"strategy"`

	// MinSuccess is the minimum number of terminal-Succeeded siblings
	// required for the group to be considered successful (D-08). Below this
	// threshold the group fails and the parent node fails normally — the
	// reduce CR is stamped Failed like any ordinary Task failure, and every
	// parent reconciler's existing BoundaryDetected succession check already
	// denies advancement while any child (now including the reduce CR) is
	// non-Succeeded. No new failure-propagation code path.
	// +kubebuilder:validation:Minimum=1
	MinSuccess int32 `json:"minSuccess"`
}

// GenerateFilterRequest is the minimal generate-and-filter request a planner
// may emit on a Plan/Phase/Milestone child (Phase 59 FAN-04/D-04). It is
// deliberately NOT the full TidepoolSpec shape — a request only, letting the
// controller synthesize the round (config gate + rails resolution) at
// dispatch-admission time rather than trusting a planner-authored shape
// wholesale.
type GenerateFilterRequest struct {
	// N is the requested fan-out width for this generate-and-filter round.
	//
	// T-59-01-01 (DoS mitigation): N's floor is CEL-enforced (Minimum=2) but
	// its CEILING is deliberately NOT expressed in CEL — mirrors
	// TidepoolSpec.N's T-56-01-01 discipline: the maxShape rail is
	// config-resolved and enforced at dispatch admission (D-14), never a
	// hard-coded CEL max. Do not "helpfully" add one later.
	// +kubebuilder:validation:Minimum=2
	N int32 `json:"n"`

	// Prompt carries this round's candidate decomposition prompt INLINE
	// with the request (Phase 59 Plan 13) — the way an ordinary
	// planner-authored Task already carries its own instruction inline in
	// its emitted children/*.json .spec.prompt field, never a
	// separately-staged file. A generate-and-filter round has no authoring
	// planner of its own to write that file at request time, so the prompt
	// rides the request instead; ExpandTidepool
	// (internal/reporter/materialize.go) is the write site that turns it
	// into the PVC-resident generate-filter/<round>/prompt.md file every
	// candidate reads in-pod (readPromptArtifact). Empty is valid at the
	// schema level (a chart-default-only round with no per-request
	// override); an empty prompt fails closed downstream at the candidate's
	// own read, never a silent empty-prompt dispatch (mirrors
	// readPromptArtifact's existing ".spec.prompt is empty" guard).
	// +optional
	Prompt string `json:"prompt,omitempty"`
}

// TournamentRequest is the minimal tournament-round request a planner may
// emit on a Plan/Phase/Milestone child (Phase 61 FAN-05/D-10), mirroring
// GenerateFilterRequest's shape. It is deliberately NOT the full
// TidepoolSpec shape — a request only, letting the controller synthesize
// the round (config gate + rails resolution) at dispatch-admission time
// rather than trusting a planner-authored shape wholesale.
//
// Deliberately carries NO K field (61-CONTEXT.md D-02): K is the seat
// count of the operator-configured diversity panel
// (tournament.levels.<level>.panel, Phase 61 Plan 61-02) applied per
// candidate — it is never model-emitted. A request-supplied K could exceed
// the configured seat count and has no coherent composition with chart
// seats, so K resolves exclusively from config, never from this request.
type TournamentRequest struct {
	// N is the requested number of candidate generators for this
	// tournament round.
	//
	// T-61-01 (DoS mitigation): N's floor is CEL-enforced (Minimum=2) but
	// its CEILING is deliberately NOT expressed in CEL — mirrors
	// GenerateFilterRequest.N's T-59-01-01 discipline (itself mirroring
	// TidepoolSpec.N's T-56-01-01 discipline): the maxShape rail is
	// config-resolved and enforced at dispatch admission (plan 61-05),
	// never a hard-coded CEL max. Do not "helpfully" add one later.
	// +kubebuilder:validation:Minimum=2
	N int32 `json:"n"`

	// Prompt carries this round's candidate decomposition prompt INLINE
	// with the request (mirrors GenerateFilterRequest.Prompt) — a
	// tournament round has no authoring planner of its own to write a
	// separately-staged prompt file at request time, so the prompt rides
	// the request instead. Empty is valid at the schema level (a
	// chart-default-only round with no per-request override); an empty
	// prompt fails closed downstream at the candidate's own read, never a
	// silent empty-prompt dispatch.
	// +optional
	Prompt string `json:"prompt,omitempty"`
}

// TaskStageRef identifies immutable parent revision membership in Stage mode.
type TaskStageRef struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern="^[a-z0-9]([-a-z0-9]*[a-z0-9])?([.][a-z0-9]([-a-z0-9]*[a-z0-9])?)*$"
	Name string `json:"name"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	UID string `json:"uid"`
	// +kubebuilder:validation:Minimum=1
	Revision int64 `json:"revision"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	PlanDigest string `json:"planDigest"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	ChildKey string `json:"childKey"`
}

// +kubebuilder:validation:XValidation:rule="!has(oldSelf.culled) || (has(self.culled) && self.culled == oldSelf.culled)",message="cull marker is immutable once set (D-06: culled is terminal; rescope the parent to recover)"

// TaskSpec carries the executor envelope per D-F1 (retired), D-F2.
// In v1alpha3 the plan-local D-F1 restriction on DependsOn stays retired
// (retired in the prior schema revision); Tasks may declare dependencies on
// any node (Task/Plan/Phase/Milestone) in the Project.
// +kubebuilder:validation:XValidation:rule="has(self.planRef) != has(self.stageRef)",message="exactly one of planRef or stageRef is required"
// +kubebuilder:validation:XValidation:rule="has(self.stageRef) == has(self.projectRef)",message="projectRef is required only for Stage-owned Tasks"
// +kubebuilder:validation:XValidation:rule="has(self.stageRef) == has(oldSelf.stageRef)",message="Task ownership mode is immutable"
// +kubebuilder:validation:XValidation:rule="!has(self.stageRef) || !has(self.dependsOn) || size(self.dependsOn) == 0",message="Stage Tasks use typed executionDependencies"
// +kubebuilder:validation:XValidation:rule="has(self.stageRef) || !has(self.executionDependencies) || size(self.executionDependencies) == 0",message="typed executionDependencies require Stage ownership"
type TaskSpec struct {
	// PlanRef is the name of the owning Plan (same namespace). Used for
	// ownership and Task listing; NOT a dep constraint.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="parent Plan reference is immutable"
	// +optional
	PlanRef string `json:"planRef,omitempty"`

	// StageRef binds this Task to one immutable Stage revision and child key.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="parent Stage revision membership is immutable"
	StageRef *TaskStageRef `json:"stageRef,omitempty"`

	// ProjectRef pins the Project incarnation for a Stage-owned Task.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.kind == 'Project'",message="Task projectRef must identify a Project"
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="Task Project reference is immutable"
	ProjectRef *ScopeRef `json:"projectRef,omitempty"`

	// ExecutionDependencies pin accepted outcomes in the Stage topology.
	// +optional
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:XValidation:rule="self.all(d, d.evidence == 'accepted')",message="execution dependencies require accepted evidence"
	ExecutionDependencies []StagePrerequisite `json:"executionDependencies,omitempty"`

	// DependsOn lists the names of Tasks (or Plan/Phase/Milestone scope nodes)
	// in any Plan/Phase/Milestone of this Project that must complete before this
	// Task may dispatch. D-F1 (plan-local restriction) is retired — entries may
	// target Tasks in any Plan, any Phase, or any Milestone within this Project.
	// Coarse scope refs (naming a Plan/Phase/Milestone rather than a Task) are
	// fan-out expanded by the Phase 24 assembler (DEPS-02). Resolved in-memory
	// at assembly time (D-05); authored coarse dependsOn is the only persisted
	// truth.
	// +optional
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:XValidation:rule="!self.exists(d, d == '')",message="dependsOn entries must not be empty strings"
	DependsOn []string `json:"dependsOn,omitempty"`

	// FilesTouched declares the workspace paths this Task intends to write (D-F2).
	// +kubebuilder:validation:MinItems=1
	FilesTouched []string `json:"filesTouched"`

	// PromptPath is the PVC-relative path (under the per-Project workspace root)
	// to the durable children/task-NN.json artifact this Task was materialized
	// from. The executor instruction lives at .spec.prompt inside that file; the
	// controller reads it FRESH from the PVC on every dispatch (buildEnvelopeIn →
	// EnvelopeIn.Prompt). Editing the children file and re-dispatching re-applies
	// the edit with nothing to clobber — the file is the source of truth, not a
	// cached CRD body. The materializer always sets this; a Task without it is
	// undispatchable, so it is required at the API boundary (MinLength=1).
	//
	// Path is workspace-relative (e.g. "envelopes/<plannerUID>/children/task-01.json")
	// so it resolves under both the controller PVC mount and the executor pod mount.
	// +kubebuilder:validation:MinLength=1
	PromptPath string `json:"promptPath"`

	// DeclaredOutputPaths declares the output artifact paths the subagent must produce
	// (Phase 2+). Plan 06's harness output validator enforces against this set (HARN-05).
	// +kubebuilder:validation:MinItems=1
	DeclaredOutputPaths []string `json:"declaredOutputPaths"`

	// Gates declares per-level gate policy for this Task (Phase 25 DISP-03).
	// When Gates.Task == "approve", the task controller parks this Task at
	// AwaitingApproval after its global indegree reaches 0 — implementing the
	// task-level approve gate that composes with global dispatch readiness.
	// Default (zero-value) is "auto" (no hold). Mirrors the Gates pattern on
	// ProjectSpec; the Task-level field takes precedence over the Project-level
	// Project.Spec.Gates.Task when evaluating task gate policy.
	// +optional
	Gates Gates `json:"gates,omitempty"`

	// Caps optionally restricts subagent resource usage (Phase 2+).
	// +optional
	Caps *Caps `json:"caps,omitempty"`

	// Verification declares the planner-authored, immutable-once-locked
	// pass-criteria contract for this Task (Phase 51 TASK-01). Mirrors the
	// Gates precedence-doc pattern: Task-scoped only in this phase; the
	// identical VerificationSpec shape generalizes to Plan.Spec/
	// Project.Spec with a Task > Plan > Project precedence in Phase 52.
	// +optional
	Verification VerificationSpec `json:"verification,omitempty"`

	// Dev carries dev/test-only overrides for the stub subagent (Phase 2+).
	// Zero-value embed (not pointer) — field presence is governed by the TestMode
	// enum constraint, mirroring the Gates pattern in shared_types.go.
	// +optional
	Dev TaskDev `json:"dev,omitempty"`

	// SharedContext is the wave-scoped shared context string stamped by the
	// orchestrator at Task creation time (Phase 20 D-05). Populated from the
	// parent planner's EnvelopeOut.SharedContext; byte-identical across all
	// Tasks in the same wave. The dispatcher reads this at Task dispatch time
	// and places it in EnvelopeIn.SharedContext (D-07).
	// Empty for Tasks authored before Phase 20 or where the parent planner
	// emitted no SharedContext; omitempty keeps older CRD objects small.
	// +optional
	SharedContext string `json:"sharedContext,omitempty"`

	// Tidepool declares this Task's membership in an N-way fan-out group
	// (Phase 56 FAN-01). Absent means this Task is an ordinary node, not a
	// tidepool member/reduce CR.
	//
	// Immutable once set (defensive transition rule, mirrors VerificationSpec's
	// immutable-once-Locked precedent at :90): CEL transition rules only
	// evaluate when oldSelf exists, so the initial set on CREATE (or on a
	// prior UPDATE from nil) is unaffected, while a later edit to n/reduce is
	// rejected at admission. 56-05's config-declared expansion patches only
	// dependsOn and labels, never Spec.Tidepool, so this rule cannot conflict
	// with materialization.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="tidepool shape is immutable once set"
	// +optional
	Tidepool *TidepoolSpec `json:"tidepool,omitempty"`

	// DispatchOverride is the materialized landing spot for
	// TidepoolSpec.SiblingOverrides[i] (Phase 57 D-01) — siblings have
	// Spec.Tidepool nil'd by ExpandTidepool, so the group-level field
	// cannot survive expansion. Also directly authorable for a hand-applied
	// fixture Task.
	// +optional
	DispatchOverride *DispatchOverride `json:"dispatchOverride,omitempty"`

	// Rung is the materialized landing spot for TidepoolSpec.Rung —
	// uniform across the group by construction, because ExpandTidepool
	// copies the one group value onto every sibling. Also directly
	// authorable for a hand-applied fixture Task. This is a plain TaskSpec
	// field and NOT part of DispatchOverride, so a future reader must not
	// "tidy" it into the override struct and silently make cross-rung pairs
	// expressible again.
	// +optional
	// +kubebuilder:validation:Enum=project;milestone;phase;plan;task
	Rung string `json:"rung,omitempty"`

	// --- Oversight command surface (Phase 62 OVR-01) ---
	// Declarative spec field; `tide cull` is CLI patch-sugar over it, never
	// a separate command queue. Task has no Rescope/Budget fields: Tasks
	// are not rescopable (D-05 — a bad task spec is fixed by rescoping its
	// Plan) and envelopes are Milestone/Phase-scoped only.

	// Culled declares that a human has permanently ended this Task (OVR-01)
	// — either directly, or cascaded from an ancestor's cull. See
	// CullMarker's doc comment for the irreversible-once-set contract
	// (D-06) the CEL rule above enforces.
	// +optional
	Culled *CullMarker `json:"culled,omitempty"`
}

// ChangedFileRef is the api-local mirror of pkg/dispatch.ChangedFile — a
// single git --name-status pair (path + status letter). api/v1alpha3 stays
// free of a pkg/dispatch import (the import firewall), so the wire type is
// mirrored here, exactly as EvaluationSummary mirrors pkg/dispatch.GateDecision
// (loop_types.go's own two-homes design note).
type ChangedFileRef struct {
	// Path is the repo-relative path of the changed file.
	// +optional
	Path string `json:"path,omitempty"`

	// Status is the git name-status letter: A (added), M (modified),
	// D (deleted), R (renamed), etc.
	// +optional
	Status string `json:"status,omitempty"`
}

// RunEvidenceSummary is the compact, current-iteration-only projection of the
// EXECUTOR's run evidence captured at its most recent completion (Phase 51
// BL-01). It carries the changed-file manifest + commands the read-only
// verifier envelope never writes — the two data the anti-gaming detector
// (TASK-06) and the repair evidence packet (TASK-02/D-04) must read AFTER the
// executor's out.json has been overwritten by the verifier's verdict-only
// envelope on the shared PVC path. Overwritten every attempt (LOOP-03 — no
// accumulating history) and bounded via pkg/dispatch.RunEvidence.Bounded()
// before persistence (PERSIST-02 — TaskStatus stays small).
type RunEvidenceSummary struct {
	// ChangedFiles is the bounded git --name-status manifest the executor
	// produced for the most recent attempt.
	// +optional
	ChangedFiles []ChangedFileRef `json:"changedFiles,omitempty"`

	// Commands is the bounded list of command lines the executor ran.
	// +optional
	Commands []string `json:"commands,omitempty"`
}

// TournamentPanelDecision is ONE candidate's bounded, persisted tournament
// panel verdict (Plan 61-13, CR-03) — see
// TaskStatus.PersistedPanelDecisions. Carries exactly the D-03 tie-break
// inputs a matched-marker re-rank needs (Verdict, BlockerCount,
// FindingCount, Index) plus a bounded Summary — never the raw per-finding
// free-text detail (that stays on the panel seat's own envelope/trace, not
// CRD status).
type TournamentPanelDecision struct {
	// CandidateName is the candidate sibling Task's own Name — the SAME key
	// dispatchTournamentReduce's live map[string]pkgdispatch.GateDecision
	// uses, so a reconstructed map round-trips through this field
	// unchanged.
	// +optional
	CandidateName string `json:"candidateName,omitempty"`

	// Verdict is the candidate's folded K-seat verdict
	// (pkgdispatch.Verdict — APPROVED/REPAIRABLE/BLOCKED). Only an
	// APPROVED candidate ever floor-clears (rankTournamentCandidates).
	// +optional
	Verdict string `json:"verdict,omitempty"`

	// BlockerCount is the folded decision's "blocker"-severity Finding
	// count — the D-03 tie-break key filterCandidateScore/blockerCount
	// need to reconstruct the SAME rank.
	// +optional
	BlockerCount int `json:"blockerCount,omitempty"`

	// FindingCount is the folded decision's TOTAL Finding count (blocker +
	// every other severity) — the second D-03 tie-break key.
	// +optional
	FindingCount int `json:"findingCount,omitempty"`

	// Summary is the folded decision's one-line rollup, bounded via
	// salvageBoundText.
	// +optional
	Summary string `json:"summary,omitempty"`
}

// TournamentPanelUsage is the bounded, persisted SUM of every candidate's
// K-seat panel spend for one attempt (Phase 61 61-18 WR-02) — see
// TaskStatus.PersistedPanelUsage. Carries exactly the pkgdispatch.Usage
// fields the settlement path consumes (budget.RollUpUsage +
// setPricingFallbackIfNeeded); persisted alongside PersistedPanelDecisions
// in the SAME optimistic-locked patch so a matched TournamentPanelLandedUID
// marker alone is enough to settle the round's REAL spend — never a zero —
// on a reconcile that lands after a manager crash between the panel-landed
// and settlement markers.
type TournamentPanelUsage struct {
	// EndpointName and EndpointDigest retain named inference provenance across restart.
	// +optional
	EndpointName string `json:"endpointName,omitempty"`
	// +optional
	EndpointDigest string `json:"endpointDigest,omitempty"`
	// +optional
	CostSource string `json:"costSource,omitempty"`
	// +optional
	CostUnknown bool `json:"costUnknown,omitempty"`

	// InputTokens sums InputTokens across every candidate's K panel seats.
	// +optional
	InputTokens int64 `json:"inputTokens,omitempty"`

	// OutputTokens sums OutputTokens across every candidate's K panel seats.
	// +optional
	OutputTokens int64 `json:"outputTokens,omitempty"`

	// EstimatedCostCents sums EstimatedCostCents across every candidate's K
	// panel seats — the value budget.RollUpUsage consumes.
	// +optional
	EstimatedCostCents int64 `json:"estimatedCostCents,omitempty"`

	// CacheSavingsCents sums CacheSavingsCents across every candidate's K
	// panel seats.
	// +optional
	CacheSavingsCents int64 `json:"cacheSavingsCents,omitempty"`

	// CacheReadTokens sums CacheReadTokens across every candidate's K panel
	// seats.
	// +optional
	CacheReadTokens int64 `json:"cacheReadTokens,omitempty"`

	// CacheCreationTokens sums CacheCreationTokens across every candidate's
	// K panel seats.
	// +optional
	CacheCreationTokens int64 `json:"cacheCreationTokens,omitempty"`

	// Iterations sums Iterations across every candidate's K panel seats.
	// +optional
	Iterations int `json:"iterations,omitempty"`

	// PricingFallbackModel carries the panel's own unmatched-model pricing
	// fallback, mirroring pkgdispatch.Usage.PricingFallbackModel — set when
	// ANY panel seat missed the effective price table.
	// +optional
	PricingFallbackModel string `json:"pricingFallbackModel,omitempty"`
}

// StageTaskExecution is one durable Stage-owned Task executor attempt.
// Input binds the retained Task snapshot; Parent pins its admitted membership.
// +kubebuilder:validation:XValidation:rule="self.input.sourceUID == self.ownerUID",message="input must belong to the execution owner"
// +kubebuilder:validation:XValidation:rule="!has(self.output) || (self.output.sourceUID == self.ownerUID && has(self.output.executionID) && self.output.executionID == self.id)",message="output must bind this execution"
// +kubebuilder:validation:XValidation:rule="(self.state in ['Completed', 'Failed', 'Unknown']) == has(self.finishedAt)",message="terminal state requires finishedAt and active state forbids it"
// +kubebuilder:validation:XValidation:rule="self.state != 'Completed' || has(self.output)",message="completed execution requires output evidence"
// +kubebuilder:validation:XValidation:rule="!has(self.output) || self.state in ['Completed', 'Failed', 'Unknown']",message="only terminal executions carry output"
// +kubebuilder:validation:XValidation:rule="!has(self.settled) || !self.settled || self.state in ['Completed', 'Failed', 'Unknown']",message="active execution cannot be settled"
// +kubebuilder:validation:XValidation:rule="self.state != 'Running' || has(self.jobUID)",message="running execution requires an observed Job UID"
// +kubebuilder:validation:XValidation:rule="self.state != 'Requested' || !has(self.jobUID)",message="requested execution cannot have an observed Job UID"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || self.finishedAt >= self.requestedAt",message="completion cannot precede request"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || (self.ownerUID == oldSelf.ownerUID && self.input == oldSelf.input && self.parent.revision == oldSelf.parent.revision && self.attempt == oldSelf.attempt && self.jobName == oldSelf.jobName && self.requestedAt == oldSelf.requestedAt)",message="execution inputs are immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.jobUID) || (has(self.jobUID) && self.jobUID == oldSelf.jobUID)",message="observed Job identity is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !(oldSelf.state in ['Completed', 'Failed', 'Unknown']) || (self.state == oldSelf.state && self.finishedAt == oldSelf.finishedAt && has(self.output) == has(oldSelf.output) && (!has(oldSelf.output) || self.output == oldSelf.output))",message="terminal receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || oldSelf.state != 'Running' || self.state != 'Requested'",message="running execution cannot rewind"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.settled) || !oldSelf.settled || (has(self.settled) && self.settled)",message="settlement acknowledgement cannot rewind"
// +kubebuilder:validation:XValidation:rule="self.id == oldSelf.id || (oldSelf.state in ['Completed', 'Failed', 'Unknown'] && has(oldSelf.settled) && oldSelf.settled && self.state == 'Requested' && !has(self.dispatchStartedAt) && self.attempt == oldSelf.attempt + 1 && self.parent.revision >= oldSelf.parent.revision && self.ownerUID == oldSelf.ownerUID)",message="replacement requires a settled terminal attempt and next counter"
// +kubebuilder:validation:XValidation:rule="!has(self.reservation) || self.reservation.reservedAt >= self.requestedAt",message="reservation cannot precede request"
// +kubebuilder:validation:XValidation:rule="!has(self.dispatchStartedAt) || (has(self.reservation) && self.dispatchStartedAt >= self.reservation.reservedAt)",message="dispatch requires a prior reservation"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || !has(self.reservation) || self.finishedAt >= self.reservation.reservedAt",message="completion cannot precede reservation"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || !has(self.dispatchStartedAt) || self.finishedAt >= self.dispatchStartedAt",message="completion cannot precede dispatch"
// +kubebuilder:validation:XValidation:rule="!has(self.reservation) || self.state != 'Running' || has(self.dispatchStartedAt)",message="reserved running execution requires dispatch receipt"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.reservation) || (has(self.reservation) && self.reservation == oldSelf.reservation)",message="reservation receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || has(oldSelf.reservation) || !has(self.reservation) || (oldSelf.state == 'Requested' && self.state == 'Requested')",message="reservation must be recorded before execution"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.dispatchStartedAt) || (has(self.dispatchStartedAt) && self.dispatchStartedAt == oldSelf.dispatchStartedAt)",message="dispatch receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || has(oldSelf.dispatchStartedAt) || !has(self.dispatchStartedAt) || (oldSelf.state == 'Requested' && self.state == 'Requested' && has(oldSelf.reservation))",message="dispatch must be recorded after durable reservation and before execution"
// +kubebuilder:validation:XValidation:rule="self.parent == oldSelf.parent",message="Task execution membership is immutable"
// +kubebuilder:validation:XValidation:rule="self.state != 'Running' || (has(self.reservation) && has(self.dispatchStartedAt))",message="running Task execution requires reservation and dispatch receipts"
// +kubebuilder:validation:XValidation:rule="self.input.path == 'task-input.json' && !has(self.input.executionID)",message="executor input must be a retained Task snapshot"
// +kubebuilder:validation:XValidation:rule="self.id == self.jobName && self.id.matches('^tide-stage-task-[a-f0-9]{40}$')",message="invalid Stage Task execution identity"
// +kubebuilder:validation:XValidation:rule="!has(self.settledCostCents) || (has(self.settled) && self.settled)",message="charged cost requires settlement acknowledgement"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.settledCostCents) || (has(self.settledCostCents) && self.settledCostCents == oldSelf.settledCostCents)",message="settled attempt cost is immutable"
type StageTaskExecution struct {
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
	OwnerUID string           `json:"ownerUID"`
	Parent   TaskStageRef     `json:"parent"`
	Input    StageArtifactRef `json:"input"`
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
	// SettledCostCents is this attempt's exact Project charge, copied from the
	// pending settlement in the same acknowledgement patch as Settled. It is
	// not an additional tally. Nil means a historical receipt lacks attribution.
	// +optional
	// +kubebuilder:validation:Minimum=0
	SettledCostCents *int64 `json:"settledCostCents,omitempty"`
}

// StageTaskCheckExecution retains one independent integration/verification attempt.
// It never replaces the executor receipt or establishes Task/Stage acceptance.
// Input binds the independent check snapshot; Parent pins admitted membership.
// +kubebuilder:validation:XValidation:rule="self.input.sourceUID == self.ownerUID",message="input must belong to the execution owner"
// +kubebuilder:validation:XValidation:rule="!has(self.output) || (self.output.sourceUID == self.ownerUID && has(self.output.executionID) && self.output.executionID == self.id)",message="output must bind this execution"
// +kubebuilder:validation:XValidation:rule="(self.state in ['Completed', 'Failed', 'Unknown']) == has(self.finishedAt)",message="terminal state requires finishedAt and active state forbids it"
// +kubebuilder:validation:XValidation:rule="self.state != 'Completed' || has(self.output)",message="completed execution requires output evidence"
// +kubebuilder:validation:XValidation:rule="!has(self.output) || self.state in ['Completed', 'Failed', 'Unknown']",message="only terminal executions carry output"
// +kubebuilder:validation:XValidation:rule="!has(self.settled) || !self.settled || self.state in ['Completed', 'Failed', 'Unknown']",message="active execution cannot be settled"
// +kubebuilder:validation:XValidation:rule="self.state != 'Running' || has(self.jobUID)",message="running execution requires an observed Job UID"
// +kubebuilder:validation:XValidation:rule="self.state != 'Requested' || !has(self.jobUID)",message="requested execution cannot have an observed Job UID"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || self.finishedAt >= self.requestedAt",message="completion cannot precede request"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || (self.ownerUID == oldSelf.ownerUID && self.input == oldSelf.input && self.parent.revision == oldSelf.parent.revision && self.attempt == oldSelf.attempt && self.jobName == oldSelf.jobName && self.requestedAt == oldSelf.requestedAt)",message="execution inputs are immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.jobUID) || (has(self.jobUID) && self.jobUID == oldSelf.jobUID)",message="observed Job identity is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !(oldSelf.state in ['Completed', 'Failed', 'Unknown']) || (self.state == oldSelf.state && self.finishedAt == oldSelf.finishedAt && has(self.output) == has(oldSelf.output) && (!has(oldSelf.output) || self.output == oldSelf.output))",message="terminal receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || oldSelf.state != 'Running' || self.state != 'Requested'",message="running execution cannot rewind"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.settled) || !oldSelf.settled || (has(self.settled) && self.settled)",message="settlement acknowledgement cannot rewind"
// +kubebuilder:validation:XValidation:rule="self.id == oldSelf.id || (oldSelf.state in ['Completed', 'Failed', 'Unknown'] && has(oldSelf.settled) && oldSelf.settled && self.state == 'Requested' && !has(self.dispatchStartedAt) && self.attempt == oldSelf.attempt + 1 && self.parent.revision >= oldSelf.parent.revision && self.ownerUID == oldSelf.ownerUID)",message="replacement requires a settled terminal attempt and next counter"
// +kubebuilder:validation:XValidation:rule="!has(self.reservation) || self.reservation.reservedAt >= self.requestedAt",message="reservation cannot precede request"
// +kubebuilder:validation:XValidation:rule="!has(self.dispatchStartedAt) || (has(self.reservation) && self.dispatchStartedAt >= self.reservation.reservedAt)",message="dispatch requires a prior reservation"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || !has(self.reservation) || self.finishedAt >= self.reservation.reservedAt",message="completion cannot precede reservation"
// +kubebuilder:validation:XValidation:rule="!has(self.finishedAt) || !has(self.dispatchStartedAt) || self.finishedAt >= self.dispatchStartedAt",message="completion cannot precede dispatch"
// +kubebuilder:validation:XValidation:rule="!has(self.reservation) || self.state != 'Running' || has(self.dispatchStartedAt)",message="reserved running execution requires dispatch receipt"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.reservation) || (has(self.reservation) && self.reservation == oldSelf.reservation)",message="reservation receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || has(oldSelf.reservation) || !has(self.reservation) || (oldSelf.state == 'Requested' && self.state == 'Requested')",message="reservation must be recorded before execution"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.dispatchStartedAt) || (has(self.dispatchStartedAt) && self.dispatchStartedAt == oldSelf.dispatchStartedAt)",message="dispatch receipt is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || has(oldSelf.dispatchStartedAt) || !has(self.dispatchStartedAt) || (oldSelf.state == 'Requested' && self.state == 'Requested' && has(oldSelf.reservation))",message="dispatch must be recorded after durable reservation and before execution"
// +kubebuilder:validation:XValidation:rule="self.parent == oldSelf.parent",message="Task execution membership is immutable"
// +kubebuilder:validation:XValidation:rule="self.state != 'Running' || (has(self.reservation) && has(self.dispatchStartedAt))",message="running Task execution requires reservation and dispatch receipts"
// +kubebuilder:validation:XValidation:rule="self.input.path == 'task-check-input.json' && !has(self.input.executionID)",message="check input must be a retained independent snapshot"
// +kubebuilder:validation:XValidation:rule="self.id == self.jobName && self.id.matches('^tide-stage-check-[a-f0-9]{40}$')",message="invalid Stage Task check execution identity"
// +kubebuilder:validation:XValidation:rule="!has(self.settledCostCents) || (has(self.settled) && self.settled)",message="charged cost requires settlement acknowledgement"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || !has(oldSelf.settledCostCents) || (has(self.settledCostCents) && self.settledCostCents == oldSelf.settledCostCents)",message="settled attempt cost is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || self.executorID == oldSelf.executorID",message="check executor identity is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || self.executorJobUID == oldSelf.executorJobUID",message="check executor Job identity is immutable"
// +kubebuilder:validation:XValidation:rule="self.id != oldSelf.id || self.executorInput == oldSelf.executorInput",message="check executor input is immutable"
// +kubebuilder:validation:XValidation:rule="self.executorInput.sourceUID == self.ownerUID && self.executorInput.path == 'task-input.json' && !has(self.executorInput.executionID)",message="check must pin its owner's retained executor input"
// +kubebuilder:validation:XValidation:rule="!has(self.jobUID) || self.jobUID != self.executorJobUID",message="check requires an independent Job UID"
// +kubebuilder:validation:XValidation:rule="!has(self.settled) || !self.settled || has(self.settledCostCents)",message="check acknowledgement requires exact charged cost"
type StageTaskCheckExecution struct {
	// ExecutorID, Job UID and input identify the settled original executor.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern="^tide-stage-task-[a-f0-9]{40}$"
	ExecutorID string `json:"executorID"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	ExecutorJobUID string           `json:"executorJobUID"`
	ExecutorInput  StageArtifactRef `json:"executorInput"`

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
	OwnerUID string           `json:"ownerUID"`
	Parent   TaskStageRef     `json:"parent"`
	Input    StageArtifactRef `json:"input"`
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
	// SettledCostCents is this attempt's exact Project charge, copied from the
	// pending settlement in the same acknowledgement patch as Settled. It is
	// not an additional tally. Nil means a historical receipt lacks attribution.
	// +optional
	// +kubebuilder:validation:Minimum=0
	SettledCostCents *int64 `json:"settledCostCents,omitempty"`
}

// TaskStatus defines the observed state of Task.
// Stays small per PERSIST-02 / Pitfall 4.
type TaskStatus struct {
	// StageCheckExecution is independent from StageExecution. Retain its exact
	// charge and archive before replacing it, including after Unknown settlement.
	// +optional
	StageCheckExecution *StageTaskCheckExecution `json:"stageCheckExecution,omitempty"`

	// StageExecution is the bounded current executor attempt for Stage-owned Tasks.
	// +optional
	StageExecution *StageTaskExecution `json:"stageExecution,omitempty"`

	// ExecutorRolledUpUID is the deterministic executor Job name whose usage
	// was acknowledged with this Task's cumulative cost. One marker per lane
	// keeps executor and independent verifier retries separate and bounded.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	ExecutorRolledUpUID string `json:"executorRolledUpUID,omitempty"`

	// VerifierRolledUpUID identifies the last acknowledged verifier Job (or
	// panel prefix) for this Task attempt. The panel settles its summed usage.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	VerifierRolledUpUID string `json:"verifierRolledUpUID,omitempty"`

	// ReduceRolledUpUID acknowledges aggregate filter/tournament verifier
	// usage for this reduce attempt. Judge Jobs use ExecutorRolledUpUID;
	// tournament merge executors retain their own executor acknowledgement.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	ReduceRolledUpUID string `json:"reduceRolledUpUID,omitempty"`

	// +optional
	Phase string `json:"phase,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// +optional
	Attempt int `json:"attempt,omitempty"`

	// +optional
	ExitCode *int `json:"exitCode,omitempty"`

	// StartedAt is the wall-clock time the reconciler dispatched the Job for this
	// Task. Used by handleJobCompletion to anchor the output-path validation time
	// window (Warning #5 / HARN-05).
	// +optional
	StartedAt *metav1.Time `json:"startedAt,omitempty"`

	// +optional
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`

	// TaskSpanEmittedUID is the UID of the executor Job whose completion has
	// already had its dispatch span synthesized. Mirrors {Level}SpanEmittedUID
	// on the four planner-level Status structs (Phase 43 TRACE-01).
	// +optional
	TaskSpanEmittedUID string `json:"taskSpanEmittedUID,omitempty"`

	// TaskTraceSpanID is the OTel SpanID of this Task's own synthesized span,
	// persisted for Phase 46's dashboard deep-link (OBS-04). Never store the
	// TraceID — always re-derivable from Project.UID via otelai.TraceIDFromUID.
	// +optional
	TaskTraceSpanID string `json:"taskTraceSpanID,omitempty"`

	// TaskTraceReporterSpawnedUID is the UID of the completed executor Job whose
	// trace-only reporter Job has been spawned for this Task attempt — the
	// durable gate closing the CR-01 window where the name-only spawn gate in
	// spawnTaskTraceReporterIfNeeded re-opens after the reporter Job's 300s
	// TTL-GC and a sustained-reconcile parent re-Creates a duplicate reporter
	// with recomputed options (Phase 47 gap-closure; mirrors TaskSpanEmittedUID's
	// per-attempt keying). The value is the completed Job's UID — Task always
	// observes a non-nil completedJob at this call site, so there is no
	// name-fallback branch here (unlike the four planner-level markers).
	// +optional
	TaskTraceReporterSpawnedUID string `json:"taskTraceReporterSpawnedUID,omitempty"`

	// MemoryHandoffSpawnedUID records the attempt key whose deterministic
	// memory handoff ingest Job has been spawned, closing the same re-spawn
	// window the trace-reporter marker closes: the bounded ingest Job is
	// TTL-collected, so a name-only gate would re-open on a later reconcile.
	// Ingest is server-side idempotent, so a duplicate would be harmless but
	// wasteful; the marker keeps spawn exactly-once per verified attempt.
	// +optional
	MemoryHandoffSpawnedUID string `json:"memoryHandoffSpawnedUID,omitempty"`

	// RoundPromptStagedUID (Plan 61-19, 61-VERIFICATION.md gap 3) records
	// that THIS Task's Spec.PromptPath has already been staged to the
	// project PVC by its own in-namespace prompt-writer Job, so the
	// name-only spawn gate in ensureRoundPromptWritten can never re-open
	// after that Job's 300s TTL-GC (reporter_jobspec.go
	// TTLSecondsAfterFinished) — the merge/salvage stage this Task feeds
	// routinely outlives that window. The value is the Succeeded
	// prompt-writer Job's own UID. Mirrors TaskTraceReporterSpawnedUID's
	// durable per-attempt marker shape, but is per-Task and needs no
	// attempt key: a retry lap deletes and re-Creates the member
	// (retryOrExhaustTournamentMerge), and the fresh object carries empty
	// status, so a stale marker can never leak across a retry.
	// +optional
	RoundPromptStagedUID string `json:"roundPromptStagedUID,omitempty"`

	// TidepoolWinnerCarriedUID (Plan 61-19, 61-VERIFICATION.md gap 3) records
	// that the rung-winner sibling carrying this UID has already had its
	// materializing carrier reporter Job observed Succeeded, so
	// ensureRungWinnerCarried's name-only spawn gate can never re-open after
	// that reporter Job's 300s TTL-GC and flip a re-created carrier's
	// transient failure into carryFailedEmpty — a false round failure for a
	// winner that already carried. The value is the winner sibling's own
	// UID (never a bare boolean): a genuinely different winner on a fresh
	// attempt still carries, because its UID will not match. Sibling of
	// TidepoolWinnerSettledUID below — settlement (budget/metric roll-up)
	// vs. materialization (children landed) are distinct triggers, never
	// conflated — and of RoundPromptStagedUID above, sharing the same
	// TaskTraceReporterSpawnedUID TTL-GC defect class.
	// +optional
	TidepoolWinnerCarriedUID string `json:"tidepoolWinnerCarriedUID,omitempty"`

	// TidepoolWinnerSettledUID gates winner/routing bookkeeping and best-effort
	// metrics for a reduce attempt ("<taskUID>-<attempt>"). It does not prove
	// that usage was charged: historical versions wrote this marker first.
	// ExecutorRolledUpUID (judge) or ReduceRolledUpUID (filter/tournament)
	// independently acknowledges billing before this marker is written.
	// +optional
	TidepoolWinnerSettledUID string `json:"tidepoolWinnerSettledUID,omitempty"`

	// TournamentPanelLandedUID (Plan 61-13, CR-03) records that THIS reduce
	// Task's tournament panel — every candidate's K-seat verdict — has been
	// observed terminal and folded into decisions for the given attempt key
	// ("{taskUID}-{attempt}"), so a subsequent reconcile of the SAME attempt
	// (e.g. one occurring after a seat Job's 600s TTL-GC mid-merge,
	// internal/dispatch/podjob/jobspec.go DefaultTTLSecondsAfterFinished)
	// skips dispatchTournamentPanel/collectTournamentDecisions entirely and
	// proceeds straight to the merge seam using PersistedPanelDecisions
	// below — never a re-dispatch (re-bill) of the whole N*K panel, and
	// never a re-ranked winner drifting from the merge member's own
	// provenance. Fires EARLIER than — and is DISTINCT from —
	// TidepoolWinnerSettledUID above: that one gates outcome bookkeeping;
	// ReduceRolledUpUID separately acknowledges the charge. This marker gates
	// the panel fold at round landing.
	// Mirrors TaskTraceReporterSpawnedUID's durable per-attempt marker
	// shape — the SAME "name-only spawn gate re-opens after TTL-GC" defect
	// class, generalized from a single reporter Job to a whole N*K verifier
	// panel. Only ever set on a tidepool tournament reduce CR
	// (Spec.Tidepool.Reduce.Strategy == "tournament"), never on an ordinary
	// Task.
	// +optional
	TournamentPanelLandedUID string `json:"tournamentPanelLandedUID,omitempty"`

	// PersistedPanelDecisions is the bounded, per-candidate folded verdict
	// the tournament panel produced at the attempt TournamentPanelLandedUID
	// records — populated exactly once, alongside the marker above, by
	// persistTournamentPanelDecisions. Reused on every subsequent reconcile
	// of the SAME attempt (reconstructTournamentDecisions) to rebuild the
	// map[string]pkgdispatch.GateDecision rankTournamentCandidates/
	// renderTournamentMergePrompt/buildSalvageRecord all consume, so the
	// bracket winner and runner-up ordering stay STABLE across the long
	// merge/salvage stage even after a seat Job's own envelope has been
	// TTL-GC'd out from under a fresh read. Bounded: each Summary is capped
	// via salvageBoundText (the SAME bound the salvage record's own
	// free-text fields use), and the per-finding free-text detail
	// (Dimension/Evidence/SuggestedFix) is intentionally NOT round-tripped
	// — only the counts a deterministic re-rank needs
	// (BlockerCount/FindingCount) — that free-text detail lives on the
	// candidate's own panel-seat envelope/trace, never CRD status
	// (PERSIST-02 / TaskTraceReporterSpawnedUID's own etcd-size
	// discipline).
	// +optional
	PersistedPanelDecisions []TournamentPanelDecision `json:"persistedPanelDecisions,omitempty"`

	// PersistedPanelUsage is the bounded SUM of every candidate's K-seat
	// panel spend for the attempt TournamentPanelLandedUID records —
	// populated exactly once, alongside PersistedPanelDecisions above, by
	// persistTournamentPanelDecisions (Phase 61 61-18 WR-02). Lets a
	// matched-marker reconcile settle the round's REAL spend via
	// budget.RollUpReduceUsage instead of a zero — the fix that lets the
	// dispatchTournamentReduce skip gate on TournamentPanelLandedUID ALONE
	// (not also TidepoolWinnerSettledUID), closing the crash window where a
	// manager restart between the two markers used to fall through and
	// re-Create (re-bill) the whole N*K panel.
	// +optional
	PersistedPanelUsage *TournamentPanelUsage `json:"persistedPanelUsage,omitempty"`

	// LoopStatus carries the Task loop's current-iteration summary + exit
	// reason only (Phase 51 D-07/LOOP-03 — no accumulating iteration
	// history; see TestLoopStatus_NoForbiddenFields). Re-derivable across a
	// restart from Attempt above + the completed-set, never a cache of
	// iteration history.
	// +optional
	LoopStatus LoopStatus `json:"loopStatus,omitempty"`

	// LockedSHA is a COARSE temporal anchor recorded at dispatch: the run
	// branch's LastPushedSHA at the moment a contract-bearing attempt was
	// dispatched (LO-03). It is NOT the commit at which spec.verification
	// transitioned to Locked, and — because the verification contract lives in
	// the CRD (spec.verification.phase/version per RESEARCH Pitfall 2 / Open
	// Question 1), not in git — `git show <lockedSHA>` does not by itself
	// reproduce the contract. It is a best-effort provenance anchor, not a
	// literal TASK-01 git-show reproduction guarantee.
	// +optional
	LockedSHA string `json:"lockedSHA,omitempty"`

	// LastAttemptEvidence is the compact, current-iteration-only run-evidence
	// projection captured at the most recent executor completion (Phase 51
	// BL-01). It carries the EXECUTOR's changed-file manifest + commands — data
	// the verifier's read-only envelope never writes — so the anti-gaming
	// detector's belt-and-suspenders (repairOrHalt, TASK-06) and the repair
	// evidence packet (stageEvidencePacket, TASK-02) can read it after the
	// executor's out.json has been overwritten by the verifier's verdict-only
	// envelope. Overwritten every attempt (LOOP-03 — no history) and bounded
	// (PERSIST-02).
	// +optional
	LastAttemptEvidence *RunEvidenceSummary `json:"lastAttemptEvidence,omitempty"`

	// CullCascadeKey is "<nodeUID>-<cull.requestedAt RFC3339>" once this
	// Task's own cull-cascade side effect (kill an in-flight pod) has fired
	// for the current cull marker — prevents re-firing the cascade on every
	// reconcile (Phase 62 OVR-01), mirroring TaskSpanEmittedUID's
	// per-attempt marker pattern.
	// +optional
	CullCascadeKey string `json:"cullCascadeKey,omitempty"`

	// CullRefundKey is "<nodeUID>-<cull.requestedAt RFC3339>" once this
	// Task's allocated-minus-spent refund to the parent envelope has
	// settled for the current cull marker — prevents double-refunding on
	// re-reconcile (Phase 62 OVR-01/OVR-03).
	// +optional
	CullRefundKey string `json:"cullRefundKey,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:storageversion
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="!has(self.spec.dependsOn) || !(self.metadata.name in self.spec.dependsOn)",message="a task cannot depend on itself"

// Task is the Schema for the tasks API
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.stageExecution) || (has(self.spec.stageRef) && self.status.stageExecution.parent.name == self.spec.stageRef.name && self.status.stageExecution.parent.uid == self.spec.stageRef.uid && self.status.stageExecution.parent.revision == self.spec.stageRef.revision && self.status.stageExecution.parent.planDigest == self.spec.stageRef.planDigest && self.status.stageExecution.parent.childKey == self.spec.stageRef.childKey)",message="Stage executor must bind Task membership"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || !has(oldSelf.status.stageExecution) || (has(self.status) && has(self.status.stageExecution))",message="durable Stage executor cannot be erased"
// +kubebuilder:validation:XValidation:rule="(has(oldSelf.status) && has(oldSelf.status.stageExecution)) || !has(self.status) || !has(self.status.stageExecution) || (self.status.stageExecution.attempt == 1 && self.status.stageExecution.state == 'Requested' && !has(self.status.stageExecution.dispatchStartedAt))",message="first Stage executor must be requested attempt one"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.stageCheckExecution) || (has(self.spec.stageRef) && self.status.stageCheckExecution.parent.name == self.spec.stageRef.name && self.status.stageCheckExecution.parent.uid == self.spec.stageRef.uid && self.status.stageCheckExecution.parent.revision == self.spec.stageRef.revision && self.status.stageCheckExecution.parent.planDigest == self.spec.stageRef.planDigest && self.status.stageCheckExecution.parent.childKey == self.spec.stageRef.childKey)",message="Stage check must bind Task membership"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || !has(oldSelf.status.stageCheckExecution) || (has(self.status) && has(self.status.stageCheckExecution))",message="durable Stage check cannot be erased"
// +kubebuilder:validation:XValidation:rule="(has(oldSelf.status) && has(oldSelf.status.stageCheckExecution)) || !has(self.status) || !has(self.status.stageCheckExecution) || (self.status.stageCheckExecution.attempt == 1 && self.status.stageCheckExecution.state == 'Requested' && !has(self.status.stageCheckExecution.dispatchStartedAt))",message="first Stage check must be requested attempt one"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.stageCheckExecution) || (has(oldSelf.status) && has(oldSelf.status.stageCheckExecution) && self.status.stageCheckExecution.id == oldSelf.status.stageCheckExecution.id) || (has(self.status.stageExecution) && self.status.stageExecution.state == 'Completed' && has(self.status.stageExecution.settled) && self.status.stageExecution.settled && has(self.status.stageExecution.settledCostCents) && has(self.status.stageExecution.jobUID) && has(self.status.stageExecution.finishedAt) && self.status.stageCheckExecution.executorID == self.status.stageExecution.id && self.status.stageCheckExecution.executorJobUID == self.status.stageExecution.jobUID && self.status.stageCheckExecution.executorInput.path == self.status.stageExecution.input.path && self.status.stageCheckExecution.executorInput.commit == self.status.stageExecution.input.commit && self.status.stageCheckExecution.executorInput.sha256 == self.status.stageExecution.input.sha256 && self.status.stageCheckExecution.executorInput.sourceUID == self.status.stageExecution.input.sourceUID && self.status.stageCheckExecution.requestedAt >= self.status.stageExecution.finishedAt)",message="new Stage check must bind the exact settled successful executor"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || !has(oldSelf.status.stageExecution) || !has(self.status) || !has(self.status.stageExecution) || self.status.stageExecution.id == oldSelf.status.stageExecution.id || !has(self.status.stageCheckExecution) || (has(self.status.stageCheckExecution.settled) && self.status.stageCheckExecution.settled)",message="executor replacement requires independent check settlement"
type Task struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of Task
	// +required
	Spec TaskSpec `json:"spec"`

	// status defines the observed state of Task
	// +optional
	Status TaskStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// TaskList contains a list of Task
type TaskList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Task `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Task{}, &TaskList{})
}
