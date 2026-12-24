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
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// currentReadCounter counts live API reads and can change the API state
// immediately before one selected read.
type currentReadCounter struct {
	client.Client
	gets   map[string]int
	lists  map[string]int
	last   map[string]int
	total  int
	before func(read int)
}

func (r *currentReadCounter) observe() {
	r.total++
	if r.before != nil {
		r.before(r.total)
	}
}

func (r *currentReadCounter) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	r.observe()
	r.gets[fmt.Sprintf("%T/%s", out, key.Name)]++
	r.last[key.Name] = r.total
	return r.Client.Get(ctx, key, out, opts...)
}

func (r *currentReadCounter) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	r.observe()
	r.lists[fmt.Sprintf("%T", out)]++
	return r.Client.List(ctx, out, opts...)
}

func countCurrentReads(api client.Client) *currentReadCounter {
	return &currentReadCounter{Client: api, gets: make(map[string]int), lists: make(map[string]int), last: make(map[string]int)}
}

// Nested acceptance must not multiply live API reads by containment depth. One
// proof reads each object, then independently fences it before returning.
func TestNestedOutcomeLimitsRepeatedCurrentReads(t *testing.T) {
	t.Parallel()
	api, repo, _, scopes := nestedOutcomeFixture(t, true)
	total := 0
	for n := range 2 {
		counter := countCurrentReads(api)
		if _, err := ReadOutcomeSubject(context.Background(), counter, repo, scopes[0]); err != nil {
			t.Fatal(err)
		}
		t.Logf("observation %d live reads: %d gets=%v lists=%v", n, counter.total, counter.gets, counter.lists)
		for object, reads := range counter.gets {
			limit := 2
			if object == "*v1alpha3.Project/"+scopes[0].Spec.ProjectRef.Name {
				limit = 6 // Each complete inventory also fences its Project twice.
			}
			if reads > limit {
				t.Errorf("one subject proof read %s %d times, want at most %d", object, reads, limit)
			}
		}
		for kind, reads := range counter.lists {
			if reads > 2 {
				t.Errorf("one subject proof listed %s %d times, want at most 2", kind, reads)
			}
		}
		if n == 0 {
			total = counter.total
		} else if counter.total != total {
			t.Fatalf("later proof reused earlier API reads: %d then %d", total, counter.total)
		}
	}
}

// Any change that a later live read of the same Stage could observe must fail
// the proof. A change after its final fence read linearizes after the proof.
func TestNestedOutcomeFencesChangeAtEveryCurrentRead(t *testing.T) {
	t.Parallel()
	_, original, project, scopes := nestedOutcomeFixture(t, true)
	api, repo, _, stages := copyNestedOutcome(t, original, project, scopes)
	baseline := countCurrentReads(api)
	if _, err := ReadOutcomeSubject(context.Background(), baseline, repo, stages[0]); err != nil {
		t.Fatal(err)
	}
	for index := range stages {
		for read := 2; read <= baseline.total; read++ {
			api, repo, _, stages := copyNestedOutcome(t, original, project, scopes)
			counter := countCurrentReads(api)
			changed := false
			counter.before = func(current int) {
				if current != read {
					return
				}
				var scope tidev1.Stage
				if err := api.Get(context.Background(), client.ObjectKeyFromObject(stages[index]), &scope); err != nil {
					t.Error(err)
					return
				}
				scope.Spec.Goal = "Changed during observation"
				if err := api.Update(context.Background(), &scope); err != nil {
					t.Error(err)
					return
				}
				changed = true
			}
			subject, err := ReadOutcomeSubject(context.Background(), counter, repo, stages[0])
			if !changed {
				t.Fatalf("Stage %d change before read %d did not run", index, read)
			}
			if read <= counter.last[stages[index].Name] && (err == nil || subject != nil) {
				t.Errorf("Stage %d change before read %d of %d was accepted", index, read, counter.total)
			}
		}
	}
}

