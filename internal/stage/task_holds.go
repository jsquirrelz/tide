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
	ancestry, err := ReadTaskAncestry(ctx, reader, task)
	if err != nil {
		return err
	}
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
		return err
	}
	if current.UID != task.UID || task.ResourceVersion == "" || current.ResourceVersion != task.ResourceVersion {
		return fmt.Errorf("task changed during execution hold observation")
	}
	if err := checkTaskExecutionHolds(&current, ancestry); err != nil {
		return err
	}
	return fenceTaskApprovalAncestry(ctx, reader, &current, ancestry)
}

func checkTaskExecutionHolds(current *tidev1.Task, ancestry *Ancestry) error {
	// Cull intent is authoritative before its status condition is propagated.
	if current.Spec.Culled != nil {
		return fmt.Errorf("task %s has a declared cull execution hold", current.Name)
	}
	if err := CheckAncestryExecutionHolds(ancestry); err != nil {
		return err
	}
	if err := checkExecutionHoldConditions(kindTask, current.Name, current.Status.Conditions); err != nil {
		return err
	}
	if current.Status.Phase == tidev1.LevelPhaseVerifyHalted {
		return fmt.Errorf("task %s verification remains halted", current.Name)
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
		return fmt.Errorf("project %s verification remains halted", ancestry.Project.Name)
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

// A stale generation does not implicitly resume a durable hold. Unknown hold
// status is unavailable authority; only explicit False (or no hold) is clear.
func checkExecutionHoldConditions(kind, name string, conditions []metav1.Condition) error {
	for _, hold := range []string{tidev1.ConditionBillingHalt, tidev1.ConditionFailureHalt, tidev1.ConditionVerifyHalt, tidev1.ConditionRescopeHold, tidev1.ConditionCulled} {
		condition := meta.FindStatusCondition(conditions, hold)
		if condition != nil && condition.Status != metav1.ConditionFalse {
			return fmt.Errorf("%s %s has %s execution hold", kind, name, hold)
		}
	}
	return nil
}

var ErrPrerequisiteRevisionChanged = errors.New("PrerequisiteRevisionChanged")

// ErrBlockedByCulledScope distinguishes withdrawn work from a prerequisite
// that can still become ready without rescoping.
var ErrBlockedByCulledScope = errors.New("BlockedByCulledScope")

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
