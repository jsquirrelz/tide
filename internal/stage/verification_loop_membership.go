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
	"math"
	"reflect"
	"regexp"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var verificationLoopID = regexp.MustCompile(`^tide-stage-outcome-[a-f0-9]{40}$`)

const verificationLoopOutcome = "outcome"
const verificationLoopTaskCheck = "task-check"

func validVerificationLoopID(id string) bool { return verificationLoopID.MatchString(id) }

func validateVerificationLoopEvent(e *VerificationLoopEvent) error {
	if err := validateVerificationLoopMemberIdentity(e); err != nil {
		return err
	}
	if err := validateVerificationLoopMemberRole(e); err != nil {
		return err
	}
	m := &e.Member
	if e.Sequence == 1 {
		if e.Previous != nil || m.Role != verificationLoopOutcome || m.ID != e.LoopID || m.Attempt != 1 || m.RepairOf != "" || m.PlannerID != "" {
			return fmt.Errorf("verification loop must start with its independent first evaluation")
		}
	} else if e.Previous == nil || e.Previous.Path != verificationLoopPath || e.Previous.SourceUID != e.Stage.UID || e.Previous.ExecutionID != e.LoopID || !validVerificationLoopID(m.RepairOf) {
		return fmt.Errorf("verification loop member lacks immutable predecessor or failed evaluation")
	} else if err := validatePlannerEvidenceRef(*e.Previous); err != nil {
		return err
	}
	return nil
}

func validateVerificationLoopMemberIdentity(e *VerificationLoopEvent) error {
	m := &e.Member
	if m.PlannerID != "" && !boundedText(m.PlannerID, 253) || m.ExecutorID != "" && !boundedText(m.ExecutorID, 253) {
		return fmt.Errorf("verification loop repair association exceeds bounds")
	}
	if e.Version != 1 || !boundedText(e.Namespace, 63) || !validPlannerSettlementProject(e.Project) || e.Stage.Kind != kindStage || !validBoundScope(e.Stage) || !validVerificationLoopID(e.LoopID) || e.Sequence < 1 || e.Sequence > 4096 || !validBoundScope(m.Owner) || !boundedText(m.ID, 253) || m.Attempt < 1 || m.Attempt > 1000 || m.RequestedAt.IsZero() || !m.RequestedAt.Time.Equal(m.RequestedAt.UTC().Truncate(time.Second)) || m.Input.SourceUID != m.Owner.UID || m.Input.ExecutionID != "" {
		return fmt.Errorf("incomplete verification loop member identity")
	}
	return validatePlannerEvidenceRef(m.Input)
}

func validateVerificationLoopMemberRole(e *VerificationLoopEvent) error {
	m := &e.Member
	switch m.Role {
	case verificationLoopOutcome, "planner":
		if m.Owner != e.Stage || m.ExecutorID != "" {
			return fmt.Errorf("verification loop Stage role owner changed")
		}
	case "executor", verificationLoopTaskCheck:
		if m.Owner.Kind != kindTask || m.PlannerID == "" {
			return fmt.Errorf("repair Task member lacks its planner association")
		}
		if m.Role == "executor" && m.ExecutorID != "" || m.Role == verificationLoopTaskCheck && m.ExecutorID == "" {
			return fmt.Errorf("verification loop executor association differs from its role")
		}
	default:
		return fmt.Errorf("unknown verification loop role")
	}
	return nil
}

type verificationLoopMemberInput struct {
	namespace string
	project   tidev1.ScopeRef
	ancestry  []TaskInputAncestor
	outcome   *OutcomeCheckInput
	planner   *PlannerInput
	task      *TaskInput
	check     *TaskCheckInput
}

