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

package api

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// These are observed object bindings. They do not authenticate Git contents or
// turn an approval, seal, stopped Job or output artifact into accepted work.
type stageInspection struct {
	Scope             tidev1.ScopeRef                 `json:"scope"`
	Parent            *tidev1.TaskStageRef            `json:"parent,omitempty"`
	Plan              *tidev1.StagePlanBinding        `json:"plan,omitempty"`
	Pending           *tidev1.StageAdmissionRecord    `json:"pending,omitempty"`
	Admitted          *tidev1.StageAdmissionRecord    `json:"admitted,omitempty"`
	Approval          *tidev1.StageApprovalRecord     `json:"approval,omitempty"`
	ApprovalMatches   bool                            `json:"approvalMatches"`
	AdmissionMatches  bool                            `json:"admissionMatches"`
	Policy            stageadmission.ResolvedPolicy   `json:"policy"`
	PolicyDigest      string                          `json:"policyDigest"`
	Planner           *tidev1.StagePlannerExecution   `json:"planner,omitempty"`
	Outcome           *tidev1.StageOutcomeExecution   `json:"outcome,omitempty"`
	Executor          *tidev1.StageTaskExecution      `json:"executor,omitempty"`
	Check             *tidev1.StageTaskCheckExecution `json:"check,omitempty"`
	Commands          []string                        `json:"commands"`
	RequiredArtifacts []string                        `json:"requiredArtifacts"`
	ContractError     string                          `json:"contractError,omitempty"`
}

func inspectStageScope(ctx context.Context, reader client.Reader, project *tidev1.Project, obj client.Object, member dispatchOwner) (scopeInspection, error) {
	result := scopeInspection{ProjectUID: string(project.UID), Namespace: project.Namespace, Scope: member, Generation: obj.GetGeneration(), ResourceVersion: obj.GetResourceVersion(), TopologyMode: "stages", Conditions: []metav1.Condition{}, VerificationSource: "Stage policy", ApprovalHandoff: approvalHandoff{UnavailableReason: "Stage revision approval applies to a Stage, not a Project or Task."}}
	var ancestry *stageadmission.Ancestry
	var scope *tidev1.Stage
	var task *tidev1.Task
	var err error
	switch v := obj.(type) {
	case *tidev1.Project:
		result.State = stageProjectScopeState(v)
		result.Conditions = v.Status.Conditions
		ancestry = &stageadmission.Ancestry{Project: project}
	case *tidev1.Stage:
		scope = v
		result.State, result.Conditions = stageScopeState(v), v.Status.Conditions
		ancestry, err = stageadmission.ReadAncestry(ctx, reader, v)
	case *tidev1.Task:
		task = v
		result.State, result.Conditions = stageTaskScopeState(v), v.Status.Conditions
		ancestry, err = stageadmission.ReadTaskAncestry(ctx, reader, v)
	default:
		return result, fmt.Errorf("unsupported Stage inspection scope")
	}
	if err != nil {
		return result, err
	}
	if err := checkStageSnapshot(ctx, reader, project, ancestry.Project); err != nil {
		return result, err
	}
	policy := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
	digest, err := stageadmission.PolicyDigest(policy)
	if err != nil {
		return result, err
	}
	native := &stageInspection{Policy: policy, PolicyDigest: digest, Commands: []string{}, RequiredArtifacts: []string{}}
	if scope == nil && len(ancestry.Stages) > 0 {
		scope = ancestry.Stages[len(ancestry.Stages)-1]
	}
	if scope != nil {
		native.Scope = tidev1.ScopeRef{Kind: stageKind, Name: scope.Name, UID: string(scope.UID)}
		native.Plan, native.Pending, native.Admitted, native.Approval = scope.Spec.Plan, scope.Status.PendingRevision, scope.Status.AdmittedRevision, scope.Status.Approval
		native.ApprovalMatches = stageadmission.ApprovalMatches(scope, digest)
		native.AdmissionMatches = stageadmission.AdmissionMatches(scope, digest)
		native.Planner = scope.Status.PlannerExecution
		native.Outcome = scope.Status.VerificationExecution
		result.ApprovalRequested = scope.Status.Approval != nil
	}
	if task != nil {
		native.Parent, native.Executor, native.Check = task.Spec.StageRef, task.Status.StageExecution, task.Status.StageCheckExecution
		native.Commands, native.RequiredArtifacts, err = stageadmission.TaskAcceptanceContract(&stageadmission.TaskInput{Spec: task.Spec, Policy: policy})
		if err != nil {
			native.ContractError = err.Error()
			native.Commands, native.RequiredArtifacts = []string{}, []string{}
		}
	} else {
		v := policy.Policy.Verification
		if v.GateCommand != nil {
			native.Commands = append(native.Commands, *v.GateCommand)
		}
		if v.Commands != nil {
			native.Commands = append(native.Commands, *v.Commands...)
		}
		if v.RequiredArtifacts != nil {
			native.RequiredArtifacts = append(native.RequiredArtifacts, *v.RequiredArtifacts...)
		}
	}
	result.Stage = native
	result.BoundaryPolicy = *policy.Policy.Approval.Mode
	source := policy.Sources["approval.mode"]
	result.BoundaryPolicySource = source.Kind
	if source.Name != "" {
		result.BoundaryPolicySource += "/" + source.Name + " (UID " + source.UID + ")"
	}
	if _, ok := obj.(*tidev1.Stage); ok {
		result.ApprovalHandoff = stageApprovalHandoff(project, scope, digest, native.ApprovalMatches)
	}
	if result.Conditions == nil {
		result.Conditions = []metav1.Condition{}
	}
	// ReadAncestry fences the initial snapshots. Recheck every identity and version
	// before exposing policy/revision combinations, without implying a transaction.
	fence := []client.Object{project, obj}
	for _, ancestor := range ancestry.Stages {
		fence = append(fence, ancestor)
	}
	for _, original := range fence {
		current := original.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(original), current); err != nil {
			return result, err
		}
		if err := checkStageSnapshot(ctx, reader, original, current); err != nil {
			return result, err
		}
	}
	return result, nil
}

