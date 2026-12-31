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
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ErrStageAcceptancePending means an unchanged observed Stage has no outcome
// attempt yet. It is a held prerequisite, never evidence of acceptance.
var ErrStageAcceptancePending = errors.New("stage acceptance requires authoritative observed execution")

// StageAcceptance binds a sealed revision's independent result to original
// immutable charge and loop membership. Input retains the complete child batch,
// authored criteria, policy, approvals and ancestry. This is not a cost ledger.
type StageAcceptance struct {
	Version       int                          `json:"version"`
	Namespace     string                       `json:"namespace"`
	Project       tidev1.ScopeRef              `json:"project"`
	Stage         tidev1.ScopeRef              `json:"stage"`
	Execution     tidev1.StageOutcomeExecution `json:"execution"`
	Settlement    tidev1.StageArtifactRef      `json:"settlement"`
	LoopMember    tidev1.StageArtifactRef      `json:"loopMember"`
	CheckedCommit string                       `json:"checkedCommit"`
}

func validateStageAcceptance(ctx context.Context, repo *gogit.Repository, record *StageAcceptance) (*OutcomeCheckInput, error) {
	return observeNativeRead(ctx, repo, func(observed *gogit.Repository) (*OutcomeCheckInput, error) {
		ctx, _ := withAcceptanceReads(ctx)
		return validateObservedStageAcceptance(ctx, observed, record)
	})
}

