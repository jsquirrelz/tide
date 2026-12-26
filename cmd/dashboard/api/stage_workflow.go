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
	"net/http"
	"sort"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (h *DispatchesHandler) getStageWorkflow(w http.ResponseWriter, ctx context.Context, reader client.Reader, project *tidev1.Project) {
	// Discard a racing read in full. The caller's context and original
	// Project UID bound all attempts, including the final object fences.
	for attempt := 0; attempt < stageSnapshotAttempts && ctx.Err() == nil; attempt++ {
		if !readStageWorkflow(w, ctx, reader, project) {
			return
		}
		project = project.DeepCopy()
		project.ResourceVersion = "" // inventory fetches and fences the new version
	}
	if ctx.Err() != nil {
		writeError(w, 503, "native workflow read timed out")
		return
	}
	writeError(w, 409, "native workflow changed during read")
}

// Only a version change on the same live object is retryable.
func readStageWorkflow(w http.ResponseWriter, ctx context.Context, reader client.Reader, project *tidev1.Project) bool {
	inventory, err := stageadmission.ReadProjectInventory(ctx, reader, project)
	if errors.Is(err, stageadmission.ErrInventoryVersionChanged) {
		return true
	}
	if err != nil {
		writeError(w, 503, "native workflow inventory unavailable")
		return false
	}
	project = inventory.Project
	response := workflowSnapshot{ProjectUID: string(project.UID), Namespace: project.Namespace, TopologyMode: "stages", FetchedAt: metav1.Now(), Edges: []workflowEdge{}, Waves: [][]string{}, Cycle: []string{}, Tasks: []workflowTask{}, EmptyReferences: []string{}, CollidingNames: []string{}}
	// An unadmitted empty Project has no observed Tasks to schedule. Do not infer
	// root admission, a complete child seal or acceptance from that empty graph.
	if project.Status.StageRootPending == nil && project.Status.StageRootAdmission == nil && len(inventory.Stages)+len(inventory.Tasks) == 0 {
		writeJSON(w, 200, response)
		return false
	}
	current, err := inventory.CurrentGraph()
	if err != nil {
		writeError(w, 422, "native workflow current topology is invalid")
		return false
	}
	graph, err := stageadmission.ReadTaskExecutionGraph(tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, current.Scopes, project.Spec.StageLimits)
	if err != nil {
		writeError(w, 422, "native execution topology is invalid")
		return false
	}
	response.Waves, response.EmptyReferences = graph.Waves, graph.EmptyReferences
	for _, edge := range graph.Edges {
		response.Edges = append(response.Edges, workflowEdge{FromUID: edge.From, ToUID: edge.To})
	}
	fences := []client.Object{inventory.Project}
	for i := range inventory.Stages {
		scope := &inventory.Stages[i]
		if _, exists := current.ResourceVersions[string(scope.UID)]; exists {
			fences = append(fences, scope)
		}
	}
	for i := range inventory.Tasks {
		task := &inventory.Tasks[i]
		if _, exists := current.ResourceVersions[string(task.UID)]; !exists {
			continue
		}
		member := dispatchOwnerFromObject("Task", task, task.Spec.StageRef.UID)
		row := workflowTask{dispatchOwner: member, scopeRun: taskRun(member, task), State: stageTaskScopeState(task)}
		if task.Status.StageExecution != nil {
			row.Attempt = int(task.Status.StageExecution.Attempt)
		}
		response.Tasks = append(response.Tasks, row)
		fences = append(fences, task)
	}
	for _, original := range fences {
		fresh := original.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(original), fresh); err != nil {
			writeError(w, 503, "native workflow final read failed")
			return false
		}
		if fresh.GetUID() != original.GetUID() || client.ObjectKeyFromObject(fresh) != client.ObjectKeyFromObject(original) || fresh.GetResourceVersion() == "" || !fresh.GetDeletionTimestamp().IsZero() {
			writeError(w, 409, "native workflow changed during read")
			return false
		}
		if fresh.GetResourceVersion() != original.GetResourceVersion() {
			return true
		}
	}
	sort.Slice(response.Tasks, func(i, j int) bool { return response.Tasks[i].Name < response.Tasks[j].Name })
	writeJSON(w, 200, response)
	return false
}
