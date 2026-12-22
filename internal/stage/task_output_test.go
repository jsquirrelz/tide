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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func taskOutputFixture(t *testing.T) (TaskOutputWriter, dispatch.EnvelopeOut, string) {
	t.Helper()
	source, dir := plannerArtifactFixture(t)
	_, task := taskAncestryFixture(t)
	stamp := metav1.NewTime(time.Unix(1000, 0).UTC())
	input := tidev1.StageArtifactRef{Path: "task-input.json", Commit: source.BaseCommit, SHA256: strings.Repeat("c", 64), SourceUID: string(task.UID)}
	record, err := NewTaskExecution(task, input, 1, stamp)
	if err != nil {
		t.Fatal(err)
	}
	record.State = plannerRunning
	record.JobUID = "original-job"
	record.DispatchStartedAt = &stamp
	record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: stamp}
	task.Status.StageExecution = record
	out := plannerEnvelopeFixture(t)
	out.TaskUID, out.AttemptID = string(task.UID), record.ID
	out.CompletedAt = time.Unix(1002, 0).UTC()
	out.Usage = dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}
	return TaskOutputWriter{Repository: source.Repository, Task: task, AuthorName: source.AuthorName, AuthorEmail: source.AuthorEmail, CheckCurrent: source.CheckCurrent}, out, dir
}

func TestTaskOutputRetainsOutcomeAndUsage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, out, dir := taskOutputFixture(t)
	before, err := w.Repository.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := RecoverTaskOutput(ctx, w.Repository, w.Task); !errors.Is(err, ErrTaskOutputMissing) {
		t.Fatal("missing receipt was not classified explicitly", err)
	}
	ref, err := w.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	w.Repository, err = gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := ReadTaskOutput(ctx, w.Repository, w.Task, *ref)
	if err != nil || !plannerOutputEqual(t, actual, out) {

		t.Fatal("receipt changed on reopen", err)
	}
	recovered, recoveredOut, err := RecoverTaskOutput(ctx, w.Repository, w.Task)
	if err != nil || !reflect.DeepEqual(ref, recovered) || !plannerOutputEqual(t, out, recoveredOut) {
		t.Fatal("lost status response could not recover receipt", err)
	}
	again, err := w.Persist(ctx, out)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("retry changed receipt", err)
	}
	head, err := w.Repository.Head()
	if err != nil || head.Hash() != before.Hash() {
		t.Fatal("output moved branch", err)
	}
	out.Usage.EstimatedCostCents++
	if _, err := w.Persist(ctx, out); err == nil {
		t.Fatal("same attempt replaced retained usage")
	}
	original, err := ReadTaskOutput(ctx, w.Repository, w.Task, *ref)
	if err != nil || original.Usage.EstimatedCostCents != 37 {
		t.Fatal("collision changed original receipt", err)
	}
}

func TestTaskOutputRejectsInvalidReceipts(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"owner", "attempt", "time", "negative usage", "oversized", "missing dispatch", "changed lineage", "changed digest", "changed source", "authority lost", "terminal reason"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			w, out, _ := taskOutputFixture(t)
			ctx := context.Background()
			ref, err := w.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			read := false
			switch scenario {
			case "terminal reason":
				out.TerminalReason = "invalid"
			case "owner":
				out.TaskUID = "other"
			case "attempt":
				out.AttemptID = "other"
			case "time":
				out.CompletedAt = time.Unix(999, 0)
			case "negative usage":
				out.Usage.InputTokens = -1
			case "oversized":
				out.Result = strings.Repeat("x", plannerOutputMaxBytes)
			case "missing dispatch":
				w.Task.Status.StageExecution.DispatchStartedAt = nil
				read = true
			case "changed lineage":
				w.Task.Status.StageExecution.Input.Commit = strings.Repeat("a", 40)
				read = true
			case "changed digest":
				ref.SHA256 = strings.Repeat("a", 64)
				read = true
			case "changed source":
				ref.SourceUID = "other"
				read = true
			case "authority lost":
				w.CheckCurrent = func(context.Context) error { return context.Canceled }
			}
			if read {
				_, err = ReadTaskOutput(ctx, w.Repository, w.Task, *ref)
			} else {
				_, err = w.Persist(ctx, out)
			}
			if err == nil {
				t.Fatal("invalid receipt accepted")
			}
		})
	}
}

func TestTaskOutputRecoversLostPublicationResponse(t *testing.T) {
	t.Parallel()
	w, out, _ := taskOutputFixture(t)
	ctx := context.Background()
	lost := errors.New("lost post-retention response")
	checks := 0
	w.CheckCurrent = func(context.Context) error {
		checks++
		if checks == 3 {
			return lost
		}
		return nil
	}
	if ref, err := w.Persist(ctx, out); ref != nil || !errors.Is(err, lost) {
		t.Fatal("post-retention interruption not surfaced", err)
	}
	ref, recovered, err := RecoverTaskOutput(ctx, w.Repository, w.Task)
	if err != nil || !plannerOutputEqual(t, recovered, out) {
		t.Fatal("retained output was lost", err)
	}
	again, err := w.Persist(ctx, out)
	if err != nil || !reflect.DeepEqual(ref, again) {
		t.Fatal("retry did not recover exact output", err)
	}
	identity, err := taskOutputScope(w.Task)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Repository.Storer.SetReference(plumbing.NewHashReference(retainedOutputReference(identity), plumbing.NewHash(strings.Repeat("f", 40)))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RecoverTaskOutput(ctx, w.Repository, w.Task); err == nil || errors.Is(err, ErrTaskOutputMissing) {
		t.Fatal("broken retained object was treated as missing evidence", err)
	}
}
