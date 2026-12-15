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
	"errors"
	"fmt"
	"slices"
	"testing"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestReduceReceiptCompleteness(t *testing.T) {
	for _, family := range []string{"filter", "tournament"} {
		for _, scenario := range []string{"valid", "missing_verdict", "malformed_verdict", "missing_pod", "old_pod", "job_read_failure", "pod_read_failure", "wrong_project", "wrong_candidate", "wrong_reduce", "nonterminal_job", "missing_job", "duplicate_pod", "known_zero", "valid_dissent"} {
			t.Run(family+"/"+scenario, func(t *testing.T) {
				project := newFilterTestProject("receipts-project")
				reduce := newFilterReduceFixture("receipts-reduce", 1)
				candidate := newFilterCandidateFixture("receipts-candidate", 0)
				candidate.Labels[owner.LabelTidepoolGroup] = reduce.Name
				objects := []client.Object{project, reduce, candidate}
				seats := 1
				if family == "tournament" {
					seats = 3
				}
				for i := 0; i < seats; i++ {
					name := podjob.VerifierJobName(filterVerifierJobLevel, string(candidate.UID), 1)
					if family == "tournament" {
						name = tournamentPanelSeatJobName(string(candidate.UID), i)
					}
					controlled := true
					labels := map[string]string{"tideproject.k8s/task-uid": string(candidate.UID), "tideproject.k8s/project-uid": string(project.UID), "tideproject.k8s/role": "verifier", "tideproject.k8s/estimated-cost": "25", owner.LabelAttempt: "1", owner.LabelFilterVerifier: "true", owner.LabelVerifySeat: fmt.Sprint(i)}
					job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: candidate.Namespace, UID: types.UID(fmt.Sprintf("job-%d", i)), Labels: labels, OwnerReferences: []metav1.OwnerReference{{APIVersion: tide.GroupVersion.String(), Kind: "Task", Name: reduce.Name, UID: reduce.UID, Controller: &controlled}}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
					if i == 0 {
						switch scenario {
						case "wrong_project":
							job.Labels["tideproject.k8s/project-uid"] = "other"
						case "wrong_candidate":
							job.Labels["tideproject.k8s/task-uid"] = "other"
						case "wrong_reduce":
							job.OwnerReferences[0].UID = "old-reduce"
						case "nonterminal_job":
							job.Status.Conditions = nil
						case "missing_job":
							continue
						}
					}
					objects = append(objects, job)
					message := `{"exitCode":0,"verdict":{"verdict":"APPROVED"},"usage":{"estimatedCostCents":200,"inputTokens":10}}`
					if i == 0 {
						switch scenario {
						case "known_zero":
							message = `{"exitCode":0,"verdict":{"verdict":"APPROVED"},"usage":{"estimatedCostCents":0,"inputTokens":3}}`
						case "valid_dissent":
							message = `{"exitCode":0,"verdict":{"verdict":"BLOCKED"},"usage":{"estimatedCostCents":200,"inputTokens":10}}`
						case "missing_pod":
							continue
						case "missing_verdict":
							message = `{"exitCode":0,"usage":{"estimatedCostCents":200,"inputTokens":10}}`
						case "malformed_verdict":
							message = `{"exitCode":0,"verdict":42,"usage":{"estimatedCostCents":200,"inputTokens":10}}`
						}
					}
					pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name + "-pod", Namespace: job.Namespace, Labels: labels, OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: name, UID: job.UID, Controller: &controlled}}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: podjob.ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: message}}}}}}
					if i == 0 && scenario == "old_pod" {
						pod.OwnerReferences[0].UID = "previous-job"
					}
					objects = append(objects, pod)
					if i == 0 && scenario == "duplicate_pod" {
						duplicate := pod.DeepCopy()
						duplicate.Name += "-duplicate"
						objects = append(objects, duplicate)
					}
				}
				c := fake.NewClientBuilder().WithScheme(fakeSchemeWithAll(t)).WithObjects(objects...).Build()
				faulted := interceptor.NewClient(c, interceptor.Funcs{
					Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						if _, ok := obj.(*batchv1.Job); ok && scenario == "job_read_failure" {
							return context.DeadlineExceeded
						}
						return cl.Get(ctx, key, obj, opts...)
					},
					List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
						if scenario == "pod_read_failure" {
							return context.DeadlineExceeded
						}
						return cl.List(ctx, list, opts...)
					},
				})
				r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{EnvReader: &podjob.PodStatusEnvelopeReader{Client: faulted}, CompletionReader: faulted}}
				var decisions map[string]dispatch.GateDecision
				var usage dispatch.Usage
				var err error
				if family == "filter" {
					decisions, usage, err = r.collectFilterDecisions(context.Background(), project, []tide.Task{*candidate})
				} else {
					decisions, usage, err = r.collectTournamentDecisions(context.Background(), project, []tide.Task{*candidate}, seats, "quorum", 1)
				}
				if slices.Contains([]string{"job_read_failure", "pod_read_failure", "wrong_project", "wrong_candidate", "wrong_reduce", "nonterminal_job", "missing_job", "duplicate_pod"}, scenario) {
					if err == nil || decisions != nil || usage != (dispatch.Usage{}) {
						t.Fatalf("read failure produced consumable result: %v %+v %v", decisions, usage, err)
					}
					if (scenario == "job_read_failure" || scenario == "pod_read_failure") && !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("lost transport cause: %v", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				cost, tokens := int64(200*seats), int64(10*seats)
				if scenario == "known_zero" {
					cost -= 200
					tokens -= 7
				}
				unknown := scenario == "missing_pod" || scenario == "old_pod"
				if unknown {
					cost -= 175
					tokens -= 10
				}
				if usage.EstimatedCostCents != cost || usage.InputTokens != tokens || usage.CostUnknown != unknown {
					t.Errorf("usage = %+v; want cost=%d tokens=%d unknown=%v", usage, cost, tokens, unknown)
				}
				verdict := dispatch.VerdictBlocked
				if scenario == "valid" || scenario == "known_zero" || (scenario == "valid_dissent" && family == "tournament") {
					verdict = dispatch.VerdictApproved
				}
				if decisions[candidate.Name].Verdict != verdict {
					t.Errorf("decision = %+v; want %s", decisions[candidate.Name], verdict)
				}
			})
		}
	}
}
