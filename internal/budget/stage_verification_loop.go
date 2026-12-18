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

package budget

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const verificationLoopOutcomeRole = "outcome"
const verificationLoopTaskCheckRole = "task-check"

// StageVerificationLoopAccounting derives a transient original-loop view using
// native charge archives and the existing Project reservation reader. Check owns
// the original Project Lease and current nonfinancial gates. This introduces no
// cost tally, reservation write or Job authority; Project caps, executor envelopes
// and the existing pending-usage recovery protocol remain independent obligations.
type StageVerificationLoopAccounting struct {
	Reader             client.Reader
	Repository         *gogit.Repository
	Store              *ReservationStore
	Check              func(context.Context, *tidev1.Project, *tidev1.Stage) error
	Now                func() time.Time
	WorkerGraceSeconds *int64
}

type StageVerificationLoopCoverage struct {
	SettledCents  int64
	ReservedCents int64
	BudgetCents   *int64
	Deadline      time.Time
	Remaining     time.Duration
	project       *tidev1.Project
	scope         *tidev1.Stage
	members       []stage.VerificationLoopMember
	sources       map[string][2]string
	amounts       map[string]int64
	lanes         map[string]bool
	charged       map[string]bool
	durable       map[string]bool
	candidate     map[string]int64
	deleting      map[string]bool
	workerSeconds map[string]int64
}

func (a StageVerificationLoopAccounting) Read(ctx context.Context, expected *tidev1.Stage, loopID string) (*StageVerificationLoopCoverage, error) {
	if a.Reader == nil || a.Repository == nil || a.Store == nil || !a.Store.RecoveryReady() || a.Check == nil || a.Now == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("verification loop accounting requires original authority and recovered sources")
	}
	view, err := a.read(ctx, expected, loopID)
	if err != nil {
		return nil, err
	}
	if err := a.Check(ctx, view.project.DeepCopy(), view.scope.DeepCopy()); err != nil {
		return nil, err
	}
	fresh, err := a.read(ctx, expected, loopID)
	if err != nil {
		return nil, err
	}
	// Clock advancement consumes the same deadline rather than invalidating an
	// otherwise identical source fence. Rewinding it is never permitted.
	if fresh.Remaining > view.Remaining {
		return nil, fmt.Errorf("verification loop clock moved backwards")
	}
	view.Remaining = fresh.Remaining
	if !reflect.DeepEqual(view, fresh) {
		return nil, fmt.Errorf("verification loop financial sources changed during authority check")
	}
	return view, nil
}

func (a StageVerificationLoopAccounting) read(ctx context.Context, expected *tidev1.Stage, loopID string) (*StageVerificationLoopCoverage, error) {
	return stage.ObserveNativeRead(ctx, a.Repository, func(observed *gogit.Repository) (*StageVerificationLoopCoverage, error) {
		a.Repository = observed
		return a.readObserved(ctx, expected, loopID)
	})
}

