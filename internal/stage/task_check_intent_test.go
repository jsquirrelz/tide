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
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func assertDurableTaskCheckIntent(t *testing.T, repo *gogit.Repository, original *tidev1.Task, base string) {
	t.Helper()
	t.Run("durable independent intent", func(t *testing.T) {
		ctx := context.Background()
		source, err := ReadTaskExecutionInput(ctx, repo, original)
		if err != nil {
			t.Fatal(err)
		}
		input, err := NewTaskCheckInput(ctx, repo, original, base, source.Provider, source.Image, source.Caps)
		if err != nil {
			t.Fatal(err)
		}
		scheme := runtime.NewScheme()
		if err := tidev1.AddToScheme(scheme); err != nil {
			t.Fatal(err)
		}
		api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(original.DeepCopy()).Build()
		task := original.DeepCopy()
		if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
		assertTaskCheckInputDecoding(t, input)
		assertTaskCheckArtifactRecovery(t, api, repo, task, input)
		lost := errors.New("lost independent intent response")
		status := &taskExecutionStatusFault{SubResourceWriter: api.Status(), lost: lost}
		writer := TaskCheckIntentWriter{Reader: api, Status: status, Repository: repo,
			AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid",
			Check: func(context.Context, *tidev1.Task, *TaskCheckInput) error { return nil }}
		head, err := repo.Head()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Ensure(ctx, task, input, 1, metav1.NewTime(time.Unix(2500, 123))); !errors.Is(err, lost) {
			t.Fatal("lost independent intent result was not exposed", err)
		}
		status.lost = nil
		current, err := writer.Ensure(ctx, task, input, 1, metav1.NewTime(time.Unix(9000, 0)))
		if err != nil || status.writes != 1 {
			t.Fatal("retry did not recover the exact independent intent", err, status.writes)
		}
		e := current.Status.StageCheckExecution
		if e == nil || e.ID == original.Status.StageExecution.ID || e.RequestedAt.Unix() != 2500 || e.Reservation != nil || e.DispatchStartedAt != nil || e.JobUID != "" || e.State != plannerRequested || !reflect.DeepEqual(current.Status.StageExecution, original.Status.StageExecution) {
			t.Fatal("independent intent changed executor or created execution authority")
		}
		stored, err := ReadTaskCheckExecutionInput(ctx, repo, current)
		if err != nil || !reflect.DeepEqual(stored, input) {
			t.Fatal("restart did not recover the immutable independent input", err)
		}
		envelope, err := stored.Envelope(e)
		if err != nil || envelope.StageTaskCheck.ID != e.ID || envelope.StageTaskCheck.ExecutorID != original.Status.StageExecution.ID || envelope.AttemptID != e.ID {
			t.Fatal("durable intent did not render its exact native envelope", err)
		}
		assertTaskCheckPrompt(t, current, stored)
		envelope.Provider.Params["temperature"] = "transport mutation"
		if stored.Provider.Params["temperature"] != "0" {
			t.Fatal("transport mutation changed the saved independent input")
		}
		after, err := repo.Head()
		if err != nil || after.Hash() != head.Hash() {
			t.Fatal("independent intent moved the Project branch", err)
		}
		assertTaskCheckIntentHolds(t, writer, task, current, input)
		assertTaskCheckExecutionLifecycle(t, repo, current)
	})
}

