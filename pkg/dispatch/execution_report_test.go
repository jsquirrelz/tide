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
	"strings"
	"testing"
)

// TestExecutionReportGolden pins the report and the name of the checkpoint
// reference. The worker's tests read the same file.
func TestExecutionReportGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/execution_report_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		TaskUID           string          `json:"taskUID"`
		AttemptID         string          `json:"attemptID"`
		ProgressReference string          `json:"progressReference"`
		EndedBy           []RunEnd        `json:"endedBy"`
		Execution         json.RawMessage `json:"execution"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	if got := TaskProgressReference(golden.TaskUID, golden.AttemptID); got != golden.ProgressReference {
		t.Fatal("checkpoint reference", got)
	}
	for _, end := range golden.EndedBy {
		if !end.Valid() {
			t.Fatal("unknown end", end)
		}
	}
	if len(golden.EndedBy) != 12 {
		t.Fatal("the golden must name every end", len(golden.EndedBy))
	}
	decoder := json.NewDecoder(strings.NewReader(string(golden.Execution)))
	decoder.DisallowUnknownFields()
	var report ExecutionReport
	if err := decoder.Decode(&report); err != nil {
		t.Fatal(err)
	}
	if err := report.Validate(); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if json.Unmarshal(golden.Execution, &want) != nil || json.Unmarshal(encoded, &got) != nil {
		t.Fatal("golden is not JSON")
	}
	wantText, _ := json.Marshal(want)
	gotText, _ := json.Marshal(got)
	if string(wantText) != string(gotText) {
		t.Fatalf("report lost a field:\n%s\n%s", gotText, wantText)
	}
	for name, change := range map[string]func(*ExecutionReport){
		"unknown end":     func(r *ExecutionReport) { r.EndedBy = "tired" },
		"no end":          func(r *ExecutionReport) { r.EndedBy = "" },
		"negative time":   func(r *ExecutionReport) { r.LastRequest.Seconds = -1 },
		"negative rounds": func(r *ExecutionReport) { r.Rounds = -1 },
		"start commit":    func(r *ExecutionReport) { r.StartCommit = "main" },
		"checkpoint":      func(r *ExecutionReport) { r.Checkpoint.Commit = "main" },
		"long problem":    func(r *ExecutionReport) { r.CheckpointProblem = strings.Repeat("x", MaxCheckpointProblemBytes+1) },
	} {
		var changed ExecutionReport
		if err := json.Unmarshal(golden.Execution, &changed); err != nil {
			t.Fatal(err)
		}
		change(&changed)
		if changed.Validate() == nil {
			t.Error("accepted a report with", name)
		}
	}
	if (*ExecutionReport)(nil).Validate() != nil {
		t.Error("a dispatch without a report is valid")
	}
}
