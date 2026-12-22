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
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The accepted children are retained runtime evidence. Own verifier output,
// charge, API and Lease callback remain explicitly synthetic component evidence.
func stageAcceptanceFixture(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Stage, StageAcceptanceWriter) {
	return stageAcceptanceOutputFixture(t, outcomeOutputFixture, nil)
}

func stageAcceptanceOutputFixture(t *testing.T, fixture outcomeOutputFactory, change func(*dispatch.EnvelopeOut)) (client.Client, *gogit.Repository, *tidev1.Stage, StageAcceptanceWriter) {
	t.Helper()
	ctx := context.Background()
	api, _, _, _ := outcomeSubjectObjects(t)
	repo, scope, _, out, outputWriter := fixture(t)
	e := scope.Status.VerificationExecution.DeepCopy()
	scope.Status.VerificationExecution.State = plannerRequested
	scope.Status.VerificationExecution.JobUID = ""
	scope.Status.VerificationExecution.Reservation = nil
	scope.Status.VerificationExecution.DispatchStartedAt = nil
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	event, err := NewVerificationLoopEvent(scope)
	if err != nil {
		t.Fatal(err)
	}
	_, err = (VerificationLoopWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error { return nil }}).Append(ctx, scope, event)
	if err != nil {
		t.Fatal(err)
	}
	scope.Status.VerificationExecution = e
	out.CompletedAt = time.Unix(1050, 0) // Within the original finite two-minute loop.
	if change != nil {
		change(&out)
	}
	ref, err := outputWriter.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.Output, e.State, e.FinishedAt = ref, plannerCompleted, &metav1.Time{Time: out.CompletedAt}
	e.Settled, e.SettledCostCents = true, new(out.Usage.EstimatedCostCents)
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	_, err = (OutcomeSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	return api, repo, scope, StageAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage, *StageAcceptance) error { return nil }}
}

func TestStageAcceptanceHonorsOriginalLoopAndVerdict(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, fault := range []string{"deadline", "subsecond deadline", "budget", "unknown cost", "repairable", "blocked", "exact boundaries"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			_, repo, scope, writer := stageAcceptanceOutputFixture(t, fixture, func(out *dispatch.EnvelopeOut) {
				switch fault {
				case "deadline":
					out.CompletedAt = time.Unix(1121, 0)
				case "subsecond deadline":
					out.CompletedAt = time.Unix(1120, 1)
				case "budget":
					out.Usage.EstimatedCostCents = 21
				case "unknown cost":
					out.Usage.CostUnknown = true
				case "exact boundaries":
					out.CompletedAt, out.Usage.EstimatedCostCents = time.Unix(1120, 0), 20
				case "repairable", "blocked":
					verdict := dispatch.VerdictRepairable
					if fault == "blocked" {
						verdict = dispatch.VerdictBlocked
					}
					out.Verdict.Verdict, out.StageOutcomeCheck.Criteria[0].Verdict = verdict, verdict
				}
			})
			ref, err := writer.Persist(context.Background(), scope)
			if fault == "exact boundaries" {
				if err != nil || ref == nil {
					t.Fatal("equality at original loop boundaries rejected", err)
				}
				return
			}
			if err == nil || ref != nil {
				t.Fatal("original loop or verdict obligation was waived", fault)
			}
			if _, err := repo.Reference(stageAcceptanceReference(string(scope.UID), scope.Status.VerificationExecution.ID), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
				t.Fatal("failed outcome supplied native acceptance", err)
			}
		})
	}
}

func TestStageAcceptanceRetainsExactIndependentEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, writer := stageAcceptanceFixture(t)
	before := scope.DeepCopy()
	ref, err := writer.Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	writer.AuthorName = "Changed configuration"
	again, err := writer.Persist(ctx, scope)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("retry changed immutable Stage acceptance", err)
	}
	accepted, record, err := VerifyAcceptedStage(ctx, api, repo, scope)
	if err != nil || !reflect.DeepEqual(ref, accepted) || !reflect.DeepEqual(&record.Execution, scope.Status.VerificationExecution) {
		t.Fatal("current acceptance lost exact own evidence", err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil || !reflect.DeepEqual(before, scope) || meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
		t.Fatal("retention changed API state or conferred condition authority", err)
	}
	scope.Spec.Plan.Revision++
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyAcceptedStage(ctx, api, repo, scope); err == nil {
		t.Fatal("old revision supplied current acceptance")
	}
	if _, _, err := ReadStageAcceptance(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, record.Stage, record.Execution.ID); err != nil {
		t.Fatal("rescope erased historical acceptance", err)
	}
}

func TestStageAcceptanceLostPublicationResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, repo, scope, writer := stageAcceptanceFixture(t)
	lost := errors.New("lost acceptance publication response")
	calls := 0
	writer.Check = func(_ context.Context, current *tidev1.Stage, record *StageAcceptance) error {
		calls++
		*record.Execution.SettledCostCents = 999
		current.Spec.Goal = "callback mutation must remain detached"
		if calls == 3 {
			return lost
		}
		return nil
	}
	if _, err := writer.Persist(ctx, scope); !errors.Is(err, lost) {
		t.Fatal("did not exercise lost committed response", err)
	}
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	ref, record, err := ReadStageAcceptance(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, scope.Status.VerificationExecution.ID)
	if err != nil || *record.Execution.SettledCostCents != 10 {
		t.Fatal("callback changed retained evidence", err)
	}
	again, err := writer.Persist(ctx, scope)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("lost response recovery changed acceptance", err)
	}
}

