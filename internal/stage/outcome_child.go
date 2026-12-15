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
	"context"
	"fmt"
	"maps"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func outcomeChildAcceptancePath(kind string) string {
	switch kind {
	case kindTask:
		return taskAcceptancePath
	case kindStage:
		return stageAcceptancePath
	default:
		return ""
	}
}

func validateRetainedOutcomeManifest(subject *OutcomeSubject, raw []byte) error {
	if subject.Scope.PriorPlan.ChildMode == childModeStages {
		manifest, err := DecodeStageProposals(raw, func(*StageProposal) error { return nil })
		if err != nil {
			return err
		}
		return retainedOutcomeManifestSeal(subject, manifest)
	}
	manifest, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
	if err != nil {
		return err
	}
	return retainedOutcomeManifestSeal(subject, manifest)
}

func retainedOutcomeManifestSeal[T StageProposal | TaskProposal](subject *OutcomeSubject, manifest *ChildManifest[T]) error {
	digest, err := ManifestPlanDigest(outcomeSubjectStage(subject), manifest, subject.Policy)
	if err != nil {
		return err
	}
	if digest != subject.Admission.Key.PlanDigest {
		return fmt.Errorf("stage outcome retained manifest changed its behavioral digest")
	}
	bindings := make([]ChildBinding, 0, len(subject.Children))
	for _, child := range subject.Children {
		bindings = append(bindings, child.Binding)
	}
	seal, err := MaterializationSeal(subject.Scope.ProjectRef, subject.Stage, subject.Admission.Key, manifest, bindings)
	if err != nil {
		return err
	}
	if seal != subject.Admission.Seal {
		return fmt.Errorf("stage outcome retained complete child seal changed")
	}
	return nil
}

func validateRetainedOutcomeChild(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject, child OutcomeChild) error {
	plan := subject.Scope.PriorPlan
	if child.Binding.Scope.Kind == kindTask {
		ref, record, err := ReadTaskAcceptance(ctx, repo, subject.Namespace, subject.Scope.ProjectRef, child.Binding.Scope, child.Acceptance.ExecutionID)
		if err != nil {
			return err
		}
		_, reads := withAcceptanceReads(ctx)
		if err := reads.observeTask(*ref); err != nil {
			return err
		}
		parent := record.Execution.Parent
		if *ref != child.Acceptance || record.Integration.IntegratedCommit != child.IntegratedCommit || parent.Name != subject.Stage.Name || parent.UID != subject.Stage.UID || parent.Revision != plan.Revision || parent.PlanDigest != plan.Digest || parent.ChildKey != child.Binding.ChildKey {
			return fmt.Errorf("stage outcome retained child acceptance or membership changed")
		}
		return nil
	}
	ref, record, err := ReadStageAcceptance(ctx, repo, subject.Namespace, subject.Scope.ProjectRef, child.Binding.Scope, child.Acceptance.ExecutionID)
	if err != nil {
		return err
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, record.Stage, record.Execution.Input)
	if err != nil {
		return err
	}
	scope := input.Subject.Scope
	parent := tidev1.StageParentAdmission{Revision: plan.Revision, PlanDigest: plan.Digest, ChildKey: child.Binding.ChildKey}
	expectedAncestry := append(append([]TaskInputAncestor{}, subject.Ancestry...), TaskInputAncestor{Stage: child.Binding.Scope, Parent: subject.Stage})
	if *ref != child.Acceptance || record.CheckedCommit != child.IntegratedCommit || scope.ParentRef != subject.Stage || scope.ParentAdmission != parent || input.Subject.Admission.Key.Revision != child.Binding.Revision || !reflect.DeepEqual(input.Subject.Ancestry, expectedAncestry) {
		return fmt.Errorf("stage outcome retained nested acceptance or original membership changed")
	}
	return validateRetainedNestedProposal(ctx, repo, subject, child, input.Subject)
}

func validateRetainedNestedProposal(ctx context.Context, repo *gogit.Repository, parent *OutcomeSubject, child OutcomeChild, actual *OutcomeSubject) error {
	raw, err := ReadGitManifest(ctx, repo, parent.Scope.PriorPlan.ChildrenManifest, nil)
	if err != nil {
		return err
	}
	manifest, err := DecodeStageProposals(raw, func(*StageProposal) error { return nil })
	if err != nil {
		return err
	}
	bindings := make([]ChildBinding, 0, len(parent.Children))
	for _, member := range parent.Children {
		bindings = append(bindings, member.Binding)
	}
	for _, proposal := range manifest.Children {
		if proposal.ChildKey != child.Binding.ChildKey {
			continue
		}
		p := proposal.Spec
		planning, err := ResolvePrerequisites(child.Binding.Scope, p.PlanningPrerequisites, bindings, false)
		if err != nil {
			return err
		}
		execution, err := ResolvePrerequisites(child.Binding.Scope, p.ExecutionDependencies, bindings, true)
		if err != nil {
			return err
		}
		expected := PlannerScopeInput{ProjectRef: parent.Scope.ProjectRef, ParentRef: parent.Stage, ParentAdmission: actual.Scope.ParentAdmission, Goal: p.Goal, ContextRefs: p.ContextRefs, PlanningPrerequisites: planning, ExecutionDependencies: execution, PriorPlan: p.Plan, Budget: p.Budget, Concurrency: p.Concurrency}
		observed := actual.Scope
		if p.Plan == nil {
			observed.PriorPlan = nil // An independently authored child plan is permitted.
		}
		want, err := canonicalJSON(expected)
		if err != nil {
			return err
		}
		got, err := canonicalJSON(observed)
		if err != nil {
			return err
		}
		policy := ResolvedPolicy{Policy: parent.Policy.Policy.DeepCopy(), Sources: maps.Clone(parent.Policy.Sources)}
		applyPolicy(&policy, PolicyLayer{Source: PolicySource{Kind: kindStage, Name: child.Binding.Scope.Name, UID: child.Binding.Scope.UID}, Policy: p.Policy})
		if !bytes.Equal(want, got) || !reflect.DeepEqual(policy, actual.Policy) {
			return fmt.Errorf("stage outcome nested child differs from its retained authored proposal")
		}
		return nil
	}
	return fmt.Errorf("stage outcome nested child is absent from its retained manifest")
}

func outcomeChildReusesJob(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject, child OutcomeChild, jobUID string) (bool, error) {
	if child.Binding.Scope.Kind == kindTask {
		_, accepted, err := ReadTaskAcceptance(ctx, repo, subject.Namespace, subject.Scope.ProjectRef, child.Binding.Scope, child.Acceptance.ExecutionID)
		if err != nil {
			return false, err
		}
		return jobUID == accepted.Execution.JobUID || jobUID == accepted.Verification.JobUID, nil
	}
	_, accepted, err := ReadStageAcceptance(ctx, repo, subject.Namespace, subject.Scope.ProjectRef, child.Binding.Scope, child.Acceptance.ExecutionID)
	if err != nil {
		return false, err
	}
	if jobUID == accepted.Execution.JobUID {
		return true, nil
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, accepted.Stage, accepted.Execution.Input)
	if err != nil {
		return false, err
	}
	for _, descendant := range input.Subject.Children {
		reused, err := outcomeChildReusesJob(ctx, repo, input.Subject, descendant, jobUID)
		if err != nil || reused {
			return reused, err
		}
	}
	return false, nil
}
