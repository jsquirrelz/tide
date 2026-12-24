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
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestSuppliedOutcomePlanProvenance(t *testing.T) {
	t.Parallel()
	subject := outcomeCheckInputFixture(t).Subject
	for _, fault := range []string{"valid", "foreign", "mixed", "execution", "missing replacement", "unexpected replacement"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			s := *subject
			plan := subject.Scope.PriorPlan.DeepCopy()
			s.Scope.PriorPlan = plan
			for _, ref := range []*tidev1.StageArtifactRef{&plan.Artifact, &plan.ChildrenManifest} {
				ref.SourceUID = s.Scope.ProjectRef.UID
				ref.ExecutionID = ""
			}
			plan.Revision = 1
			switch fault {
			case "foreign":
				plan.Artifact.SourceUID = "unrelated"
			case "mixed":
				plan.ChildrenManifest.SourceUID = s.Stage.UID
			case "execution":
				plan.Artifact.ExecutionID = "worker"
			case "missing replacement":
				plan.Revision = 2
			case "unexpected replacement":
				s.Replacement = plan.Artifact.DeepCopy()
			}
			s.Admission.Artifact = plan.Artifact
			s.Admission.Manifest = plan.ChildrenManifest
			s.Admission.Key.Revision = plan.Revision
			if err := validateOutcomePlan(&s); (err == nil) != (fault == "valid") {
				t.Fatalf("supplied plan %s: %v", fault, err)
			}
		})
	}
}

func TestOutcomeCheckInputCompositionPreservesFreshBytesAndCanonicalIdentity(t *testing.T) {
	t.Parallel()
	input := outcomeCheckInputFixture(t)
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		t.Fatal(err)
	}
	alias := bytesReplace(raw, `"version":1`, `"Version":1`)
	badType := bytesReplace(alias, `"image":"`, `"image":false,"ignoredImage":"`)
	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			for range 4 {
				got, err := DecodeOutcomeCheckInput(raw)
				if err != nil || !reflect.DeepEqual(input, got) {
					failures <- fmt.Errorf("fresh input changed: %v", err)
					return
				}
				encoded, err := encodeOutcomeCheckInput(got)
				if err != nil || !bytes.Equal(raw, encoded) {
					failures <- fmt.Errorf("canonical input identity changed: %v", err)
					return
				}
				if got, err := DecodeOutcomeCheckInput(alias); err == nil || got != nil {
					failures <- errors.New("fresh alias reused prior acceptance")
					return
				}
				if got, err := DecodeOutcomeCheckInput(badType); err == nil || got != nil || !strings.Contains(err.Error(), "cannot unmarshal bool") {
					failures <- fmt.Errorf("typed error no longer precedes alias: %v", err)
					return
				}
			}
		})
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
}

func outcomeCheckInputFixture(t *testing.T) *OutcomeCheckInput {
	t.Helper()
	api, repo, _, scope, tasks := outcomeSubjectFixture(t)
	subject, err := ReadOutcomeSubject(context.Background(), api, repo, scope)
	if err != nil {
		t.Fatal(err)
	}
	check, err := ReadTaskCheckExecutionInput(context.Background(), repo, tasks[0])
	if err != nil {
		t.Fatal(err)
	}
	return &OutcomeCheckInput{Version: 1, Subject: subject, Provider: check.Provider, Image: check.Image, Caps: check.Caps}
}