func stageApprovalHandoff(project *tidev1.Project, scope *tidev1.Stage, digest string, matches bool) approvalHandoff {
	reason := ""
	plan, pending := scope.Spec.Plan, scope.Status.PendingRevision
	switch {
	case !project.DeletionTimestamp.IsZero() || !scope.DeletionTimestamp.IsZero():
		reason = "The Project or Stage is terminating."
	case stageadmission.AdmissionMatches(scope, digest):
		reason = "This revision is already admitted; approval does not retry or accept work."
	case stageadmission.PlanChangesPending(scope):
		reason = "This revision was sent back for changes. Its planner is writing the next one, which needs its own approval."
	case matches:
		reason = "A matching revision approval is already recorded; admission and dispatch remain independent."
	case scope.UID == "" || scope.Generation < 1:
		reason = "The Stage snapshot lacks immutable identity or generation."
	case plan == nil || pending == nil:
		reason = "This Stage has no pending revision to review."
	default:
		if pending.Key.Revision != plan.Revision || pending.Key.PlanDigest != plan.Digest || pending.Artifact != plan.Artifact || pending.Manifest != plan.ChildrenManifest || pending.ManifestDigest != plan.ChildrenManifest.SHA256 || pending.ChildMode != plan.ChildMode || pending.EffectivePolicyDigest != digest || pending.Seal != "" || pending.AdmittedAt != nil || !inspectionDigest(plan.Digest) || !inspectionDigest(plan.Artifact.SHA256) || !inspectionDigest(pending.ManifestDigest) {
			reason = "The pending revision or policy changed, or admission is already sealed; inspect again."
		}
	}
	if reason != "" {
		return approvalHandoff{UnavailableReason: reason}
	}
	args := []string{"tide", "approve", "stage/" + scope.Name, "--namespace", scope.Namespace, "--revision", strconv.FormatInt(plan.Revision, 10), "--digest", plan.Digest, "--expected-uid", string(scope.UID), "--project-uid", string(project.UID), "--generation", strconv.FormatInt(scope.Generation, 10)}
	for i := range args {
		args[i] = shellQuote(args[i])
	}
	return approvalHandoff{Command: strings.Join(args, " "), ActorRequired: true}
}

func inspectionDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			if c < 'a' || c > 'f' {
				return false
			}
		}
	}
	return true
}
