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
	"os"
	"sync"
	"sync/atomic"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func namedOptions(t *testing.T, kind JobKind) BuildOptions {
	t.Helper()
	raw, err := os.ReadFile("../../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: types.UID("project-uid")}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "test", UID: types.UID("task-uid")}}
	in, _ := json.Marshal(dispatch.EnvelopeIn{Provider: provider, SignedToken: "signed", TaskUID: "task-uid"})
	return BuildOptions{Kind: kind, Project: project, Task: task, ParentObj: task, Level: "task", ProjectUID: "project-uid", SignedToken: "signed", EnvelopeInJSON: in, Attempt: 1, SubagentImage: "runtime:test", CredproxyImage: "proxy:test", ReadOnly: kind == JobKindVerifier}
}

func TestEndpointAdmissionRetainsUnsettledCost(t *testing.T) {
	for _, acknowledged := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsettled", true: "acknowledged"}[acknowledged], func(t *testing.T) {
			opts := namedOptions(t, JobKindExecutor)
			opts.Project.Spec.Budget.AbsoluteCapCents = 15
			opts.Task.Status.Attempt = 1
			old, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			old.UID = "old-job"
			old.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
			old.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			if acknowledged {
				opts.Task.Status.ExecutorRolledUpUID = old.Name
			}
			next := opts.Task.DeepCopy()
			next.Name, next.UID = "next", "next-uid"
			next.Status.ExecutorRolledUpUID = ""
			oldTask := opts.Task
			opts.Task, opts.ParentObj = next, next
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(next, tidev1.GroupVersion.WithKind("Task"))}
			scheme := runtime.NewScheme()
			_ = corev1.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			_ = tidev1.AddToScheme(scheme)
			secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, oldTask, next, secret, old).Build()
			err = (&EndpointAdmission{Reader: c}).Create(context.Background(), c, job)
			if (err == nil) != acknowledged {
				t.Fatalf("admission err=%v; acknowledged=%v", err, acknowledged)
			}
		})
	}
}

func TestNamedEndpointJobsAcrossRoles(t *testing.T) {
	for _, kind := range []JobKind{JobKindPlanner, JobKindExecutor, JobKindVerifier} {
		t.Run(string(kind), func(t *testing.T) {
			opts := namedOptions(t, kind)
			opts.Project.Spec.ProviderSecretRef = "unrelated"
			opts.Project.Spec.Providers = []tidev1.ProviderConfig{{Name: "anthropic", SecretRef: "other"}}
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			if job.Labels[EndpointLabel] != "fixture" || job.Labels["tideproject.k8s/project-uid"] != "project-uid" || job.Labels["tideproject.k8s/estimated-cost"] != "10" {
				t.Fatalf("missing endpoint/capacity/budget labels: %v", job.Labels)
			}
			if opts.Project.Spec.ProviderSecretRef != "unrelated" {
				t.Fatal("cache object mutated")
			}
			for _, c := range job.Spec.Template.Spec.InitContainers {
				if c.Name == ContainerNameCredproxy {
					if len(c.EnvFrom) != 0 {
						t.Fatal("ambient secret envFrom remains")
					}
					refs := map[string]bool{}
					for _, v := range c.Env {
						if v.ValueFrom != nil && v.ValueFrom.SecretKeyRef != nil {
							refs[v.ValueFrom.SecretKeyRef.Name] = true
						}
					}
					if len(refs) != 2 || !refs["inference-key"] || !refs["tide-signing-key"] {
						t.Fatalf("wrong credentials: %v", refs)
					}
				}
			}
			for _, c := range job.Spec.Template.Spec.Containers {
				if len(c.EnvFrom) != 0 {
					t.Fatal("worker received raw credentials")
				}
			}
			var in dispatch.EnvelopeIn
			_ = json.Unmarshal(opts.EnvelopeInJSON, &in)
			in.Provider.Model = "other"
			opts.EnvelopeInJSON, _ = json.Marshal(in)
			if _, err := BuildJobSpecChecked(opts); err == nil {
				t.Fatal("model drift accepted")
			}
		})
	}
}

