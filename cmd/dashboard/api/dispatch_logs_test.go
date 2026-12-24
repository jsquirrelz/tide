/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package api

import (
	"context"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr/testr"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestDispatchLogsExactSourceAndReplacementRace(t *testing.T) {
	for _, tc := range []struct {
		name, key, value string
		replace          bool
		wantOpen         bool
	}{{name: "valid", wantOpen: true}, {name: "wrong project", key: "projectUid", value: "old"}, {name: "wrong job", key: "jobUid", value: "old"}, {name: "wrong pod", key: "podUid", value: "old"}, {name: "wrong container", key: "container", value: "missing"}, {name: "replacement during open", replace: true, wantOpen: true}} {
		t.Run(tc.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1alpha3.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			_ = corev1.AddToScheme(scheme)
			project := newProject("p", "ns", "Running")
			project.UID = "p-id"
			control := true
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "j", Namespace: "ns", UID: "j-id", OwnerReferences: []metav1.OwnerReference{{Kind: "Project", Name: "p", UID: project.UID, Controller: &control}}}}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "pod", Namespace: "ns", UID: "pod-id", OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "j", UID: job.UID, Controller: &control}}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "reporter"}}}}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, job, pod).Build()
			opened := false
			logs := NewLogsHandler(c, nil, testr.New(t), WithStreamOpener(func(ctx context.Context, _ kubernetes.Interface, ns, name string, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
				opened = true
				if ns != "ns" || name != "pod" || opts.Container != "reporter" {
					t.Errorf("wrong opened source: %s/%s %+v", ns, name, opts)
				}
				if tc.replace {
					replacement := pod.DeepCopy()
					replacement.UID = "replacement"
					if err := c.Update(ctx, replacement); err != nil {
						t.Fatal(err)
					}
				}
				return io.NopCloser(strings.NewReader("2026-09-14T00:00:00Z exact source\n")), nil
			}))
			h := &DispatchLogsHandler{Inventory: &DispatchesHandler{Client: c}, Logs: logs}
			router := chi.NewRouter()
			router.Get("/projects/{name}/dispatch-log", h.ServeHTTP)
			q := url.Values{"namespace": {"ns"}, "projectUid": {"p-id"}, "job": {"j"}, "jobUid": {"j-id"}, "pod": {"pod"}, "podUid": {"pod-id"}, "container": {"reporter"}}
			if tc.key != "" {
				q.Set(tc.key, tc.value)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/p/dispatch-log?"+q.Encode(), nil))
			if opened != tc.wantOpen {
				t.Errorf("opened=%v want %v", opened, tc.wantOpen)
			}
			if tc.name == "valid" {
				if !strings.Contains(w.Body.String(), "exact source") || !strings.Contains(w.Body.String(), "event: ended") {
					t.Fatalf("missing data/EOF: %s", w.Body.String())
				}
			} else if strings.Contains(w.Body.String(), "exact source") || !strings.Contains(w.Body.String(), "event: source-error") {
				t.Fatalf("unsafe or missing error: %s", w.Body.String())
			}
		})
	}
}
