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

// informer_bridge.go — translates controller-runtime watch events on the
// Stage-model TIDE CRDs (Project, Stage, Task) into hub.Publish calls keyed by
// the owning Project name.
//
// Plan 04-11 / DASH-03 wires the bridge once at boot via main.go:
//
//   mgr.Add(manager.RunnableFunc(func(ctx context.Context) error {
//       return api.BridgeInformerToHub(ctx, mgr.GetCache(), hub, log)
//   }))
//
// The manager starts the cache (which starts the informers) before
// running our Runnable; AddEventHandler is safe-to-call at any point and
// receives events for both initial-list AND ongoing watches.
//
// Project-key resolution reads the immutable authored Project reference,
// so no owner-chain lookup is needed:
//
//   Project → self
//   Stage   → .Spec.ProjectRef.Name
//   Task    → .Spec.ProjectRef.Name (Stage-owned Tasks only)
//
// An object without a Project reference is dropped at V(1) — a Task without
// spec.stageRef/projectRef belongs to the refused legacy topology.

package api

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/go-logr/logr"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/cmd/dashboard/hub"
)

// BridgeInformerToHub registers ResourceEventHandlers on the informers for
// the Project, Stage and Task kinds. Each handler resolves the owning Project
// name for the event's object, serializes a minimal JSON projection, and
// calls hub.Publish.
//
// The function returns once every informer has a handler attached; the
// bridge does not own a goroutine of its own — controller-runtime's
// informer reconciler drives the handler callbacks.
//
//nolint:logcheck // both ctx and logger are intentional here: ctx drives informer lifecycle, logger is the named bridge logger
func BridgeInformerToHub(ctx context.Context, c cache.Cache, h *hub.Hub, log logr.Logger) error {
	type kindWiring struct {
		obj        client.Object
		typePrefix string // "project", "stage", "task"
	}
	wirings := []kindWiring{
		{&tidev1alpha3.Project{}, "project"},
		{&tidev1alpha3.Stage{}, "stage"},
		{&tidev1alpha3.Task{}, "task"},
	}

	for _, w := range wirings {
		inf, err := c.GetInformer(ctx, w.obj)
		if err != nil {
			return fmt.Errorf("get informer for %T: %w", w.obj, err)
		}
		handler := newKindHandler(h, log, w.typePrefix)
		if _, err := inf.AddEventHandler(handler); err != nil {
			return fmt.Errorf("add event handler for %T: %w", w.obj, err)
		}
	}
	return nil
}

// newKindHandler returns a toolscache.ResourceEventHandler that closes
// over the project-key resolver + the hub + the per-kind event-type
// prefix. The prefix becomes the SSE `event:` field: "<prefix>.create",
// "<prefix>.update", "<prefix>.delete".
//
//nolint:logcheck // the logger is the named bridge logger
func newKindHandler(h *hub.Hub, log logr.Logger, typePrefix string) toolscache.ResourceEventHandler {
	publish := func(verb string, obj any) {
		co, ok := obj.(client.Object)
		if !ok {
			// DeletedFinalStateUnknown or non-object — try the tombstone
			// shape from client-go before giving up.
			if tomb, ok := obj.(toolscache.DeletedFinalStateUnknown); ok {
				if inner, ok := tomb.Obj.(client.Object); ok {
					co = inner
				}
			}
		}
		if co == nil {
			log.V(1).Info("informer event missing client.Object",
				"verb", verb, "kind", typePrefix)
			return
		}

		projectKey := resolveProjectKey(co)
		if projectKey == "" {
			log.V(1).Info("could not resolve project key; dropping event",
				"verb", verb, "kind", typePrefix, "name", co.GetName())
			return
		}

		payload := minimalProjection(co)
		buf, err := json.Marshal(payload)
		if err != nil {
			log.V(1).Info("failed to marshal projection",
				"verb", verb, "kind", typePrefix, "err", err)
			return
		}
		h.Publish(projectKey, hub.Event{
			Type: typePrefix + "." + verb,
			JSON: json.RawMessage(buf),
		})
	}

	return toolscache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			publish("create", obj)
		},
		UpdateFunc: func(_, newObj any) {
			publish("update", newObj)
		},
		DeleteFunc: func(obj any) {
			publish("delete", obj)
		},
	}
}

// resolveProjectKey returns the name of the Project that owns `obj`, or ""
// when the object carries no Project reference (callers drop the event).
func resolveProjectKey(obj client.Object) string {
	switch v := obj.(type) {
	case *tidev1alpha3.Project:
		return v.GetName()
	case *tidev1alpha3.Stage:
		return v.Spec.ProjectRef.Name
	case *tidev1alpha3.Task:
		if v.Spec.StageRef == nil || v.Spec.ProjectRef == nil {
			return ""
		}
		return v.Spec.ProjectRef.Name
	default:
		return ""
	}
}

// minimalProjection is the JSON shape published on every event. We
// deliberately do NOT serialize the full CRD — managedFields,
// resourceVersion churn, and the heavy Spec/Status payloads would bloat
// the SSE wire by ~10×. The dashboard treats events as "ping that
// something changed for object X"; it re-fetches the detail via the
// existing GET endpoints when it needs full state.
//
// Shape: { name, namespace, uid, kind, resourceVersion[, phase][, stageRef] }
//   - name + namespace + uid identify the object uniquely
//   - kind lets the frontend route the update to the right scope
//   - phase is the Project/Task status.phase where the kind carries one
//   - stageRef names a Task's parent Stage
//   - resourceVersion lets the frontend de-dupe rapid update bursts
func minimalProjection(obj client.Object) map[string]string {
	p := map[string]string{
		"name":            obj.GetName(),
		"namespace":       obj.GetNamespace(),
		"uid":             string(obj.GetUID()),
		"resourceVersion": obj.GetResourceVersion(),
	}
	switch v := obj.(type) {
	case *tidev1alpha3.Project:
		p["kind"] = "Project"
		p["phase"] = v.Status.Phase
	case *tidev1alpha3.Stage:
		p["kind"] = "Stage"
	case *tidev1alpha3.Task:
		p["kind"] = "Task"
		p["phase"] = v.Status.Phase
		if v.Spec.StageRef != nil {
			p["stageRef"] = v.Spec.StageRef.Name
		}
	}
	return p
}
