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
	"path/filepath"
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// RepairPlannerEvent binds the next planner to the last independent verdict.
// The input names every paid slot preceding this one. A retry must recover
// that exact prefix, even after repair Tasks have started.
func (l *VerificationLoop) RepairPlannerEvent(scope *tidev1.Stage, input *PlannerInput) (*VerificationLoopEvent, error) {
	if l == nil || len(l.events) == 0 || input == nil || scope == nil || scope.Status.PlannerExecution == nil || scope.Status.VerificationExecution == nil {
		return nil, fmt.Errorf("repair requires the original loop and both role receipts")
	}
	e, p := scope.Status.VerificationExecution, scope.Status.PlannerExecution
	first := l.events[0]
	if scope.Namespace != first.Namespace || scope.Spec.ProjectRef != first.Project || string(scope.UID) != first.Stage.UID || scope.Name != first.Stage.Name || e.Output == nil || e.State != plannerCompleted || !e.Settled || e.FinishedAt == nil || p.RequestedAt.Before(e.FinishedAt) || p.TargetRevision-1 != e.TargetRevision {
		return nil, fmt.Errorf("repair planner does not follow this Stage evaluation")
	}
	member := VerificationLoopMember{Role: "planner", Owner: first.Stage, ID: p.ID, Input: p.Input, Attempt: p.Attempt, RequestedAt: p.RequestedAt, RepairOf: e.ID}
	last := len(l.events) - 1
	for last > 0 && (l.events[last].Member.Role == "executor" || l.events[last].Member.Role == verificationLoopTaskCheck) {
		if l.events[last].Member.PlannerID != p.ID || l.events[last].Member.RepairOf != e.ID {
			return nil, fmt.Errorf("repair work belongs to another planner")
		}
		last--
	}
	if l.events[last].Member.ID == p.ID {
		if !sameVerificationLoopMember(member, l.events[last].Member) {
			return nil, fmt.Errorf("repair planner differs from the retained attempt")
		}
		last--
	} else if last != len(l.events)-1 {
		return nil, fmt.Errorf("repair work precedes planner intent")
	}
	if err := l.checkRepairPrefix(last, input.Round, e); err != nil {
		return nil, err
	}
	ref := l.artifacts[last]
	event := &VerificationLoopEvent{Version: 1, Namespace: first.Namespace, Project: first.Project, Stage: first.Stage, LoopID: first.LoopID, Sequence: last + 2, Previous: &ref, Member: member}
	return event, validateVerificationLoopEvent(event)
}

// Walk back over the paid slots to authenticate the evaluation they repair.
// The new event still links to the immediate predecessor.
func (l *VerificationLoop) checkRepairPrefix(last int, round *PlannerRoundStep, e *tidev1.StageOutcomeExecution) error {
	if last < 0 || last >= len(l.artifacts) {
		return fmt.Errorf("repair planner lacks a retained predecessor")
	}
	if round != nil {
		for i := len(round.Prior) - 1; i >= 0; i-- {
			old := l.events[last].Member
			if last == 0 || old.Role != "planner" || old.RepairOf != e.ID || old.ID != round.Prior[i] {
				return fmt.Errorf("repair planner differs from its paid round prefix")
			}
			last--
		}
	}
	failed := l.events[last].Member
	if failed.Role != verificationLoopOutcome || failed.ID != e.ID || failed.Attempt != e.Attempt || failed.Input != e.Input || !failed.RequestedAt.Equal(&e.RequestedAt) {
		return fmt.Errorf("repair planner targets a superseded evaluation")
	}
	return nil
}

// OpenStageRepository opens only the named Project workspace.
func OpenStageRepository(workspaceRoot, uid string) (*gogit.Repository, error) {
	if !filepath.IsAbs(workspaceRoot) || uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, "/\\") {
		return nil, fmt.Errorf("stage workspace requires an absolute root and valid Project UID")
	}
	StageRepositoryOpensTotal.Inc()
	repo, err := gogit.PlainOpen(filepath.Join(workspaceRoot, uid, "workspace", "repo.git"))
	if err != nil {
		return nil, fmt.Errorf("open Stage workspace: %w", err)
	}
	repo.Storer = newNativeStorage(repo.Storer)
	return repo, nil
}

