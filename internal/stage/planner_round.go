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
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// PlannerRoundStep is part of the immutable input. Prior names earlier
// execution settlements in slot order. IDs alone never authorize publication.
type PlannerRoundStep struct {
	Merge  []PlannerReview             `json:"merge,omitempty"`
	Review *PlannerReview              `json:"review,omitempty"`
	ID     string                      `json:"id"`
	Config dispatch.StagePlanningRound `json:"config"`
	Slot   dispatch.StagePlanningSlot  `json:"slot"`
	Prior  []string                    `json:"prior,omitempty"`
}

// PlannerReview pins the exact candidate transport for one independent seat.
// Only this proposal is sent to the seat, never another seat's verdict.
type PlannerReview struct {
	Output   tidev1.StageArtifactRef `json:"output"`
	Proposal string                  `json:"proposal"`
}

// NewPlannerRoundStep binds the revision and the operator's entire panel
// before generating the first proposal. Per-seat runtime choices remain
// independently bound by the execution's complete planner input digest.
func NewPlannerRoundStep(
	input *PlannerInput, config dispatch.StagePlanningRound, prior []string,
) (*PlannerRoundStep, error) {
	if input == nil || input.Version != 2 || input.Policy.Policy == nil {
		return nil, fmt.Errorf("planning round requires current scoped input")
	}
	p := input.Policy.Policy.Planning
	if p == nil || p.Enabled == nil || !*p.Enabled || p.Strategy == nil || *p.Strategy != config.Strategy ||
		p.Candidates != nil && *p.Candidates != config.Candidates {
		return nil, fmt.Errorf("planning round differs from Stage policy")
	}
	slot, err := config.Slot(int64(len(prior)))
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(prior))
	for _, id := range prior {
		suffix, ok := strings.CutPrefix(id, "tide-stage-plan-")
		if !ok || !validRootCommit(suffix) || seen[id] {
			return nil, fmt.Errorf("invalid or repeated planning execution")
		}
		seen[id] = true
	}
	if config.Panel != nil {
		panel := *config.Panel
		panel.Seats = slices.Clone(panel.Seats)
		config.Panel = &panel
	}
	common := *input
	common.Round = nil
	common.Provider = dispatch.ProviderSpec{}
	common.Image = ""
	common.Caps = dispatch.Caps{}
	id, err := contentDigest(struct {
		Input  PlannerInput                `json:"input"`
		Config dispatch.StagePlanningRound `json:"config"`
	}{common, config})
	if err != nil {
		return nil, err
	}
	return &PlannerRoundStep{ID: id, Config: config, Slot: slot, Prior: slices.Clone(prior)}, nil
}

func (input *PlannerInput) validateRound() error {
	step := input.Round
	if step == nil {
		return nil
	}
	want, err := NewPlannerRoundStep(input, step.Config, step.Prior)
	if err != nil {
		return err
	}
	if step.Review != nil && step.Slot.Role != "verifier" || step.Merge != nil && step.Slot.Role != dispatch.StagePlanningReducer {
		return fmt.Errorf("unexpected planning material for slot")
	}
	if step.ID != want.ID || step.Slot != want.Slot {
		return fmt.Errorf("planning round identity or slot changed")
	}
	return nil
}

// PlannerRoundReceipt carries the verified material from a single archive read.
type PlannerRoundReceipt struct {
	Settlement tidev1.StageArtifactRef
	Execution  tidev1.StagePlannerExecution
	Input      *PlannerInput
	Output     *dispatch.EnvelopeOut
}

// ReadSettledPlannerRound authenticates the current slot and the full prefix
// it names. The final verifier has no successor in generate-and-filter, so it
// must meet the same checks as every receipt used to create a later intent.
func ReadSettledPlannerRound(
	ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage,
) ([]PlannerRoundReceipt, error) {
	if scope == nil || scope.Status.PlannerExecution == nil {
		return nil, fmt.Errorf("missing planning execution")
	}
	var current PlannerRoundReceipt
	e := scope.Status.PlannerExecution
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	ref, _, err := readPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, e.ID, &current)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(current.Execution, *e) || current.Input.Scope.ParentRef != scope.Spec.ParentRef ||
		current.Input.Scope.ParentAdmission != scope.Spec.ParentAdmission {
		return nil, fmt.Errorf("planning round differs from current settlement or ownership")
	}
	current.Settlement = *ref
	return readRoundPrefix(ctx, repo, current.Input, &current, nil)
}

