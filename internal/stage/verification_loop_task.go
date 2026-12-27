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
	"crypto/sha256"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const verificationLoopTaskInputPrefix = "refs/tide/task-inputs/"

// Loop association needs retained native intent in addition to readable history.
// Keep the existing historical Task input reader's compatibility contract intact.
func readVerificationLoopTaskInput(ctx context.Context, repo *gogit.Repository, owner tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*TaskInput, error) {
	input, err := ReadTaskInputArtifact(ctx, repo, owner, ref)
	if err != nil {
		return nil, err
	}
	refs, err := scanSettlementReferences(ctx, repo, 4096, verificationLoopTaskInputPrefix)
	if err != nil {
		return nil, err
	}
	name := plumbing.ReferenceName(fmt.Sprintf("%s%x/%s", verificationLoopTaskInputPrefix, sha256.Sum256([]byte(owner.UID)), ref.Commit))
	if hash, exists := refs[name]; !exists || hash.String() != ref.Commit {
		return nil, fmt.Errorf("verification loop executor input lacks exact native retention")
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	if len(tree.Entries) != 1 || tree.Entries[0].Name != taskInputPath || tree.Entries[0].Mode != filemode.Regular {
		return nil, fmt.Errorf("verification loop executor input is not its sole regular snapshot")
	}
	prompt, err := readPinnedTaskPrompt(ctx, repo, input.PromptRef.Commit, input.PromptRef.Path)
	if err != nil {
		return nil, err
	}
	if string(prompt) != input.Prompt {
		return nil, fmt.Errorf("verification loop Task prompt differs from retained proposal bytes")
	}
	fresh, err := scanSettlementReferences(ctx, repo, 4096, verificationLoopTaskInputPrefix)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(refs, fresh) {
		return nil, fmt.Errorf("verification loop Task input inventory changed")
	}
	return input, nil
}

// Validate authored material separately from resolved dependency identities.
// Native accepted prerequisites supply local child bindings and prove the base
// contains their integrated work; mutable API status cannot supply that proof.
func verifyVerificationLoopTaskProposal(ctx context.Context, repo *gogit.Repository, input *TaskInput) error {
	raw, err := ReadGitManifest(ctx, repo, input.ParentPlan.ChildrenManifest, nil)
	if err != nil {
		return err
	}
	manifest, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
	if err != nil {
		return err
	}
	batch, err := retainedTaskBatch(input, manifest)
	if err != nil {
		return err
	}
	for _, child := range batch {
		desired := child.Pending.(*tidev1.Task)
		if desired.Spec.StageRef.ChildKey != input.Spec.StageRef.ChildKey {
			continue
		}
		expected, err := pendingMaterial(desired)
		if err != nil {
			return err
		}
		observed, err := pendingMaterial(verificationLoopTask(input))
		if err != nil {
			return err
		}
		if desired.Name != input.Task.Name || !bytes.Equal(expected, observed) {
			return fmt.Errorf("repair Task material differs from its native planner proposal")
		}
		bindings, err := verificationLoopTaskPrerequisiteBindings(ctx, repo, input)
		if err != nil {
			return err
		}
		dependencies, err := ResolvePrerequisites(input.Task, child.Execution, bindings, true)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(dependencies, input.Spec.ExecutionDependencies) && (len(dependencies) != 0 || len(input.Spec.ExecutionDependencies) != 0) {
			return fmt.Errorf("repair Task dependencies differ from its native planner proposal")
		}
		return nil
	}
	return fmt.Errorf("repair Task child key is absent from its native planner proposal")
}

func verificationLoopTaskPrerequisiteBindings(ctx context.Context, repo *gogit.Repository, input *TaskInput) ([]ChildBinding, error) {
	bindings := []ChildBinding{{ChildKey: input.Spec.StageRef.ChildKey, Scope: input.Task, Revision: input.Spec.StageRef.Revision}}
	for _, snapshot := range input.Prerequisites {
		p := snapshot.Prerequisite
		if p.Target.Kind == kindStage {
			if err := verifyRetainedStagePrerequisite(ctx, repo, input, snapshot); err != nil {
				return nil, err
			}
			continue
		}
		source := p.Target
		if snapshot.Winner != nil {
			source = *snapshot.Winner
		}
		ref, accepted, err := ReadTaskAcceptance(ctx, repo, input.Namespace, *input.Spec.ProjectRef, source, snapshot.Acceptance.ExecutionID)
		if err != nil {
			return nil, err
		}
		if *ref != snapshot.Acceptance || accepted.Integration.IntegratedCommit != snapshot.IntegratedCommit {
			return nil, fmt.Errorf("repair Task prerequisite differs from retained acceptance")
		}
		if err := requireCommitContains(ctx, repo, input.BaseCommit, snapshot.IntegratedCommit); err != nil {
			return nil, err
		}
		if decision := accepted.Tidepool; (decision == nil) != (snapshot.Winner == nil) || decision != nil && (decision.Reducer != p.Target || decision.Winner != source) {
			return nil, fmt.Errorf("repair Task prerequisite Tidepool identity changed")
		}
		original, err := ReadTaskInputArtifact(ctx, repo, source, accepted.Execution.Input)
		if err != nil {
			return nil, err
		}
		stage := original.Spec.StageRef
		if stage.Revision != p.Revision {
			return nil, fmt.Errorf("repair Task prerequisite revision changed")
		}
		if snapshot.Scope != input.Task || stage.UID != input.Spec.StageRef.UID {
			continue
		}
		if stage.Name != input.Spec.StageRef.Name || !reflect.DeepEqual(original.ParentPlan, input.ParentPlan) {
			return nil, fmt.Errorf("repair Task local prerequisite plan changed")
		}
		key := stage.ChildKey
		if accepted.Tidepool != nil {
			key = accepted.Tidepool.ReducerKey
		}
		bindings = append(bindings, ChildBinding{ChildKey: key, Scope: p.Target, Revision: stage.Revision})
	}
	return bindings, nil
}

func verifyRetainedStagePrerequisite(ctx context.Context, repo *gogit.Repository, input *TaskInput, snapshot TaskAcceptedPrerequisite) error {
	ref, accepted, err := ReadStageAcceptance(ctx, repo, input.Namespace, *input.Spec.ProjectRef, snapshot.Prerequisite.Target, snapshot.Acceptance.ExecutionID)
	if err != nil {
		return err
	}
	answers, err := acceptanceAnswersPin(ctx, repo, accepted, snapshot.Prerequisite.Revision)
	if err != nil {
		return err
	}
	if *ref != snapshot.Acceptance || accepted.CheckedCommit != snapshot.IntegratedCommit || !answers {
		return fmt.Errorf("repair Task Stage prerequisite differs from retained acceptance")
	}
	return requireCommitContains(ctx, repo, input.BaseCommit, snapshot.IntegratedCommit)
}

func retainedTaskBatch(input *TaskInput, manifest *ChildManifest[TaskProposal]) ([]PendingChildProposal, error) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: input.Namespace, Name: input.Spec.ProjectRef.Name, UID: types.UID(input.Spec.ProjectRef.UID)}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	parent := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: input.Namespace, Name: input.Spec.StageRef.Name, UID: types.UID(input.Spec.StageRef.UID)}, Spec: tidev1.StageSpec{ProjectRef: *input.Spec.ProjectRef, Plan: input.ParentPlan.DeepCopy()}}
	parent.Status.PendingRevision = input.Admission.DeepCopy()
	parent.Status.PendingRevision.Seal, parent.Status.PendingRevision.AdmittedAt = "", nil
	return pendingTaskBatch(project, parent, input.Admission.Key, manifest)
}
