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
	"fmt"
	"strings"
	"unicode/utf8"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/util/validation"
)

// ProposalPrerequisite is an authored dependency before child UID resolution.
// Exactly one target form is permitted. A symbolic target uses its bound
// revision: its own plan for a Stage, its owning Stage plan for a Task.
type ProposalPrerequisite struct {
	ChildKey string                 `json:"childKey,omitempty"`
	Target   *tidev1alpha3.ScopeRef `json:"target,omitempty"`
	Revision int64                  `json:"revision,omitempty"`
	Evidence string                 `json:"evidence"`
}

// StageProposal contains authored inputs only; membership is derived at admission.
type StageProposal struct {
	Title                 string                          `json:"title"`
	Goal                  string                          `json:"goal"`
	ContextRefs           []tidev1alpha3.StageArtifactRef `json:"contextRefs,omitempty"`
	Policy                *tidev1alpha3.StagePolicy       `json:"policy,omitempty"`
	Plan                  *tidev1alpha3.StagePlanBinding  `json:"plan,omitempty"`
	Budget                *tidev1alpha3.BudgetEnvelope    `json:"budget,omitempty"`
	Concurrency           *tidev1alpha3.StageConcurrency  `json:"concurrency,omitempty"`
	PlanningPrerequisites []ProposalPrerequisite          `json:"planningPrerequisites,omitempty"`
	ExecutionDependencies []ProposalPrerequisite          `json:"executionDependencies,omitempty"`
}

// TaskProposal excludes server identity, cull state and legacy depth selectors.
// The task gate maps to TaskSpec.Gates.Task when materialized.
type TaskProposal struct {
	DraftSource           *DraftSource                   `json:"draftSource,omitempty"`
	PromptPath            string                         `json:"promptPath"`
	FilesTouched          []string                       `json:"filesTouched"`
	DeclaredOutputPaths   []string                       `json:"declaredOutputPaths"`
	Gate                  tidev1alpha3.GatePolicy        `json:"gate,omitempty"`
	Caps                  *tidev1alpha3.Caps             `json:"caps,omitempty"`
	Verification          tidev1alpha3.VerificationSpec  `json:"verification,omitempty"`
	Dev                   tidev1alpha3.TaskDev           `json:"dev,omitempty"`
	SharedContext         string                         `json:"sharedContext,omitempty"`
	Tidepool              *tidev1alpha3.TidepoolSpec     `json:"tidepool,omitempty"`
	DispatchOverride      *tidev1alpha3.DispatchOverride `json:"dispatchOverride,omitempty"`
	ExecutionDependencies []ProposalPrerequisite         `json:"executionDependencies,omitempty"`
}

// DecodeStageProposals requires semantic validation in addition to transport and
// basic shape checks. Successful decoding alone does not authorize materialization.
func DecodeStageProposals(raw []byte, semantic func(*StageProposal) error) (*ChildManifest[StageProposal], error) {
	return DecodeStageProposalsWithLimits(raw, nil, semantic)
}

// DecodeStageProposalsWithLimits applies Project transport, fanout and
// declaration limits in addition to authored-shape and semantic validation.
func DecodeStageProposalsWithLimits(raw []byte, overrides *tidev1alpha3.StageLimits, semantic func(*StageProposal) error) (*ChildManifest[StageProposal], error) {
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return nil, err
	}

	if semantic == nil {
		return nil, fmt.Errorf("stage semantic validator is required")
	}
	return DecodeChildManifestWithLimits(raw, childModeStages, overrides, func(proposal *StageProposal) error {
		if err := validateStageProposal(proposal, limits); err != nil {
			return err
		}
		return semantic(proposal)
	})
}

func validateStageProposal(proposal *StageProposal, limits EffectiveLimits) error {
	if len(proposal.PlanningPrerequisites) > limits.MaxDependencies || len(proposal.ExecutionDependencies) > limits.MaxDependencies {
		return fmt.Errorf("stage proposal exceeds configured dependency limit")
	}
	if !boundedText(proposal.Title, 160) || !boundedText(proposal.Goal, 16384) {
		return fmt.Errorf("invalid Stage title or goal")
	}
	if err := ValidatePolicy(proposal.Policy); err != nil {
		return err
	}
	if err := validateProposalConcurrency(proposal.Concurrency); err != nil {
		return err
	}
	if len(proposal.ContextRefs) > 32 {
		return fmt.Errorf("too many Stage context references")
	}
	if proposal.Budget != nil && proposal.Budget.AllocatedCents < 0 {
		return fmt.Errorf("negative Stage budget")
	}
	if err := validateProposalPrerequisites(proposal.PlanningPrerequisites, false); err != nil {
		return err
	}
	if err := validateProposalPrerequisites(proposal.ExecutionDependencies, true); err != nil {
		return err
	}
	return nil
}

