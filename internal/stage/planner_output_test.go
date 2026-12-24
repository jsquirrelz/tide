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
)

func plannerOutputFixture(t *testing.T) (PlannerOutputWriter, dispatch.EnvelopeOut, string) {
	t.Helper()
	source, dir := plannerArtifactFixture(t)
	stamp := metav1.NewTime(time.Unix(1000, 0).UTC())
	source.Stage.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: source.ExecutionID, OwnerUID: string(source.Stage.UID), JobUID: "original-job", DispatchStartedAt: &stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: stamp}, Input: tidev1.StageArtifactRef{Commit: source.BaseCommit}}
	writer := PlannerOutputWriter{Repository: source.Repository, Stage: source.Stage, AuthorName: source.AuthorName, AuthorEmail: source.AuthorEmail, CheckCurrent: source.CheckCurrent}
	out := plannerEnvelopeFixture(t)
	out.TaskUID = string(source.Stage.UID)
	out.AttemptID = source.ExecutionID
	out.CompletedAt = time.Unix(1002, 0).UTC()
	out.Usage = dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}
	return writer, out, dir
}

func TestPlannerOutputRetainsOutcomeAndUsage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, out, dir := plannerOutputFixture(t)
	before, err := w.Repository.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := RecoverPlannerOutput(ctx, w.Repository, w.Stage); !errors.Is(err, ErrPlannerOutputMissing) {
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
	actual, err := ReadPlannerOutput(ctx, w.Repository, w.Stage, *ref)
	if err != nil || !plannerOutputEqual(t, actual, out) {

		t.Fatal("receipt changed on reopen", err)
	}
	recovered, recoveredOut, err := RecoverPlannerOutput(ctx, w.Repository, w.Stage)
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
	original, err := ReadPlannerOutput(ctx, w.Repository, w.Stage, *ref)
	if err != nil || original.Usage.EstimatedCostCents != 37 {
		t.Fatal("collision changed original receipt", err)
	}
}

func TestPlannerOutputRejectsInvalidReceipts(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"owner", "attempt", "time", "negative usage", "oversized", "missing dispatch", "changed lineage", "changed digest", "changed source", "authority lost"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			w, out, _ := plannerOutputFixture(t)
			ctx := context.Background()
			ref, err := w.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			read := false
			switch scenario {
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
				w.Stage.Status.PlannerExecution.DispatchStartedAt = nil
				read = true
			case "changed lineage":
				w.Stage.Status.PlannerExecution.Input.Commit = strings.Repeat("a", 40)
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
				_, err = ReadPlannerOutput(ctx, w.Repository, w.Stage, *ref)
			} else {
				_, err = w.Persist(ctx, out)
			}
			if err == nil {
				t.Fatal("invalid receipt accepted")
			}
		})
	}
}

func plannerOutputEqual(t *testing.T, a, b dispatch.EnvelopeOut) bool {
	t.Helper()
	first, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(first, second)
}
