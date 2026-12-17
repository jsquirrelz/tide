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
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/util/validation"
)

// OutcomeCheckInput binds the independent subject and runtime before any
// reservation or authentication. Its digest identifies the complete snapshot.
type OutcomeCheckInput struct {
	Version  int                   `json:"version"`
	Subject  *OutcomeSubject       `json:"subject"`
	Provider dispatch.ProviderSpec `json:"provider"`
	Image    string                `json:"image"`
	Caps     dispatch.Caps         `json:"caps"`
}

func encodeOutcomeCheckInput(input *OutcomeCheckInput) ([]byte, error) {
	if err := validateOutcomeCheckInput(input); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(input)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("stage outcome input exceeds byte bound")
	}
	return raw, nil
}

// DecodeOutcomeCheckInput refuses ambiguous, partial or unbounded snapshots.
// Historical decoding supplies no current gate or Job authority.
func DecodeOutcomeCheckInput(raw []byte) (*OutcomeCheckInput, error) {
	if len(raw) > plannerInputMaxBytes || !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid Stage outcome input encoding or size")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[OutcomeCheckInput]())
	if err := manifestJSONErr; err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var input OutcomeCheckInput
	if err := decoder.Decode(&input); err != nil {
		return nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	if err := validateOutcomeCheckInput(&input); err != nil {
		return nil, err
	}
	return &input, nil
}

func validateOutcomeCheckInput(input *OutcomeCheckInput) error {
	if input == nil || input.Version != 1 {
		return fmt.Errorf("unsupported Stage outcome input version")
	}
	if err := validateOutcomeSubject(input.Subject); err != nil {
		return err
	}
	if _, _, err := OutcomeCheckContract(input.Subject); err != nil {
		return err
	}
	return validateTaskInputRuntime(&TaskInput{Namespace: input.Subject.Namespace, Provider: input.Provider, Image: input.Image, Caps: input.Caps})
}

func validateOutcomeSubject(subject *OutcomeSubject) error {
	if err := validateOutcomeSubjectIdentity(subject); err != nil {
		return err
	}
	allowed, err := validateOutcomeAncestry(subject)
	if err != nil {
		return err
	}
	if err := validateOutcomePlan(subject); err != nil {
		return err
	}
	if err := validateOutcomeChildren(subject, allowed); err != nil {
		return err
	}
	return validateOutcomeEvidence(subject, allowed)
}

func validateOutcomeSubjectIdentity(subject *OutcomeSubject) error {
	if subject == nil || subject.Version != 1 || len(validation.IsDNS1123Label(subject.Namespace)) != 0 || subject.Namespace == "" || subject.Stage.Kind != kindStage || !validBoundScope(subject.Stage) || subject.Scope.ProjectRef.Kind != kindProject || subject.Scope.ProjectRef.UID == "" || subject.Stage.UID == subject.Scope.ProjectRef.UID || subject.Scope.PriorPlan == nil || !validRootCommit(subject.BaseCommit) || subject.Children == nil || len(subject.Children) > 16 {
		return fmt.Errorf("incomplete Stage outcome subject")
	}
	if !boundedText(subject.Scope.Goal, 16384) || subject.Scope.ProjectRef.Name == "" || len(validation.IsDNS1123Subdomain(subject.Scope.ProjectRef.Name)) != 0 || !boundedText(subject.Scope.ProjectRef.UID, 128) || subject.Branch == "" || plumbing.NewBranchReferenceName(subject.Branch).Validate() != nil {
		return fmt.Errorf("stage outcome subject goal, Project or branch is invalid")
	}
	if len(subject.Scope.ContextRefs) > 32 || subject.Scope.PriorPlan.ChildMode != childModeTasks && subject.Scope.PriorPlan.ChildMode != childModeStages {
		return fmt.Errorf("stage outcome context or child mode is invalid")
	}
	return nil
}

func validateOutcomeAncestry(subject *OutcomeSubject) (map[string]bool, error) {
	parent := subject.Scope.ProjectRef
	allowed := map[string]bool{parent.UID: true}
	if len(subject.Ancestry) < 1 || len(subject.Ancestry) > 4 {
		return nil, fmt.Errorf("stage outcome original ancestry exceeds its bound")
	}
	for _, ancestor := range subject.Ancestry {
		if ancestor.Stage.Kind != kindStage || !validBoundScope(ancestor.Stage) || ancestor.Parent != parent || allowed[ancestor.Stage.UID] {
			return nil, fmt.Errorf("stage outcome original ancestry is incomplete or cyclic")
		}
		allowed[ancestor.Stage.UID] = true
		parent = ancestor.Stage
	}
	if parent != subject.Stage || subject.Ancestry[len(subject.Ancestry)-1].Parent != subject.Scope.ParentRef {
		return nil, fmt.Errorf("stage outcome ancestry does not end at its observed owner")
	}
	return allowed, nil
}

func validateOutcomePlan(subject *OutcomeSubject) error {
	plan := subject.Scope.PriorPlan
	supplied := plan.Artifact.SourceUID == subject.Scope.ProjectRef.UID
	if (supplied && plan.Revision > 1) != (subject.Replacement != nil) {
		return fmt.Errorf("stage outcome replacement does not match the supplied revision")
	}
	if ref := subject.Replacement; ref != nil {
		if ref.SourceUID != subject.Scope.ProjectRef.UID || ref.ExecutionID != "" || validatePlannerEvidenceRef(*ref) != nil {
			return fmt.Errorf("stage outcome replacement requires Project evidence")
		}
	}
	for _, ref := range []tidev1.StageArtifactRef{plan.Artifact, plan.ChildrenManifest} {
		if err := validatePlannerEvidenceRef(ref); err != nil {
			return err
		}
		if supplied && (ref.SourceUID != subject.Scope.ProjectRef.UID || ref.ExecutionID != "") || !supplied && ref.SourceUID != subject.Stage.UID {
			return fmt.Errorf("stage outcome plan evidence has a foreign owner")
		}
	}
	if plan.Revision < 1 || !validDigest(plan.Digest) || plan.Artifact.Commit != plan.ChildrenManifest.Commit {
		return fmt.Errorf("stage outcome plan evidence is incomplete")
	}
	record := &subject.Admission
	if record.Key != (tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}) || record.Artifact != plan.Artifact || record.Manifest != plan.ChildrenManifest || record.ManifestDigest != plan.ChildrenManifest.SHA256 || record.ChildMode != plan.ChildMode || record.AdmittedAt == nil || record.AdmittedAt.IsZero() || !validDigest(record.Seal) {
		return fmt.Errorf("stage outcome subject is not bound to its sealed revision")
	}
	if err := ValidatePolicy(subject.Policy.Policy); err != nil {
		return err
	}
	digest, err := PolicyDigest(subject.Policy)
	if err != nil || digest != record.EffectivePolicyDigest {
		return fmt.Errorf("stage outcome policy differs from admitted revision")
	}
	if err := validatePlannerAcceptance(plan.Acceptance, plan.NoWork); err != nil {
		return err
	}
	if (len(subject.Children) == 0) != (plan.NoWork != nil) {
		return fmt.Errorf("stage outcome empty work requires its explicit no-work contract")
	}
	return nil
}