// CheckRepairPublication requires the original failed evaluation and the exact
// subsequent paid planner. A label or a replacement status alone cannot publish.
func CheckRepairPublication(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *PlannerInput) error {
	_, err := observeNativeRead(ctx, repo, func(observed *gogit.Repository) (struct{}, error) {
		return struct{}{}, checkRepairPublication(ctx, observed, scope, input)
	})
	return err
}
func checkRepairPublication(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *PlannerInput) error {
	e, p := scope.Status.VerificationExecution, scope.Status.PlannerExecution
	if e == nil || e.Output == nil || p == nil || p.State != plannerCompleted || input == nil || input.Repair == nil || input.Repair.Outcome != *e.Output || input.Scope.PriorPlan == nil || input.Scope.PriorPlan.Artifact.ExecutionID == "" || input.TargetRevision != e.TargetRevision+1 {
		return fmt.Errorf("repair publication requires the rejected authored plan and its settled successor")
	}
	if _, _, err := ReadOutcomeExecutionSettlement(ctx, repo, scope); err != nil {
		return err
	}
	if _, _, err := ReadPlannerExecutionSettlement(ctx, repo, scope); err != nil {
		return err
	}
	failed, err := ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(input.Scope, failed.Subject.Scope) || !reflect.DeepEqual(input.Policy, failed.Subject.Policy) {
		return fmt.Errorf("repair planner changed the original scope or policy")
	}
	if old := scope.Status.AdmittedRevision; old != nil && old.Key.Revision != p.TargetRevision && !reflect.DeepEqual(*old, failed.Subject.Admission) {
		return fmt.Errorf("repair would replace another admission")
	}
	loop, err := ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Stage, input.Repair.LoopID)
	if err != nil {
		return err
	}
	// The publisher supplies the winning author. Membership extends
	// through the last vote, which may belong to a different worker.
	terminal, err := ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(terminal.Repair, input.Repair) || (input.Round != nil && (terminal.Round == nil || terminal.Round.ID != input.Round.ID)) {
		return fmt.Errorf("repair producer differs from the retained round")
	}
	event, err := loop.RepairPlannerEvent(scope, terminal)
	if err != nil {
		return err
	}
	if event.Sequence > len(loop.events) {
		return fmt.Errorf("repair planner lacks retained membership")
	}
	return loop.Check(ctx, repo)
}

// ValidateRepairPlanUpdate is the admission-time proof for an already sealed
// child. A supplied plan remains parent material. The mutable plan must match
// the exact retained proposal, including its artifact tree and criteria.
func ValidateRepairPlanUpdate(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, plan *tidev1.StagePlanBinding) error {
	if scope == nil || plan == nil {
		return fmt.Errorf("repair requires a Stage and plan")
	}
	input, err := ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	if input.Round == nil {
		if err := ValidatePlannerPlan(scope, plan); err != nil {
			return err
		}
	}
	if scope.Spec.Plan == nil || !reflect.DeepEqual(input.Scope.PriorPlan, scope.Spec.Plan) || scope.Status.AdmittedRevision == nil || !reflect.DeepEqual(scope.Spec.Plan.Acceptance, plan.Acceptance) {
		return fmt.Errorf("repair must retain the admitted scope and acceptance criteria")
	}
	if err := CheckRepairPublication(ctx, repo, scope, input); err != nil {
		return err
	}
	_, archived, err := ReadPlannerExecutionSettlement(ctx, repo, scope)
	if err != nil {
		return err
	}
	return verifyVerificationLoopPlannerPlan(ctx, repo, archived, plan)
}

// ReadOutcomeLoop follows the retained plan's actual producer back to the
// original independent check. Status projections cannot reset the window.
func ReadOutcomeLoop(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *OutcomeCheckInput) (*VerificationLoop, error) {
	if scope == nil || scope.Status.VerificationExecution == nil || input == nil || input.Subject == nil {
		return nil, fmt.Errorf("independent outcome and input required")
	}
	e := scope.Status.VerificationExecution
	if e.Attempt == 1 {
		loop, err := ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Subject.Stage, e.ID)
		if err != nil {
			return nil, err
		}
		if err := loop.CheckInitialOutcome(scope); err != nil {
			return nil, err
		}
		return loop, nil
	}
	loop, event, err := repairOutcomeEvent(ctx, repo, scope, input)
	if err != nil {
		return nil, err
	}
	if len(loop.events) != event.Sequence {
		return nil, ErrVerificationLoopMissing
	}
	return loop, nil
}

// OutcomeLoopEvent recovers a lost append response without creating another
// evaluation or using a mutable status pointer to choose the original loop.
func OutcomeLoopEvent(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *OutcomeCheckInput) (*VerificationLoopEvent, error) {
	if scope.Status.VerificationExecution.Attempt == 1 {
		return NewVerificationLoopEvent(scope)
	}
	_, event, err := repairOutcomeEvent(ctx, repo, scope, input)
	return event, err
}

