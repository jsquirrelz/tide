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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskAcceptedPrerequisite pins the exact acceptance used to choose a base.
// Scope identifies the Task or containing Stage declaring the requirement.
type TaskAcceptedPrerequisite struct {
	Winner           *tidev1.ScopeRef         `json:"winner,omitempty"`
	Scope            tidev1.ScopeRef          `json:"scope"`
	Prerequisite     tidev1.StagePrerequisite `json:"prerequisite"`
	Acceptance       tidev1.StageArtifactRef  `json:"acceptance"`
	IntegratedCommit string                   `json:"integratedCommit"`
}

func taskExecutionDependencies(task *tidev1.Task, ancestry *Ancestry) []TaskAcceptedPrerequisite {
	dependencies := []TaskAcceptedPrerequisite{}
	dependent := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	for _, p := range task.Spec.ExecutionDependencies {
		dependencies = append(dependencies, TaskAcceptedPrerequisite{Scope: dependent, Prerequisite: p})
	}
	for _, scope := range ancestry.Stages {
		for _, p := range scope.Spec.ExecutionDependencies {
			dependencies = append(dependencies, TaskAcceptedPrerequisite{Scope: tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, Prerequisite: p})
		}
	}
	slices.SortFunc(dependencies, compareAcceptedPrerequisites)
	return dependencies
}

// CheckPendingPrerequisites keeps a new Task from acquiring the Project lease
// while an exact prerequisite Stage still lacks an outcome attempt, or an exact
// prerequisite Task has not published its acceptance. Every scope of a
// Project contends for the one Lease, so a dependent that took it only to learn
// its prerequisite is still running would hold back the very work it waits
// for. The prerequisite's acceptance publication wakes the dependent.
// A nil result grants no authority. Task input construction repeats the entire
// accepted-evidence check under the lease before an intent can be written.
func CheckPendingPrerequisites(ctx context.Context, reader client.Reader, task *tidev1.Task, ancestry *Ancestry) error {
	return checkPendingDependencies(ctx, reader, task.Namespace, ancestry, taskExecutionDependencies(task, ancestry))
}

// CheckPendingPlanningPrerequisites can only defer a first planning intent.
// It never admits work and never replaces a leased pin move or recovery.
func CheckPendingPlanningPrerequisites(ctx context.Context, reader client.Reader, scope *tidev1.Stage, ancestry *Ancestry) error {
	if scope.Spec.Plan != nil || scope.Status.PlannerExecution != nil {
		return nil
	}
	deps := make([]TaskAcceptedPrerequisite, 0, len(scope.Spec.PlanningPrerequisites))
	for _, p := range scope.Spec.PlanningPrerequisites {
		if p.Target.Kind != kindStage || p.Evidence != evidenceAccepted {
			continue
		}
		deps = append(deps, TaskAcceptedPrerequisite{Prerequisite: p})
	}
	return checkPendingDependencies(ctx, reader, scope.Namespace, ancestry, deps)
}

