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
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Prepare the common accounting state and immutable check intent once.
// Every fault still runs against a private API inventory and Git repository.
func prepareTaskCheckRetention(t *testing.T, source client.Client, originalRepo *gogit.Repository, original *tidev1.Task, base string) func(*testing.T) (client.Client, *gogit.Repository, *tidev1.Task, *TaskCheckInput) {
	t.Helper()
	ctx := context.Background()
	input, err := ReadTaskExecutionInput(ctx, originalRepo, original)
	if err != nil {
		t.Fatal(err)
	}
	api, repo := isolateTaskAcceptanceFixture(t, source, originalRepo, input)
	task := original.DeepCopy()
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	task.Status.LoopStatus.CostCents = 37
	task.Finalizers = []string{"fixture/accounting"}
	if err := api.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	task.Status.LoopStatus.CostCents = 37
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	checkInput, err := NewTaskCheckInput(ctx, repo, task, base, input.Provider, input.Image, input.Caps)
	if err != nil {
		t.Fatal(err)
	}
	task, err = (TaskCheckIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskCheckInput) error { return nil }}).Ensure(ctx, task, checkInput, 1, metav1.NewTime(time.Unix(2500, 0)))
	if err != nil {
		t.Fatal(err)
	}

	return func(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Task, *TaskCheckInput) {
		t.Helper()
		isolated, git := isolateTaskAcceptanceFixture(t, api, repo, input)
		var current tidev1.Task
		if err := isolated.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
			t.Fatal(err)
		}
		retained, err := ReadTaskCheckExecutionInput(ctx, git, &current)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(retained, checkInput) || !reflect.DeepEqual(current.Status.StageCheckExecution, task.Status.StageCheckExecution) {
			t.Fatal("copied check intent differs from original")
		}
		return isolated, git, &current, retained
	}
}

