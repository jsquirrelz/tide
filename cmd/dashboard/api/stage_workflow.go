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
	"net/http"
	"sort"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (h *DispatchesHandler) getStageWorkflow(w http.ResponseWriter, ctx context.Context, reader client.Reader, project *tidev1.Project) {
	inventory, err := stageadmission.ReadProjectInventory(ctx, reader, project)
	if err != nil {
		writeError(w, 503, "native workflow inventory unavailable")
		return
	}
	response := workflowSnapshot{ProjectUID: string(project.UID), Namespace: project.Namespace, TopologyMode: "stages", FetchedAt: metav1.Now(), Edges: []workflowEdge{}, Waves: [][]string{}, Cycle: []string{}, Tasks: []workflowTask{}, EmptyReferences: []string{}, CollidingNames: []string{}}
	// An unadmitted empty Project has no observed Tasks to schedule. Do not infer
	// root admission, a complete child seal or acceptance from that empty graph.
	if project.Status.StageRootPending == nil && project.Status.StageRootAdmission == nil && len(inventory.Stages)+len(inventory.Tasks) == 0 {
		writeJSON(w, 200, response)
		return
	}
	current, err := inventory.CurrentGraph()
	if err != nil {
		writeError(w, 422, "native workflow current topology is invalid")
		return
	}
	graph, err := stageadmission.ReadTaskExecutionGraph(tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, current.Scopes, project.Spec.StageLimits)
	if err != nil {
		writeError(w, 422, "native execution topology is invalid")
		return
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
		row := workflowTask{dispatchOwner: dispatchOwnerFromObject("Task", task, task.Spec.StageRef.UID), State: stageTaskScopeState(task)}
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
			return
		}
		if fresh.GetUID() != original.GetUID() || fresh.GetResourceVersion() != original.GetResourceVersion() || !fresh.GetDeletionTimestamp().IsZero() {
			writeError(w, 409, "native workflow changed during read")
			return
		}
	}
	sort.Slice(response.Tasks, func(i, j int) bool { return response.Tasks[i].Name < response.Tasks[j].Name })
	writeJSON(w, 200, response)
}
