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
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestOutcomeIntentRetainsInputBeforeOwnReceipt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, artifacts := outcomeStorageFixture(t)
	before := scope.DeepCopy()
	writer := OutcomeIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: artifacts.AuthorName, AuthorEmail: artifacts.AuthorEmail, Check: artifacts.Check}
	got, err := writer.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e := got.Status.VerificationExecution
	if e == nil || e.State != plannerRequested || e.Reservation != nil || e.JobUID != "" || e.DispatchStartedAt != nil || e.Revision != input.Subject.Admission.Key {
		t.Fatal("outcome intention lacks independent unreserved native identity")
	}
	actual, err := ReadOutcomeExecutionInput(ctx, repo, got)
	if err != nil || !reflect.DeepEqual(actual, input) {
		t.Fatal("own receipt appeared before exact input was retained", err)
	}
	if !reflect.DeepEqual(before.Status.PlannerExecution, got.Status.PlannerExecution) || !reflect.DeepEqual(before.Spec, got.Spec) {
		t.Fatal("outcome preparation rewrote authoring or plan")
	}
	rv := got.ResourceVersion
	retry, err := writer.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(9999, 0)))
	if err != nil || retry.ResourceVersion != rv || !reflect.DeepEqual(e, retry.Status.VerificationExecution) {
		t.Fatal("lost-response retry replaced original outcome receipt", err)
	}
	if _, err := writer.Ensure(ctx, retry, input, 2, metav1.Now()); err == nil {
		t.Fatal("unsettled original outcome was replaced")
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(got), got); err != nil {
		t.Fatal(err)
	}
	if got.ResourceVersion != rv {
		t.Fatal("held replacement changed original receipt")
	}
}

// Only the status write is interrupted; the exact retained input must already
// authenticate when that boundary is reached.
type outcomeIntentCutWriter struct {
	client.SubResourceWriter
	repository *gogit.Repository
	after      bool
	failure    error
	writes     int
}

func (w *outcomeIntentCutWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	w.writes++
	if _, err := ReadOutcomeExecutionInput(ctx, w.repository, obj.(*tidev1.Stage)); err != nil {
		return fmt.Errorf("status attempted before input retention: %w", err)
	}
	if w.failure == nil || w.after {
		if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
			return err
		}
	}
	return w.failure
}

func TestOutcomeIntentInterruptedRequestedWrite(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", after), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, scope, input, artifacts := outcomeStorageFixture(t)
			before := scope.Status.DeepCopy()
			lost := errors.New("lost native outcome intent response")
			fault := &outcomeIntentCutWriter{SubResourceWriter: api.Status(), repository: repo, after: after, failure: lost}
			writer := OutcomeIntentWriter{Reader: api, Status: fault, Repository: repo, AuthorName: artifacts.AuthorName, AuthorEmail: artifacts.AuthorEmail, Check: artifacts.Check}
			stamp := metav1.NewTime(time.Unix(1000, 0))
			if _, err := writer.Ensure(ctx, scope, input, 1, stamp); !errors.Is(err, lost) {
				t.Fatal("intent cut did not execute", err)
			}
			fault.failure = nil
			got, err := writer.Ensure(ctx, scope, input, 1, stamp)
			if err != nil {
				t.Fatal(err)
			}
			want := 2
			if after {
				want = 1
			}
			if fault.writes != want || !got.Status.VerificationExecution.RequestedAt.Equal(&stamp) || !reflect.DeepEqual(before.PlannerExecution, got.Status.PlannerExecution) {
				t.Fatal("intent recovery repeated committed write or changed original timestamp/authoring")
			}
			if got.Status.VerificationExecution.Reservation != nil || got.Status.VerificationExecution.JobUID != "" {
				t.Fatal("preparation funded or dispatched a worker")
			}
		})
	}
}