func readVerificationLoopMemberInput(ctx context.Context, repo *gogit.Repository, event *VerificationLoopEvent) (*verificationLoopMemberInput, error) {
	m := event.Member
	info := &verificationLoopMemberInput{}
	var id string
	switch m.Role {
	case verificationLoopOutcome:
		input, err := ReadOutcomeCheckInputArtifact(ctx, repo, m.Owner, m.Input)
		if err != nil {
			return nil, err
		}
		scope := outcomeSubjectStage(input.Subject)
		e, err := NewOutcomeExecution(scope, m.Input, input.Subject.Admission.Key, m.Attempt, m.RequestedAt)
		if err != nil {
			return nil, err
		}
		id = e.ID
		info.outcome, info.namespace, info.project, info.ancestry = input, input.Subject.Namespace, input.Subject.Scope.ProjectRef, input.Subject.Ancestry
	case "planner":
		input, err := ReadPlannerInputArtifact(ctx, repo, m.Owner, m.Input)
		if err != nil {
			return nil, err
		}
		e, err := NewPlannerExecution(plannerInputStage(input), m.Input, input.TargetRevision, m.Attempt, m.RequestedAt)
		if err != nil {
			return nil, err
		}
		id = e.ID
		info.planner, info.namespace, info.project, info.ancestry = input, input.Namespace, input.Scope.ProjectRef, input.Ancestry
	case "executor":
		input, err := readVerificationLoopTaskInput(ctx, repo, m.Owner, m.Input)
		if err != nil {
			return nil, err
		}
		e, err := NewTaskExecution(verificationLoopTask(input), m.Input, m.Attempt, m.RequestedAt)
		if err != nil {
			return nil, err
		}
		id = e.ID
		info.task, info.namespace, info.project, info.ancestry = input, input.Namespace, *input.Spec.ProjectRef, input.Ancestry
	case verificationLoopTaskCheck:
		input, err := ReadTaskCheckInputArtifact(ctx, repo, m.Owner, m.Input)
		if err != nil {
			return nil, err
		}
		subject, err := readVerificationLoopTaskInput(ctx, repo, m.Owner, input.Executor.Input)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(subject, input.Subject) {
			return nil, fmt.Errorf("verification loop check subject differs from native executor input")
		}
		task := verificationLoopTask(input.Subject)
		task.Status.StageExecution = input.Executor.DeepCopy()
		e, err := NewTaskCheckExecution(task, m.Input, m.Attempt, m.RequestedAt)
		if err != nil {
			return nil, err
		}
		id = e.ID
		if m.ExecutorID != input.Executor.ID {
			return nil, fmt.Errorf("repair check lost its exact executor association")
		}
		info.check, info.task, info.namespace, info.project, info.ancestry = input, input.Subject, input.Subject.Namespace, *input.Subject.Spec.ProjectRef, input.Subject.Ancestry
	default:
		return nil, fmt.Errorf("unknown verification loop role")
	}
	if id != m.ID || info.namespace != event.Namespace || info.project != event.Project || len(info.ancestry) == 0 {
		return nil, fmt.Errorf("verification loop member differs from retained original input")
	}
	return info, nil
}

func verificationLoopTask(input *TaskInput) *tidev1.Task {
	return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: input.Namespace, Name: input.Task.Name, UID: types.UID(input.Task.UID)}, Spec: *input.Spec.DeepCopy()}
}

// Only one sequential replay of a bounded native observation may share
// these immutable proofs. Appending after any authority callback starts fresh.
type verificationLoopReplay struct {
	initial   *verificationLoopMemberInput
	rejected  *OutcomeCheckInput
	output    tidev1.StageArtifactRef
	completed time.Time
	slots     []PlannerRoundReceipt
}

func validateVerificationLoopNext(ctx context.Context, repo *gogit.Repository, loop *VerificationLoop, event *VerificationLoopEvent) error {
	var replay verificationLoopReplay
	return replay.validateNext(ctx, repo, loop, event)
}

