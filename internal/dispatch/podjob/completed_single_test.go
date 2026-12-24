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

package podjob

import (
	"context"
	"errors"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestCompletedSingleReceiptBinding(t *testing.T) {
	testCompletedReceiptBinding(t, "executor")
}

func TestCompletedVerifierReceiptBinding(t *testing.T) {
	testCompletedReceiptBinding(t, "verifier")
}

func testCompletedReceiptBinding(t *testing.T, role string) {
	t.Helper()
	for _, scenario := range []string{"current", "stale_higher_attempt", "duplicate", "wrong_owner_name", "missing_pod", "missing_usage", "malformed_outcome", "known_zero", "pod_read_failure", "duplicate_unlabelled", "other_namespace", "noncontroller", "missing_estimate", "invalid_profile", "pod_estimate_spoof", "token_overflow", "deadline", "stub_approved", "full_repairable", "failed_approved", "missing_exit", "null_exit", "malformed_verdict"} {
		t.Run(scenario, func(t *testing.T) {
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-task-source-1", Namespace: "test", UID: "original-job", Labels: map[string]string{"tideproject.k8s/task-uid": "source", "tideproject.k8s/project-uid": "project", "tideproject.k8s/role": role, "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "75"}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "current", Namespace: job.Namespace, Labels: job.Labels, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: `{"exitCode":0,"result":"current","usage":{"estimatedCostCents":7}}`}}}}}}
			objects := []client.Object{pod}
			wantCost := int64(7)
			wantError, unknown := false, false
			switch scenario {
			case "stale_higher_attempt":
				stale := pod.DeepCopy()
				stale.Name = "stale"
				stale.Labels["tideproject.k8s/attempt"] = "9"
				stale.OwnerReferences[0].UID = "old-job"
				stale.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"result":"stale","usage":{"estimatedCostCents":99}}`
				objects = append(objects, stale)
			case "duplicate", "duplicate_unlabelled":
				duplicate := pod.DeepCopy()
				duplicate.Name = "duplicate"
				if scenario == "duplicate_unlabelled" {
					duplicate.Labels = nil
				}
				objects = append(objects, duplicate)
				wantError = true
			case "wrong_owner_name":
				pod.OwnerReferences[0].Name = "wrong"
				wantError = true
			case "deadline":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "DeadlineExceeded", LastTransitionTime: metav1.Now()}}
				objects = nil
				wantCost = 75
				unknown = true
			case "missing_pod":
				objects = nil
				wantCost = 75
				unknown = true
			case "missing_usage":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"result":"current"}`
				wantCost = 75
				unknown = true
			case "malformed_outcome":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":"invalid","usage":{"estimatedCostCents":7}}`
			case "other_namespace":
				pod.Namespace = "other"
				wantCost = 75
				unknown = true
			case "noncontroller":
				pod.OwnerReferences[0].Controller = nil
				wantCost = 75
				unknown = true
			case "missing_estimate":
				// An absent estimated-cost label means "0 reserved", NOT a
				// broken receipt. jobspec.go omits the label whenever
				// EstimatedCostCents is 0 ("absence treated as 0 reserved —
				// Pitfall 5"), which is exactly what the documented,
				// validated --budget-reserve-per-dispatch-cents=0 ("disables
				// pre-charge") produces on every Job. Rejecting it here made
				// that supported configuration wedge every level: the read
				// fails retryably, forever, at all five completion sites.
				// UnknownCompletionUsage already tolerates the absence, so
				// this gate was stricter than the helper it guards. The Pod's
				// own reported usage still supplies the cost.
				delete(job.Labels, "tideproject.k8s/estimated-cost")
				delete(pod.Labels, "tideproject.k8s/estimated-cost")
			case "invalid_profile":
				job.Annotations = map[string]string{EndpointAnnotation: "broken"}
				wantError = true
			case "pod_estimate_spoof":
				pod.Labels = map[string]string{"tideproject.k8s/estimated-cost": "999"}
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":1}`
				wantCost = 75
				unknown = true
			case "token_overflow":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"usage":{"estimatedCostCents":7,"inputTokens":9223372036854775807,"outputTokens":1}}`
				wantError = true
			case "pod_read_failure":
				wantError = true

			case "stub_approved":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"gateDecision":"APPROVED","usage":{"estimatedCostCents":7}}`
			case "full_repairable":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"verdict":{"verdict":"REPAIRABLE","summary":"repair required"},"usage":{"estimatedCostCents":7}}`
			case "failed_approved":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":1,"verdict":{"verdict":"APPROVED"},"usage":{"estimatedCostCents":7}}`
			case "missing_exit":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"gateDecision":"APPROVED","usage":{"estimatedCostCents":7}}`
			case "null_exit":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":null,"gateDecision":"APPROVED","usage":{"estimatedCostCents":7}}`
			case "malformed_verdict":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"verdict":42,"usage":{"estimatedCostCents":7}}`
			case "known_zero":
				pod.Status.ContainerStatuses[0].State.Terminated.Message = `{"exitCode":0,"usage":{"estimatedCostCents":0}}`
				wantCost = 0
			}
			scheme := runtime.NewScheme()
			_ = corev1.AddToScheme(scheme)
			reader := &PodStatusEnvelopeReader{Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()}
			if scenario == "pod_read_failure" {
				base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
				reader.Client = interceptor.NewClient(base, interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
					return errors.New("API unavailable")
				}})
			}

			out, err := reader.ReadCompletedOut(context.Background(), job)
			if wantError {
				if err == nil {
					t.Fatal("ambiguous ownership accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if out.Usage.EstimatedCostCents != wantCost || out.Usage.CostUnknown != unknown {
				t.Fatalf("usage %+v; want cost %d unknown %v", out.Usage, wantCost, unknown)
			}
			if (scenario == "missing_pod" || scenario == "malformed_outcome") && out.ExitCode == 0 {
				t.Fatal("unavailable outcome accepted as success")
			}
			if role == "verifier" {
				switch scenario {
				case "stub_approved":
					if out.Verdict == nil || out.Verdict.Verdict != "APPROVED" {
						t.Fatalf("stub verdict lost: %+v", out)
					}
				case "full_repairable":
					if out.Verdict == nil || out.Verdict.Verdict != "REPAIRABLE" || out.Verdict.Summary != "repair required" {
						t.Fatalf("full verdict lost: %+v", out)
					}
				case "failed_approved", "missing_exit", "null_exit", "malformed_verdict":
					if out.Verdict != nil {
						t.Fatalf("unavailable outcome produced a verdict: %+v", out)
					}
				}
			}
			if scenario == "deadline" && (out.TerminalReason != "cap_exceeded" || out.CompletedAt.IsZero()) {
				t.Fatalf("deadline classification lost: %+v", out)
			}

			if scenario == "stale_higher_attempt" && out.Result != "current" {
				t.Fatalf("consumed stale receipt: %s", out.Result)
			}
		})
	}
}

func TestBackendRunReceiptUsesOriginalJob(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(map[bool]string{false: "current", true: "replacement"}[replaced], func(t *testing.T) {
			opts := namedOptions(t, JobKindExecutor)
			opts.EnvelopeInJSON = []byte(`{}`)
			opts.EstimatedCostCents = 75
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.UID = "original-job"
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			original := job.DeepCopy()
			if replaced {
				job.UID = "replacement"
			}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "receipt", Namespace: job.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: `{"exitCode":0,"usage":{"estimatedCostCents":7}}`}}}}}}
			scheme := runtime.NewScheme()
			_ = corev1.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(job, pod).Build()
			cached := fake.NewClientBuilder().WithScheme(scheme).WithObjects(original, pod).Build()
			backend := &PodJobBackend{Client: cached, CompletionReader: c, EnvReader: &PodStatusEnvelopeReader{Client: c}}
			out, err := backend.readRunReceipt(context.Background(), opts.Project, opts.Task, original, 1)
			if replaced {
				if err == nil {
					t.Fatal("replacement Job supplied a receipt")
				}
				return
			}
			if err != nil || out.Usage.EstimatedCostCents != 7 || out.Usage.CostUnknown {
				t.Fatalf("bound backend receipt: %+v %v", out, err)
			}
		})
	}
}
