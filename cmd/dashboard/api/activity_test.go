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
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestProjectActivityImmutableScopeAndOccurrenceTime(t *testing.T) {
	members := map[string]dispatchOwner{"task-new": {Kind: "Task", Name: "task", UID: "task-new"}}
	first := metav1.NewTime(time.Unix(10, 0))
	last := metav1.NewTime(time.Unix(20, 0))
	event := corev1.Event{ObjectMeta: metav1.ObjectMeta{UID: "event-1"}, InvolvedObject: corev1.ObjectReference{Kind: "Task", Name: "task", UID: "task-new"}, Reason: "DispatchHeld", Message: "awaiting approval", Count: 3, EventTime: metav1.NewMicroTime(first.Time), LastTimestamp: last}
	old := event.DeepCopy()
	old.UID = "event-old"
	old.InvolvedObject.UID = "task-old"
	mismatch := event.DeepCopy()
	mismatch.UID = "event-wrong-kind"
	mismatch.InvolvedObject.Kind = "Plan"
	rows := projectActivity(members, []corev1.Event{event, *old, *mismatch}, nil)
	if len(rows) != 1 || rows[0].UID != "event-1" || rows[0].Count != 3 || !rows[0].Time.Equal(&last) {
		t.Fatalf("incorrect retained activity: %+v", rows)
	}
	event.Series = &corev1.EventSeries{Count: 5, LastObservedTime: metav1.NewMicroTime(time.Unix(30, 0))}
	rows = projectActivity(members, []corev1.Event{event}, nil)
	if rows[0].Count != 5 || rows[0].Time.Unix() != 30 {
		t.Fatalf("series occurrence lost: %+v", rows)
	}
}

func TestActivityBindsOnlyTheOriginalDispatch(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	p := newProject("p", "ns", "Running")
	p.UID = "p-current"
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "ns", UID: "job-new",
		OwnerReferences: []metav1.OwnerReference{{Kind: "Project", Name: p.Name, UID: p.UID, Controller: new(true)}},
		Labels:          map[string]string{"tideproject.k8s/role": "planner"}}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "worker", Namespace: "ns", UID: "pod-new",
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "subagent"}, {Name: "reporter"}}}}
	makeEvent := func(id string, ref corev1.ObjectReference) *corev1.Event {
		return &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: "ns", UID: types.UID(id)}, InvolvedObject: ref, Reason: "Started"}
	}
	ref := corev1.ObjectReference{Namespace: "ns", APIVersion: "v1", Kind: "Pod", Name: pod.Name, UID: pod.UID, FieldPath: "spec.containers{subagent}"}
	jobRef := corev1.ObjectReference{Namespace: "ns", APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID}
	old, foreign, changed := ref, ref, ref
	old.UID, foreign.Namespace, changed.Name = "pod-old", "other", "renamed"
	cli := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, job, pod, makeEvent("worker-event", ref), makeEvent("job-event", jobRef), makeEvent("replaced", old), makeEvent("foreign", foreign), makeEvent("changed", changed)).Build()
	h := &DispatchesHandler{Client: cli}
	router := chi.NewRouter()
	router.Get("/projects/{name}/activity", h.GetActivity)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/p/activity?namespace=ns&projectUid=p-current", nil))
	var result struct {
		Events []struct {
			UID      string
			Scope    dispatchOwner
			Dispatch struct{ JobUID, JobName, PodUID, PodName, Container string }
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Events) != 2 {
		t.Fatalf("wrong activity inventory: %d %s", w.Code, w.Body.String())
	}
	for _, event := range result.Events {
		d := event.Dispatch
		if event.Scope.UID != "p-current" || d.JobUID != "job-new" || d.JobName != "plan" {
			t.Fatal("unbound activity", event)
		}
		switch event.UID {
		case "worker-event":
			if d.PodUID != "pod-new" || d.PodName != "worker" || d.Container != "subagent" {
				t.Fatal("wrong Pod source", d)
			}
		case "job-event":
			if d.PodUID != "" || d.Container != "" {
				t.Fatal("inferred a Pod from a Job event")
			}
		default:
			t.Fatal("reassigned an unrelated event", event)
		}
	}
}

func TestActivityRequiresExactContainerFieldPath(t *testing.T) {
	pod := &corev1.Pod{Spec: corev1.PodSpec{
		InitContainers: []corev1.Container{{Name: "prepare"}},
		Containers:     []corev1.Container{{Name: "subagent"}, {Name: "reporter"}},
	}}
	for field, want := range map[string]string{
		"spec.containers{subagent}":     "subagent",
		"spec.containers{reporter}":     "reporter",
		"spec.initContainers{prepare}":  "prepare",
		"spec.initContainers{subagent}": "",
		"spec.containers{prepare}":      "",
		"spec.containers{absent}":       "",
		"":                              "",
	} {
		if got := eventContainer(pod, field); got != want {
			t.Errorf("source for %q = %q, want %q", field, got, want)
		}
	}
}