// ReadPlannerRoundHistory verifies every previous slot against its original
// settlement, including after Job expiry. No partial list can authorize a vote.
func ReadPlannerRoundHistory(
	ctx context.Context, repo *gogit.Repository, input *PlannerInput,
) ([]PlannerRoundReceipt, error) {
	return readRoundPrefix(ctx, repo, input, nil, nil)
}

func readRoundPrefix(
	ctx context.Context, repo *gogit.Repository, input *PlannerInput, current *PlannerRoundReceipt, verified []PlannerRoundReceipt,
) ([]PlannerRoundReceipt, error) {
	if input == nil || input.Round == nil {
		return nil, fmt.Errorf("missing Stage planning round")
	}
	if err := input.validateRound(); err != nil {
		return nil, err
	}
	prior := input.Round.Prior
	size := len(prior)
	if current != nil {
		size++
	}
	history := make([]PlannerRoundReceipt, size)
	jobs := make(map[string]bool, size)
	for i := range history {
		slot := &history[i]
		if i == len(prior) {
			*slot = *current
		} else if i < len(verified) {
			// Reuse only an earlier slot from this same immutable replay.
			// Check the complete order, charge association and vote again.
			*slot = verified[i]
			if slot.Execution.ID != prior[i] {
				return nil, fmt.Errorf("planning slot %d changed during replay", i)
			}
		} else {
			ref, _, err := readPlannerSettlement(ctx, repo, input.Namespace, input.Scope.ProjectRef, input.Stage, prior[i], slot)
			if err != nil {
				return nil, err
			}
			slot.Settlement = *ref
		}
		step := slot.Input.Round
		if step == nil || step.ID != input.Round.ID || !slices.Equal(step.Prior, prior[:i]) {
			return nil, fmt.Errorf("planning slot %d does not extend this round", i)
		}
		e := slot.Execution
		if e.State != plannerCompleted || slot.Output == nil || e.JobUID == "" || jobs[e.JobUID] {
			return nil, fmt.Errorf("planning slot %d requires a distinct successful Job", i)
		}
		if i > 0 && int64(e.Attempt) != int64(history[i-1].Execution.Attempt)+1 {
			return nil, fmt.Errorf("planning slot %d skipped a receipt", i)
		}
		if err := slot.validateResult(history[:i]); err != nil {
			return nil, fmt.Errorf("planning slot %d: %w", i, err)
		}
		jobs[e.JobUID] = true
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if review := input.Round.Review; current == nil && review != nil {
		expected, err := input.Round.reviewFor(history)
		if err != nil {
			return nil, err
		}
		if *review != *expected {
			return nil, fmt.Errorf("planner review differs from original candidate")
		}
	}
	if current == nil && input.Round.Merge != nil {
		if err := input.Round.checkMerge(history); err != nil {
			return nil, err
		}
	}
	return history, nil
}

// Settlement must retain and charge malformed output too. Only a result
// matching the assigned role may advance the round.
func (slot *PlannerRoundReceipt) validateResult(prior []PlannerRoundReceipt) error {
	step, out := slot.Input.Round, slot.Output
	if out.LoopRunID != slot.Input.Stage.UID || hasNonPlanningResult(out) {
		return fmt.Errorf("unexpected planning output")
	}
	switch step.Slot.Role {
	case dispatch.StagePlanningReducer:
		if err := step.checkMerge(prior); err != nil {
			return err
		}
		fallthrough
	case "planner":
		if step.Review != nil || len(out.StageProposal) == 0 || out.Verdict != nil {
			return fmt.Errorf("expected only a Stage proposal")
		}
	case "verifier":
		expected, err := step.reviewFor(prior)
		if err != nil || step.Review == nil || *step.Review != *expected {
			return fmt.Errorf("review does not bind the assigned proposal")
		}
		if len(out.StageProposal) != 0 || out.Verdict == nil {
			return fmt.Errorf("expected only a Stage proposal verdict")
		}
		switch out.Verdict.Verdict {
		case dispatch.VerdictApproved, dispatch.VerdictRepairable, dispatch.VerdictBlocked:
		default:
			return fmt.Errorf("invalid Stage proposal verdict")
		}
	default:
		return fmt.Errorf("unexpected planning role")
	}
	return nil
}

func (step *PlannerRoundStep) reviewFor(history []PlannerRoundReceipt) (*PlannerReview, error) {
	if step.Slot.Role != "verifier" || step.Slot.Candidate < 1 || int(step.Slot.Candidate) > len(history) {
		return nil, fmt.Errorf("invalid planner review slot")
	}
	candidate := history[step.Slot.Candidate-1]
	if candidate.Execution.Output == nil || candidate.Output == nil || len(candidate.Output.StageProposal) == 0 ||
		candidate.Output.Verdict != nil || candidate.Output.AttemptID != candidate.Execution.ID {
		return nil, fmt.Errorf("planner review requires one retained proposal")
	}
	return &PlannerReview{Output: *candidate.Execution.Output, Proposal: string(candidate.Output.StageProposal)}, nil
}

// BindPlannerReview resolves the seat's candidate from original settlements.
func (input *PlannerInput) BindPlannerReview(ctx context.Context, repo *gogit.Repository) error {
	history, err := ReadPlannerRoundHistory(ctx, repo, input)
	if err != nil {
		return err
	}
	review, err := input.Round.reviewFor(history)
	if err != nil {
		return err
	}
	input.Round.Review = review
	return nil
}

func (input *PlannerInput) checkRoundPredecessor(ctx context.Context, repo *gogit.Repository, current *tidev1.Stage, attempt int32) error {
	if input.Round == nil {
		return nil
	}
	history, err := ReadPlannerRoundHistory(ctx, repo, input)
	if err != nil {
		return err
	}
	if input.Round.Slot.Role == "verifier" && input.Round.Review == nil {
		return fmt.Errorf("planner verification requires an authenticated proposal")
	}
	if input.Round.Slot.Role == dispatch.StagePlanningReducer && len(input.Round.Merge) == 0 {
		return fmt.Errorf("planner merge requires authenticated proposals")
	}
	if len(history) == 0 {
		return nil
	}
	last := history[len(history)-1].Execution
	if int64(attempt) != int64(last.Attempt)+1 {
		return fmt.Errorf("planner execution does not follow settlement prefix")
	}
	e := current.Status.PlannerExecution
	if e == nil || e.Attempt != attempt && !reflect.DeepEqual(*e, last) {
		return fmt.Errorf("planner predecessor changed")
	}
	return nil
}

// ErrNoApprovedProposal stops a round before dispatching a merge or admitting work.
var ErrNoApprovedProposal = errors.New("no Stage proposal was approved")

// mergeFor includes only floor-clearing candidates, winner first. Each seat
// was already checked against its candidate by readRoundPrefix.
func (step *PlannerRoundStep) mergeFor(history []PlannerRoundReceipt) ([]PlannerReview, error) {
	if step.Slot.Role != dispatch.StagePlanningReducer || step.Config.Panel == nil || len(history) != len(step.Prior) {
		return nil, fmt.Errorf("incomplete tournament")
	}
	n := int(step.Config.Candidates)
	if n < 2 || n > len(history) {
		return nil, fmt.Errorf("missing tournament candidates")
	}
	votes := make([]dispatch.GateDecision, len(history)-n)
	for i, receipt := range history[n:] {
		if receipt.Output == nil || receipt.Output.Verdict == nil {
			return nil, fmt.Errorf("missing tournament verdict")
		}
		votes[i] = *receipt.Output.Verdict
	}
	approved, err := dispatch.RankStageProposals(&step.Config, votes)
	if err != nil {
		return nil, err
	}
	if len(approved) == 0 {
		return nil, ErrNoApprovedProposal
	}
	merge := make([]PlannerReview, len(approved))
	for i, ordinal := range approved {
		candidate := history[ordinal-1]
		if candidate.Execution.Output == nil || candidate.Output == nil || len(candidate.Output.StageProposal) == 0 {
			return nil, fmt.Errorf("missing tournament proposal")
		}
		merge[i] = PlannerReview{Output: *candidate.Execution.Output, Proposal: string(candidate.Output.StageProposal)}
	}
	return merge, nil
}

func (step *PlannerRoundStep) checkMerge(history []PlannerRoundReceipt) error {
	want, err := step.mergeFor(history)
	if err != nil {
		return err
	}
	if !slices.Equal(want, step.Merge) {
		return fmt.Errorf("merge input differs from ranked tournament settlements")
	}
	return nil
}

// BindPlannerMerge derives the merger's input from authenticated settlements.
func (input *PlannerInput) BindPlannerMerge(ctx context.Context, repo *gogit.Repository) error {
	history, err := ReadPlannerRoundHistory(ctx, repo, input)
	if err != nil {
		return err
	}
	input.Round.Merge, err = input.Round.mergeFor(history)
	return err
}