// Incident (local install, 2026-12-25): the checker of a plan's first Task was
// not told what that Task was asked to do. It read the repository's README and
// returned REPAIRABLE for a file that the second Task was to deliver.
func assertTaskCheckPrompt(t *testing.T, task *tidev1.Task, input *TaskCheckInput) {
	t.Helper()
	rebound := func(version int) *dispatch.EnvelopeIn {
		t.Helper()
		copy := *input
		copy.Version = version
		ref := task.Status.StageCheckExecution.Input
		ref.SHA256 = plannerInputDigest(mustTaskCheckInputBytes(t, &copy))
		e, err := NewTaskCheckExecution(task, ref, 1, metav1.NewTime(time.Unix(2500, 0)))
		if err != nil {
			t.Fatal(err)
		}
		envelope, err := copy.Envelope(e)
		if err != nil {
			t.Fatal(err)
		}
		return envelope
	}
	current := rebound(input.Version)
	prompt := current.Prompt
	_, instructions, found := strings.Cut(prompt, "\nTask instructions:\n")
	if !found || instructions != input.Subject.Prompt {
		t.Fatalf("the checker does not get the Task's exact instructions:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Other Tasks deliver the rest") {
		t.Error("the checker is not told what other Tasks deliver")
	}
	// The worker holds the way of checking. Rules in both places contradict each other.
	for _, stale := range []string{"blocker:", string(dispatch.VerdictApproved) + ":"} {
		if strings.Contains(prompt, stale) {
			t.Errorf("the prompt still rules on %q", stale)
		}
	}
	// A check dispatched before an upgrade is compared with its original text and context.
	if got := rebound(1); got.Prompt != "Verify the exact integrated Task output using every retained acceptance check" || got.StageTaskCheck.Criteria != nil {
		t.Errorf("a version 1 check changed to %q", got.Prompt)
	}
	if got := rebound(2); !strings.Contains(got.Prompt, "- blocker: a required behavior, limit or file is missing or wrong.") || !strings.HasSuffix(got.Prompt, instructions) || got.StageTaskCheck.Criteria != nil {
		t.Errorf("a version 2 check changed to %q", got.Prompt)
	}
	criteria := make([]dispatch.StageCheckCriterion, 0, len(input.Subject.ParentPlan.Acceptance))
	for _, item := range input.Subject.ParentPlan.Acceptance {
		criteria = append(criteria, dispatch.StageCheckCriterion{ID: item.ID, Description: item.Description})
	}
	if len(criteria) == 0 || !reflect.DeepEqual(current.StageTaskCheck.Criteria, criteria) {
		t.Errorf("the checker does not get the plan's criteria: %+v", current.StageTaskCheck.Criteria)
	}
}

func assertTaskCheckInputDecoding(t *testing.T, input *TaskCheckInput) {
	t.Helper()
	raw, err := encodeTaskCheckInput(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"valid", "version", "historical ancestry", "executor input", "executor owner", "executor parent", "unsettled", "missing charge", "missing output", "missing Job", "candidate", "base", "image", "caps", "credentials", "duplicate", "trailing", "UTF8", "oversized"} {
		t.Run("decode/"+scenario, func(t *testing.T) {
			copy, err := DecodeTaskCheckInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "version":
				copy.Version++
			case "historical ancestry":
				copy.Subject.Version = 2
			case "executor input":
				copy.Executor.Input.SHA256 = strings.Repeat("f", 64)
			case "executor owner":
				copy.Executor.OwnerUID = "other"
			case "executor parent":
				copy.Executor.Parent.Revision++
			case "unsettled":
				copy.Executor.Settled = false
			case "missing charge":
				copy.Executor.SettledCostCents = nil
			case "missing output":
				copy.Executor.Output = nil
			case "missing Job":
				copy.Executor.JobUID = ""
			case "candidate":
				copy.CandidateCommit = "HEAD"
			case "base":
				copy.BaseCommit = "main"
			case "image":
				copy.Image = "worker:latest"
			case "caps":
				copy.Caps.Iterations = 0
			}
			encoded, err := json.Marshal(copy)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "credentials":
				encoded = append([]byte(`{"signedToken":"fixture-secret",`), encoded[1:]...)
			case "duplicate":
				encoded = append([]byte(`{"version":1,`), encoded[1:]...)
			case "trailing":
				encoded = append(encoded, []byte(` {}`)...)
			case "UTF8":
				encoded = []byte{0xff}
			case "oversized":
				encoded = bytes.Repeat([]byte(" "), plannerInputMaxBytes+1)
			}
			_, err = DecodeTaskCheckInput(encoded)
			if (scenario == "valid") != (err == nil) {
				t.Fatal("independent snapshot decoding", scenario, err)
			}
		})
	}
}

