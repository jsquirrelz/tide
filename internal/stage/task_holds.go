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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyTaskExecutionHolds checks execution holds other than budget headroom on the Task and
// its complete original ancestry. Absence of these holds does not establish
// approval, budget, prerequisite, capability or dispatch authority. Admission
// must repeat this check under the Project Lease immediately before writes.
func VerifyTaskExecutionHolds(ctx context.Context, reader client.Reader, task *tidev1.Task) error {
	_, err := observeCurrentObjects(ctx, reader, func(current client.Reader) (bool, error) {
		return true, verifyTaskExecutionHolds(ctx, current, task)
	})
	return err
}

func verifyTaskExecutionHolds(ctx context.Context, reader client.Reader, task *tidev1.Task) error {
	ancestry, err := ReadTaskAncestry(ctx, reader, task)
	if err != nil {
		return err
	}
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
		return err
	}
	if task.ResourceVersion == "" {
		return fmt.Errorf("task changed during execution hold observation")
	}
	if err := FenceVersion("task changed during execution hold observation", task, &current, true); err != nil {
		return err
	}
	if err := checkTaskExecutionHolds(&current, ancestry); err != nil {
		return err
	}
	return fenceTaskApprovalAncestry(ctx, reader, &current, ancestry)
}

func checkTaskExecutionHolds(current *tidev1.Task, ancestry *Ancestry) error {
	// Cull intent is authoritative before its status condition is propagated.
	if current.Spec.Culled != nil {
		return fmt.Errorf("%w: task %s has a declared cull execution hold", ErrExecutionHeld, current.Name)
	}
	if err := CheckAncestryExecutionHolds(ancestry); err != nil {
		return err
	}
	if err := checkExecutionHoldConditions(kindTask, current.Name, current.Status.Conditions); err != nil {
		return err
	}
	if current.Status.Phase == tidev1.LevelPhaseVerifyHalted {
		return fmt.Errorf("%w: task %s verification remains halted", ErrExecutionHeld, current.Name)
	}
	return nil
}

// CheckAncestryExecutionHolds checks the common non-budget holds in an
// authoritative snapshot. Callers still fence the reads and enforce caps.
func CheckAncestryExecutionHolds(ancestry *Ancestry) error {
	if ancestry == nil || ancestry.Project == nil {
		return fmt.Errorf("execution holds require Project ancestry")
	}
	if err := checkExecutionHoldConditions(kindProject, ancestry.Project.Name, ancestry.Project.Status.Conditions); err != nil {
		return err
	}
	if ancestry.Project.Status.Phase == tidev1.LevelPhaseVerifyHalted {
		return fmt.Errorf("%w: project %s verification remains halted", ErrExecutionHeld, ancestry.Project.Name)
	}
	if err := checkCulledScopes(ancestry.Stages); err != nil {
		return err
	}
	for _, scope := range ancestry.Stages {
		if err := checkExecutionHoldConditions(kindStage, scope.Name, scope.Status.Conditions); err != nil {
			return err
		}
	}
	return nil
}

// ExecutionHoldConditions are the condition types that hold execution and
// withdraw current acceptance until explicitly False.
var ExecutionHoldConditions = []string{tidev1.ConditionBillingHalt, tidev1.ConditionFailureHalt, tidev1.ConditionVerifyHalt, tidev1.ConditionRescopeHold, tidev1.ConditionCulled}

// A stale generation does not implicitly resume a durable hold. Unknown hold
// status is unavailable authority; only explicit False (or no hold) is clear.
func checkExecutionHoldConditions(kind, name string, conditions []metav1.Condition) error {
	for _, hold := range ExecutionHoldConditions {
		condition := meta.FindStatusCondition(conditions, hold)
		if condition != nil && condition.Status != metav1.ConditionFalse {
			return fmt.Errorf("%w: %s %s has %s execution hold", ErrExecutionHeld, kind, name, hold)
		}
	}
	return nil
}

// ErrExecutionHeld marks a declared hold (a halt, rescope or cull condition,
// a declared cull or a halted verification phase). Admission records it and
// polls; it is never an execution failure.
var ErrExecutionHeld = Wait("ExecutionHeld", 30*time.Second, errors.New("ExecutionHeld"))

