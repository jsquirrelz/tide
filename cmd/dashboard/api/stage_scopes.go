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

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageKind = "Stage"
const scopeStateAwaitingAcceptance = "AwaitingAcceptance"

// Execution states the controller records on Stage and Task attempts.
const (
	executionRequested = "Requested"
	executionRunning   = "Running"
	executionCompleted = "Completed"
)

// legacyTopologyMessage is the fail-closed answer for a Project that does not
// declare spec.topologyMode: stages. The controller refuses such a Project, so
// the dashboard never presents any of its objects as a readable run.
const legacyTopologyMessage = "legacy topology is unsupported: the dashboard reads only Projects with spec.topologyMode: stages"

var errLegacyTopologyUnsupported = errors.New(legacyTopologyMessage)

// rejectLegacyTopology writes the fail-closed legacy response and reports
// true when the Project is not a Stage Project.
func rejectLegacyTopology(w http.ResponseWriter, project *tidev1.Project) bool {
	if project.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
		return false
	}
	writeError(w, http.StatusUnprocessableEntity, legacyTopologyMessage)
	return true
}

// scopeMembers resolves Stage membership. Both authored immutable references
// and actual controller identity are required; name-only lineage is unsafe.
// Retained revisions remain inspectable; membership does not authorize work.
func (h *DispatchesHandler) scopeMembers(ctx context.Context, project *tidev1.Project) (map[string]dispatchOwner, []dispatchMemberObject, error) {
	if project.Spec.TopologyMode.Effective() != tidev1.TopologyModeStages {
		return nil, nil, errLegacyTopologyUnsupported
	}
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	var stages tidev1.StageList
	var tasks tidev1.TaskList
	for _, list := range []client.ObjectList{&stages, &tasks} {
		if err := reader.List(ctx, list, client.InNamespace(project.Namespace), client.Limit(dispatchInventoryLimit+1)); err != nil {
			return nil, nil, err
		}
		if list.GetContinue() != "" {
			return nil, nil, fmt.Errorf("scope inventory truncated")
		}
	}
	if len(stages.Items)+len(tasks.Items) > dispatchInventoryLimit {
		return nil, nil, fmt.Errorf("scope inventory exceeds limit")
	}
	members, objects := projectMembers(project, stages.Items, tasks.Items)
	return members, objects, nil
}

// projectMembers selects one Project's members from a namespace inventory.
func projectMembers(project *tidev1.Project, stages []tidev1.Stage, tasks []tidev1.Task) (map[string]dispatchOwner, []dispatchMemberObject) {
	uid := string(project.UID)
	members := map[string]dispatchOwner{uid: {Kind: "Project", Name: project.Name, UID: uid}}
	objects := make([]dispatchMemberObject, 0)
	type child struct {
		dispatchMemberObject
		parent tidev1.ScopeRef
	}
	children := make(map[string][]child)
	add := func(obj client.Object, kind string, root, parent tidev1.ScopeRef) {
		if root.Kind != "Project" || root.Name != project.Name || root.UID != uid || obj.GetUID() == "" || obj.GetNamespace() != project.Namespace {
			return
		}
		ref := metav1.GetControllerOf(obj)
		if ref == nil || ref.Kind != parent.Kind || ref.Name != parent.Name || string(ref.UID) != parent.UID || !matchesReadLineage(obj, uid, parent.Kind, parent.Name, parent.UID) {
			return
		}
		entry := dispatchMemberObject{object: obj, kind: kind}
		objects = append(objects, entry)
		children[parent.UID] = append(children[parent.UID], child{entry, parent})
	}
	for i := range stages {
		scope := &stages[i]
		if scope.Spec.ParentRef.Kind == "Project" || scope.Spec.ParentRef.Kind == stageKind {
			add(scope, stageKind, scope.Spec.ProjectRef, scope.Spec.ParentRef)
		}
	}
	for i := range tasks {
		task := &tasks[i]
		if task.Spec.StageRef != nil && task.Spec.ProjectRef != nil {
			add(task, "Task", *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: stageKind, Name: task.Spec.StageRef.Name, UID: task.Spec.StageRef.UID})
		}
	}
	queue := []string{uid}
	for i := 0; i < len(queue); i++ {
		parent := members[queue[i]]
		for _, child := range children[parent.UID] {
			key := string(child.object.GetUID())
			if _, known := members[key]; known || child.parent.Kind != parent.Kind || child.parent.Name != parent.Name {
				continue
			}
			members[key] = dispatchOwnerFromObject(child.kind, child.object, parent.UID)
			queue = append(queue, key)
		}
	}
	return members, objects
}

