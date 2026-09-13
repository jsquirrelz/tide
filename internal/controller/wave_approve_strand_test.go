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
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/dag"
)

// Approving a wave is one Plan patch (consume the annotation + stamp
// wave-approved-N) followed by a patch PER TASK clearing wave-paused. Those
// are not atomic. A single resourceVersion conflict partway through the loop —
// no crash needed — used to strand the remaining Tasks forever: the
// prior-approval short-circuit tests the approved LABEL and returned before
// the approval check, this is the only site in the repo that deletes
// wave-paused, and task_controller.go blocks dispatch on it. Re-approving was
// inert. The clear is idempotent, so the short-circuit now re-runs it.
func TestInterruptedWaveApprovalSelfHeals(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	const wave = 1
	plan := &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{
		Name: "plan", Namespace: "fixture", UID: "plan-uid",
		Annotations: map[string]string{fmt.Sprintf("%s%d", gates.AnnotationApproveWavePrefix, wave): "true"},
		Labels:      map[string]string{owner.LabelProject: "project"},
	}}
	project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture"}}
	project.Spec.Gates.PauseBetweenWaves = true

	// Wave 0 fully Succeeded; wave 1 pending and paused — the boundary.
	mk := func(name, phase, paused string) tideprojectv1alpha3.Task {
		tk := tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "fixture"}}
		tk.Status.Phase = phase
		if paused != "" {
			tk.Labels = map[string]string{owner.LabelWavePaused: paused}
		}
		return tk
	}
	tasks := []tideprojectv1alpha3.Task{
		mk("w0", tideprojectv1alpha3.LevelPhaseSucceeded, ""),
		mk("a", "", "1"), mk("b", "", "1"), mk("c", "", "1"),
	}
	objs := make([]client.Object, 0, 2+len(tasks))
	objs = append(objs, plan, project)
	for i := range tasks {
		objs = append(objs, &tasks[i])
	}
	layers := [][]dag.NodeID{{"w0"}, {"a", "b", "c"}}

	// Fail the SECOND task patch once, exactly as a resourceVersion conflict
	// on one Task would.
	failures := 0
	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).
		WithStatusSubresource(plan, project).Build()
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if tk, ok := obj.(*tideprojectv1alpha3.Task); ok && tk.Name == "b" && failures == 0 {
				failures++
				return fmt.Errorf("fixture conflict on task b")
			}
			return cl.Patch(ctx, obj, patch, opts...)
		},
	})
	r := &PlanReconciler{Client: c, Scheme: scheme}

	// Pass 1: approval lands on the Plan, task "a" is unpaused, "b" fails.
	if _, err := r.maybePauseForWaveApprove(ctx, plan, tasks, layers); err == nil {
		t.Fatal("fixture must interrupt the unpause loop")
	}

	// Pass 2: the reconciler retries with fresh objects. Nothing else in the
	// system can clear these labels, so this pass is the only chance.
	fresh := &tideprojectv1alpha3.Plan{}
	if err := base.Get(ctx, client.ObjectKeyFromObject(plan), fresh); err != nil {
		t.Fatal(err)
	}
	var freshTasks tideprojectv1alpha3.TaskList
	if err := base.List(ctx, &freshTasks, client.InNamespace("fixture")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.maybePauseForWaveApprove(ctx, fresh, freshTasks.Items, layers); err != nil {
		t.Fatalf("recovery pass: %v", err)
	}

	var got tideprojectv1alpha3.TaskList
	if err := base.List(ctx, &got, client.InNamespace("fixture")); err != nil {
		t.Fatal(err)
	}
	for i := range got.Items {
		tk := got.Items[i]
		if tk.Name == "w0" {
			continue
		}
		if _, paused := tk.Labels[owner.LabelWavePaused]; paused {
			t.Errorf("task %s still wave-paused after an approved wave — permanently stranded", tk.Name)
		}
	}
}
