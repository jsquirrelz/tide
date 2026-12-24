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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/storage"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Only the input/child Git evidence is retained runtime data. The verifier's
// output, API charge acknowledgement and authority callback are unit fixtures.
func outcomeSettlementFixture(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput, OutcomeSettlementWriter) {
	t.Helper()
	return settlementFromOutput(t, outcomeOutputFixture)
}

func settlementFromOutput(t *testing.T, output outcomeOutputFactory) (client.Client, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput, OutcomeSettlementWriter) {
	t.Helper()
	ctx := context.Background()
	repo, scope, input, out, outputWriter := output(t)
	ref, err := outputWriter.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e := scope.Status.VerificationExecution
	e.Output, e.State, e.FinishedAt = ref, plannerCompleted, &metav1.Time{Time: out.CompletedAt}
	e.Settled, e.SettledCostCents = true, new(int64(10))
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Stage{}).WithObjects(scope).Build()
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	w := OutcomeSettlementWriter{Reader: api, Repository: repo, AuthorName: "Outcome archive fixture", AuthorEmail: "archive@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}
	return api, repo, scope, input, w
}

func TestOutcomeSettlementRetainsOriginalChargeAndSurvivesDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, writer := outcomeSettlementFixture(t)
	before := scope.DeepCopy()
	branch, err := repo.Reference(plumbing.NewBranchReferenceName(input.Subject.Branch), false)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := writer.Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	writer.AuthorName = "Changed local configuration"
	again, err := writer.Persist(ctx, scope)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("exact retry changed immutable charge archive", err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil || !reflect.DeepEqual(before, scope) {
		t.Fatal("archive publication changed Stage or planner state", err)
	}
	after, err := repo.Reference(branch.Name(), false)
	if err != nil || after.Hash() != branch.Hash() {
		t.Fatal("archive publication moved integration branch", err)
	}
	scope.Spec.Goal = "rescope after this original verifier charge"
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal("rescope blocked original archive recovery", err)
	}
	scope.Finalizers = nil
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	fs := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
	reopened, err := gogit.PlainOpen(fs.Root())
	if err != nil {
		t.Fatal(err)
	}
	owner := input.Subject.Stage
	saved, record, err := ReadOutcomeSettlement(ctx, reopened, scope.Namespace, scope.Spec.ProjectRef, owner, scope.Status.VerificationExecution.ID)
	if err != nil || !reflect.DeepEqual(saved, ref) || !reflect.DeepEqual(record.Ancestry, input.Subject.Ancestry) || *record.Execution.SettledCostCents != 10 {
		t.Fatal("archive lost original charge or ownership after deletion", err)
	}
}

func TestOutcomeSettlementLostRetentionResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, repo, scope, input, writer := outcomeSettlementFixture(t)
	lost := errors.New("lost outcome archive response")
	calls := 0
	writer.Check = func(_ context.Context, current *tidev1.Stage) error {
		calls++
		*current.Status.VerificationExecution.SettledCostCents = 999
		if calls == 3 {
			return lost
		}
		return nil
	}
	if ref, err := writer.Persist(ctx, scope); ref != nil || !errors.Is(err, lost) {
		t.Fatal("lost committed retention response not exercised", err)
	}
	ref, record, err := ReadOutcomeSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Subject.Stage, scope.Status.VerificationExecution.ID)
	if err != nil || *record.Execution.SettledCostCents != 10 {
		t.Fatal("callback mutated retained source charge", err)
	}
	again, err := writer.Persist(ctx, scope)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("retry did not recover immutable committed archive", err)
	}
}

func TestOutcomeSettlementUnknownAndUnstartedCharges(t *testing.T) {
	t.Parallel()
	for _, started := range []bool{false, true} {
		t.Run(map[bool]string{false: "unstarted zero", true: "started conservative"}[started], func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, _, scope, _, writer := outcomeSettlementFixture(t)
			e := scope.Status.VerificationExecution
			e.State, e.Output = plannerUnknown, nil
			e.FinishedAt = &metav1.Time{Time: time.Unix(2000, 0)}
			if started {
				e.SettledCostCents = new(int64(15))
			} else {
				e.JobUID, e.DispatchStartedAt, e.Reservation = "", nil, nil
				e.SettledCostCents = new(int64(0))
			}
			if err := api.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if _, err := writer.Persist(ctx, scope); err != nil {
				t.Fatal("original acknowledged terminal charge could not archive", err)
			}
		})
	}
}

