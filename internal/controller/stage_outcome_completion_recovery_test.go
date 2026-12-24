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

	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeCompletionMissingAndUnbound(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"invalid transport", "missing transport", "missing Job", "unbound terminal", "unbound absent"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, p, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			r.OutcomeDispatchEnabled = false
			path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")
			if mode == "invalid transport" {
				if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if mode != "unbound terminal" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "missing Job" || mode == "unbound absent" {
				if err := r.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "unbound terminal" || mode == "unbound absent" {
				s.Status.VerificationExecution.JobUID = ""
				s.Status.VerificationExecution.State = stageExecutionRequested
				if err := r.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			spent := p.Status.Budget.CostSpentCents
			for range 3 {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			e := s.Status.VerificationExecution
			cost := int64(10)
			if mode == "unbound terminal" {
				cost = 13
			}
			if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != cost || p.Status.Budget.CostSpentCents != spent+cost || p.Status.Budget.PendingUsage != nil {
				t.Fatal("recovery lacked one exact conservative debit")
			}
			if mode == "missing Job" || mode == "unbound absent" {
				if e.State != stageExecutionUnknown || e.Output != nil {
					t.Fatal("absence fabricated transport or success")
				}
			} else if e.State != stageExecutionFailed || e.Output == nil {
				t.Fatal("terminal recovery lacked failed output")
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStageOutcomeCompletionWaitsForStoppedWork(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"active count", "live Pod", "ambiguous Pod", "conflicting Pod labels", "nonterminal Job"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, p, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			before := s.Status.VerificationExecution.DeepCopy()
			if mode == "active count" || mode == "nonterminal Job" {
				if mode == "active count" {
					job.Status.Active = 1
				} else {
					job.Status.Conditions = nil
				}
				if err := r.Status().Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			} else {
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "synthetic-outcome-pod", UID: types.UID("synthetic-pod"), OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if mode == "ambiguous Pod" {
					pod.OwnerReferences[0].UID = "another-job"
				}
				if mode == "conflicting Pod labels" {
					pod.Labels = map[string]string{"controller-uid": "another-job"}
					pod.Status.Phase = corev1.PodSucceeded
				}
				if err := r.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)})
			if (mode == "ambiguous Pod" || mode == "conflicting Pod labels") && err == nil {
				t.Fatal("ambiguous ownership was not held")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, s.Status.VerificationExecution) || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
				t.Fatal("active or ambiguous work changed output or accounting")
			}
			if p.Annotations[budget.StageBypassClaimAnnotation] != "" {
				t.Fatal("completion consumed an admission grant")
			}
		})
	}
}