// Each case changes the API after one kind of shared read. Object and inventory
// reads are fenced separately, so neither may rely on the other being present.
func TestCurrentObservationFencesEverySharedRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, original, project, scopes := nestedOutcomeFixture(t)
	readObject := func(object client.Object) func(client.Reader, *tidev1.Project) error {
		return func(reader client.Reader, _ *tidev1.Project) error {
			return reader.Get(ctx, client.ObjectKeyFromObject(object), object.DeepCopyObject().(client.Object))
		}
	}
	readInventory := func(reader client.Reader, project *tidev1.Project) error {
		_, err := ReadProjectInventory(ctx, reader, project)
		return err
	}
	update := func(object client.Object) func(client.Client) error {
		return func(api client.Client) error {
			current := object.DeepCopyObject().(client.Object)
			if err := api.Get(ctx, client.ObjectKeyFromObject(object), current); err != nil {
				return err
			}
			current.SetAnnotations(map[string]string{"changed": "true"})
			return api.Update(ctx, current)
		}
	}
	remove := func(api client.Client) error {
		var current tidev1.Stage
		if err := api.Get(ctx, client.ObjectKeyFromObject(scopes[1]), &current); err != nil {
			return err
		}
		current.Finalizers = nil
		if err := api.Update(ctx, &current); err != nil {
			return err
		}
		return api.Delete(ctx, &current)
	}
	create := func(name, uid, key string) func(client.Client) error {
		return func(api client.Client) error {
			added := scopes[1].DeepCopy()
			added.Name, added.UID, added.ResourceVersion = name, types.UID(uid), ""
			added.Spec.ParentAdmission.ChildKey = key
			return api.Create(ctx, added)
		}
	}
	replace := func(api client.Client) error {
		if err := remove(api); err != nil {
			return err
		}
		return create(scopes[1].Name, "replacement-uid", scopes[1].Spec.ParentAdmission.ChildKey)(api)
	}
	for _, tc := range []struct {
		name   string
		read   func(client.Reader, *tidev1.Project) error
		change func(client.Client) error
		accept bool
	}{
		{name: "unchanged object", read: readObject(scopes[1]), change: func(client.Client) error { return nil }, accept: true},
		{name: "unchanged inventory", read: readInventory, change: func(client.Client) error { return nil }, accept: true},
		{name: "object updated", read: readObject(scopes[1]), change: update(scopes[1])},
		{name: "object removed", read: readObject(scopes[1]), change: remove},
		{name: "object replaced", read: readObject(scopes[1]), change: replace},
		{name: "Project updated", read: readObject(project), change: update(project)},
		{name: "inventory Project updated", read: readInventory, change: update(project)},
		{name: "inventory Stage updated", read: readInventory, change: update(scopes[1])},
		{name: "inventory Stage removed", read: readInventory, change: remove},
		{name: "inventory Stage replaced", read: readInventory, change: replace},
		{name: "inventory Stage added", read: readInventory, change: create("stage-added", "added-uid", "added")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api, _, project, _ := copyNestedOutcome(t, original, project, scopes)
			value, err := observeCurrentRead(ctx, api, func(reader client.Reader) (bool, error) {
				if err := tc.read(reader, project); err != nil {
					t.Fatal("initial read failed", err)
				}
				if err := tc.change(api); err != nil {
					t.Fatal("fixture change failed", err)
				}
				return true, nil
			})
			if (err == nil) != tc.accept || value != tc.accept {
				t.Fatalf("accepted=%t err=%v, want accepted=%t", value, err, tc.accept)
			}
			// A new version of the same object is a race a fresh read resolves;
			// removal, replacement and changed membership stay failures.
			requireObservationRace(t, err, strings.HasSuffix(tc.name, "updated"))
		})
	}
}

// Only successful Project, Stage and Task reads are shared, and only until the
// observation ends. Lease authority and absence must always be read live.
func TestCurrentObservationLimitsSharing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, _, _, scopes := nestedOutcomeFixture(t)
	counter := countCurrentReads(api)
	key := client.ObjectKeyFromObject(scopes[1])
	missing := client.ObjectKey{Namespace: key.Namespace, Name: "missing"}
	var retained client.Reader
	if _, err := observeCurrentRead(ctx, counter, func(reader client.Reader) (bool, error) {
		retained = reader
		for range 2 {
			var scope tidev1.Stage
			if err := reader.Get(ctx, key, &scope); err != nil {
				return false, err
			}
			if scope.Spec.Goal != scopes[1].Spec.Goal {
				t.Error("caller mutation changed the shared read")
			}
			scope.Spec.Goal = "caller mutation"
			if err := reader.Get(ctx, missing, &tidev1.Stage{}); err == nil {
				t.Error("missing Stage was found")
			}
			_ = reader.Get(ctx, missing, &coordinationv1.Lease{})
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if reads := counter.gets["*v1alpha3.Stage/"+key.Name]; reads != 2 {
		t.Errorf("shared Stage was read %d times, want one read and one fence", reads)
	}
	for _, object := range []string{"*v1alpha3.Stage/missing", "*v1.Lease/missing"} {
		if reads := counter.gets[object]; reads != 2 {
			t.Errorf("%s was read live %d times, want 2", object, reads)
		}
	}
	if err := retained.Get(ctx, key, &tidev1.Stage{}); err != nil || counter.gets["*v1alpha3.Stage/"+key.Name] != 3 {
		t.Error("reader kept shared evidence after its observation ended", err)
	}
}
