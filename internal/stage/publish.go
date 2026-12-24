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
	"fmt"
	"reflect"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ErrApprovalRequired means the current revision lacks a matching operator review.
var ErrApprovalRequired = errors.New("current Stage revision approval is required")

// AdmissionPublisher writes only a parent's admission status. Validate must
// validate the full pinned manifest, computed seal, approval/policy, Project
// limits and graphs (including no-work semantics for empty children), and
// confirm exclusive Project admission ownership. The caller holds that
// serialization across this entire call and all material child mutations.
// The reader must bypass caches. Per-object checks do not create a Kubernetes
// cross-object transaction; dispatch must independently verify sealed content.
type AdmissionPublisher struct {
	Reader   client.Reader
	Status   client.SubResourceWriter
	Validate func(context.Context, client.Object, string, []VerifiedPendingChild) error
	// Policy is mandatory for Stage parents and must freshly resolve installation,
	// Project and ancestor layers under the same admission serialization.
	Policy func(context.Context, *tidev1alpha3.Stage) (ResolvedPolicy, error)
}

// Publish preserves pending intent, atomically sets admittedRevision plus its
// timestamp in one status update, and verifies the committed record. Conflicts
// and lost responses are returned without automatic retry. An explicit retry
// recognizes the same committed seal before requiring the old resourceVersion,
// preserving the original timestamp and avoiding a second write.
func (p AdmissionPublisher) Publish(ctx context.Context, expected client.Object, seal string, children []VerifiedPendingChild) (client.Object, error) {
	if err := p.validateConfiguration(expected); err != nil {
		return nil, err
	}
	pending, _, err := admissionRecords(expected)
	if err != nil {
		return nil, err
	}
	if expected.GetUID() == "" || expected.GetResourceVersion() == "" || expected.GetName() == "" || expected.GetNamespace() == "" || !validDigest(seal) {
		return nil, fmt.Errorf("admission requires an observed parent identity/version and seal")
	}
	if err := validatePublicationIntent(pending); err != nil {
		return nil, err
	}
	if _, root := expected.(*tidev1alpha3.Project); root && pending.ChildMode != childModeStages {
		return nil, fmt.Errorf("project root admission requires Stage children")
	}
	current, err := p.readParent(ctx, expected)
	if err != nil {
		return nil, err
	}
	currentPending, admitted, err := admissionRecords(current)
	if err != nil {
		return nil, err
	}
	if samePublishedAdmission(admitted, pending, seal) {
		return current, nil
	}
	if admitted != nil && admitted.Key.Revision >= pending.Key.Revision {
		return nil, fmt.Errorf("admitted revision cannot be replaced or rewound")
	}
	if _, root := current.(*tidev1alpha3.Project); root && admitted != nil {
		return nil, fmt.Errorf("admitted Project root is immutable")
	}
	if current.GetResourceVersion() != expected.GetResourceVersion() || !reflect.DeepEqual(currentPending, pending) {
		return nil, fmt.Errorf("parent changed since admission validation")
	}
	if err := p.Validate(ctx, current, seal, children); err != nil {
		return nil, err
	}
	if err := p.checkApproval(ctx, current); err != nil {
		return nil, err
	}
	if err := p.checkChildren(ctx, current, pending.ChildMode, children); err != nil {
		return nil, err
	}
	if err := p.Validate(ctx, current, seal, children); err != nil {
		return nil, err
	}
	if err := p.checkApproval(ctx, current); err != nil {
		return nil, err
	}
	record := pending.DeepCopy()
	record.Seal = seal
	now := metav1.Now()
	record.AdmittedAt = &now
	setAdmittedRecord(current, record)
	if err := p.Status.Update(ctx, current); err != nil {
		return nil, fmt.Errorf("publish parent admission: %w", err)
	}
	observed, err := p.readParent(ctx, expected)
	if err != nil {
		return nil, err
	}
	_, committed, err := admissionRecords(observed)
	if err != nil {
		return nil, err
	}
	if !samePublishedAdmission(committed, pending, seal) {
		return nil, fmt.Errorf("admission read-back did not match published seal")
	}
	return observed, nil
}

func validatePublicationIntent(record *tidev1alpha3.StageAdmissionRecord) error {
	if record == nil || record.Seal != "" || record.AdmittedAt != nil || record.Key.Revision < 1 || !validDigest(record.Key.PlanDigest) || !validDigest(record.ManifestDigest) || record.ManifestDigest != record.Manifest.SHA256 || !validDigest(record.Artifact.SHA256) || !validDigest(record.EffectivePolicyDigest) || (record.ChildMode != childModeStages && record.ChildMode != childModeTasks) {
		return fmt.Errorf("complete unsealed pending admission is required")
	}
	return nil
}

