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

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Job identity and output are explicitly synthetic; the retained child Git
// evidence is original. This proves controller composition, not live execution.
func dispatchTerminalSyntheticOutcome(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	r, p, s, api := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	s, job, err := r.dispatchStageOutcome(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC().Truncate(time.Second)
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True", LastTransitionTime: metav1.NewTime(finished)}}
	if err := api.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := input.Provider.Endpoint
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(s.UID), LoopRunID: string(s.UID), AttemptID: s.Status.VerificationExecution.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: finished, Reason: "synthetic verifier failure", Usage: dispatch.Usage{InputTokens: 16, OutputTokens: 4, EstimatedCostCents: 13, EndpointName: endpoint.Name, EndpointDigest: endpoint.Digest, CostSource: "fixed-endpoint"}}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", out.AttemptID, "out.json")
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return r, p, s, job
}

// Capture real dispatch once per starting state. Each recovery still gets
// its own API, on-disk Git repository, Job, reservation and worker output.
// Dispatch fault and live reactivation cases always exercise fresh admission.
var stoppedOutcome, dispatchedOutcome outcomeFixture

type outcomeFixture struct {
	once      sync.Once
	setupTest string
	files     fstest.MapFS
	scope     *tidev1.Stage
	job       *batchv1.Job
}

func terminalSyntheticOutcome(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	return stoppedOutcome.restore(t, dispatchTerminalSyntheticOutcome)
}

func (fixture *outcomeFixture) restore(t *testing.T, prepare func(*testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job)) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	fixture.once.Do(func() {
		// Fatal exits the preparing goroutine and completes Once. Other
		// callers need the name of the test that reported the original fault.
		fixture.setupTest = t.Name()
		seed, _, scope, job := prepare(t)
		files := fstest.MapFS{}
		disk := os.DirFS(seed.WorkspaceRoot)
		err := fs.WalkDir(disk, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || path == "." {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			file := &fstest.MapFile{Mode: info.Mode()}
			if !entry.IsDir() {
				if !info.Mode().IsRegular() {
					return errors.New("unexpected outcome fixture file")
				}
				file.Data, err = fs.ReadFile(disk, path)
				if err != nil {
					return err
				}
			}
			files[path] = file
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fixture.files, fixture.scope, fixture.job = files, scope.DeepCopy(), job.DeepCopy()
	})
	scope, job := fixture.scope, fixture.job
	if scope == nil || scope.Status.VerificationExecution == nil || (job == nil) != (scope.Status.VerificationExecution.JobUID == "") {
		t.Fatalf("outcome fixture unavailable, see setup in %s", fixture.setupTest)
	}
	ctx := context.Background()
	r, p, s, api := configuredSyntheticOutcomeDispatch(t)
	r.WorkspaceRoot = t.TempDir()
	if err := os.CopyFS(r.WorkspaceRoot, fixture.files); err != nil {
		t.Fatal(err)
	}
	if scope.UID != s.UID || !reflect.DeepEqual(scope.Spec, s.Spec) {
		t.Fatal("completion fixture identity changed")
	}
	s.Status = *scope.Status.DeepCopy()
	if err := api.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	var restored *batchv1.Job
	if job != nil {
		restored = job.DeepCopy()
		restored.ResourceVersion = ""
		if err := api.Client.Create(ctx, restored); err != nil {
			t.Fatal(err)
		}
		if err := api.Get(ctx, client.ObjectKeyFromObject(job), restored); err != nil {
			t.Fatal(err)
		}
		if restored.UID != job.UID || !reflect.DeepEqual(restored.Status, job.Status) {
			t.Fatal("original Job changed during restart")
		}
	} else {
		// The reservation-only fixture previously used the plain fake
		// client. Fault tests create and default their own synthetic Jobs.
		r.Client, r.APIReader = api.Client, api.Client
		r.Deps.EndpointAdmission = nil
	}
	admission := budget.StageOutcomeReservationAdmission{Reader: api, Client: api, Store: r.Deps.Reservations, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error {
		return errors.New("restart attempted a new reservation")
	}}
	e := s.Status.VerificationExecution
	if _, err := admission.Reserve(ctx, s, e.Reservation.Cents); err != nil {
		t.Fatal(err)
	}
	if r.Deps.Reservations.ReservedFor(e.ID) != e.Reservation.Cents {
		t.Fatal("original reservation was not restored")
	}
	return r, p, s, restored
}

// A running outcome Job can only be waited on. Its terminal condition arrives
// through the Stage's Owns(Job) watch, so the wait neither writes the Project
// admission Lease nor polls it once a second: a running verifier must not
// starve a sibling's acceptance or a parent's dispatch of that Lease.
func TestStageOutcomeCompletionWaitsOnRunningJobWithoutLease(t *testing.T) {
	t.Parallel()
	r, p, s, job := terminalSyntheticOutcome(t)
	ctx := context.Background()
	out := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	terminal := job.Status
	started := metav1.Now()
	job.Status = batchv1.JobStatus{Active: 1, StartTime: &started}
	if err := r.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	leases := func() map[string]string {
		var list coordinationv1.LeaseList
		if err := r.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
			t.Fatal(err)
		}
		versions := map[string]string{}
		for _, lease := range list.Items {
			versions[lease.Name] = lease.ResourceVersion
		}
		return versions
	}
	before, receipt := leases(), s.Status.VerificationExecution.DeepCopy()
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	result, err := r.Reconcile(ctx, request)
	if err != nil || result.RequeueAfter != stageBoundJobBackstop {
		t.Fatalf("running outcome Job wait: result=%+v err=%v, want the bound Job backstop", result, err)
	}
	if !reflect.DeepEqual(leases(), before) {
		t.Fatal("waiting on a running outcome Job wrote the Project Lease")
	}
	if err := r.Get(ctx, request.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Status.VerificationExecution, receipt) {
		t.Fatal("waiting on a running outcome Job changed its attempt")
	}
	// The terminal Job event resumes the Lease-held completion session.
	job.Status = terminal
	if err := r.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := r.Reconcile(ctx, request); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Get(ctx, request.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	if !s.Status.VerificationExecution.Settled {
		t.Fatal("terminal outcome Job was not settled after the wait")
	}
}

func TestStageOutcomeCompletionWhileDispatchDisabled(t *testing.T) {
	t.Parallel()
	r, p, s, _ := terminalSyntheticOutcome(t)
	ctx := context.Background()
	planner := s.Status.PlannerExecution.DeepCopy()
	spent := p.Status.Budget.CostSpentCents
	r.OutcomeDispatchEnabled = false
	r.Deps.EndpointAdmission.ReadyForDispatch = func() bool { return false }
	meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold new work"})
	if err := r.Status().Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			t.Fatal(err)
		}
		e := s.Status.VerificationExecution
		if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 13 || e.State != stageExecutionFailed || e.Output == nil || p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil {
			t.Fatal("terminal outcome did not settle its exact own charge while new dispatch was held")
		}
		if !reflect.DeepEqual(s.Status.PlannerExecution, planner) || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
			t.Fatal("completion changed planner status or accepted Stage")
		}
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	_, archive, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&archive.Execution, s.Status.VerificationExecution) || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("completion lacked exact archive or retained reservation")
	}
}

