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

// subtree.go — per-node subtree spend derivation (Phase 62 OVR-03), the seam
// 62-10 (envelope enforcement) and 62-11 (dashboard gauge) call. Per
// MilestoneStatus/PhaseStatus's own "PERSIST-02 enforced: NO aggregate
// fields" doc comment, subtree spend is DERIVED at read time from Task leaf
// actuals on every call — never cached (D-62-07a).
//
// The walk here is by OWNERSHIP (Task.Spec.PlanRef -> Plan.Spec.PhaseRef ->
// Phase.Spec.MilestoneRef), not by the dependency DAG — refunding/enforcing
// against the dependency closure would attribute money to nodes that never
// held it (D-62-07c). This file deliberately imports no forward-reachability
// / transitive-dependency-closure helper from pkg/dag.
package budget

import (
	"context"
	"fmt"
	"strconv"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// descendantTasks performs the ownership walk down from the named node (kind
// one of "milestone"|"phase"|"plan"|"task") to the Task objects it owns.
// Returns an empty slice (never an error) when the node has no descendants;
// any List error is returned immediately, never swallowed into a partial
// result that could silently under-report spend.
func descendantTasks(ctx context.Context, c client.Client, ns, kind, name string) ([]tidev1alpha3.Task, error) {
	if kind == "task" {
		var t tidev1alpha3.Task
		if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, &t); err != nil {
			return nil, fmt.Errorf("get task %s/%s: %w", ns, name, err)
		}
		return []tidev1alpha3.Task{t}, nil
	}

	var taskList tidev1alpha3.TaskList
	if err := c.List(ctx, &taskList, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	var planNames map[string]struct{}
	switch kind {
	case "plan":
		planNames = map[string]struct{}{name: {}}
	case "phase":
		var planList tidev1alpha3.PlanList
		if err := c.List(ctx, &planList, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("list plans: %w", err)
		}
		planNames = map[string]struct{}{}
		for i := range planList.Items {
			p := &planList.Items[i]
			if p.Spec.PhaseRef == name {
				planNames[p.Name] = struct{}{}
			}
		}
	case "milestone":
		var phaseList tidev1alpha3.PhaseList
		if err := c.List(ctx, &phaseList, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("list phases: %w", err)
		}
		phaseNames := map[string]struct{}{}
		for i := range phaseList.Items {
			ph := &phaseList.Items[i]
			if ph.Spec.MilestoneRef == name {
				phaseNames[ph.Name] = struct{}{}
			}
		}
		var planList tidev1alpha3.PlanList
		if err := c.List(ctx, &planList, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("list plans: %w", err)
		}
		planNames = map[string]struct{}{}
		for i := range planList.Items {
			p := &planList.Items[i]
			// An orphan Plan whose PhaseRef names no existing Phase under
			// this Milestone is excluded — it belongs to nothing (rather
			// than being silently attributed to every ancestor).
			if _, ok := phaseNames[p.Spec.PhaseRef]; ok {
				planNames[p.Name] = struct{}{}
			}
		}
	default:
		return nil, fmt.Errorf("budget: unknown kind %q", kind)
	}

	seen := map[string]struct{}{}
	var tasks []tidev1alpha3.Task
	for i := range taskList.Items {
		t := &taskList.Items[i]
		if _, ok := planNames[t.Spec.PlanRef]; !ok {
			continue
		}
		uid := string(t.UID)
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		tasks = append(tasks, *t)
	}
	return tasks, nil
}

// DescendantTaskUIDs returns the UIDs of every Task owned by the named node,
// deduplicated. For a Milestone this is every Task under every Phase under
// every Plan; for a Phase, the Tasks under its Plans; for a Plan, its own
// Tasks; for a Task, that Task's own UID.
func DescendantTaskUIDs(ctx context.Context, c client.Client, ns, kind, name string) ([]string, error) {
	tasks, err := descendantTasks(ctx, c, ns, kind, name)
	if err != nil {
		return nil, err
	}
	uids := make([]string, len(tasks))
	for i, t := range tasks {
		uids[i] = string(t.UID)
	}
	return uids, nil
}

// SubtreeSettledCents sums Status.LoopStatus.CostCents across the node's
// descendant Tasks. A Task with a zero value contributes zero, never an
// error. Derived at read time and deliberately never cached (D-62-07a,
// PERSIST-02) — the cost is one List per call, the same order the wave
// re-derivation already pays each reconcile.
func SubtreeSettledCents(ctx context.Context, c client.Client, ns, kind, name string) (int64, error) {
	tasks, err := descendantTasks(ctx, c, ns, kind, name)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, t := range tasks {
		total += t.Status.LoopStatus.CostCents
	}
	return total, nil
}

// SubtreeCommittedCents returns (settled, reserved) for the manager's
// in-process path: settled from Task leaf actuals, reserved from the live
// ReservationStore (D-10, the same ledger every dispatch path reads).
func SubtreeCommittedCents(
	ctx context.Context, c client.Client, store *ReservationStore, ns, kind, name string,
) (settled, reserved int64, err error) {
	uids, err := DescendantTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, 0, err
	}
	settled, err = SubtreeSettledCents(ctx, c, ns, kind, name)
	if err != nil {
		return 0, 0, err
	}
	reserved = store.TotalReservedFor(uids)
	return settled, reserved, nil
}

// SubtreeReservedFromJobs is the out-of-process path (dashboard, CLI): it
// performs exactly the scan RederiveReservations uses to rebuild the
// manager's in-process store on restart (D-62-07e), so it is the same source
// of truth rather than a second ledger. The manager itself keeps using
// SubtreeCommittedCents against the live store (D-10).
//
// Mirrors RederiveReservations: counts only Jobs with Status.Active > 0,
// skips system-level evaluator Jobs, skips Jobs with a missing/malformed/
// zero reserved-cost label, and sums only for the supplied taskUIDs. A List
// error is returned, never swallowed into a low number that would silently
// authorize spend.
func SubtreeReservedFromJobs(ctx context.Context, c client.Client, ns string, taskUIDs []string) (int64, error) {
	if len(taskUIDs) == 0 {
		return 0, nil
	}
	want := make(map[string]struct{}, len(taskUIDs))
	for _, uid := range taskUIDs {
		want[uid] = struct{}{}
	}

	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(ns), client.HasLabels{reservedCostLabel}); err != nil {
		return 0, fmt.Errorf("list jobs: %w", err)
	}

	var total int64
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if job.Status.Active <= 0 {
			continue
		}
		if job.Labels[levelLabel] == systemLevel {
			continue
		}
		taskUID := job.Labels[taskUIDLabel]
		if _, ok := want[taskUID]; !ok {
			continue
		}
		rawCents := job.Labels[reservedCostLabel]
		cents, err := strconv.ParseInt(rawCents, 10, 64)
		if err != nil || cents <= 0 {
			continue
		}
		total += cents
	}
	return total, nil
}
