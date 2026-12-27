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
		bindings = append(bindings, child.physicalBindings()...)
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
		if !reflect.DeepEqual(record.Tidepool, child.Tidepool) || *ref != child.Acceptance || record.Integration.IntegratedCommit != child.IntegratedCommit || parent.Name != subject.Stage.Name || parent.UID != subject.Stage.UID || parent.Revision != plan.Revision || parent.PlanDigest != plan.Digest || parent.ChildKey != child.Binding.ChildKey {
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

// The replacement artifact is part of the independently checked subject.
// Never use mutable Stage status to reinterpret an older acceptance.
func retainedReplacementProposal(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject) (*StageProposal, error) {
	ref := subject.Replacement
	plan := subject.Scope.PriorPlan
	uid := subject.Scope.ProjectRef.UID
	if ref == nil || ref.SourceUID != uid || ref.ExecutionID != "" || plan == nil || plan.Revision < 2 {
		return nil, fmt.Errorf("invalid retained Stage replacement")
	}
	// Admission already proved a retained proposal contains the Project base.
	anchor, err := replacementAnchor(ctx, repo, uid, subject.BaseCommit, ref.Commit)
	if err != nil {
		return nil, err
	}
	if err := verifySuppliedLineage(ctx, repo, uid, anchor, ref.Commit, plan); err != nil {
		return nil, err
	}
	p, err := readReplacementProposal(ctx, repo, *ref, nil)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(p.Plan, plan) || p.Goal != subject.Scope.Goal {
		return nil, fmt.Errorf("retained Stage replacement changed")
	}
	return p, nil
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
	for _, proposal := range manifest.Children {
		if proposal.ChildKey != child.Binding.ChildKey {
			continue
		}
		p := proposal.Spec
		var bindings []ChildBinding
		if actual.Replacement != nil {
			// A replacement has explicit pins and cannot inherit key bindings.
			p, err = retainedReplacementProposal(ctx, repo, actual)
		} else {
			bindings, err = pinnedChildBindings(ctx, repo, parent, manifest)
		}
		if err != nil {
			return err
		}
		planning, err := ResolvePrerequisites(child.Binding.Scope, p.PlanningPrerequisites, bindings, false)
		if err != nil {
			return err
		}
		execution, err := ResolvePrerequisites(child.Binding.Scope, p.ExecutionDependencies, bindings, true)
		if err != nil {
			return err
		}
		if actual.Replacement == nil {
			if planning, err = followMovedTargets(p.PlanningPrerequisites, planning, actual.Scope.PlanningPrerequisites); err != nil {
				return err
			}
			if execution, err = followMovedTargets(p.ExecutionDependencies, execution, actual.Scope.ExecutionDependencies); err != nil {
				return err
			}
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

// pinnedChildBindings returns the bindings that sibling pins resolved against:
// the revision each child had in the sealed manifest. A child whose planner
// replaced its plan since still answers those pins. A rescoped one does not, so
// it keeps its new revision here and an unrevised sibling differs.
func pinnedChildBindings(ctx context.Context, repo *gogit.Repository, parent *OutcomeSubject, manifest *ChildManifest[StageProposal]) ([]ChildBinding, error) {
	authored := make(map[string]int64, len(manifest.Children))
	for _, proposal := range manifest.Children {
		authored[proposal.ChildKey] = 1
		if proposal.Spec.Plan != nil {
			authored[proposal.ChildKey] = proposal.Spec.Plan.Revision
		}
	}
	bindings := make([]ChildBinding, 0, len(parent.Children))
	for _, member := range parent.Children {
		binding := member.Binding
		if revision := authored[binding.ChildKey]; revision != 0 && revision != binding.Revision {
			_, accepted, err := ReadStageAcceptance(ctx, repo, parent.Namespace, parent.Scope.ProjectRef, binding.Scope, member.Acceptance.ExecutionID)
			if err != nil {
				return nil, err
			}
			answers, err := acceptanceAnswersPin(ctx, repo, accepted, revision)
			if err != nil {
				return nil, err
			}
			if answers {
				binding.Revision = revision
			}
		}
		bindings = append(bindings, binding)
	}
	return bindings, nil
}

// acceptanceAnswersPin applies planPins to a retained acceptance. Its input
// names the reviewed proposal of a rescope, and no other plan of a later
// revision comes from outside the Stage.
func acceptanceAnswersPin(ctx context.Context, repo *gogit.Repository, accepted *StageAcceptance, revision int64) (bool, error) {
	current := accepted.Execution.Revision.Revision
	if revision >= current {
		return revision == current, nil
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, accepted.Stage, accepted.Execution.Input)
	if err != nil {
		return false, err
	}
	return input.Subject.Replacement == nil, nil
}

func outcomeChildReusesJob(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject, child OutcomeChild, jobUID string) (bool, error) {
	if child.Binding.Scope.Kind == kindTask {
		_, accepted, err := ReadTaskAcceptance(ctx, repo, subject.Namespace, subject.Scope.ProjectRef, child.Binding.Scope, child.Acceptance.ExecutionID)
		if err != nil {
			return false, err
		}
		if accepted.Tidepool != nil {
			for _, vote := range accepted.Tidepool.Votes {
				if vote.ExecutorJobUID == jobUID || vote.CheckJobUID == jobUID {
					return true, nil
				}
			}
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
