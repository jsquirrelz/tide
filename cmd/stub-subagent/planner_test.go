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

// Package main tests for stub-subagent planner-mode behavior: a planner
// dispatch at any level succeeds with no child declarations and no planning
// markdown, and the executor path is unaffected.
//
// Test names follow the established pattern in main_test.go (stdlib testing,
// no Ginkgo/Gomega). withWorkspaceRoot is re-used from main_test.go (same
// package) for workspace isolation.
package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// makePlannerEnvelope writes an EnvelopeIn JSON suitable for planner-mode
// tests to dir/in.json and returns the path. Role is always "planner"; Level
// and parentName are parameterised so each test can exercise a distinct level.
// Dev is nil — the planner branch must NOT require Dev.TestMode (it branches
// on Role, not on testMode).
func makePlannerEnvelope(t *testing.T, dir, level, parentName string) string {
	t.Helper()
	env := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "planner-test-uid-" + level,
		Role:       "planner",
		Level:      level,
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "stub",
			Model:  "stub",
		},
		Dispatch: &pkgdispatch.DispatchMeta{ParentName: parentName},
		Caps: pkgdispatch.Caps{
			WallClockSeconds: 600,
			Iterations:       20,
		},
		// Dev is intentionally nil — planner dispatch branches on Role, not TestMode.
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal planner envelope: %v", err)
	}
	inPath := filepath.Join(dir, "in.json")
	if err := os.WriteFile(inPath, data, 0o644); err != nil {
		t.Fatalf("write planner in.json: %v", err)
	}
	return inPath
}

// readPlannerOutEnvelope reads and unmarshals the out.json from dir.
func readPlannerOutEnvelope(t *testing.T, dir string) pkgdispatch.EnvelopeOut {
	t.Helper()
	outPath := filepath.Join(dir, "out.json")
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read planner out.json: %v", err)
	}
	var out pkgdispatch.EnvelopeOut
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal planner out.json: %v", err)
	}
	return out
}

// TestPlannerEmitsNoChildren asserts that the stub planner emits zero
// ChildCRDs at every level, including the Stage level the controller
// dispatches.
func TestPlannerEmitsNoChildren(t *testing.T) {
	for _, level := range []string{"stage", "task"} {
		t.Run(level, func(t *testing.T) {
			dir := t.TempDir()
			withWorkspaceRoot(t, dir)

			inPath := makePlannerEnvelope(t, dir, level, "test-parent")
			if code := run(context.Background(), inPath, io.Discard, io.Discard); code != 0 {
				t.Fatalf("planner/%s: want exit 0, got %d", level, code)
			}
			if out := readPlannerOutEnvelope(t, dir); len(out.ChildCRDs) != 0 {
				t.Errorf("planner/%s: ChildCRDs len = %d, want 0", level, len(out.ChildCRDs))
			}
		})
	}
}

// TestPlannerEmitsNoMarkdown asserts a planner dispatch writes no planning
// *.md into the envelope root.
func TestPlannerEmitsNoMarkdown(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)

	inPath := makePlannerEnvelope(t, dir, "stage", "test-parent")
	if code := run(context.Background(), inPath, io.Discard, io.Discard); code != 0 {
		t.Fatalf("planner/stage: want exit 0, got %d", code)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read envelope dir: %v", err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".md" {
			t.Errorf("planner/stage: unexpected planning markdown %q emitted", e.Name())
		}
	}
}

// TestExecutorPathUnchanged asserts that the existing executor dispatch path
// (Role="" or Dev.TestMode="success") is unaffected by the planner branch.
// This is a no-regression guard.
func TestExecutorPathUnchanged(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)

	// Use the existing makeEnvelope helper from main_test.go (same package).
	// Role defaults to "executor"; Dev.TestMode = "success".
	artifactDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	inPath := makeEnvelope(t, dir, "success", []string{artifactDir})

	code := run(context.Background(), inPath, io.Discard, io.Discard)
	if code != 0 {
		t.Fatalf("executor path: want exit 0, got %d", code)
	}

	out := readPlannerOutEnvelope(t, dir)
	if len(out.ChildCRDs) != 0 {
		t.Errorf("executor path: ChildCRDs len = %d, want 0", len(out.ChildCRDs))
	}
	if out.ExitCode != 0 {
		t.Errorf("executor path: ExitCode = %d, want 0", out.ExitCode)
	}
}