func (a StageVerificationLoopAccounting) readObserved(ctx context.Context, expected *tidev1.Stage, loopID string) (*StageVerificationLoopCoverage, error) {
	if !a.Store.RecoveryReady() {
		return nil, fmt.Errorf("verification loop accounting recovery changed during admission")
	}
	var scope tidev1.Stage
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return nil, err
	}
	if scope.UID != expected.UID || scope.ResourceVersion != expected.ResourceVersion || scope.Spec.ProjectRef != expected.Spec.ProjectRef {
		return nil, fmt.Errorf("verification loop owner changed")
	}
	var project tidev1.Project
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, err
	}
	if err := validateStageSettlementProject(&scope, &project); err != nil {
		return nil, err
	}
	if !slices.Contains(project.Finalizers, ProjectAccountingFinalizer) || !slices.Contains(scope.Finalizers, StageAccountingFinalizer) || project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents < 0 {
		return nil, fmt.Errorf("verification loop accounting requires protected original Project and cleared pending usage")
	}
	owner := tidev1.ScopeRef{Kind: stageSourceKind, Name: scope.Name, UID: string(scope.UID)}
	loop, err := stage.ReadVerificationLoop(ctx, a.Repository, scope.Namespace, scope.Spec.ProjectRef, owner, loopID)
	if err != nil {
		return nil, err
	}
	members := loop.Members()
	initial, err := stage.ReadOutcomeCheckInputArtifact(ctx, a.Repository, owner, members[0].Input)
	if err != nil {
		return nil, err
	}
	verification := initial.Subject.Policy.Policy.Verification
	if verification == nil || verification.MaxDuration == nil || verification.MaxDuration.Duration <= 0 {
		return nil, fmt.Errorf("verification loop lacks its original finite duration")
	}
	now := a.Now()
	started := members[0].RequestedAt.Time
	if now.Before(started) {
		return nil, fmt.Errorf("verification loop clock precedes original start")
	}
	deadline := started.Add(verification.MaxDuration.Duration)
	inventory, err := stage.ReadProjectInventory(ctx, a.Reader, &project)
	if err != nil {
		return nil, err
	}
	projected, obligations, err := projectReservationEvidence(ctx, a.Reader, a.Store, inventory.Project)
	if err != nil {
		return nil, err
	}
	view := &StageVerificationLoopCoverage{project: inventory.Project, scope: scope.DeepCopy(), members: members, sources: make(map[string][2]string), amounts: projected.m, lanes: projected.nonExecutor, charged: make(map[string]bool), durable: make(map[string]bool), candidate: make(map[string]int64), deleting: make(map[string]bool), Deadline: deadline, Remaining: max(time.Duration(0), deadline.Sub(now))}
	if verification.BudgetCents != nil {
		view.BudgetCents = new(*verification.BudgetCents)
	}
	for _, s := range inventory.Stages {
		view.sources[string(s.UID)] = [2]string{s.Name, s.ResourceVersion}
	}
	for _, t := range inventory.Tasks {
		view.sources[string(t.UID)] = [2]string{t.Name, t.ResourceVersion}
	}
	view.workerSeconds = make(map[string]int64)
	for _, member := range members {
		if err := a.readMember(ctx, loop, member, inventory, projected, obligations, view); err != nil {
			return nil, err
		}
	}
	if view.SettledCents > project.Status.Budget.CostSpentCents {
		return nil, fmt.Errorf("verification loop charge archives exceed original Project tally")
	}
	if view.ReservedCents > math.MaxInt64-view.SettledCents {
		return nil, fmt.Errorf("verification loop coverage would overflow")
	}
	if err := loop.Check(ctx, a.Repository); err != nil {
		return nil, err
	}
	if err := a.checkSources(ctx, inventory); err != nil {
		return nil, err
	}
	view.Remaining, err = a.remainingAfterRead(now, deadline)
	if err != nil {
		return nil, err
	}
	return view, nil
}

func (a StageVerificationLoopAccounting) remainingAfterRead(now, deadline time.Time) (time.Duration, error) {
	finished := a.Now()
	if finished.Before(now) {
		return 0, fmt.Errorf("verification loop clock moved backwards during source read")
	}
	if !a.Store.RecoveryReady() {
		return 0, fmt.Errorf("verification loop accounting recovery changed during admission")
	}
	return max(time.Duration(0), deadline.Sub(finished)), nil
}

// Lists and native reads are separate observations. Refetch each original API
// source after projection so its changed UID or version cannot escape the fence.
func (a StageVerificationLoopAccounting) checkSources(ctx context.Context, inventory *stage.ProjectInventory) error {
	check := func(expected, current client.Object) error {
		if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(expected), current); err != nil {
			return err
		}
		if current.GetUID() != expected.GetUID() || current.GetResourceVersion() != expected.GetResourceVersion() {
			return fmt.Errorf("verification loop financial API source changed during projection")
		}
		return nil
	}
	for i := range inventory.Stages {
		if err := check(&inventory.Stages[i], &tidev1.Stage{}); err != nil {
			return err
		}
	}
	for i := range inventory.Tasks {
		if err := check(&inventory.Tasks[i], &tidev1.Task{}); err != nil {
			return err
		}
	}
	return check(inventory.Project, &tidev1.Project{})
}