func assertTaskCheckRetention(t *testing.T, source client.Client, originalRepo *gogit.Repository, original *tidev1.Task, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) {
	t.Helper()
	fixture := prepareTaskCheckRetention(t, source, originalRepo, original, integration.BaseCommit)
	for _, scenario := range []string{"approved", "disputed", "repairable", "guessed value", "tool failure", "Unknown", "lost output response", "lost archive response", "conflicting charge", "missing charge", "stale owner", "missing authority", "changed owner", "deleting owner", "missing executor archive", "missing output", "symbolic archive", "inventory changed", "union bound", "unarchived acknowledged", "deleted owner", "replacement", "intent replacement", "lost replacement response", "executor replacement", "lost publication response", "fractional completion", "unstarted failure"} {
		t.Run("check retention/"+scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, task, checkInput := fixture(t)
			input := checkInput.Subject
			e := task.Status.StageCheckExecution
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(2600, 0))}
			e.DispatchStartedAt = &metav1.Time{Time: time.Unix(2700, 0)}
			e.JobUID, e.State = "independent-check-fixture", plannerRunning
			if scenario == "unstarted failure" {
				e.JobUID = ""
				e.State = plannerRequested
				e.DispatchStartedAt = nil
			}
			if err := api.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			envelope, err := checkInput.Envelope(e)
			if err != nil {
				t.Fatal(err)
			}
			out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: e.ID, CompletedAt: time.Unix(2800, 0), TerminalReason: dispatch.TerminalReasonCompleted,
				Usage: dispatch.Usage{EstimatedCostCents: 13}, Git: &dispatch.GitOutput{HeadSHA: integration.IntegratedCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved},
				StageTaskCheck: &dispatch.StageTaskCheckResult{StageTaskCheckContext: *envelope.StageTaskCheck, JobUID: e.JobUID, CheckedCommit: integration.IntegratedCommit, Commands: []dispatch.StageTaskCommandResult{{Command: verification.Commands[0].Command}}, Artifacts: []dispatch.StageTaskArtifactCheck{{Path: verification.Artifacts[0].Path, SHA256: verification.Artifacts[0].SHA256}}}}
			if scenario == "fractional completion" {
				out.CompletedAt = time.Unix(2800, 952789000)
			}
			if scenario == "disputed" {
				out.Verdict.Verdict = dispatch.VerdictBlocked
			}
			if scenario == "repairable" {
				out.Verdict.Verdict = dispatch.VerdictRepairable
				out.StageTaskCheck.Commands[0].ExitCode = 7
				out.StageTaskCheck.Commands[0].OutputTail = "result.txt: extra empty lines at EOF"
				out.Verdict.Findings = []dispatch.Finding{{Severity: "advisory", Evidence: "Another look at the text did not confirm this."}}
			}
			if scenario == "guessed value" {
				// The executor cannot know what somebody outside expects, so no attempt follows.
				out.Verdict.Verdict = dispatch.VerdictRepairable
				out.Verdict.Findings = []dispatch.Finding{{Severity: "blocker", Dimension: "requirement", Evidence: "sub adds"}, {Severity: "blocker", Dimension: "unstated-value", Evidence: "The register decides this."}}
			}
			if scenario == "tool failure" {
				out.ExitCode = 1
				out.TerminalReason = dispatch.TerminalReasonToolFailure
				out.StageTaskCheck = nil
				out.Verdict = nil
				out.Git = nil
			}
			bindFixtureInvocations(out.StageTaskCheck)
			if scenario == "approved" {
				assertTaskCheckOutputHolds(t, repo, task, out)
				assertRuntimeTaskCheckOutput(t, repo, task, out)
			}
			lost := errors.New("lost retained independent response")
			calls := 0
			if scenario != "Unknown" && scenario != "unstarted failure" {
				writer := TaskCheckOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error {
					calls++
					if scenario == "lost output response" && calls == 3 {
						return lost
					}
					return nil
				}}
				ref, err := writer.Persist(ctx, out)
				if scenario == "lost output response" {
					if !errors.Is(err, lost) || ref != nil {
						t.Fatal("lost committed output result not surfaced", err)
					}
					ref, _, err = RecoverTaskCheckOutput(ctx, repo, task)
				}
				if err != nil {
					t.Fatal(err)
				}
				actual, err := ReadTaskCheckOutput(ctx, repo, task, *ref)
				if err != nil || !plannerOutputEqual(t, actual, out) {
					t.Fatal("retained check output changed", err)
				}
				e.Output = ref
				status := &taskExecutionStatusFault{SubResourceWriter: api.Status()}
				if scenario == "lost publication response" {
					status.lost = lost
				}
				publisher := TaskCheckOutputPublisher{Reader: api, Status: status, Repository: repo, Check: func(context.Context, *tidev1.Task, dispatch.EnvelopeOut) error { return nil }}
				published, actual, err := publisher.Ensure(ctx, task)
				if scenario == "lost publication response" {
					if !errors.Is(err, lost) {
						t.Fatal("lost terminal check status response not surfaced", err)
					}
					status.lost = nil
					published, actual, err = publisher.Ensure(ctx, task)
					if status.writes != 1 {
						t.Fatal("publication recovery rewrote terminal check", status.writes)
					}
				}
				if err != nil {
					t.Fatal("check publication failed", err)
				}
				if !plannerOutputEqual(t, actual, out) || !reflect.DeepEqual(published.Status.StageExecution, task.Status.StageExecution) || published.Status.LoopStatus.CostCents != 37 {
					t.Fatal("check publication changed executor or ledger", err, published.Status.LoopStatus.CostCents, reflect.DeepEqual(published.Status.StageExecution, task.Status.StageExecution), plannerOutputEqual(t, actual, out))
				}
				task = published
				e = task.Status.StageCheckExecution
			}
			e.State, e.FinishedAt = plannerCompleted, &metav1.Time{Time: out.CompletedAt}
			if scenario == "Unknown" {
				e.State = plannerUnknown
			}
			if scenario == "tool failure" || scenario == "unstarted failure" {
				e.State = plannerFailed
			}
			e.Settled, e.SettledCostCents = true, new(int64(13))
			if scenario == "Unknown" {
				e.SettledCostCents = new(int64(100))
			}
			if scenario == "unstarted failure" {
				e.SettledCostCents = new(int64(0))
			}
			normalizeTaskCheckExecutionTimes(e)
			task.Status.LoopStatus.CostCents = 37 + *e.SettledCostCents
			task.Status.StageCheckExecution = e
			if err := api.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if scenario == "missing charge" {
				e.SettledCostCents = nil
				task.Status.StageCheckExecution = e
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "deleting owner" {
				if err := api.Delete(ctx, task); err != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
					t.Fatal(err)
				}
			}
			calls = 0
			writer := TaskCheckSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(_ context.Context, copy *tidev1.Task) error {
				calls++
				copy.Status.StageCheckExecution.SettledCostCents = new(int64(999))
				if scenario == "lost archive response" && calls == 3 {
					return lost
				}
				if scenario == "changed owner" && calls == 1 {
					var fresh tidev1.Task
					if err := api.Get(ctx, client.ObjectKeyFromObject(task), &fresh); err != nil {
						return err
					}
					fresh.Annotations = map[string]string{"changed": "yes"}
					return api.Update(ctx, &fresh)
				}
				return nil
			}}
			if scenario == "stale owner" {
				task.ResourceVersion = "stale"
			}
			if scenario == "missing authority" {
				writer.Check = nil
			}
			if scenario == "missing executor archive" {
				if err := repo.Storer.RemoveReference(taskSettlementReference(string(task.UID), task.Status.StageExecution.ID)); err != nil {
					t.Fatal(err)
				}
			}
			ref, err := writer.Persist(ctx, task)
			if scenario == "missing charge" || scenario == "stale owner" || scenario == "missing authority" || scenario == "changed owner" || scenario == "missing executor archive" {
				if err == nil || ref != nil {
					t.Fatal("invalid check settlement persisted", err)
				}
				return
			}
			if scenario == "lost archive response" {
				if !errors.Is(err, lost) || ref != nil {
					t.Fatal("lost archive result not surfaced", err)
				}
				ref, err = writer.Persist(ctx, task)
			}
			if err != nil {
				t.Fatal(err)
			}
			owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
			saved, record, err := ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, e.ID)
			if err != nil || !reflect.DeepEqual(saved, ref) || !reflect.DeepEqual(record.Ancestry, input.Ancestry) || !apiequality.Semantic.DeepEqual(&record.Execution, e) {
				if err != nil {
					t.Fatal(err)
				}
				t.Fatalf("check archive exact evidence: ref=%t ancestry=%t execution=%t\nactual=%#v\nexpected=%#v", reflect.DeepEqual(saved, ref), reflect.DeepEqual(record.Ancestry, input.Ancestry), reflect.DeepEqual(record.Execution, *e), record.Execution, *e)
			}
			if scenario == "disputed" {
				for _, name := range []plumbing.ReferenceName{taskCheckpointRef(e.ID), reviewRef(e.Output.SHA256)} {
					if err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(integration.IntegratedCommit))); err != nil {
						t.Fatal(err)
					}
				}
				err := checkInput.RebuildReview(ctx, repo, task, e.ID)
				if err == nil || !strings.Contains(err.Error(), "Task-owned protected checks") {
					t.Fatal("expected protected evidence hold after authenticating original verdict", err)
				}
				return
			}
			if scenario == "approved" || scenario == "repairable" || scenario == "guessed value" || scenario == "tool failure" || scenario == "Unknown" {
				assertCheckedTaskRepair(t, api, repo, task, input, scenario)
			}
			writer.AuthorName = "Changed configuration"
			again, err := writer.Persist(ctx, task)
			if err != nil || !reflect.DeepEqual(again, ref) {
				t.Fatal("archive retry changed retained receipt", err)
			}
			if scenario == "conflicting charge" {
				task.Status.StageCheckExecution.SettledCostCents = new(int64(14))
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
				if _, err := writer.Persist(ctx, task); err == nil {
					t.Fatal("exact check charge overwritten")
				}
				return
			}
			if scenario == "missing output" {
				scope, err := taskCheckOutputScope(task)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.RemoveReference(retainedOutputReference(scope)); err != nil {
					t.Fatal(err)
				}
				if _, _, err := ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, e.ID); err == nil || errors.Is(err, ErrTaskCheckSettlementMissing) {
					t.Fatal("lost output accepted as absence", err)
				}
				return
			}
			if scenario == "symbolic archive" {
				if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(taskCheckSettlementReference(owner.UID, e.ID), plumbing.NewBranchReferenceName(input.Branch))); err != nil {
					t.Fatal(err)
				}
				if _, _, err := ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, e.ID); err == nil || errors.Is(err, ErrTaskCheckSettlementMissing) {
					t.Fatal("symbolic check archive accepted", err)
				}
				return
			}
			if scenario == "unarchived acknowledged" {
				if err := repo.Storer.RemoveReference(taskCheckSettlementReference(owner.UID, e.ID)); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "deleted owner" {
				task.Finalizers = nil
				if err := api.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
				if err := api.Delete(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "replacement" || scenario == "intent replacement" || scenario == "lost replacement response" || scenario == "executor replacement" {
				assertTaskCheckArchivedReplacement(t, api, repo, task, checkInput, scenario)
				if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
					t.Fatal(err)
				}
			}
			var project tidev1.Project
			if err := api.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.ProjectRef.Name}, &project); err != nil {
				t.Fatal(err)
			}
			limit := 10
			if scenario == "union bound" {
				limit = 1
			}
			view, err := ReadTaskAcknowledgedCosts(ctx, acknowledgedCostReader{api}, repo, &project, limit)
			if scenario == "union bound" {
				if err == nil || view != nil {
					t.Fatal("combined receipt bound ignored")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := view.VerifyCoverage(); err != nil {
				t.Fatal("all-role acknowledged coverage held valid paid work", err)
			}
			for _, ancestor := range input.Ancestry {
				if cost, err := view.ExecutorCost(ancestor.Stage); err != nil || cost != 37 {
					t.Fatal("check charge inflated executor envelope", cost, err)
				}
				if cost, err := view.CheckCost(ancestor.Stage); err != nil || cost != *e.SettledCostCents {
					t.Fatal("independent cost lost original ancestry", cost, err)
				}
			}
			retainTaskCheckComponentEvidence(t, scenario, task, checkInput, ref, record)
			if scenario == "inventory changed" {
				if err := repo.Storer.RemoveReference(taskCheckSettlementReference(owner.UID, e.ID)); err != nil {
					t.Fatal(err)
				}
				if err := view.Check(ctx, acknowledgedCostReader{api}, repo); err == nil {
					t.Fatal("changed check history failed to fence admission")
				}
			}
			if scenario == "deleted owner" {
				worktree, err := repo.Worktree()
				if err != nil {
					t.Fatal(err)
				}
				reopened, err := gogit.PlainOpen(worktree.Filesystem.Root())
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := ReadTaskCheckSettlement(ctx, reopened, task.Namespace, *task.Spec.ProjectRef, owner, e.ID); err != nil {
					t.Fatal("check archive did not survive owner deletion/reopen", err)
				}
			}
		})
	}
}

