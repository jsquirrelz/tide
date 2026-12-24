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
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type endpointPreflightReader struct {
	client.Reader
	afterList func(client.ObjectList) error
}

func (r endpointPreflightReader) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	if err := r.Reader.List(ctx, out, opts...); err != nil {
		return err
	}
	out.SetResourceVersion("synthetic-list")
	if r.afterList != nil {
		return r.afterList(out)
	}
	return nil
}
func TestEndpointProviderPreflightRetainsJobAndPodSlots(t *testing.T) {
	raw, err := os.ReadFile("../../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"empty", "full suspended", "deleting", "terminal active", "terminal inactive", "orphan live Pod", "terminal Job live Pod", "terminal Pod", "existing own slot", "same name different UID", "own slot changed", "own slot status churn", "slot appeared", "terminal Job deleted", "terminal Pod deleted", "cancelled", "Job profile without label", "Pod profile without label"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{batchv1.AddToScheme, corev1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			endpoint := *provider.Endpoint
			endpoint.MaxConcurrent = 1
			if scenario == "slot appeared" {
				endpoint.MaxConcurrent = 2
			}
			endpoint = endpoint.WithDigest()
			selected := provider
			selected.Endpoint = &endpoint
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "endpoint-job", Namespace: "test", UID: "job-uid", Labels: map[string]string{EndpointLabel: endpoint.Name}}, Spec: batchv1.JobSpec{Suspend: new(true)}}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "endpoint-pod", Namespace: "test", UID: "pod-uid", Labels: map[string]string{EndpointLabel: endpoint.Name}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			objects := []client.Object{}
			var existing *batchv1.Job
			wantErr := true
			switch scenario {
			case "empty":
				wantErr = false
			case "terminal inactive", "terminal Job live Pod", "terminal Pod":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				objects = append(objects, job)
				wantErr = scenario == "terminal Job live Pod"
			case "terminal active":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				job.Status.Active = 1
				objects = append(objects, job)
			case "Job profile without label":
				raw, err := json.Marshal(&endpoint)
				if err != nil {
					t.Fatal(err)
				}
				job.Labels = nil
				job.Annotations = map[string]string{EndpointAnnotation: string(raw)}
				objects = append(objects, job)
			case "Pod profile without label":
				raw, err := json.Marshal(&endpoint)
				if err != nil {
					t.Fatal(err)
				}
				pod.Labels = nil
				pod.Annotations = map[string]string{EndpointAnnotation: string(raw)}
				objects = append(objects, pod)
			case "orphan live Pod":
				objects = append(objects, pod)
			case "deleting":
				stamp := metav1.Now()
				job.DeletionTimestamp = &stamp
				job.Finalizers = []string{"fixture-retain"}
				objects = append(objects, job)
			default:
				objects = append(objects, job)
			}
			if scenario == "terminal Job live Pod" {
				objects = append(objects, pod)
			}
			if scenario == "terminal Pod" || scenario == "terminal Pod deleted" {
				pod.Status.Phase = corev1.PodSucceeded
				objects = append(objects, pod)
			}
			if scenario == "terminal Job deleted" || scenario == "terminal Pod deleted" {
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				wantErr = false
			}
			api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			ownSlot := map[string]bool{"existing own slot": true, "same name different UID": true, "own slot changed": true, "own slot status churn": true, "slot appeared": true}
			if ownSlot[scenario] {
				if err := api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
					t.Fatal(err)
				}
				existing = job.DeepCopy()
				wantErr = scenario == "same name different UID" || scenario == "slot appeared"
				if scenario == "same name different UID" {
					existing.UID = "replaced"
				}
			}
			reader := endpointPreflightReader{Reader: api}
			// Workers report status and TTL deletes stopped work between the two
			// observations. Only a new or replaced occupied slot invalidates them.
			pods := 0
			reader.afterList = func(out client.ObjectList) error {
				if _, ok := out.(*corev1.PodList); !ok {
					return nil
				}
				if pods++; pods != 1 {
					return nil
				}
				switch scenario {
				case "own slot changed":
					job.Labels["observation"] = "changed"
					return api.Update(ctx, job)
				case "own slot status churn":
					job.Status.Ready = new(int32(1))
					return api.Status().Update(ctx, job)
				case "slot appeared":
					return api.Create(ctx, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "late-job", Namespace: "test", UID: "late-job-uid", Labels: map[string]string{EndpointLabel: endpoint.Name}}, Spec: batchv1.JobSpec{Suspend: new(true)}})
				case "terminal Job deleted":
					return api.Delete(ctx, job)
				case "terminal Pod deleted":
					return api.Delete(ctx, pod)
				}
				return nil
			}
			if scenario == "cancelled" {
				reader.afterList = func(client.ObjectList) error { cancel(); return nil }
			}
			admission := &EndpointAdmission{Reader: reader, ReadyForDispatch: func() bool { return true }}
			err := admission.CheckProviderCapacity(ctx, "test", selected, existing)
			if (err != nil) != wantErr {
				t.Fatal("endpoint preflight occupancy differs", err)
			}
			// Occupancy refusals poll; identity and observation changes stay failures.
			occupied := wantErr && scenario != "same name different UID" && scenario != "slot appeared"
			if o, ok := stageadmission.OutcomeOf(err); ok != occupied || ok && o.Reason != "EndpointCapacityExhausted" {
				t.Fatal("endpoint occupancy outcome", scenario, err)
			}
		})
	}
}