func TestStageOutcomeCompletionAfterOriginalLoopExpiry(t *testing.T) {
	t.Parallel()
	r, p, s, _ := terminalSyntheticOutcome(t)
	ctx := context.Background()
	expired := s.Status.VerificationExecution.RequestedAt.Add(24 * time.Hour)
	r.OutcomeNow = func() time.Time { return expired }
	spent := p.Status.Budget.CostSpentCents
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			t.Fatal(err)
		}
		e := s.Status.VerificationExecution
		if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 13 || p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil {
			t.Fatal("original loop expiry blocked or duplicated completion charge")
		}
	}
}

// A provider that reports exhausted credit halts all new Project work until an
// operator resumes it. Only the worker's billing marker on authenticated output
// halts, never provider text, and evidence from a dispatch that started before
// the last resume is stale. The failure settles its own charge either way.
func TestStageOutcomeCompletionHaltsProjectOnBillingExhaustion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		reason   string
		resumed  bool
		wantHalt bool
	}{
		{name: "marked", reason: dispatch.BillingHaltReasonPrefix + " agent-error: Error code: 400", wantHalt: true},
		{name: "provider text only", reason: "agent-error: Your credit balance is too low"},
		{name: "resumed after dispatch", reason: dispatch.BillingHaltReasonPrefix + " agent-error: Error code: 400", resumed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, p, s, _ := terminalSyntheticOutcome(t)
			ctx := context.Background()
			path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var out dispatch.EnvelopeOut
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			out.Reason = c.reason
			if raw, err = json.Marshal(out); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if c.resumed {
				p.Annotations = map[string]string{tidev1.AnnotationBillingResumedAt: s.Status.VerificationExecution.DispatchStartedAt.Add(time.Second).Format(time.RFC3339)}
				if err := r.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			}
			spent := p.Status.Budget.CostSpentCents
			for range 2 {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if e := s.Status.VerificationExecution; !e.Settled || e.State != stageExecutionFailed || p.Status.Budget.CostSpentCents != spent+13 {
				t.Fatal("failed outcome did not settle its exact own charge")
			}
			halt := meta.FindStatusCondition(p.Status.Conditions, tidev1.ConditionBillingHalt)
			if !c.wantHalt {
				if halt != nil {
					t.Fatalf("unmarked or stale evidence halted the Project: %+v", halt)
				}
				return
			}
			if halt == nil || halt.Status != metav1.ConditionTrue || halt.Reason != tidev1.ReasonCreditBalanceTooLow {
				t.Fatalf("billing exhaustion did not halt the Project: %+v", halt)
			}
			for _, want := range []string{s.Status.VerificationExecution.ID, "tide resume " + p.Name + " --namespace " + p.Namespace + " --billing --project-uid " + string(p.UID)} {
				if !strings.Contains(halt.Message, want) {
					t.Fatalf("halt message %q lacks %q", halt.Message, want)
				}
			}
		})
	}
}
