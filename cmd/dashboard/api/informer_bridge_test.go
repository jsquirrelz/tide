/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
*/

// Plan 04-11 Task 1 — informer_bridge_test.go: covers the per-kind
// project-key resolution and event projection for the Stage-model kinds
// (Project, Stage, Task) and the high-level BridgeInformerToHub wiring
// against a mock cache.
//
// We unit-test the projection helpers exhaustively (pure functions on
// CRDs) and smoke-test BridgeInformerToHub against a fakeCache that
// records every GetInformer + AddEventHandler call.

package api

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/testr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/cmd/dashboard/hub"
)

func bridgeStageTask(projectRef *tidev1alpha3.ScopeRef, stageRef *tidev1alpha3.TaskStageRef) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-1", Namespace: "default", UID: "task-uid"},
		Spec:       tidev1alpha3.TaskSpec{ProjectRef: projectRef, StageRef: stageRef},
		Status:     tidev1alpha3.TaskStatus{Phase: "Running"},
	}
}

// TestResolveProjectKey — a Project resolves to itself; a Stage and a
// Stage-owned Task resolve through their authored Project reference; a Task
// without Stage references (refused legacy topology) resolves to "".
func TestResolveProjectKey(t *testing.T) {
	ref := &tidev1alpha3.ScopeRef{Kind: "Project", Name: "alpha", UID: "alpha-uid"}
	stageRef := &tidev1alpha3.TaskStageRef{Name: "stage-1", UID: "stage-uid", Revision: 1}
	for _, tc := range []struct {
		name string
		obj  client.Object
		want string
	}{
		{"project", &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "alpha"}}, "alpha"},
		{"stage", &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage-1"}, Spec: tidev1alpha3.StageSpec{ProjectRef: *ref, ParentRef: *ref}}, "alpha"},
		{"stage task", bridgeStageTask(ref, stageRef), "alpha"},
		{"task without stageRef", bridgeStageTask(ref, nil), ""},
		{"task without projectRef", bridgeStageTask(nil, stageRef), ""},
		{"unsupported kind", &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "pod"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveProjectKey(tc.obj); got != tc.want {
				t.Errorf("project key = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestInformerBridgeWiresStageKinds asserts BridgeInformerToHub against a
// fakeCache that records GetInformer calls: handlers are registered for
// Project, Stage and Task.
func TestInformerBridgeWiresStageKinds(t *testing.T) {
	fc := newFakeCache(testInformerScheme(t))
	h := hub.NewHub(testr.New(t))

	if err := BridgeInformerToHub(context.Background(), fc, h, testr.New(t)); err != nil {
		t.Fatalf("BridgeInformerToHub: %v", err)
	}

	for _, kind := range []string{"Project", "Stage", "Task"} {
		if !fc.handlerRegisteredFor(kind) {
			t.Errorf("BridgeInformerToHub did not AddEventHandler for kind %q", kind)
		}
	}
	if len(fc.informers) != 3 {
		t.Errorf("registered informers for %v, want exactly Project, Stage, Task", mapKeys(fc.informers))
	}
}

// TestInformerBridgePublishesOnAdd confirms a synthetic OnAdd against the
// registered Project handler results in hub.Publish being called with the
// right project name + a JSON projection body.
func TestInformerBridgePublishesOnAdd(t *testing.T) {
	fc := newFakeCache(testInformerScheme(t))
	h := hub.NewHub(testr.New(t))

	if err := BridgeInformerToHub(context.Background(), fc, h, testr.New(t)); err != nil {
		t.Fatalf("BridgeInformerToHub: %v", err)
	}

	// Subscribe BEFORE firing the synthetic event so we capture it.
	sub := h.Subscribe("alpha", 0)
	defer h.Unsubscribe(sub)

	handler := fc.handlerForKind("Project")
	if handler == nil {
		t.Fatal("no Project handler registered")
	}
	handler.OnAdd(&tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "alpha", Namespace: "default"},
		Status:     tidev1alpha3.ProjectStatus{Phase: "Running"},
	}, false)

	select {
	case ev := <-sub.Events():
		if ev.Type != "project.create" {
			t.Errorf("event Type = %q, want %q", ev.Type, "project.create")
		}
		var payload map[string]any
		if err := json.Unmarshal(ev.JSON, &payload); err != nil {
			t.Fatalf("unmarshal payload: %v", err)
		}
		if payload["name"] != "alpha" {
			t.Errorf("payload name = %v, want alpha", payload["name"])
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("hub.Publish was not called within 200ms of OnAdd")
	}
}

// TestInformerBridgePublishesStageTaskUnderProjectKey confirms Stage and
// Stage-owned Task events publish against the authored Project key, and a
// Task without Stage references publishes nothing.
func TestInformerBridgePublishesStageTaskUnderProjectKey(t *testing.T) {
	fc := newFakeCache(testInformerScheme(t))
	h := hub.NewHub(testr.New(t))
	if err := BridgeInformerToHub(context.Background(), fc, h, testr.New(t)); err != nil {
		t.Fatalf("BridgeInformerToHub: %v", err)
	}

	sub := h.Subscribe("alpha", 0)
	defer h.Unsubscribe(sub)

	ref := tidev1alpha3.ScopeRef{Kind: "Project", Name: "alpha", UID: "alpha-uid"}
	fc.handlerForKind("Task").OnAdd(bridgeStageTask(&ref, nil), false)
	fc.handlerForKind("Stage").OnAdd(&tidev1alpha3.Stage{
		ObjectMeta: metav1.ObjectMeta{Name: "stage-1", Namespace: "default", UID: "stage-uid"},
		Spec:       tidev1alpha3.StageSpec{ProjectRef: ref, ParentRef: ref},
	}, false)
	fc.handlerForKind("Task").OnUpdate(nil, bridgeStageTask(&ref, &tidev1alpha3.TaskStageRef{Name: "stage-1", UID: "stage-uid", Revision: 1}))

	want := []struct{ event, kind string }{{"stage.create", "Stage"}, {"task.update", "Task"}}
	for _, w := range want {
		select {
		case ev := <-sub.Events():
			var payload map[string]string
			if err := json.Unmarshal(ev.JSON, &payload); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}
			if ev.Type != w.event || payload["kind"] != w.kind || payload["uid"] == "" {
				t.Errorf("event %q payload %v, want %s of kind %s with uid", ev.Type, payload, w.event, w.kind)
			}
			if w.kind == "Task" && payload["stageRef"] != "stage-1" {
				t.Errorf("task payload stageRef = %q, want stage-1", payload["stageRef"])
			}
		case <-time.After(200 * time.Millisecond):
			t.Fatalf("no %s event within 200ms", w.event)
		}
	}
	select {
	case ev := <-sub.Events():
		t.Fatalf("unexpected extra event %q: %s", ev.Type, ev.JSON)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestInformerBridgePublishesOnStatusOnlyProjectUpdate pins the contract that
// status-only Project updates MUST publish through the informer bridge: the
// controller's status-only patches (e.g. a BudgetBlocked condition) produce an
// informer UpdateFunc call which must reach hub.Publish("alpha",
// "project.update").
//
// Today newKindHandler's UpdateFunc publishes unconditionally (no old/new diff
// filter). This test pins that contract so a future "skip no-op updates"
// optimization cannot silently filter status-only condition changes.
func TestInformerBridgePublishesOnStatusOnlyProjectUpdate(t *testing.T) {
	fc := newFakeCache(testInformerScheme(t))
	h := hub.NewHub(testr.New(t))

	if err := BridgeInformerToHub(context.Background(), fc, h, testr.New(t)); err != nil {
		t.Fatalf("BridgeInformerToHub: %v", err)
	}

	// Subscribe BEFORE firing the synthetic event so we capture it.
	sub := h.Subscribe("alpha", 0)
	defer h.Unsubscribe(sub)

	handler := fc.handlerForKind("Project")
	if handler == nil {
		t.Fatal("no Project handler registered")
	}

	// oldObj and newObj are identical Projects except:
	//   - newObj.Status.Conditions gains a True BudgetBlocked metav1.Condition
	//   - newObj.ResourceVersion is bumped ("1" → "2")
	// This mirrors the shape of a controller status-only MergeFrom patch.
	oldObj := &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "alpha",
			Namespace:       "default",
			ResourceVersion: "1",
		},
		Status: tidev1alpha3.ProjectStatus{Phase: "Running"},
	}
	newObj := &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "alpha",
			Namespace:       "default",
			ResourceVersion: "2",
		},
		Status: tidev1alpha3.ProjectStatus{
			Phase: "Running",
			Conditions: []metav1.Condition{
				{
					Type:               tidev1alpha3.ConditionBudgetBlocked,
					Status:             metav1.ConditionTrue,
					Reason:             "BudgetCapReached",
					Message:            "cap reached",
					LastTransitionTime: metav1.Now(),
				},
			},
		},
	}

	handler.OnUpdate(oldObj, newObj)

	select {
	case ev := <-sub.Events():
		if ev.Type != "project.update" {
			t.Errorf("event Type = %q, want %q", ev.Type, "project.update")
		}
		var payload map[string]any
		if err := json.Unmarshal(ev.JSON, &payload); err != nil {
			t.Fatalf("unmarshal payload: %v", err)
		}
		if payload["name"] != "alpha" {
			t.Errorf("payload name = %v, want alpha", payload["name"])
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("hub.Publish was not called within 200ms of OnUpdate (status-only Project update)")
	}
}

// mapKeys returns the keys of a string-keyed map for test diagnostics.
func mapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// testInformerScheme returns a runtime.Scheme populated with all v1alpha3
// types + corev1 (needed by logs_sse_test.go for Pod registration). Same
// shape as the controller's scheme but bare so this test stays fast.
func testInformerScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme(v1alpha3): %v", err)
	}
	if err := corev1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme(corev1): %v", err)
	}
	return s
}

