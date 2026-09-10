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
	"fmt"
	"maps"
	"os"
	"strconv"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// The shipped Pod reader has no receipt because the completed Job's Pods are
// absent. The Job itself still carries the original dispatch estimate/profile.
func TestTaskMissingReceiptSettlement(t *testing.T) {
	for _, role := range []string{"executor", "verifier", "panel"} {
		for _, named := range []bool{false, true} {
			for _, fault := range []string{"missing", "malformed", "missing_usage", "tally_failed", "tally_lost", "transport"} {
				t.Run(fmt.Sprintf("%s/named=%v/%s", role, named, fault), func(t *testing.T) {
					ctx := context.Background()
					scheme := fakeSchemeWithAll(t)
					project := newRaceProject("missing-project", 3)
					project.Namespace, project.UID = "test", "missing-project-uid"
					task := newRaceTask("missing-task-uid", "missing-task")
					task.Namespace = project.Namespace
					task.Status.Attempt = 1
					task.Status.Phase = tidev1.LevelPhaseRunning
					kind := podjob.JobKindExecutor
					if role != "executor" {
						kind = podjob.JobKindVerifier
						task.Status.Phase = tidev1.LevelPhaseVerifying
					}
					initialPhase := task.Status.Phase
					var provider dispatch.ProviderSpec
					if named {
						raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
						if err != nil {
							t.Fatal(err)
						}
						if err := json.Unmarshal(raw, &provider); err != nil {
							t.Fatal(err)
						}
					}
					in, err := json.Marshal(dispatch.EnvelopeIn{Provider: provider, SignedToken: "fixture-token", TaskUID: string(task.UID)})
					if err != nil {
						t.Fatal(err)
					}
					seats := 1
					if role == "panel" {
						seats = 3
					}
					// Panels stamp their entire shared reservation on each seat;
					// recovery must not debit that full amount once per seat.
					wantCost := int64(25 * seats)
					jobs := make([]*batchv1.Job, seats)
					objects := []client.Object{project, task}
					for i := range seats {
						job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: kind, Project: project, Task: task, ParentObj: task,
							Level: "task", Attempt: 1, SignedToken: "fixture-token", EnvelopeInJSON: in, EstimatedCostCents: wantCost,
							SubagentImage: "runtime:test", CredproxyImage: "proxy:test", ReadOnly: role != "executor"})
						if err != nil {
							t.Fatal(err)
						}
						if seats > 1 {
							job.Name += fmt.Sprintf("-seat%d", i)
						}
						job.UID = types.UID(fmt.Sprintf("missing-job-%d", i))
						job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
						jobs[i] = job
						objects = append(objects, job)
						if fault == "malformed" || fault == "missing_usage" {
							message := "truncated receipt {"
							if fault == "missing_usage" {
								message = `{"exitCode":1}`
							}
							labels := maps.Clone(job.Spec.Template.Labels)
							if seats > 1 {
								labels["tideproject.k8s/verify-seat"] = strconv.Itoa(i)
							}
							objects = append(objects, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: job.Name + "-pod", Namespace: job.Namespace,
								Labels: labels, Annotations: job.Spec.Template.Annotations}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: podjob.ContainerNameSubagent,
								State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Message: message}}}}}})
						}
					}
					base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).WithStatusSubresource(project, task, &batchv1.Job{}).Build()
					injected := false
					c := interceptor.NewClient(base, interceptor.Funcs{
						List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
							if _, ok := list.(*corev1.PodList); ok && fault == "transport" && !injected {
								injected = true
								return apierrors.NewServiceUnavailable("fixture API unavailable")
							}
							return cl.List(ctx, list, opts...)
						},
						SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
							if p, ok := obj.(*tidev1.Project); ok && p.Status.Budget.CostSpentCents == wantCost && !injected && (fault == "tally_failed" || fault == "tally_lost") {
								injected = true
								if fault == "tally_lost" {
									if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
										return err
									}
								}
								return fmt.Errorf("fixture interrupted unknown-cost settlement")
							}
							return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
						},
					})
					deps := newRaceReconcilerDeps()
					deps.EnvReader = &podjob.PodStatusEnvelopeReader{Client: c}
					deps.CompletionReader = c
					deps.Reservations = budget.NewReservationStore()
					deps.Reservations.Reserve(string(task.UID), wantCost)
					if seats > 1 {
						deps.VerifyDefaults.Levels = map[string]dispatch.LevelVerifyDefault{"task": {Panel: &dispatch.VerifyPanel{K: seats}}}
					}
					r := &TaskReconciler{Client: c, Scheme: scheme, Deps: deps}
					complete := func() error {
						if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
							return err
						}
						if role == "executor" {
							_, err := r.handleJobCompletion(ctx, task, project, jobs[0])
							return err
						}
						_, err := r.handleVerifierCompletion(ctx, task, project, jobs[0])
						return err
					}
					err = complete()
					if fault == "tally_failed" || fault == "tally_lost" || fault == "transport" {
						if err == nil || !injected || task.Status.Phase != initialPhase || deps.Reservations.TotalReserved() != wantCost {
							t.Errorf("uncertain completion escaped: err=%v injected=%v phase=%s reserved=%d", err, injected, task.Status.Phase, deps.Reservations.TotalReserved())
						}
					} else if err != nil {
						t.Fatal(err)
					}
					for range 2 {
						if err := complete(); err != nil {
							t.Fatal(err)
						}
					}
					if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
						t.Fatal(err)
					}
					b := project.Status.Budget
					if b.CostSpentCents != wantCost || b.UnknownCostDispatches != 1 || b.TokensSpent != 0 || b.PendingUsage != nil || task.Status.LoopStatus.CostCents != wantCost || deps.Reservations.TotalReserved() != 0 {
						t.Errorf("missing receipt lost its one conservative debit: budget=%+v leaf=%d reserved=%d", b, task.Status.LoopStatus.CostCents, deps.Reservations.TotalReserved())
					}
				})
			}
		}
	}
}

