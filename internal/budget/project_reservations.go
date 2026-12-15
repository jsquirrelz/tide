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
	"fmt"
	"math"
	"sort"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func projectReservations(ctx context.Context, reader client.Reader, store *ReservationStore, project *tidev1.Project) (*ReservationStore, error) {
	projected, _, err := projectReservationEvidence(ctx, reader, store, project)
	return projected, err
}

func projectReservationEvidence(ctx context.Context, reader client.Reader, store *ReservationStore, project *tidev1.Project) (*ReservationStore, map[string]Obligation, error) {
	var jobs batchv1.JobList
	if err := reader.List(ctx, &jobs, client.InNamespace(project.Namespace), client.MatchingLabels{projectUIDLabel: string(project.UID)}, client.Limit(4097)); err != nil {
		return nil, nil, err
	}
	if len(jobs.Items) > 4096 || jobs.Continue != "" {
		return nil, nil, fmt.Errorf("stage admission Job scan exceeds bound")
	}
	obligations, err := ReadProjectObligations(ctx, reader, project, jobs.Items)
	if err != nil {
		return nil, nil, err
	}
	projected := NewReservationStore()
	projected.Defaults = store.CapDefaults()
	seen := make(map[string]Obligation)
	for _, o := range obligations {
		seen[o.Key] = o
		projected.reserveScopedLane(reservationProjectScope(project), o.Key, o.Cents, !o.LeafExecutor)
	}
	// Keep reservations made before their Job/source write becomes visible.
	store.mu.RLock()
	defer store.mu.RUnlock()
	for key, cents := range store.m {
		if store.projects[key] == "" || store.projects[key] == reservationProjectScope(project) {
			if cents < 0 {
				return nil, nil, fmt.Errorf("invalid in-memory reservation")
			}
			// Durable source identity determines envelope coverage. Without a
			// receipt, preserve the lane recorded before source publication.
			// An unclassified local duplicate must not turn planner spend into
			// leaf-executor spend while retaining a larger conservative amount.
			nonExecutor := store.nonExecutor[key]
			if obligation, ok := seen[key]; ok {
				nonExecutor = !obligation.LeafExecutor
			}
			projected.reserveScopedLane(reservationProjectScope(project), key, max(cents, projected.ReservedFor(key)), nonExecutor)
		}
	}
	return projected, seen, nil
}

// ReadProjectObligations combines retained Jobs and protected native execution
// receipts under their original Project, including receipts without a Job and
// terminal/deleting sources outside the current graph. It shares admission's
// classification and fails the complete read on conflicting or missing evidence.
// Jobs must be the caller's bounded authoritative namespace/Project UID inventory.
func ReadProjectObligations(ctx context.Context, reader client.Reader, project *tidev1.Project, jobs []batchv1.Job) ([]Obligation, error) {
	if reader == nil || project == nil || project.Namespace == "" || project.UID == "" || project.Spec.TopologyMode.Effective() != tidev1.TopologyModeStages {
		return nil, fmt.Errorf("native Project identity and authoritative reader are required")
	}
	if len(jobs) > 4096 {
		return nil, fmt.Errorf("stage admission Job scan exceeds bound")
	}
	obligations, err := OutstandingObligations(ctx, reader, jobs)
	if err != nil {
		return nil, err
	}
	var scopes tidev1.StageList
	if err := reader.List(ctx, &scopes, client.InNamespace(project.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(scopes.Items) > 4096 || scopes.Continue != "" {
		return nil, fmt.Errorf("stage admission scope scan exceeds bound")
	}
	projects := map[client.ObjectKey]*tidev1.Project{client.ObjectKeyFromObject(project): project}
	receipts := make(map[string]bool)
	for i := range scopes.Items {
		scope := &scopes.Items[i]
		if scope.Spec.ProjectRef.UID != string(project.UID) {
			continue
		}
		for _, lane := range []string{"", "verifier"} {
			o, err := stageLaneReservation(ctx, reader, scope, projects, lane)
			if err != nil {
				return nil, err
			}
			if o != nil {
				if receipts[o.Key] {
					return nil, fmt.Errorf("duplicate Stage reservation identity")
				}
				receipts[o.Key] = true
				obligations = append(obligations, *o)
			}
		}
	}
	taskObligations, err := stageTaskReservations(ctx, reader, project)
	if err != nil {
		return nil, err
	}
	for _, o := range taskObligations {
		if receipts[o.Key] {
			return nil, fmt.Errorf("native reservation identity spans source roles")
		}
		receipts[o.Key] = true
	}
	obligations = append(obligations, taskObligations...)
	seen := make(map[string]Obligation)
	for _, o := range obligations {
		if o.ProjectUID != string(project.UID) || o.Namespace != project.Namespace {
			return nil, fmt.Errorf("stage admission obligation belongs to another Project")
		}
		if prior, ok := seen[o.Key]; ok && prior != o {
			return nil, fmt.Errorf("conflicting Stage admission obligation")
		}
		seen[o.Key] = o
	}
	result := make([]Obligation, 0, len(seen))
	var total int64
	for _, o := range seen {
		if o.Cents < 1 || o.Cents > math.MaxInt64-total {
			return nil, fmt.Errorf("invalid or overflowing native Project reservations")
		}
		total += o.Cents
		result = append(result, o)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result, nil
}