// fakeCache implements the minimal cache.Informers surface BridgeInformerToHub
// needs: GetInformer returning a fakeInformer that records AddEventHandler
// calls. The remainder of the cache.Cache interface returns zero values —
// we never invoke those branches in this test.
type fakeCache struct {
	scheme    *runtime.Scheme
	mu        sync.Mutex
	informers map[string]*fakeInformer
}

func newFakeCache(scheme *runtime.Scheme) *fakeCache {
	return &fakeCache{
		scheme:    scheme,
		informers: make(map[string]*fakeInformer),
	}
}

func (f *fakeCache) handlerRegisteredFor(kind string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	inf, ok := f.informers[kind]
	if !ok {
		return false
	}
	return inf.handler != nil
}

func (f *fakeCache) handlerForKind(kind string) toolscache.ResourceEventHandler {
	f.mu.Lock()
	defer f.mu.Unlock()
	inf, ok := f.informers[kind]
	if !ok {
		return nil
	}
	return inf.handler
}

// GetInformer satisfies cache.Informers. We extract the kind name from the
// runtime object's GVK (registered via the scheme) and return our fake
// informer per kind.
func (f *fakeCache) GetInformer(_ context.Context, obj client.Object, _ ...cache.InformerGetOption) (cache.Informer, error) {
	gvks, _, err := f.scheme.ObjectKinds(obj)
	if err != nil {
		return nil, err
	}
	if len(gvks) == 0 {
		return nil, nil
	}
	kind := gvks[0].Kind
	f.mu.Lock()
	defer f.mu.Unlock()
	inf, ok := f.informers[kind]
	if !ok {
		inf = &fakeInformer{}
		f.informers[kind] = inf
	}
	return inf, nil
}