func TestStageOutcomeEndpointBudgetHonorsOnlyConsumedOwnGrant(t *testing.T) {
	for _, scenario := range []string{"own grant", "own proposed grant", "retained without intent", "planner grant", "unclaimed flag", "foreign Project", "foreign owner", "wrong role", "missing protection", "pending usage", "missing reservation", "settled", "wrong attempt", "changed UID"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid", Finalizers: []string{budget.ProjectAccountingFinalizer}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages, Budget: tidev1.BudgetConfig{AbsoluteCapCents: 1}}}
			s := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: p.Namespace, UID: "stage-uid", Finalizers: []string{budget.StageAccountingFinalizer}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: p.Name, UID: string(p.UID)}}}
			stamp := metav1.NewTime(time.Unix(1000, 0))
			e, err := stageadmission.NewOutcomeExecution(s, tidev1.StageArtifactRef{Path: "stage-outcome-input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(s.UID)}, tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("c", 64)}, 1, stamp)
			if err != nil {
				t.Fatal(err)
			}
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: stamp}
			e.DispatchStartedAt = &stamp
			s.Status.VerificationExecution = e
			p.Annotations = map[string]string{budget.StageBypassClaimAnnotation: fmt.Sprintf("%s/%s/%s", p.UID, s.UID, e.ID)}
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.ID, Namespace: s.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(s, tidev1.GroupVersion.WithKind("Stage"))}, Labels: map[string]string{"tideproject.k8s/role": "verifier"}}}
			switch scenario {
			case "own proposed grant":
				// Admission classifies the candidate before its creation intent is written.
				e.DispatchStartedAt = nil
			case "retained without intent":
				e.DispatchStartedAt = nil
				job.UID, job.ResourceVersion = "retained-job", "1"
			case "planner grant":
				p.Annotations[budget.StageBypassClaimAnnotation] = "project-uid/stage-uid/tide-stage-plan-" + strings.Repeat("d", 40)
			case "unclaimed flag":
				delete(p.Annotations, budget.StageBypassClaimAnnotation)
				p.Annotations["tideproject.k8s/bypass-budget"] = "true"
			case "foreign Project":
				s.Spec.ProjectRef.UID = "foreign"
			case "foreign owner":
				job.OwnerReferences[0].UID = "foreign"
			case "wrong role":
				job.Labels["tideproject.k8s/role"] = "planner"
			case "missing protection":
				s.Finalizers = nil
			case "pending usage":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			case "missing reservation":
				e.Reservation = nil
			case "settled":
				e.Settled = true
			case "wrong attempt":
				job.Name = "tide-stage-outcome-" + strings.Repeat("e", 40)
			case "changed UID":
				e.JobUID = "old-job"
				e.State = "Running"
				job.UID = "new-job"
			}
			api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, s).Build()
			err = checkEndpointProjectBudget(ctx, api, job, string(p.UID), 10)
			if (err == nil) != (scenario == "own grant" || scenario == "own proposed grant") {
				t.Fatal("endpoint cap bypass escaped consumed own outcome", err)
			}
		})
	}
}

// A caller may run this preflight inside the creation-intent callback, which
// runs under the admission lock. It must run there under the held lock and
// never re-acquire it.
func TestEndpointProviderPreflightRunsInsideCreationIntent(t *testing.T) {
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{batchv1.AddToScheme, corev1.AddToScheme, tidev1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	for _, occupied := range []bool{false, true} {
		t.Run(fmt.Sprintf("occupied=%v", occupied), func(t *testing.T) {
			ctx := context.Background()
			opts := namedOptions(t, JobKindExecutor)
			opts.Task = opts.Task.DeepCopy()
			opts.Task.Status.Attempt = 1
			opts.ParentObj = opts.Task
			var in dispatch.EnvelopeIn
			if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
				t.Fatal(err)
			}
			secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
			api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, opts.Task, secret).Build()
			admission := &EndpointAdmission{Reader: endpointPreflightReader{Reader: api}, ReadyForDispatch: func() bool { return true }}
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
			job.UID = "endpoint-job-uid"
			done := make(chan error, 1)
			go func() {
				done <- admission.CreateWithIntent(ctx, api, job, func(ctx context.Context) error {
					// Other Jobs take every slot between admission and the intent's own preflight.
					for i := 0; occupied && i < in.Provider.Endpoint.MaxConcurrent; i++ {
						other := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("other-%d", i), Namespace: "test", UID: types.UID(fmt.Sprintf("other-uid-%d", i)), Labels: map[string]string{EndpointLabel: in.Provider.Endpoint.Name}}, Spec: batchv1.JobSpec{Suspend: new(true)}}
						if err := api.Create(ctx, other); err != nil {
							return err
						}
					}
					return admission.CheckProviderCapacity(ctx, "test", in.Provider, nil)
				})
			}()
			select {
			case err := <-done:
				if occupied != errors.Is(err, ErrEndpointCapacityExhausted) || !occupied && err != nil {
					t.Fatalf("preflight inside creation intent: occupied=%v err=%v", occupied, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("preflight inside creation intent deadlocked on the admission lock")
			}
			// The lock is free again for the next admission.
			if err := admission.CheckProviderCapacity(ctx, "test", in.Provider, nil); err != nil && !errors.Is(err, ErrEndpointCapacityExhausted) {
				t.Fatal(err)
			}
		})
	}
}