func TestEndpointAdmissionCapacityRestartAndBudget(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = tidev1.AddToScheme(scheme)
	opts := namedOptions(t, JobKindExecutor)
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, secret).WithStatusSubresource(&batchv1.Job{}).Build()
	admission := &EndpointAdmission{Reader: c}
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := []*batchv1.Job{}
	var intents atomic.Int32
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			o := opts
			o.Task = opts.Task.DeepCopy()
			o.Task.Name = fmt.Sprintf("task-%d", i)
			o.Task.UID = types.UID(fmt.Sprintf("task-uid-%d", i))
			o.Task.Status.Attempt = 1
			if err := c.Create(ctx, o.Task); err != nil {
				t.Error(err)
				return
			}
			o.ParentObj = o.Task
			j, err := BuildJobSpecChecked(o)
			if err != nil {
				t.Error(err)
				return
			}
			j.UID = types.UID("job-" + string(o.Task.UID))
			j.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(o.Task, tidev1.GroupVersion.WithKind("Task"))}
			if err = admission.CreateWithIntent(ctx, c, j, func(context.Context) error {
				intents.Add(1)
				return nil
			}); err == nil {
				mu.Lock()
				accepted = append(accepted, j)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if len(accepted) != 2 || intents.Load() != 2 {
		t.Fatalf("capacity accepted %d / recorded %d intents, want 2", len(accepted), intents.Load())
	}
	restarted := &EndpointAdmission{Reader: c}
	for _, retained := range accepted {
		if err := restarted.CheckExisting(ctx, retained); err != nil {
			t.Fatalf("retained Job counted its endpoint slot twice: %v", err)
		}
	}
	o := opts
	o.Task = opts.Task.DeepCopy()
	o.Task.Status.Attempt = 1
	if err := c.Create(ctx, o.Task); err != nil {
		t.Fatal(err)
	}
	o.ParentObj = o.Task
	j, _ := BuildJobSpecChecked(o)
	j.UID = "next-job"
	j.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(o.Task, tidev1.GroupVersion.WithKind("Task"))}
	if err := restarted.Create(ctx, c, j); err == nil {
		t.Fatal("restart forgot live reservations")
	}
	done := accepted[0]
	done.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if err := c.Status().Update(ctx, done); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Create(ctx, c, j); err != nil {
		t.Fatal(err)
	}
	// Delete the other active Jobs, then prove the monetary bound independently.
	if err := c.Delete(ctx, accepted[1]); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, j); err != nil {
		t.Fatal(err)
	}
	p := opts.Project.DeepCopy()
	if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	p.Spec.Budget.AbsoluteCapCents = 9
	if err := c.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	j.ResourceVersion = ""
	if err := restarted.Create(ctx, c, j); err == nil {
		t.Fatal("insufficient reservation headroom accepted")
	}
}

func TestNamedEndpointLostReceiptIsUnknownCost(t *testing.T) {
	opts := namedOptions(t, JobKindExecutor)
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "crashed", Namespace: "test", Labels: job.Spec.Template.Labels, Annotations: job.Spec.Template.Annotations}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 137, Reason: "OOMKilled"}}}}}}
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pod).Build()
	reader := PodStatusEnvelopeReader{Client: c}
	out, err := reader.ReadOut(context.Background(), "project-uid", "task-uid")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Usage.CostUnknown || out.Usage.EstimatedCostCents != 10 || out.Usage.EndpointName != "fixture" || out.ExitCode == 0 {
		t.Fatalf("crashed receipt became free or successful: %+v", out)
	}
}

func TestEndpointAdmissionDeduplicatesPanelEstimate(t *testing.T) {
	opts := namedOptions(t, JobKindVerifier)
	opts.Project.Spec.Budget.AbsoluteCapCents = 15
	opts.Task.Status.Attempt = 1
	first, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	first.Name += "-seat0"
	first.UID = "first-seat"
	first.Labels["tideproject.k8s/verify-seat"] = "0"
	first.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
	second := first.DeepCopy()
	second.Name = VerifierJobName("task", string(opts.Task.UID), 1) + "-seat1"
	second.UID = ""
	second.Labels["tideproject.k8s/verify-seat"] = "1"
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = tidev1.AddToScheme(scheme)
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, opts.Task, secret, first).Build()
	if err := (&EndpointAdmission{Reader: c}).Create(context.Background(), c, second); err != nil {
		t.Fatalf("shared ten-cent estimate charged twice: %v", err)
	}
}

func TestEndpointAdmissionBeforeRepairStatusAdvances(t *testing.T) {
	opts := namedOptions(t, JobKindExecutor)
	opts.Project.Spec.Budget.AbsoluteCapCents = 15
	opts.Task.Status.Attempt = 1
	opts.Attempt = 2
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	job.UID = "repair-job"
	job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = tidev1.AddToScheme(scheme)
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, opts.Task, secret).Build()
	ctx := context.Background()
	if err := (&EndpointAdmission{Reader: c}).Create(ctx, c, job); err != nil {
		t.Fatalf("repair admission before status advances: %v", err)
	}
	obligations, err := budget.OutstandingObligations(ctx, c, []batchv1.Job{*job})
	if err != nil || len(obligations) != 1 || obligations[0].Cents != 10 {
		t.Fatalf("repair obligation before status advances: %+v, %v", obligations, err)
	}
	store := budget.NewReservationStore()
	if err := budget.RederiveReservations(ctx, c, store); err != nil {
		t.Fatal(err)
	}
	if got := store.TotalReservedForProject(opts.Project); got != 10 {
		t.Fatalf("restart lost repair reservation: got %d, want 10", got)
	}
}