var ErrPrerequisiteRevisionChanged = Wait("PrerequisiteRevisionChanged", 30*time.Second, errors.New("PrerequisiteRevisionChanged"))

// ErrTaskRevisionSuperseded parks a Task whose parent revision a rescope
// replaced. Its settled work is retained history that no rescope resurrects.
var ErrTaskRevisionSuperseded = Park("TaskRevisionSuperseded", errors.New("TaskRevisionSuperseded"))

// ErrBlockedByCulledScope distinguishes withdrawn work from a prerequisite
// that can still become ready without rescoping.
var ErrBlockedByCulledScope = Wait("BlockedByCulledScope", 30*time.Second, errors.New("BlockedByCulledScope"))

// ErrParentRevisionUnsealed holds a child whose parent Stage has not yet
// published the seal of the revision that created it.
var ErrParentRevisionUnsealed = Wait("ParentRevisionUnsealed", 30*time.Second, errors.New("ParentRevisionUnsealed"))

// CheckTaskParentSealed keeps a Task from acquiring the Project Lease while
// its parent Stage has not sealed the revision that created it. See
// checkParentSealed.
func CheckTaskParentSealed(task *tidev1.Task, ancestry *Ancestry) error {
	ref := task.Spec.StageRef
	if ref == nil || ancestry == nil {
		return nil
	}
	return checkParentSealed(ancestry, len(ancestry.Stages)-1, tidev1.StageRevisionKey{Revision: ref.Revision, PlanDigest: ref.PlanDigest})
}

// CheckStageParentSealed keeps a child Stage from acquiring the Project Lease
// while its parent Stage has not sealed the revision that created it. A Stage
// is the last member of its own ancestry. See checkParentSealed.
func CheckStageParentSealed(scope *tidev1.Stage, ancestry *Ancestry) error {
	if scope.Spec.ParentRef.Kind != kindStage || ancestry == nil {
		return nil
	}
	ref := scope.Spec.ParentAdmission
	return checkParentSealed(ancestry, len(ancestry.Stages)-2, tidev1.StageRevisionKey{Revision: ref.Revision, PlanDigest: ref.PlanDigest})
}

// checkParentSealed holds a child of the Stage at index parent of ancestry
// while that Stage's current plan is key and no seal of key is recorded.
// Materialization creates every child and finalizes its dependencies before
// the parent publishes the seal under the Project Lease; a child that took the
// Lease to learn it is unsealed only competed with the seal it waits for, and
// a few such sibling Tasks starved the seal for minutes. The seal wakes the
// child through its parent's watch. Any other shape (a child of another
// revision, a rescoping or culled ancestor, a recorded seal that no longer
// matches) is left to the Lease-held admission check, which alone reports it.
// A nil result grants no authority: that check repeats the seal verification.
func checkParentSealed(ancestry *Ancestry, parent int, key tidev1.StageRevisionKey) error {
	if parent < 0 || parent >= len(ancestry.Stages) || checkCulledScopes(ancestry.Stages) != nil {
		return nil
	}
	scope := ancestry.Stages[parent]
	plan := scope.Spec.Plan
	if plan == nil || plan.Revision != key.Revision || plan.Digest != key.PlanDigest {
		return nil
	}
	if admitted := scope.Status.AdmittedRevision; admitted != nil && admitted.Key == key {
		return nil
	}
	return fmt.Errorf("%w: Stage %s revision %d is not sealed yet", ErrParentRevisionUnsealed, scope.Name, plan.Revision)
}

func checkCulledScopes(scopes []*tidev1.Stage) error {
	for _, scope := range scopes {
		if scope == nil {
			return fmt.Errorf("execution holds require complete Stage ancestry")
		}
		if RescopeInProgress(scope) {
			return fmt.Errorf("%w: Stage %s is changing revision", ErrPrerequisiteRevisionChanged, scope.Name)
		}
		if scope.Spec.Cull != nil {
			return fmt.Errorf("%w: Stage %s revision %d", ErrBlockedByCulledScope, scope.Name, scope.Spec.Cull.Target.Revision)
		}

	}
	return nil
}
