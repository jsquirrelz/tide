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

package controller

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeCompletionStopsLateUnknownWork(t *testing.T) {
	t.Parallel()
	for _, unbound := range []bool{false, true} {
		t.Run(map[bool]string{false: "bound", true: "unbound"}[unbound], func(t *testing.T) {
			t.Parallel()
			r, p, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			if err := r.Delete(ctx, job); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if unbound {
				s.Status.VerificationExecution.JobUID = ""
				s.Status.VerificationExecution.State = stageExecutionRequested
				if err := r.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, request); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if !s.Status.VerificationExecution.Settled || s.Status.VerificationExecution.State != stageExecutionUnknown {
				t.Fatal("missing original Job was not conservatively settled")
			}
			receipt := s.Status.VerificationExecution.DeepCopy()
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			spent := p.Status.Budget.CostSpentCents
			// Recover the same original Job incarnation; no credential is renewed.
			job.ResourceVersion = ""
			job.Status = batchv1.JobStatus{Active: 1}
			if err := r.Create(ctx, job); err != nil {
				t.Fatal(err)
			}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "late-outcome-pod", UID: types.UID("late-pod"), OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			if err := r.Create(ctx, pod); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := r.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}); !apierrors.IsNotFound(err) {
				t.Fatalf("late Job remains: %v", err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}); !apierrors.IsNotFound(err) {
				t.Fatalf("late Pod remains: %v", err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || p.Status.Budget.CostSpentCents != spent {
				t.Fatal("late work rewound Unknown or charged twice")
			}
		})
	}
}

func TestStageOutcomeCompletionStopsDeletingStartedWork(t *testing.T) {
	t.Parallel()
	r, p, s, job := terminalSyntheticOutcome(t)
	ctx := context.Background()
	job.Status = batchv1.JobStatus{Active: 1}
	if err := r.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}); !apierrors.IsNotFound(err) {
		t.Fatalf("deleting Stage did not stop own Job: %v", err)
	}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	if !s.Status.VerificationExecution.Settled || s.Status.VerificationExecution.State != stageExecutionUnknown || len(s.Finalizers) == 0 {
		t.Fatal("deletion lost protected uncertain settlement")
	}
}
