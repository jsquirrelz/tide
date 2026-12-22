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
	"fmt"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func stageWorkspaceFixture(t *testing.T, mutate func(*tidev1.Project)) (*ProjectReconciler, client.Client, *tidev1.Project) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "stage-workspace", Namespace: "fixture", UID: "workspace-project"},
		Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages, SchemaRevision: "v1alpha3", TargetRepo: "https://example.invalid/repo.git",
			Git: &tidev1.GitConfig{RepoURL: "https://example.invalid/repo.git"}}}
	if mutate != nil {
		mutate(project)
	}
	pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "tide-projects", Namespace: project.Namespace}, Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(project, &batchv1.Job{}, &corev1.Pod{}).WithObjects(project, pvc).
		WithInterceptorFuncs(interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			switch list.(type) {
			case *tidev1.MilestoneList, *tidev1.PhaseList, *tidev1.PlanList, *tidev1.WaveList:
				return fmt.Errorf("Stage bootstrap queried legacy hierarchy")
			}
			return c.List(ctx, list, opts...)
		}}).Build()
	r := &ProjectReconciler{Client: c, Scheme: scheme, Deps: PlannerReconcilerDeps{Dispatcher: &stubDispatcher{}, TidePushImage: "example/tide-push:test"}}
	return r, c, project
}

func TestStageProjectBootstrapsWorkspaceWithoutLegacyHierarchy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, c, project := stageWorkspaceFixture(t, nil)
	reconcile := func() {
		t.Helper()
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		reconcile()
	}
	init := &batchv1.Job{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: "tide-init-" + string(project.UID)}, init); err != nil {
		t.Fatalf("Stage workspace init was not created: %v", err)
	}
	init.Status.Succeeded = 1
	init.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if err := c.Status().Update(ctx, init); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		reconcile()
	}
	clone := &batchv1.Job{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: "tide-clone-" + string(project.UID)}, clone); err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "clone-result", Namespace: project.Namespace, Labels: map[string]string{"job-name": clone.Name}},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "push", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: `{"baseSHA":"` + strings.Repeat("a", 40) + `"}`}}}}}}
	if err := c.Create(ctx, pod); err != nil {
		t.Fatal(err)
	}
	clone.Status.Succeeded = 1
	clone.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if err := c.Status().Update(ctx, clone); err != nil {
		t.Fatal(err)
	}
	reconcile()
	var current tidev1.Project
	if err := c.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		t.Fatal(err)
	}
	if !current.Status.Git.CloneComplete || current.Status.Git.BaseSHA != strings.Repeat("a", 40) {
		t.Fatalf("workspace provenance missing: %+v", current.Status.Git)
	}
	branch := current.Status.Git.BranchName
	if condition := meta.FindStatusCondition(current.Status.Conditions, "WorkspaceReady"); condition == nil || condition.Status != metav1.ConditionTrue {
		t.Fatal("Stage workspace readiness missing")
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(project.Namespace)); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 2 {
		t.Fatalf("unexpected bootstrap Jobs: %d", len(jobs.Items))
	}
	for n := range jobs.Items {
		if !metav1.IsControlledBy(&jobs.Items[n], project) {
			t.Fatal("unbound bootstrap Job")
		}
	}
	if err := c.Delete(ctx, init); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, clone); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		reconcile()
	}
	if err := c.List(ctx, &jobs, client.InNamespace(project.Namespace)); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 0 {
		t.Fatal("bootstrap recreated TTL-deleted Jobs or dispatched legacy work")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		t.Fatal(err)
	}
	if current.Status.Git.BranchName != branch {
		t.Fatal("bootstrap changed durable branch identity")
	}
}

func TestStageWorkspaceHoldsPreventBootstrapJobs(t *testing.T) {
	t.Parallel()
	for _, condition := range []string{tidev1.ConditionBillingHalt, tidev1.ConditionVerifyHalt, tidev1.ConditionRescopeHold, "budget", "repository"} {
		t.Run(condition, func(t *testing.T) {
			t.Parallel()
			r, c, project := stageWorkspaceFixture(t, func(p *tidev1.Project) {
				switch condition {
				case "budget":
					p.Spec.Budget.AbsoluteCapCents = 1
					p.Status.Budget.CostSpentCents = 2
				case "repository":
					p.Spec.Git = nil
				default:
					p.Status.Conditions = []metav1.Condition{{Type: condition, Status: metav1.ConditionTrue, Reason: "FixtureHold", LastTransitionTime: metav1.Now()}}
				}
			})
			for range 2 {
				if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}); err != nil {
					t.Fatal(err)
				}
			}
			var jobs batchv1.JobList
			if err := c.List(context.Background(), &jobs); err != nil {
				t.Fatal(err)
			}
			if len(jobs.Items) != 0 {
				t.Fatal("held or unconfigured Stage Project created bootstrap Jobs")
			}
		})
	}
}

func TestStageWorkspaceRefusesForeignBootstrapJobs(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"init", "clone"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r, c, project := stageWorkspaceFixture(t, func(p *tidev1.Project) {
				if kind == "clone" {
					p.Status.Git.BranchName = "tide/run-existing"
				}
			})
			foreign := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-" + kind + "-" + string(project.UID), Namespace: project.Namespace}, Status: batchv1.JobStatus{Succeeded: 1}}
			if err := c.Create(context.Background(), foreign); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}); err == nil {
				t.Fatal("foreign bootstrap Job accepted")
			}
			var current tidev1.Project
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(project), &current); err != nil {
				t.Fatal(err)
			}
			if current.Status.Git.CloneComplete {
				t.Fatal("foreign clone marked workspace complete")
			}
		})
	}
}
