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
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// These are complete public reconciliation rejection controls, not happy
// dispatch measurements. The fixture retains real native input and immutable
// accounting archives, but its API, Job and original clocks are synthetic.
// Unavailable containing admission must never renew an expired execution.
func TestStageTaskCompleteAdmissionNativeWork(t *testing.T) {
	t.Parallel()
	for range 3 {
		r, api, task, project, job, repo := stageTaskExpiryFixture(t)
		r.Scheme = api.Scheme()
		r.StageTaskDispatchEnabled = true
		original := task.Status.StageExecution.DeepCopy()
		for range 4 {
			if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}); err != nil {
				t.Fatal(err)
			}
			if err := api.Get(context.Background(), client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
		}
		e := task.Status.StageExecution
		if e.State != stageExecutionUnknown || !e.Settled || e.FinishedAt == nil || e.Output != nil || e.ID != original.ID || e.JobUID != original.JobUID || !e.RequestedAt.Equal(&original.RequestedAt) {
			t.Fatal("public expired execution changed original authority or escaped conservative recovery")
		}
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(job), &batchv1.Job{}); !apierrors.IsNotFound(err) {
			t.Fatal("original expired Job remains", err)
		}
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 250 || project.Status.Budget.PendingUsage != nil {
			t.Fatal("public recovery lost exact original charge", err)
		}
		_, archive, err := stageadmission.ReadTaskSettlement(context.Background(), repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, e.ID)
		if err != nil || !reflect.DeepEqual(archive.Execution, *e) || r.Deps.Reservations.ReservedFor(e.ID) != 0 {
			t.Fatal("public recovery lost immutable native accounting authority", err)
		}
	}
}

