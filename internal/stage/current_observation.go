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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// currentObservation shares live Project, Stage and Task reads within one
// synchronous read-only proof, as nativeObservation does for Git evidence.
// Nested acceptance checks the same ancestry at every level; repeated reads
// multiply with depth without extending authority past the last of them.
// Before success, every shared read is repeated against the live API. Other
// kinds, read options and failed reads always use the original reader.
type currentObservation struct {
	client.Reader
	objects   map[currentObjectKey]client.Object
	inventory *ProjectInventory
	active    bool
	// freshInventory lists each inventory where it is read instead of sharing
	// and relisting one; its Project reads are still shared and fenced.
	freshInventory bool
}

type currentObjectKey struct {
	kind reflect.Type
	name client.ObjectKey
}

// observeCurrentRead starts one observation, or joins the caller's. The
// callback must be synchronous and read-only. Nothing it read may authorize a
// write, dispatch or later validation after the observation ends.
func observeCurrentRead[T any](ctx context.Context, reader client.Reader, read func(client.Reader) (T, error)) (T, error) {
	return observeCurrent(ctx, reader, false, read)
}

func observeCurrent[T any](ctx context.Context, reader client.Reader, freshInventory bool, read func(client.Reader) (T, error)) (T, error) {
	var zero T
	if reader == nil {
		return read(reader)
	}
	if shared, ok := reader.(*currentObservation); ok && shared.active {
		return read(reader)
	}
	o := &currentObservation{Reader: reader, objects: make(map[currentObjectKey]client.Object), active: true, freshInventory: freshInventory}
	defer func() {
		o.active = false
		o.objects = nil
		o.inventory = nil
	}()
	value, err := read(o)
	if err != nil {
		return zero, err
	}
	if err := o.fence(ctx); err != nil {
		return zero, err
	}
	return value, nil
}

// observeCurrentObjects shares Project, Stage and Task reads by key within one
// synchronous read-only proof and repeats each once before success, as
// observeCurrentRead does, but lists inventories where they are read. A proof
// that lists once gains nothing from a shared inventory that must be listed
// again to fence it; its repeated ancestry and identity reads still collapse.
func observeCurrentObjects[T any](ctx context.Context, reader client.Reader, read func(client.Reader) (T, error)) (T, error) {
	return observeCurrent(ctx, reader, true, read)
}

func (o *currentObservation) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	shared := false
	switch out.(type) {
	case *tidev1.Project, *tidev1.Stage, *tidev1.Task:
		shared = o.active && len(opts) == 0
	}
	if !shared {
		return o.Reader.Get(ctx, key, out, opts...)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id := currentObjectKey{kind: reflect.TypeOf(out), name: key}
	if observed, ok := o.objects[id]; ok {
		copyCurrentObject(observed, out)
		return nil
	}
	if err := o.Reader.Get(ctx, key, out); err != nil {
		return err
	}
	o.objects[id] = out.DeepCopyObject().(client.Object)
	return nil
}

func copyCurrentObject(observed, out client.Object) {
	switch source := observed.(type) {
	case *tidev1.Project:
		source.DeepCopyInto(out.(*tidev1.Project))
	case *tidev1.Stage:
		source.DeepCopyInto(out.(*tidev1.Stage))
	case *tidev1.Task:
		source.DeepCopyInto(out.(*tidev1.Task))
	}
}

func (o *currentObservation) projectInventory(ctx context.Context, expected *tidev1.Project) (*ProjectInventory, error) {
	if o.inventory == nil {
		inventory, err := readProjectInventory(ctx, o.Reader, expected)
		if err != nil {
			return nil, err
		}
		o.inventory = inventory
	}
	project := o.inventory.Project
	if project.UID != expected.UID || project.Name != expected.Name || project.Namespace != expected.Namespace {
		return nil, fmt.Errorf("project identity or resourceVersion changed")
	}
	if expected.ResourceVersion != "" && expected.ResourceVersion != project.ResourceVersion {
		return nil, ErrInventoryVersionChanged
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	copied := &ProjectInventory{Project: project.DeepCopy()}
	for n := range o.inventory.Stages {
		copied.Stages = append(copied.Stages, *o.inventory.Stages[n].DeepCopy())
	}
	for n := range o.inventory.Tasks {
		copied.Tasks = append(copied.Tasks, *o.inventory.Tasks[n].DeepCopy())
	}
	return copied, nil
}

// fence starts after every shared read has completed, so one instant exists at
// which all returned observations were simultaneously current.
func (o *currentObservation) fence(ctx context.Context) error {
	if err := o.fenceInventory(ctx); err != nil {
		return err
	}
	for id, observed := range o.objects {
		fresh := reflect.New(id.kind.Elem()).Interface().(client.Object)
		if err := o.Reader.Get(ctx, id.name, fresh); err != nil {
			return err
		}
		if err := FenceVersion("current API evidence changed during observation", observed, fresh, reflect.DeepEqual(fresh.GetDeletionTimestamp(), observed.GetDeletionTimestamp())); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Current Stage versions and the complete graph topology must match. An
// unrelated Task's status may advance; Tasks used as evidence are also read
// individually, so their exact versions are fenced with the other objects.
func (o *currentObservation) fenceInventory(ctx context.Context) error {
	if o.inventory == nil {
		return nil
	}
	fresh, err := readProjectInventory(ctx, o.Reader, o.inventory.Project)
	if err != nil {
		return err
	}
	before, err := o.inventory.CurrentGraph()
	if err != nil {
		return err
	}
	after, err := fresh.CurrentGraph()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before.Scopes, after.Scopes) {
		return fmt.Errorf("current Project graph changed during observation")
	}
	for _, scope := range before.Scopes {
		if scope.Scope.Kind == kindStage && before.ResourceVersions[scope.Scope.UID] != after.ResourceVersions[scope.Scope.UID] {
			return ObservationChanged("current Stage changed during observation")
		}
	}
	return nil
}
