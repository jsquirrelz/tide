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
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// PlannerRoundStep is part of the immutable input. Prior names earlier
// execution settlements in slot order. IDs alone never authorize publication.
type PlannerRoundStep struct {
	ID     string                      `json:"id"`
	Config dispatch.StagePlanningRound `json:"config"`
	Slot   dispatch.StagePlanningSlot  `json:"slot"`
	Prior  []string                    `json:"prior,omitempty"`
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
	if step.ID != want.ID || step.Slot != want.Slot {
		return fmt.Errorf("planning round identity or slot changed")
	}
	return nil
}

// PlannerRoundReceipt carries the verified material from a single archive read.
type PlannerRoundReceipt struct {
	Execution tidev1.StagePlannerExecution
	Input     *PlannerInput
	Output    *dispatch.EnvelopeOut
}

// ReadPlannerRoundHistory verifies every previous slot against its original
// settlement, including after Job expiry. No partial list can authorize a vote.
func ReadPlannerRoundHistory(
	ctx context.Context, repo *gogit.Repository, input *PlannerInput,
) ([]PlannerRoundReceipt, error) {
	if input == nil || input.Round == nil {
		return nil, fmt.Errorf("missing Stage planning round")
	}
	if err := input.validateRound(); err != nil {
		return nil, err
	}
	prior := input.Round.Prior
	history := make([]PlannerRoundReceipt, len(prior))
	jobs := make(map[string]bool, len(prior))
	for i, id := range prior {
		slot := &history[i]
		if _, _, err := readPlannerSettlement(ctx, repo, input.Namespace, input.Scope.ProjectRef, input.Stage, id, slot); err != nil {
			return nil, err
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
		jobs[e.JobUID] = true
	}
	return history, ctx.Err()
}
