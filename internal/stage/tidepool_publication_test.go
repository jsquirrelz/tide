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
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type checkedCandidate struct {
	task         *tidev1.Task
	integration  TaskIntegrationEvidence
	verification TaskVerificationEvidence
}

func assertTidepoolPublication(t *testing.T, api client.Client, repo *gogit.Repository, tasks []*tidev1.Task, input *TaskInput) {
	t.Helper()
	ctx := context.Background()
	api, repo = isolateTaskAcceptanceFixture(t, api, repo, input)
	branch := plumbing.NewBranchReferenceName(input.Branch)
	if err := repo.Storer.SetReference(plumbing.NewHashReference(branch, plumbing.NewHash(input.BaseCommit))); err != nil {
		t.Fatal(err)
	}
	candidates := make([]checkedCandidate, 0, 2)
	for _, task := range tasks[:2] {
		provider := input.Provider
		provider.Model = task.Spec.DispatchOverride.Model
		original, err := NewTaskInput(ctx, api, repo, task, provider, input.Image, input.Caps)
		if err != nil {
			t.Fatal(err)
		}
		candidate := checkTidepoolFixture(t, api, repo, task, original)
		candidates = append(candidates, candidate)
		if len(candidates) == 1 {
			if _, err := TaskTidepoolDecision(ctx, api, repo, candidate.task); !errors.Is(err, ErrTaskAcceptancePending) {
				t.Fatal("early promotion", err)
			}
		}
	}
	winner, loser := candidates[0], candidates[1]
	if loser.task.Name < winner.task.Name {
		winner, loser = loser, winner
	}
	decision, err := TaskTidepoolDecision(ctx, api, repo, winner.task)
	if err != nil || decision.Winner.UID != string(winner.task.UID) {
		t.Fatal("quorum decision", err)
	}
	p := TaskAcceptancePublisher{Writer: TaskAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskAcceptance) error { return nil }}}
	publish := func(c checkedCandidate) error {
		_, err := p.Ensure(ctx, c.task, c.integration, c.verification)
		return err
	}
	if err := publish(winner); err == nil {
		t.Fatal("winner published without group proof")
	}
	p.Writer.Tidepool = decision
	if err := publish(loser); err == nil {
		t.Fatal("loser published")
	}
	head, err := repo.Reference(branch, false)
	if err != nil || head.Hash().String() != input.BaseCommit {
		t.Fatal("premature branch promotion", err)
	}
	if err := publish(winner); err != nil {
		t.Fatal("winner publication", err)
	}
	if err := publish(winner); err != nil {
		t.Fatal("replayed winner", err)
	}
	head, err = repo.Reference(branch, false)
	if err != nil || head.Hash().String() != winner.integration.IntegratedCommit || head.Hash().String() == loser.integration.IntegratedCommit {
		t.Fatal("wrong branch promotion", err)
	}
	_, record, err := VerifyAcceptedTask(ctx, api, repo, winner.task)
	if err != nil || !reflect.DeepEqual(record.Tidepool, decision) {
		t.Fatal("retained winner", err)
	}
	if _, _, err := VerifyAcceptedTask(ctx, api, repo, loser.task); !errors.Is(err, ErrTaskAcceptanceMissing) {
		t.Fatal("losing Task received acceptance", err)
	}
	dependent, err := NewTaskInput(ctx, api, repo, tasks[3], input.Provider, input.Image, input.Caps)
	if err != nil {
		t.Fatal("reducer failed to release dependent", err)
	}
	if dependent.BaseCommit != winner.integration.IntegratedCommit || len(dependent.Prerequisites) != 1 || dependent.Prerequisites[0].Acceptance.SourceUID != decision.Winner.UID || dependent.Prerequisites[0].Prerequisite.Target != decision.Reducer {
		t.Fatal("dependent did not bind reducer and actual winner")
	}
	if err := verifyVerificationLoopTaskProposal(ctx, repo, dependent); err != nil {
		t.Fatal("replayed prerequisite", err)
	}
	p.Writer.Tidepool = nil
	joined := checkTidepoolFixture(t, api, repo, tasks[3], dependent)
	if err := publish(joined); err != nil {
		t.Fatal("join publication", err)
	}
	var parent tidev1.Stage
	if err := api.Get(ctx, client.ObjectKey{Namespace: input.Namespace, Name: input.Spec.StageRef.Name}, &parent); err != nil {
		t.Fatal(err)
	}
	outcome, err := ReadOutcomeSubject(ctx, api, repo, &parent)
	if err != nil {
		t.Fatal("parent outcome", err)
	}
	if len(outcome.Children) != 2 || outcome.BaseCommit != joined.integration.IntegratedCommit {
		t.Fatal("parent must consume winner and join")
	}
	if err := validateRetainedOutcomeSubject(ctx, repo, outcome); err != nil {
		t.Fatal("parent replay", err)
	}
	if dir := os.Getenv("TIDE_EXPORT_TIDEPOOL_OUTCOME"); dir != "" {
		tree, err := repo.Worktree()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := canonicalJSON(outcome)
		if err != nil {
			t.Fatal(err)
		}
		writeSyntheticNestedArchive(t, filepath.Join(tree.Filesystem.Root(), ".git"), filepath.Join(dir, "repo.tar.gz"))
		if err := os.WriteFile(filepath.Join(dir, "subject.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	seenWinner := false
	for _, child := range outcome.Children {
		if child.Binding.Scope != decision.Winner {
			continue
		}
		seenWinner = true
		reused, err := outcomeChildReusesJob(ctx, repo, outcome, child, loser.verification.JobUID)
		if err != nil || !reused {
			t.Fatal("outcome checker reused losing verifier", err)
		}
	}
	if !seenWinner {
		t.Fatal("parent outcome omitted the winner")
	}
	record.Tidepool.Votes[0].Settlement.SHA256 = record.Tidepool.Votes[1].Settlement.SHA256
	original, err := ReadTaskExecutionInput(ctx, repo, winner.task)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyRetainedTidepool(ctx, repo, original, record); err == nil {
		t.Fatal("changed ballot accepted")
	}
}

func checkTidepoolFixture(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskInput) checkedCandidate {
	t.Helper()
	ctx := context.Background()
	task, integration, verification := settleCandidateFixture(t, api, repo, task, input, "exec-"+string(task.UID))
	check, err := NewTaskCheckInput(ctx, repo, task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	if err != nil {
		t.Fatal(err)
	}
	task, err = (TaskCheckIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskCheckInput) error { return nil }}).Ensure(ctx, task, check, 1, metav1.NewTime(time.Unix(2500, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e := task.Status.StageCheckExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(2600, 0))}
	e.DispatchStartedAt = &metav1.Time{Time: time.Unix(2700, 0)}
	e.JobUID, e.State = "check-"+string(task.UID), plannerRunning
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	envelope, err := check.Envelope(e)
	if err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: e.ID, CompletedAt: time.Unix(2800, 0), TerminalReason: dispatch.TerminalReasonCompleted,
		Usage: dispatch.Usage{EstimatedCostCents: 13}, Git: &dispatch.GitOutput{HeadSHA: integration.IntegratedCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved},
		StageTaskCheck: &dispatch.StageTaskCheckResult{StageTaskCheckContext: *envelope.StageTaskCheck, JobUID: e.JobUID, CheckedCommit: integration.IntegratedCommit, Commands: []dispatch.StageTaskCommandResult{{Command: verification.Commands[0].Command}}, Artifacts: []dispatch.StageTaskArtifactCheck{{Path: verification.Artifacts[0].Path, SHA256: verification.Artifacts[0].SHA256}}}}
	bindFixtureInvocations(out.StageTaskCheck)
	e.Output, err = (TaskCheckOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.FinishedAt = plannerCompleted, &metav1.Time{Time: out.CompletedAt}
	e.Settled, e.SettledCostCents = true, new(int64(13))
	task.Status.StageCheckExecution = e
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := (TaskCheckSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task); err != nil {
		t.Fatal(err)
	}
	integration, verification, err = TaskCheckEvidence(ctx, repo, task, *envelope.StageTaskCheck, e.JobUID, out)
	if err != nil {
		t.Fatal(err)
	}
	return checkedCandidate{task, integration, verification}
}
