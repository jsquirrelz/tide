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

package budget

import (
	"context"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// IsLeafExecutorTask identifies work covered by a leaf-executor envelope.
// Higher-rung planning candidates and reducers remain in Project accounting.
func IsLeafExecutorTask(task *tidev1.Task) bool {
	return task != nil && (task.Spec.Rung == "" || task.Spec.Rung == "task") &&
		(task.Spec.Tidepool == nil || task.Spec.Tidepool.Reduce == nil)
}

// ReserveNonExecutorForProject preserves lane information before a Job exists.
// It charges Project headroom normally while excluding the reservation from
// the leaf-executor view. Reconstruction uses the validated Job/source pair.
func (s *ReservationStore) ReserveNonExecutorForProject(project *tidev1.Project, key string, cents int64) {
	s.reserveScopedLane(reservationProjectScope(project), key, cents, true)
}

// TotalLeafExecutorReservedFor sums bare keys for eligible leaf Task UIDs.
// Callers supply only IsLeafExecutorTask members. Unclassified legacy entries
// remain conservative; known verifier/planner entries and derived keys do not
// consume leaf-executor headroom. Project totals still include every entry.
func (s *ReservationStore) TotalLeafExecutorReservedFor(uids []string) int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	var total int64
	for _, uid := range uids {
		if !seen[uid] && !s.nonExecutor[uid] {
			total = addReservationCents(total, s.m[uid])
		}
		seen[uid] = true
	}
	return total
}

// ExecutorTaskUIDs retains the native spec-reference subtree but excludes
// auxiliary planning and reducer Tasks from envelope accounting.
func ExecutorTaskUIDs(ctx context.Context, c client.Client, ns, kind, name string) ([]string, error) {
	uids, err := DescendantTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return nil, err
	}
	var tasks tidev1.TaskList
	if err := c.List(ctx, &tasks, client.InNamespace(ns)); err != nil {
		return nil, err
	}
	eligible := map[string]bool{}
	for i := range tasks.Items {
		eligible[string(tasks.Items[i].UID)] = IsLeafExecutorTask(&tasks.Items[i])
	}
	out := make([]string, 0, len(uids))
	for _, uid := range uids {
		if eligible[uid] {
			out = append(out, uid)
		}
	}
	return out, nil
}

func ExecutorSubtreeSettledCents(ctx context.Context, c client.Client, ns, kind, name string) (int64, error) {
	uids, err := ExecutorTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, err
	}
	return settledCentsForUIDs(ctx, c, ns, uids)
}

// ExecutorSubtreeCommittedCents is the envelope enforcement and allocation
// retirement view. Project settlement and reservation release remain all-role.
func ExecutorSubtreeCommittedCents(ctx context.Context, c client.Client, store *ReservationStore, ns, kind, name string) (int64, int64, error) {
	uids, err := ExecutorTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, 0, err
	}
	settled, err := settledCentsForUIDs(ctx, c, ns, uids)
	if err != nil {
		return 0, 0, err
	}
	return settled, store.TotalLeafExecutorReservedFor(uids), nil
}

func ExecutorSubtreeReservedFromJobs(ctx context.Context, c client.Client, ns string, uids []string) (int64, error) {
	return subtreeReservedFromJobs(ctx, c, ns, uids, true)
}

func ExecutorSubtreeSpendIndex(ctx context.Context, c client.Reader, jobsReader client.Reader, ns string) (SpendIndex, error) {
	return subtreeSpendIndex(ctx, c, jobsReader, ns, true)
}
