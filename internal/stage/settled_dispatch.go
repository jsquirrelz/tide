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
	"maps"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SettledDispatch is a read-only projection. RequestedAt and FinishedAt
// describe the execution receipt, never the worker container's interval.
type SettledDispatch struct {
	Owner                            tidev1.ScopeRef
	ID, JobName, JobUID, Role, State string
	Attempt                          int32
	Candidate                        int32
	Seat                             int
	RequestedAt                      metav1.Time
	FinishedAt                       *metav1.Time
	CostCents                        int64
}

// ReadSettledDispatches reads each immutable receipt once. Never return a
// partial history on a conflicting identity or a racing Git reference update.
// Outcome receipts authenticate their accepted descendants, so the whole read
// shares one bounded native observation, or the caller's active one.
func ReadSettledDispatches(ctx context.Context, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, limit int) ([]SettledDispatch, error) {
	return observeNativeRead(ctx, repo, func(view *gogit.Repository) ([]SettledDispatch, error) {
		return readSettledDispatches(ctx, view, namespace, project, limit)
	})
}

func readSettledDispatches(ctx context.Context, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, limit int) ([]SettledDispatch, error) {
	if repo == nil || !validPlannerSettlementProject(project) || !boundedText(namespace, 63) || limit < 1 || limit > taskSettlementInventoryMax {
		return nil, fmt.Errorf("invalid dispatch history scope or bound")
	}
	refs := map[string]map[plumbing.ReferenceName]plumbing.Hash{}
	seen, jobs := map[string]bool{}, map[string]bool{}
	var history []SettledDispatch
	total := 0
	for _, prefix := range []string{plannerSettlementReferencePrefix, taskSettlementReferencePrefix, taskCheckSettlementReferencePrefix, outcomeSettlementReferencePrefix} {
		batch, err := scanSettlementReferences(ctx, repo, limit, prefix)
		if err != nil {
			return nil, err
		}
		total += len(batch)
		if total > limit {
			return nil, fmt.Errorf("dispatch history exceeds supported limit")
		}
		refs[prefix] = batch
		for name, hash := range batch {
			row, err := readDispatchSettlement(ctx, repo, namespace, project, prefix, plumbing.NewHashReference(name, hash))
			if err != nil {
				return nil, err
			}
			if seen[row.ID] || row.JobUID != "" && jobs[row.JobUID] {
				return nil, fmt.Errorf("conflicting dispatch settlement identity")
			}
			seen[row.ID] = true
			// An interrupted reservation without an observed Job is not a Job.
			if row.JobUID != "" {
				jobs[row.JobUID] = true
				history = append(history, row)
			}
		}
	}
	for prefix, before := range refs {
		after, err := scanSettlementReferences(ctx, repo, limit, prefix)
		if err != nil {
			return nil, err
		}
		if !maps.Equal(before, after) {
			return nil, ObservationChanged("dispatch history changed during read")
		}
	}
	slices.SortFunc(history, func(a, b SettledDispatch) int { return strings.Compare(a.ID, b.ID) })
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return history, nil
}

func readDispatchSettlement(ctx context.Context, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, prefix string, ref *plumbing.Reference) (SettledDispatch, error) {
	var row SettledDispatch
	var ns string
	var owner tidev1.ScopeRef
	var e *tidev1.StagePlannerExecution
	var cost *int64
	switch prefix {
	case plannerSettlementReferencePrefix:
		var receipt PlannerRoundReceipt
		_, s, err := readPlannerSettlementReference(ctx, repo, ref, &receipt)
		if err != nil {
			return row, err
		}
		ns, owner, row.Owner, e, cost, row.Role = s.Namespace, s.Project, s.Stage, &s.Execution, s.Execution.SettledCostCents, "planner"
		if step := receipt.Input.Round; step != nil {
			row.Role, row.Candidate, row.Seat = step.Slot.Role, step.Slot.Candidate, step.Slot.Seat
		}
	case taskSettlementReferencePrefix:
		_, s, err := readTaskSettlementReference(ctx, repo, ref)
		if err != nil {
			return row, err
		}
		ns, owner, row.Owner, e, cost, row.Role = s.Namespace, s.Project, s.Task, taskExecutionReceipt(&s.Execution), s.Execution.SettledCostCents, "executor"
	case taskCheckSettlementReferencePrefix:
		_, s, err := readTaskCheckSettlementReference(ctx, repo, ref)
		if err != nil {
			return row, err
		}
		ns, owner, row.Owner, e, cost, row.Role = s.Namespace, s.Project, s.Task, taskCheckExecutionReceipt(&s.Execution), s.Execution.SettledCostCents, "verifier"
	case outcomeSettlementReferencePrefix:
		_, s, err := readOutcomeSettlementReference(ctx, repo, ref)
		if err != nil {
			return row, err
		}
		ns, owner, row.Owner, e, cost, row.Role = s.Namespace, s.Project, s.Stage, &s.Execution.StagePlannerExecution, s.Execution.SettledCostCents, "verifier"
	}
	if ns != namespace || owner != project || e == nil || cost == nil || *cost < 0 || !e.Settled || e.OwnerUID != row.Owner.UID || e.FinishedAt == nil {
		return row, fmt.Errorf("dispatch receipt lacks original ownership or settlement")
	}
	row.ID, row.JobName, row.JobUID, row.State, row.Attempt = e.ID, e.JobName, e.JobUID, e.State, e.Attempt
	row.RequestedAt, row.FinishedAt, row.CostCents = e.RequestedAt, e.FinishedAt, *cost
	return row, nil
}