func TestOutcomeSettlementRejectsUnprovenChargesOrAuthority(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, fault := range []string{"unsettled", "missing cost", "negative cost", "priced mismatch", "unreserved charge", "Unknown undercoverage", "missing input", "missing output", "missing authority", "missing protection", "stale version", "lost Lease", "source changed"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, scope, _, writer := settlementFromOutput(t, fixture)
			e := scope.Status.VerificationExecution
			switch fault {
			case "unsettled":
				e.Settled = false
			case "missing cost":
				e.SettledCostCents = nil
			case "negative cost":
				e.SettledCostCents = new(int64(-1))
			case "priced mismatch":
				e.SettledCostCents = new(int64(11))
			case "unreserved charge":
				e.Reservation = nil
			case "Unknown undercoverage":
				e.State, e.Output, e.SettledCostCents = plannerUnknown, nil, new(int64(5))
			case "missing input":
				if err := repo.Storer.RemoveReference(outcomeCheckInputReference(string(scope.UID), e.Input.SHA256)); err != nil {
					t.Fatal(err)
				}
			case "missing output":
				identity, err := outcomeOutputScope(scope)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.RemoveReference(retainedOutputReference(identity)); err != nil {
					t.Fatal(err)
				}
			case "missing authority":
				writer.Check = nil
			case "missing protection":
				scope.Finalizers = nil
			case "stale version":
				scope.ResourceVersion = "stale"
			case "lost Lease":
				calls := 0
				writer.Check = func(context.Context, *tidev1.Stage) error {
					calls++
					if calls == 2 {
						return errors.New("original Project Lease lost before archive publication")
					}
					return nil
				}
			case "source changed":
				writer.Check = func(_ context.Context, current *tidev1.Stage) error {
					current.Spec.Title += " updated during check"
					return api.Update(ctx, current)
				}
			}
			if fault != "stale version" {
				finalizers := scope.Finalizers
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
				scope.Finalizers = finalizers
				if err := api.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if ref, err := writer.Persist(ctx, scope); err == nil || ref != nil {
				t.Fatal("unproven charge or authority was archived", err)
			}
			if _, err := repo.Reference(outcomeSettlementReference(string(scope.UID), e.ID), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
				t.Fatal("rejected charge retained an archive reference", err)
			}
		})
	}
}

func TestOutcomeSettlementInventoryRetainsOriginalAttribution(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, writer := outcomeSettlementFixture(t)
	empty, err := ReadOutcomeSettlementInventory(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, 4)
	if err != nil || len(empty.Settlements()) != 0 {
		t.Fatal("unarchived charges entered inventory", err)
	}
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal(err)
	}
	first := scope.Status.VerificationExecution.DeepCopy()
	next, err := NewOutcomeExecution(scope, first.Input, first.Revision, 2, metav1.NewTime(time.Unix(3000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	next.State, next.Settled, next.SettledCostCents = plannerUnknown, true, new(int64(15))
	next.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: next.RequestedAt}
	next.DispatchStartedAt, next.FinishedAt = &next.RequestedAt, &metav1.Time{Time: time.Unix(3001, 0)}
	scope.Status.VerificationExecution = next
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := empty.Check(ctx, repo); err == nil {
		t.Fatal("new archives did not invalidate old inventory")
	}
	if err := api.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	inventory, err := ReadOutcomeSettlementInventory(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, 4)
	if err != nil || len(inventory.Settlements()) != 2 {
		t.Fatal("inventory lost original attempts after deletion", err)
	}
	for _, ancestor := range input.Subject.Ancestry {
		if cost, err := inventory.OutcomeCost(ancestor.Stage); err != nil || cost != 25 {
			t.Fatal("original ancestor charge lost or counted twice", cost, err)
		}
	}
	detached := inventory.Settlements()
	*detached[0].Execution.SettledCostCents = 999
	detached[0].Ancestry[0].Stage.UID = "changed"
	if cost, err := inventory.OutcomeCost(input.Subject.Stage); err != nil || cost != 25 {
		t.Fatal("caller changed internal inventory", err)
	}
	if cost, err := inventory.OutcomeCost(tidev1.ScopeRef{Kind: kindStage, Name: "unrelated", UID: "unrelated"}); err != nil || cost != 0 {
		t.Fatal("unrelated Stage inherited verifier cost", err)
	}
	for _, fault := range []string{"receipt bound", "invalid limit", "wrong Project", "wrong namespace", "cancelled", "symbolic", "missing object", "changed during read"} {
		t.Run(fault, func(t *testing.T) {
			owner, namespace, limit, workCtx := scope.Spec.ProjectRef, scope.Namespace, 4, ctx
			name := outcomeSettlementReference(string(scope.UID), first.ID)
			saved, err := repo.Reference(name, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.Storer.SetReference(saved) })
			copyRepo := *repo
			switch fault {
			case "receipt bound":
				limit = 1
			case "invalid limit":
				limit = 4097
			case "wrong Project":
				owner.UID = "replacement"
			case "wrong namespace":
				namespace = "other"
			case "cancelled":
				var cancel context.CancelFunc
				workCtx, cancel = context.WithCancel(ctx)
				cancel()
			case "symbolic":
				if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(name, plumbing.HEAD)); err != nil {
					t.Fatal(err)
				}
			case "missing object":
				if err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.ZeroHash)); err != nil {
					t.Fatal(err)
				}
			case "changed during read":
				copyRepo.Storer = &settlementInventoryRaceStore{Storer: repo.Storer, remove: name, t: t}
			}
			if observed, err := ReadOutcomeSettlementInventory(workCtx, &copyRepo, namespace, owner, limit); err == nil || observed != nil {
				t.Fatal("failed inventory published partial charges", err)
			}
		})
	}
	wrong := input.Subject.Stage
	wrong.Name = "renamed"
	if _, err := inventory.OutcomeCost(wrong); err == nil {
		t.Fatal("reused UID acquired renamed Stage attribution")
	}
	for _, entry := range inventory.entries {
		*entry.Execution.SettledCostCents = math.MaxInt64
	}
	if _, err := inventory.OutcomeCost(input.Subject.Stage); err == nil {
		t.Fatal("overflowing ancestor cost did not hold projection")
	}
	if err := repo.Storer.RemoveReference(outcomeSettlementReference(string(scope.UID), first.ID)); err != nil {
		t.Fatal(err)
	}
	if err := inventory.Check(ctx, repo); err == nil {
		t.Fatal("removed receipt did not invalidate inventory")
	}
}