func TestStageAcceptanceFencesNativeInputAfterCallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, repo, scope, writer := stageAcceptanceFixture(t)
	input := scope.Status.VerificationExecution.Input
	name := outcomeCheckInputReference(string(scope.UID), input.SHA256)
	calls := 0
	writer.Check = func(context.Context, *tidev1.Stage, *StageAcceptance) error {
		calls++
		return repo.Storer.RemoveReference(name)
	}
	if ref, err := writer.Persist(ctx, scope); err == nil || ref != nil || calls != 1 {
		t.Fatal("callback removed native input but stale acceptance escaped", err, calls)
	}
	if _, err := repo.Reference(stageAcceptanceReference(string(scope.UID), scope.Status.VerificationExecution.ID), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
		t.Fatal("changed native evidence retained an acceptance reference", err)
	}
}

func TestStageAcceptanceHoldsChangedAuthority(t *testing.T) {
	t.Parallel()
	seed, original, parent, base := stageAcceptanceFixture(t)
	fixture := prepareOutcomeCopies(t, seed, original, parent)
	t.Run("unchanged authority", func(t *testing.T) {
		t.Parallel()
		api, repo, scope := fixture(t)
		writer := base
		writer.Reader, writer.Repository = api, repo
		if ref, err := writer.Persist(context.Background(), scope); err != nil || ref == nil {
			t.Fatal("copied fixture lost original authority", err)
		}
		name := stageAcceptanceReference(string(parent.UID), parent.Status.VerificationExecution.ID)
		if _, err := original.Reference(name, false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
			t.Fatal("copy published into the seed repository", err)
		}
	})
	for _, fault := range []string{"nil callback", "lost lease", "stale version", "changed policy", "missing settlement", "missing loop", "missing child", "branch rollback", "Stage hold", "unsettled", "failed"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, scope := fixture(t)
			writer := base
			writer.Reader, writer.Repository = api, repo
			owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
			e := scope.Status.VerificationExecution
			switch fault {
			case "nil callback":
				writer.Check = nil
			case "lost lease":
				writer.Check = func(context.Context, *tidev1.Stage, *StageAcceptance) error { return errors.New("lost Lease") }
			case "stale version":
				changed := scope.DeepCopy()
				changed.Spec.Title += " display change"
				if err := api.Update(ctx, changed); err != nil {
					t.Fatal(err)
				}
			case "changed policy":
				scope.Spec.Policy = &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{Commands: new([]string{"false"})}}
				if err := api.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "missing settlement":
				if err := repo.Storer.RemoveReference(outcomeSettlementReference(owner.UID, e.ID)); err != nil {
					t.Fatal(err)
				}
			case "missing loop":
				if err := repo.Storer.RemoveReference(verificationLoopReference(owner.UID, e.ID, 1)); err != nil {
					t.Fatal(err)
				}
			case "missing child":
				input, err := ReadOutcomeExecutionInput(ctx, repo, scope)
				if err != nil {
					t.Fatal(err)
				}
				child := input.Subject.Children[0]
				if err := repo.Storer.RemoveReference(taskAcceptanceReference(child.Binding.Scope.UID, child.Acceptance.ExecutionID)); err != nil {
					t.Fatal(err)
				}
			case "branch rollback":
				input, err := ReadOutcomeExecutionInput(ctx, repo, scope)
				if err != nil {
					t.Fatal(err)
				}
				var project tidev1.Project
				if err := api.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(input.Subject.Branch), plumbing.NewHash(project.Status.Git.BaseSHA))); err != nil {
					t.Fatal(err)
				}
			case "Stage hold":
				meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: tidev1.ConditionRescopeHold, Status: metav1.ConditionTrue, Reason: "Fixture"})
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "unsettled":
				e.Settled, e.SettledCostCents = false, nil
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "failed":
				e.State = plannerFailed
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if ref, err := writer.Persist(ctx, scope); err == nil || ref != nil {
				t.Fatal("changed authority supplied accepted Stage", fault, err)
			}
			if _, err := repo.Reference(stageAcceptanceReference(owner.UID, e.ID), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
				t.Fatal("held publication retained an acceptance reference", err)
			}
		})
	}
}

func TestStageAcceptanceStrictDecode(t *testing.T) {
	t.Parallel()
	_, _, scope, writer := stageAcceptanceFixture(t)
	record, err := writer.record(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := canonicalJSON(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{append([]byte(`{"version":1,`), raw[1:]...), append([]byte(`{"unknown":true,`), raw[1:]...), append(append([]byte{}, raw...), []byte(" {}")...), {0xff}, []byte(strings.Repeat(" ", plannerInputMaxBytes+1))} {
		if _, err := decodeStageAcceptance(bad); err == nil {
			t.Fatal("ambiguous acceptance encoding accepted")
		}
	}
}
