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

package budget

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Native records are produced by the Stage cohort exporter. API charges,
// Project tally, Job identities and authority callbacks remain synthetic.
func verificationLoopAccountingFixture(t *testing.T) (StageVerificationLoopAccounting, *tidev1.Stage, *tidev1.Project, string) {
	t.Helper()
	dir := t.TempDir()
	file, err := os.Open("testdata/verification-loop/repo.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	archive := tar.NewReader(gz)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil || !filepath.IsLocal(header.Name) {
			t.Fatal("invalid native loop fixture", err)
		}
		path := filepath.Join(dir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if header.Size > 16*1024*1024 {
				t.Fatal("fixture object exceeds bound")
			}
			raw, err := io.ReadAll(io.LimitReader(archive, 16*1024*1024+1))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("nonregular native fixture object")
		}
	}
	repo, err := gogit.PlainOpen(filepath.Join(dir, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/verification-loop/objects.json")
	if err != nil {
		t.Fatal(err)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	var scope *tidev1.Stage
	var project *tidev1.Project
	objects := make([]client.Object, 0, len(entries))
	for _, entry := range entries {
		var kind struct{ Kind string }
		if err := json.Unmarshal(entry, &kind); err != nil {
			t.Fatal(err)
		}
		var object client.Object
		switch kind.Kind {
		case stageSourceKind:
			scope = &tidev1.Stage{}
			object = scope
		case "Project":
			project = &tidev1.Project{}
			object = project
		case "Task":
			object = &tidev1.Task{}
		default:
			t.Fatal("unknown fixture owner")
		}
		if err := json.Unmarshal(entry, object); err != nil {
			t.Fatal(err)
		}
		objects = append(objects, object)
	}
	scheme := runtime.NewScheme()
	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).WithObjects(objects...).Build()
	for _, o := range objects {
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(o), o); err != nil {
			t.Fatal(err)
		}
	}
	var info struct {
		LoopID string `json:"loopID"`
	}
	raw, err = os.ReadFile("testdata/verification-loop/info.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	a := StageVerificationLoopAccounting{Reader: &verificationLoopAccountingReader{Client: api}, Repository: repo, Store: NewReservationStore(), WorkerGraceSeconds: new(int64(60)), Now: func() time.Time { return time.Unix(2800, 0) }, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
	return a, scope, project, info.LoopID
}

func prepareLiveVerificationLoopMember(t *testing.T, a StageVerificationLoopAccounting, s *tidev1.Stage, p *tidev1.Project) {
	t.Helper()
	e := s.Status.VerificationExecution
	for _, prefix := range []string{"stage-outcome-settlements", "stage-outcome-outputs"} {
		name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/%s/%x/%x", prefix, sha256.Sum256([]byte(s.UID)), sha256.Sum256([]byte(e.ID))))
		if err := a.Repository.Storer.RemoveReference(name); err != nil {
			t.Fatal(err)
		}
	}
	e.State, e.JobUID, e.Reservation, e.DispatchStartedAt, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = stageRequestedState, "", nil, nil, nil, nil, false, nil
	api := a.Reader.(client.Client)
	if err := api.Status().Update(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	p.Status.Budget.CostSpentCents = 36
	if err := api.Status().Update(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

func TestVerificationLoopAccountingProjectsNativeCharges(t *testing.T) {
	a, s, _, loopID := verificationLoopAccountingFixture(t)
	got, err := a.Read(context.Background(), s, loopID)
	if err != nil || got == nil || got.SettledCents != 53 || got.ReservedCents != 0 || got.Remaining != 1800*time.Second || got.BudgetCents == nil || *got.BudgetCents != 53 {
		t.Fatal("native loop financial projection", got, err)
	}
	if err := a.CheckAdmission(context.Background(), s, loopID, s.Status.VerificationExecution.ID, 17); err == nil {
		t.Fatal("already charged member received new financial admission")
	}
}

// These are synthetic publication cuts through retained native history. They
// qualify the financial reader, rather than permitted API lifecycle rewinds.
func TestVerificationLoopAccountingCoversEachLiveRole(t *testing.T) {
	for _, role := range []string{"planner", "executor", "task-check", "outcome"} {
		t.Run(role, func(t *testing.T) {
			a, s, p, loopID := verificationLoopAccountingFixture(t)
			ctx := context.Background()
			owner := tidev1.ScopeRef{Kind: stageSourceKind, Name: s.Name, UID: string(s.UID)}
			loop, err := stage.ReadVerificationLoop(ctx, a.Repository, s.Namespace, s.Spec.ProjectRef, owner, loopID)
			if err != nil {
				t.Fatal(err)
			}
			index := map[string]int{"planner": 1, "executor": 2, "task-check": 3, "outcome": 4}[role]
			member := loop.Members()[index]
			for seq := index + 2; seq <= 5; seq++ {
				name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-verification-loops/%x/%x", sha256.Sum256([]byte(string(s.UID)+"\x00"+loopID)), sha256.Sum256(fmt.Append(nil, seq))))
				if err := a.Repository.Storer.RemoveReference(name); err != nil {
					t.Fatal(err)
				}
			}
			prefix := map[string]string{"planner": "stage-planner", "executor": "task", "task-check": "task-check", "outcome": "stage-outcome"}[role]
			outputPrefix := prefix
			if role == "planner" {
				outputPrefix = "stage"
			}
			for _, namespace := range []string{prefix + "-settlements", outputPrefix + "-outputs"} {
				name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/%s/%x/%x", namespace, sha256.Sum256([]byte(member.Owner.UID)), sha256.Sum256([]byte(member.ID))))
				if err := a.Repository.Storer.RemoveReference(name); err != nil {
					t.Fatal(err)
				}
			}
			api := a.Reader.(client.Client)
			if member.Owner.Kind == stageSourceKind {
				if role == "outcome" {
					e := s.Status.VerificationExecution
					e.State, e.JobUID, e.DispatchStartedAt, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = stageRequestedState, "", nil, nil, nil, false, nil
					e.Reservation = &tidev1.StagePlannerReservation{Cents: 3, ReservedAt: e.RequestedAt}
				} else {
					e := s.Status.PlannerExecution
					e.State, e.JobUID, e.DispatchStartedAt, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = stageRequestedState, "", nil, nil, nil, false, nil
					e.Reservation = &tidev1.StagePlannerReservation{Cents: 3, ReservedAt: e.RequestedAt}
				}
				if err := api.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			} else {
				var task tidev1.Task
				if err := api.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: member.Owner.Name}, &task); err != nil {
					t.Fatal(err)
				}
				if role == "task-check" {
					e := task.Status.StageCheckExecution
					e.State, e.JobUID, e.DispatchStartedAt, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = stageRequestedState, "", nil, nil, nil, false, nil
					e.Reservation = &tidev1.StagePlannerReservation{Cents: 3, ReservedAt: e.RequestedAt}
				} else {
					task.Status.StageCheckExecution = nil
					e := task.Status.StageExecution
					e.State, e.JobUID, e.DispatchStartedAt, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = stageRequestedState, "", nil, nil, nil, false, nil
					e.Reservation = &tidev1.StagePlannerReservation{Cents: 3, ReservedAt: e.RequestedAt}
				}
				if err := api.Status().Update(ctx, &task); err != nil {
					t.Fatal(err)
				}
			}
			if role == "executor" {
				a.Store.ReserveForProject(p, member.ID, 4)
			} else {
				a.Store.ReserveNonExecutorForProject(p, member.ID, 4)
			}
			view, err := a.Read(ctx, s, loopID)
			wantPaid := map[string]int64{"planner": 5, "executor": 12, "task-check": 23, "outcome": 36}[role]
			if err != nil || view == nil || view.SettledCents != wantPaid || view.ReservedCents != 4 {
				t.Fatal("live role coverage", role, err)
			}
			if err := a.CheckAdmission(ctx, s, loopID, member.ID, 999); err != nil {
				t.Fatal("durable role retry used a new estimate", err)
			}
		})
	}
}

func TestVerificationLoopAccountingRefencesAuthority(t *testing.T) {
	for _, change := range []string{"source acknowledgement", "local reservation", "native archive", "Project tally", "clock expiry", "authority failure"} {
		t.Run(change, func(t *testing.T) {
			a, s, p, loopID := verificationLoopAccountingFixture(t)
			prepareLiveVerificationLoopMember(t, a, s, p)
			ctx := context.Background()
			called := false
			a.Check = func(ctx context.Context, project *tidev1.Project, scope *tidev1.Stage) error {
				called = true
				api := a.Reader.(client.Client)
				switch change {
				case "source acknowledgement":
					s.Status.PlannerExecution.SettledCostCents = new(int64(8))
					return api.Status().Update(ctx, s)
				case "local reservation":
					a.Store.ReserveNonExecutorForProject(p, s.Status.VerificationExecution.ID, 18)
				case "native archive":
					name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-planner-settlements/%x/%x", sha256.Sum256([]byte(s.UID)), sha256.Sum256([]byte(s.Status.PlannerExecution.ID))))
					return a.Repository.Storer.RemoveReference(name)
				case "Project tally":
					project.Status.Budget.CostSpentCents++
					return api.Status().Update(ctx, project)
				case "authority failure":
					return fmt.Errorf("original authority lost")
				}
				// Modifying callback copies cannot change authenticated input.
				scope.Status.VerificationExecution.ID = "detached-copy"
				return nil
			}
			// The value receiver retains its original clock function. Changing a.Now
			// in the callback affects future invocations, so use a shared clock cell.
			if change == "clock expiry" {
				now := time.Unix(2800, 0)
				a.Now = func() time.Time { return now }
				a.Check = func(context.Context, *tidev1.Project, *tidev1.Stage) error {
					called = true
					now = time.Unix(4600, 0)
					return nil
				}
			}
			if err := a.CheckAdmission(ctx, s, loopID, s.Status.VerificationExecution.ID, 17); err == nil || !called {
				t.Fatal("changed financial authority admitted candidate", change, err)
			}
		})
	}
}

func TestVerificationLoopAccountingLiveCandidate(t *testing.T) {
	for _, scenario := range []string{"equality", "over budget", "durable retry", "conservative local coverage", "nonmember reserve", "pending usage", "missing archive", "missing live reserve", "wrong owner", "Project cost gap", "expired", "worker exceeds remaining", "grace exceeds remaining", "missing grace", "clock backwards", "changed desired policy", "missing authority", "recovering"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			a, s, p, loopID := verificationLoopAccountingFixture(t)
			prepareLiveVerificationLoopMember(t, a, s, p)
			e := s.Status.VerificationExecution
			estimate := int64(17)
			wantError := false
			api := a.Reader.(client.Client)
			switch scenario {
			case "over budget":
				estimate = 18
				wantError = true
			case "durable retry":
				e.Reservation = &tidev1.StagePlannerReservation{Cents: 17, ReservedAt: e.RequestedAt}
				estimate = 999
			case "conservative local coverage":
				a.Store.ReserveNonExecutorForProject(p, e.ID, 18)
				wantError = true
			case "nonmember reserve":
				a.Store.ReserveNonExecutorForProject(p, "separate-dispatch", 999)
			case "pending usage":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{SourceKind: stageSourceKind, SourceName: s.Name, SourceUID: string(s.UID), DispatchID: e.ID, Lane: "verifier", SourceCostCents: 17}
				wantError = true
			case "missing archive":
				name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-planner-settlements/%x/%x", sha256.Sum256([]byte(s.UID)), sha256.Sum256([]byte(s.Status.PlannerExecution.ID))))
				if err := a.Repository.Storer.RemoveReference(name); err != nil {
					t.Fatal(err)
				}
				wantError = true
			case "missing live reserve":
				e.State = "Running"
				e.JobUID = "uncovered-job"
				e.DispatchStartedAt = &e.RequestedAt
				wantError = true
			case "wrong owner":
				e.OwnerUID = "different-owner"
				wantError = true
			case "Project cost gap":
				p.Status.Budget.CostSpentCents = 35
				wantError = true
			case "expired":
				a.Now = func() time.Time { return time.Unix(4600, 0) }
				wantError = true
			case "worker exceeds remaining":
				a.Now = func() time.Time { return time.Unix(4590, 0) }
				wantError = true
			case "grace exceeds remaining":
				a.Now = func() time.Time { return time.Unix(4530, 0) }
				wantError = true
			case "missing grace":
				a.WorkerGraceSeconds = nil
				wantError = true
			case "clock backwards":
				a.Now = func() time.Time { return time.Unix(999, 0) }
				wantError = true
			case "changed desired policy":
				p.Spec.StageDefaults.Verification.BudgetCents = new(int64(100000))
				p.Spec.StageDefaults.Verification.MaxDuration = &metav1.Duration{Duration: 24 * time.Hour}
				estimate = 18
				wantError = true
			case "missing authority":
				a.Check = nil
				wantError = true
			case "recovering":
				a.Store = NewRecoveringReservationStore()
				wantError = true
			}
			status := *p.Status.DeepCopy()
			if err := api.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			p.Status = status
			if err := api.Status().Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			if err := api.Status().Update(ctx, s); err != nil {
				t.Fatal(err)
			}
			err := a.CheckAdmission(ctx, s, loopID, e.ID, estimate)
			if (err != nil) != wantError {
				t.Fatal("loop financial admission", scenario, err)
			}
			// Only the original window and settled budget are final; a live
			// reservation can be released, and every other refusal stays a failure.
			want := map[string]string{"over budget": "VerificationLoopExhausted", "expired": "VerificationLoopExhausted", "worker exceeds remaining": "VerificationLoopExhausted", "grace exceeds remaining": "VerificationLoopExhausted", "changed desired policy": "VerificationLoopExhausted", "conservative local coverage": "VerificationLoopReserved"}[scenario]
			o, ok := stage.OutcomeOf(err)
			if ok != (want != "") || ok && (o.Reason != want || (o.After == 0) != (want == "VerificationLoopExhausted")) {
				t.Fatal("loop exhaustion outcome", scenario, err)
			}
		})
	}
}

