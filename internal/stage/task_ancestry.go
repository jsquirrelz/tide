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

// ReadTaskAncestry validates a Stage-owned Task's immutable identities and
// parent proposal revision using authoritative reads. Pending parent proposals
// are allowed so a reporter can complete a batch before sealing it. Callers must
// separately validate manifest membership, the seal, policy and dispatch holds.
// A Task whose revision was sealed and replaced parks with
// ErrTaskRevisionSuperseded; any other moved revision fails closed.
// This is not an atomic snapshot; admission must fence the returned versions.
func ReadTaskAncestry(ctx context.Context, reader client.Reader, proposed *tidev1alpha3.Task) (*Ancestry, error) {
	if reader == nil || proposed == nil || proposed.Name == "" || proposed.Namespace == "" {
		return nil, fmt.Errorf("task identity and API reader are required")
	}
	ref, project := proposed.Spec.StageRef, proposed.Spec.ProjectRef
	if proposed.Spec.PlanRef != "" || ref == nil || project == nil || project.Kind != kindProject || project.Name == "" || project.UID == "" {
		return nil, fmt.Errorf("task requires exclusive Stage ownership and an immutable Project reference")
	}
	if ref.Name == "" || ref.UID == "" || ref.Revision < 1 || !validDigest(ref.PlanDigest) || ref.ChildKey == "" {
		return nil, fmt.Errorf("task requires a complete parent Stage revision binding")
	}
	if !proposed.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("task is deleting")
	}
	if err := validateCurrentTask(ctx, reader, proposed); err != nil {
		return nil, err
	}
	var parent tidev1alpha3.Stage
	if err := reader.Get(ctx, client.ObjectKey{Namespace: proposed.Namespace, Name: ref.Name}, &parent); err != nil {
		return nil, fmt.Errorf("read Task parent Stage: %w", err)
	}
	if parent.Name != ref.Name || parent.Namespace != proposed.Namespace || string(parent.UID) != ref.UID || parent.Spec.ProjectRef != *project {
		return nil, fmt.Errorf("task parent Stage identity changed or belongs to another Project")
	}
	plan := parent.Spec.Plan
	if plan != nil && plan.Revision > ref.Revision && supersededRevision(&parent, tidev1alpha3.StageRevisionKey{Revision: ref.Revision, PlanDigest: ref.PlanDigest}) {
		return nil, fmt.Errorf("%w: Stage %s revision %d", ErrTaskRevisionSuperseded, parent.Name, ref.Revision)
	}
	if plan == nil || plan.ChildMode != childModeTasks || plan.Revision != ref.Revision || plan.Digest != ref.PlanDigest {
		return nil, fmt.Errorf("task parent Stage proposal revision or child mode changed")
	}
	return ReadAncestry(ctx, reader, &parent)
}

// supersededRevision reports that key was sealed and replaced, so nothing in it
// remains to run. A rescope settles the outgoing attempts before it records
// them. A Stage repair records nothing, but only accepted Tasks reach the
// evaluation that asks for one, so a newer sealed revision proves the same.
func supersededRevision(scope *tidev1alpha3.Stage, key tidev1alpha3.StageRevisionKey) bool {
	if admitted := scope.Status.AdmittedRevision; admitted != nil && admitted.Seal != "" && admitted.Key.Revision > key.Revision {
		return true
	}
	for _, prior := range scope.Status.Superseded {
		if prior.Admission.Key == key && prior.Request.From == key && prior.Admission.Seal != "" {
			return true
		}
	}
	return false
}

func validateCurrentTask(ctx context.Context, reader client.Reader, proposed *tidev1alpha3.Task) error {
	if proposed.UID == "" {
		return nil
	}
	var current tidev1alpha3.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(proposed), &current); err != nil {
		return fmt.Errorf("read current Task: %w", err)
	}
	if current.UID != proposed.UID || current.Name != proposed.Name || current.Namespace != proposed.Namespace {
		return fmt.Errorf("task identity changed")
	}
	if !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("current Task is deleting")
	}
	if proposed.ResourceVersion != "" && proposed.ResourceVersion != current.ResourceVersion {
		return ObservationChanged("task resourceVersion changed")
	}
	if current.Spec.PlanRef != "" || current.Spec.StageRef == nil || current.Spec.ProjectRef == nil || *current.Spec.StageRef != *proposed.Spec.StageRef || *current.Spec.ProjectRef != *proposed.Spec.ProjectRef {
		return fmt.Errorf("task immutable membership changed")
	}
	return nil
}