func repairOutcomeEvent(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *OutcomeCheckInput) (*VerificationLoop, *VerificationLoopEvent, error) {
	s, e := input.Subject, scope.Status.VerificationExecution
	plan := s.Scope.PriorPlan
	if plan == nil || plan.Artifact.ExecutionID == "" || e.Revision != s.Admission.Key || e.Attempt < 2 || e.Attempt > s.Policy.VerificationAttempts() {
		return nil, nil, fmt.Errorf("repair evaluation lacks the sealed revision or exceeds its iteration limit")
	}
	_, archive, err := ReadPlannerSettlement(ctx, repo, s.Namespace, s.Scope.ProjectRef, s.Stage, plan.Artifact.ExecutionID)
	if err != nil {
		return nil, nil, err
	}
	planner, err := ReadPlannerInputArtifact(ctx, repo, s.Stage, archive.Execution.Input)
	if err != nil {
		return nil, nil, err
	}
	if planner.Repair == nil || planner.TargetRevision != plan.Revision || !reflect.DeepEqual(s.Policy, planner.Policy) {
		return nil, nil, fmt.Errorf("repair evaluation lacks its original planner and policy")
	}
	loop, err := ReadVerificationLoop(ctx, repo, s.Namespace, s.Scope.ProjectRef, s.Stage, planner.Repair.LoopID)
	if err != nil {
		return nil, nil, err
	}
	// Bind downstream work to the last paid slot. The retained plan
	// check proves which author that round actually selected.
	plannerID := archive.Execution.ID
	if planner.Round != nil {
		plannerID = loop.lastRepairPlanner(planner.Repair.Outcome.ExecutionID)
		if plannerID == "" {
			return nil, nil, fmt.Errorf("repair round lacks its terminal planner")
		}
	}
	member := VerificationLoopMember{Role: verificationLoopOutcome, Owner: s.Stage, ID: e.ID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt, RepairOf: planner.Repair.Outcome.ExecutionID, PlannerID: plannerID}
	event, err := loop.successor(member)
	return loop, event, err
}

func (l *VerificationLoop) successor(member VerificationLoopMember) (*VerificationLoopEvent, error) {
	for i := range l.events {
		old := &l.events[i]
		if old.Member.ID == member.ID {
			if !sameVerificationLoopMember(old.Member, member) || member.Role == verificationLoopOutcome && i != len(l.events)-1 {
				return nil, fmt.Errorf("verification member changed or was superseded")
			}
			event := *old
			return &event, nil
		}
	}
	first := l.events[0]
	previous := l.artifacts[len(l.artifacts)-1]
	event := &VerificationLoopEvent{Version: 1, Namespace: first.Namespace, Project: first.Project, Stage: first.Stage, LoopID: first.LoopID, Sequence: len(l.events) + 1, Previous: &previous, Member: member}
	return event, validateVerificationLoopEvent(event)
}

// RepairTaskEvent identifies one concrete executor or checker for the sealed
// repair. The writer authenticates the Task proposal and absence of prior spend.
func RepairTaskEvent(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, task *tidev1.Task, check bool) (*VerificationLoopEvent, error) {
	p, e := scope.Status.PlannerExecution, scope.Status.VerificationExecution
	if p == nil || e == nil || task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(scope.UID) || task.Spec.StageRef.Revision != p.TargetRevision || p.TargetRevision != e.TargetRevision+1 || scope.Spec.Plan == nil || scope.Status.AdmittedRevision == nil || scope.Status.AdmittedRevision.Key.Revision != p.TargetRevision {
		return nil, fmt.Errorf("repair Task requires the current sealed planner revision")
	}
	planner, err := ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return nil, err
	}
	if planner.Round != nil {
		if err := ValidatePlanningRoundPlan(ctx, repo, scope, scope.Spec.Plan, planner.Policy); err != nil {
			return nil, err
		}
	} else if scope.Spec.Plan.Artifact.ExecutionID != p.ID {
		return nil, fmt.Errorf("repair Task planner changed")
	}
	if planner.Repair == nil || e.Output == nil || *e.Output != planner.Repair.Outcome {
		return nil, fmt.Errorf("repair Task lacks original independent findings")
	}
	loop, err := ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, planner.Stage, planner.Repair.LoopID)
	if err != nil {
		return nil, err
	}
	event, err := loop.RepairPlannerEvent(scope, planner)
	if err != nil {
		return nil, err
	}
	if event.Sequence > len(loop.events) {
		return nil, fmt.Errorf("repair Task lacks its retained planner")
	}
	receipt := taskExecutionReceipt(task.Status.StageExecution)
	role, executor := "executor", ""
	if check && task.Status.StageCheckExecution != nil {
		receipt = taskCheckExecutionReceipt(task.Status.StageCheckExecution)
		role, executor = verificationLoopTaskCheck, task.Status.StageCheckExecution.ExecutorID
	} else if check {
		return nil, fmt.Errorf("repair Task requires its independent check")
	}
	if receipt == nil {
		return nil, fmt.Errorf("repair Task requires a retained execution")
	}
	owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	return loop.successor(VerificationLoopMember{Role: role, Owner: owner, ID: receipt.ID, Input: receipt.Input, Attempt: receipt.Attempt, RequestedAt: receipt.RequestedAt, RepairOf: e.ID, PlannerID: p.ID, ExecutorID: executor})
}
