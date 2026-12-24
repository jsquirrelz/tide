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
)

func TestRuntimePlannerOutputReader(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"valid", "wrong attempt", "missing usage", "null cost", "oversized", "symlink", "directory symlink", "traversal", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			w, out, _ := plannerOutputFixture(t)
			root := t.TempDir()
			path := filepath.Join(root, w.Stage.Spec.ProjectRef.UID, "workspace", "envelopes", string(w.Stage.UID)+"-"+w.Stage.Status.PlannerExecution.ID, "out.json")
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if scenario == "wrong attempt" {
				out.AttemptID = "other"
			}
			if scenario == "oversized" {
				out.Result = strings.Repeat("x", plannerOutputMaxBytes)
			}
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing usage" || scenario == "null cost" {
				var fields map[string]any
				if err := json.Unmarshal(raw, &fields); err != nil {
					t.Fatal(err)
				}
				if scenario == "missing usage" {
					delete(fields, "usage")
				} else {
					fields["usage"].(map[string]any)["estimatedCostCents"] = nil
				}
				raw, err = json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, raw, 0644); err != nil {
				t.Fatal(err)
			}
			if scenario == "symlink" {
				target := path + ".other"
				if err := os.Rename(path, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "directory symlink" {
				directory := filepath.Dir(path)
				target := directory + ".other"
				if err := os.Rename(directory, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, directory); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "traversal" {
				w.Stage.Spec.ProjectRef.UID = "../outside"
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "cancelled" {
				cancel()
			}
			actual, err := ReadRuntimePlannerOutput(ctx, root, w.Stage)
			invalid := scenario == "wrong attempt" || scenario == "missing usage" || scenario == "null cost" || scenario == "oversized"
			if errors.Is(err, ErrRuntimePlannerOutputInvalid) != invalid {
				t.Fatalf("wrong runtime failure classification: %v", err)
			}
			if scenario == "valid" {
				if err != nil || !plannerOutputEqual(t, out, actual) {
					t.Fatal("runtime output changed", err)
				}
			} else if err == nil {
				t.Fatal("unsafe runtime output accepted")
			}
		})
	}
}