// Fake lists have no Kubernetes resourceVersion. The component reader supplies
// an explicit synthetic version; API/Lease qualification remains separate.
type verificationLoopAccountingReader struct {
	client.Client
	afterList func(context.Context, client.ObjectList) error
}

func (r *verificationLoopAccountingReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := r.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	list.SetResourceVersion("synthetic-loop-inventory")
	if r.afterList != nil {
		return r.afterList(ctx, list)
	}
	return nil
}

func TestVerificationLoopAccountingHoldsLateSourceChange(t *testing.T) {
	a, s, _, loopID := verificationLoopAccountingFixture(t)
	r := a.Reader.(*verificationLoopAccountingReader)
	lists := 0
	fired := false
	r.afterList = func(ctx context.Context, list client.ObjectList) error {
		tasks, ok := list.(*tidev1.TaskList)
		if !ok {
			return nil
		}
		lists++
		if lists != 4 {
			return nil
		}
		fired = true
		task := tasks.Items[0].DeepCopy()
		task.Annotations = map[string]string{"late-source-change": "after-final-inventory"}
		return r.Update(ctx, task)
	}
	view, err := a.Read(context.Background(), s, loopID)
	if !fired || err == nil || view != nil {
		t.Fatal("late source version change escaped financial fence", fired, err)
	}
}

