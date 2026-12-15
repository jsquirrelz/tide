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
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func assertRuntimeTaskCheckOutput(t *testing.T, repo *gogit.Repository, task *tidev1.Task, out dispatch.EnvelopeOut) {
	t.Helper()
	for _, scenario := range []string{"valid", "missing usage", "null cost", "duplicate key", "case alias", "trailing", "wrong attempt", "wrong original input", "oversized", "symlink", "cancelled"} {
		t.Run("runtime output/"+scenario, func(t *testing.T) {
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing usage":
				delete(fields, "usage")
			case "null cost":
				fields["usage"].(map[string]any)["estimatedCostCents"] = nil
			case "wrong attempt":
				fields["attemptID"] = "other"
			case "wrong original input":
				fields["stageTaskCheck"].(map[string]any)["inputDigest"] = "other"
			case "oversized":
				fields["result"] = strings.Repeat("x", plannerOutputMaxBytes)
			}
			raw, err = json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "duplicate key" {
				raw = append([]byte(`{"taskUID":"duplicate",`), raw[1:]...)
			}
			if scenario == "case alias" {
				raw = append([]byte(`{"taskUid":"ambiguous",`), raw[1:]...)
			}
			if scenario == "trailing" {
				raw = append(raw, []byte(" {}")...)
			}
			root := t.TempDir()
			file := filepath.Join(root, task.Spec.ProjectRef.UID, "workspace", "envelopes", task.Status.StageCheckExecution.ID, "out.json")
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, raw, 0644); err != nil {
				t.Fatal(err)
			}
			if scenario == "symlink" {
				if err := os.Rename(file, file+".other"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(file+".other", file); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			if scenario == "cancelled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			actual, err := ReadRuntimeTaskCheckOutput(ctx, root, repo, task)
			if scenario == "valid" {
				if err != nil || !plannerOutputEqual(t, actual, out) {
					t.Fatal("runtime check changed", err)
				}
				return
			}
			if err == nil {
				t.Fatal("unsafe runtime check read", scenario)
			}
			invalid := scenario != "symlink" && scenario != "cancelled"
			if errors.Is(err, ErrRuntimeTaskCheckOutputInvalid) != invalid {
				t.Fatal("runtime failure classification", scenario, err)
			}
		})
	}
}
