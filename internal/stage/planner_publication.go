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
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PlannerPlanPublication composes retained input/output, deterministic artifact
// persistence and recoverable plan publication. Check must validate current
// policy, containing admission, holds and the caller's Project Lease. Validate
// must validate the complete proposed batch's semantics and Project graph.
// Neither callback may create children or publish admission.
type PlannerPlanPublication struct {
	// Rank applies the controller's existing candidate scoring and tie breaks.
	Rank                    func(*dispatch.StagePlanningRound, []dispatch.GateDecision) ([]int32, error)
	Reader                  client.Reader
	Writer                  client.Writer
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Stage, *tidev1.Project, *PlannerInput) error
	Validate                func(context.Context, *tidev1.Stage, *tidev1.Project, *PlannerProposal) error
}

func (p PlannerPlanPublication) Publish(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, error) {
	if p.Reader == nil || p.Writer == nil || p.Repository == nil || p.Check == nil || p.Validate == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("planner publication requires storage and complete validation")
	}
	store := PlannerPlanStore{Reader: p.Reader, Writer: p.Writer}
	current, err := store.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(current.Status.PlannerExecution, expected.Status.PlannerExecution) {
		return nil, fmt.Errorf("planner producer changed")
	}
	e := current.Status.PlannerExecution
	if e == nil || e.State != plannerCompleted || !e.Settled || e.Output == nil {
		return nil, fmt.Errorf("planner publication requires completed settled output")
	}
	var project tidev1.Project
	if err := p.Reader.Get(ctx, client.ObjectKey{Namespace: current.Namespace, Name: current.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, err
	}
	if current.Spec.ProjectRef != projectScope(&project) {
		return nil, fmt.Errorf("planner Project identity changed")
	}
	raw, err := ReadGitManifest(ctx, p.Repository, e.Input, nil)
	if err != nil {
		return nil, err
	}
	input, err := DecodePlannerInput(raw)
	if err != nil {
		return nil, err
	}
	var selection *plannerSelection
	var out dispatch.EnvelopeOut
	if input.Round == nil {
		out, err = ReadPlannerOutput(ctx, p.Repository, current, *e.Output)
		if err != nil {
			return nil, err
		}
	} else {
		winner, record, err := p.selectProducer(ctx, current, input)
		if err != nil {
			return nil, err
		}
		e, input, out = &winner.Execution, winner.Input, *winner.Output
		store.selected, selection = e, record
	}
	if err := checkPublicationInput(current, input, e); err != nil {
		return nil, err
	}
	check := func(ctx context.Context) error { return p.check(ctx, current, &project, input) }
	artifacts := PlannerArtifactWriter{selection: selection, Repository: p.Repository, Project: &project, Stage: current, Revision: e.TargetRevision, ExecutionID: e.ID, BaseCommit: input.BaseCommit, Policy: input.Policy, AuthorName: p.AuthorName, AuthorEmail: p.AuthorEmail, CheckCurrent: check, Validate: func(proposal *PlannerProposal) error {
		return p.Validate(ctx, current.DeepCopy(), project.DeepCopy(), proposal)
	}}
	binding, err := artifacts.Persist(ctx, out)
	if err != nil {
		return nil, err
	}
	store.Validate = func(ctx context.Context, observed *tidev1.Stage, proposed *tidev1.StagePlanBinding) error {
		if observed.ResourceVersion != current.ResourceVersion || !reflect.DeepEqual(proposed, binding) {
			return fmt.Errorf("planner publication changed during validation")
		}
		return check(ctx)
	}
	return store.Publish(ctx, current, binding)
}

// plannerSelection is committed in the same tree as the plan and manifest.
// The last execution remains the last voter. The plan names its actual author.
type plannerSelection struct {
	Version           int                       `json:"version"`
	ID                string                    `json:"id"`
	Strategy          string                    `json:"strategy"`
	Revision          int64                     `json:"revision"`
	WinnerExecutionID string                    `json:"winnerExecutionID"`
	Settlements       []tidev1.StageArtifactRef `json:"settlements"`
	Approved          []int32                   `json:"approved"`
}

