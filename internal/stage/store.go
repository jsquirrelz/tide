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
	"bytes"
	"context"
	"fmt"
	"reflect"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PendingChildCollisionReason is the Waiting reason of a parent whose pending
// child name or current membership is held by an object it does not control.
const PendingChildCollisionReason = "PendingChildCollision"

// PendingChildStore provides guarded child creation, finalization and verification.
// Reader must bypass
// caches. CheckPending must revalidate the parent revision and the caller's
// Project admission serialization before a write; it is mandatory. The caller
// validates the complete manifest before invoking this store for any child.
// No revision seal or billable dispatch occurs here.
type PendingChildStore struct {
	Writer       client.Writer
	Reader       client.Reader
	CheckPending func(context.Context, client.Object) error
}

// Ensure creates or recovers one exact pending child without updating an
// existing object. A lost Create response returns an error; a later call reads
// the committed object and verifies ownership/content rather than duplicating it.
func (s PendingChildStore) Ensure(ctx context.Context, desired client.Object) (client.Object, error) {
	if s.Writer == nil || s.Reader == nil || s.CheckPending == nil {
		return nil, fmt.Errorf("pending child writer, authoritative reader and admission guard are required")
	}
	if err := validatePendingChild(desired); err != nil {
		return nil, err
	}
	if err := s.CheckPending(ctx, desired); err != nil {
		return nil, fmt.Errorf("check pending admission: %w", err)
	}
	current := desired.DeepCopyObject().(client.Object)
	key := client.ObjectKeyFromObject(desired)
	err := s.Reader.Get(ctx, key, current)
	if apierrors.IsNotFound(err) {
		// Recheck immediately before Create: the first read may have waited on the
		// API server. Cross-object atomicity still belongs to Project serialization.
		if err = s.CheckPending(ctx, desired); err != nil {
			return nil, fmt.Errorf("check pending admission before create: %w", err)
		}
		candidate := desired.DeepCopyObject().(client.Object)
		if err = s.Writer.Create(ctx, candidate); err != nil && !apierrors.IsAlreadyExists(err) {
			return nil, fmt.Errorf("create pending child: %w", err)
		}
		current = desired.DeepCopyObject().(client.Object)
		err = s.Reader.Get(ctx, key, current)
	}
	if err != nil {
		return nil, fmt.Errorf("read pending child: %w", err)
	}
	if err = matchPendingChild(desired, current); err != nil {
		return nil, err
	}
	return current, nil
}

func validatePendingChild(desired client.Object) error {
	if desired == nil {
		return fmt.Errorf("pending child is required")
	}
	switch obj := desired.(type) {
	case *tidev1alpha3.Stage:
		if err := validatePendingStage(obj); err != nil {
			return err
		}
	case *tidev1alpha3.Task:
		if err := validatePendingTask(obj); err != nil {
			return err
		}
	default:
		return fmt.Errorf("only Stage and Stage-owned Task children are supported")
	}

	if desired.GetName() == "" || desired.GetNamespace() == "" || desired.GetUID() != "" || desired.GetResourceVersion() != "" || !desired.GetDeletionTimestamp().IsZero() {
		return fmt.Errorf("pending child must have a name and namespace without server identity")
	}
	return nil
}

func matchPendingOwner(obj client.Object, ref tidev1alpha3.ScopeRef) error {
	owner := metav1.GetControllerOf(obj)
	if (ref.Kind != kindProject && ref.Kind != kindStage) || ref.Name == "" || ref.UID == "" || len(obj.GetOwnerReferences()) != 1 || owner == nil || owner.APIVersion != tidev1alpha3.GroupVersion.String() || owner.Kind != ref.Kind || owner.Name != ref.Name || string(owner.UID) != ref.UID {
		return fmt.Errorf("pending child controller ownership does not match membership")
	}
	return nil
}

// pendingChildCollision parks admission on an object that holds a pending
// child's name, or claims current membership, without the parent's controller
// ownership. It is never adopted, changed or dispatched; only an operator
// removing it clears the hold, which the parked backstop then observes.
func pendingChildCollision(obj client.Object, parent tidev1alpha3.ScopeRef) error {
	kind := "object"
	switch obj.(type) {
	case *tidev1alpha3.Stage:
		kind = kindStage
	case *tidev1alpha3.Task:
		kind = kindTask
	}
	return Park(PendingChildCollisionReason, fmt.Errorf("pending child identity or ownership collision: %s %s UID %s is not controller-owned by %s %s UID %s",
		kind, obj.GetName(), obj.GetUID(), parent.Kind, parent.Name, parent.UID))
}

