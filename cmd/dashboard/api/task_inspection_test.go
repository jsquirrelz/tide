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

package api

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jsquirrelz/tide/internal/stage"
)

func TestInspectTaskOperatorCommand(t *testing.T) {
	h, _, _, task := stageArtifactFixture(t)
	target, err := stage.PinTaskCheck(task)
	if err != nil {
		t.Fatal(err)
	}
	q := stage.TaskInspection{Namespace: task.Namespace, Task: task.Name, Target: target, OutputSHA256: task.Status.StageCheckExecution.Output.SHA256, Tree: "checked", Source: &stage.SourceRange{Path: "result.txt", Start: 1, End: 1}}
	args := []string{target.UID, q.OutputSHA256}
	var out, log bytes.Buffer
	read := func(sel stage.TaskInspection) error {
		data, err := json.Marshal(sel)
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		log.Reset()
		return InspectTask(t.Context(), h.Client, h.StageWorkspaceRoot, args, bytes.NewReader(data), &out, &log)
	}
	if err := read(q); err != nil {
		t.Fatal(err)
	}
	var got stage.TaskEvidence
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Source == nil || got.Source.Text == "" || !strings.Contains(log.String(), got.Source.Blob) || strings.Contains(log.String(), "result.txt") {
		t.Fatal("missing export or incorrect audit", err)
	}
	for _, mutate := range []func(*stage.TaskInspection){
		func(s *stage.TaskInspection) { s.Tree = "HEAD~1" },
		func(s *stage.TaskInspection) { s.Target.ProjectUID = "../other" },
		func(s *stage.TaskInspection) { s.Target.StageUID = "other" },
		func(s *stage.TaskInspection) { s.Target.Revision++ },
		func(s *stage.TaskInspection) { s.OutputSHA256 = strings.Repeat("1", 64) },
	} {
		bad := q
		mutate(&bad)
		if err := read(bad); err == nil || out.Len() != 0 || log.Len() != 0 {
			t.Fatal("invalid inspection disclosed evidence")
		}
	}
}
