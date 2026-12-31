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
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestTransportWorkAllowance(t *testing.T) {
	for _, tc := range []struct {
		physical, expired int32
		grant, allowed    bool
	}{
		{3, 3, false, false}, {3, 3, true, true}, {4, 4, true, false}, {4, 3, false, true}, {5, 3, false, true}, {6, 3, true, false}, {3, 0, true, false}, {3, 1, false, true}, {4, 1, true, false},
	} {
		if (activationAllowance(tc.physical, tc.expired, 3, tc.grant) == nil) != tc.allowed {
			t.Errorf("wrong transport accounting %+v", tc)
		}
	}
}
func TestTransportRecoveryProof(t *testing.T) {
	r, api, task, project, _, repo := stageTaskExpiryFixture(t)
	reconcileTaskExpiry(t, r, api, task, 4)
	project.Spec.MaxAttemptsPerTask = 1
	grant := activationGrant(project, task)
	t.Setenv(recoveryAllowlist, grant)
	if requestedActivationRecovery(project, task) {
		t.Fatal("rollout alone must not retry")
	}
	task.Annotations = map[string]string{recoveryRequest: grant}
	if !requestedActivationRecovery(project, task) {
		t.Fatal("operator grant ignored")
	}
	if err := r.transportAllowance(t.Context(), repo, project, task, 1); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"job", "grant", "settlement", "project", "input", "counter"} {
		stale, p := task.DeepCopy(), project.DeepCopy()
		e := stale.Status.StageExecution
		switch change {
		case "job":
			e.JobUID = "other"
		case "grant":
			stale.Annotations[recoveryRequest] = "stale"
		case "settlement":
			e.ActivationExpired = false
		case "project":
			p.Generation++
		case "input":
			e.Input.SHA256 = strings.Repeat("0", 64)
		case "counter":
			e.Attempt++
		}
		if err := r.transportAllowance(t.Context(), repo, p, stale, 1); err == nil {
			t.Fatalf("accepted changed %s", change)
		}
	}
}
func TestTransportSealing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, api, task, p, _, repo := stageTaskExpiryFixture(t)
		in, err := stageadmission.ReadTaskExecutionInput(t.Context(), repo, task)
		if err != nil {
			t.Fatal(err)
		}
		task.Spec = in.Spec
		e := task.Status.StageExecution
		e.JobUID, e.DispatchStartedAt, e.State = "", nil, stageExecutionRequested
		key := []byte(strings.Repeat("k", 32))
		r.Deps.SigningKey = key
		r.Scheme = api.Scheme()
		r.Deps.CredproxyImage, r.Deps.TidePushImage = "proxy:test", "checkout:test"
		j, err := r.buildStageTaskJob(task, p, in, "secret-uid", "workspace")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(45 * time.Second)
		draft := j.DeepCopy()
		stamp, err := sealTaskTransport(key, task, j)
		if err != nil {
			t.Fatal(err)
		}
		if stamp != time.Now().UTC() {
			t.Fatal("wrong dispatch clock")
		}
		time.Sleep(260 * time.Second)
		if err := r.checkStageTaskJobToken(task, in, draft); err == nil {
			t.Fatal("old coverage unexpectedly valid")
		}
		if err := r.checkStageTaskJobToken(task, in, j); err != nil {
			t.Fatal(err)
		}
		if err := verifyActivationCoverage(key, task, j, time.Time{}); err != nil {
			t.Fatal(err)
		}
		j.UID = "existing"
		if _, err := sealTaskTransport(key, task, j); err == nil {
			t.Fatal("refreshed existing Job")
		}
		time.Sleep(41 * time.Second)
		if err := verifyActivationCoverage(key, task, j, time.Time{}); err == nil {
			t.Fatal("late activation allowed")
		}
	})
}
func TestTransportReporting(t *testing.T) {
	b, c, task := stageTaskBindFixture(t)
	bound, job, err := b.Ensure(t.Context(), task)
	if err != nil {
		t.Fatal(err)
	}
	condition := metav1.Condition{Status: metav1.ConditionTrue}
	observeTaskActivation(t.Context(), c, bound, job.Name, string(job.UID), &condition)
	if condition.Reason != "JobSuspended" || condition.Status != metav1.ConditionFalse {
		t.Fatal("suspended execution presented as running")
	}
}

func TestTransportCheckSealing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newStageTaskCheckCompletionFixture(t, false, "running")
		r, task, p := f.r, f.task, f.project
		in, err := stageadmission.ReadTaskCheckExecutionInput(t.Context(), f.repo, task)
		if err != nil {
			t.Fatal(err)
		}
		task.Spec = in.Subject.Spec
		e := task.Status.StageCheckExecution
		e.JobUID, e.DispatchStartedAt, e.State = "", nil, stageExecutionRequested
		key := []byte(strings.Repeat("k", 32))
		r.Deps.SigningKey = key
		r.Scheme = f.api.Scheme()
		r.Deps.CredproxyImage, r.Deps.TidePushImage = "proxy:test", "checkout:test"
		j, err := r.buildStageTaskCheckJob(task, p, in, "secret-uid", "workspace")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(45 * time.Second)
		if _, err := sealTaskTransport(key, task, j); err != nil {
			t.Fatal(err)
		}
		time.Sleep(260 * time.Second)
		if err := r.checkStageTaskCheckJobToken(task, in, j); err != nil {
			t.Fatal(err)
		}
		if err := verifyActivationCoverage(key, task, j, time.Now().Add(time.Second)); err == nil {
			t.Fatal("reset original verifier window")
		}
	})
}

