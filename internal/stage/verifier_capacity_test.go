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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func outcomeCapacityExecution(t *testing.T, scope *tidev1.Stage) *tidev1.StageOutcomeExecution {
	t.Helper()
	input := tidev1.StageArtifactRef{Path: outcomeCheckInputPath, Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(scope.UID)}
	e, err := NewOutcomeExecution(scope, input, tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("d", 64)}, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestOutcomeSharedVerifierAncestorCapacity(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"outer full", "own full", "Project full", "available", "existing candidate", "Task check sibling", "other root", "Unknown unsettled", "Unknown settled", "Completed unsettled", "Completed settled", "Failed unsettled", "deleting sibling", "superseded sibling", "missing original parent", "parent cycle", "excessive depth", "wrong Project", "invalid receipt", "settlement cost missing", "duplicate UID", "zero Project limit"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project"}}
			root := projectScope(project)
			outer := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer", Namespace: "test", UID: "outer"}, Spec: tidev1.StageSpec{ProjectRef: root, ParentRef: root, Concurrency: &tidev1.StageConcurrency{Verifier: new(int32(1))}}}
			local := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "local", Namespace: "test", UID: "local"}, Spec: tidev1.StageSpec{ProjectRef: root, ParentRef: scopeIdentity(&outer), Concurrency: &tidev1.StageConcurrency{Verifier: new(int32(2))}}}
			sibling := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "old", Namespace: "test", UID: "old"}, Spec: tidev1.StageSpec{ProjectRef: root, ParentRef: scopeIdentity(&outer)}}
			sibling.Status.VerificationExecution = outcomeCapacityExecution(t, &sibling)
			ancestry := &Ancestry{Project: project, Stages: []*tidev1.Stage{&outer, &local}}
			limit, wantError := 2, true
			var tasks []tidev1.Task
			var extra []tidev1.Stage
			switch name {
			case "own full":
				outer.Spec.Concurrency.Verifier = new(int32(3))
				local.Spec.Concurrency.Verifier = new(int32(1))
				sibling.Spec.ParentRef = scopeIdentity(&local)
			case "Project full":
				outer.Spec.Concurrency.Verifier = new(int32(3))
				limit = 1
			case "available", "existing candidate":
				outer.Spec.Concurrency.Verifier = new(int32(2))
				wantError = false
				if name == "existing candidate" {
					local.Status.VerificationExecution = outcomeCapacityExecution(t, &local)
				}
			case "Task check sibling":
				sibling.Status.VerificationExecution = nil
				task := taskCheckCapacityFixture(t, "check", &tidev1.TaskStageRef{Name: "old", UID: "old", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "check"})
				tasks = append(tasks, task)
			case "other root":
				sibling.Spec.ParentRef = root
				wantError = false
			case "Unknown unsettled", "Unknown settled", "Completed unsettled", "Completed settled", "Failed unsettled":
				e := sibling.Status.VerificationExecution
				e.State = plannerUnknown
				if strings.HasPrefix(name, "Completed") {
					e.State = plannerCompleted
				} else if strings.HasPrefix(name, "Failed") {
					e.State = plannerFailed
				}
				e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: e.RequestedAt}
				e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1001, 0)))
				e.JobUID = "sibling-original-job"
				e.FinishedAt = new(metav1.NewTime(time.Unix(1002, 0)))
				if e.State == plannerCompleted {
					e.Output = &tidev1.StageArtifactRef{Path: "out.json", Commit: strings.Repeat("e", 40), SHA256: strings.Repeat("f", 64), SourceUID: string(sibling.UID), ExecutionID: e.ID}
				}
				if strings.HasSuffix(name, " settled") {
					e.Settled, e.SettledCostCents = true, new(int64(100))
					wantError = false
				}
			case "deleting sibling":
				sibling.DeletionTimestamp = new(metav1.NewTime(time.Unix(1002, 0)))
			case "superseded sibling":
				sibling.Spec.ParentAdmission.Revision = 99
			case "missing original parent":
				sibling.Spec.ParentRef.UID = "missing"
			case "parent cycle":
				sibling.Spec.ParentRef = scopeIdentity(&sibling)
			case "excessive depth":
				for i := range 3 {
					member := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("depth-%d", i), UID: types.UID(fmt.Sprintf("depth-%d", i))}, Spec: tidev1.StageSpec{ParentRef: root}}
					if i < 2 {
						member.Spec.ParentRef = tidev1.ScopeRef{Kind: kindStage, Name: fmt.Sprintf("depth-%d", i+1), UID: fmt.Sprintf("depth-%d", i+1)}
					}
					extra = append(extra, member)
				}
				outer.Spec.ParentRef = scopeIdentity(&extra[0])
			case "wrong Project":
				sibling.Spec.ParentRef = tidev1.ScopeRef{Kind: kindProject, Name: "other", UID: "other"}
			case "invalid receipt":
				sibling.Status.VerificationExecution.OwnerUID = "other"
			case "settlement cost missing":
				sibling.Status.VerificationExecution.Settled = true
			case "duplicate UID":
				sibling.UID = local.UID
			case "zero Project limit":
				limit = 0
			}
			inventory := &ProjectInventory{Stages: append([]tidev1.Stage{outer, local, sibling}, extra...), Tasks: tasks}
			err := checkOutcomeVerifierCapacity(&local, ancestry, inventory, limit)
			if (err != nil) != wantError {
				t.Fatal("outcome shared capacity differs", err, wantError)
			}
			// A full Project or ancestor ceiling clears when a sibling settles;
			// identity and receipt defects stay failures.
			invalid := map[string]bool{"missing original parent": true, "parent cycle": true, "excessive depth": true, "wrong Project": true, "invalid receipt": true, "settlement cost missing": true, "duplicate UID": true, "zero Project limit": true}
			full := wantError && !invalid[name]
			if o, ok := OutcomeOf(err); ok != full || ok && (o.Reason != "VerifierCapacityFull" || o.After != 5*time.Second) {
				t.Fatal("verifier capacity hold is not a typed wait", name, err)
			}
		})
	}
}