func TestOutcomeIntentReplacementRequiresExactArchiveAndAuthority(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, artifacts := outcomeStorageFixture(t)
	scope.Finalizers = append(scope.Finalizers, "tideproject.k8s/stage-accounting")
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	writer := OutcomeIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: artifacts.AuthorName, AuthorEmail: artifacts.AuthorEmail, Check: artifacts.Check, CheckReplacement: func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }}
	var err error
	scope, err = writer.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	old := scope.Status.VerificationExecution
	old.State, old.FinishedAt, old.Settled, old.SettledCostCents = plannerUnknown, new(metav1.NewTime(time.Unix(2000, 0))), true, new(int64(0))
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	stamp := metav1.NewTime(time.Unix(3000, 0))
	if _, err := writer.Ensure(ctx, scope, input, 2, stamp); err == nil {
		t.Fatal("missing archive allowed old own-slot receipt replacement")
	}
	archive := OutcomeSettlementWriter{Reader: api, Repository: repo, AuthorName: artifacts.AuthorName, AuthorEmail: artifacts.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}
	ref, err := archive.Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	writer.CheckReplacement = nil
	if _, err := writer.Ensure(ctx, scope, input, 2, stamp); err == nil {
		t.Fatal("archive substituted for original stopped-work authority")
	}
	writer.CheckReplacement = func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error {
		return errors.New("original Lease lost")
	}
	if _, err := writer.Ensure(ctx, scope, input, 2, stamp); err == nil {
		t.Fatal("lost original authority allowed replacement")
	}
	writer.CheckReplacement = func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }
	scope.Status.VerificationExecution.SettledCostCents = new(int64(1))
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Ensure(ctx, scope, input, 2, stamp); err == nil {
		t.Fatal("changed exact charge acknowledgement allowed replacement")
	}
	scope.Status.VerificationExecution.SettledCostCents = new(int64(0))
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	got, err := writer.Ensure(ctx, scope, input, 2, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status.VerificationExecution.Attempt != 2 || got.Status.VerificationExecution.Reservation != nil || got.Status.VerificationExecution.Settled || got.Status.VerificationExecution.SettledCostCents != nil {
		t.Fatal("replacement carried historical money into new attempt")
	}
	observedRef, original, err := ReadOutcomeSettlement(ctx, repo, input.Subject.Namespace, input.Subject.Scope.ProjectRef, input.Subject.Stage, old.ID)
	if err != nil || !reflect.DeepEqual(observedRef, ref) || original.Execution.Attempt != 1 || *original.Execution.SettledCostCents != 0 {
		t.Fatal("replacement lost original archived acknowledgement", err)
	}
}

func TestOutcomeIntentRejectsChangedCurrentAuthority(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"missing check", "stale owner", "changed runtime retry", "wrong first counter", "cancelled", "lost Lease", "changed accepted child"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, scope, input, artifacts := outcomeStorageFixture(t)
			writer := OutcomeIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: artifacts.AuthorName, AuthorEmail: artifacts.AuthorEmail, Check: artifacts.Check}
			attempt := int32(1)
			switch name {
			case "missing check":
				writer.Check = nil
			case "stale owner":
				scope.ResourceVersion = "stale"
			case "wrong first counter":
				attempt = 2
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "lost Lease":
				writer.Check = func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error {
					return errors.New("Lease lost")
				}
			case "changed accepted child":
				child := input.Subject.Children[0]
				var task tidev1.Task
				if err := api.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: child.Binding.Scope.Name}, &task); err != nil {
					t.Fatal(err)
				}
				task.Status.StageExecution.JobUID = "changed-original-executor-job"
				if err := api.Status().Update(ctx, &task); err != nil {
					t.Fatal(err)
				}
			case "changed runtime retry":
				var err error
				scope, err = writer.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
				if err != nil {
					t.Fatal(err)
				}
				input.Image = "example.invalid/changed@sha256:" + strings.Repeat("f", 64)
			}
			if _, err := writer.Ensure(ctx, scope, input, attempt, metav1.Now()); err == nil {
				t.Fatal("changed current authority admitted outcome intent")
			}
		})
	}
}
