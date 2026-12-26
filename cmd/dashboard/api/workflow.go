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
	"time"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type workflowEdge struct {
	FromUID string `json:"fromUid"`
	ToUID   string `json:"toUid"`
}
type workflowTask struct {
	dispatchOwner
	scopeRun
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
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

// GetWorkflow derives the Stage Task execution topology from current
// UID-qualified membership. It never authorizes dispatch.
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
	if rejectLegacyTopology(w, &project) {
		return
	}
	h.getStageWorkflow(w, ctx, reader, &project)
}
