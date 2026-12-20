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
	"reflect"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type acceptanceReadsKey struct{}
type acceptancePathKey struct{}
type currentAcceptancePathKey struct{}

func fenceAcceptedObjects(ctx context.Context, reader client.Reader) error {
	_, reads := withAcceptanceReads(ctx)
	for _, observed := range reads.objects {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if err := FenceVersion("accepted evidence changed during observation", observed, fresh, fresh.GetDeletionTimestamp().IsZero()); err != nil {
			return err
		}
	}
	return nil
}

// One synchronous observation owns this state. Historical receipts are checked
// afresh at every boundary, including their archives and accepted descendants.
// At most 64 distinct Stage receipts (each with a <=256 KiB input) are visited.
type acceptanceReads struct {
	owners  map[string]tidev1.StageArtifactRef
	tasks   map[string]tidev1.StageArtifactRef
	objects map[string]client.Object
}

func withAcceptanceReads(ctx context.Context) (context.Context, *acceptanceReads) {
	if reads, ok := ctx.Value(acceptanceReadsKey{}).(*acceptanceReads); ok {
		return ctx, reads
	}
	reads := &acceptanceReads{owners: make(map[string]tidev1.StageArtifactRef), tasks: make(map[string]tidev1.StageArtifactRef), objects: make(map[string]client.Object)}
	return context.WithValue(ctx, acceptanceReadsKey{}, reads), reads
}

func acceptanceReadPath(ctx context.Context, key any, uid string) (context.Context, error) {
	path, _ := ctx.Value(key).([]string)
	if len(path) >= 4 || slices.Contains(path, uid) {
		return nil, fmt.Errorf("stage acceptance ancestry is cyclic or exceeds depth bound")
	}
	next := append(slices.Clone(path), uid)
	return context.WithValue(ctx, key, next), nil
}

func (r *acceptanceReads) observeCurrent(object client.Object) error {
	uid := string(object.GetUID())
	if previous, ok := r.objects[uid]; ok {
		if reflect.TypeOf(previous) != reflect.TypeOf(object) || previous.GetNamespace() != object.GetNamespace() || previous.GetName() != object.GetName() {
			return fmt.Errorf("stage acceptance current descendant changed during observation")
		}
		if previous.GetResourceVersion() != object.GetResourceVersion() {
			return ObservationChanged("stage acceptance current descendant changed during observation")
		}
		return nil
	}
	if len(r.objects) >= 321 { // One Project, at most 64 Stages and 256 Tasks.
		return fmt.Errorf("stage acceptance current observation exceeds scope bound")
	}
	r.objects[uid] = object.DeepCopyObject().(client.Object)
	return nil
}

func (r *acceptanceReads) observe(ref tidev1.StageArtifactRef) error {
	if _, task := r.tasks[ref.SourceUID]; task {
		return fmt.Errorf("stage acceptance UID reused by a Task")
	}
	if previous, ok := r.owners[ref.SourceUID]; ok {
		if previous != ref {
			return fmt.Errorf("stage acceptance observation contains conflicting owner receipts")
		}
		return nil
	}
	if len(r.owners) >= 64 {
		return fmt.Errorf("stage acceptance observation exceeds retained Stage bound")
	}
	r.owners[ref.SourceUID] = ref
	return nil
}

func (r *acceptanceReads) observeTask(ref tidev1.StageArtifactRef) error {
	if _, scope := r.owners[ref.SourceUID]; scope {
		return fmt.Errorf("task acceptance UID reused by a Stage")
	}
	if previous, ok := r.tasks[ref.SourceUID]; ok {
		if previous != ref {
			return fmt.Errorf("stage acceptance observation contains conflicting Task receipts")
		}
		return nil
	}
	if len(r.tasks) >= 256 {
		return fmt.Errorf("stage acceptance observation exceeds retained Task bound")
	}
	r.tasks[ref.SourceUID] = ref
	return nil
}
