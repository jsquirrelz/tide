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
	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/internal/taskattempts"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// GetAttempts implements GET /api/v1/projects/{name}/attempts?namespace=<ns>[&task=<name or key>]:
// what every executor attempt did with its limits, from the retained receipts.
func (h *PlanHandler) GetAttempts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	namespace := r.URL.Query().Get("namespace")
	if namespace == "" {
		writeError(w, http.StatusBadRequest, "missing required query parameter: namespace")
		return
	}
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	var project tidev1.Project
	key := client.ObjectKey{Namespace: namespace, Name: chi.URLParam(r, "name")}
	if err := reader.Get(ctx, key, &project); err != nil {
		if apierrors.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "project "+key.Name+" not found in namespace "+key.Namespace)
			return
		}
		h.Log.Error(err, "attempts Project read failed", "project", key.Name, "namespace", key.Namespace)
		writeError(w, http.StatusServiceUnavailable, "the Project could not be read")
		return
	}
	var tasks tidev1.TaskList
	if err := reader.List(ctx, &tasks, client.InNamespace(namespace)); err != nil {
		h.Log.Error(err, "attempts Task list failed", "project", key.Name, "namespace", key.Namespace)
		writeError(w, http.StatusServiceUnavailable, "the Tasks could not be listed")
		return
	}
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the Project's retained work could not be opened, so its attempts cannot be read: "+err.Error())
		return
	}
	defer closeRepo()
	history, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*taskattempts.History, error) {
		return taskattempts.Read(ctx, observed, &project, tasks.Items, r.URL.Query().Get("task"))
	})
	if err != nil {
		h.Log.Info("attempts read refused", "project", key.Name, "reason", err.Error())
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	projectJobStarts(ctx, reader, namespace, tasks.Items, history)
	writeJSON(w, http.StatusOK, history)
}

// A bound Job is "Running" for accounting even while suspended. Only
// report a Kubernetes start after verifying the observed Job incarnation.
// Missing read access never manufactures a start or loses settled history.
func projectJobStarts(ctx context.Context, reader client.Reader, namespace string, tasks []tidev1.Task, history *taskattempts.History) {
	bound := map[string]*tidev1.Task{}
	for i := range tasks {
		task := &tasks[i]
		if e := task.Status.StageExecution; e != nil && e.State == "Running" && !e.Settled {
			bound[e.ID] = task
		}
	}
	for _, row := range history.Tasks {
		for i := range row.Attempts {
			a := &row.Attempts[i]
			if a.State != "Running" {
				continue
			}
			a.State = "Bound"
			task := bound[a.ID]
			if task == nil || task.Name != row.Name {
				continue
			}
			e := task.Status.StageExecution
			var j batchv1.Job
			if err := reader.Get(ctx, client.ObjectKey{Namespace: namespace, Name: e.JobName}, &j); err != nil || e.JobUID == "" || string(j.UID) != e.JobUID || !metav1.IsControlledBy(&j, task) {
				continue
			}
			switch {
			case j.Spec.Suspend != nil && *j.Spec.Suspend:
				a.State = "Suspended"
			case j.Status.StartTime == nil:
				a.State = "Starting"
			default:
				a.State = "Running"
			}
		}
	}
}