func rewriteOutcomeArchive(t *testing.T, repo *gogit.Repository, scope *tidev1.Stage, ref *tidev1.StageArtifactRef, raw []byte, mode filemode.FileMode, wrongParent bool) {
	t.Helper()
	ctx := context.Background()
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		t.Fatal(err)
	}
	tree, _, err := storePlannerFiles(ctx, repo, map[string][]byte{outcomeSettlementPath: raw})
	if err != nil {
		t.Fatal(err)
	}
	tree.Entries[0].Mode = mode
	treeHash, err := storeRootObject(ctx, repo, tree)
	if err != nil {
		t.Fatal(err)
	}
	changed := *commit
	changed.TreeHash = treeHash
	if wrongParent {
		changed.ParentHashes = []plumbing.Hash{plumbing.NewHash(ref.Commit)}
	}
	hash, err := storeRootObject(ctx, repo, &changed)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(outcomeSettlementReference(string(scope.UID), scope.Status.VerificationExecution.ID), hash)); err != nil {
		t.Fatal(err)
	}
}

func TestOutcomeSettlementRejectsMalformedRetainedArchive(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, fault := range []string{"trailing object", "duplicate key", "unknown key", "wrong case", "missing cost", "null cost", "invalid UTF8", "byte bound", "symbolic file", "executable file", "wrong lineage", "changed ancestry", "foreign Project", "conflicting charge", "missing object", "missing ref", "wrong namespace", "wrong owner"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			_, repo, scope, input, writer := settlementFromOutput(t, fixture)
			ref, err := writer.Persist(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
			if err != nil {
				t.Fatal(err)
			}
			file, err := commit.File(outcomeSettlementPath)
			if err != nil {
				t.Fatal(err)
			}
			content, err := file.Contents()
			if err != nil {
				t.Fatal(err)
			}
			raw, mode := []byte(content), filemode.Regular
			project, owner, namespace := scope.Spec.ProjectRef, input.Subject.Stage, scope.Namespace
			var record OutcomeSettlement
			if err := json.Unmarshal(raw, &record); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "trailing object":
				raw = append(raw, []byte("{}")...)
			case "duplicate key":
				raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1)
			case "unknown key":
				raw = append([]byte(`{"unexpected":true,`), raw[1:]...)
			case "wrong case":
				raw = bytes.Replace(raw, []byte(`"namespace":`), []byte(`"Namespace":`), 1)
			case "missing cost":
				record.Execution.SettledCostCents = nil
				raw, err = canonicalJSON(record)
			case "null cost":
				raw = bytes.Replace(raw, []byte(`"settledCostCents":10`), []byte(`"settledCostCents":null`), 1)
			case "invalid UTF8":
				raw = append(raw, 0xff)
			case "byte bound":
				raw = []byte(strings.Repeat(" ", plannerInputMaxBytes+1))
			case "symbolic file":
				mode = filemode.Symlink
			case "executable file":
				mode = filemode.Executable
			case "changed ancestry":
				record.Ancestry[0].Stage.UID = "foreign"
				raw, err = canonicalJSON(record)
			case "foreign Project":
				record.Project.UID = "replacement"
				raw, err = canonicalJSON(record)
			case "conflicting charge":
				record.Execution.SettledCostCents = new(int64(11))
				raw, err = canonicalJSON(record)
			case "wrong namespace":
				namespace = "other"
			case "wrong owner":
				owner.Name = "reused"
			}
			if err != nil {
				t.Fatal(err)
			}
			rewriteOutcomeArchive(t, repo, scope, ref, raw, mode, fault == "wrong lineage")
			name := outcomeSettlementReference(string(scope.UID), scope.Status.VerificationExecution.ID)
			if fault == "missing object" {
				if err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.ZeroHash)); err != nil {
					t.Fatal(err)
				}
			}
			if fault == "missing ref" {
				if err := repo.Storer.RemoveReference(name); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := ReadOutcomeSettlement(ctx, repo, namespace, project, owner, scope.Status.VerificationExecution.ID); err == nil || errors.Is(err, ErrOutcomeSettlementMissing) != (fault == "missing ref") {
				t.Fatal("malformed archive was accepted or classified as absent", err)
			}
			if observed, err := ReadOutcomeSettlementInventory(ctx, repo, namespace, project, 4); fault != "missing ref" && fault != "wrong owner" && (err == nil || observed != nil) {
				t.Fatal("malformed archive entered a partial inventory", err)
			}
		})
	}
}