func (f *fakeCache) GetInformerForKind(_ context.Context, gvk schema.GroupVersionKind, _ ...cache.InformerGetOption) (cache.Informer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inf, ok := f.informers[gvk.Kind]
	if !ok {
		inf = &fakeInformer{}
		f.informers[gvk.Kind] = inf
	}
	return inf, nil
}

// RemoveInformer is a no-op for the bridge test (the bridge never calls
// it, but Cache requires it).
func (f *fakeCache) RemoveInformer(_ context.Context, _ client.Object) error {
	return nil
}

// Start is a no-op — production wiring runs the cache via the manager,
// not via the bridge.
func (f *fakeCache) Start(_ context.Context) error { return nil }

// WaitForCacheSync is a no-op — synchronously returns true.
func (f *fakeCache) WaitForCacheSync(_ context.Context) bool { return true }

// IndexField satisfies the FieldIndexer surface; never called by the
// bridge.
func (f *fakeCache) IndexField(_ context.Context, _ client.Object, _ string, _ client.IndexerFunc) error {
	return nil
}

// Read-side methods: the bridge never invokes them, but cache.Cache
// composes client.Reader so we stub them.
func (f *fakeCache) Get(_ context.Context, _ client.ObjectKey, _ client.Object, _ ...client.GetOption) error {
	return nil
}
func (f *fakeCache) List(_ context.Context, _ client.ObjectList, _ ...client.ListOption) error {
	return nil
}

// fakeInformer records the most recent handler added via AddEventHandler.
// The bridge only calls AddEventHandler; the other methods are stubs.
type fakeInformer struct {
	handler toolscache.ResourceEventHandler
}

func (f *fakeInformer) AddEventHandler(handler toolscache.ResourceEventHandler) (toolscache.ResourceEventHandlerRegistration, error) {
	f.handler = handler
	return nil, nil
}

func (f *fakeInformer) AddEventHandlerWithResyncPeriod(handler toolscache.ResourceEventHandler, _ time.Duration) (toolscache.ResourceEventHandlerRegistration, error) {
	f.handler = handler
	return nil, nil
}

func (f *fakeInformer) AddEventHandlerWithOptions(handler toolscache.ResourceEventHandler, _ toolscache.HandlerOptions) (toolscache.ResourceEventHandlerRegistration, error) {
	f.handler = handler
	return nil, nil
}

func (f *fakeInformer) RemoveEventHandler(_ toolscache.ResourceEventHandlerRegistration) error {
	return nil
}

func (f *fakeInformer) AddIndexers(_ toolscache.Indexers) error { return nil }

func (f *fakeInformer) HasSynced() bool { return true }

func (f *fakeInformer) HasSyncedChecker() toolscache.DoneChecker { return nil }

func (f *fakeInformer) IsStopped() bool { return false }