// Only this synchronous historical proof shares reads. Publication callbacks
// and current API checks retain their separate authority boundaries.
func validateObservedStageAcceptance(ctx context.Context, repo *gogit.Repository, record *StageAcceptance) (*OutcomeCheckInput, error) {
	if record == nil || record.Version != 1 || !validOutcomeSettlementProject(record.Project) || !validBoundScope(record.Stage) || record.Stage.Kind != kindStage {
		return nil, fmt.Errorf("invalid Stage acceptance identity")
	}
	ref, settlement, err := ReadOutcomeSettlement(ctx, repo, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	if err != nil {
		return nil, err
	}
	if *ref != record.Settlement || !reflect.DeepEqual(settlement.Execution, record.Execution) {
		return nil, fmt.Errorf("stage acceptance differs from its immutable charge archive")
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, record.Stage, record.Execution.Input)
	if err != nil {
		return nil, err
	}
	scope := outcomeSubjectStage(input.Subject)
	scope.Status.VerificationExecution = record.Execution.DeepCopy()
	e := scope.Status.VerificationExecution
	if e.State != plannerCompleted || !e.Settled || e.Output == nil || e.JobUID == "" || e.DispatchStartedAt == nil || e.FinishedAt == nil {
		return nil, fmt.Errorf("stage acceptance requires completed independent work and acknowledged usage")
	}
	if err := validateOutcomeExecutionInputBinding(scope, input); err != nil {
		return nil, err
	}
	out, err := ReadOutcomeOutput(ctx, repo, scope, *e.Output)
	if err != nil {
		return nil, err
	}
	if out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Usage.CostUnknown || out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictApproved || out.StageOutcomeCheck == nil || out.StageOutcomeCheck.CheckedCommit != record.CheckedCommit {
		return nil, fmt.Errorf("stage acceptance lacks complete independent passing evidence")
	}
	if err := verifyRequiredChecks(ctx, repo, input.Subject.Scope.PriorPlan, requiredStageOwner, record.CheckedCommit); err != nil {
		return nil, err
	}
	if err := validateStageAcceptanceLoop(ctx, repo, scope, input, record, out.CompletedAt); err != nil {
		return nil, err
	}
	return input, nil
}

func validateStageAcceptanceLoop(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *OutcomeCheckInput, record *StageAcceptance, completedAt time.Time) error {
	loop, err := ReadOutcomeLoop(ctx, repo, scope, input)
	if err != nil {
		return err
	}
	if loop.artifacts[len(loop.artifacts)-1] != record.LoopMember {
		return fmt.Errorf("stage acceptance loop membership changed")
	}
	policy := input.Subject.Policy.Policy.Verification
	total := *record.Execution.SettledCostCents
	if record.Execution.Attempt > 1 {
		first, err := ReadOutcomeCheckInputArtifact(ctx, repo, record.Stage, loop.events[0].Member.Input)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(first.Subject.Policy, input.Subject.Policy) || !reflect.DeepEqual(first.Subject.Scope.PriorPlan.Acceptance, input.Subject.Scope.PriorPlan.Acceptance) {
			return fmt.Errorf("stage repair changed original policy or criteria")
		}
		total, err = loop.SettledCost(ctx, repo)
		if err != nil {
			return err
		}
	}
	if policy.MaxDuration == nil || policy.MaxDuration.Duration <= 0 || completedAt.After(loop.events[0].Member.RequestedAt.Add(policy.MaxDuration.Duration)) {
		return fmt.Errorf("stage acceptance outcome exceeded its original finite loop deadline")
	}
	if policy.BudgetCents != nil && total > *policy.BudgetCents {
		return fmt.Errorf("stage acceptance outcome exceeded its original loop budget")
	}
	return loop.Check(ctx, repo)
}

func verifyCurrentStageAcceptance(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage, record *StageAcceptance) error {
	_, err := observeNativeRead(ctx, repo, func(view *gogit.Repository) (struct{}, error) {
		return struct{}{}, verifyObservedStageAcceptance(nativeAcceptanceContext(ctx, view), reader, view, scope, record)
	})
	return err
}

func verifyObservedStageAcceptance(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage, record *StageAcceptance) error {
	if scope == nil || !reflect.DeepEqual(scope.Status.VerificationExecution, &record.Execution) {
		return fmt.Errorf("stage acceptance attempt changed")
	}
	input, err := validateStageAcceptance(ctx, repo, record)
	if err != nil {
		return err
	}
	actual, err := ReadOutcomeSubject(ctx, reader, repo, scope)
	if err != nil {
		return err
	}
	// Other accepted work may have advanced the shared branch. It must still
	// contain this exact checked checkpoint; never move the branch backwards.
	if err := requireCommitContains(ctx, repo, actual.BaseCommit, record.CheckedCommit); err != nil {
		return err
	}
	actual.BaseCommit = input.Subject.BaseCommit
	if !reflect.DeepEqual(actual, input.Subject) {
		return fmt.Errorf("stage acceptance revision, policy, ancestry or accepted children changed")
	}
	return nil
}

// VerifyAcceptedStage verifies current sealed membership, approvals, children,
// original outcome and integration. Mutation callers must hold the Project Lease.
func VerifyAcceptedStage(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Stage) (*tidev1.StageArtifactRef, *StageAcceptance, error) {
	if reader == nil || expected == nil || expected.ResourceVersion == "" {
		return nil, nil, fmt.Errorf("stage acceptance requires authoritative observed execution")
	}
	ctx, _ = withAcceptanceReads(ctx)
	ctx, err := acceptanceReadPath(ctx, currentAcceptancePathKey{}, string(expected.UID))
	if err != nil {
		return nil, nil, err
	}
	fence := func() error {
		var current tidev1.Stage
		if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
			return err
		}
		if err := FenceVersion("stage changed during acceptance observation", expected, &current, current.DeletionTimestamp.IsZero()); err != nil {
			return err
		}
		return nil
	}
	if err := fence(); err != nil {
		return nil, nil, err
	}
	if expected.Status.VerificationExecution == nil {
		return nil, nil, ErrStageAcceptancePending
	}
	// The receipt and current subject form one read-only proof. Revalidate
	// its native objects before the final API fence and before returning data.
	var ref *tidev1.StageArtifactRef
	record, err := observeNativeRead(ctx, repo, func(view *gogit.Repository) (*StageAcceptance, error) {
		receipt, record, err := ReadStageAcceptance(ctx, view, expected.Namespace, expected.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindStage, Name: expected.Name, UID: string(expected.UID)}, expected.Status.VerificationExecution.ID)
		if err != nil {
			return nil, err
		}
		ref = receipt
		return record, verifyObservedStageAcceptance(ctx, reader, view, expected, record)
	})
	if err != nil {
		return nil, nil, err
	}
	if err := fence(); err != nil {
		return nil, nil, err
	}
	return ref, record, nil
}