func (a StageVerificationLoopAccounting) readMember(ctx context.Context, loop *stage.VerificationLoop, member stage.VerificationLoopMember, inventory *stage.ProjectInventory, projected *ReservationStore, obligations map[string]Obligation, view *StageVerificationLoopCoverage) error {
	caps, err := loop.MemberCaps(ctx, a.Repository, member.ID)
	if err != nil {
		return err
	}
	if caps.WallClockSeconds < 1 || int64(caps.WallClockSeconds) > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("verification loop member has invalid finite worker duration")
	}
	view.workerSeconds[member.ID] = int64(caps.WallClockSeconds)
	cost, err := loop.MemberCharge(ctx, a.Repository, member.ID)
	if err == nil {
		if _, exists := obligations[member.ID]; exists {
			return fmt.Errorf("verification loop charged member still has an outstanding obligation")
		}
		if err := verifyVerificationLoopChargedSource(inventory, member, cost); err != nil {
			return err
		}
		if cost < 0 || cost > math.MaxInt64-view.SettledCents {
			return fmt.Errorf("verification loop settled cost would overflow")
		}
		view.SettledCents += cost
		view.charged[member.ID] = true
		return nil
	}
	if !missingVerificationLoopCharge(member.Role, err) {
		return err
	}
	receipt, deleting, err := readVerificationLoopLiveReceipt(ctx, a.Reader, member, view.scope, view.project)
	if err != nil {
		return err
	}
	if receipt.Settled {
		return fmt.Errorf("verification loop settled member lacks original charge archive")
	}
	known, err := verificationLoopRetainedUsage(ctx, a.Reader, a.Repository, member, view.scope.Namespace)
	if err != nil {
		return err
	}
	covered := max(projected.ReservedFor(member.ID), known)
	if receipt.Reservation != nil {
		view.durable[member.ID] = true
		covered = max(covered, receipt.Reservation.Cents)
	}
	if covered < 0 || covered > math.MaxInt64-view.ReservedCents {
		return fmt.Errorf("verification loop reservations would overflow")
	}
	if covered == 0 && (receipt.State != stageRequestedState || receipt.DispatchStartedAt != nil || receipt.JobUID != "" || receipt.Output != nil) {
		return fmt.Errorf("verification loop started member lacks conservative reservation coverage")
	}
	if covered > 0 {
		a.Store.mu.RLock()
		localScope, local := a.Store.projects[member.ID], a.Store.m[member.ID]
		a.Store.mu.RUnlock()
		if local > 0 && localScope != reservationProjectScope(view.project) {
			return fmt.Errorf("verification loop local reservation lacks original Project identity")
		}
	}
	view.ReservedCents += covered
	view.candidate[member.ID] = covered
	view.deleting[member.ID] = deleting
	return nil
}

func missingVerificationLoopCharge(role string, err error) bool {
	switch role {
	case verificationLoopOutcomeRole:
		return errors.Is(err, stage.ErrOutcomeSettlementMissing)
	case "planner":
		return errors.Is(err, stage.ErrPlannerSettlementMissing)
	case "executor":
		return errors.Is(err, stage.ErrTaskSettlementMissing)
	case verificationLoopTaskCheckRole:
		return errors.Is(err, stage.ErrTaskCheckSettlementMissing)
	}
	return false
}

func readVerificationLoopLiveReceipt(ctx context.Context, reader client.Reader, member stage.VerificationLoopMember, scope *tidev1.Stage, project *tidev1.Project) (*tidev1.StagePlannerExecution, bool, error) {
	var receipt *tidev1.StagePlannerExecution
	var source client.Object
	key := client.ObjectKey{Namespace: scope.Namespace, Name: member.Owner.Name}
	if member.Owner.Kind == stageSourceKind {
		var owner tidev1.Stage
		if err := reader.Get(ctx, key, &owner); err != nil {
			return nil, false, err
		}
		source = &owner
		lane := ""
		if member.Role == verificationLoopOutcomeRole {
			lane = "verifier"
		}
		receipt = stageLaneExecution(&owner, lane)
		if err := validateStageOutcomeAccounting(&owner, lane); err != nil {
			return nil, false, err
		}
		if !slices.Contains(owner.Finalizers, StageAccountingFinalizer) {
			return nil, false, fmt.Errorf("verification loop Stage lacks accounting protection")
		}
	} else {
		var task tidev1.Task
		if err := reader.Get(ctx, key, &task); err != nil {
			return nil, false, err
		}
		source = &task
		lane := "executor"
		if member.Role == verificationLoopTaskCheckRole {
			lane = "verifier"
			if err := validateStageTaskCheckExecutor(&task); err != nil {
				return nil, false, err
			}
		}
		e := stageTaskLaneExecution(&task, lane)
		if e == nil || task.Spec.StageRef == nil || e.Parent != *task.Spec.StageRef {
			return nil, false, fmt.Errorf("verification loop Task original membership changed")
		}
		if !slices.Contains(task.Finalizers, StageTaskAccountingFinalizer) {
			return nil, false, fmt.Errorf("verification loop Task lacks accounting protection")
		}
		receipt = verificationLoopTaskReceipt(e)
	}
	if err := validateStageSettlementProject(source, project); err != nil {
		return nil, false, err
	}
	if string(source.GetUID()) != member.Owner.UID || receipt == nil || receipt.ID != member.ID || receipt.OwnerUID != member.Owner.UID || receipt.Input != member.Input || receipt.Attempt != member.Attempt || !receipt.RequestedAt.Equal(&member.RequestedAt) {
		return nil, false, fmt.Errorf("verification loop live receipt differs from retained original intent")
	}
	return receipt, !source.GetDeletionTimestamp().IsZero(), nil
}

