package stage

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ReadAcceptedPrerequisite authenticates current native evidence for an exact
// Project, UID and revision. It grants no dispatch or reservation authority.
func ReadAcceptedPrerequisite(ctx context.Context, reader client.Reader, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, p tidev1.StagePrerequisite) (*tidev1.StageArtifactRef, string, error) {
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
		scope := &tidev1.Stage{}
		if err := reader.Get(ctx, key, scope); err != nil {
			return nil, "", err
		}
		if string(scope.UID) != p.Target.UID || scope.Spec.ProjectRef != project || scope.Spec.Plan == nil || scope.Spec.Plan.Revision != p.Revision {
			return nil, "", fmt.Errorf("prerequisite identity, Project or revision changed")
		}
		var err error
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
		task := &tidev1.Task{}
		if err := reader.Get(ctx, key, task); err != nil {
			return nil, "", err
		}
		if string(task.UID) != p.Target.UID || task.Spec.ProjectRef == nil || *task.Spec.ProjectRef != project || task.Spec.StageRef == nil || task.Spec.StageRef.Revision != p.Revision {
			return nil, "", fmt.Errorf("prerequisite identity, Project or revision changed")
		}
		var err error
		ancestry, err = ReadTaskAncestry(ctx, reader, task)
		if err != nil {
			return nil, "", err
		}
		var accepted *TaskAcceptance
		ref, accepted, err = ObserveAcceptedTask(ctx, reader, repo, task)
		if err != nil {
			return nil, "", err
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