func (r *verificationLoopReplay) validateNext(ctx context.Context, repo *gogit.Repository, loop *VerificationLoop, event *VerificationLoopEvent) error {
	if err := validateVerificationLoopEvent(event); err != nil {
		return err
	}
	if event.Sequence != len(loop.events)+1 {
		return fmt.Errorf("verification loop cannot skip a sequence")
	}
	info, err := readVerificationLoopMemberInput(ctx, repo, event)
	if err != nil {
		return err
	}
	if len(loop.events) == 0 {
		r.initial = info
		return nil
	}
	first := &loop.events[0]
	if event.Namespace != first.Namespace || event.Project != first.Project || event.Stage != first.Stage || event.LoopID != first.LoopID || event.Previous == nil || *event.Previous != loop.artifacts[len(loop.artifacts)-1] {
		return fmt.Errorf("verification loop original identity or predecessor changed")
	}
	for _, old := range loop.events {
		if old.Member.ID == event.Member.ID {
			return fmt.Errorf("verification loop member is already recorded")
		}
	}
	if r.initial == nil {
		r.initial, err = readVerificationLoopMemberInput(ctx, repo, first)
		if err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(info.ancestry, r.initial.ancestry) || event.Member.RequestedAt.Before(&first.Member.RequestedAt) {
		return fmt.Errorf("verification loop original ancestry or start time changed")
	}
	failure, err := r.repairFindings(ctx, repo, loop, event)
	if err != nil {
		return err
	}
	if event.Member.Role == "planner" {
		return r.validatePlanner(ctx, repo, loop, event, info.planner, failure)
	}
	return validateVerificationLoopPlannedMember(ctx, repo, loop, event, info, failure)
}

func (l *VerificationLoop) member(id string) (*VerificationLoopEvent, error) {
	for i := range l.events {
		if l.events[i].Member.ID == id {
			return &l.events[i], nil
		}
	}
	return nil, fmt.Errorf("execution is not a member of this verification loop")
}

func (r *verificationLoopReplay) repairFindings(ctx context.Context, repo *gogit.Repository, loop *VerificationLoop, event *VerificationLoopEvent) (*VerificationLoopEvent, error) {
	initial := r.initial.outcome
	m := &event.Member
	failure, err := loop.member(m.RepairOf)
	if err != nil {
		return nil, err
	}
	if failure.Member.Role != verificationLoopOutcome {
		return nil, fmt.Errorf("repair requires a member evaluator")
	}
	repairs := map[string]bool{m.RepairOf: true}
	for _, old := range loop.events {
		if old.Member.RepairOf != "" {
			repairs[old.Member.RepairOf] = true
		}
		if old.Member.Role == verificationLoopOutcome && old.Sequence > failure.Sequence {
			return nil, fmt.Errorf("repair member targets a superseded evaluation")
		}
	}
	maxRepairs := int32(0)
	if policy := initial.Subject.Policy.Policy.Verification; policy != nil && policy.MaxRepairAttempts != nil {
		maxRepairs = *policy.MaxRepairAttempts
	}
	if len(repairs) > int(maxRepairs) {
		return nil, fmt.Errorf("verification loop exceeds additional repair limit")
	}

	if r.rejected == nil || r.output.ExecutionID != m.RepairOf {
		if err := r.readRejection(ctx, repo, event, failure); err != nil {
			return nil, err
		}
	}
	if m.RequestedAt.Time.Before(r.completed) {
		return nil, fmt.Errorf("repair requires acknowledged repairable findings before new work")
	}
	return failure, nil
}

func (r *verificationLoopReplay) readRejection(ctx context.Context, repo *gogit.Repository, event, failure *VerificationLoopEvent) error {
	_, receipt, err := ReadOutcomeSettlement(ctx, repo, event.Namespace, event.Project, event.Stage, event.Member.RepairOf)
	if err != nil {
		return err
	}
	if err := matchVerificationLoopCharge(failure.Member, &receipt.Execution.StagePlannerExecution); err != nil {
		return err
	}
	failedInput, err := ReadOutcomeCheckInputArtifact(ctx, repo, event.Stage, receipt.Execution.Input)
	if err != nil {
		return err
	}
	scope := outcomeSubjectStage(failedInput.Subject)
	scope.Status.VerificationExecution = receipt.Execution.DeepCopy()
	if receipt.Execution.Output == nil {
		return fmt.Errorf("repair requires retained independent findings")
	}
	out, err := ReadOutcomeOutput(ctx, repo, scope, *receipt.Execution.Output)
	if err != nil {
		return err
	}
	if out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictRepairable || out.StageOutcomeCheck == nil {
		return fmt.Errorf("repair requires acknowledged repairable findings before new work")
	}

	r.rejected, r.output, r.completed = failedInput, *receipt.Execution.Output, out.CompletedAt
	r.slots = nil
	return nil
}

func (r *verificationLoopReplay) validatePlanner(ctx context.Context, repo *gogit.Repository, loop *VerificationLoop, event *VerificationLoopEvent, planner *PlannerInput, failure *VerificationLoopEvent) error {
	m := &event.Member
	failedInput, initial := r.rejected, r.initial.outcome
	if repair := planner.Repair; repair != nil {
		if repair.LoopID != event.LoopID || repair.Outcome != r.output || planner.BaseCommit != failedInput.Subject.BaseCommit {
			return fmt.Errorf("repair planner findings differ from the original outcome")
		}
	}
	if m.PlannerID != "" || planner.TargetRevision != failedInput.Subject.Admission.Key.Revision+1 || !reflect.DeepEqual(planner.Scope.PriorPlan, failedInput.Subject.Scope.PriorPlan) || planner.Scope.Goal != initial.Subject.Scope.Goal {
		return fmt.Errorf("repair planner lost its original failed revision or goal")
	}
	prior := loop.events[failure.Sequence:]
	if planner.Round == nil {
		if len(prior) != 0 || planner.Policy.UsesPlanningRound() {
			return fmt.Errorf("repair planner cannot restart a paid round")
		}
		return nil
	}
	if planner.Repair == nil || !reflect.DeepEqual(planner.Policy, failedInput.Subject.Policy) || !reflect.DeepEqual(planner.Scope, failedInput.Subject.Scope) || len(prior) != len(planner.Round.Prior) {
		return fmt.Errorf("repair round does not cover exactly the original evaluation and paid slots")
	}
	history, err := readRoundPrefix(ctx, repo, planner, nil, r.slots)
	if err != nil {
		return err
	}
	for i, old := range prior {
		if old.Member.Role != "planner" || old.Member.RepairOf != m.RepairOf || old.Member.ID != planner.Round.Prior[i] {
			return fmt.Errorf("repair round names another loop member")
		}
		if err := matchVerificationLoopCharge(old.Member, &history[i].Execution); err != nil {
			return err
		}
	}
	r.slots = history
	if n := len(history); n > 0 {
		prev := history[n-1].Execution
		if prev.FinishedAt == nil || m.RequestedAt.Before(prev.FinishedAt) || m.Attempt != prev.Attempt+1 {
			return fmt.Errorf("repair slot does not follow its settled predecessor")
		}
	}
	return nil
}

func (l *VerificationLoop) lastRepairPlanner(failed string) string {
	for i := len(l.events) - 1; i >= 0; i-- {
		m := l.events[i].Member
		if m.Role == "planner" && m.RepairOf == failed {
			return m.ID
		}
	}
	return ""
}

func validateVerificationLoopPlannedMember(ctx context.Context, repo *gogit.Repository, loop *VerificationLoop, event *VerificationLoopEvent, info *verificationLoopMemberInput, failure *VerificationLoopEvent) error {
	m := &event.Member
	planner, err := loop.member(m.PlannerID)
	if err != nil {
		return err
	}
	if planner.Member.Role != "planner" || planner.Member.RepairOf != m.RepairOf || loop.lastRepairPlanner(m.RepairOf) != m.PlannerID {
		return fmt.Errorf("repair member lacks its exact loop planner")
	}
	_, planned, err := ReadPlannerSettlement(ctx, repo, event.Namespace, event.Project, event.Stage, m.PlannerID)
	if err != nil {
		return err
	}
	if err := matchVerificationLoopCharge(planner.Member, &planned.Execution); err != nil {
		return err
	}
	if planned.Execution.State != plannerCompleted || planned.Execution.Output == nil || planned.Execution.FinishedAt == nil || m.RequestedAt.Before(planned.Execution.FinishedAt) {
		return fmt.Errorf("repair member waits for acknowledged successful planning")
	}
	var plan *tidev1.StagePlanBinding
	if info.task != nil {
		plan = info.task.ParentPlan
	}
	if info.outcome != nil {
		plan = info.outcome.Subject.Scope.PriorPlan
	}
	if err := verifyVerificationLoopPlannerPlan(ctx, repo, planned, plan); err != nil {
		return err
	}
	if info.task != nil && (info.task.Spec.StageRef.UID != event.Stage.UID || info.task.Spec.StageRef.Name != event.Stage.Name) {
		return fmt.Errorf("repair Task belongs to another Stage")
	}
	if info.task != nil {
		if err := verifyVerificationLoopTaskProposal(ctx, repo, info.task); err != nil {
			return err
		}
	}
	if m.Role == verificationLoopTaskCheck {
		executor, err := loop.member(m.ExecutorID)
		if err != nil {
			return err
		}
		if executor.Member.Role != "executor" || executor.Member.Owner != m.Owner || executor.Member.PlannerID != m.PlannerID || executor.Member.RepairOf != m.RepairOf {
			return fmt.Errorf("repair check executor is not its exact loop member")
		}
		if _, err := verificationLoopMemberCharge(ctx, repo, executor); err != nil {
			return err
		}
	}
	if m.Role == verificationLoopOutcome {
		if m.Attempt != failure.Member.Attempt+1 {
			return fmt.Errorf("repair evaluation counter is not sequential")
		}
		for i := range loop.events {
			if _, err := verificationLoopMemberCharge(ctx, repo, &loop.events[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func matchVerificationLoopCharge(member VerificationLoopMember, e *tidev1.StagePlannerExecution) error {
	if e == nil || e.ID != member.ID || e.OwnerUID != member.Owner.UID || e.Input != member.Input || e.Attempt != member.Attempt || !e.RequestedAt.Equal(&member.RequestedAt) || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents < 0 {
		return fmt.Errorf("verification loop charge differs from its original execution intent")
	}
	return nil
}

func verificationLoopMemberCharge(ctx context.Context, repo *gogit.Repository, event *VerificationLoopEvent) (*int64, error) {
	m := event.Member
	var e *tidev1.StagePlannerExecution
	switch m.Role {
	case verificationLoopOutcome:
		_, record, err := ReadOutcomeSettlement(ctx, repo, event.Namespace, event.Project, m.Owner, m.ID)
		if err != nil {
			return nil, err
		}
		e = record.Execution.StagePlannerExecution.DeepCopy()
	case "planner":
		_, record, err := ReadPlannerSettlement(ctx, repo, event.Namespace, event.Project, m.Owner, m.ID)
		if err != nil {
			return nil, err
		}
		e = record.Execution.DeepCopy()
	case "executor":
		_, record, err := ReadTaskSettlement(ctx, repo, event.Namespace, event.Project, m.Owner, m.ID)
		if err != nil {
			return nil, err
		}
		e = taskExecutionReceipt(&record.Execution)
		e.SettledCostCents = record.Execution.SettledCostCents
	case verificationLoopTaskCheck:
		_, record, err := ReadTaskCheckSettlement(ctx, repo, event.Namespace, event.Project, m.Owner, m.ID)
		if err != nil {
			return nil, err
		}
		e = taskCheckExecutionReceipt(&record.Execution)
		e.SettledCostCents = record.Execution.SettledCostCents
	default:
		return nil, fmt.Errorf("unknown verification loop charge role")
	}
	if err := matchVerificationLoopCharge(m, e); err != nil {
		return nil, err
	}
	return e.SettledCostCents, nil
}

// SettledCost projects exact acknowledged member archives once. It excludes
// nonmembers and live reservations; missing archives never imply zero coverage.
func (l *VerificationLoop) SettledCost(ctx context.Context, repo *gogit.Repository) (int64, error) {
	if l == nil || len(l.events) == 0 {
		return 0, ErrVerificationLoopMissing
	}
	var total int64
	for i := range l.events {
		cost, err := verificationLoopMemberCharge(ctx, repo, &l.events[i])
		if err != nil {
			return 0, err
		}
		if *cost > math.MaxInt64-total {
			return 0, fmt.Errorf("verification loop cost would overflow")
		}
		total += *cost
	}
	return total, l.Check(ctx, repo)
}

func verifyVerificationLoopSource(ctx context.Context, reader client.Reader, event *VerificationLoopEvent, newMember bool) (client.Object, error) {
	m := event.Member
	var e *tidev1.StagePlannerExecution
	var source client.Object
	key := client.ObjectKey{Namespace: event.Namespace, Name: m.Owner.Name}
	if m.Owner.Kind == kindStage {
		var scope tidev1.Stage
		if err := reader.Get(ctx, key, &scope); err != nil {
			return nil, err
		}
		if string(scope.UID) != m.Owner.UID || scope.Spec.ProjectRef != event.Project {
			return nil, fmt.Errorf("verification loop Stage source changed")
		}
		source = &scope
		if m.Role == verificationLoopOutcome && scope.Status.VerificationExecution != nil {
			e = &scope.Status.VerificationExecution.StagePlannerExecution
		}
		if m.Role == "planner" {
			e = scope.Status.PlannerExecution
		}
	} else {
		var task tidev1.Task
		if err := reader.Get(ctx, key, &task); err != nil {
			return nil, err
		}
		if string(task.UID) != m.Owner.UID || task.Spec.ProjectRef == nil || *task.Spec.ProjectRef != event.Project {
			return nil, fmt.Errorf("verification loop Task source changed")
		}
		source = &task
		if m.Role == "executor" {
			e = taskExecutionReceipt(task.Status.StageExecution)
		}
		if m.Role == verificationLoopTaskCheck {
			e = taskCheckExecutionReceipt(task.Status.StageCheckExecution)
		}
	}
	if e == nil || e.ID != m.ID || e.Input != m.Input || e.Attempt != m.Attempt || !e.RequestedAt.Equal(&m.RequestedAt) {
		return nil, fmt.Errorf("verification loop source differs from its original intent")
	}
	if newMember && (!source.GetDeletionTimestamp().IsZero() || e.State != plannerRequested || e.Reservation != nil || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil || e.FinishedAt != nil || e.Settled) {
		return nil, fmt.Errorf("new verification loop membership must precede financial or worker admission")
	}
	return source, nil
}

// MemberCharge reads one exact native archive for an explicit member. Missing
// charge evidence remains the role's missing-archive error, never numeric zero.
// Financial projections may separately prove original live reservation coverage.
func (l *VerificationLoop) MemberCharge(ctx context.Context, repo *gogit.Repository, id string) (int64, error) {
	if l == nil {
		return 0, ErrVerificationLoopMissing
	}
	member, err := l.member(id)
	if err != nil {
		return 0, err
	}
	cost, err := verificationLoopMemberCharge(ctx, repo, member)
	if err != nil {
		return 0, err
	}
	if err := l.Check(ctx, repo); err != nil {
		return 0, err
	}
	return *cost, nil
}

// MemberCaps retains the original worker limits for the exact recorded intent.
// Current policies and runtime defaults cannot extend a loop member's contract.
func (l *VerificationLoop) MemberCaps(ctx context.Context, repo *gogit.Repository, id string) (dispatch.Caps, error) {
	if l == nil {
		return dispatch.Caps{}, ErrVerificationLoopMissing
	}
	member, err := l.member(id)
	if err != nil {
		return dispatch.Caps{}, err
	}
	input, err := readVerificationLoopMemberInput(ctx, repo, member)
	if err != nil {
		return dispatch.Caps{}, err
	}
	var caps dispatch.Caps
	switch member.Member.Role {
	case verificationLoopOutcome:
		caps = input.outcome.Caps
	case "planner":
		caps = input.planner.Caps
	case "executor":
		caps = input.task.Caps
	case verificationLoopTaskCheck:
		caps = input.check.Caps
	}
	if err := l.Check(ctx, repo); err != nil {
		return dispatch.Caps{}, err
	}
	return caps, nil
}
