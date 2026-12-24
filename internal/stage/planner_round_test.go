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
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPlannerRoundInputIsBoundToAuthoringScope(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	testPlannerReviewPrefix(t, true)
}

func TestPlannerRoundLastReviewRequiresExactSettlement(t *testing.T) {
	t.Parallel()
	testPlannerReviewPrefix(t, false)
}

func testPlannerReviewPrefix(t *testing.T, mixed bool) {
	t.Helper()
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
	ids := make([]string, 0, 2)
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
	if err = input.BindPlannerReview(ctx, w.Repository); err != nil {
		t.Fatal(err)
	}
	if input.Round.Review.Output.ExecutionID != ids[0] {
		t.Fatal("seat did not see its own candidate")
	}
	reviewer, err := w.Ensure(ctx, scope, input, 3, metav1.NewTime(time.Unix(1010, 0)))
	if err != nil {
		t.Fatal(err)
	}
	env, err := input.Envelope(reviewer.Status.PlannerExecution)
	if err != nil || env.Role != "verifier" || env.Level != "stage" || !strings.Contains(env.Prompt, "planningMarkdown") {
		t.Fatal("missing independent review prompt", err)
	}
	original := *input.Round.Review
	input.Round.Review.Proposal = "{}"
	if _, err = ReadPlannerRoundHistory(ctx, w.Repository, input); err == nil {
		t.Fatal("allowed substitution of proposal")
	}
	*input.Round.Review = original
	input.Round.Review.Output.ExecutionID = ids[1]
	if _, err = ReadPlannerRoundHistory(ctx, w.Repository, input); err == nil {
		t.Fatal("allowed substitution of candidate")
	}
	*input.Round.Review = original
	firstVote := reviewer.Status.PlannerExecution
	firstVote.JobUID = "review-first"
	firstVote.DispatchStartedAt = &firstVote.RequestedAt
	firstVote.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: firstVote.RequestedAt}
	out := plannerEnvelopeFixture(t)
	out.TaskUID, out.AttemptID, out.LoopRunID = string(scope.UID), firstVote.ID, string(scope.UID)
	out.CompletedAt = firstVote.RequestedAt.Add(time.Second)
	out.Usage = dispatch.Usage{EstimatedCostCents: 37}
	out.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}
	history, err := ReadPlannerRoundHistory(ctx, w.Repository, input)
	if err != nil {
		t.Fatal(err)
	}
	valid := out
	valid.StageProposal = nil
	receipt := PlannerRoundReceipt{Input: input, Execution: *firstVote, Output: &valid}
	if err := receipt.validateResult(history); err != nil {
		t.Fatal(err)
	}
	// A mixed receipt can settle but must not count as an independent evaluation.
	if !mixed {
		out = valid
	}
	publisher := PlannerOutputWriter{Repository: w.Repository, Stage: reviewer, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}
	firstVote.Output, err = publisher.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	firstVote.State, firstVote.FinishedAt, firstVote.Settled, firstVote.SettledCostCents = plannerCompleted, &metav1.Time{Time: out.CompletedAt}, true, new(int64(37))
	if err = status.client.Status().Update(ctx, reviewer); err != nil {
		t.Fatal(err)
	}
	if _, err = archive.Persist(ctx, reviewer); err != nil {
		t.Fatal(err)
	}
	next := *input
	next.Round, err = NewPlannerRoundStep(input, round, append(ids, firstVote.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !mixed {
		if err = next.BindPlannerReview(ctx, w.Repository); err != nil {
			t.Fatal(err)
		}
		if next.Round.Review.Output.ExecutionID != ids[1] {
			t.Fatal("second reviewer received the wrong candidate")
		}
		last, err := w.Ensure(ctx, reviewer, &next, 4, metav1.NewTime(time.Unix(1015, 0)))
		if err != nil {
			t.Fatal(err)
		}
		vote := last.Status.PlannerExecution
		vote.JobUID = "review-second"
		vote.DispatchStartedAt = &vote.RequestedAt
		vote.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: vote.RequestedAt}
		out.AttemptID, out.CompletedAt = vote.ID, vote.RequestedAt.Add(time.Second)
		out.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictBlocked}
		publisher.Stage = last
		vote.Output, err = publisher.Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		vote.State, vote.FinishedAt, vote.Settled, vote.SettledCostCents = plannerCompleted, &metav1.Time{Time: out.CompletedAt}, true, new(int64(37))
		if err = status.client.Status().Update(ctx, last); err != nil {
			t.Fatal(err)
		}
		if _, err = ReadSettledPlannerRound(ctx, w.Repository, last); err == nil {
			t.Fatal("counted a missing final settlement")
		}
		if _, err = archive.Persist(ctx, last); err != nil {
			t.Fatal(err)
		}
		completed, err := ReadSettledPlannerRound(ctx, w.Repository, last)
		if err != nil || len(completed) != 4 || completed[2].Output.Verdict.Verdict != dispatch.VerdictApproved ||
			completed[3].Output.Verdict.Verdict != dispatch.VerdictBlocked {
			t.Fatal("expected two proposals followed by two independent decisions", err)
		}
		changed := last.DeepCopy()
		changed.Status.PlannerExecution.SettledCostCents = new(int64(38))
		if _, err = ReadSettledPlannerRound(ctx, w.Repository, changed); err == nil {
			t.Fatal("counted final verdict with a substituted settlement")
		}
		assertPlannerWinnerPublication(t, w, status, last, completed)
		return
	}
	if _, err = ReadSettledPlannerRound(ctx, w.Repository, reviewer); err == nil {
		t.Fatal("accepted a mixed review as the current receipt")
	}
	if err = next.BindPlannerReview(ctx, w.Repository); err == nil {
		t.Fatal("accepted a mixed review and proposal")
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

func assertPlannerWinnerPublication(t *testing.T, w PlannerIntentWriter, status *publicationTestWriter, last *tidev1.Stage, completed []PlannerRoundReceipt) {
	t.Helper()
	ctx := context.Background()
	assertPlannerDispatches(t, w, last, completed)
	first := completed[0]
	if err := status.client.Create(ctx, rootArtifactProject(first.Input.BaseCommit)); err != nil {
		t.Fatal(err)
	}
	c := &lostPlannerPlanClient{Client: status.client, lose: true}
	pub := PlannerPlanPublication{Reader: c, Writer: c, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail,
		Check: func(_ context.Context, s *tidev1.Stage, _ *tidev1.Project, in *PlannerInput) error {
			if !reflect.DeepEqual(s.Status.PlannerExecution, last.Status.PlannerExecution) || !reflect.DeepEqual(in, first.Input) {
				t.Fatal("publication must retain the voter and check the actual author")
			}
			return nil
		},
		Validate: func(context.Context, *tidev1.Stage, *tidev1.Project, *PlannerProposal) error { return nil },
	}
	for _, rank := range [][]int32{nil, {2}, {1, 1}, {0}, {3}, {1}} {
		pub.Rank = func(config *dispatch.StagePlanningRound, votes []dispatch.GateDecision) ([]int32, error) {
			if config.Candidates != 2 || len(votes) != 2 || votes[0].Verdict != dispatch.VerdictApproved || votes[1].Verdict != dispatch.VerdictBlocked {
				t.Fatal("ranking used incorrect votes")
			}
			return rank, nil
		}
		_, err := pub.Publish(ctx, last)
		if err == nil {
			t.Fatal("expected ranking error or lost write response", rank)
		}
		if !reflect.DeepEqual(rank, []int32{1}) && c.patches != 0 {
			t.Fatal("invalid winner reached the API")
		}
	}
	if c.patches != 1 {
		t.Fatal("winner never reached the API")
	}
	published, err := pub.Publish(ctx, last)
	if err != nil || c.patches != 1 || !reflect.DeepEqual(last.Status, published.Status) || published.Spec.Plan.Artifact.ExecutionID != first.Execution.ID {
		t.Fatal("winner recovery did not preserve both execution identities", err)
	}
	commit, err := w.Repository.CommitObject(plumbing.NewHash(published.Spec.Plan.Artifact.Commit))
	if err != nil {
		t.Fatal(err)
	}
	file, err := commit.File("planning-round.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := file.Contents()
	if err != nil {
		t.Fatal(err)
	}
	var record plannerSelection
	if err = json.Unmarshal([]byte(raw), &record); err != nil || record.ID != first.Input.Round.ID || record.WinnerExecutionID != first.Execution.ID || len(record.Settlements) != len(completed) {
		t.Fatal("incomplete winner evidence", err)
	}
	for i, slot := range completed {
		if record.Settlements[i] != slot.Settlement || slot.Settlement.ExecutionID != slot.Execution.ID {
			t.Fatal("lost slot settlement", i)
		}
	}
}

func assertPlannerDispatches(t *testing.T, w PlannerIntentWriter, last *tidev1.Stage, completed []PlannerRoundReceipt) {
	t.Helper()
	ctx := context.Background()
	project := last.Spec.ProjectRef
	rows, err := ReadSettledDispatches(ctx, w.Repository, last.Namespace, project, len(completed))
	if err != nil || len(rows) != 4 {
		t.Fatalf("expected four archived planning Jobs, got %d, error %v", len(rows), err)
	}
	for _, row := range rows {
		if row.Attempt < 1 || row.Attempt > 4 {
			t.Fatal("invalid planning attempt", row.Attempt)
		}
		receipt := completed[row.Attempt-1]
		slot := receipt.Input.Round.Slot
		if row.ID != receipt.Execution.ID || row.JobUID != receipt.Execution.JobUID || row.CostCents != 37 ||
			row.Role != slot.Role || row.Candidate != slot.Candidate || row.Seat != slot.Seat || row.Owner != receipt.Input.Stage {
			t.Fatal("lost archived planner or verifier identity", row)
		}
	}
	if partial, err := ReadSettledDispatches(ctx, w.Repository, last.Namespace, project, 3); err == nil || partial != nil {
		t.Fatal("accepted truncated history")
	}
	project.UID = "another-project"
	if partial, err := ReadSettledDispatches(ctx, w.Repository, last.Namespace, project, 4); err == nil || partial != nil {
		t.Fatal("accepted foreign history")
	}
}

func TestPlannerRoundTournamentMergeBoundToPanel(t *testing.T) {
	t.Parallel()
	panel := &dispatch.VerifyPanel{K: 2, Seats: []dispatch.VerifyPanelSeat{{Lens: "scope"}, {Lens: "risk"}}, Reduce: dispatch.VerifyPanelReduce{Strategy: dispatch.ReducePanelStrategyDominance, MinSuccess: 2}}
	step := &PlannerRoundStep{
		Config: dispatch.StagePlanningRound{Strategy: "tournament", Candidates: 2, Panel: panel},
		Slot:   dispatch.StagePlanningSlot{Role: dispatch.StagePlanningReducer},
		Prior:  []string{"first", "second", "a", "b", "c", "d"},
	}
	history := make([]PlannerRoundReceipt, len(step.Prior))
	for i, id := range step.Prior {
		history[i].Output = &dispatch.EnvelopeOut{AttemptID: id}
		if i < 2 {
			history[i].Execution.Output = &tidev1.StageArtifactRef{ExecutionID: id}
			history[i].Output.StageProposal = json.RawMessage(id)
		} else {
			history[i].Output.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}
		}
	}
	history[3].Output.Verdict.Findings = []dispatch.Finding{{Severity: "note"}}
	material, err := step.mergeFor(history)
	if err != nil || len(material) != 2 || material[0].Output.ExecutionID != "second" {
		t.Fatal("expected the lower-scored candidate first", material, err)
	}
	step.Merge = material
	if err := step.checkMerge(history); err != nil {
		t.Fatal(err)
	}
	for _, altered := range [][]PlannerReview{
		{material[1], material[0]}, {material[0]}, {material[0], material[0]},
		{{Output: material[0].Output, Proposal: "substitution"}, material[1]},
	} {
		step.Merge = altered
		if err := step.checkMerge(history); err == nil {
			t.Fatal("accepted altered merge material", altered)
		}
	}
	step.Merge = material
	history[3].Output.Verdict.Verdict = dispatch.VerdictBlocked
	if err := step.checkMerge(history); err == nil {
		t.Fatal("blocked candidate survived a panel veto")
	}
	history[5].Output.Verdict.Verdict = dispatch.VerdictRepairable
	if merge, err := step.mergeFor(history); !errors.Is(err, ErrNoApprovedProposal) || merge != nil {
		t.Fatal("a merge without a winner must remain held", merge, err)
	}
}
