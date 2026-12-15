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
	"fmt"
	"math"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type scopeBudgetEnvelope struct {
	Scope          dispatchOwner      `json:"scope"`
	AllocatedCents int64              `json:"allocatedCents"`
	SettledCents   int64              `json:"settledCents"`
	ReservedCents  int64              `json:"reservedCents"`
	HeadroomCents  int64              `json:"headroomCents"`
	Conditions     []metav1.Condition `json:"conditions"`
}

// scopeBudgetEnvelopes follows the native oversight/billing spec-reference
// chain, which can differ from an auxiliary Task's controller-owner tree.
// Every charged leaf/source is counted once in each applicable envelope;
// callers must never add these overlapping rows to the Project total.
func scopeBudgetEnvelopes(selectedUID string, members map[string]dispatchOwner, objects []dispatchMemberObject, obligations []budget.Obligation) ([]scopeBudgetEnvelope, string, error) {
	byName := map[string]client.Object{}
	byUID := map[string]client.Object{}
	for _, entry := range objects {
		byName[entry.kind+"/"+entry.object.GetName()] = entry.object
		byUID[string(entry.object.GetUID())] = entry.object
	}
	chain := func(start client.Object) ([]client.Object, string, error) {
		out := []client.Object{}
		for current := start; current != nil; {
			if _, ok := members[string(current.GetUID())]; !ok {
				return nil, "", fmt.Errorf("budget ancestor is outside current Project membership")
			}
			out = append(out, current)
			kind, name := "", ""
			switch obj := current.(type) {
			case *tidev1.Task:
				kind, name = "Plan", obj.Spec.PlanRef
			case *tidev1.Plan:
				kind, name = "Phase", obj.Spec.PhaseRef
			case *tidev1.Phase:
				kind, name = "Milestone", obj.Spec.MilestoneRef
			}
			if name == "" {
				break
			}
			next := byName[kind+"/"+name]
			if next == nil {
				return out, "Native ancestor chain stops at missing " + kind + "/" + name, nil
			}
			current = next
		}
		return out, "", nil
	}
	selected, ok := members[selectedUID]
	if !ok {
		return nil, "", fmt.Errorf("selected scope identity unavailable")
	}
	rows := []scopeBudgetEnvelope{}
	if selected.Kind == "Project" {
		return rows, "Project limits apply to the entire run", nil
	}
	ancestors, note, err := chain(byUID[selectedUID])
	if err != nil {
		return nil, "", err
	}
	rowByUID := map[string]int{}
	for _, obj := range ancestors {
		var envelope *tidev1.BudgetEnvelope
		var conditions []metav1.Condition
		switch v := obj.(type) {
		case *tidev1.Milestone:
			envelope, conditions = v.Spec.Budget, v.Status.Conditions
		case *tidev1.Phase:
			envelope, conditions = v.Spec.Budget, v.Status.Conditions
		}
		if envelope == nil {
			continue
		}
		rowByUID[string(obj.GetUID())] = len(rows)
		holds := []metav1.Condition{}
		for _, c := range conditions {
			if c.Type == tidev1.ConditionBudgetExhausted && c.Status == metav1.ConditionTrue {
				holds = append(holds, c)
			}
		}
		rows = append(rows, scopeBudgetEnvelope{Scope: members[string(obj.GetUID())], AllocatedCents: envelope.AllocatedCents, Conditions: holds})
	}
	reservedByUID := executorReservationsByUID(obligations)
	for uid := range members {
		obj := byUID[uid]
		if obj == nil {
			continue
		}
		sourceChain, _, chainErr := chain(obj)
		if chainErr != nil {
			return nil, "", chainErr
		}
		var settled int64
		if task, ok := obj.(*tidev1.Task); ok && budget.IsLeafExecutorTask(task) {
			settled = task.Status.LoopStatus.CostCents
		}
		if settled < 0 {
			return nil, "", fmt.Errorf("negative leaf settlement")
		}
		for _, parent := range sourceChain {
			index, ok := rowByUID[string(parent.GetUID())]
			if !ok {
				continue
			}
			if settled > math.MaxInt64-rows[index].SettledCents {
				return nil, "", fmt.Errorf("leaf settlement overflow")
			}
			rows[index].SettledCents += settled
			rows[index].ReservedCents += reservedByUID[uid]
		}
	}
	for i := range rows {
		headroom := max(int64(0), rows[i].AllocatedCents-rows[i].SettledCents)
		rows[i].HeadroomCents = max(int64(0), headroom-rows[i].ReservedCents)
	}
	return rows, note, nil
}

func executorReservationsByUID(obligations []budget.Obligation) map[string]int64 {
	reservedByUID := map[string]int64{}
	for _, o := range obligations {
		if o.LeafExecutor {
			reservedByUID[o.SourceUID] += o.Cents
		}
	}
	return reservedByUID
}