// Historical data is never rewritten into a currently valid dispatch. The
// diagnostic key is deliberately unrelated to the original signing key.
// VerifyFor rejects expired validity before verifying the MAC; this test proves
// rejection and does not authenticate the captured signature.
func TestStageTaskCompleteAdmissionCapturedOriginalTokenRejection(t *testing.T) {
	t.Parallel()
	path := os.Getenv("TIDE_COMPLETE_ORIGINAL_CAPTURES")
	if path == "" {
		t.Skip("genuine private capture replay is opt-in")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var captures []struct{ Snapshot, Repository, TaskUID, JobUID, Role string }
	if err := json.Unmarshal(raw, &captures); err != nil {
		t.Fatal(err)
	}
	if len(captures) != 3 {
		t.Fatal("expected two original executors and one original check")
	}
	for _, capture := range captures {
		t.Run(capture.Role+"-"+capture.JobUID, func(t *testing.T) {
			for range 3 {
				raw, err := os.ReadFile(filepath.Clean(capture.Snapshot))
				if err != nil {
					t.Fatal(err)
				}
				var snapshot struct{ Items []json.RawMessage }
				if err := json.Unmarshal(raw, &snapshot); err != nil {
					t.Fatal(err)
				}
				var task *tidev1.Task
				var job *batchv1.Job
				for _, item := range snapshot.Items {
					var identity struct {
						Kind     string
						Metadata struct{ UID string }
					}
					if err := json.Unmarshal(item, &identity); err != nil {
						t.Fatal(err)
					}
					if identity.Kind == "Task" && identity.Metadata.UID == capture.TaskUID {
						task = &tidev1.Task{}
						if err := json.Unmarshal(item, task); err != nil {
							t.Fatal(err)
						}
					}
					if identity.Kind == stageAccountingJobKind && identity.Metadata.UID == capture.JobUID {
						job = &batchv1.Job{}
						if err := json.Unmarshal(item, job); err != nil {
							t.Fatal(err)
						}
					}
				}
				if task == nil || job == nil {
					t.Fatal("original capture identity unavailable")
				}
				repo, err := gogit.PlainOpen(filepath.Clean(capture.Repository))
				if err != nil {
					t.Fatal(err)
				}
				r := &TaskReconciler{Deps: TaskReconcilerDeps{SigningKey: []byte(strings.Repeat("unrelated-diagnostic-key", 2))}}
				if capture.Role == "executor" {
					input, readErr := stageadmission.ReadTaskExecutionInput(context.Background(), repo, task)
					if readErr != nil {
						t.Fatal(readErr)
					}
					err = r.checkStageTaskJobToken(task, input, job)
				} else {
					input, readErr := stageadmission.ReadTaskCheckExecutionInput(context.Background(), repo, task)
					if readErr != nil {
						t.Fatal(readErr)
					}
					err = r.checkStageTaskCheckJobToken(task, input, job)
				}
				if err == nil || !strings.Contains(err.Error(), "expired") {
					t.Fatal("historical transport did not reject at current original validity boundary", err)
				}
			}
		})
	}
}

func TestStageTaskCheckCompleteAdmissionNativeWork(t *testing.T) {
	t.Parallel()
	for range 3 {
		f := newStageTaskCheckCompletionFixture(t, false, "running")
		f.r.Scheme = f.api.Scheme()
		// This cleanup-only fixture has no configured worker or current
		// containing admission. Disabled dispatch leaves original completion
		// reachable; it does not stand in for a valid happy dispatch control.
		f.r.StageTaskDispatchEnabled = false
		e := f.task.Status.StageCheckExecution
		job := suspendedStageTaskCheckTestJob(f.task)
		job.UID = "original-complete-diagnostic-check"
		job.Labels["tideproject.k8s/estimated-cost"] = "100"
		if err := f.api.Create(context.Background(), job); err != nil {
			t.Fatal(err)
		}
		e.JobUID, e.State = string(job.UID), stageExecutionRunning
		if err := f.api.Status().Update(context.Background(), f.task); err != nil {
			t.Fatal(err)
		}
		original, executor := e.DeepCopy(), f.task.Status.StageExecution.DeepCopy()
		f.r.Deps.Reservations.ReserveNonExecutorForProject(f.project, e.ID, 100)
		for range 4 {
			// Once original completion is settled, a later reconciliation may
			// independently attempt another check. That is a different callback
			// boundary, not part of this original expiry recovery control.
			if f.task.Status.StageCheckExecution.State == stageExecutionUnknown && f.task.Status.StageCheckExecution.Settled {
				break
			}
			if _, err := f.r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)}); err != nil {
				t.Fatal(err)
			}
			if err := f.api.Get(context.Background(), client.ObjectKeyFromObject(f.task), f.task); err != nil {
				t.Fatal(err)
			}
		}
		e = f.task.Status.StageCheckExecution
		if e.State != stageExecutionUnknown || !e.Settled || e.Output != nil || e.ID != original.ID || e.JobUID != original.JobUID || !e.RequestedAt.Equal(&original.RequestedAt) || !reflect.DeepEqual(f.task.Status.StageExecution, executor) {
			t.Fatal("public check recovery changed original authority")
		}
		if err := f.api.Get(context.Background(), client.ObjectKeyFromObject(job), &batchv1.Job{}); !apierrors.IsNotFound(err) {
			t.Fatal("expired check remains", err)
		}
		if err := f.api.Get(context.Background(), client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 137 || f.project.Status.Budget.PendingUsage != nil {
			t.Fatal("public check recovery lost exact debit", err)
		}
		_, archive, err := stageadmission.ReadTaskCheckSettlement(context.Background(), f.repo, f.task.Namespace, *f.task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: f.task.Name, UID: string(f.task.UID)}, e.ID)
		if err != nil || !reflect.DeepEqual(archive.Execution, *e) || f.r.Deps.Reservations.TotalReservedForProject(f.project) != 0 {
			t.Fatal("public check recovery lost native accounting authority", err)
		}
		if !containsAccountingFinalizer(f.task.Finalizers) {
			t.Fatal("check recovery removed accounting protection")
		}
	}
}

func containsAccountingFinalizer(finalizers []string) bool {
	return slices.Contains(finalizers, budget.StageTaskAccountingFinalizer)
}
