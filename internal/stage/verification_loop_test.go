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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type loopFixture struct {
	api     client.Client
	repo    *gogit.Repository
	scope   *tidev1.Stage
	started *tidev1.StageOutcomeExecution
	input   *OutcomeCheckInput
	out     dispatch.EnvelopeOut
	output  OutcomeOutputWriter
	writer  VerificationLoopWriter
	event   *VerificationLoopEvent
}

// Retained accepted children are original Git evidence. Loop publication and
// billing acknowledgements here use synthetic API objects and authority.
func newLoopFixture(t *testing.T) *loopFixture {
	t.Helper()
	return loopFromOutput(t, outcomeOutputFixture)
}

func loopFromOutput(t *testing.T, fixture outcomeOutputFactory) *loopFixture {
	t.Helper()
	ctx := context.Background()
	repo, scope, input, out, output := fixture(t)
	scope.Finalizers = append(scope.Finalizers, "tideproject.k8s/stage-accounting")
	started := scope.Status.VerificationExecution.DeepCopy()
	e := scope.Status.VerificationExecution
	e.State, e.JobUID, e.Reservation, e.DispatchStartedAt = plannerRequested, "", nil, nil
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Stage{}).WithObjects(scope).Build()
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	event, err := NewVerificationLoopEvent(scope)
	if err != nil {
		t.Fatal(err)
	}
	w := VerificationLoopWriter{Reader: api, Repository: repo, AuthorName: "Loop fixture", AuthorEmail: "loop@example.invalid", Check: func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error { return nil }}
	return &loopFixture{api: api, repo: repo, scope: scope, started: started, input: input, out: out, output: output, writer: w, event: event}
}

func TestVerificationLoopRetainsFirstIndependentIntent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newLoopFixture(t)
	before := f.scope.DeepCopy()
	branch, err := f.repo.Reference(plumbing.NewBranchReferenceName(f.input.Subject.Branch), false)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := f.writer.Append(ctx, f.scope, f.event)
	if err != nil {
		t.Fatal("first independent intent lacks immutable loop membership", err)
	}
	f.writer.AuthorName = "changed local author"
	again, err := f.writer.Append(ctx, f.scope, f.event)
	if err != nil || *again != *ref {
		t.Fatal("retry changed original loop membership", err)
	}
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	if err != nil || loop.CheckInitialOutcome(f.scope) != nil || len(loop.Members()) != 1 {
		t.Fatal("retained loop lost original input or evaluator", err)
	}
	members := loop.Members()
	members[0].ID = "mutated returned copy"
	if loop.Members()[0].ID != f.event.Member.ID {
		t.Fatal("membership view aliased retained intent")
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.scope), f.scope); err != nil || !reflect.DeepEqual(before, f.scope) {
		t.Fatal("loop retention changed Stage status", err)
	}
	after, err := f.repo.Reference(branch.Name(), false)
	if err != nil || after.Hash() != branch.Hash() {
		t.Fatal("loop retention moved integration branch", err)
	}
}

func settleLoopFixture(t *testing.T, f *loopFixture, execution *tidev1.StageOutcomeExecution, out dispatch.EnvelopeOut, missingOutput bool) {
	t.Helper()
	ctx := context.Background()
	f.scope.Status.VerificationExecution = execution.DeepCopy()
	if err := f.api.Status().Update(ctx, f.scope); err != nil {
		t.Fatal(err)
	}
	e := f.scope.Status.VerificationExecution
	if missingOutput {
		e.State = plannerUnknown
	} else {
		f.output.Stage = f.scope
		ref, err := f.output.Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		e.Output, e.State = ref, plannerCompleted
	}
	e.FinishedAt = &metav1.Time{Time: out.CompletedAt}
	e.Settled, e.SettledCostCents = true, new(out.Usage.EstimatedCostCents)
	if err := f.api.Status().Update(ctx, f.scope); err != nil {
		t.Fatal(err)
	}
	w := OutcomeSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Loop charge fixture", AuthorEmail: "charge@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}
	if _, err := w.Persist(ctx, f.scope); err != nil {
		t.Fatal(err)
	}
}

