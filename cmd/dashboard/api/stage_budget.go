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

package api

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Only the current, UID-bound execution slots have role attribution here.
// Earlier attempts, removed owners and unpriced records remain in the balance.
type stageAttribution struct {
	Roles        map[string]int64 `json:"roles"`
	Unattributed int64            `json:"unattributedCents"`
}

func currentStageCharges(total int64, members map[string]dispatchOwner, objects []dispatchMemberObject) *stageAttribution {
	out := &stageAttribution{Roles: map[string]int64{}, Unattributed: total}
	seen := make(map[string]bool)
	invalid := total < 0
	for _, entry := range objects {
		uid := string(entry.object.GetUID())
		owner, ok := members[uid]
		if !ok || uid == "" || owner.Kind != entry.kind || owner.Name != entry.object.GetName() {
			continue
		}
		add := func(role, id, source string, settled bool, cents *int64) {
			if !settled || cents == nil {
				return
			}
			if uid != source || id == "" || seen[id] || *cents < 0 || *cents > out.Unattributed {
				invalid = true
				return
			}
			seen[id] = true
			out.Roles[role] += *cents
			out.Unattributed -= *cents
		}
		switch v := entry.object.(type) {
		case *tidev1.Stage:
			if e := v.Status.PlannerExecution; e != nil {
				add("planner", e.ID, e.OwnerUID, e.Settled, e.SettledCostCents)
			}
			if e := v.Status.VerificationExecution; e != nil {
				add("outcome", e.ID, e.OwnerUID, e.Settled, e.SettledCostCents)
			}
		case *tidev1.Task:
			if e := v.Status.StageExecution; e != nil {
				add("executor", e.ID, e.OwnerUID, e.Settled, e.SettledCostCents)
			}
			if e := v.Status.StageCheckExecution; e != nil {
				add("taskCheck", e.ID, e.OwnerUID, e.Settled, e.SettledCostCents)
			}
		}
	}
	if invalid {
		return nil
	}
	return out
}

func (h *DispatchesHandler) stageBudgetEnvelopes(ctx context.Context, reader client.Reader, p *tidev1.Project, selected string, members map[string]dispatchOwner, objects []dispatchMemberObject, obligations []budget.Obligation) ([]scopeBudgetEnvelope, string) {
	stages := make(map[string]*tidev1.Stage)
	tasks := make(map[string]*tidev1.Task)
	for _, entry := range objects {
		uid := string(entry.object.GetUID())
		if _, ok := members[uid]; !ok {
			continue
		}
		switch v := entry.object.(type) {
		case *tidev1.Stage:
			stages[uid] = v
		case *tidev1.Task:
			tasks[uid] = v
		}
	}
	const unavailable = "Stage executor envelope headroom unavailable until retained charges and reservation ancestry can be verified"
	var rows []scopeBudgetEnvelope
	remaining := len(members)
	for uid := selected; uid != string(p.UID); uid = members[uid].ParentUID {
		remaining--
		member, ok := members[uid]
		if !ok || member.ParentUID == "" || remaining < 0 {
			return nil, unavailable
		}
		if member.Kind == "Task" {
			continue
		}
		scope := stages[uid]
		if scope == nil {
			return nil, unavailable
		}
		if scope.Spec.Budget == nil {
			continue
		}
		row := scopeBudgetEnvelope{Scope: member, AllocatedCents: scope.Spec.Budget.AllocatedCents, Conditions: []metav1.Condition{}}
		if c := currentScopeCondition(scope.Status.Conditions, scope.Generation, tidev1.ConditionBudgetExhausted); c != nil && c.Status == metav1.ConditionTrue {
			row.Conditions = append(row.Conditions, *c)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, "No Stage executor envelope applies to this selection"
	}
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(p.UID))
	if err != nil {
		return nil, unavailable
	}
	defer closeRepo()
	if err := fillStageBudgetEnvelopes(ctx, reader, repo, p, rows, tasks, obligations); err != nil {
		return nil, unavailable
	}
	return rows, "Each Stage includes its descendant executors. These amounts overlap."
}

func fillStageBudgetEnvelopes(ctx context.Context, reader client.Reader, repo *gogit.Repository, p *tidev1.Project, rows []scopeBudgetEnvelope, tasks map[string]*tidev1.Task, obligations []budget.Obligation) error {
	costs, err := stage.ReadTaskAcknowledgedCosts(ctx, reader, repo, p, dispatchInventoryLimit)
	if err != nil {
		return err
	}
	if err := costs.VerifyCoverage(); err != nil {
		return err
	}
	reserved, err := budget.ObserveStageExecutorReservations(ctx, repo, tasks, obligations)
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		ref := tidev1.ScopeRef{Kind: "Stage", Name: row.Scope.Name, UID: row.Scope.UID}
		if row.SettledCents, err = costs.ExecutorCost(ref); err != nil {
			return err
		}
		if row.ReservedCents, err = reserved.ReservedCents(ref); err != nil {
			return err
		}
		if row.AllocatedCents < 0 {
			return fmt.Errorf("negative Stage envelope")
		}
		row.HeadroomCents = max(int64(0), max(int64(0), row.AllocatedCents-row.SettledCents)-row.ReservedCents)
	}
	return costs.Check(ctx, reader, repo)
}