// Recreate three independently archived activation failures. Exercise the
// normal intent writer, including an interrupted response after dispatch 4.
func TestTransportRecoveryThreeReceipts(t *testing.T) {
	ctx := t.Context()
	r, api, task, project, _, repo := stageTaskExpiryFixture(t)
	reconcileTaskExpiry(t, r, api, task, 4)
	project.Spec.MaxAttemptsPerTask = 3
	writer := stageadmission.TaskIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskInput) error { return nil }}
	archive := stageadmission.TaskSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}
	old := task.Status.StageExecution.DeepCopy()
	for n := int32(2); n <= 5; n++ {
		e := task.Status.StageExecution
		source := stageTaskRepairSource(task)
		if source == nil {
			t.Fatal("no retained predecessor")
		}
		in, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
		if err != nil {
			t.Fatal(err)
		}
		in.Version = 4
		in.Repair, err = stageadmission.ReadTaskRepair(ctx, repo, task, *source)
		if err != nil {
			t.Fatal(err)
		}
		if n >= 4 {
			if err := r.transportAllowance(ctx, repo, project, task, 3); err == nil {
				t.Fatal("unrequested recovery")
			}
			grant := activationGrant(project, task)
			t.Setenv(recoveryAllowlist, grant)
			task.Annotations = map[string]string{recoveryRequest: grant}
			if err := api.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := r.transportAllowance(ctx, repo, project, task, 3); err != nil {
				t.Fatal(err)
			}
		}
		stamp := metav1.NewTime(e.FinishedAt.Add(time.Second))
		issued, err := writer.Ensure(ctx, task, in, n, stamp)
		if err != nil {
			t.Fatal(err)
		}
		task = issued
		next := task.Status.StageExecution
		if next.Attempt != n || next.State != stageExecutionRequested || next.JobUID != "" || next.ID == e.ID {
			t.Fatal("replacement was not a fresh request")
		}
		if n >= 4 {
			if requestedActivationRecovery(project, task) {
				t.Fatal("grant replayed")
			}
			again, err := writer.Ensure(ctx, task, in, n, stamp)
			if err != nil || again.Status.StageExecution.ID != next.ID {
				t.Fatal("lost response duplicated recovery", err)
			}
			inventory, err := stageadmission.ReadTaskSettlementInventory(ctx, repo, task.Namespace, *task.Spec.ProjectRef, 10)
			if err != nil || len(inventory.Settlements()) != int(n-1) {
				t.Fatal("lost prior accounting", err)
			}
			if n == 5 {
				return
			}
		}
		// Simulate the now-tested expiry and settlement transitions without
		// creating real Jobs or mutating the immutable predecessor.
		next.JobUID = fmt.Sprintf("expired-%d", n)
		next.Reservation = old.Reservation.DeepCopy()
		next.Reservation.ReservedAt = stamp
		next.DispatchStartedAt = &stamp
		next.ActivationExpired = true
		next.State = stageExecutionUnknown
		next.Settled = true
		next.SettledCostCents = new(int64(0))
		next.FinishedAt = new(metav1.NewTime(stamp.Add(310 * time.Second)))
		if err := api.Status().Update(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Persist(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
}

// Repeat the slowest live binding check at every boundary. Neither lane
// may skip the actual suspended Job check or the final activation check.
func TestTransportSlowBinding(t *testing.T) {
	for _, checker := range []bool{false, true} {
		t.Run(fmt.Sprint(checker), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				seen := 0
				guard := func(_ context.Context, _ *tidev1.Task, _ *tidev1.Project, j *batchv1.Job) error {
					if j.UID != "" {
						seen++
						time.Sleep(94 * time.Second)
					}
					return nil
				}
				if checker {
					b, c, task := stageTaskCheckBindFixture(t)
					b.Check = guard
					got, j, err := b.Ensure(ctx, task)
					if err != nil {
						t.Fatal(err)
					}
					_, err = (stageTaskCheckJobStarter{Reader: c, Writer: c, Check: guard}).Start(ctx, got, j)
					if err != nil {
						t.Fatal(err)
					}
				} else {
					b, c, task := stageTaskBindFixture(t)
					b.Check = guard
					got, j, err := b.Ensure(ctx, task)
					if err != nil {
						t.Fatal(err)
					}
					_, err = (stageTaskJobStarter{Reader: c, Writer: c, Check: guard}).Start(ctx, got, j)
					if err != nil {
						t.Fatal(err)
					}
				}
				if seen != 2 {
					t.Fatalf("got %d full live Job checks", seen)
				}
			})
		})
	}
}
