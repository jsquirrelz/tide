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
	"time"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/owner"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type workflowEdge struct {
	FromUID string `json:"fromUid"`
	ToUID   string `json:"toUid"`
}
type workflowTask struct {
	dispatchOwner
	State          string `json:"state"`
	Attempt        int    `json:"attempt"`
	Winner         bool   `json:"winner,omitempty"`
	ReduceStrategy string `json:"reduceStrategy,omitempty"`
}

type workflowSnapshot struct {
	ProjectUID      string         `json:"projectUid"`
	Namespace       string         `json:"namespace"`
	TopologyMode    string         `json:"topologyMode,omitempty"`
	FetchedAt       metav1.Time    `json:"fetchedAt"`
	Edges           []workflowEdge `json:"edges"`
	Waves           [][]string     `json:"waves"`
	Cycle           []string       `json:"cycle"`
	EmptyReferences []string       `json:"emptyReferences"`
	CollidingNames  []string       `json:"collidingNames"`
	Tasks           []workflowTask `json:"tasks"`
}

// GetWorkflow derives expanded topology from current UID-qualified membership.
// It does not infer wave zero from absent Wave resources or authorize dispatch.
func (h *DispatchesHandler) GetWorkflow(w http.ResponseWriter, r *http.Request) {
	ns, uid := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid")
	if ns == "" || uid == "" {
		writeError(w, 400, "namespace and projectUid are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	var project tidev1.Project
	if err := reader.Get(ctx, client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}, &project); err != nil {
		writeError(w, 503, "workflow Project unavailable")
		return
	}
	if string(project.UID) != uid {
		writeError(w, 409, "project identity changed")
		return
	}
	if project.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
		h.getStageWorkflow(w, ctx, reader, &project)
		return
	}
	members, objects, err := h.scopeMembers(ctx, &project)
	if err != nil {
		writeError(w, 503, "workflow scope inventory unavailable")
		return
	}
	var tasks []tidev1.Task
	var plans []tidev1.Plan
	var phases []tidev1.Phase
	var milestones []tidev1.Milestone
	response := workflowSnapshot{ProjectUID: uid, Namespace: ns, FetchedAt: metav1.Now(), Edges: []workflowEdge{}, Waves: [][]string{}, Cycle: []string{}, Tasks: []workflowTask{}}
	byName := map[string]string{}
	for _, entry := range objects {
		member, ok := members[string(entry.object.GetUID())]
		if !ok {
			continue
		}
		switch obj := entry.object.(type) {
		case *tidev1.Task:
			tasks = append(tasks, *obj)
			byName[obj.Name] = string(obj.UID)
			row := workflowTask{dispatchOwner: member, State: obj.Status.Phase, Attempt: obj.Status.Attempt, Winner: obj.Labels[owner.LabelTidepoolWinner] == "true"}
			if obj.Spec.Tidepool != nil && obj.Spec.Tidepool.Reduce != nil {
				row.ReduceStrategy = obj.Spec.Tidepool.Reduce.Strategy
			}
			response.Tasks = append(response.Tasks, row)
		case *tidev1.Plan:
			plans = append(plans, *obj)
		case *tidev1.Phase:
			phases = append(phases, *obj)
		case *tidev1.Milestone:
			milestones = append(milestones, *obj)
		}
	}
	graph, err := controller.ReadExecutionGraph(tasks, plans, phases, milestones)
	if err != nil {
		if errors.Is(err, controller.ErrExecutionReadBound) {
			writeError(w, 422, err.Error())
		} else {
			writeError(w, 503, "execution topology unavailable")
		}
		return
	}
	for _, edge := range graph.Edges {
		response.Edges = append(response.Edges, workflowEdge{FromUID: byName[edge.From], ToUID: byName[edge.To]})
	}
	for _, wave := range graph.Waves {
		uids := make([]string, 0, len(wave))
		for _, name := range wave {
			uids = append(uids, byName[name])
		}
		response.Waves = append(response.Waves, uids)
	}
	for _, name := range graph.Cycle {
		response.Cycle = append(response.Cycle, byName[name])
	}
	response.EmptyReferences, response.CollidingNames = graph.EmptyReferences, graph.CollidingNames
	sort.Slice(response.Tasks, func(i, j int) bool { return response.Tasks[i].Name < response.Tasks[j].Name })
	writeJSON(w, 200, response)
}
