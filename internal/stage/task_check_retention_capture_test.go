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
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// These captures are component fixture evidence, never real worker execution.
// Exclusive writes keep a repeated run from silently replacing an earlier proof.
func retainTaskCheckComponentEvidence(t *testing.T, scenario string, task *tidev1.Task, input *TaskCheckInput, ref *tidev1.StageArtifactRef, record *TaskCheckSettlement) {
	t.Helper()
	directory := os.Getenv("TIDE_STAGE_CHECK_RETENTION_EVIDENCE_DIR")
	if directory == "" {
		return
	}
	switch scenario {
	case "approved", "repairable", "tool failure", "Unknown", "lost output response", "lost archive response", "deleted owner", "executor replacement", "lost publication response", "fractional completion", "unstarted failure":
	default:
		return
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(struct {
		Fixture        string                   `json:"fixture"`
		Scenario       string                   `json:"scenario"`
		WorkerExecuted bool                     `json:"workerExecuted"`
		Reader         string                   `json:"reader"`
		Task           *tidev1.Task             `json:"task"`
		Input          *TaskCheckInput          `json:"input"`
		SettlementRef  *tidev1.StageArtifactRef `json:"settlementRef"`
		Settlement     *TaskCheckSettlement     `json:"settlement"`
	}{"immutable Git check retention", scenario, false, "controller-runtime fake client; synthetic original 37-cent acknowledgement; no Project charge", task, input, ref, record}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(directory, "check-retention-"+strings.ReplaceAll(scenario, " ", "-")+".json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.Write(append(raw, '\n'))
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal(writeErr, closeErr)
	}
}
