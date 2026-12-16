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
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPlannerRoundInputIsBoundToAuthoringScope(t *testing.T) {
	w, _, scope, input, _ := plannerInputFixture(t)
	round := dispatch.StagePlanningRound{Strategy: "generateAndFilter", Candidates: 2}
	if _, err := NewPlannerRoundStep(input, round, nil); err == nil {
		t.Fatal("single planning accepted an auxiliary step")
	}
	input.Policy.Policy.Planning.Strategy = new(round.Strategy)
	first, err := NewPlannerRoundStep(input, round, nil)
	if err != nil {
		t.Fatal(err)
	}
	input.Round = first
	current, err := w.Ensure(context.Background(), scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e := current.Status.PlannerExecution
	retained, err := ReadPlannerExecutionInput(context.Background(), w.Repository, current)
	if err != nil || retained.Round.ID != first.ID || retained.Round.Slot.Candidate != 1 {
		t.Fatal("retained slot", err)
	}
	prior := []string{e.ID}
	second, err := NewPlannerRoundStep(input, round, prior)
	if err != nil {
		t.Fatal(err)
	}
	prior[0] = "changed"
	if second.ID != first.ID || second.Slot.Candidate != 2 || second.Prior[0] != e.ID {
		t.Fatal("lost round identity or aliased history")
	}
	if _, err := NewPlannerRoundStep(input, round, []string{e.ID, e.ID}); err == nil {
		t.Fatal("reused planner execution")
	}
	if _, err := NewPlannerRoundStep(input, round, []string{"other"}); err == nil {
		t.Fatal("foreign receipt")
	}
	input.Round = second
	if _, err := input.Envelope(e); err == nil {
		t.Fatal("replayed first candidate for second slot")
	}
	for _, mutate := range []func(*PlannerInput){
		func(v *PlannerInput) { v.Round.Slot.Candidate = 1 },
		func(v *PlannerInput) { v.Round.ID = strings.Repeat("0", 64) },
		func(v *PlannerInput) { v.Round.Config.Candidates++ },
		func(v *PlannerInput) { v.Stage.UID = "changed" },
		func(v *PlannerInput) { v.TargetRevision++ },
		func(v *PlannerInput) { v.BaseCommit = strings.Repeat("f", 40) },
		func(v *PlannerInput) { v.Scope.Goal += " changed" },
		func(v *PlannerInput) { v.Policy.Policy.Planning.Enabled = new(false) },
	} {
		raw, err := encodePlannerInput(input)
		if err != nil {
			t.Fatal(err)
		}
		changed, err := DecodePlannerInput(raw)
		if err != nil {
			t.Fatal(err)
		}
		mutate(changed)
		if _, err := encodePlannerInput(changed); err == nil {
			t.Fatal("unbound change to round")
		}
	}
}

func TestPlannerRoundRequiresExactSettlementPrefix(t *testing.T) {
	ctx := context.Background()
	w, status, scope, input, _ := plannerInputFixture(t)
	cfg, err := w.Repository.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Core.IsBare = true
	if err = w.Repository.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	if err = status.client.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	archive := PlannerSettlementWriter{Reader: w.Reader, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}
	round := dispatch.StagePlanningRound{Strategy: "generateAndFilter", Candidates: 2}
	input.Policy.Policy.Planning.Strategy = new(round.Strategy)
	var ids []string
	for i := range 2 {
		input.Round, err = NewPlannerRoundStep(input, round, ids)
		if err != nil {
			t.Fatal(err)
		}
		at := metav1.NewTime(time.Unix(1000+int64(i)*5, 0))
		scope, err = w.Ensure(ctx, scope, input, int32(i+1), at)
		if err != nil {
			t.Fatal(err)
		}
		e := scope.Status.PlannerExecution
		e.JobUID = []string{"first", "second"}[i]
		e.DispatchStartedAt = &at
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: at}
		out := plannerEnvelopeFixture(t)
		out.TaskUID, out.AttemptID, out.LoopRunID = string(scope.UID), e.ID, string(scope.UID)
		out.CompletedAt = at.Add(time.Second)
		out.Usage = dispatch.Usage{EstimatedCostCents: 37}
		publisher := PlannerOutputWriter{Repository: w.Repository, Stage: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}
		e.Output, err = publisher.Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		e.State, e.FinishedAt, e.Settled, e.SettledCostCents = plannerCompleted, &metav1.Time{Time: out.CompletedAt}, true, new(int64(37))
		if err = status.client.Status().Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
		next, err := NewPlannerRoundStep(input, round, ids)
		if err != nil {
			t.Fatal(err)
		}
		input.Round = next
		if _, err := ReadPlannerRoundHistory(ctx, w.Repository, input); err == nil {
			t.Fatal("accepted missing settlement")
		}
		if _, err = archive.Persist(ctx, scope); err != nil {
			t.Fatal(err)
		}
		history, err := ReadPlannerRoundHistory(ctx, w.Repository, input)
		if err != nil || len(history) != i+1 || history[i].Output.AttemptID != e.ID {
			t.Fatal("missing original output", err)
		}
	}
	input.Round.Prior[0], input.Round.Prior[1] = ids[1], ids[0]
	if _, err = ReadPlannerRoundHistory(ctx, w.Repository, input); err == nil {
		t.Fatal("accepted reordered settlements")
	}
	input.TargetRevision++
	input.Round, err = NewPlannerRoundStep(input, round, ids)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadPlannerRoundHistory(ctx, w.Repository, input); err == nil {
		t.Fatal("accepted previous revision")
	}
}
