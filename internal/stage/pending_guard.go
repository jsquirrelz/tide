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

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PendingAdmissionGuard pins one batch's immutable membership. CheckExclusive
// must confirm the caller's Project admission serialization; it is required and
// checked before and after authoritative reads. This guard does not acquire a
// lock or prove full manifest, policy, capability, graph or budget validity.
type PendingAdmissionGuard struct {
	Reader          client.Reader
	Namespace       string
	Project, Parent tidev1alpha3.ScopeRef
	Key             tidev1alpha3.StageRevisionKey
	ChildMode       string
	CheckExclusive  func(context.Context) error
}

// Check implements PendingChildStore.CheckPending for the original dependency-
// free intended child. It rejects an intent from another Project, namespace,
// parent, revision or child mode before looking up the parent.
func (g PendingAdmissionGuard) Check(ctx context.Context, child client.Object) error {
	if err := validatePendingChild(child); err != nil {
		return err
	}
	identity, _ := pendingIntentIdentity(PendingChildIntent{Pending: child})
	kind := kindStage
	if g.ChildMode == childModeTasks {
		kind = kindTask
	}
	if identity.Namespace != g.Namespace || identity.Project != g.Project || identity.Parent != g.Parent || identity.Key != g.Key || identity.Kind != kind {
		return fmt.Errorf("child does not belong to guarded admission batch")
	}
	_, _, err := g.Read(ctx)
	return err
}

// Read returns fresh Project/parent snapshots only while the exact batch remains
// pending and its bounded ancestry is valid. An already admitted revision,
// replaced Project/parent, changed proposal, deletion or lost exclusive ownership
// fails closed. Callers still fence all material reads at final publication.
func (g PendingAdmissionGuard) Read(ctx context.Context) (*tidev1alpha3.Project, client.Object, error) {
	if g.Reader == nil || g.CheckExclusive == nil || g.Namespace == "" || (g.ChildMode != childModeStages && g.ChildMode != childModeTasks) {
		return nil, nil, fmt.Errorf("pending guard requires direct reader, namespace, mode and exclusive admission check")
	}
	if err := validateSealParent(g.Project, g.Parent, g.Key); err != nil {
		return nil, nil, err
	}
	if err := g.CheckExclusive(ctx); err != nil {
		return nil, nil, err
	}
	var project tidev1alpha3.Project
	if err := g.Reader.Get(ctx, client.ObjectKey{Namespace: g.Namespace, Name: g.Project.Name}, &project); err != nil {
		return nil, nil, fmt.Errorf("read pending Project: %w", err)
	}
	if projectScope(&project) != g.Project || project.Namespace != g.Namespace {
		return nil, nil, fmt.Errorf("guarded Project incarnation changed")
	}
	var parent client.Object = &project
	if g.Parent.Kind == kindStage {
		var stage tidev1alpha3.Stage
		if err := g.Reader.Get(ctx, client.ObjectKey{Namespace: g.Namespace, Name: g.Parent.Name}, &stage); err != nil {
			return nil, nil, fmt.Errorf("read pending Stage: %w", err)
		}
		if string(stage.UID) != g.Parent.UID || stage.Name != g.Parent.Name || stage.Namespace != g.Namespace {
			return nil, nil, fmt.Errorf("guarded parent Stage incarnation changed")
		}
		ancestry, err := ReadAncestry(ctx, g.Reader, &stage)
		if err != nil {
			return nil, nil, err
		}
		if ancestry.Project.UID != project.UID || ancestry.Project.ResourceVersion != project.ResourceVersion {
			return nil, nil, fmt.Errorf("project changed while reading pending ancestry")
		}
		parent = &stage
	}
	ref, err := pendingParent(&project, parent, g.Key, g.ChildMode)
	if err != nil {
		return nil, nil, err
	}
	if ref != g.Parent {
		return nil, nil, fmt.Errorf("guarded parent membership changed")
	}
	if err := g.CheckExclusive(ctx); err != nil {
		return nil, nil, err
	}
	return &project, parent, nil
}