// DecodeTaskProposals preserves existing Task contracts but rejects legacy scope
// selectors. API/schema, policy and capability checks belong to semantic.
func DecodeTaskProposals(raw []byte, semantic func(*TaskProposal) error) (*ChildManifest[TaskProposal], error) {
	return DecodeTaskProposalsWithLimits(raw, nil, semantic)
}

// DecodeTaskProposalsWithLimits applies Project transport, fanout and
// declaration limits in addition to authored-shape and semantic validation.
func DecodeTaskProposalsWithLimits(raw []byte, overrides *tidev1alpha3.StageLimits, semantic func(*TaskProposal) error) (*ChildManifest[TaskProposal], error) {
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return nil, err
	}

	if semantic == nil {
		return nil, fmt.Errorf("task semantic validator is required")
	}
	return DecodeChildManifestWithLimits(raw, childModeTasks, overrides, func(proposal *TaskProposal) error {
		if len(proposal.ExecutionDependencies) > limits.MaxDependencies {
			return fmt.Errorf("task proposal exceeds configured dependency limit")
		}
		if !validProposalPath(proposal.PromptPath) || len(proposal.FilesTouched) == 0 || len(proposal.DeclaredOutputPaths) == 0 {
			return fmt.Errorf("task prompt and file declarations are required")
		}
		for _, paths := range [][]string{proposal.FilesTouched, proposal.DeclaredOutputPaths} {
			for _, name := range paths {
				if !validProposalPath(name) {
					return fmt.Errorf("invalid Task file declaration")
				}
			}
		}
		if proposal.Gate != "" && proposal.Gate != "auto" && proposal.Gate != "approve" && proposal.Gate != "pause" {
			return fmt.Errorf("invalid Task gate")
		}
		if err := validateTaskProposalSettings(proposal); err != nil {
			return err
		}
		if proposal.Tidepool != nil && proposal.Tidepool.Rung != "" && proposal.Tidepool.Rung != "task" {
			return fmt.Errorf("legacy planner rung is not a Stage Task proposal")
		}
		if err := validateProposalPrerequisites(proposal.ExecutionDependencies, true); err != nil {
			return err
		}
		return semantic(proposal)
	})
}

func boundedText(value string, max int) bool {
	count := utf8.RuneCountInString(value)
	return utf8.ValidString(value) && count > 0 && count <= max
}

func validProposalPath(value string) bool {
	if !boundedText(value, 1024) || strings.ContainsRune(value, 0) {
		return false
	}
	for segment := range strings.SplitSeq(value, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func validateProposalPrerequisites(refs []ProposalPrerequisite, execution bool) error {
	if len(refs) > 32 {
		return fmt.Errorf("proposal dependency limit exceeded")
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if ref.Evidence != "plan" && ref.Evidence != evidenceAccepted || execution && ref.Evidence != evidenceAccepted {
			return fmt.Errorf("invalid proposal prerequisite evidence")
		}
		if ref.ChildKey != "" {
			if !boundedText(ref.ChildKey, 64) || ref.Target != nil || ref.Revision != 0 {
				return fmt.Errorf("invalid symbolic child prerequisite")
			}
		} else {
			target := ref.Target
			if target == nil || ref.Revision < 1 || !boundedText(target.UID, 128) || len(validation.IsDNS1123Subdomain(target.Name)) != 0 || target.Kind != kindStage && target.Kind != kindTask || ref.Evidence == "plan" && target.Kind != kindStage {
				return fmt.Errorf("invalid pinned prerequisite target")
			}
		}
		key, err := contentDigest(ref)
		if err != nil {
			return err
		}
		if seen[key] {
			return fmt.Errorf("duplicate proposal prerequisite")
		}
		seen[key] = true
	}
	return nil
}