func TestOutcomeCheckInputStrictSnapshot(t *testing.T) {
	t.Parallel()
	input := outcomeCheckInputFixture(t)
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		t.Fatal(err)
	}
	copy, err := DecodeOutcomeCheckInput(raw)
	if err != nil || !reflect.DeepEqual(input, copy) {
		t.Fatal("bounded input changed on decoding", err)
	}
	copy.Subject.Scope.Goal = "changed"
	if reflect.DeepEqual(input, copy) {
		t.Fatal("decoded input aliases the original")
	}
	for _, scenario := range []string{"unknown field", "duplicate field", "trailing JSON", "invalid UTF-8", "oversized", "version", "unsealed revision", "policy change", "missing ancestry", "cyclic ancestry", "wrong child revision", "missing acceptance", "duplicate child", "empty implicit work", "unpinned image", "unbounded caps", "credential injection"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			current, err := DecodeOutcomeCheckInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			candidate := raw
			switch scenario {
			case "unknown field":
				candidate = append([]byte(`{"unknown":true,`), raw[1:]...)
			case "credential injection":
				candidate = append([]byte(`{"signedToken":"not-permitted",`), raw[1:]...)
			case "duplicate field":
				candidate = append([]byte(`{"version":1,`), raw[1:]...)
			case "trailing JSON":
				candidate = append(append([]byte{}, raw...), []byte(` {}`)...)
			case "invalid UTF-8":
				candidate = []byte{0xff}
			case "oversized":
				candidate = bytes.Repeat([]byte(" "), plannerInputMaxBytes+1)
			case "version":
				current.Version++
			case "unsealed revision":
				current.Subject.Admission.Seal = ""
			case "policy change":
				current.Subject.Policy.Policy.Verification.Commands = new([]string{"false"})
			case "missing ancestry":
				current.Subject.Ancestry = nil
			case "cyclic ancestry":
				current.Subject.Ancestry[0].Parent = current.Subject.Stage
			case "wrong child revision":
				current.Subject.Children[0].Binding.Revision++
			case "missing acceptance":
				current.Subject.Children[0].Acceptance.ExecutionID = ""
			case "duplicate child":
				current.Subject.Children[1] = current.Subject.Children[0]
			case "empty implicit work":
				current.Subject.Children = []OutcomeChild{}
			case "unpinned image":
				current.Image = "worker:latest"
			case "unbounded caps":
				current.Caps.WallClockSeconds = 0
			}
			if bytes.Equal(candidate, raw) {
				candidate, err = json.Marshal(current)
				if err != nil {
					t.Fatal(err)
				}
			}
			if decoded, err := DecodeOutcomeCheckInput(candidate); err == nil || decoded != nil {
				t.Fatalf("%s supplied a valid outcome snapshot", scenario)
			}
		})
	}
}

func TestOutcomeCheckEnvelopeBindsIndependentStageRuntime(t *testing.T) {
	t.Parallel()
	input := outcomeCheckInputFixture(t)
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		t.Fatal(err)
	}
	ref := tidev1.StageArtifactRef{Path: "stage-outcome-input.json", Commit: strings.Repeat("b", 40), SHA256: plannerInputDigest(raw), SourceUID: input.Subject.Stage.UID}
	e, err := NewOutcomeExecution(outcomeSubjectStage(input.Subject), ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := input.Envelope(e)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Role != "verifier" || envelope.Level != "stage" || envelope.TaskUID != input.Subject.Stage.UID || envelope.AttemptID != e.ID || envelope.StageOutcomeCheck == nil || envelope.StageOutcomeCheck.InputDigest != ref.SHA256 || envelope.StageTaskCheck != nil || envelope.SignedToken != "" || envelope.IsRepoWriteCapable() {
		t.Fatal("Stage check envelope lost independent read-only identity")
	}
	saved, err := canonicalJSON(input.Subject)
	if err != nil || !bytes.Equal(envelope.StageOutcomeCheck.Subject, saved) {
		t.Fatal("Stage check envelope changed its exact subject", err)
	}
	for _, scenario := range []string{"foreign owner", "input hash", "revision"} {
		t.Run(scenario, func(t *testing.T) {
			e := e.DeepCopy()
			switch scenario {
			case "foreign owner":
				e.OwnerUID = "foreign-stage"
			case "input hash":
				e.Input.SHA256 = strings.Repeat("f", 64)
			case "revision":
				e.Revision.PlanDigest = strings.Repeat("e", 64)
			}
			if _, err := input.Envelope(e); err == nil {
				t.Fatal("changed binding supplied a check envelope")
			}
		})
	}
	golden, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden = append(golden, '\n')
	path := "../../pkg/dispatch/testdata/stage_outcome_check_wire.json"
	if os.Getenv("TIDE_UPDATE_OUTCOME_WIRE_GOLDEN") == "1" {
		if err := os.WriteFile(path, golden, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, golden) {
		t.Fatal("Go-emitted Stage outcome wire golden differs", err)
	}
}