func matchPendingChild(desired, current client.Object) error {
	if current.GetName() != desired.GetName() || current.GetNamespace() != desired.GetNamespace() || current.GetUID() == "" || !current.GetDeletionTimestamp().IsZero() {
		return fmt.Errorf("pending child identity or ownership collision")
	}
	if !reflect.DeepEqual(current.GetOwnerReferences(), desired.GetOwnerReferences()) {
		owner := metav1.GetControllerOf(desired)
		if owner == nil {
			return fmt.Errorf("pending child identity or ownership collision")
		}
		return pendingChildCollision(current, tidev1alpha3.ScopeRef{Kind: owner.Kind, Name: owner.Name, UID: string(owner.UID)})
	}
	if task, ok := desired.(*tidev1alpha3.Task); ok {
		observed, ok := current.(*tidev1alpha3.Task)
		if !ok || !sameTidepoolLabels(task, observed) {
			return fmt.Errorf("pending Task Tidepool membership changed")
		}
	}
	expected, err := pendingMaterial(desired)
	if err != nil {
		return err
	}
	observed, err := pendingMaterial(current)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, observed) {
		return fmt.Errorf("pending child material content collision")
	}
	return nil
}

// Dependency fields may already be resolved after an interrupted later phase.
// Preserve them here; the complete batch resolver must verify/finalize them
// before sealing. A Stage's display-only title does not invalidate its intent.
func pendingMaterial(obj client.Object) ([]byte, error) {
	switch scope := obj.(type) {
	case *tidev1alpha3.Stage:
		spec := scope.Spec.DeepCopy()
		spec.Title = ""
		spec.PlanningPrerequisites = nil
		spec.ExecutionDependencies = nil
		return canonicalJSON(spec)
	case *tidev1alpha3.Task:
		spec := scope.Spec.DeepCopy()
		spec.ExecutionDependencies = nil
		return canonicalJSON(spec)
	default:
		return nil, fmt.Errorf("unsupported pending child type")
	}
}

func validatePendingStage(obj *tidev1alpha3.Stage) error {
	if obj == nil {
		return fmt.Errorf("pending Stage is required")
	}
	if obj.Spec.ProjectRef.Kind != kindProject || obj.Spec.ProjectRef.UID == "" || obj.Spec.ParentAdmission.Revision < 1 || !validDigest(obj.Spec.ParentAdmission.PlanDigest) || !boundedText(obj.Spec.ParentAdmission.ChildKey, 64) {
		return fmt.Errorf("invalid Stage membership")
	}
	if len(obj.Spec.PlanningPrerequisites) != 0 || len(obj.Spec.ExecutionDependencies) != 0 {
		return fmt.Errorf("pending Stage dependencies must be finalized separately")
	}
	if err := matchPendingOwner(obj, obj.Spec.ParentRef); err != nil {
		return err
	}
	return nil
}

func validatePendingTask(obj *tidev1alpha3.Task) error {
	if obj == nil {
		return fmt.Errorf("pending Task is required")
	}
	ref := obj.Spec.StageRef
	if obj.Spec.PlanRef != "" || obj.Spec.ProjectRef == nil || obj.Spec.ProjectRef.Kind != kindProject || obj.Spec.ProjectRef.UID == "" || ref == nil || ref.Revision < 1 || !validDigest(ref.PlanDigest) || !boundedText(ref.ChildKey, 64) {
		return fmt.Errorf("invalid Stage Task membership")
	}
	if len(obj.Spec.ExecutionDependencies) != 0 || len(obj.Spec.DependsOn) != 0 {
		return fmt.Errorf("pending Task dependencies must be finalized separately")
	}
	if err := matchPendingOwner(obj, tidev1alpha3.ScopeRef{Kind: kindStage, Name: ref.Name, UID: ref.UID}); err != nil {
		return err
	}
	return nil
}
