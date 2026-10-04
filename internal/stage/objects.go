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

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// BuildPendingStage constructs a child from previously validated authored input
// and a matching pending parent record. Inputs must be authoritative snapshots.
// Dependencies remain unset until every child UID exists and the batch resolver
// fills them. This function does not write objects, validate the entire manifest,
// publish a seal or authorize dispatch.
func BuildPendingStage(project *tidev1alpha3.Project, parent client.Object, key tidev1alpha3.StageRevisionKey, child ManifestChild[StageProposal]) (*tidev1alpha3.Stage, error) {
	ref, err := pendingParent(project, parent, key, childModeStages)
	if err != nil {
		return nil, err
	}
	if child.Spec == nil {
		return nil, fmt.Errorf("stage child proposal is required")
	}
	name, err := pendingChildName(project, ref, key, child.ChildKey, kindStage)
	if err != nil {
		return nil, err
	}
	proposal := child.Spec
	out := &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: project.Namespace}, Spec: tidev1alpha3.StageSpec{
		ProjectRef: projectScope(project), ParentRef: ref,
		ParentAdmission: tidev1alpha3.StageParentAdmission{Revision: key.Revision, PlanDigest: key.PlanDigest, ChildKey: child.ChildKey},
		Title:           proposal.Title, Goal: proposal.Goal, ContextRefs: proposal.ContextRefs, Policy: proposal.Policy, Plan: proposal.Plan, Budget: proposal.Budget, Concurrency: proposal.Concurrency,
	}}
	out = out.DeepCopy()
	if err := setPendingOwner(parent, out); err != nil {
		return nil, err
	}
	return out, nil
}

// BuildPendingTask constructs only Stage-owned Tasks. It preserves authored
// executor inputs, maps the task gate, and derives immutable Project/Stage refs.
// As with BuildPendingStage, dependency completion and sealing are separate.
func BuildPendingTask(project *tidev1alpha3.Project, parent client.Object, key tidev1alpha3.StageRevisionKey, child ManifestChild[TaskProposal]) (*tidev1alpha3.Task, error) {
	ref, err := pendingParent(project, parent, key, childModeTasks)
	if err != nil {
		return nil, err
	}
	if ref.Kind != kindStage || child.Spec == nil {
		return nil, fmt.Errorf("task proposal requires a Stage parent")
	}
	name, err := pendingChildName(project, ref, key, child.ChildKey, kindTask)
	if err != nil {
		return nil, err
	}
	proposal := child.Spec
	projectRef := projectScope(project)
	out := &tidev1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: project.Namespace}, Spec: tidev1alpha3.TaskSpec{
		ProjectRef: &projectRef, StageRef: &tidev1alpha3.TaskStageRef{Name: ref.Name, UID: ref.UID, Revision: key.Revision, PlanDigest: key.PlanDigest, ChildKey: child.ChildKey},
		PromptPath: proposal.PromptPath, FilesTouched: proposal.FilesTouched, DeclaredOutputPaths: proposal.DeclaredOutputPaths, Gates: tidev1alpha3.Gates{Task: proposal.Gate},
		Caps: proposal.Caps, Verification: proposal.Verification, Dev: proposal.Dev, SharedContext: proposal.SharedContext, Tidepool: proposal.Tidepool, DispatchOverride: proposal.DispatchOverride,
	}}
	out = out.DeepCopy()
	if err := setPendingOwner(parent, out); err != nil {
		return nil, err
	}
	return out, nil
}

func projectScope(project *tidev1alpha3.Project) tidev1alpha3.ScopeRef {
	return tidev1alpha3.ScopeRef{Kind: kindProject, Name: project.Name, UID: string(project.UID)}
}

func pendingParent(project *tidev1alpha3.Project, parent client.Object, key tidev1alpha3.StageRevisionKey, mode string) (tidev1alpha3.ScopeRef, error) {
	var zero tidev1alpha3.ScopeRef
	if project == nil || project.UID == "" || project.Name == "" || project.Namespace == "" || project.Spec.TopologyMode.Effective() != tidev1alpha3.TopologyModeStages || !project.DeletionTimestamp.IsZero() {
		return zero, fmt.Errorf("active Stage-mode Project is required")
	}
	if parent == nil || key.Revision < 1 || !validDigest(key.PlanDigest) {
		return zero, fmt.Errorf("parent identity and revision are required")
	}
	pending, kind, err := pendingParentRecord(project, parent, key, mode)
	if err != nil {
		return zero, err
	}

	if parent.GetUID() == "" || parent.GetName() == "" || parent.GetNamespace() != project.Namespace || !parent.GetDeletionTimestamp().IsZero() {
		return zero, fmt.Errorf("invalid or deleting materialization parent")
	}
	if pending == nil || pending.Key != key || pending.ChildMode != mode || pending.Seal != "" || pending.AdmittedAt != nil {
		return zero, fmt.Errorf("matching unsealed pending admission is required")
	}
	return tidev1alpha3.ScopeRef{Kind: kind, Name: parent.GetName(), UID: string(parent.GetUID())}, nil
}

func pendingChildName(project *tidev1alpha3.Project, parent tidev1alpha3.ScopeRef, key tidev1alpha3.StageRevisionKey, childKey, kind string) (string, error) {
	if !boundedText(childKey, 64) {
		return "", fmt.Errorf("invalid child membership key")
	}
	// Deliberately exclude display names and planDigest: changed content under the
	// same revision must collide and be rejected, never create a second batch.
	digest, err := contentDigest(struct {
		ProjectUID string `json:"projectUID"`
		ParentUID  string `json:"parentUID"`
		Revision   int64  `json:"revision"`
		ChildKey   string `json:"childKey"`
	}{string(project.UID), parent.UID, key.Revision, childKey})
	if err != nil {
		return "", err
	}
	return strings.ToLower(kind) + "-" + digest[:52], nil
}

func setPendingOwner(parent, child client.Object) error {
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		return err
	}
	return controllerutil.SetControllerReference(parent, child, scheme)
}

func pendingParentRecord(project *tidev1alpha3.Project, parent client.Object, key tidev1alpha3.StageRevisionKey, mode string) (*tidev1alpha3.StageAdmissionRecord, string, error) {
	var pending *tidev1alpha3.StageAdmissionRecord
	var kind string
	switch scope := parent.(type) {
	case *tidev1alpha3.Project:
		if scope == nil || scope.UID != project.UID || scope.Name != project.Name || mode != childModeStages {
			return nil, "", fmt.Errorf("project may materialize only its root Stages")
		}
		if scope.Status.StageRootAdmission != nil && scope.Status.StageRootAdmission.Key == key {
			return nil, "", fmt.Errorf("parent revision is already admitted")
		}
		pending = scope.Status.StageRootPending
		kind = kindProject
	case *tidev1alpha3.Stage:
		if scope == nil || scope.Spec.ProjectRef != projectScope(project) || scope.Spec.Plan == nil || scope.Spec.Plan.Revision != key.Revision || scope.Spec.Plan.Digest != key.PlanDigest || scope.Spec.Plan.ChildMode != mode {
			return nil, "", fmt.Errorf("stage parent proposal does not match batch")
		}
		if scope.Status.AdmittedRevision != nil && scope.Status.AdmittedRevision.Key == key {
			return nil, "", fmt.Errorf("parent revision is already admitted")
		}
		pending = scope.Status.PendingRevision
		kind = kindStage
	default:
		return nil, "", fmt.Errorf("unsupported materialization parent")
	}
	return pending, kind, nil
}