// CheckAdmission enforces only the original loop's additional constraints. The
// caller must compose Project strict caps, executor envelopes, current inputs,
// gates and Lease ownership through existing admission and Job protocols.
func (a StageVerificationLoopAccounting) CheckAdmission(ctx context.Context, expected *tidev1.Stage, loopID, candidateID string, estimate int64) error {
	if estimate < 1 || a.WorkerGraceSeconds == nil || *a.WorkerGraceSeconds < 0 || *a.WorkerGraceSeconds > 24*60*60 {
		return fmt.Errorf("verification loop admission requires a positive candidate estimate")
	}
	view, err := a.Read(ctx, expected, loopID)
	if err != nil {
		return err
	}
	if view.charged[candidateID] {
		return fmt.Errorf("verification loop candidate is already charged")
	}
	covered, exists := view.candidate[candidateID]
	if !exists || view.deleting[candidateID] {
		return fmt.Errorf("verification loop candidate lacks active original membership")
	}
	seconds := view.workerSeconds[candidateID]
	if seconds > math.MaxInt64/int64(time.Second)-*a.WorkerGraceSeconds || time.Duration(seconds+*a.WorkerGraceSeconds)*time.Second > view.Remaining {
		return stage.Park("VerificationLoopExhausted", errors.New("verification loop remaining duration cannot contain original worker and Job grace"))
	}
	if view.Remaining <= 0 {
		return stage.Park("VerificationLoopExhausted", errors.New("verification loop original duration is exhausted"))
	}
	additional := int64(0)
	if !view.durable[candidateID] {
		additional = max(int64(0), estimate-covered)
	}
	total := view.SettledCents + view.ReservedCents
	if additional > math.MaxInt64-total {
		return fmt.Errorf("verification loop candidate coverage would overflow")
	}
	if view.BudgetCents != nil && total+additional > *view.BudgetCents {
		err := errors.New("verification loop original budget is exhausted")
		// Settled charges only grow; live reservations can still be released.
		if view.SettledCents+additional > *view.BudgetCents {
			return stage.Park("VerificationLoopExhausted", err)
		}
		return stage.Wait("VerificationLoopReserved", 30*time.Second, err)
	}
	return nil
}

// A current matching source must acknowledge the same original archive. A
// replaced/deleted source cannot erase historical native charges; outstanding
// original Jobs are checked separately by Project accounting evidence.
func verifyVerificationLoopChargedSource(inventory *stage.ProjectInventory, member stage.VerificationLoopMember, cost int64) error {
	var receipt *tidev1.StagePlannerExecution
	for n := range inventory.Stages {
		scope := &inventory.Stages[n]
		if string(scope.UID) != member.Owner.UID {
			continue
		}
		lane := ""
		if member.Role == verificationLoopOutcomeRole {
			lane = "verifier"
		}
		receipt = stageLaneExecution(scope, lane)
	}
	for n := range inventory.Tasks {
		task := &inventory.Tasks[n]
		if string(task.UID) != member.Owner.UID {
			continue
		}
		lane := "executor"
		if member.Role == verificationLoopTaskCheckRole {
			lane = "verifier"
		}
		if e := stageTaskLaneExecution(task, lane); e != nil {
			receipt = verificationLoopTaskReceipt(e)
		}
	}
	if receipt == nil || receipt.ID != member.ID {
		return nil
	}
	terminal := receipt.State == stageCompletedState || receipt.State == stageFailedState || receipt.State == stageUnknownState
	if !terminal || !receipt.Settled || receipt.SettledCostCents == nil || *receipt.SettledCostCents != cost || !verificationLoopReceiptMatches(member, receipt) {
		return fmt.Errorf("verification loop charge archive conflicts with current original acknowledgement")
	}
	return nil
}

func verificationLoopTaskReceipt(e *tidev1.StageTaskExecution) *tidev1.StagePlannerExecution {
	return &tidev1.StagePlannerExecution{ID: e.ID, OwnerUID: e.OwnerUID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt, Reservation: e.Reservation, DispatchStartedAt: e.DispatchStartedAt, State: e.State, JobUID: e.JobUID, Output: e.Output, FinishedAt: e.FinishedAt, Settled: e.Settled, SettledCostCents: e.SettledCostCents}
}
func verificationLoopReceiptMatches(m stage.VerificationLoopMember, e *tidev1.StagePlannerExecution) bool {
	return e != nil && e.ID == m.ID && e.OwnerUID == m.Owner.UID && e.Input == m.Input && e.Attempt == m.Attempt && e.RequestedAt.Equal(&m.RequestedAt)
}