func (p PlannerPlanPublication) selectProducer(ctx context.Context, scope *tidev1.Stage, input *PlannerInput) (*PlannerRoundReceipt, *plannerSelection, error) {
	step := input.Round
	if p.Rank == nil || step.Config.Panel != nil || input.Repair != nil || step.Slot.Role != "verifier" ||
		step.Slot.Candidate != step.Config.Candidates {
		return nil, nil, fmt.Errorf("stage planning round requires a selected producer")
	}
	history, err := ReadSettledPlannerRound(ctx, p.Repository, scope)
	if err != nil {
		return nil, nil, err
	}
	n := int(step.Config.Candidates)
	if len(history) != 2*n || history[len(history)-1].Input.Round.ID != step.ID {
		return nil, nil, fmt.Errorf("incomplete Stage planning round")
	}
	record := &plannerSelection{Version: 1, ID: step.ID, Strategy: step.Config.Strategy, Revision: input.TargetRevision,
		Settlements: make([]tidev1.StageArtifactRef, len(history))}
	votes := make([]dispatch.GateDecision, n)
	for i := range history {
		record.Settlements[i] = history[i].Settlement
		if i >= n {
			votes[i-n] = *history[i].Output.Verdict
		}
	}
	config := step.Config
	record.Approved, err = p.Rank(&config, votes)
	if err != nil {
		return nil, nil, err
	}
	if len(record.Approved) == 0 {
		return nil, nil, fmt.Errorf("no Stage proposal was approved")
	}
	// Never allow a ranking callback to add a failed candidate, drop an
	// approved one, or count the same approval twice.
	approved := make(map[int32]bool)
	for i, vote := range history[n:] {
		if vote.Output.Verdict.Verdict == dispatch.VerdictApproved {
			approved[int32(i+1)] = true
		}
	}
	for _, candidate := range record.Approved {
		if !approved[candidate] {
			return nil, nil, fmt.Errorf("unexpected Stage proposal in ranking")
		}
		delete(approved, candidate)
	}
	if len(approved) != 0 {
		return nil, nil, fmt.Errorf("incomplete Stage proposal ranking")
	}
	winner := &history[record.Approved[0]-1]
	record.WinnerExecutionID = winner.Execution.ID
	return winner, record, nil
}

func checkPublicationInput(scope *tidev1.Stage, input *PlannerInput, e *tidev1.StagePlannerExecution) error {
	if err := validatePlannerExecution(scope, e); err != nil {
		return err
	}
	identity, err := NewPlannerExecution(scope, e.Input, e.TargetRevision, e.Attempt, e.RequestedAt)
	if err != nil {
		return err
	}
	if identity.ID != e.ID || e.Input.Path != plannerInputPath {
		return fmt.Errorf("planner input execution binding changed")
	}
	if input.Stage != (tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}) || input.Namespace != scope.Namespace || input.TargetRevision != e.TargetRevision || e.Input.SourceUID != string(scope.UID) {
		return fmt.Errorf("planner publication input identity changed")
	}
	actual := plannerScopeInput(scope)
	// A recovered publication may already have installed this producer's plan.
	// The deterministic artifact comparison below must prove its exact content.
	if actual.PriorPlan != nil && actual.PriorPlan.Revision == e.TargetRevision && actual.PriorPlan.Artifact.ExecutionID == e.ID {
		actual.PriorPlan = input.Scope.PriorPlan
	}
	if !reflect.DeepEqual(actual, input.Scope) {
		return fmt.Errorf("planner publication scope differs from retained input")
	}
	return nil
}

func (p PlannerPlanPublication) check(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, input *PlannerInput) error {
	var fresh tidev1.Stage
	if err := p.Reader.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
		return err
	}
	if fresh.UID != scope.UID || fresh.ResourceVersion != scope.ResourceVersion || !fresh.DeletionTimestamp.IsZero() {
		return fmt.Errorf("stage changed during planner publication")
	}
	var owner tidev1.Project
	if err := p.Reader.Get(ctx, client.ObjectKeyFromObject(project), &owner); err != nil {
		return err
	}
	if owner.UID != project.UID || owner.ResourceVersion != project.ResourceVersion || !owner.DeletionTimestamp.IsZero() || !reflect.DeepEqual(owner.Spec.StageLimits, input.Limits) {
		return fmt.Errorf("project changed during planner publication")
	}
	return p.Check(ctx, fresh.DeepCopy(), owner.DeepCopy(), input)
}