func checkPendingDependencies(ctx context.Context, reader client.Reader, namespace string, ancestry *Ancestry, dependencies []TaskAcceptedPrerequisite) error {
	if len(dependencies) > 160 {
		return fmt.Errorf("task prerequisites exceed observation bound")
	}
	// A wait is provisional. A later pin may already require a new revision
	// or a cull decision, regardless of the order of the sibling UIDs.
	var pending, taskPending error
	undecided := false
	for _, dependency := range dependencies {
		p := dependency.Prerequisite
		if p.Evidence != evidenceAccepted || p.Revision < 1 || !validBoundScope(p.Target) {
			continue
		}
		if p.Target.Kind == kindTask {
			state, err := observeTaskPrerequisite(ctx, reader, client.ObjectKey{Namespace: namespace, Name: p.Target.Name}, projectScope(ancestry.Project), p)
			if err != nil {
				return err
			}
			switch state {
			case taskPrerequisiteUndecided:
				undecided = true
			case taskPrerequisitePending:
				if taskPending == nil {
					taskPending = prerequisiteError(p, ErrTaskAcceptancePending)
				}
			}
			continue
		}
		if p.Target.Kind != kindStage {
			continue
		}
		key := client.ObjectKey{Namespace: namespace, Name: p.Target.Name}
		scope, err := readPrerequisiteStage(ctx, reader, key, projectScope(ancestry.Project), p)
		if errors.Is(err, ErrStageAcceptancePending) {
			if pending == nil {
				pending = prerequisiteError(p, err)
			}
			continue
		}
		if err != nil {
			return prerequisiteError(p, err)
		}
		if scope.Status.VerificationExecution == nil {
			if scope.Spec.ParentRef.Kind == kindStage {
				parents, err := ReadAncestry(ctx, reader, scope)
				if err != nil {
					return prerequisiteError(p, err)
				}
				if err := checkCulledScopes(parents.Stages); err != nil {
					return prerequisiteError(p, err)
				}
			}
			if pending == nil {
				pending = prerequisiteError(p, ErrStageAcceptancePending)
			}
		}
	}
	// A Task prerequisite this read cannot classify, such as a changed,
	// superseded, culled or failed one, is left to the Lease-held check, which
	// alone reports it.
	if pending == nil && !undecided {
		pending = taskPending
	}
	return pending
}

type taskPrerequisiteState int

const (
	taskPrerequisiteUndecided taskPrerequisiteState = iota
	taskPrerequisitePending
	taskPrerequisitePublished
)

// observeTaskPrerequisite classifies an exact prerequisite Task of the current
// revision without the Lease. It is pending when the Task is live and unculled,
// has not published its acceptance and has no failed work, so the
// Lease-held check could only wait for it too. A published acceptance is
// still verified under the Lease. Any other shape is undecided.
func observeTaskPrerequisite(ctx context.Context, reader client.Reader, key client.ObjectKey, project tidev1.ScopeRef, p tidev1.StagePrerequisite) (taskPrerequisiteState, error) {
	if err := ctx.Err(); err != nil {
		return taskPrerequisiteUndecided, err
	}
	task, err := readPrerequisiteTask(ctx, reader, key, project, p)
	if err != nil || !task.DeletionTimestamp.IsZero() || task.Spec.Tidepool != nil || task.Labels[owner.LabelTidepoolRole] == tidepoolSiblingRole {
		return taskPrerequisiteUndecided, nil
	}
	if TaskAcceptancePublished(task) {
		return taskPrerequisitePublished, nil
	}
	if e := task.Status.StageExecution; e != nil && e.Settled && e.State != plannerCompleted {
		// A retired suspension produced no candidate to accept. Avoid
		// competing with its recovery for the Project lease. This hint
		// only waits. A publication always takes the full leased path.
		if e.State != plannerUnknown || !e.ActivationExpired || e.JobUID == "" || e.Output != nil || meta.IsStatusConditionTrue(task.Status.Conditions, "TaskActivationUncertain") {
			return taskPrerequisiteUndecided, nil
		}
	}
	parents, err := ReadTaskAncestry(ctx, reader, task)
	if err != nil || checkCulledScopes(parents.Stages) != nil {
		return taskPrerequisiteUndecided, nil
	}
	return taskPrerequisitePending, nil
}

// TaskAcceptedReason is the reason of the StageReady condition a Task
// publishes once its acceptance receipt is retained.
const TaskAcceptedReason = "TaskAccepted"

// TaskAcceptancePublished reports that the Task's current generation carries
// its accepted condition. It is an observation only and proves no acceptance.
func TaskAcceptancePublished(task *tidev1.Task) bool {
	accepted := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	return accepted != nil && accepted.Status == metav1.ConditionTrue && accepted.Reason == TaskAcceptedReason && accepted.ObservedGeneration == task.Generation
}

