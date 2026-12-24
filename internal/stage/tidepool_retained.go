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
	"bytes"
	"context"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// Rebuild the group from the winner's pinned manifest. Neither the winner's
// own receipt nor a mutable reducer status is sufficient to cast a vote.
func verifyRetainedTidepool(ctx context.Context, repo *gogit.Repository, input *TaskInput, record *TaskAcceptance) error {
	d := record.Tidepool
	if d.Winner != record.Task || !validBoundScope(d.Reducer) || d.Reducer.Kind != kindTask || len(d.Votes) > 16 {
		return fmt.Errorf("invalid retained Tidepool identity")
	}
	raw, err := ReadGitManifest(ctx, repo, input.ParentPlan.ChildrenManifest, nil)
	if err != nil {
		return err
	}
	manifest, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
	if err != nil {
		return err
	}
	batch, err := retainedTaskBatch(input, manifest)
	if err != nil {
		return err
	}
	var reducer *tidev1.Task
	candidates := map[string]*tidev1.Task{}
	for _, p := range batch {
		task := p.Pending.(*tidev1.Task)
		if task.Name == d.Reducer.Name && task.Spec.StageRef.ChildKey == d.ReducerKey {
			reducer = task
		}
		if task.Labels[owner.LabelTidepoolRole] == tidepoolSiblingRole && task.Labels[owner.LabelTidepoolGroup] == d.Reducer.Name {
			candidates[task.Name] = task
		}
	}
	if reducer == nil || reducer.Spec.Tidepool == nil || len(candidates) != len(d.Votes) {
		return fmt.Errorf("retained Tidepool differs from manifest")
	}
	deps := make([]tidev1.StagePrerequisite, 0, len(d.Votes))
	for _, vote := range d.Votes {
		desired := candidates[vote.Task.Name]
		if desired == nil || vote.Task.UID == d.Reducer.UID {
			return fmt.Errorf("foreign or duplicate Tidepool vote")
		}
		delete(candidates, vote.Task.Name)
		deps = append(deps, tidev1.StagePrerequisite{Target: vote.Task, Revision: input.Admission.Key.Revision, Evidence: evidenceAccepted})
		if err := verifyRetainedVote(ctx, repo, input, record, desired, vote); err != nil {
			return err
		}
	}
	members, err := sortedPrerequisites(deps)
	if err != nil {
		return err
	}
	winner, err := quorumWinner(reducer.Spec.Tidepool, members, d.Votes)
	if err != nil {
		return err
	}
	if winner != record.Task {
		return fmt.Errorf("retained Tidepool winner changed")
	}
	return nil
}

func verifyRetainedVote(ctx context.Context, repo *gogit.Repository, input *TaskInput, record *TaskAcceptance, desired *tidev1.Task, vote TidepoolVote) error {
	_, settled, err := ReadTaskCheckSettlement(ctx, repo, input.Namespace, record.Project, vote.Task, vote.Settlement.ExecutionID)
	if err != nil {
		return err
	}
	checked, err := ReadTaskCheckInputArtifact(ctx, repo, vote.Task, settled.Execution.Input)
	if err != nil {
		return err
	}
	task := verificationLoopTask(checked.Subject)
	task.Status.StageExecution = checked.Executor.DeepCopy()
	task.Status.StageCheckExecution = settled.Execution.DeepCopy()
	expected, err := pendingMaterial(desired)
	if err != nil {
		return err
	}
	observed, err := pendingMaterial(task)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, observed) || !reflect.DeepEqual(checked.Subject.Admission, input.Admission) || !reflect.DeepEqual(checked.Subject.ParentPlan, input.ParentPlan) || !reflect.DeepEqual(checked.Subject.Spec.ExecutionDependencies, input.Spec.ExecutionDependencies) {
		return fmt.Errorf("retained Tidepool member differs from accepted plan")
	}
	actual, err := readTidepoolVote(ctx, repo, task, vote.Task)
	if err != nil {
		return err
	}
	if actual != vote {
		return fmt.Errorf("retained Tidepool vote changed")
	}
	if vote.Task == record.Task && (!reflect.DeepEqual(checked.Executor, record.Execution) || settled.Execution.ID != record.Verification.ID || vote.CheckJobUID != record.Verification.JobUID) {
		return fmt.Errorf("retained Tidepool winner differs from accepted check")
	}
	return nil
}

// The Stage accepts the winner once, but its seal always covers the whole
// physical batch, including losing siblings and the logical reducer.
func (child OutcomeChild) physicalBindings() []ChildBinding {
	d := child.Tidepool
	if d == nil {
		return []ChildBinding{child.Binding}
	}
	bindings := []ChildBinding{{ChildKey: d.ReducerKey, Scope: d.Reducer, Revision: child.Binding.Revision}}
	for _, v := range d.Votes {
		bindings = append(bindings, ChildBinding{ChildKey: v.ChildKey, Scope: v.Task, Revision: child.Binding.Revision})
	}
	return bindings
}
