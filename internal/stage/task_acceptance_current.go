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

package stage

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ErrTaskAcceptancePending means the observed prerequisite has no executor
// attempt yet. Caller identity fences and all admission obligations remain.
var ErrTaskAcceptancePending = errors.New("accepted Task requires authoritative observed execution")

func verifyCurrentTaskAcceptance(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task, record *TaskAcceptance) error {
	input, ancestry, err := verifyTaskAcceptanceMembership(ctx, reader, repo, expected, record)
	if err != nil {
		return err
	}
	if err := verifyTaskAcceptanceBranch(ctx, repo, input.Branch, record); err != nil {
		return err
	}
	return fenceTaskApprovalAncestry(ctx, reader, expected, ancestry)
}

func verifyTaskAcceptanceBranch(ctx context.Context, repo *gogit.Repository, branchName string, record *TaskAcceptance) error {
	branch, err := repo.Reference(plumbing.NewBranchReferenceName(branchName), false)
	if err != nil {
		return err
	}
	if branch.Type() != plumbing.HashReference {
		return fmt.Errorf("task acceptance requires a direct Project integration branch")
	}
	return requireCommitContains(ctx, repo, branch.Hash().String(), record.Integration.IntegratedCommit)
}

// Publication validates all membership and evidence obligations before advancing
// the branch. Accepted reads additionally require actual branch containment.
func verifyTaskAcceptanceMembership(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task, record *TaskAcceptance) (*TaskInput, *Ancestry, error) {
	if expected == nil || expected.Status.StageExecution == nil || !reflect.DeepEqual(expected.Status.StageExecution, &record.Execution) {
		return nil, nil, fmt.Errorf("task acceptance attempt changed")
	}
	input, err := validateTaskAcceptance(ctx, repo, record)
	if err != nil {
		return nil, nil, err
	}
	if !reflect.DeepEqual(input.Spec, expected.Spec) {
		return nil, nil, fmt.Errorf("task acceptance content differs from retained input")
	}
	if err := VerifyTaskContainingAdmission(ctx, reader, repo, expected); err != nil {
		return nil, nil, err
	}
	decision, err := TaskTidepoolDecision(ctx, reader, repo, expected)
	if err != nil {
		return nil, nil, err
	}
	if !reflect.DeepEqual(record.Tidepool, decision) || decision != nil && decision.Winner != record.Task {
		return nil, nil, fmt.Errorf("only the verified Tidepool winner may publish acceptance")
	}
	ancestry, err := ReadTaskAncestry(ctx, reader, expected)
	if err != nil {
		return nil, nil, err
	}
	if err := checkCulledScopes(ancestry.Stages); err != nil {
		return nil, nil, err
	}
	if err := CheckRequiredApprovals(ancestry); err != nil {
		return nil, nil, err
	}
	parent := ancestry.Stages[len(ancestry.Stages)-1]
	policy := ResolvePolicy(ancestry.PolicyLayers()...)
	if !reflect.DeepEqual(input.Admission, parent.Status.AdmittedRevision) || !reflect.DeepEqual(input.ParentPlan, parent.Spec.Plan) || !reflect.DeepEqual(input.Policy, policy) || input.Branch != ancestry.Project.Status.Git.BranchName {
		return nil, nil, fmt.Errorf("task acceptance revision or effective policy changed")
	}
	if expected.Spec.Culled != nil {
		return nil, nil, fmt.Errorf("culled Task cannot provide current accepted work")
	}
	if err := checkExecutionHoldConditions(kindTask, expected.Name, expected.Status.Conditions); err != nil {
		return nil, nil, err
	}
	if expected.Status.Phase == tidev1.LevelPhaseVerifyHalted {
		return nil, nil, fmt.Errorf("task %s verification remains halted", expected.Name)
	}
	for _, scope := range ancestry.Stages {
		if err := checkExecutionHoldConditions(kindStage, scope.Name, scope.Status.Conditions); err != nil {
			return nil, nil, err
		}
	}
	return input, ancestry, nil
}

// VerifyAcceptedTask validates the current exact attempt's immutable acceptance
// against live sealed membership, revision approvals, policy and integration.
// It grants no reservation/dispatch authority. Caller must hold the Project Lease.
func VerifyAcceptedTask(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task) (*tidev1.StageArtifactRef, *TaskAcceptance, error) {
	return readCurrentTaskAcceptance(ctx, reader, repo, expected)
}

// ObserveAcceptedTask verifies current immutable acceptance without acquiring
// a Lease or writing. It fences the observed Task version before and after the
// existing membership, approval, policy and branch checks. This is a read
// snapshot and grants no admission, integration or dispatch authority.
func ObserveAcceptedTask(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task) (*tidev1.StageArtifactRef, *TaskAcceptance, error) {
	if reader == nil || expected == nil || expected.ResourceVersion == "" {
		return nil, nil, fmt.Errorf("task acceptance observation requires authoritative identity")
	}
	// Membership, admission and approval checks each read the same ancestry.
	// The shared observation repeats every read, the Task's included, after
	// the last check, so it is the closing fence.
	var ref *tidev1.StageArtifactRef
	record, err := observeCurrentObjects(ctx, reader, func(current client.Reader) (*TaskAcceptance, error) {
		var observed tidev1.Task
		if err := current.Get(ctx, client.ObjectKeyFromObject(expected), &observed); err != nil {
			return nil, err
		}
		if err := FenceVersion("task changed during acceptance observation", expected, &observed, true); err != nil {
			return nil, err
		}
		var record *TaskAcceptance
		var err error
		ref, record, err = readCurrentTaskAcceptance(ctx, current, repo, expected)
		return record, err
	})
	if err != nil {
		return nil, nil, err
	}
	return ref, record, nil
}

func readCurrentTaskAcceptance(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task) (*tidev1.StageArtifactRef, *TaskAcceptance, error) {
	if reader == nil || expected == nil || expected.Spec.ProjectRef == nil {
		return nil, nil, fmt.Errorf("accepted Task requires authoritative observed execution")
	}
	if expected.Status.StageExecution == nil {
		return nil, nil, ErrTaskAcceptancePending
	}
	ref, record, err := ReadTaskAcceptance(ctx, repo, expected.Namespace, *expected.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: expected.Name, UID: string(expected.UID)}, expected.Status.StageExecution.ID)
	if err != nil {
		return nil, nil, err
	}
	if err := verifyCurrentTaskAcceptance(ctx, reader, repo, expected, record); err != nil {
		return nil, nil, err
	}
	return ref, record, nil
}