func validateOutcomeChildren(subject *OutcomeSubject, allowed map[string]bool) error {
	plan := subject.Scope.PriorPlan
	seenKeys, seenUIDs := make(map[string]bool), make(map[string]bool)
	bindings := make([]ChildBinding, 0, len(subject.Children))
	for _, child := range subject.Children {
		if !validBoundScope(child.Binding.Scope) || child.Binding.Scope.UID == subject.Stage.UID || seenKeys[child.Binding.ChildKey] || seenUIDs[child.Binding.Scope.UID] || !boundedText(child.Binding.ChildKey, 64) || child.Binding.Revision < 1 || allowed[child.Binding.Scope.UID] || child.Acceptance.SourceUID != child.Binding.Scope.UID || child.Acceptance.Path != outcomeChildAcceptancePath(child.Binding.Scope.Kind) || child.Acceptance.ExecutionID == "" || !validRootCommit(child.IntegratedCommit) {
			return fmt.Errorf("stage outcome child acceptance identity is incomplete or duplicated")
		}
		if err := validatePlannerEvidenceRef(child.Acceptance); err != nil {
			return err
		}
		seenKeys[child.Binding.ChildKey], seenUIDs[child.Binding.Scope.UID] = true, true
		allowed[child.Binding.Scope.UID] = true
		if d := child.Tidepool; d != nil {
			if child.Binding.Scope.Kind != kindTask || d.Winner != child.Binding.Scope || d.Reducer.Kind != kindTask || len(d.Votes) < 2 || len(d.Votes) > 15 {
				return fmt.Errorf("invalid outcome Tidepool group")
			}
			found := false
			for _, vote := range d.Votes {
				if vote.Task == d.Winner && vote.ChildKey == child.Binding.ChildKey {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("missing outcome Tidepool winner")
			}
		}
		bindings = append(bindings, child.physicalBindings()...)
		if child.Binding.Scope.Kind == kindTask && (plan.ChildMode != childModeTasks || child.Binding.Revision != plan.Revision) || child.Binding.Scope.Kind == kindStage && plan.ChildMode != childModeStages {
			return fmt.Errorf("stage outcome child mode or revision changed")
		}
	}
	if _, _, err := indexChildBindings(bindings); err != nil {
		return err
	}
	return nil
}

// outcomeEvidenceRefs lists every artifact the outcome must read and returns
// the first acceptance reference produced outside the verified subject.
// Context is admitted input: the sealed plan digest binds it, including a
// reviewed import's prior-Project sources, and its bytes are verified like
// every other reference. Acceptance evidence must come from the subject.
func outcomeEvidenceRefs(subject *OutcomeSubject, allowed map[string]bool) ([]tidev1.StageArtifactRef, *tidev1.StageArtifactRef) {
	refs := append([]tidev1.StageArtifactRef{}, subject.Scope.ContextRefs...)
	inputs := len(refs)
	for _, criterion := range subject.Scope.PriorPlan.Acceptance {
		refs = append(refs, criterion.CheckRefs...)
	}
	if noWork := subject.Scope.PriorPlan.NoWork; noWork != nil {
		refs = append(refs, noWork.EvidenceRefs...)
	}
	for i := inputs; i < len(refs); i++ {
		if !allowed[refs[i].SourceUID] {
			return nil, &refs[i]
		}
	}
	return refs, nil
}

func validateOutcomeEvidence(subject *OutcomeSubject, allowed map[string]bool) error {
	refs, foreign := outcomeEvidenceRefs(subject, allowed)
	if foreign != nil {
		return fmt.Errorf("stage outcome evidence has a foreign source")
	}
	expected := make(map[tidev1.StageArtifactRef]bool)
	for _, ref := range refs {
		expected[ref] = true
	}
	seen := make(map[tidev1.StageArtifactRef]bool)
	total := 0
	for _, evidence := range subject.Evidence {
		if !expected[evidence.Artifact] || seen[evidence.Artifact] || evidence.Bytes == nil || plannerInputDigest(evidence.Bytes) != evidence.Artifact.SHA256 {
			return fmt.Errorf("stage outcome evidence bytes or complete inventory changed")
		}
		if err := validatePlannerEvidenceRef(evidence.Artifact); err != nil {
			return err
		}
		total += len(evidence.Bytes)
		if total > plannerInputMaxBytes/2 {
			return fmt.Errorf("stage outcome evidence exceeds aggregate byte bound")
		}
		seen[evidence.Artifact] = true
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("stage outcome evidence is incomplete")
	}
	return nil
}

// OutcomeCheckContract preserves independently executed commands and artifacts
// even when verification is disabled. Authored criteria remain separate model
// obligations; required process checks never disappear through policy defaults.
func OutcomeCheckContract(subject *OutcomeSubject) ([]string, []string, error) {
	if subject == nil || subject.Scope.PriorPlan == nil || subject.Policy.Policy == nil {
		return nil, nil, fmt.Errorf("stage outcome requires a resolved acceptance contract")
	}
	return TaskAcceptanceContract(&TaskInput{Policy: subject.Policy})
}

// Envelope renders an independent verifier and never a Stage planner. Its
// input digest binds all accepted children, authored evidence and runtime.
func (input *OutcomeCheckInput) Envelope(execution *tidev1.StageOutcomeExecution) (*dispatch.EnvelopeIn, error) {
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		return nil, err
	}
	input, err = copyEncodedInput(raw, validateOutcomeCheckInput)
	if err != nil {
		return nil, err
	}
	if execution == nil || execution.OwnerUID != input.Subject.Stage.UID || execution.Input.SourceUID != input.Subject.Stage.UID || execution.Input.SHA256 != plannerInputDigest(raw) || execution.Revision != input.Subject.Admission.Key || execution.TargetRevision != execution.Revision.Revision || execution.ID == "" {
		return nil, fmt.Errorf("stage outcome intent differs from retained input")
	}
	if err := validateOutcomeExecution(outcomeSubjectStage(input.Subject), execution); err != nil {
		return nil, err
	}
	commands, paths, err := OutcomeCheckContract(input.Subject)
	if err != nil {
		return nil, err
	}
	subject, err := canonicalJSON(input.Subject)
	if err != nil {
		return nil, err
	}
	context := &dispatch.StageOutcomeCheckContext{Version: 1, ID: execution.ID, InputDigest: execution.Input.SHA256, Subject: subject, IntegrationGate: input.Subject.Policy.Policy.Integration.GateCommand}
	return &dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn,
		TaskUID: input.Subject.Stage.UID, LoopRunID: input.Subject.Stage.UID, AttemptID: execution.ID, Role: "verifier", Level: "stage",
		Prompt: "Independently verify every authored Stage outcome criterion against the pinned integrated work and exact retained evidence", Provider: input.Provider, Caps: input.Caps,
		Verify: &dispatch.VerifyContext{GateCommand: commands[0], Commands: commands, RequiredArtifacts: paths}, StageOutcomeCheck: context}, nil
}