func TestVerificationLoopProjectsOnlyExactMemberCharge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newLoopFixture(t)
	if _, err := f.writer.Append(ctx, f.scope, f.event); err != nil {
		t.Fatal(err)
	}
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	if err != nil {
		t.Fatal(err)
	}
	if cost, err := loop.SettledCost(ctx, f.repo); cost != 0 || !errors.Is(err, ErrOutcomeSettlementMissing) {
		t.Fatal("missing original charge became zero coverage", cost, err)
	}
	settleLoopFixture(t, f, f.started, f.out, false)
	if cost, err := loop.SettledCost(ctx, f.repo); cost != 10 || err != nil {
		t.Fatal("loop lost exact original charge", cost, err)
	}
	// Retain a different paid evaluation without adding it to this loop.
	next, err := NewOutcomeExecution(f.scope, f.started.Input, f.started.Revision, 2, metav1.NewTime(time.Unix(2100, 0)))
	if err != nil {
		t.Fatal(err)
	}
	next.State, next.JobUID, next.Reservation, next.DispatchStartedAt = plannerRunning, "different-outcome-job", &tidev1.StagePlannerReservation{Cents: 17, ReservedAt: next.RequestedAt}, &next.RequestedAt
	raw, err := canonicalJSON(f.out)
	if err != nil {
		t.Fatal(err)
	}
	var out dispatch.EnvelopeOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	envelope, err := f.input.Envelope(next)
	if err != nil {
		t.Fatal(err)
	}
	out.AttemptID, out.CompletedAt, out.Usage.EstimatedCostCents = next.ID, time.Unix(2200, 0), 17
	out.StageOutcomeCheck.StageOutcomeCheckContext = *envelope.StageOutcomeCheck
	out.StageOutcomeCheck.JobUID = next.JobUID
	settleLoopFixture(t, f, next, out, false)
	if cost, err := loop.SettledCost(ctx, f.repo); cost != 10 || err != nil {
		t.Fatal("unrelated charge entered loop cost", cost, err)
	}
	f.scope.Spec.Goal = "later rescope"
	if err := f.api.Update(ctx, f.scope); err != nil {
		t.Fatal(err)
	}
	if cost, err := loop.SettledCost(ctx, f.repo); cost != 10 || err != nil {
		t.Fatal("rescope erased original membership", cost, err)
	}
}

func TestVerificationLoopHoldsMissingOrLateAuthority(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	cases := []string{"unknown role", "foreign Stage", "foreign Project", "wrong input", "wrong owner", "wrong attempt", "wrong time", "gap", "reserved", "started", "bound Job", "settled", "missing callback", "lost Lease", "source changed", "retained output", "retained charge"}
	for _, fault := range cases {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := loopFromOutput(t, fixture)
			switch fault {
			case "unknown role":
				f.event.Member.Role = "reducer"
			case "foreign Stage":
				f.event.Stage.UID = "foreign"
			case "foreign Project":
				f.event.Project.UID = "foreign"
			case "wrong input":
				f.event.Member.Input.SHA256 = strings.Repeat("f", 64)
			case "wrong owner":
				f.event.Member.Owner.UID = "foreign"
			case "wrong attempt":
				f.event.Member.Attempt = 2
			case "wrong time":
				f.event.Member.RequestedAt = metav1.NewTime(time.Unix(1001, 0))
			case "gap":
				f.event.Sequence = 3
			case "reserved":
				f.scope.Status.VerificationExecution.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: f.started.RequestedAt}
			case "started":
				f.scope.Status.VerificationExecution.DispatchStartedAt = &f.started.RequestedAt
			case "bound Job":
				f.scope.Status.VerificationExecution.JobUID = "unexpected-job"
			case "settled":
				f.scope.Status.VerificationExecution.Settled = true
			case "missing callback":
				f.writer.Check = nil
			case "lost Lease":
				f.writer.Check = func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error {
					return errors.New("original Lease lost")
				}
			case "source changed":
				f.writer.Check = func(ctx context.Context, current *tidev1.Stage, _ *VerificationLoopEvent) error {
					current.Spec.Title += " changed"
					return f.api.Update(ctx, current)
				}
			case "retained output":
				source := f.scope.DeepCopy()
				source.Status.VerificationExecution = f.started.DeepCopy()
				f.output.Stage = source
				if _, err := f.output.Persist(ctx, f.out); err != nil {
					t.Fatal(err)
				}
			case "retained charge":
				settleLoopFixture(t, f, f.started, f.out, true)
				f.scope.Status.VerificationExecution = f.started.DeepCopy()
				e := f.scope.Status.VerificationExecution
				e.State, e.JobUID, e.Reservation, e.DispatchStartedAt = plannerRequested, "", nil, nil
			}
			if err := f.api.Status().Update(ctx, f.scope); err != nil {
				t.Fatal(err)
			}
			if ref, err := f.writer.Append(ctx, f.scope, f.event); err == nil || ref != nil {
				t.Fatal("unproven or late loop membership retained", err)
			}
			if _, err := f.repo.Reference(verificationLoopReference(f.event.Stage.UID, f.event.LoopID, 1), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
				t.Fatal("held loop record was published", err)
			}
		})
	}
}

func TestVerificationLoopRecoversLostRetentionResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newLoopFixture(t)
	lost := errors.New("lost committed loop response")
	calls := 0
	f.writer.Check = func(_ context.Context, _ *tidev1.Stage, event *VerificationLoopEvent) error {
		calls++
		event.Member.ID = "mutated callback copy"
		if calls == 3 {
			return lost
		}
		return nil
	}
	if ref, err := f.writer.Append(ctx, f.scope, f.event); ref != nil || !errors.Is(err, lost) {
		t.Fatal("lost post-CAS response not exercised", err)
	}
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	if err != nil || loop.Members()[0].ID != f.event.Member.ID {
		t.Fatal("callback mutated committed membership", err)
	}
	if _, err := f.writer.Append(ctx, f.scope, f.event); err != nil {
		t.Fatal("retry did not recover committed membership", err)
	}
}

func TestVerificationLoopRejectsMalformedRetainedEvents(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	cases := []string{"trailing object", "duplicate key", "unknown key", "wrong case", "null previous", "null repair", "null member", "null sequence", "foreign Project", "wrong member", "wrong input", "invalid UTF8", "byte bound", "symbolic file", "executable file", "extra file", "wrong lineage", "missing object", "indirect ref", "missing ref"}
	for _, fault := range cases {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := loopFromOutput(t, fixture)
			ref, err := f.writer.Append(ctx, f.scope, f.event)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := canonicalJSON(f.event)
			if err != nil {
				t.Fatal(err)
			}
			mode := filemode.Regular
			switch fault {
			case "trailing object":
				raw = append(raw, []byte("{}")...)
			case "duplicate key":
				raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1)
			case "unknown key":
				raw = append([]byte(`{"unknown":true,`), raw[1:]...)
			case "wrong case":
				raw = bytes.Replace(raw, []byte(`"role":`), []byte(`"Role":`), 1)
			case "null previous":
				raw = append([]byte(`{"previous":null,`), raw[1:]...)
			case "null repair":
				raw = bytes.Replace(raw, []byte(`"role":"outcome"`), []byte(`"role":"outcome","repairOf":null`), 1)
			case "null member":
				var values map[string]json.RawMessage
				if err := json.Unmarshal(raw, &values); err != nil {
					t.Fatal(err)
				}
				values["member"] = json.RawMessage("null")
				raw, err = json.Marshal(values)
			case "null sequence":
				raw = bytes.Replace(raw, []byte(`"sequence":1`), []byte(`"sequence":null`), 1)
			case "foreign Project":
				f.event.Project.UID = "foreign"
				raw, err = canonicalJSON(f.event)
			case "wrong member":
				f.event.Member.ID = "different-execution"
				raw, err = canonicalJSON(f.event)
			case "wrong input":
				f.event.Member.Input.SHA256 = strings.Repeat("f", 64)
				raw, err = canonicalJSON(f.event)
			case "invalid UTF8":
				raw = append(raw, 0xff)
			case "byte bound":
				raw = []byte(strings.Repeat(" ", plannerInputMaxBytes+1))
			case "symbolic file":
				mode = filemode.Symlink
			case "executable file":
				mode = filemode.Executable
			}
			if err != nil {
				t.Fatal(err)
			}
			commit, err := f.repo.CommitObject(plumbing.NewHash(ref.Commit))
			if err != nil {
				t.Fatal(err)
			}
			files := map[string][]byte{verificationLoopPath: raw}
			if fault == "extra file" {
				files["extra.json"] = raw
			}
			tree, _, err := storePlannerFiles(ctx, f.repo, files)
			if err != nil {
				t.Fatal(err)
			}
			for i := range tree.Entries {
				if tree.Entries[i].Name == verificationLoopPath {
					tree.Entries[i].Mode = mode
				}
			}
			treeHash, err := storeRootObject(ctx, f.repo, tree)
			if err != nil {
				t.Fatal(err)
			}
			changed := *commit
			changed.TreeHash = treeHash
			if fault == "wrong lineage" {
				changed.ParentHashes = []plumbing.Hash{commit.Hash}
			}
			hash, err := storeRootObject(ctx, f.repo, &changed)
			if err != nil {
				t.Fatal(err)
			}
			name := verificationLoopReference(string(f.scope.UID), f.scope.Status.VerificationExecution.ID, 1)
			if err := f.repo.Storer.SetReference(plumbing.NewHashReference(name, hash)); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing object":
				if err := f.repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.ZeroHash)); err != nil {
					t.Fatal(err)
				}
			case "indirect ref":
				if err := f.repo.Storer.SetReference(plumbing.NewSymbolicReference(name, plumbing.NewBranchReferenceName(f.input.Subject.Branch))); err != nil {
					t.Fatal(err)
				}
			case "missing ref":
				if err := f.repo.Storer.RemoveReference(name); err != nil {
					t.Fatal(err)
				}
			}
			owner := tidev1.ScopeRef{Kind: "Stage", Name: f.scope.Name, UID: string(f.scope.UID)}
			loop, err := ReadVerificationLoop(ctx, f.repo, f.scope.Namespace, f.scope.Spec.ProjectRef, owner, f.scope.Status.VerificationExecution.ID)
			if err == nil || loop != nil || errors.Is(err, ErrVerificationLoopMissing) != (fault == "missing ref") {
				t.Fatal("malformed membership accepted or classified as absent", err)
			}
		})
	}
}

