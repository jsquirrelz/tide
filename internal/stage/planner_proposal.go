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
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const plannerProposalMaxBytes = 1024 * 1024
const plannerTextMaxBytes = 65536

type plannerProposalWire struct {
	Version          int                               `json:"version"`
	PlanningMarkdown string                            `json:"planningMarkdown"`
	Manifest         json.RawMessage                   `json:"manifest"`
	Acceptance       []tidev1.StageAcceptanceCriterion `json:"acceptance"`
	NoWork           *tidev1.StageNoWork               `json:"noWork,omitempty"`
	TaskPrompts      map[string]string                 `json:"taskPrompts,omitempty"`
}

// PlannerProposal is a complete in-memory authoring batch. Exactly one typed
// manifest is populated. It is not an admitted plan or a persisted schedule.
type PlannerProposal struct {
	PlanningMarkdown string
	Acceptance       []tidev1.StageAcceptanceCriterion
	NoWork           *tidev1.StageNoWork
	TaskPrompts      map[string]string
	Stages           *ChildManifest[StageProposal]
	Tasks            *ChildManifest[TaskProposal]
}

// DecodePlannerEnvelope accepts only the Stage terminal transport. The mandatory
// validate callback checks the whole batch's capabilities, references, policy,
// graph and evidence after structural validation, without creating any children.
// Job identity, execution provenance and current-input fences remain caller-owned.
func DecodePlannerEnvelope(out dispatch.EnvelopeOut, limits *tidev1.StageLimits, validate func(*PlannerProposal) error) (*PlannerProposal, error) {
	if out.APIVersion != dispatch.APIVersionV1Alpha1 || out.Kind != dispatch.KindTaskEnvelopeOut || out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Verdict != nil || hasNonPlanningResult(&out) {
		return nil, fmt.Errorf("stage proposal requires a successful unmixed Stage envelope")
	}
	return DecodePlannerProposal(out.StageProposal, limits, validate)
}

func hasNonPlanningResult(out *dispatch.EnvelopeOut) bool {
	return len(out.ChildCRDs) != 0 || out.ChildCount != 0 || out.PlanningArtifact != "" ||
		out.StageOutcomeCheck != nil || out.StageTaskCheck != nil || out.Reduce != nil
}

