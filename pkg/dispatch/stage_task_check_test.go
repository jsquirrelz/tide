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

package dispatch

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// This shared wire fixture was captured from actual native check Jobs in the
// isolated Kind worker proof. Their original executor inputs are synthetic.
func TestStageTaskCheckNativeWire(t *testing.T) {
	raw, err := os.ReadFile("testdata/stage_task_check_wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]struct {
		Input  EnvelopeIn  `json:"input"`
		Output EnvelopeOut `json:"output"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	var untyped map[string]map[string]map[string]any
	if err := json.Unmarshal(raw, &untyped); err != nil {
		t.Fatal(err)
	}
	for name, fixture := range cases {
		t.Run(name, func(t *testing.T) {
			in, out := fixture.Input, fixture.Output
			if in.StageTaskCheck == nil || out.StageTaskCheck == nil || !reflect.DeepEqual(*in.StageTaskCheck, out.StageTaskCheck.StageTaskCheckContext) || out.TaskUID != in.TaskUID || out.AttemptID != in.StageTaskCheck.ID || out.Git == nil || out.Git.HeadSHA != out.StageTaskCheck.CheckedCommit {
				t.Fatal("native output lost exact input/checkpoint identity")
			}
			if name == "positive" && out.Verdict.Verdict != VerdictApproved || name == "negative" && (out.Verdict.Verdict != VerdictRepairable || out.StageTaskCheck.IntegrationGateResult.ExitCode != 7) {
				t.Fatal("native wire lost command-dominance verdict")
			}
			encoded, err := json.Marshal(out.StageTaskCheck)
			if err != nil {
				t.Fatal(err)
			}
			var got any
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, untyped[name]["output"]["stageTaskCheck"]) {
				t.Fatal("Go encoding dropped or renamed native check evidence")
			}
		})
	}
}