func assertTaskCheckArtifactRecovery(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskCheckInput) {
	t.Helper()
	ctx := context.Background()
	lost := errors.New("lost check input retention response")
	calls := 0
	writer := TaskCheckInputWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid",
		Check: func(_ context.Context, current *tidev1.Task, copy *TaskCheckInput) error {
			calls++
			copy.Provider.Params["temperature"] = "callback mutation"
			current.Status.StageExecution.SettledCostCents = new(int64(999))
			if calls == 3 {
				return lost
			}
			return nil
		}}
	if ref, err := writer.Persist(ctx, task, input); !errors.Is(err, lost) || ref != (tidev1.StageArtifactRef{}) {
		t.Fatal("lost post-retention response was not exposed", ref, err)
	}
	retained, err := repo.Reference(taskCheckInputReference(input.Subject.Task.UID, plannerInputDigest(mustTaskCheckInputBytes(t, input))), false)
	if err != nil {
		t.Fatal("lost response did not leave retained input", err)
	}
	var observed tidev1.Task
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), &observed); err != nil || observed.Status.StageCheckExecution != nil {
		t.Fatal("input retention created independent execution authority", err)
	}
	w, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := gogit.PlainOpen(w.Filesystem.Root())
	if err != nil {
		t.Fatal(err)
	}
	writer.Repository = reopened
	writer.AuthorName = "Changed author configuration"
	ref, err := writer.Persist(ctx, task, input)
	if err != nil || ref.Commit != retained.Hash().String() {
		t.Fatal("reopened input retention failed", err)
	}
	stored, err := ReadTaskCheckInputArtifact(ctx, reopened, input.Subject.Task, ref)
	if err != nil || !reflect.DeepEqual(stored, input) {
		t.Fatal("callback mutation changed retained independent input", err)
	}
	// An input that was retained before an upgrade keeps its version and still
	// matches the one that is built now, until something else differs.
	earlier := *input
	earlier.Version = 1
	if ref, err = writer.Persist(ctx, task, &earlier); err != nil {
		t.Fatal(err)
	}
	if stored, err = ReadTaskCheckInputArtifact(ctx, reopened, input.Subject.Task, ref); err != nil || stored.Version != 1 || !input.MatchesRetained(stored) {
		t.Fatal("an earlier input no longer matches", err)
	}
	if stored.BaseCommit = strings.Repeat("a", 40); input.MatchesRetained(stored) || input.MatchesRetained(nil) {
		t.Fatal("a different input matches")
	}
	for _, scenario := range []string{"hash", "owner", "source", "path", "execution", "commit"} {
		t.Run("artifact/"+scenario, func(t *testing.T) {
			changed, owner := ref, input.Subject.Task
			switch scenario {
			case "hash":
				changed.SHA256 = strings.Repeat("f", 64)
			case "owner":
				owner.Name = "other"
			case "source":
				changed.SourceUID = "other"
			case "path":
				changed.Path = taskInputPath
			case "execution":
				changed.ExecutionID = input.Executor.ID
			case "commit":
				changed.Commit = input.Executor.Input.Commit
			}
			if _, err := ReadTaskCheckInputArtifact(ctx, reopened, owner, changed); err == nil {
				t.Fatal("changed independent input artifact read", scenario)
			}
		})
	}
}