// These are observed display states, not acceptance or admission decisions.
// Ignore stale conditions; planner completion and executor success stand alone.
func currentScopeCondition(conditions []metav1.Condition, generation int64, kind string) *metav1.Condition {
	for i := range conditions {
		if conditions[i].Type == kind && conditions[i].ObservedGeneration == generation {
			return &conditions[i]
		}
	}
	return nil
}

func stageProjectScopeState(project *tidev1.Project) string {
	if ready := currentScopeCondition(project.Status.Conditions, project.Generation, "StageReady"); ready != nil {
		if ready.Status == metav1.ConditionTrue && ready.Reason == "StageProjectAccepted" {
			return scopeStateAccepted
		}
		if ready.Status != metav1.ConditionTrue {
			return ready.Reason
		}
	}
	return "Pending"
}

func stageScopeState(scope *tidev1.Stage) string {
	if ready := currentScopeCondition(scope.Status.Conditions, scope.Generation, "Ready"); ready != nil {
		if ready.Status == metav1.ConditionFalse || ready.Status == metav1.ConditionUnknown {
			return ready.Reason
		}
		if ready.Status == metav1.ConditionTrue && ready.Reason == "StageAccepted" {
			return scopeStateAccepted
		}
	}
	if scope.Status.PlannerExecution != nil {
		return "Planning" + scope.Status.PlannerExecution.State
	}
	if scope.Status.AdmittedRevision != nil {
		return "Admitted"
	}
	if scope.Status.PendingRevision != nil {
		return "PendingAdmission"
	}
	return "Pending"
}

func stageTaskScopeState(task *tidev1.Task) string {
	if ready := currentScopeCondition(task.Status.Conditions, task.Generation, "StageReady"); ready != nil {
		if ready.Status == metav1.ConditionTrue && ready.Reason == "TaskAccepted" {
			return scopeStateAccepted
		}
		if ready.Status != metav1.ConditionTrue {
			return ready.Reason
		}
	}
	execution, check := task.Status.StageExecution, task.Status.StageCheckExecution
	// A repaired Task still shows its previous attempt's check until the next
	// one replaces it.
	if check != nil && (execution == nil || check.ExecutorID == execution.ID) {
		return "Checking" + check.State
	}
	if execution != nil {
		if execution.State == executionCompleted {
			return scopeStateAwaitingAcceptance
		}
		return "Execution" + execution.State
	}
	if task.Status.Phase == "Succeeded" {
		return scopeStateAwaitingAcceptance
	}
	return "Pending"
}

const stageSnapshotAttempts = 3

var errStageSnapshotAdvanced = errors.New("stage snapshot advanced")

// An inconsistent final read must never release a partial response. Only a
// confirmed change on the same live object permits rebuilding from scratch.
func checkStageSnapshot(ctx context.Context, reader client.Reader, before, after client.Object) error {
	sameObject := func(obj client.Object) bool {
		return obj.GetUID() != "" && obj.GetUID() == before.GetUID() && client.ObjectKeyFromObject(obj) == client.ObjectKeyFromObject(before) && obj.GetResourceVersion() != "" && obj.GetDeletionTimestamp().IsZero()
	}
	if !sameObject(before) || !sameObject(after) {
		return fmt.Errorf("invalid Stage snapshot identity")
	}
	if before.GetResourceVersion() == after.GetResourceVersion() {
		return nil
	}
	fresh := after.DeepCopyObject().(client.Object)
	if err := reader.Get(ctx, client.ObjectKeyFromObject(after), fresh); err != nil {
		return err
	}
	if !sameObject(fresh) || fresh.GetResourceVersion() != after.GetResourceVersion() {
		return fmt.Errorf("inconsistent Stage snapshot version")
	}
	return errStageSnapshotAdvanced
}