// This isolates retained repair-plan provenance. It does not establish a live
// repair dispatch, materialization, acceptance or Project debit.
func TestVerificationLoopRepairPlanRequiresExactNativeProposal(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"valid", "digest", "acceptance", "artifact bytes", "manifest bytes", "missing proposal", "indirect proposal", "proposal changed", "wrong lineage", "unsettled"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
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
			e.State, e.JobUID, e.DispatchStartedAt = plannerRunning, "repair-planner-job", &e.RequestedAt
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 50, ReservedAt: e.RequestedAt}
			out := plannerEnvelopeFixture(t)
			out.TaskUID, out.LoopRunID, out.AttemptID = string(scope.UID), string(scope.UID), e.ID
			out.CompletedAt, out.Usage = time.Unix(1002, 0), dispatch.Usage{EstimatedCostCents: 37}
			output, err := (PlannerOutputWriter{Repository: w.Repository, Stage: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			e.Output, e.State, e.FinishedAt, e.Settled, e.SettledCostCents = output, plannerCompleted, &metav1.Time{Time: out.CompletedAt}, true, new(int64(37))
			if err := status.client.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			archive := PlannerSettlementWriter{Reader: status.client, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}
			if _, err := archive.Persist(ctx, scope); err != nil {
				t.Fatal(err)
			}
			_, planned, err := ReadPlannerSettlement(ctx, w.Repository, scope.Namespace, scope.Spec.ProjectRef, input.Stage, e.ID)
			if err != nil {
				t.Fatal(err)
			}
			project := rootArtifactProject(input.BaseCommit)
			project.ResourceVersion = "1"
			artifacts := PlannerArtifactWriter{Repository: w.Repository, Project: project, Stage: scope, Revision: e.TargetRevision, ExecutionID: e.ID, BaseCommit: input.BaseCommit, Policy: input.Policy, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}
			plan, err := artifacts.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-proposals/%x/%x", sha256.Sum256([]byte(scope.UID)), sha256.Sum256([]byte(e.ID))))
			switch fault {
			case "digest":
				plan.Digest = strings.Repeat("f", 64)
			case "acceptance":
				plan.Acceptance[0].Description = "Different obligation"
			case "artifact bytes":
				plan.Artifact.SHA256 = strings.Repeat("f", 64)
			case "manifest bytes":
				plan.ChildrenManifest.SHA256 = strings.Repeat("f", 64)
			case "missing proposal":
				err = w.Repository.Storer.RemoveReference(name)
			case "indirect proposal":
				err = w.Repository.Storer.SetReference(plumbing.NewSymbolicReference(name, plumbing.HEAD))
			case "proposal changed":
				err = w.Repository.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(input.BaseCommit)))
			case "unsettled":
				planned.Execution.Settled = false
			case "wrong lineage":
				commit, readErr := w.Repository.CommitObject(plumbing.NewHash(plan.Artifact.Commit))
				if readErr != nil {
					t.Fatal(readErr)
				}
				commit.ParentHashes = []plumbing.Hash{plumbing.NewHash(e.Input.Commit)}
				hash, storeErr := storeRootObject(ctx, w.Repository, commit)
				if storeErr != nil {
					t.Fatal(storeErr)
				}
				plan.Artifact.Commit, plan.ChildrenManifest.Commit = hash.String(), hash.String()
				err = w.Repository.Storer.SetReference(plumbing.NewHashReference(name, hash))
			}
			if err != nil {
				t.Fatal(err)
			}
			err = verifyVerificationLoopPlannerPlan(ctx, w.Repository, planned, plan)
			if (err == nil) != (fault == "valid") {
				t.Fatal("repair plan provenance result", fault, err)
			}
		})
	}
}