func scopeIdentity(scope *tidev1.Stage) tidev1.ScopeRef {
	return tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
}

func TestOutcomeCapacityAuthoritativeReadFence(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"available", "existing candidate", "stale candidate", "Project changed", "Stage changed", "Task changed", "Task moved", "Project moved while fencing", "Stage moved before list", "list failed", "missing list version", "cancelled", "deleting candidate"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, _, scope, tasks := outcomeSubjectObjects(t)
			if name == "existing candidate" {
				scope.Status.VerificationExecution = outcomeCapacityExecution(t, scope)
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if name == "stale candidate" {
				scope.ResourceVersion = "stale"
			}
			if name == "cancelled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if name == "deleting candidate" {
				scope.Finalizers = append(scope.Finalizers, "capacity-test-protection")
				if err := api.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if err := api.Delete(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			listed, fencing := false, false
			reader := interceptor.NewClient(api.(*containingFixtureReader).Client.(client.WithWatch), interceptor.Funcs{
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if name == "list failed" {
						return fmt.Errorf("injected inventory read failure")
					}
					if err := api.List(ctx, list, opts...); err != nil {
						return err
					}
					listed = true
					if v, ok := list.(*tidev1.StageList); ok && name == "Stage moved before list" {
						for n := range v.Items {
							v.Items[n].ResourceVersion = "moved"
						}
					}
					if name == "missing list version" {
						switch v := list.(type) {
						case *tidev1.StageList:
							v.ResourceVersion = ""
						case *tidev1.TaskList:
							v.ResourceVersion = ""
						}
					}
					return nil
				},
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil {
						return err
					}
					if listed {
						switch obj.(type) {
						case *tidev1.Project:
							if name == "Project changed" || name == "Project moved while fencing" && fencing {
								obj.SetResourceVersion("changed")
							}
						case *tidev1.Stage:
							if name == "Stage changed" {
								obj.SetResourceVersion("changed")
							}
						case *tidev1.Task:
							// Only the capacity fence reads Tasks after the inventory list.
							fencing = true
							if name == "Task changed" && obj.GetUID() == tasks[0].UID {
								obj.SetUID(types.UID("replacement"))
							}
							if name == "Task moved" {
								obj.SetResourceVersion("changed")
							}
						}
					}
					return nil
				},
			})
			err := VerifyOutcomeCapacity(ctx, reader, scope, 3)
			wantError := name != "available" && name != "existing candidate"
			if (err != nil) != wantError {
				t.Fatal("authoritative outcome capacity differs", name, err)
			}
			if wantError && name != "cancelled" {
				requireObservationRace(t, err, name == "stale candidate" || name == "Project changed" || name == "Stage changed" || name == "Task moved" || name == "Project moved while fencing" || name == "Stage moved before list")
			}
		})
	}
}