func TestOutcomeSettlementFencesReplacementAgainstExactArchive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, writer := outcomeSettlementFixture(t)
	planner := scope.Status.PlannerExecution.DeepCopy()
	old := scope.Status.VerificationExecution.DeepCopy()
	next, err := NewOutcomeExecution(scope, old.Input, old.Revision, 2, metav1.NewTime(time.Unix(3000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	store := OutcomeExecutionStore{Reader: api, Status: api.Status(), Check: func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }, CheckReplacement: func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StageOutcomeExecution) error {
		_, _, err := ReadOutcomeExecutionSettlement(ctx, repo, current)
		return err
	}}
	if _, err := store.Write(ctx, scope, next); !errors.Is(err, ErrOutcomeSettlementMissing) {
		t.Fatal("replacement did not require the immutable predecessor", err)
	}
	ref, err := writer.Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	saved, _, err := ReadOutcomeExecutionSettlement(ctx, repo, scope)
	if err != nil || !reflect.DeepEqual(saved, ref) {
		t.Fatal("same-attempt archive was not available for replacement", err)
	}
	changed := scope.DeepCopy()
	changed.Status.VerificationExecution.SettledCostCents = new(int64(11))
	if _, _, err := ReadOutcomeExecutionSettlement(ctx, repo, changed); err == nil {
		t.Fatal("replacement accepted a different acknowledged charge")
	}
	current, err := store.Write(ctx, scope, next)
	if err != nil || current.Status.VerificationExecution.ID != next.ID || !reflect.DeepEqual(planner, current.Status.PlannerExecution) {
		t.Fatal("archive-backed replacement changed another role", err)
	}
	if _, record, err := ReadOutcomeSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Subject.Stage, old.ID); err != nil || !reflect.DeepEqual(record.Execution, *old) {
		t.Fatal("replacement erased predecessor charge", err)
	}
}

type outcomeUnconditionalWriteGuard struct {
	storage.Storer
	fs billy.Filesystem
}

func (s *outcomeUnconditionalWriteGuard) Filesystem() billy.Filesystem { return s.fs }

func (s *outcomeUnconditionalWriteGuard) SetReference(ref *plumbing.Reference) error {
	if strings.HasPrefix(ref.Name().String(), outcomeSettlementReferencePrefix) {
		return errors.New("unconditional outcome archive reference publication forbidden")
	}
	return s.Storer.SetReference(ref)
}

func TestOutcomeSettlementRequiresAtomicReferencePublication(t *testing.T) {
	t.Parallel()
	_, repo, scope, _, writer := outcomeSettlementFixture(t)
	copyRepo := *repo
	fs := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
	copyRepo.Storer = &outcomeUnconditionalWriteGuard{Storer: repo.Storer, fs: fs}
	writer.Repository = &copyRepo
	if _, err := writer.Persist(context.Background(), scope); err != nil {
		t.Fatal("archive attempted an unconditional reference write", err)
	}
}

func TestOutcomeSettlementRecoversDeletingOwnerAndRejectsConflictingRetry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, _, writer := outcomeSettlementFixture(t)
	if err := api.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil || scope.DeletionTimestamp.IsZero() {
		t.Fatal("protected deletion fixture was not established", err)
	}
	ref, err := writer.Persist(ctx, scope)
	if err != nil {
		t.Fatal("protected deleting owner lost original charge archive", err)
	}
	*scope.Status.VerificationExecution.SettledCostCents = 11
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Persist(ctx, scope); err == nil {
		t.Fatal("conflicting retry rewrote original charge archive")
	}
	retained, err := repo.Reference(outcomeSettlementReference(string(scope.UID), scope.Status.VerificationExecution.ID), false)
	if err != nil || retained.Hash().String() != ref.Commit {
		t.Fatal("rejected retry moved immutable archive reference", err)
	}
}