func TestVerificationLoopTaskMembersRequireNativeExecutorInput(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"executor", verificationLoopTaskCheck} {
		for _, fault := range []string{"valid", "missing executor input ref", "indirect executor input ref"} {
			t.Run(role+"/"+fault, func(t *testing.T) {
				t.Parallel()
				_, repo, _, scope, tasks := outcomeSubjectFixture(t)
				task := tasks[0]
				executor := task.Status.StageExecution
				member := VerificationLoopMember{Role: role, Owner: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, ID: executor.ID, Input: executor.Input, Attempt: executor.Attempt, RequestedAt: executor.RequestedAt}
				if role == verificationLoopTaskCheck {
					e := task.Status.StageCheckExecution
					member.ID, member.Input, member.Attempt, member.RequestedAt, member.ExecutorID = e.ID, e.Input, e.Attempt, e.RequestedAt, executor.ID
				}
				name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-inputs/%x/%s", sha256.Sum256([]byte(task.UID)), executor.Input.Commit))
				var err error
				switch fault {
				case "missing executor input ref":
					err = repo.Storer.RemoveReference(name)
				case "indirect executor input ref":
					err = repo.Storer.SetReference(plumbing.NewSymbolicReference(name, plumbing.HEAD))
				}
				if err != nil {
					t.Fatal(err)
				}
				event := &VerificationLoopEvent{Namespace: scope.Namespace, Project: scope.Spec.ProjectRef, Member: member}
				info, err := readVerificationLoopMemberInput(context.Background(), repo, event)
				if fault == "valid" {
					if err != nil || info == nil {
						t.Fatal("native executor input was rejected", err)
					}
				} else if err == nil || info != nil {
					t.Fatal("unretained executor input authorized loop membership", err)
				}
			})
		}
	}
}

func TestVerificationLoopNativeTaskProposalKeepsAcceptedDependencies(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"valid", "missing acceptance", "wrong integration", "wrong dependency revision"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			_, repo, _, _, tasks := outcomeSubjectFixture(t)
			task := tasks[0]
			input, err := readVerificationLoopTaskInput(context.Background(), repo, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.Input)
			if err != nil {
				t.Fatal(err)
			}
			if len(input.Spec.ExecutionDependencies) != 1 || len(input.Prerequisites) != 1 {
				t.Fatal("fixture lacks its actual accepted dependency")
			}
			switch fault {
			case "missing acceptance":
				input.Prerequisites[0].Acceptance.ExecutionID = "missing"
			case "wrong integration":
				input.Prerequisites[0].IntegratedCommit = input.ParentPlan.ChildrenManifest.Commit
			case "wrong dependency revision":
				input.Prerequisites[0].Prerequisite.Revision++
			}
			err = verifyVerificationLoopTaskProposal(context.Background(), repo, input)
			if (err == nil) != (fault == "valid") {
				t.Fatal("native accepted dependency association", fault, err)
			}
		})
	}
}
