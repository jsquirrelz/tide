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
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
)

// apiBudget counts the API requests one reconciler makes: reads by verb and
// kind, and Project admission Lease writes by the site named in the holder
// identity. Rates follow from these counts times the reconcile rate.
type apiBudget struct {
	client.Client
	mu     sync.Mutex
	counts map[string]int
}

func newAPIBudget(c client.Client) *apiBudget {
	return &apiBudget{Client: c, counts: map[string]int{}}
}

func (b *apiBudget) add(verb string, obj runtime.Object) {
	kind := "unknown"
	if gvk, err := apiutil.GVKForObject(obj, b.Scheme()); err == nil {
		kind = strings.TrimSuffix(gvk.Kind, "List")
	}
	if lease, ok := obj.(*coordinationv1.Lease); ok && verb != "GET" && lease.Spec.HolderIdentity != nil {
		site, _, _ := strings.Cut(*lease.Spec.HolderIdentity, "/")
		kind += "(" + site + ")"
	}
	b.mu.Lock()
	b.counts[verb+" "+kind]++
	b.mu.Unlock()
}

func (b *apiBudget) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	b.add("GET", obj)
	return b.Client.Get(ctx, key, obj, opts...)
}

func (b *apiBudget) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	b.add("LIST", list)
	return b.Client.List(ctx, list, opts...)
}

func (b *apiBudget) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	b.add("CREATE", obj)
	return b.Client.Create(ctx, obj, opts...)
}

func (b *apiBudget) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	b.add("PUT", obj)
	return b.Client.Update(ctx, obj, opts...)
}

func (b *apiBudget) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	b.add("PATCH", obj)
	return b.Client.Patch(ctx, obj, patch, opts...)
}

// Status writes wake the object's own watch, so they are counted apart.
func (b *apiBudget) Status() client.SubResourceWriter {
	return budgetStatus{SubResourceWriter: b.Client.Status(), budget: b}
}

type budgetStatus struct {
	client.SubResourceWriter
	budget *apiBudget
}

func (s budgetStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	s.budget.add("PUT status", obj)
	return s.SubResourceWriter.Update(ctx, obj, opts...)
}

func (s budgetStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	s.budget.add("PATCH status", obj)
	return s.SubResourceWriter.Patch(ctx, obj, patch, opts...)
}

// take returns and resets the counts.
func (b *apiBudget) take() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	counts := b.counts
	b.counts = map[string]int{}
	return counts
}

// leaseWrites counts claim writes outside the tolerated site. A release
// clears the holder, so it names no site and follows its own claim.
func (b *apiBudget) leaseWrites(counts map[string]int, tolerated string) int {
	writes := 0
	for key, n := range counts {
		claim := strings.HasPrefix(key, "PUT Lease(") || strings.HasPrefix(key, "CREATE Lease(")
		if claim && (tolerated == "" || !strings.HasSuffix(key, "("+tolerated+")")) {
			writes += n
		}
	}
	return writes
}

func formatBudget(counts map[string]int, reconciles int) string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%.1f", key, float64(counts[key])/float64(reconciles)))
	}
	return strings.Join(parts, " ")
}

// A Stage that can only wait is reconciled on every wake: its own status
// writes, any Project update, a parent or child change, every Task update in
// it and a dependent's evidence. Each such reconcile must take no Project
// admission Lease, and its reads multiply by the wake rate. The log line per
// state is the per-reconcile request budget; run with -v to read it.
func TestStageWaitingReconcileRequestBudget(t *testing.T) {
	const wakes = 5
	for _, state := range []struct {
		name    string
		prepare func(t *testing.T) (*StageReconciler, *tidev1.Stage)
		// tolerated names a Lease site this state still takes on every wake.
		tolerated string
	}{
		// The fixture parent's planner settled before cost receipts existed.
		// Such a historical producer has no archive to compare, so every wake
		// repeats its settlement under the Project Lease and patches Project and
		// Stage status. Planners settled by this manager carry a receipt and
		// take the Lease-free path.
		{name: "outcome waits on a running child", tolerated: "planner-output-recovery", prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, _, parent, api := configuredSyntheticOutcomeDispatch(t)
			var tasks tidev1.TaskList
			if err := api.List(context.Background(), &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) == 0 {
				t.Fatal("missing fixture Tasks", err)
			}
			child := &tasks.Items[0]
			child.Status.StageCheckExecution = nil
			if err := api.Status().Update(context.Background(), child); err != nil {
				t.Fatal(err)
			}
			return r, parent
		}},
		{name: "outcome Job running", prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, p, s, job := terminalSyntheticOutcome(t)
			if err := os.Remove(filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")); err != nil {
				t.Fatal(err)
			}
			started := metav1.Now()
			job.Status = batchv1.JobStatus{Active: 1, StartTime: &started}
			if err := r.Status().Update(context.Background(), job); err != nil {
				t.Fatal(err)
			}
			return r, s
		}},
		{name: "accepted", prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, _, s, _ := syntheticStageVerdict(t, dispatch.VerdictApproved)
			for range 3 {
				if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
					t.Fatal(err)
				}
			}
			return r, s
		}},
	} {
		t.Run(state.name, func(t *testing.T) {
			r, scope := state.prepare(t)
			budget := newAPIBudget(r.Client)
			r.Client, r.APIReader = budget, budget
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
			total := map[string]int{}
			for range wakes {
				result, err := r.Reconcile(context.Background(), request)
				counts := budget.take()
				if budget.leaseWrites(counts, state.tolerated) != 0 {
					t.Errorf("a waiting reconcile wrote the Project Lease: %s (result=%+v err=%v)", formatBudget(counts, 1), result, err)
				}
				for key, n := range counts {
					total[key] += n
				}
			}
			t.Logf("per reconcile: %s", formatBudget(total, wakes))
		})
	}
}
