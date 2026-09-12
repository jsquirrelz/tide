package controller

import (
	"context"
	"errors"
	"strings"
	"testing"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestCompletedReceiptSourceBinding(t *testing.T) {
	testReceiptSourceBinding(t, false)
}

func TestVerifierReceiptSourceBinding(t *testing.T) {
	testReceiptSourceBinding(t, true)
}

func testReceiptSourceBinding(t *testing.T, verifier bool) {
	t.Helper()
	for _, kind := range []string{"Project", "Milestone", "Phase", "Plan", "Task"} {
		for _, scenario := range []string{"current", "wrong_project", "wrong_attempt", "wrong_source", "replaced_job", "nonterminal", "missing_job", "get_failure"} {
			t.Run(kind+"/"+scenario, func(t *testing.T) {
				var source client.Object
				switch kind {
				case "Project":
					source = &tide.Project{}
				case "Milestone":
					source = &tide.Milestone{}
				case "Phase":
					source = &tide.Phase{}
				case "Plan":
					source = &tide.Plan{}
				case "Task":
					source = &tide.Task{Status: tide.TaskStatus{Attempt: 1}}
				}
				source.SetName("source")
				source.SetNamespace("test")
				source.SetUID("source-uid")
				projectUID := "project-uid"
				if kind == "Project" {
					projectUID = string(source.GetUID())
				}
				role := "planner"
				if kind == "Task" {
					role = "executor"
				}
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: podjob.PlannerJobName(strings.ToLower(kind), string(source.GetUID()), 1), Namespace: "test", UID: "job-uid", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(source, tide.GroupVersion.WithKind(kind))}, Labels: map[string]string{"tideproject.k8s/task-uid": "source-uid", "tideproject.k8s/project-uid": projectUID, "tideproject.k8s/role": role, "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "75"}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
				if verifier {
					job.Name = podjob.VerifierJobName(strings.ToLower(kind), string(source.GetUID()), 1)
					job.Labels["tideproject.k8s/role"] = "verifier"
				}
				original := job.DeepCopy()
				switch scenario {
				case "wrong_project":
					job.Labels["tideproject.k8s/project-uid"] = "other"
				case "wrong_attempt":
					job.Labels["tideproject.k8s/attempt"] = "2"
				case "wrong_source":
					job.OwnerReferences[0].UID = "other"
				case "replaced_job":
					job.UID = types.UID("replacement")
				case "nonterminal":
					job.Status.Conditions = nil
				}
				scheme := runtime.NewScheme()
				_ = batchv1.AddToScheme(scheme)
				_ = corev1.AddToScheme(scheme)
				var objects []client.Object
				if scenario != "missing_job" {
					objects = append(objects, job)
				}
				c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
				var reader client.Reader = c
				if scenario == "get_failure" {
					reader = interceptor.NewClient(c, interceptor.Funcs{Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
						return errors.New("API unavailable")
					}})
				}

				out, err := readBoundReceipt(context.Background(), reader, &podjob.PodStatusEnvelopeReader{Client: c}, projectUID, source, original, verifier)
				if scenario != "current" {
					if err == nil || !retryableReceiptRead(err) {
						t.Fatalf("invalid identity must remain retryable: %+v %v", out, err)
					}
					return
				}
				if err != nil || out.Usage.EstimatedCostCents != 75 || !out.Usage.CostUnknown || out.ExitCode == 0 {
					t.Fatalf("missing original receipt lost obligation: %+v %v", out, err)
				}
			})
		}
	}
}

func TestPlannerMissingReceiptRetainsOriginalUsage(t *testing.T) {
	for _, kind := range []string{"Project", "Milestone", "Phase", "Plan", "PlanEmission"} {
		t.Run(kind, func(t *testing.T) {
			emission := kind == "PlanEmission"
			kind = strings.TrimSuffix(kind, "Emission")
			ctx := context.Background()
			p := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}}
			ms := &tide.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "test", UID: "milestone-uid"}, Spec: tide.MilestoneSpec{ProjectRef: p.Name}}
			ph := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "test", UID: "phase-uid"}, Spec: tide.PhaseSpec{MilestoneRef: ms.Name}}
			plan := &tide.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "test", UID: "plan-uid"}, Spec: tide.PlanSpec{PhaseRef: ph.Name}}
			source := map[string]client.Object{"Project": p, "Milestone": ms, "Phase": ph, "Plan": plan}[kind]
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: podjob.PlannerJobName(strings.ToLower(kind), string(source.GetUID()), 1), Namespace: "test", UID: "job-uid", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(source, tide.GroupVersion.WithKind(kind))}, Labels: map[string]string{"tideproject.k8s/task-uid": string(source.GetUID()), "tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/role": "planner", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "75"}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
			scheme := runtime.NewScheme()
			_ = tide.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			_ = corev1.AddToScheme(scheme)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, ms, ph, plan, job).WithStatusSubresource(p, ms, ph, plan, job).WithIndex(&tide.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string { return []string{obj.(*tide.Task).Spec.PlanRef} }).Build()
			wantCost := int64(75)
			if emission {
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "receipt", Namespace: job.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: podjob.ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: `{"exitCode":1,"terminalReason":"invalid_output","usage":{"estimatedCostCents":7}}`}}}}}}
				if err := c.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
				wantCost = 7
			}

			deps := PlannerReconcilerDeps{EnvReader: &podjob.PodStatusEnvelopeReader{Client: c}, CompletionReader: c}
			var err error
			switch kind {
			case "Project":
				_, err = (&ProjectReconciler{Client: c, Scheme: scheme, Deps: deps}).handleProjectJobCompletion(ctx, p, job)
			case "Milestone":
				_, err = (&MilestoneReconciler{Client: c, Scheme: scheme, Deps: deps}).handleJobCompletion(ctx, ms, job)
			case "Phase":
				_, err = (&PhaseReconciler{Client: c, Scheme: scheme, Deps: deps}).handleJobCompletion(ctx, ph, job)
			case "Plan":
				_, err = (&PlanReconciler{Client: c, Scheme: scheme, Deps: deps}).handlePlannerJobCompletion(ctx, plan, job)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if p.Status.Budget.CostSpentCents != wantCost {
				t.Fatalf("missing planner receipt lost original estimate: %+v", p.Status.Budget)
			}
		})
	}
}
