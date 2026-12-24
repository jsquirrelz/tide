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

package stage

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// heldVerificationAPI copies the retained accepted-outcome fixture into an API
// that also serves Leases, with the Stage's verification hold projected onto
// its Project. during runs after each Stage list, inside an inventory read.
func heldVerificationAPI(t *testing.T, during func(context.Context, client.Client) error) (client.Client, *tidev1.Stage, VerificationTarget) {
	t.Helper()
	ctx := t.Context()
	api, _, scope, _ := stageAcceptanceFixture(t)
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if err := markVerificationBlocked(scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	target, err := verificationTarget(scope)
	if err != nil {
		t.Fatal(err)
	}
	var projects tidev1.ProjectList
	var stages tidev1.StageList
	var tasks tidev1.TaskList
	for _, list := range []client.ObjectList{&projects, &stages, &tasks} {
		if err := api.List(ctx, list, client.InNamespace(scope.Namespace)); err != nil {
			t.Fatal(err)
		}
	}
	objects := make([]client.Object, 0, len(projects.Items)+len(stages.Items)+len(tasks.Items))
	for i := range projects.Items {
		meta.SetStatusCondition(&projects.Items[i].Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt,
			Status: metav1.ConditionTrue, Reason: VerificationBlocked, Message: verificationMessage(scope, target)})
		objects = append(objects, &projects.Items[i])
	}
	for i := range stages.Items {
		objects = append(objects, &stages.Items[i])
	}
	for i := range tasks.Items {
		objects = append(objects, &tasks.Items[i])
	}
	for _, object := range objects {
		object.SetResourceVersion("")
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := coordinationv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	// The fake leaves created UIDs and list resourceVersions empty; the API server never does.
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).
		WithObjects(objects...).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if obj.GetUID() == "" {
				obj.SetUID(types.UID("created-" + obj.GetName()))
			}
			return c.Create(ctx, obj, opts...)
		},
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if err := c.List(ctx, list, opts...); err != nil {
				return err
			}
			list.SetResourceVersion("fixture-list")
			if _, ok := list.(*tidev1.StageList); ok && during != nil {
				return during(ctx, c)
			}
			return nil
		},
	}).Build()
	return c, scope, target
}

func TestResumeVerificationRereadsAfterProjectStatusWrite(t *testing.T) {
	t.Parallel()
	projectKey := func(scope *tidev1.Stage) client.ObjectKey {
		return client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}
	}
	for _, c := range []struct {
		name, want string
		writes     int
		write      func(context.Context, client.Client, client.ObjectKey, int) error
		// owner writes to the held Stage instead of its Project.
		owner bool
	}{
		{name: "no concurrent write"},
		{name: "Stage status write races the owner read", writes: 1, write: stageStatusWrite, owner: true},
		{name: "Stage status write races every owner read", writes: 100, write: stageStatusWrite, owner: true,
			want: "verification owner is not current"},
		{name: "Project status write races the inventory read", writes: 1, write: projectStatusWrite},
		{name: "Project status write races every inventory read", writes: 100, write: projectStatusWrite,
			want: ErrInventoryVersionChanged.Error()},
		{name: "Project replaced during the inventory read", writes: 1, want: "project changed during inventory read",
			write: func(ctx context.Context, c client.Client, key client.ObjectKey, _ int) error {
				var current tidev1.Project
				if err := c.Get(ctx, key, &current); err != nil {
					return err
				}
				if err := c.Delete(ctx, &current); err != nil {
					return err
				}
				return c.Create(ctx, &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace,
					UID: "replacement-project-uid"}, Spec: current.Spec, Status: current.Status})
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var key client.ObjectKey
			writes := 0
			api, scope, target := heldVerificationAPI(t, func(ctx context.Context, api client.Client) error {
				if writes >= c.writes {
					return nil
				}
				writes++
				return c.write(ctx, api, key, writes)
			})
			key = projectKey(scope)
			if c.owner {
				key = client.ObjectKeyFromObject(scope)
			}
			owner := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: scope.Namespace, Name: scope.Name}}
			err := ResumeVerification(t.Context(), api, owner, target)
			var project tidev1.Project
			if getErr := api.Get(t.Context(), projectKey(scope), &project); getErr != nil {
				t.Fatal(getErr)
			}
			released := project.Annotations[verificationResolution] == target.ExecutionID
			switch {
			case c.want == "" && (err != nil || !released):
				t.Fatalf("resume = %v, released %v", err, released)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || released):
				t.Fatalf("resume = %v, released %v; want refusal naming %q", err, released, c.want)
			}
		})
	}
}

// stageStatusWrite is a Stage controller status write that leaves the
// verification hold in place.
func stageStatusWrite(ctx context.Context, c client.Client, key client.ObjectKey, n int) error {
	var current tidev1.Stage
	if err := c.Get(ctx, key, &current); err != nil {
		return err
	}
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Progress", Status: metav1.ConditionTrue,
		Reason: "Running", Message: fmt.Sprintf("observation %d", n)})
	return c.Status().Update(ctx, &current)
}

// projectStatusWrite is the Project controller's status-only write.
func projectStatusWrite(ctx context.Context, c client.Client, key client.ObjectKey, n int) error {
	var current tidev1.Project
	if err := c.Get(ctx, key, &current); err != nil {
		return err
	}
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Progress", Status: metav1.ConditionTrue,
		Reason: "Running", Message: fmt.Sprintf("observation %d", n)})
	return c.Status().Update(ctx, &current)
}