func TestVerificationLoopAccountingHoldsRecoveryAfterAuthority(t *testing.T) {
	a, s, _, loopID := verificationLoopAccountingFixture(t)
	called := false
	a.Check = func(context.Context, *tidev1.Project, *tidev1.Stage) error {
		called = true
		a.Store.recoveryPending.Store(true)
		return nil
	}
	view, err := a.Read(context.Background(), s, loopID)
	if !called || err == nil || view != nil {
		t.Fatal("recovery started during authority check escaped financial hold", called, err)
	}
}

func TestVerificationLoopAccountingHoldsChargedSourceConflict(t *testing.T) {
	for _, fault := range []string{"unacknowledged", "wrong charged amount", "stale local reserve"} {
		t.Run(fault, func(t *testing.T) {
			a, s, p, loopID := verificationLoopAccountingFixture(t)
			e := s.Status.PlannerExecution
			if fault == "unacknowledged" {
				e.Settled, e.SettledCostCents = false, nil
			}
			if fault == "wrong charged amount" {
				e.SettledCostCents = new(int64(8))
			}
			if fault == "stale local reserve" {
				a.Store.ReserveNonExecutorForProject(p, e.ID, 7)
			}
			if err := a.Reader.(client.Client).Status().Update(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			view, err := a.Read(context.Background(), s, loopID)
			if fault == "stale local reserve" {
				if err != nil || view == nil || view.SettledCents != 53 || view.ReservedCents != 0 {
					t.Fatal("paid archive did not replace consumed local reserve", view, err)
				}
			} else if err == nil || view != nil {
				t.Fatal("charge archive waived conflicting current source", fault, err)
			}
		})
	}
}

func TestVerificationLoopAccountingCoversRetainedUnacknowledgedUsage(t *testing.T) {
	for _, publication := range []string{"status output", "native before status"} {
		t.Run(publication, func(t *testing.T) {
			a, s, p, loopID := verificationLoopAccountingFixture(t)
			e := s.Status.VerificationExecution
			archive := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-outcome-settlements/%x/%x", sha256.Sum256([]byte(s.UID)), sha256.Sum256([]byte(e.ID))))
			if err := a.Repository.Storer.RemoveReference(archive); err != nil {
				t.Fatal(err)
			}
			e.Settled, e.SettledCostCents = false, nil
			e.Reservation.Cents = 1
			if publication == "native before status" {
				e.State, e.Output, e.FinishedAt = "Running", nil, nil
			}
			api := a.Reader.(client.Client)
			if err := api.Status().Update(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			p.Status.Budget.CostSpentCents = 36
			if err := api.Status().Update(context.Background(), p); err != nil {
				t.Fatal(err)
			}
			view, err := a.Read(context.Background(), s, loopID)
			if err != nil || view == nil || view.SettledCents != 36 || view.ReservedCents != 17 {
				t.Fatal("known original terminal usage disappeared behind smaller reservation", view, err)
			}
		})
	}
}

func TestVerificationLoopAccountingDoesNotInheritNativeObservation(t *testing.T) {
	a, scope, project, loopID := verificationLoopAccountingFixture(t)
	prepareLiveVerificationLoopMember(t, a, scope, project)
	original := a.Repository
	called := false
	a.Check = func(context.Context, *tidev1.Project, *tidev1.Stage) error {
		called = true
		name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-planner-settlements/%x/%x", sha256.Sum256([]byte(scope.UID)), sha256.Sum256([]byte(scope.Status.PlannerExecution.ID))))
		return original.Storer.RemoveReference(name)
	}
	outerValue, outerErr := stage.ObserveNativeRead(context.Background(), original, func(observed *gogit.Repository) (bool, error) {
		a.Repository = observed
		view, err := a.Read(context.Background(), scope, loopID)
		if !called || err == nil || view != nil {
			t.Fatal("financial authority inherited a stale native observation", called, err)
		}
		return true, nil
	})
	if outerErr == nil || outerValue {
		t.Fatal("outer observation accepted changed native inventory", outerValue, outerErr)
	}
}

// A source that moved to a new version after projection is a race a fresh
// projection resolves; a replaced source is a different object and a failure.
func TestVerificationLoopSourceFenceSeparatesRaceFromReplacement(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns", UID: "project-uid"}}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "s", Namespace: "ns", UID: "stage-uid"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, scope).Build()
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		change func(*tidev1.Stage)
		fails  bool
		race   bool
	}{
		{"unchanged", func(*tidev1.Stage) {}, false, false},
		{"new version", func(s *tidev1.Stage) { s.ResourceVersion = "0" }, true, true},
		{"replaced", func(s *tidev1.Stage) { s.UID = "replacement" }, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var currentProject tidev1.Project
			var currentStage tidev1.Stage
			if err := c.Get(ctx, client.ObjectKeyFromObject(project), &currentProject); err != nil {
				t.Fatal(err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), &currentStage); err != nil {
				t.Fatal(err)
			}
			tc.change(&currentStage)
			err := StageVerificationLoopAccounting{Reader: c}.checkSources(ctx, &stage.ProjectInventory{Project: &currentProject, Stages: []tidev1.Stage{currentStage}})
			o, held := stage.OutcomeOf(err)
			if (err != nil) != tc.fails || held != tc.race || held && o.Reason != "ObservationChanged" {
				t.Fatalf("got %v (race %t)", err, held)
			}
		})
	}
}
