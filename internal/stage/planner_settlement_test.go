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
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This exercises real Git retention with synthetic API settlement authority;
// it does not claim an actual worker or Project transaction ran.
func plannerSettlementFixture(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Stage, *PlannerInput, PlannerSettlementWriter) {
	t.Helper()
	ctx := context.Background()
	w, status, scope, input, _ := plannerInputFixture(t)
	config, err := w.Repository.Config()
	if err != nil {
		t.Fatal(err)
	}
	config.Core.IsBare = true
	if err := w.Repository.SetConfig(config); err != nil {
		t.Fatal(err)
	}
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	if err := status.client.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	scope, err = w.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e := scope.Status.PlannerExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
	e.DispatchStartedAt, e.JobUID = &e.RequestedAt, "synthetic-planner-job"
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), AttemptID: e.ID, LoopRunID: string(scope.UID), ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: time.Unix(1002, 0), Usage: dispatch.Usage{EstimatedCostCents: 37}}
	ref, err := (PlannerOutputWriter{Repository: w.Repository, Stage: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = plannerFailed, ref, &metav1.Time{Time: out.CompletedAt}, true, new(int64(37))
	if err := status.client.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	return status.client, w.Repository, scope, input, PlannerSettlementWriter{Reader: status.client, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}
}

func TestPlannerSettlementRetainsChargeAcrossRescopeAndDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, writer := plannerSettlementFixture(t)
	before := scope.DeepCopy()
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	ref, err := writer.Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	again, err := writer.Persist(ctx, scope)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("retry changed planner archive", err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil || !reflect.DeepEqual(before, scope) {
		t.Fatal("archive changed Stage", err)
	}
	after, err := repo.Head()
	if err != nil || head.Hash() != after.Hash() {
		t.Fatal("archive changed branch", err)
	}
	scope.Spec.Goal = "new desired outcome"
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal("rescope erased original attribution", err)
	}
	if err := api.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal("deleting protected owner lost archive", err)
	}
	scope.Finalizers = nil
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	saved, record, err := ReadPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Stage, scope.Status.PlannerExecution.ID)
	if err != nil || !reflect.DeepEqual(ref, saved) || !reflect.DeepEqual(record.Execution, *before.Status.PlannerExecution) || !reflect.DeepEqual(record.Ancestry, input.Ancestry) {
		t.Fatal("original historical planner receipt lost", err)
	}
}

func TestPlannerSettlementHoldsMissingOrConflictingAuthority(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"unsettled", "missing cost", "negative cost", "changed charge", "missing input", "missing output", "missing authority", "stale source", "lost Lease", "source changes"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, scope, _, writer := plannerSettlementFixture(t)
			e := scope.Status.PlannerExecution
			switch fault {
			case "unsettled":
				e.Settled = false
			case "missing cost":
				e.SettledCostCents = nil
			case "negative cost":
				e.SettledCostCents = new(int64(-1))
			case "changed charge":
				e.SettledCostCents = new(int64(38))
			case "missing input":
				e.Input.Commit = strings.Repeat("f", 40)
			case "missing output":
				e.Output.Commit = strings.Repeat("f", 40)
			case "missing authority":
				writer.Check = nil
			case "stale source":
				scope.ResourceVersion = "stale"
			case "lost Lease":
				calls := 0
				writer.Check = func(context.Context, *tidev1.Stage) error {
					calls++
					if calls == 2 {
						return errors.New("synthetic Lease lost")
					}
					return nil
				}
			case "source changes":
				writer.Check = func(_ context.Context, current *tidev1.Stage) error {
					current.Spec.Title += " changed"
					return api.Update(ctx, current)
				}
			}
			if fault != "stale source" {
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if ref, err := writer.Persist(ctx, scope); err == nil || ref != nil {
				t.Fatal("unproven planner charge archived", err)
			}
			if _, err := repo.Reference(plannerSettlementReference(string(scope.UID), e.ID), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
				t.Fatal("held archive was published", err)
			}
		})
	}
}

