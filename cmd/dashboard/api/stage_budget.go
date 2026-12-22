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

// scopeBudgetEnvelope is one Stage executor envelope on the selected scope's
// ancestor chain. Envelopes overlap: each Stage counts every descendant
// executor, so callers must never add these rows to the Project total.
type scopeBudgetEnvelope struct {
	Scope          dispatchOwner      `json:"scope"`
	AllocatedCents int64              `json:"allocatedCents"`
	SettledCents   int64              `json:"settledCents"`
	ReservedCents  int64              `json:"reservedCents"`
	HeadroomCents  int64              `json:"headroomCents"`
	Conditions     []metav1.Condition `json:"conditions"`
}

// Attribution partitions recorded spend. It never changes Project headroom.
type stageAttribution struct {
	Roles        map[string]int64 `json:"roles"`
	Unattributed int64            `json:"unattributedCents"`
}

func (h *DispatchesHandler) stageCharges(ctx context.Context, p *tidev1.Project, members map[string]dispatchOwner, objects []dispatchMemberObject) *stageAttribution {
	var history []stage.SettledDispatch
	if repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(p.UID)); err == nil {
		defer closeRepo()
		ref := tidev1.ScopeRef{Kind: "Project", Name: p.Name, UID: string(p.UID)}
		// An unavailable archive still permits current, acknowledged slots.
		if rows, readErr := stage.ReadSettledDispatches(ctx, repo, p.Namespace, ref, dispatchInventoryLimit); readErr == nil {
			history = rows
		}
	}
	return currentStageCharges(p.Status.Budget.CostSpentCents, members, objects, history...)
}

const (
	planningCharge  = "planning"
	outcomeCharge   = "outcome"
	taskCheckCharge = "taskCheck"
)

type stageCharge struct {
	ownerUID, jobUID, lane, role string
	cents                        int64
}

func receiptCharge(row stage.SettledDispatch) stageCharge {
	c := stageCharge{ownerUID: row.Owner.UID, jobUID: row.JobUID, cents: row.CostCents}
	isStage := row.Owner.Kind == stageKind
	switch {
	case isStage && row.Role == "planner":
		c.lane, c.role = planningCharge, "planner"
	case isStage && row.Role == dispatchReducerRole:
		c.lane, c.role = planningCharge, dispatchReducerRole
	case isStage && row.Role == "verifier" && row.Candidate != 0:
		c.lane, c.role = planningCharge, "planningReview"
	case isStage && row.Role == "verifier":
		c.lane, c.role = outcomeCharge, outcomeCharge
	case row.Owner.Kind == "Task" && row.Role == "verifier":
		c.lane, c.role = taskCheckCharge, taskCheckCharge
	case row.Owner.Kind == "Task" && row.Role == "executor":
		c.lane, c.role = "executor", "executor"
	}
	return c
}

func currentStageCharges(total int64, members map[string]dispatchOwner, objects []dispatchMemberObject, history ...stage.SettledDispatch) *stageAttribution {
	if total < 0 {
		return nil
	}
	charges := make(map[string]stageCharge)
	for _, row := range history {
		member, ok := members[row.Owner.UID]
		if !ok || member.Name != row.Owner.Name || member.Kind != row.Owner.Kind {
			continue
		}
		charge := receiptCharge(row)
		if _, exists := charges[row.ID]; exists || row.ID == "" || charge.role == "" {
			return nil
		}
		charges[row.ID] = charge
	}
	if !addCurrentCharges(charges, members, objects) {
		return nil
	}
	out := &stageAttribution{Roles: map[string]int64{}, Unattributed: total}
	for _, charge := range charges {
		if charge.cents < 0 || charge.cents > out.Unattributed {
			return nil
		}
		out.Roles[charge.role] += charge.cents
		out.Unattributed -= charge.cents
	}
	return out
}

func addCurrentCharges(charges map[string]stageCharge, members map[string]dispatchOwner, objects []dispatchMemberObject) bool {
	seen := make(map[string]bool)
	valid := true
	for _, entry := range objects {
		uid := string(entry.object.GetUID())
		member, ok := members[uid]
		if !ok || uid == "" || member.Kind != entry.kind || member.Name != entry.object.GetName() {
			continue
		}
		add := func(lane, id, source, job string, settled bool, cents *int64) {
			if !settled || cents == nil {
				return
			}
			if uid != source || id == "" || seen[id] {
				valid = false
				return
			}
			seen[id] = true
			if prior, exists := charges[id]; exists {
				if prior.ownerUID != uid || prior.jobUID != job || prior.cents != *cents || prior.lane != lane {
					valid = false
				}
				return
			}
			charges[id] = stageCharge{ownerUID: uid, jobUID: job, lane: lane, role: lane, cents: *cents}
		}
		switch v := entry.object.(type) {
		case *tidev1.Stage:
			if e := v.Status.PlannerExecution; e != nil {
				add(planningCharge, e.ID, e.OwnerUID, e.JobUID, e.Settled, e.SettledCostCents)
			}
			if e := v.Status.VerificationExecution; e != nil {
				add(outcomeCharge, e.ID, e.OwnerUID, e.JobUID, e.Settled, e.SettledCostCents)
			}
		case *tidev1.Task:
			if e := v.Status.StageExecution; e != nil {
				add("executor", e.ID, e.OwnerUID, e.JobUID, e.Settled, e.SettledCostCents)
			}
			if e := v.Status.StageCheckExecution; e != nil {
				add(taskCheckCharge, e.ID, e.OwnerUID, e.JobUID, e.Settled, e.SettledCostCents)
			}
		}
	}
	return valid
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
		ref := tidev1.ScopeRef{Kind: stageKind, Name: row.Scope.Name, UID: row.Scope.UID}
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