func assertTaskCheckArchivedReplacement(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskCheckInput, scenario string) {
	t.Helper()
	ctx := context.Background()
	if scenario == "executor replacement" {
		next, err := NewTaskExecution(task, task.Status.StageExecution.Input, 2, metav1.NewTime(time.Unix(2900, 0)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = (TaskExecutionStore{Reader: api, Status: api.Status(), Repository: repo, Check: func(context.Context, *tidev1.Task, *tidev1.StageTaskExecution) error { return nil }}).Write(ctx, task, next)
		if err != nil {
			t.Fatal("retained independent check stranded executor repair", err)
		}
		return
	}
	if scenario == "intent replacement" || scenario == "lost replacement response" {
		status := &taskExecutionStatusFault{SubResourceWriter: api.Status()}
		lost := errors.New("lost committed replacement check intent")
		if scenario == "lost replacement response" {
			status.lost = lost
		}
		writer := TaskCheckIntentWriter{Reader: api, Status: status, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskCheckInput) error { return nil }}
		_, err := writer.Ensure(ctx, task, input, 2, metav1.NewTime(time.Unix(2900, 0)))
		if scenario == "lost replacement response" {
			if !errors.Is(err, lost) {
				t.Fatal("lost replacement not exposed", err)
			}
			status.lost = nil
			_, err = writer.Ensure(ctx, task, input, 2, metav1.NewTime(time.Unix(3500, 0)))
			if status.writes != 1 {
				t.Fatal("replacement retry rewrote intent")
			}
		}
		if err != nil {
			t.Fatal("retained check did not admit next intent", err)
		}
		return
	}
	next, err := NewTaskCheckExecution(task, task.Status.StageCheckExecution.Input, 2, metav1.NewTime(time.Unix(2900, 0)))
	if err != nil {
		t.Fatal(err)
	}
	store := TaskCheckExecutionStore{Reader: api, Status: api.Status(), Repository: repo, Check: func(context.Context, *tidev1.Task, *tidev1.StageTaskCheckExecution) error { return nil }}
	if _, err := store.Write(ctx, task, next); err != nil {
		t.Fatal("retained paid check could not advance repair attempt", err)
	}
}

func bindFixtureInvocations(r *dispatch.StageTaskCheckResult) {
	if r == nil || r.CommandDigests == nil {
		return
	}
	for i := range r.Commands {
		r.Commands[i].BindInvocation(r.ID, r.CheckedCommit, i+1, dispatch.CommandDigest("fixture output"))
	}
	if r.IntegrationGateResult != nil {
		r.IntegrationGateResult.BindInvocation(r.ID, r.CheckedCommit, len(r.Commands)+1, dispatch.CommandDigest("fixture gate"))
	}
}
