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
	"errors"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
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
			for _, fault := range []string{"missing", "malformed", "missing_usage", "tally_failed", "tally_lost", "transport", "mixed_missing", "mixed_malformed", "mixed_missing_usage", "mixed_tally_failed", "mixed_tally_lost", "mixed_transport", "mixed_old_attempt", "mixed_bad_outcome", "mixed_quorum_missing", "mixed_config_removed"} {
				if strings.HasPrefix(fault, "mixed_") && role != "panel" {
					continue
				}
				t.Run(fmt.Sprintf("%s/named=%v/%s", role, named, fault), func(t *testing.T) {
					ctx := context.Background()
					mixed := strings.HasPrefix(fault, "mixed_")
					injectedFault := strings.TrimPrefix(fault, "mixed_")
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
					estimate := int64(25 * seats)
					wantCost, wantTokens, wantUnknown := estimate, int64(0), int64(1)
					if mixed {
						wantCost, wantTokens = 225, 13
						if injectedFault == "bad_outcome" {
							wantCost, wantTokens, wantUnknown = 250, 18, 0
						}
					}
					jobs := make([]*batchv1.Job, seats)
					objects := []client.Object{project, task}
					for i := range seats {
						job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: kind, Project: project, Task: task, ParentObj: task,
							Level: "task", Attempt: 1, SignedToken: "fixture-token", EnvelopeInJSON: in, EstimatedCostCents: estimate,
							SubagentImage: "runtime:test", CredproxyImage: "proxy:test", ReadOnly: role != "executor"})
						if err != nil {
							t.Fatal(err)
						}
						if seats > 1 {
							job.Name += fmt.Sprintf("-seat%d", i)
							job.Labels["tideproject.k8s/verify-seat"] = strconv.Itoa(i)
						}
						job.UID = types.UID(fmt.Sprintf("missing-job-%d", i))
						job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}
						job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
						jobs[i] = job
						objects = append(objects, job)
						message := ""
						if injectedFault == "malformed" {
							message = "truncated receipt {"
						}
						if injectedFault == "missing_usage" {
							message = `{"exitCode":1}`
						}
						if mixed && (i < 2 || injectedFault == "old_attempt" || injectedFault == "bad_outcome") {
							usage := dispatch.Usage{EstimatedCostCents: 200, InputTokens: 7, OutputTokens: 3, CostSource: "fixture-reported"}
							switch i {
							case 1:
								usage.EstimatedCostCents, usage.InputTokens, usage.OutputTokens = 0, 2, 1
							case 2:
								usage.EstimatedCostCents, usage.InputTokens, usage.OutputTokens = 50, 4, 1
								if injectedFault == "old_attempt" {
									usage.EstimatedCostCents = 900
								}
							}
							if named {
								usage.EndpointName, usage.EndpointDigest = provider.Endpoint.Name, provider.Endpoint.Digest
							}
							out := map[string]any{"exitCode": 0, "usage": usage, "gateDecision": "APPROVED"}
							if i == 2 && injectedFault == "bad_outcome" {
								out["exitCode"] = "malformed"
							}
							encoded, err := json.Marshal(out)
							if err != nil {
								t.Fatal(err)
							}
							message = string(encoded)
						}
						if message != "" {
							labels := maps.Clone(job.Spec.Template.Labels)
							if seats > 1 {
								labels["tideproject.k8s/verify-seat"] = strconv.Itoa(i)
							}
							controlled := true
							pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: job.Name + "-pod", Namespace: job.Namespace,
								Labels: labels, Annotations: job.Spec.Template.Annotations,
								OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: &controlled}}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: podjob.ContainerNameSubagent,
								State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Message: message}}}}}}
							if mixed && i == 2 && injectedFault == "old_attempt" {
								pod.Labels["tideproject.k8s/attempt"] = "0"
								pod.OwnerReferences[0].UID = "old-attempt-job"
							}
							objects = append(objects, pod)
						}
					}
					base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).WithStatusSubresource(project, task, &batchv1.Job{}).Build()
					injected := false
					c := interceptor.NewClient(base, interceptor.Funcs{
						List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
							if _, ok := list.(*corev1.PodList); ok && injectedFault == "transport" && !injected {
								injected = true
								return apierrors.NewServiceUnavailable("fixture API unavailable")
							}
							return cl.List(ctx, list, opts...)
						},
						SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
							if p, ok := obj.(*tidev1.Project); ok && p.Status.Budget.CostSpentCents == wantCost && !injected && (injectedFault == "tally_failed" || injectedFault == "tally_lost") {
								injected = true
								if injectedFault == "tally_lost" {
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
					deps.Reservations.Reserve(string(task.UID), estimate)
					if seats > 1 {
						strategy := dispatch.ReducePanelStrategyDominance
						if injectedFault == "quorum_missing" {
							strategy = dispatch.ReducePanelStrategyQuorum
						}
						deps.VerifyDefaults.Levels = map[string]dispatch.LevelVerifyDefault{"task": {Panel: &dispatch.VerifyPanel{K: seats, Reduce: dispatch.VerifyPanelReduce{Strategy: strategy, MinSuccess: 2}}}}
					}
					if role != "executor" {
						panel := dispatch.VerifyPanel{K: seats, Reduce: dispatch.VerifyPanelReduce{Strategy: dispatch.ReducePanelStrategyDominance, MinSuccess: 1}}
						if seats > 1 {
							panel = *deps.VerifyDefaults.Levels["task"].Panel
							panel.Seats = make([]dispatch.VerifyPanelSeat, seats)
						}
						pin, err := json.Marshal(map[string]any{"sourceUID": string(task.UID), "projectUID": string(project.UID), "attempt": task.Status.Attempt, "panel": panel})
						if err != nil {
							t.Fatal(err)
						}
						if task.Annotations == nil {
							task.Annotations = map[string]string{}
						}
						task.Annotations["tideproject.k8s/verifier-cohort"] = string(pin)
						if err := base.Update(ctx, task); err != nil {
							t.Fatal(err)
						}
					}
					if injectedFault == "config_removed" {
						deps.VerifyDefaults.Levels = nil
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
					if injectedFault == "tally_failed" || injectedFault == "tally_lost" || injectedFault == "transport" {
						if err == nil || !injected || task.Status.Phase != initialPhase || deps.Reservations.TotalReserved() != estimate {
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
					if role == "panel" && task.Status.Phase != tidev1.LevelPhaseVerifyHalted {
						t.Errorf("incomplete or malformed panel evidence was accepted: %s", task.Status.Phase)
					}
					b := project.Status.Budget
					if b.CostSpentCents != wantCost || b.UnknownCostDispatches != wantUnknown || b.TokensSpent != wantTokens || b.PendingUsage != nil || task.Status.LoopStatus.CostCents != wantCost || deps.Reservations.TotalReserved() != 0 {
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
	for _, scenario := range []string{"current", "replacement", "nonterminal", "previous_attempt", "wrong_project", "api_unavailable", "missing_project", "missing_source", "missing_attempt", "wrong_owner", "wrong_owner_kind", "noncontroller", "missing_uid", "missing_estimate", "wrong_role"} {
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
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			cached := fake.NewClientBuilder().WithScheme(scheme).WithObjects(job).Build()
			actual := job.DeepCopy()
			switch scenario {
			case "missing_project":
				delete(actual.Labels, "tideproject.k8s/project-uid")
			case "missing_source":
				delete(actual.Labels, "tideproject.k8s/task-uid")
			case "missing_attempt":
				delete(actual.Labels, "tideproject.k8s/attempt")
			case "wrong_owner":
				actual.OwnerReferences[0].UID = "other"
			case "wrong_owner_kind":
				actual.OwnerReferences[0].Kind = "Other"
			case "noncontroller":
				actual.OwnerReferences[0].Controller = nil
			case "missing_uid":
				actual.UID = ""
			case "missing_estimate":
				delete(actual.Labels, "tideproject.k8s/estimated-cost")
			case "wrong_role":
				actual.Labels["tideproject.k8s/role"] = "verifier"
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

func TestPanelCompletionRequiresOriginalJob(t *testing.T) {
	task := newRaceTask("panel-source", "panel-source")
	project := newRaceProject("project", 3)
	objects := make([]client.Object, 0, 3)
	for i := range 3 {
		objects = append(objects, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("seat-%d", i), Namespace: task.Namespace, Labels: map[string]string{"tideproject.k8s/task-uid": string(task.UID), "tideproject.k8s/role": "verifier", "tideproject.k8s/attempt": "1", "tideproject.k8s/verify-seat": strconv.Itoa(i), "tideproject.k8s/estimated-cost": "75"}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: podjob.ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: `{"exitCode":0,"gateDecision":"APPROVED","usage":{"estimatedCostCents":1}}`}}}}}})
	}
	c := fake.NewClientBuilder().WithScheme(fakeSchemeWithAll(t)).WithObjects(objects...).Build()
	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{EnvReader: &podjob.PodStatusEnvelopeReader{Client: c}, CompletionReader: c}}
	results, err := r.readTaskVerifierPanel(context.Background(), task, project, nil, 3)
	// The fence: unbound seat Pods must never become a consumable panel. The
	// classification: a nil original Job is authoritative absence — terminal
	// (handleMissingVerifierReceipt synthesizes and halts), never a retryable
	// error that wedges the Verifying Task behind exponential backoff.
	if err == nil || !errors.Is(err, podjob.ErrCompletionJobGone) || retryableReceiptRead(err) || len(results) != 0 {
		t.Fatalf("missing original Job produced consumable panel: %+v %v", results, err)
	}
}

// The 260912-jgn fix classified authoritative completion-Job absence as
// terminal at readBoundReceipt, but the designed fallback it unblocks then
// re-Gets the SAME absent Job to recover an estimate — and that NotFound was
// wrapped as a bare error, so retryableReceiptRead reclassified it retryable
// and the Task wedged in exactly the way the fix was meant to end. Only the
// caller-passed-nil arm actually reached the fallback; a deleted (rather than
// never-supplied) Job still wedged.
func TestMissingUsageDegradesWhenOriginalJobDeleted(t *testing.T) {
	for _, verifier := range []bool{false, true} {
		name := "executor"
		if verifier {
			name = "verifier"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: p.Namespace, UID: "task-uid"}}
			task.Status.Attempt = 1
			jobName := podjob.JobName(task.UID, 1)
			if verifier {
				jobName = podjob.VerifierJobName("task", string(task.UID), 1)
			}
			// The caller still holds the cached Job; the API no longer has it.
			gone := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: jobName, Namespace: p.Namespace, UID: "job-uid",
				Labels: map[string]string{"tideproject.k8s/estimated-cost": "999"}}}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, task).Build()
			r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: c}}

			usage, err := r.missingTaskCompletionUsage(ctx, task, p, gone, verifier, 1)
			if err != nil && retryableReceiptRead(err) {
				t.Fatalf("authoritative Job absence must not be retryable — that is the wedge: %v", err)
			}
			if err != nil {
				t.Fatalf("fallback must degrade, not error: %v", err)
			}
			if !usage.CostUnknown {
				t.Errorf("a gone Job cannot prove usage; want CostUnknown, got %+v", usage)
			}
			if usage.EstimatedCostCents != 0 {
				t.Errorf("stale cached label must not supply the debit, got %d", usage.EstimatedCostCents)
			}
		})
	}
}
