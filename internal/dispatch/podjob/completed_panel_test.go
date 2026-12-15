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
	"encoding/json"
	"fmt"
	"math"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestCompletedPanelOwnershipAndAccounting(t *testing.T) {
	for _, scenario := range []string{"current", "duplicate_pod", "wrong_owner_name", "wrong_owner_uid", "noncontroller_owner", "other_namespace", "pod_profile_spoof", "invalid_job_profile", "cost_overflow", "token_overflow", "unlabelled_duplicate", "wrong_owner_api", "wrong_owner_kind", "missing_project", "mixed_project", "missing_estimate", "missing_exit", "null_exit"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := corev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			jobs := make([]*batchv1.Job, 3)
			pods := make([]*corev1.Pod, 3)
			objects := make([]client.Object, 0, 4)
			for i := range jobs {
				opts := namedOptions(t, JobKindVerifier)
				opts.EstimatedCostCents = 75
				job, err := BuildJobSpecChecked(opts)
				if err != nil {
					t.Fatal(err)
				}
				job.Name += fmt.Sprintf("-seat%d", i)
				job.UID = types.UID(fmt.Sprintf("current-seat-%d", i))
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				jobs[i] = job
				var endpoint dispatch.InferenceEndpoint
				if err := json.Unmarshal([]byte(job.Annotations[EndpointAnnotation]), &endpoint); err != nil {
					t.Fatal(err)
				}
				u := dispatch.Usage{EstimatedCostCents: int64(i + 1), InputTokens: 1, OutputTokens: 1, EndpointName: endpoint.Name, EndpointDigest: endpoint.Digest, CostSource: "fixture-reported"}
				if i == 0 && scenario == "cost_overflow" {
					u.EstimatedCostCents = math.MaxInt64
				}
				if i == 0 && scenario == "token_overflow" {
					u.InputTokens = math.MaxInt64
				}
				message, err := json.Marshal(map[string]any{"exitCode": 0, "gateDecision": "APPROVED", "usage": u})
				if err != nil {
					t.Fatal(err)
				}
				controlled := true
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: job.Name + "-pod", Namespace: job.Namespace,
					Labels: job.Spec.Template.Labels, Annotations: job.Spec.Template.Annotations,
					OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: &controlled}}},
					Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: string(message)}}}}}}
				pods[i] = pod
				objects = append(objects, pod)
			}
			wantError, wantMissing, wantUnavailable := false, false, false
			switch scenario {
			case "duplicate_pod", "unlabelled_duplicate":
				duplicate := pods[0].DeepCopy()
				duplicate.Name += "-duplicate"
				if scenario == "unlabelled_duplicate" {
					duplicate.Labels = nil
				}
				objects = append(objects, duplicate)
				wantError = true
			case "wrong_owner_api":
				pods[0].OwnerReferences[0].APIVersion = "other/v1"
				wantError = true
			case "wrong_owner_kind":
				pods[0].OwnerReferences[0].Kind = "Other"
				wantError = true
			case "missing_project":
				delete(jobs[0].Labels, "tideproject.k8s/project-uid")
				wantError = true
			case "mixed_project":
				jobs[1].Labels["tideproject.k8s/project-uid"] = "other"
				wantError = true
			case "missing_estimate":
				delete(jobs[0].Labels, "tideproject.k8s/estimated-cost")
				wantError = true
			case "missing_exit", "null_exit":
				var message map[string]any
				if err := json.Unmarshal([]byte(pods[0].Status.ContainerStatuses[0].State.Terminated.Message), &message); err != nil {
					t.Fatal(err)
				}
				delete(message, "exitCode")
				if scenario == "null_exit" {
					message["exitCode"] = nil
				}
				raw, err := json.Marshal(message)
				if err != nil {
					t.Fatal(err)
				}
				pods[0].Status.ContainerStatuses[0].State.Terminated.Message = string(raw)
				wantUnavailable = true
			case "wrong_owner_name":
				pods[0].OwnerReferences[0].Name = "other"
				wantError = true
			case "wrong_owner_uid":
				pods[0].OwnerReferences[0].UID = "old-job-uid"
				wantMissing = true
			case "noncontroller_owner":
				*pods[0].OwnerReferences[0].Controller = false
				wantMissing = true
			case "other_namespace":
				pods[0].Namespace = "other"
				wantMissing = true
			case "pod_profile_spoof":
				pods[0].Annotations = map[string]string{EndpointAnnotation: "{}"}
			case "invalid_job_profile":
				jobs[0].Annotations = map[string]string{EndpointAnnotation: "{}"}
				wantError = true
			case "cost_overflow", "token_overflow":
				wantError = true
			}
			reader := &PodStatusEnvelopeReader{Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()}
			results, err := reader.ReadCompletedVerifierPanelOut(context.Background(), jobs)
			if wantError {
				if err == nil || len(results) != 0 {
					t.Fatal("ambiguous or invalid completion produced consumable results")
				}
				return
			}
			if err != nil || len(results) != 3 {
				t.Fatalf("panel read failed: count=%d err=%v", len(results), err)
			}
			for i, result := range results {
				cost, decision, unknown := int64(i+1), dispatch.VerdictApproved, false
				if i == 0 && wantMissing {
					cost, decision, unknown = 25, dispatch.VerdictBlocked, true
				}
				if i == 0 && wantUnavailable {
					decision = dispatch.VerdictBlocked
				}
				if result.Usage.EstimatedCostCents != cost || result.Usage.CostUnknown != unknown || result.Usage.EndpointName != "fixture" || result.Decision.Verdict != decision || result.ReceiptUnavailable != (i == 0 && (wantMissing || wantUnavailable)) {
					t.Errorf("wrong seat %d recovery: %+v", i, result)
				}
			}
		})
	}
}
