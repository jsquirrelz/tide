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
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TidepoolVote points at an immutable settled check. Its verdict must be
// reconstructed from that check, never from a Task phase or condition.
type TidepoolVote struct {
	ChildKey       string                  `json:"childKey"`
	Task           tidev1.ScopeRef         `json:"task"`
	Settlement     tidev1.StageArtifactRef `json:"settlement"`
	ExecutorJobUID string                  `json:"executorJobUID"`
	CheckJobUID    string                  `json:"checkJobUID"`
	Verdict        dispatch.Verdict        `json:"verdict"`
}

type TidepoolDecision struct {
	ReducerKey string          `json:"reducerKey"`
	Reducer    tidev1.ScopeRef `json:"reducer"`
	Votes      []TidepoolVote  `json:"votes"`
	Winner     tidev1.ScopeRef `json:"winner"`
}

// A partial count may meet the threshold, but a later approval can change
// the lexicographic winner. Wait for every member in sealed dependency order.
func quorumWinner(pool *tidev1.TidepoolSpec, members []tidev1.StagePrerequisite, votes []TidepoolVote) (tidev1.ScopeRef, error) {
	var zero, winner tidev1.ScopeRef
	if pool == nil || pool.Reduce == nil || pool.Reduce.Strategy != "quorum" || int(pool.N) != len(members) || validateTaskProposalTidepool(pool) != nil || len(votes) > len(members) {
		return zero, fmt.Errorf("invalid Stage quorum membership or reducer")
	}
	if len(votes) < len(members) {
		return zero, ErrTaskAcceptancePending
	}
	jobs, checks, tasks := map[string]bool{}, map[string]bool{}, map[string]bool{}
	approved := 0
	for i, v := range votes {
		if v.Task != members[i].Target || v.Task.Kind != kindTask || v.Task.UID == "" || tasks[v.Task.UID] || v.Settlement.SourceUID != v.Task.UID || v.Settlement.ExecutionID == "" || checks[v.Settlement.ExecutionID] {
			return zero, fmt.Errorf("invalid or repeated Stage quorum vote")
		}
		tasks[v.Task.UID] = true
		checks[v.Settlement.ExecutionID] = true
		for _, uid := range []string{v.ExecutorJobUID, v.CheckJobUID} {
			if uid == "" || jobs[uid] {
				return zero, fmt.Errorf("missing or repeated Stage quorum Job")
			}
			jobs[uid] = true
		}
		switch v.Verdict {
		case dispatch.VerdictApproved:
			approved++
			if winner.UID == "" || v.Task.Name < winner.Name {
				winner = v.Task
			}
		case dispatch.VerdictBlocked, dispatch.VerdictRepairable:
		default:
			return zero, fmt.Errorf("invalid Stage quorum verdict")
		}
	}
	if approved < int(pool.Reduce.MinSuccess) {
		return zero, fmt.Errorf("stage quorum has %d approvals, needs %d", approved, pool.Reduce.MinSuccess)
	}
	return winner, nil
}

