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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func readPrerequisiteStage(ctx context.Context, reader client.Reader, key client.ObjectKey, project tidev1.ScopeRef, p tidev1.StagePrerequisite) (*tidev1.Stage, error) {
	var scope tidev1.Stage
	if err := reader.Get(ctx, key, &scope); err != nil {
		return nil, err
	}
	if string(scope.UID) == p.Target.UID && scope.Spec.ProjectRef == project && scope.Spec.Plan != nil && scope.Spec.Plan.Revision != p.Revision {
		for _, prior := range scope.Status.Superseded {
			if prior.Admission.Key == prior.Request.From && prior.Admission.Key.Revision == p.Revision && prior.Admission.Seal != "" {
				return nil, fmt.Errorf("%w: Stage %s revision %d has been superseded", ErrPrerequisiteRevisionChanged, scope.Name, p.Revision)
			}
		}
	}
	if string(scope.UID) != p.Target.UID || scope.Spec.ProjectRef != project || scope.Spec.Plan != nil && scope.Spec.Plan.Revision != p.Revision {
		return nil, fmt.Errorf("prerequisite identity, Project or revision changed")
	}
	if !scope.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("prerequisite Stage is deleting")
	}
	if err := checkCulledScopes([]*tidev1.Stage{&scope}); err != nil {
		return nil, err
	}
	// A sibling held from planning, by an ancestor planner limit for example,
	// has no revision yet. Its acceptance is pending, not changed.
	if scope.Spec.Plan == nil {
		return nil, fmt.Errorf("%w: Stage %s has not planned revision %d", ErrStageAcceptancePending, scope.Name, p.Revision)
	}
	return &scope, nil
}

func readPrerequisiteTask(ctx context.Context, reader client.Reader, key client.ObjectKey, project tidev1.ScopeRef, p tidev1.StagePrerequisite) (*tidev1.Task, error) {
	task := &tidev1.Task{}
	if err := reader.Get(ctx, key, task); err != nil {
		return nil, err
	}
	if string(task.UID) != p.Target.UID || task.Spec.ProjectRef == nil || *task.Spec.ProjectRef != project || task.Spec.StageRef == nil || task.Spec.StageRef.Revision != p.Revision {
		return nil, fmt.Errorf("prerequisite identity, Project or revision changed")
	}
	return task, nil
}

// ReadAcceptedPrerequisite authenticates current native evidence for an exact
// Project, UID and revision. It grants no dispatch or reservation authority.
func ReadAcceptedPrerequisite(ctx context.Context, reader client.Reader, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, p tidev1.StagePrerequisite) (*tidev1.StageArtifactRef, string, error) {
	return readAcceptedPrerequisite(ctx, reader, repo, namespace, project, &TaskAcceptedPrerequisite{Prerequisite: p})
}

func readAcceptedPrerequisite(ctx context.Context, reader client.Reader, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, snapshot *TaskAcceptedPrerequisite) (*tidev1.StageArtifactRef, string, error) {
	p := snapshot.Prerequisite
	if reader == nil || repo == nil || p.Evidence != evidenceAccepted || p.Revision < 1 || !validBoundScope(p.Target) {
		return nil, "", fmt.Errorf("prerequisite lacks a supported current acceptance receipt")
	}
	ctx, reads := withAcceptanceReads(ctx)
	var ref *tidev1.StageArtifactRef
	var integrated string
	var ancestry *Ancestry
	var target client.Object
	key := client.ObjectKey{Namespace: namespace, Name: p.Target.Name}
	if p.Target.Kind == kindStage {
		scope, err := readPrerequisiteStage(ctx, reader, key, project, p)
		if err != nil {
			return nil, "", err
		}
		ancestry, err = ReadAncestry(ctx, reader, scope)
		if err != nil {
			return nil, "", err
		}
		var accepted *StageAcceptance
		ref, accepted, err = VerifyAcceptedStage(ctx, reader, repo, scope)
		if err != nil {
			return nil, "", err
		}
		integrated, target = accepted.CheckedCommit, scope
	} else {
		task, err := readPrerequisiteTask(ctx, reader, key, project, p)
		if err != nil {
			return nil, "", err
		}
		ancestry, err = ReadTaskAncestry(ctx, reader, task)
		if errors.Is(err, ErrTaskRevisionSuperseded) {
			// The prerequisite's own retirement is a revision mismatch for this dependent.
			return nil, "", fmt.Errorf("%w: Task %s revision %d has been superseded", ErrPrerequisiteRevisionChanged, task.Name, p.Revision)
		}
		if err != nil {
			return nil, "", err
		}
		if err := checkCulledScopes(ancestry.Stages); err != nil {
			return nil, "", err
		}
		var decision *TidepoolDecision
		if task.Spec.Tidepool != nil {
			decision, err = ReadTidepoolQuorum(ctx, reader, repo, task)
			if err != nil {
				return nil, "", err
			}
			if err := reads.observeCurrent(task); err != nil {
				return nil, "", err
			}
			task = &tidev1.Task{}
			if err := reader.Get(ctx, client.ObjectKey{Namespace: namespace, Name: decision.Winner.Name}, task); err != nil {
				return nil, "", err
			}
			if string(task.UID) != decision.Winner.UID {
				return nil, "", fmt.Errorf("task Tidepool prerequisite winner changed")
			}
			snapshot.Winner = &decision.Winner
		} else if task.Labels[owner.LabelTidepoolRole] == tidepoolSiblingRole {
			return nil, "", fmt.Errorf("private Tidepool candidate cannot be a prerequisite")
		}
		var accepted *TaskAcceptance
		ref, accepted, err = ObserveAcceptedTask(ctx, reader, repo, task)
		if err != nil {
			return nil, "", err
		}
		if !reflect.DeepEqual(decision, accepted.Tidepool) {
			return nil, "", fmt.Errorf("prerequisite differs from retained Tidepool decision")
		}
		if err := reads.observeTask(*ref); err != nil {
			return nil, "", err
		}
		integrated, target = accepted.Integration.IntegratedCommit, task
	}
	if err := reads.observeCurrent(ancestry.Project); err != nil {
		return nil, "", err
	}
	for _, scope := range ancestry.Stages {
		if err := reads.observeCurrent(scope); err != nil {
			return nil, "", err
		}
	}
	if err := reads.observeCurrent(target); err != nil {
		return nil, "", err
	}
	if err := fenceAcceptedObjects(ctx, reader); err != nil {
		return nil, "", err
	}
	return ref, integrated, nil
}