// The completion snapshot can outlive the Job. Recovery must use an uncached
// read and reject a replacement, a still-running Job, or a different attempt.
func TestMissingReceiptUsesAuthoritativeJobIdentity(t *testing.T) {
	for _, scenario := range []string{"current", "replacement", "nonterminal", "previous_attempt", "wrong_project", "api_unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := fakeSchemeWithAll(t)
			project := newRaceProject("identity-project", 3)
			project.UID = "identity-project-uid"
			task := newRaceTask("identity-task-uid", "identity-task")
			task.Namespace = project.Namespace
			task.Status.Attempt = 1
			job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: podjob.JobKindExecutor, Project: project, Task: task, Attempt: 1, EstimatedCostCents: 25})
			if err != nil {
				t.Fatal(err)
			}
			job.UID = "original-job-uid"
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			cached := fake.NewClientBuilder().WithScheme(scheme).WithObjects(job).Build()
			actual := job.DeepCopy()
			switch scenario {
			case "replacement":
				actual.UID = "replacement-job-uid"
			case "nonterminal":
				actual.Status.Conditions = nil
			case "previous_attempt":
				task.Status.Attempt = 2
			case "wrong_project":
				actual.Labels["tideproject.k8s/project-uid"] = "other-project-uid"
			}
			api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(actual).Build()
			reader := interceptor.NewClient(api, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if scenario == "api_unavailable" {
					return apierrors.NewServiceUnavailable("fixture API unavailable")
				}
				return c.Get(ctx, key, obj, opts...)
			}})
			r := &TaskReconciler{Client: cached, Deps: TaskReconcilerDeps{CompletionReader: reader}}
			u, err := r.missingTaskCompletionUsage(context.Background(), task, project, job, false, 1)
			if scenario == "current" {
				if err != nil || !u.CostUnknown || u.EstimatedCostCents != 25 {
					t.Fatalf("original reservation was not recovered: usage=%+v err=%v", u, err)
				}
			} else if err == nil {
				t.Fatal("stale completion escaped the authoritative Job fence")
			}
		})
	}
}