// ReadTidepoolQuorum verifies the whole sealed group and each native receipt.
// It grants no authority to promote the winner. The caller must still fence
// current acceptance authority and the branch under the Project Lease.
func ReadTidepoolQuorum(ctx context.Context, reader client.Reader, repo *gogit.Repository, reducer *tidev1.Task) (*TidepoolDecision, error) {
	if reducer == nil || reducer.Spec.Tidepool == nil || reducer.Labels[owner.LabelTidepoolRole] != tidepoolReducerRole || reducer.Spec.ProjectRef == nil || reducer.Spec.StageRef == nil {
		return nil, fmt.Errorf("stage quorum requires a reducer")
	}
	return observeNativeRead(ctx, repo, func(observed *gogit.Repository) (*TidepoolDecision, error) {
		if err := VerifyTaskContainingAdmission(ctx, reader, observed, reducer); err != nil {
			return nil, err
		}
		if err := VerifyTaskExecutionHolds(ctx, reader, reducer); err != nil {
			return nil, err
		}
		members := reducer.Spec.ExecutionDependencies
		decision := &TidepoolDecision{ReducerKey: reducer.Spec.StageRef.ChildKey, Reducer: tidev1.ScopeRef{Kind: kindTask, Name: reducer.Name, UID: string(reducer.UID)}}
		versions := make(map[client.ObjectKey]string, len(members))
		for _, dep := range members {
			var task tidev1.Task
			key := client.ObjectKey{Namespace: reducer.Namespace, Name: dep.Target.Name}
			if err := reader.Get(ctx, key, &task); err != nil {
				return nil, err
			}
			if task.Spec.Culled != nil || task.Spec.ProjectRef == nil || *task.Spec.ProjectRef != *reducer.Spec.ProjectRef || task.Spec.StageRef == nil || task.Spec.StageRef.Revision != dep.Revision || task.Spec.StageRef.UID != reducer.Spec.StageRef.UID || string(task.UID) != dep.Target.UID || task.Labels[owner.LabelTidepoolGroup] != reducer.Name || task.Labels[owner.LabelTidepoolRole] != tidepoolSiblingRole || !task.DeletionTimestamp.IsZero() {
				return nil, fmt.Errorf("stage quorum sibling changed")
			}
			versions[key] = task.ResourceVersion
			vote, err := readTidepoolVote(ctx, observed, &task, dep.Target)
			if err != nil {
				return nil, err
			}
			decision.Votes = append(decision.Votes, vote)
		}
		winner, err := quorumWinner(reducer.Spec.Tidepool, members, decision.Votes)
		if err != nil {
			return nil, err
		}
		decision.Winner = winner
		if err := VerifyTaskContainingAdmission(ctx, reader, observed, reducer); err != nil {
			return nil, err
		}
		for key, version := range versions {
			var current tidev1.Task
			if err := reader.Get(ctx, key, &current); err != nil {
				return nil, err
			}
			if current.ResourceVersion != version {
				return nil, ObservationChanged("stage quorum changed during verification")
			}
		}
		return decision, nil
	})
}

func readTidepoolVote(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, ref tidev1.ScopeRef) (TidepoolVote, error) {
	var zero TidepoolVote
	check := task.Status.StageCheckExecution
	executor := task.Status.StageExecution
	if executor == nil || check == nil || !executor.Settled || !check.Settled || check.State != plannerCompleted || check.Output == nil {
		return zero, ErrTaskAcceptancePending
	}
	settlement, record, err := ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, ref, check.ID)
	if err != nil {
		return zero, err
	}
	if !reflect.DeepEqual(check, &record.Execution) {
		return zero, fmt.Errorf("stage quorum settlement changed")
	}
	input, err := ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return zero, err
	}
	if !reflect.DeepEqual(executor, &input.Executor) || !reflect.DeepEqual(task.Spec, input.Subject.Spec) {
		return zero, fmt.Errorf("stage quorum executor changed")
	}
	out, err := ReadTaskCheckOutput(ctx, repo, task, *check.Output)
	if err != nil {
		return zero, err
	}
	if out.Verdict == nil || out.StageTaskCheck == nil {
		return zero, fmt.Errorf("stage quorum lacks independent verdict")
	}
	if out.Verdict.Verdict == dispatch.VerdictApproved {
		envelope, err := input.Envelope(check)
		if err != nil {
			return zero, err
		}
		if _, _, err := TaskCheckEvidence(ctx, repo, task, *envelope.StageTaskCheck, check.JobUID, out); err != nil {
			return zero, err
		}
	}
	return TidepoolVote{ChildKey: task.Spec.StageRef.ChildKey, Task: ref, Settlement: *settlement, ExecutorJobUID: executor.JobUID, CheckJobUID: check.JobUID, Verdict: out.Verdict.Verdict}, nil
}

// TaskTidepoolDecision resolves a candidate through its admitted reducer.
// A Task without grouping labels still has to pass full admission before
// publication, which rejects label removal on any sealed candidate.
func TaskTidepoolDecision(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task) (*TidepoolDecision, error) {
	if task.Labels[owner.LabelTidepoolRole] != tidepoolSiblingRole {
		return nil, nil
	}
	var reducer tidev1.Task
	key := client.ObjectKey{Namespace: task.Namespace, Name: task.Labels[owner.LabelTidepoolGroup]}
	if err := reader.Get(ctx, key, &reducer); err != nil {
		return nil, err
	}
	decision, err := ReadTidepoolQuorum(ctx, reader, repo, &reducer)
	if err != nil {
		return nil, err
	}
	for _, vote := range decision.Votes {
		if vote.Task.Name == task.Name && vote.Task.UID == string(task.UID) {
			return decision, nil
		}
	}
	return nil, fmt.Errorf("task is outside the verified Tidepool")
}
