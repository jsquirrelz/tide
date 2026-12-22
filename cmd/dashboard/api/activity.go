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
	"maps"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const activityJobKind = "Job"

type eventDispatch struct {
	JobName   string `json:"jobName"`
	JobUID    string `json:"jobUid"`
	PodName   string `json:"podName,omitempty"`
	PodUID    string `json:"podUid,omitempty"`
	Container string `json:"container,omitempty"`
}

type activityTarget struct {
	scope               dispatchOwner
	kind, name, version string
	dispatch            eventDispatch
	pod                 *corev1.Pod
}

type activityRow struct {
	Dispatch *eventDispatch `json:"dispatch,omitempty"`
	UID      string         `json:"uid"`
	Scope    dispatchOwner  `json:"scope"`
	Reason   string         `json:"reason"`
	Message  string         `json:"message"`
	Type     string         `json:"type"`
	Source   string         `json:"source"`
	Count    int32          `json:"count"`
	Time     metav1.Time    `json:"time"`
}

// GetActivity returns retained Kubernetes domain Events, never log-derived rows.
func (h *DispatchesHandler) GetActivity(w http.ResponseWriter, r *http.Request) {
	ns, uid := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid")
	if ns == "" || uid == "" {
		writeError(w, 400, "namespace and projectUid are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var project tidev1alpha3.Project
	if err := h.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}, &project); err != nil {
		writeError(w, 503, "project read unavailable")
		return
	}
	if string(project.UID) != uid {
		writeError(w, 409, "project identity changed")
		return
	}
	if rejectLegacyTopology(w, &project) {
		return
	}
	members, err := h.members(ctx, &project)
	if err != nil {
		writeError(w, 503, "activity ownership unavailable")
		return
	}
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	var events corev1.EventList
	if err := reader.List(ctx, &events, client.InNamespace(ns), client.Limit(dispatchInventoryLimit+1)); err != nil {
		writeError(w, 503, "domain events unavailable")
		return
	}
	if len(events.Items) > dispatchInventoryLimit || events.Continue != "" {
		writeError(w, 422, "namespace event inventory exceeds supported read bound")
		return
	}
	var targets map[string]activityTarget
	if slices.ContainsFunc(events.Items, func(e corev1.Event) bool {
		return e.InvolvedObject.Kind == activityJobKind || e.InvolvedObject.Kind == "Pod"
	}) {
		jobs, pods, ok := readDispatchWorkloads(ctx, reader, ns, w)
		if !ok {
			return
		}
		inventory := projectDispatches(ns, uid, members, jobs, nil)
		targets = dispatchEventTargets(inventory.Dispatches, pods)
	}
	rows := projectActivity(members, events.Items, targets)
	var fresh tidev1alpha3.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(&project), &fresh); err != nil || fresh.UID != project.UID || !fresh.DeletionTimestamp.IsZero() {
		writeError(w, http.StatusConflict, "activity Project changed")
		return
	}
	observed, err := h.members(ctx, &fresh)
	if err != nil || !maps.Equal(members, observed) {
		writeError(w, http.StatusConflict, "activity membership changed")
		return
	}
	writeJSON(w, 200, struct {
		ProjectUID string        `json:"projectUid"`
		Namespace  string        `json:"namespace"`
		Coverage   string        `json:"coverage"`
		Events     []activityRow `json:"events"`
	}{uid, ns, "Retained Kubernetes Events for current scopes, Jobs and Pods. Repeated occurrences are grouped. Expired Events and removed resources may be missing.", rows})
}

// Job events never imply a particular Pod. Only a Pod event naming a
// container can link directly to its stream.
func dispatchEventTargets(rows []dispatchRow, pods []corev1.Pod) map[string]activityTarget {
	targets := make(map[string]activityTarget, len(rows)+len(pods))
	for _, row := range rows {
		targets[row.UID] = activityTarget{scope: row.Owner, kind: activityJobKind, name: row.Name, version: "batch/v1",
			dispatch: eventDispatch{JobName: row.Name, JobUID: row.UID}}
	}
	for i := range pods {
		pod := &pods[i]
		parent := metav1.GetControllerOf(pod)
		if parent == nil || parent.Kind != activityJobKind || pod.UID == "" || parent.APIVersion != "" && parent.APIVersion != "batch/v1" {
			continue
		}
		target, ok := targets[string(parent.UID)]
		if !ok || target.kind != activityJobKind || target.name != parent.Name {
			continue
		}
		target.kind, target.name, target.version, target.pod = "Pod", pod.Name, "v1", pod
		target.dispatch.PodName, target.dispatch.PodUID = pod.Name, string(pod.UID)
		targets[string(pod.UID)] = target
	}
	return targets
}

func eventContainer(pod *corev1.Pod, fieldPath string) string {
	if pod == nil || fieldPath == "" {
		return ""
	}
	for _, c := range pod.Spec.Containers {
		if fieldPath == "spec.containers{"+c.Name+"}" {
			return c.Name
		}
	}
	for _, c := range pod.Spec.InitContainers {
		if fieldPath == "spec.initContainers{"+c.Name+"}" {
			return c.Name
		}
	}
	return ""
}

func projectActivity(members map[string]dispatchOwner, events []corev1.Event, targets map[string]activityTarget) []activityRow {
	rows := make([]activityRow, 0)
	for _, event := range events {
		ref := event.InvolvedObject
		if event.UID == "" || ref.UID == "" || ref.Namespace != event.Namespace {
			continue
		}
		var dispatch *eventDispatch
		scope, ok := members[string(ref.UID)]
		if target, found := targets[string(ref.UID)]; found {
			if target.kind != ref.Kind || target.name != ref.Name || target.version != ref.APIVersion {
				continue
			}
			scope = target.scope
			target.dispatch.Container = eventContainer(target.pod, ref.FieldPath)
			dispatch = &target.dispatch
		} else if !ok || scope.Kind != ref.Kind || scope.Name != ref.Name {
			continue
		}
		stamp := event.LastTimestamp
		if event.Series != nil {
			stamp = metav1.NewTime(event.Series.LastObservedTime.Time)
		} else if stamp.IsZero() && !event.EventTime.IsZero() {
			stamp = metav1.NewTime(event.EventTime.Time)
		}
		if stamp.IsZero() {
			stamp = event.CreationTimestamp
		}
		count := event.Count
		if event.Series != nil {
			count = event.Series.Count
		}
		if count < 1 {
			count = 1
		}
		source := event.ReportingController
		if source == "" {
			source = event.Source.Component
		}
		message := event.Message
		if len(message) > 4096 {
			message = message[:4096] + "…"
		}
		rows = append(rows, activityRow{Dispatch: dispatch, UID: string(event.UID), Scope: scope, Reason: event.Reason, Message: message, Type: event.Type, Source: source, Count: count, Time: stamp})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Time.Equal(&rows[j].Time) {
			return rows[i].UID < rows[j].UID
		}
		return rows[j].Time.Before(&rows[i].Time)
	})
	if len(rows) > 500 {
		rows = rows[:500]
	}
	return rows
}
