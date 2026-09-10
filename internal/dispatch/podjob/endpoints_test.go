package podjob

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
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
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			o := opts
			o.Attempt = i + 1
			j, err := BuildJobSpecChecked(o)
			if err != nil {
				t.Error(err)
				return
			}
			if err = admission.Create(ctx, c, j); err == nil {
				mu.Lock()
				accepted = append(accepted, j)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if len(accepted) != 2 {
		t.Fatalf("capacity accepted %d, want 2", len(accepted))
	}
	restarted := &EndpointAdmission{Reader: c}
	o := opts
	o.Attempt = 20
	j, _ := BuildJobSpecChecked(o)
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
	o.Attempt = 21
	j, _ = BuildJobSpecChecked(o)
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
