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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// RevisionIntentStore records exact materialization inputs without creating
// children or granting admission. Validate must verify artifacts, current policy,
// ancestry/holds, complete proposal and the caller's Project admission Lease.
type RevisionIntentStore struct {
	Repository *gogit.Repository // Required to authenticate a repair round selection.
	Reader     client.Reader
	Status     client.SubResourceWriter
	Repair     bool // Validate also proves the retained failed evaluation and exact paid replacement.
	Changes    bool // The plan answers an operator's request to change the pending one.
	Validate   func(context.Context, *tidev1.Stage, *tidev1.StageAdmissionRecord) error
}

func (s RevisionIntentStore) Record(ctx context.Context, expected *tidev1.Stage, policy ResolvedPolicy) (*tidev1.Stage, error) {
	if s.Reader == nil || s.Status == nil || s.Validate == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Spec.Plan == nil {
		return nil, fmt.Errorf("revision intent requires observed plan, storage and validation")
	}
	digest, err := PolicyDigest(policy)
	if err != nil {
		return nil, err
	}
	plan := expected.Spec.Plan
	next := &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: digest, ChildMode: plan.ChildMode}
	if err := validatePublicationIntent(next); err != nil {
		return nil, err
	}
	reader := PlannerPlanStore{Reader: s.Reader}
	current, err := reader.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(current.Spec.Plan, plan) {
		return nil, fmt.Errorf("plan changed before revision intent")
	}
	if err := s.Validate(ctx, current.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	if reflect.DeepEqual(current.Status.PendingRevision, next) {
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage changed before revision intent")
	}
	if s.Repair {
		if err := s.validateRepairRevision(ctx, current, plan, digest, policy); err != nil {
			return nil, err
		}
	} else if s.Changes {
		if err := s.validateChangedRevision(ctx, current, plan, policy); err != nil {
			return nil, err
		}
	} else if current.Status.PendingRevision != nil || current.Status.AdmittedRevision != nil {
		return nil, fmt.Errorf("existing admission requires explicit revision recovery or rescope")
	}
	fresh, err := reader.read(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion {
		return nil, ObservationChanged("stage changed during revision validation")
	}
	if err := s.Validate(ctx, fresh.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	if s.Repair {
		fresh.Status.AdmittedRevision = nil
		// The old approval remains inspectable. Its exact revision binding
		// prevents it from approving this replacement.
	}
	fresh.Status.PendingRevision = next
	if err := s.Status.Update(ctx, fresh); err != nil {
		return nil, fmt.Errorf("record pending revision: %w", err)
	}
	observed, err := reader.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(observed.Spec.Plan, plan) || !reflect.DeepEqual(observed.Status.PendingRevision, next) {
		return nil, fmt.Errorf("pending revision read-back changed")
	}
	return observed, nil
}

func (s RevisionIntentStore) validateRepairRevision(ctx context.Context, current *tidev1.Stage, plan *tidev1.StagePlanBinding, digest string, policy ResolvedPolicy) error {
	old, e := current.Status.AdmittedRevision, current.Status.VerificationExecution
	if old == nil || old.Seal == "" || e == nil || e.State != plannerCompleted || !e.Settled || e.Output == nil || e.Revision != old.Key || plan.Revision != old.Key.Revision+1 || old.EffectivePolicyDigest != digest || current.Status.PendingRevision == nil || current.Status.PendingRevision.Key != old.Key {
		return fmt.Errorf("repair must replace exactly its failed sealed revision")
	}

	if policy.UsesPlanningRound() {
		if s.Repository == nil {
			return fmt.Errorf("repair round requires the retained planner repository")
		}
		return ValidatePlanningRoundPlan(ctx, s.Repository, current, plan, policy)
	}
	return ValidatePlannerPlan(current, plan)
}
