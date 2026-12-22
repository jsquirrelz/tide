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
	"errors"
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestPlannerPlanPublication(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"publish", "lost response", "unsettled", "failed", "wrong producer", "wrong revision", "stale", "changed during validation", "validation rejected", "rewrite revision"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			artifacts, _ := plannerArtifactFixture(t)
			binding, err := artifacts.Persist(ctx, plannerEnvelopeFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			scope := artifacts.Stage
			stamp := metav1.NewTime(time.Unix(1000, 0))
			output := binding.Artifact
			output.Path = "out.json"
			scope.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: artifacts.ExecutionID, OwnerUID: string(scope.UID), TargetRevision: 1, State: plannerCompleted, Settled: true, JobUID: "original-job", DispatchStartedAt: &stamp, FinishedAt: &stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: stamp}, Output: &output}
			switch scenario {
			case "unsettled":
				scope.Status.PlannerExecution.Settled = false
			case "failed":
				scope.Status.PlannerExecution.State = plannerFailed
			case "wrong producer":
				binding.Artifact.ExecutionID = "other"
			case "wrong revision":
				binding.Revision++
			case "rewrite revision":
				scope.Spec.Plan = binding.DeepCopy()
				scope.Spec.Plan.Digest = output.SHA256
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			patches := 0
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(scope).WithObjects(scope).WithInterceptorFuncs(interceptor.Funcs{Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				patches++
				if err := c.Patch(ctx, obj, patch, opts...); err != nil {
					return err
				}
				if scenario == "lost response" && patches == 1 {
					return errors.New("lost plan response")
				}
				return nil
			}}).Build()
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			before := scope.DeepCopy()
			calls := 0
			store := PlannerPlanStore{Reader: c, Writer: c, Validate: func(ctx context.Context, observed *tidev1.Stage, proposed *tidev1.StagePlanBinding) error {
				calls++
				if scenario == "validation rejected" {
					return errors.New("whole batch rejected")
				}
				if scenario == "changed during validation" && calls == 1 {
					observed.Spec.Title = "concurrent edit"
					return c.Update(ctx, observed)
				}
				for _, ref := range []tidev1.StageArtifactRef{proposed.Artifact, proposed.ChildrenManifest} {
					if _, err := ReadGitManifest(ctx, artifacts.Repository, ref, nil); err != nil {
						return err
					}
				}
				return nil
			}}
			if scenario == "stale" {
				scope.ResourceVersion = "obsolete"
			}
			got, err := store.Publish(ctx, scope, binding)
			if scenario == "lost response" {
				if err == nil {
					t.Fatal("lost response hidden")
				}
				got, err = store.Publish(ctx, scope, binding)
			}
			success := scenario == "publish" || scenario == "lost response"
			if success != (err == nil) {
				t.Fatalf("publication: %v", err)
			}
			if !success {
				if patches != 0 {
					t.Fatal("rejected plan mutated Stage")
				}
				return
			}
			if !reflect.DeepEqual(got.Spec.Plan, binding) || !reflect.DeepEqual(got.Status, before.Status) {
				t.Fatal("publication altered status or binding")
			}
			rv := got.ResourceVersion
			again, err := store.Publish(ctx, scope, binding)
			if err != nil || again.ResourceVersion != rv || patches != 1 {
				t.Fatalf("retry rewrote plan: %v patches=%d", err, patches)
			}
		})
	}
}