func TestPlannerInputOriginalAncestryAndHistoricalCompatibility(t *testing.T) {
	t.Parallel()
	_, _, scope, input, _ := plannerInputFixture(t)
	if input.Version != 2 || len(input.Ancestry) != 1 || input.Ancestry[0].Stage != input.Stage || input.Ancestry[0].Parent != scope.Spec.ProjectRef {
		t.Fatal("new planner omitted original ownership chain")
	}
	parent := tidev1.ScopeRef{Kind: kindStage, Name: "original-parent", UID: "original-parent-uid"}
	for _, fault := range []string{"missing nested ancestry", "wrong Project", "cycle", "wrong owner", "historical"} {
		t.Run(fault, func(t *testing.T) {
			raw, err := encodePlannerInput(input)
			if err != nil {
				t.Fatal(err)
			}
			copy, err := DecodePlannerInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing nested ancestry":
				copy.Scope.ParentRef = parent
				copy.Ancestry = nil
			case "wrong Project":
				copy.Ancestry[0].Parent.UID = "replacement"
			case "cycle":
				copy.Ancestry = append(copy.Ancestry, copy.Ancestry[0])
			case "wrong owner":
				copy.Ancestry[0].Stage.UID = "replacement"
			case "historical":
				copy.Version, copy.Ancestry = 1, nil
			}
			_, err = encodePlannerInput(copy)
			if (err == nil) != (fault == "historical") {
				t.Fatal("planner ancestry validation mismatch", err)
			}
		})
	}
	input.Scope.ParentRef = parent
	input.Ancestry = []TaskInputAncestor{{Stage: parent, Parent: scope.Spec.ProjectRef}, {Stage: input.Stage, Parent: parent}}
	if _, err := encodePlannerInput(input); err != nil {
		t.Fatal("valid nested original ancestry rejected", err)
	}
}

func rewritePlannerArchive(t *testing.T, repo *gogit.Repository, scope *tidev1.Stage, ref *tidev1.StageArtifactRef, raw []byte, mode filemode.FileMode, wrongParent bool) {
	t.Helper()
	ctx := context.Background()
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		t.Fatal(err)
	}
	tree, _, err := storePlannerFiles(ctx, repo, map[string][]byte{plannerSettlementPath: raw})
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
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plannerSettlementReference(string(scope.UID), scope.Status.PlannerExecution.ID), hash)); err != nil {
		t.Fatal(err)
	}
}

func TestPlannerSettlementRejectsMalformedRetainedArchive(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"trailing object", "duplicate key", "unknown key", "wrong case", "missing cost", "null cost", "invalid UTF8", "byte bound", "symbolic file", "executable file", "wrong lineage", "changed ancestry", "foreign Project", "conflicting charge", "missing object", "missing ref", "wrong namespace", "wrong owner"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			_, repo, scope, input, writer := plannerSettlementFixture(t)
			ref, err := writer.Persist(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
			if err != nil {
				t.Fatal(err)
			}
			file, err := commit.File(plannerSettlementPath)
			if err != nil {
				t.Fatal(err)
			}
			content, err := file.Contents()
			if err != nil {
				t.Fatal(err)
			}
			raw, mode := []byte(content), filemode.Regular
			project, owner, namespace := scope.Spec.ProjectRef, input.Stage, scope.Namespace
			var record PlannerSettlement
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
				raw = bytes.Replace(raw, []byte(`"settledCostCents":37`), []byte(`"settledCostCents":null`), 1)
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
			rewritePlannerArchive(t, repo, scope, ref, raw, mode, fault == "wrong lineage")
			name := plannerSettlementReference(string(scope.UID), scope.Status.PlannerExecution.ID)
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
			if _, _, err := ReadPlannerSettlement(ctx, repo, namespace, project, owner, scope.Status.PlannerExecution.ID); err == nil || errors.Is(err, ErrPlannerSettlementMissing) != (fault == "missing ref") {
				t.Fatal("malformed archive was accepted or classified as absent", err)
			}

		})
	}
}
