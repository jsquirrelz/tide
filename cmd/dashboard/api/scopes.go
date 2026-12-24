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
	"time"

	"github.com/go-chi/chi/v5"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type scopeRow struct {
	dispatchOwner
	Title                 string                           `json:"title,omitempty"`
	PlanningPrerequisites []tidev1alpha3.StagePrerequisite `json:"planningPrerequisites,omitempty"`
	ExecutionDependencies []tidev1alpha3.StagePrerequisite `json:"executionDependencies,omitempty"`
	State                 string                           `json:"state"`
	Conditions            []metav1.Condition               `json:"conditions"`
}

// GetScopes shares Stage dispatch membership. It exposes native dependency
// declarations, not an inferred dispatch schedule.
func (h *DispatchesHandler) GetScopes(w http.ResponseWriter, r *http.Request) {
	ns, uid := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid")
	if ns == "" || uid == "" {
		writeError(w, 400, "namespace and projectUid are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var project tidev1alpha3.Project
	if err := h.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			writeError(w, 404, "project not found")
		} else {
			writeError(w, 503, "project read failed")
		}
		return
	}
	if string(project.UID) != uid {
		writeError(w, 409, "project identity changed")
		return
	}
	if rejectLegacyTopology(w, &project) {
		return
	}
	members, objects, err := h.scopeMembers(ctx, &project)
	if err != nil {
		writeError(w, 503, "scope inventory unavailable")
		return
	}
	rows := []scopeRow{{dispatchOwner: members[uid], State: stageProjectScopeState(&project), Conditions: project.Status.Conditions}}
	for _, entry := range objects {
		member, ok := members[string(entry.object.GetUID())]
		if !ok {
			continue
		}
		row := scopeRow{dispatchOwner: member}
		switch obj := entry.object.(type) {
		case *tidev1alpha3.Stage:
			row.Title, row.State, row.Conditions = obj.Spec.Title, stageScopeState(obj), obj.Status.Conditions
			row.PlanningPrerequisites, row.ExecutionDependencies = obj.Spec.PlanningPrerequisites, obj.Spec.ExecutionDependencies
		case *tidev1alpha3.Task:
			row.State, row.Conditions, row.ExecutionDependencies = stageTaskScopeState(obj), obj.Status.Conditions, obj.Spec.ExecutionDependencies
		}
		if row.Conditions == nil {
			row.Conditions = []metav1.Condition{}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].UID < rows[j].UID })
	writeJSON(w, 200, struct {
		ProjectUID string     `json:"projectUid"`
		Namespace  string     `json:"namespace"`
		Scopes     []scopeRow `json:"scopes"`
	}{uid, ns, rows})
}