func prerequisiteError(p tidev1.StagePrerequisite, err error) error {
	return fmt.Errorf("accepted prerequisite %s %s UID %s revision %d: %w", p.Target.Kind, p.Target.Name, p.Target.UID, p.Revision, err)
}

// PlanRepairInput returns the input of the repair planner that wrote the
// Stage's current plan, or nil when no repair planned it. The author comes from
// the plan's own settlement. The Stage's current planner can be another one: a
// review panel ends with a vote, and a later revision has a planner of its own.
func PlanRepairInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*PlannerInput, error) {
	plan := scope.Spec.Plan
	if plan == nil || plan.Revision < 2 || plan.Artifact.ExecutionID == "" {
		return nil, nil
	}
	input, err := planInput(ctx, repo, scope)
	if err != nil || input.Repair == nil {
		return nil, err
	}
	return input, nil
}

// planInput returns the retained input of the planner that wrote the Stage's
// current plan.
func planInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*PlannerInput, error) {
	stage := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	_, author, err := ReadPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, stage, scope.Spec.Plan.Artifact.ExecutionID)
	if err != nil {
		return nil, err
	}
	return ReadPlannerInputArtifact(ctx, repo, stage, author.Execution.Input)
}

// laterBase returns the one of two accepted commits that contains the other.
func laterBase(ctx context.Context, repo *gogit.Repository, base, accepted string) (string, error) {
	contains, err := commitContains(ctx, repo, base, accepted)
	if err != nil {
		return "", err
	}
	if contains {
		return base, nil
	}
	if err := requireCommitContains(ctx, repo, accepted, base); err != nil {
		return "", fmt.Errorf("accepted prerequisites require a qualified combined integration base: %w", err)
	}
	return accepted, nil
}

// taskExecutionBase selects an accepted checkpoint containing all prerequisites
// and the work that the plans of its containing Stages build on.
// It never merges content or adopts unchecked mutable branch contents as a base.
func taskExecutionBase(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, ancestry *Ancestry) (string, []TaskAcceptedPrerequisite, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	ctx, reads := withAcceptanceReads(ctx)
	if err := reads.observeCurrent(ancestry.Project); err != nil {
		return "", nil, err
	}
	for _, scope := range ancestry.Stages {
		if err := reads.observeCurrent(scope); err != nil {
			return "", nil, err
		}
	}
	dependencies := taskExecutionDependencies(task, ancestry)
	if len(dependencies) > 160 {
		return "", nil, fmt.Errorf("task prerequisites exceed observation bound")
	}
	base, err := containingWorkBase(ctx, reader, repo, ancestry.Project, ancestry.Stages)
	if err != nil {
		return "", nil, err
	}
	for n := range dependencies {
		snapshot := &dependencies[n]
		ref, integrated, err := readAcceptedPrerequisite(ctx, reader, repo, task.Namespace, projectScope(ancestry.Project), snapshot)
		if err != nil {
			return "", nil, prerequisiteError(snapshot.Prerequisite, err)
		}
		snapshot.Acceptance, snapshot.IntegratedCommit = *ref, integrated
		if base, err = laterBase(ctx, repo, base, snapshot.IntegratedCommit); err != nil {
			return "", nil, err
		}
	}
	if len(dependencies) > 0 {
		if err := fenceAcceptedObjects(ctx, reader); err != nil {
			return "", nil, err
		}
	}
	return base, dependencies, nil
}

func compareAcceptedPrerequisites(a, b TaskAcceptedPrerequisite) int {
	for _, pair := range [][2]string{{a.Scope.Kind, b.Scope.Kind}, {a.Scope.UID, b.Scope.UID}, {a.Prerequisite.Target.Kind, b.Prerequisite.Target.Kind}, {a.Prerequisite.Target.UID, b.Prerequisite.Target.UID}} {
		if order := cmp.Compare(pair[0], pair[1]); order != 0 {
			return order
		}
	}
	return cmp.Compare(a.Prerequisite.Revision, b.Prerequisite.Revision)
}