// DecodePlannerProposal preserves explicit false/zero/empty overrides and rejects
// unknown/case-folded fields, duplicate keys, invalid UTF-8 and partial batches.
// Project manifest limits apply to exact manifest bytes, independently of the
// one-MiB proposal and 64-KiB document/prompt product ceilings.
func DecodePlannerProposal(raw []byte, limits *tidev1.StageLimits, validate func(*PlannerProposal) error) (*PlannerProposal, error) {
	if validate == nil {
		return nil, fmt.Errorf("planner proposal requires whole-batch semantic validation")
	}
	if len(raw) > plannerProposalMaxBytes || !utf8.Valid(raw) {
		return nil, RefuseProposal(fmt.Errorf("invalid planner proposal encoding or byte size"))
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[plannerProposalWire]())
	if err := manifestJSONErr; err != nil {
		return nil, RefuseProposal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var wire plannerProposalWire
	if err := decoder.Decode(&wire); err != nil {
		return nil, RefuseProposal(err)
	}
	if err := manifestFieldsErr; err != nil {
		return nil, RefuseProposal(err)
	}
	if wire.Version != 1 || wire.PlanningMarkdown == "" || len(wire.PlanningMarkdown) > plannerTextMaxBytes {
		return nil, RefuseProposal(fmt.Errorf("invalid planner proposal version or document"))
	}
	if err := validatePlannerAcceptance(wire.Acceptance, wire.NoWork); err != nil {
		return nil, RefuseProposal(err)
	}
	result := &PlannerProposal{PlanningMarkdown: wire.PlanningMarkdown, Acceptance: wire.Acceptance, NoWork: wire.NoWork, TaskPrompts: wire.TaskPrompts}
	if err := result.decodeManifest(wire.Manifest, limits); err != nil {
		return nil, RefuseProposal(err)
	}
	// The validate callback also reads the cluster, so it marks its own refusals.
	if err := validate(result); err != nil {
		return nil, err
	}
	return result, nil
}

func (p *PlannerProposal) decodeManifest(raw []byte, limits *tidev1.StageLimits) error {
	var header struct {
		ChildMode string `json:"childMode"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return err
	}
	count := 0
	switch header.ChildMode {
	case childModeStages:
		// Child transport/shape validation is followed by the mandatory complete
		// semantic callback in DecodePlannerProposal, before anything is returned.
		manifest, err := DecodeStageProposalsWithLimits(raw, limits, func(*StageProposal) error { return nil })
		if err != nil {
			return err
		}
		p.Stages = manifest
		count = len(manifest.Children)
		if len(p.TaskPrompts) != 0 {
			return fmt.Errorf("stage children cannot carry Task prompts")
		}
	case childModeTasks:
		manifest, err := DecodeTaskProposalsWithLimits(raw, limits, func(p *TaskProposal) error {
			if p.DraftSource != nil {
				return fmt.Errorf("draft selection requires a reviewed rescope")
			}
			return nil
		})
		if err != nil {
			return err
		}
		p.Tasks = manifest
		count = len(manifest.Children)
		if err := validatePlannerPrompts(manifest, p.TaskPrompts); err != nil {
			return err
		}
	default:
		return fmt.Errorf("planner proposal requires a stages or tasks manifest")
	}
	if (count == 0) != (p.NoWork != nil) {
		return fmt.Errorf("empty manifest requires noWork evidence; nonempty work cannot claim noWork")
	}
	return nil
}

func validatePlannerPrompts(manifest *ChildManifest[TaskProposal], prompts map[string]string) error {
	if len(prompts) != len(manifest.Children) {
		return fmt.Errorf("task prompts must match the complete manifest")
	}
	seen := make(map[string]bool, len(prompts))
	for _, child := range manifest.Children {
		path := child.Spec.PromptPath
		text, exists := prompts[path]
		if !exists || seen[path] || !validProposalPath(path) || strings.Contains(path, "\\") || strings.ContainsFunc(path, func(r rune) bool { return r < 32 || r == 127 }) || text == "" || !utf8.ValidString(text) || len(text) > plannerTextMaxBytes {
			return fmt.Errorf("invalid, missing or duplicate Task prompt binding")
		}
		seen[path] = true
	}
	return nil
}

func validatePlannerAcceptance(criteria []tidev1.StageAcceptanceCriterion, noWork *tidev1.StageNoWork) error {
	if len(criteria) < 1 || len(criteria) > 32 {
		return fmt.Errorf("planner proposal requires 1–32 acceptance criteria")
	}
	seen := make(map[string]bool, len(criteria))
	for _, criterion := range criteria {
		if !boundedText(criterion.ID, 64) || seen[criterion.ID] || !boundedText(criterion.Description, 4096) || len(criterion.CheckRefs) > 16 {
			return fmt.Errorf("invalid or duplicate acceptance criterion")
		}
		seen[criterion.ID] = true
		for _, ref := range criterion.CheckRefs {
			if err := validatePlannerEvidenceRef(ref); err != nil {
				return err
			}
		}
	}
	if noWork != nil {
		if !boundedText(noWork.Reason, 4096) || len(noWork.EvidenceRefs) < 1 || len(noWork.EvidenceRefs) > 32 {
			return fmt.Errorf("noWork requires a reason and 1–32 evidence references")
		}
		for _, ref := range noWork.EvidenceRefs {
			if err := validatePlannerEvidenceRef(ref); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePlannerEvidenceRef(ref tidev1.StageArtifactRef) error {
	if !validProposalPath(ref.Path) || !validDigest(ref.SHA256) || !boundedText(ref.SourceUID, 128) || ref.ExecutionID != "" && !boundedText(ref.ExecutionID, 253) {
		return fmt.Errorf("invalid planner evidence reference")
	}
	// Transport accepts both full object formats. The repository read validates
	// the actual supported format and content hash before accepting the evidence.
	if len(ref.Commit) != 40 && len(ref.Commit) != 64 {
		return fmt.Errorf("planner evidence requires a full commit")
	}
	for _, c := range ref.Commit {
		if c < '0' || c > '9' {
			if c < 'a' || c > 'f' {
				return fmt.Errorf("invalid planner evidence commit")
			}
		}
	}
	return nil
}