func assertTaskCheckIntentHolds(t *testing.T, writer TaskCheckIntentWriter, original, current *tidev1.Task, input *TaskCheckInput) {
	t.Helper()
	for _, scenario := range []string{"missing authority", "held authority", "wrong counter", "changed input", "stale original", "cancelled"} {
		t.Run("intent/"+scenario, func(t *testing.T) {
			ctx := context.Background()
			copy := writer
			task := current.DeepCopy()
			changed, err := DecodeTaskCheckInput(mustTaskCheckInputBytes(t, input))
			if err != nil {
				t.Fatal(err)
			}
			attempt := int32(1)
			switch scenario {
			case "missing authority":
				copy.Check = nil
			case "held authority":
				copy.Check = func(context.Context, *tidev1.Task, *TaskCheckInput) error { return errors.New("held") }
			case "wrong counter":
				attempt++
			case "changed input":
				changed.Provider.Model = "changed"
			case "stale original":
				task = original.DeepCopy()
				task.Status.StageExecution.JobUID = "other"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if _, err := copy.Ensure(ctx, task, changed, attempt, metav1.NewTime(time.Unix(3000, 0))); err == nil {
				t.Fatal("independent intent bypassed hold", scenario)
			}
		})
	}
}

func mustTaskCheckInputBytes(t *testing.T, input *TaskCheckInput) []byte {
	t.Helper()
	raw, err := encodeTaskCheckInput(input)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertTaskCheckExecutionLifecycle(t *testing.T, repo *gogit.Repository, original *tidev1.Task) {
	t.Helper()
	t.Run("independent receipt transitions", func(t *testing.T) {
		ctx := context.Background()
		scheme := runtime.NewScheme()
		if err := tidev1.AddToScheme(scheme); err != nil {
			t.Fatal(err)
		}
		api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(original.DeepCopy()).Build()
		current := original.DeepCopy()
		if err := api.Get(ctx, client.ObjectKeyFromObject(current), current); err != nil {
			t.Fatal(err)
		}
		status := &taskExecutionStatusFault{SubResourceWriter: api.Status()}
		store := TaskCheckExecutionStore{Reader: api, Status: status, Check: func(_ context.Context, task *tidev1.Task, next *tidev1.StageTaskCheckExecution) error {
			task.Status.StageExecution.SettledCostCents = new(int64(999))
			next.ExecutorJobUID = "callback mutation"
			return nil
		}}
		next := current.Status.StageCheckExecution.DeepCopy()
		next.Reservation = &tidev1.StagePlannerReservation{Cents: 20, ReservedAt: metav1.NewTime(time.Unix(2600, 0))}
		lost := errors.New("lost independent reservation response")
		status.lost = lost
		if _, err := store.Write(ctx, current, next); !errors.Is(err, lost) {
			t.Fatal("reservation response loss not exposed", err)
		}
		status.lost = nil
		current, err := store.Write(ctx, current, next)
		if err != nil || status.writes != 1 {
			t.Fatal("reservation retry changed or rewrote receipt", err)
		}
		next = current.Status.StageCheckExecution.DeepCopy()
		next.DispatchStartedAt = &metav1.Time{Time: time.Unix(2700, 0)}
		current, err = store.Write(ctx, current, next)
		if err != nil {
			t.Fatal(err)
		}
		next = current.Status.StageCheckExecution.DeepCopy()
		next.State, next.JobUID = plannerRunning, "independent-check-job"
		current, err = store.Write(ctx, current, next)
		if err != nil {
			t.Fatal(err)
		}
		for _, scenario := range []string{"running rewind", "reservation", "Job UID", "executor subject", "dispatch time", "changed input"} {
			t.Run(scenario, func(t *testing.T) {
				changed := current.Status.StageCheckExecution.DeepCopy()
				switch scenario {
				case "running rewind":
					changed.State, changed.JobUID = plannerRequested, ""
				case "reservation":
					changed.Reservation.Cents++
				case "Job UID":
					changed.JobUID = "replacement"
				case "executor subject":
					changed.ExecutorJobUID = "replacement"
				case "dispatch time":
					changed.DispatchStartedAt = &metav1.Time{Time: time.Unix(2750, 0)}
				case "changed input":
					changed.Input.SHA256 = strings.Repeat("f", 64)
				}
				if _, err := store.Write(ctx, current, changed); err == nil {
					t.Fatal("independent receipt mutation allowed", scenario)
				}
			})
		}
		next = current.Status.StageCheckExecution.DeepCopy()
		next.State, next.FinishedAt = plannerUnknown, &metav1.Time{Time: time.Unix(2800, 0)}
		current, err = store.Write(ctx, current, next)
		if err != nil {
			t.Fatal(err)
		}
		next = current.Status.StageCheckExecution.DeepCopy()
		next.Settled, next.SettledCostCents = true, new(int64(13))
		current, err = store.Write(ctx, current, next)
		if err != nil || !reflect.DeepEqual(current.Status.StageExecution, original.Status.StageExecution) || current.Status.LoopStatus.CostCents != original.Status.LoopStatus.CostCents {
			t.Fatal("independent acknowledgement changed the executor receipt or ledger", err)
		}
		for _, scenario := range []string{"charged cost", "terminal state", "terminal time", "replacement"} {
			t.Run(scenario, func(t *testing.T) {
				changed := current.Status.StageCheckExecution.DeepCopy()
				switch scenario {
				case "charged cost":
					changed.SettledCostCents = new(int64(14))
				case "terminal state":
					changed.State = plannerFailed
				case "terminal time":
					changed.FinishedAt = &metav1.Time{Time: time.Unix(2801, 0)}
				case "replacement":
					changed, err = NewTaskCheckExecution(current, changed.Input, 2, metav1.NewTime(time.Unix(2900, 0)))
					if err != nil {
						t.Fatal(err)
					}
				}
				if _, err := store.Write(ctx, current, changed); err == nil {
					t.Fatal("terminal independent receipt mutation allowed", scenario)
				}
			})
		}
		held := current.DeepCopy()
		held.Spec.SharedContext = "current admission changed"
		if _, err := ReadTaskCheckExecutionInput(ctx, repo, held); err != nil {
			t.Fatal("new admission change stranded original check input", err)
		}
	})
}