func admissionRecords(object client.Object) (*tidev1alpha3.StageAdmissionRecord, *tidev1alpha3.StageAdmissionRecord, error) {
	switch parent := object.(type) {
	case *tidev1alpha3.Stage:
		if parent != nil {
			return parent.Status.PendingRevision, parent.Status.AdmittedRevision, nil
		}
	case *tidev1alpha3.Project:
		if parent != nil {
			return parent.Status.StageRootPending, parent.Status.StageRootAdmission, nil
		}
	}
	return nil, nil, fmt.Errorf("admission parent must be a Stage or Project")
}

func setAdmittedRecord(object client.Object, record *tidev1alpha3.StageAdmissionRecord) {
	switch parent := object.(type) {
	case *tidev1alpha3.Stage:
		parent.Status.AdmittedRevision = record
	case *tidev1alpha3.Project:
		parent.Status.StageRootAdmission = record
	}
}

func samePublishedAdmission(admitted, pending *tidev1alpha3.StageAdmissionRecord, seal string) bool {
	if admitted == nil || admitted.Seal != seal || admitted.AdmittedAt == nil || admitted.AdmittedAt.IsZero() {
		return false
	}
	binding := admitted.DeepCopy()
	binding.Seal, binding.AdmittedAt = "", nil
	return reflect.DeepEqual(binding, pending)
}

func (p AdmissionPublisher) readParent(ctx context.Context, expected client.Object) (client.Object, error) {
	current := expected.DeepCopyObject().(client.Object)
	if err := p.Reader.Get(ctx, client.ObjectKeyFromObject(expected), current); err != nil {
		return nil, err
	}
	if current.GetUID() != expected.GetUID() || current.GetResourceVersion() == "" || !current.GetDeletionTimestamp().IsZero() {
		return nil, fmt.Errorf("admission parent incarnation changed or is deleting")
	}
	return current, nil
}

func (p AdmissionPublisher) checkChildren(ctx context.Context, parent client.Object, mode string, children []VerifiedPendingChild) error {
	if len(children) > 16 {
		return fmt.Errorf("admission child read set exceeds ceiling")
	}
	bindings := make([]ChildBinding, 0, len(children))
	for _, child := range children {
		bindings = append(bindings, child.Binding)
	}
	if _, _, err := indexChildBindings(bindings); err != nil {
		return err
	}
	for _, child := range children {
		var current client.Object
		switch child.Binding.Scope.Kind {
		case kindStage:
			if mode != childModeStages {
				return fmt.Errorf("admission child mode mismatched")
			}
			current = &tidev1alpha3.Stage{}
		case kindTask:
			if mode != childModeTasks {
				return fmt.Errorf("admission child mode mismatched")
			}
			current = &tidev1alpha3.Task{}
		}
		if child.ResourceVersion == "" {
			return fmt.Errorf("admission child has no read fence")
		}
		if err := p.Reader.Get(ctx, client.ObjectKey{Namespace: parent.GetNamespace(), Name: child.Binding.Scope.Name}, current); err != nil {
			return err
		}
		if string(current.GetUID()) != child.Binding.Scope.UID || current.GetResourceVersion() != child.ResourceVersion || !current.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("admission child changed since batch verification")
		}
	}
	return nil
}

// Recheck immediately before publication as well as before child read fences.
// Automatic policy ignores retained historical approval; required policy must
// match current identity, revision, reviewed artifact and effective policy.
func (p AdmissionPublisher) checkApproval(ctx context.Context, parent client.Object) error {
	stage, ok := parent.(*tidev1alpha3.Stage)
	if !ok {
		return nil
	}
	effective, err := p.Policy(ctx, stage)
	if err != nil {
		return err
	}
	if effective.Policy == nil || effective.Policy.Approval == nil || effective.Policy.Approval.Mode == nil {
		return fmt.Errorf("complete resolved Stage approval policy is required")
	}
	digest, err := PolicyDigest(effective)
	if err != nil {
		return err
	}
	if !bindingInputsValid(stage, digest) || stage.Status.PendingRevision.EffectivePolicyDigest != digest {
		return fmt.Errorf("stage admission effective policy changed")
	}
	switch *effective.Policy.Approval.Mode {
	case "automatic":
		return nil
	case approvalModeRequired:
		if !ApprovalMatches(stage, digest) {
			return ErrApprovalRequired
		}
		return nil
	default:
		return fmt.Errorf("invalid resolved Stage approval mode")
	}
}

func (p AdmissionPublisher) validateConfiguration(expected client.Object) error {
	if p.Reader == nil || p.Status == nil || p.Validate == nil {
		return fmt.Errorf("admission reader, status writer and validator are required")
	}
	if _, stageParent := expected.(*tidev1alpha3.Stage); stageParent && p.Policy == nil {
		return fmt.Errorf("stage admission requires an authoritative policy resolver")
	}
	return nil
}
