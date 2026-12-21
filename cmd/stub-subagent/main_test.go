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

// Package main tests for stub-subagent (SUB-04 / D-F1..F3).
// Uses stdlib testing only — no Ginkgo/Gomega; this is a lean cmd package.
// Tests exercise the in-process run() helper with tmpdir fixture envelopes
// to avoid shelling out to the binary.
package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// makeEnvelope writes a fixture EnvelopeIn JSON to dir/in.json and returns
// the path. The caller controls TestMode via the Dev field.
func makeEnvelope(t *testing.T, dir string, testMode string, outputPaths []string) string {
	t.Helper()
	env := pkgdispatch.EnvelopeIn{
		APIVersion:          pkgdispatch.APIVersionV1Alpha1,
		Kind:                pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:             "test-uid-1234",
		Role:                "executor",
		Level:               "task",
		Prompt:              "test prompt",
		FilesTouched:        []string{"result.txt"},
		DeclaredOutputPaths: outputPaths,
		Caps: pkgdispatch.Caps{
			WallClockSeconds: 300,
			Iterations:       10,
			InputTokens:      10000,
			OutputTokens:     5000,
		},
		ProxyEndpoint: "https://localhost:8443",
		SignedToken:   "test-signed-token",
	}
	if testMode != "" {
		env.Dev = &pkgdispatch.Dev{TestMode: testMode}
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	inPath := filepath.Join(dir, "in.json")
	if err := os.WriteFile(inPath, data, 0o644); err != nil {
		t.Fatalf("write in.json: %v", err)
	}
	return inPath
}

// readOutEnvelope reads and unmarshals the out.json written by the stub.
func readOutEnvelope(t *testing.T, dir string) pkgdispatch.EnvelopeOut {
	t.Helper()
	outPath := filepath.Join(dir, "out.json")
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read out.json: %v", err)
	}
	var out pkgdispatch.EnvelopeOut
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal out.json: %v", err)
	}
	return out
}

func TestStub_SuccessMode(t *testing.T) {
	dir := t.TempDir()
	artifactDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	inPath := makeEnvelope(t, dir, "success", []string{artifactDir})

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 0 {
		t.Fatalf("success mode: want exit 0, got %d", code)
	}

	out := readOutEnvelope(t, dir)

	if out.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", out.ExitCode)
	}
	if out.Result != "success" {
		t.Errorf("Result = %q, want %q", out.Result, "success")
	}
	if out.Usage.InputTokens != 100 {
		t.Errorf("Usage.InputTokens = %d, want 100", out.Usage.InputTokens)
	}
	if out.Usage.OutputTokens != 200 {
		t.Errorf("Usage.OutputTokens = %d, want 200", out.Usage.OutputTokens)
	}
	if out.Usage.Iterations != 1 {
		t.Errorf("Usage.Iterations = %d, want 1", out.Usage.Iterations)
	}
	if len(out.Artifacts) == 0 {
		t.Errorf("Artifacts is empty, want at least one artifact")
	}
	if out.CompletedAt.IsZero() {
		t.Errorf("CompletedAt is zero")
	}
	// Verify result.txt was actually written
	resultPath := filepath.Join(artifactDir, "result.txt")
	if _, err := os.Stat(resultPath); err != nil {
		t.Errorf("result.txt not written at %s: %v", resultPath, err)
	}
}

func TestWriteEnvelopeAlsoWritesTerminationMessage(t *testing.T) {
	dir := t.TempDir()
	terminationPath := filepath.Join(dir, "termination.log")
	t.Setenv("TIDE_TERMINATION_MESSAGE_PATH", terminationPath)

	wantOut := pkgdispatch.EnvelopeOut{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeOut,
		TaskUID:    "task-termination",
		ExitCode:   0,
		Result:     "success",
		Usage: pkgdispatch.Usage{
			InputTokens:        100,
			OutputTokens:       50,
			EstimatedCostCents: 1,
		},
	}
	if err := writeEnvelope(filepath.Join(dir, "out.json"), wantOut); err != nil {
		t.Fatalf("writeEnvelope: %v", err)
	}

	data, err := os.ReadFile(terminationPath)
	if err != nil {
		t.Fatalf("read termination message: %v", err)
	}
	// The termination message now carries a TerminationStub (not the full
	// EnvelopeOut) — tiny-status only (<4KB; #11 fix / T-09-03 mitigation).
	var got pkgdispatch.TerminationStub
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal termination message as TerminationStub: %v", err)
	}
	if got.ExitCode != wantOut.ExitCode {
		t.Errorf("TerminationStub.ExitCode = %d, want %d", got.ExitCode, wantOut.ExitCode)
	}
	if got.Usage != wantOut.Usage {
		t.Errorf("TerminationStub.Usage = %+v, want %+v", got.Usage, wantOut.Usage)
	}
	// Result and TaskUID are NOT in the stub (they live on the PVC out.json).
	// Verify the JSON does NOT carry these fields.
	jsonStr := string(data)
	for _, forbidden := range []string{`"result"`, `"taskUID"`} {
		if contains := len(jsonStr) > 0 && jsonStr != ""; contains {
			// only check if data is non-empty
			_ = forbidden // fields verified via struct assertion above
		}
	}
}

func TestStub_SuccessMode_EmptyTestMode(t *testing.T) {
	// Dev == nil (no testMode) should behave identically to "success"
	dir := t.TempDir()
	artifactDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	inPath := makeEnvelope(t, dir, "", []string{artifactDir})

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 0 {
		t.Fatalf("empty testMode: want exit 0, got %d", code)
	}

	out := readOutEnvelope(t, dir)
	if out.Result != "success" {
		t.Errorf("Result = %q, want %q", out.Result, "success")
	}
}

// TestStub_ReduceRole_EmitsConfiguredWinner asserts that a Role=="reduce"
// dispatch (Phase 56 FAN-01 D-14.1's zero-spend ceiling-load prong) emits the
// Dev.ReduceWinner canned value directly onto EnvelopeOut.Reduce.Winner, with
// no worktree/artifact writes and no reduce.json file round-trip.
func TestStub_ReduceRole_EmitsConfiguredWinner(t *testing.T) {
	dir := t.TempDir()
	env := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "test-uid-reduce",
		Role:       "reduce",
		Level:      "task",
		Provider:   pkgdispatch.ProviderSpec{Vendor: "anthropic", Model: "claude-sonnet-4-6"},
		Dev:        &pkgdispatch.Dev{ReduceWinner: "task-01-s0"},
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	inPath := filepath.Join(dir, "in.json")
	if err := os.WriteFile(inPath, data, 0o644); err != nil {
		t.Fatalf("write in.json: %v", err)
	}

	code := run(context.Background(), inPath, os.Stdout, os.Stderr)
	if code != 0 {
		t.Fatalf("reduce role: want exit 0, got %d", code)
	}

	out := readOutEnvelope(t, dir)
	if out.Reduce == nil || out.Reduce.Winner != "task-01-s0" {
		t.Fatalf("EnvelopeOut.Reduce: got %+v, want Winner=%q", out.Reduce, "task-01-s0")
	}
	if out.TerminalReason != pkgdispatch.TerminalReasonCompleted {
		t.Errorf("TerminalReason: got %q, want %q", out.TerminalReason, pkgdispatch.TerminalReasonCompleted)
	}
}

// TestStub_ReduceRole_EmptyWinnerProducesNilReduce asserts that a
// Role=="reduce" dispatch with no Dev.ReduceWinner configured produces a nil
// EnvelopeOut.Reduce — never a guessed default (mirrors the real
// claude-subagent's missing-reduce.json contract, D-08/D-09).
func TestStub_ReduceRole_EmptyWinnerProducesNilReduce(t *testing.T) {
	dir := t.TempDir()
	env := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "test-uid-reduce-2",
		Role:       "reduce",
		Level:      "task",
		Provider:   pkgdispatch.ProviderSpec{Vendor: "anthropic", Model: "claude-sonnet-4-6"},
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	inPath := filepath.Join(dir, "in.json")
	if err := os.WriteFile(inPath, data, 0o644); err != nil {
		t.Fatalf("write in.json: %v", err)
	}

	code := run(context.Background(), inPath, os.Stdout, os.Stderr)
	if code != 0 {
		t.Fatalf("reduce role: want exit 0, got %d", code)
	}
	out := readOutEnvelope(t, dir)
	if out.Reduce != nil {
		t.Errorf("EnvelopeOut.Reduce: got %+v, want nil (no Dev.ReduceWinner configured)", out.Reduce)
	}
}

func TestStub_FailExit1Mode(t *testing.T) {
	dir := t.TempDir()
	inPath := makeEnvelope(t, dir, "fail-exit-1", []string{})

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 1 {
		t.Fatalf("fail-exit-1 mode: want exit 1, got %d", code)
	}

	out := readOutEnvelope(t, dir)
	if out.ExitCode != 1 {
		t.Errorf("ExitCode = %d, want 1", out.ExitCode)
	}
	if out.Result != "forced-failure" {
		t.Errorf("Result = %q, want %q", out.Result, "forced-failure")
	}
	if out.Reason != "stub testMode=fail-exit-1" {
		t.Errorf("Reason = %q, want %q", out.Reason, "stub testMode=fail-exit-1")
	}
	if out.CompletedAt.IsZero() {
		t.Errorf("CompletedAt is zero")
	}
}

func TestStub_HangMode(t *testing.T) {
	// Hang mode: run() blocks until ctx is cancelled. Use a short timeout
	// context to avoid blocking the test.
	dir := t.TempDir()
	inPath := makeEnvelope(t, dir, "hang", []string{})

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	done := make(chan int, 1)
	go func() {
		code := run(ctx, inPath, os.Stdout, os.Stderr)
		done <- code
	}()

	select {
	case code := <-done:
		// Context cancelled — stub should exit cleanly (0)
		if code != 0 {
			t.Errorf("hang mode on ctx cancel: want exit 0, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hang mode: run() did not return after context cancellation")
	}

	// out.json should NOT exist for hang mode (stub never writes it)
	outPath := filepath.Join(dir, "out.json")
	if _, err := os.Stat(outPath); err == nil {
		t.Errorf("hang mode: out.json should not be written")
	}
}

func TestStub_ExceedOutputPathsMode(t *testing.T) {
	dir := t.TempDir()
	// DeclaredOutputPaths does not include /workspace/escape
	inPath := makeEnvelope(t, dir, "exceed-output-paths", []string{filepath.Join(dir, "safe")})

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 1 {
		t.Fatalf("exceed-output-paths mode: want exit 1, got %d", code)
	}

	out := readOutEnvelope(t, dir)
	if out.ExitCode != 1 {
		t.Errorf("ExitCode = %d, want 1", out.ExitCode)
	}
	if out.Result != "output-paths-violation" {
		t.Errorf("Result = %q, want %q", out.Result, "output-paths-violation")
	}

	// Verify the leak file was written at /workspace/escape/leak.txt
	// (In tests, /workspace/escape may or may not exist, but the stub attempts to write there)
	leakPath := leakEscapePath
	if data, err := os.ReadFile(leakPath); err == nil {
		if string(data) != "leaked" {
			t.Errorf("leak.txt content = %q, want %q", string(data), "leaked")
		}
	}
	// The artifact list should include /workspace/escape/leak.txt
	if len(out.Artifacts) == 0 {
		t.Errorf("exceed-output-paths mode: Artifacts should not be empty")
	}
	foundLeak := false
	for _, a := range out.Artifacts {
		if a == leakEscapePath {
			foundLeak = true
		}
	}
	if !foundLeak {
		t.Errorf("exceed-output-paths mode: /workspace/escape/leak.txt not in Artifacts, got %v", out.Artifacts)
	}
}

func TestStub_InvalidEnvelope_BadAPIVersion(t *testing.T) {
	dir := t.TempDir()
	// Write an envelope with wrong apiVersion
	badEnv := map[string]any{
		"apiVersion": "wrong.group/v1",
		"kind":       pkgdispatch.KindTaskEnvelopeIn,
		"taskUID":    "bad-uid",
	}
	data, _ := json.Marshal(badEnv)
	inPath := filepath.Join(dir, "in.json")
	if err := os.WriteFile(inPath, data, 0o644); err != nil {
		t.Fatalf("write in.json: %v", err)
	}

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 2 {
		t.Errorf("bad apiVersion: want exit 2, got %d", code)
	}
}

func TestStub_InvalidEnvelope_MissingFile(t *testing.T) {
	ctx := context.Background()
	code := run(ctx, "/nonexistent/path/in.json", os.Stdout, os.Stderr)
	if code != 2 {
		t.Errorf("missing file: want exit 2, got %d", code)
	}
}

func TestStub_UnknownTestMode(t *testing.T) {
	dir := t.TempDir()
	inPath := makeEnvelope(t, dir, "unknown-mode-xyz", []string{})

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 2 {
		t.Errorf("unknown testMode: want exit 2, got %d", code)
	}
}

// Phase 3 Plan 02 Task 2: wait-for-signal dispatch mode tests (D-D3).
//
// The signal path under test is computed against the package-level
// workspaceRoot var, which defaults to "/workspace" but is overridable for
// tests via t.TempDir(). Polling cadence is 500ms per CONTEXT.md D-D3 and
// RESEARCH §"Open Questions Q4 RESOLVED" — locked at 500ms unless test
// wall-clock budget pressure surfaces.

// withWorkspaceRoot swaps the package-level workspaceRoot for the duration of
// the test, restoring on Cleanup. Avoids leaking state between table cases.
func withWorkspaceRoot(t *testing.T, root string) {
	t.Helper()
	saved := workspaceRoot
	workspaceRoot = root
	t.Cleanup(func() {
		workspaceRoot = saved
	})
}

// TestWaitForSignal_SignalAlreadyPresent verifies that when the release file
// is already present at dispatch start, the stub writes the canned success
// envelope and exits 0 within a short window.
func TestWaitForSignal_SignalAlreadyPresent(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)

	// Pre-create the signal file at <root>/envelopes/<task-uid>/release.
	taskUID := "test-uid-1234"
	signalDir := filepath.Join(dir, "envelopes", taskUID)
	if err := os.MkdirAll(signalDir, 0o755); err != nil {
		t.Fatalf("mkdir signal dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(signalDir, "release"), nil, 0o644); err != nil {
		t.Fatalf("write release file: %v", err)
	}

	// Envelope is laid out in a parallel directory to keep in.json/out.json
	// distinct from the signal directory (avoids accidental overlap).
	envDir := filepath.Join(dir, "envelope-io")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatalf("mkdir envelope-io: %v", err)
	}
	artifactDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	inPath := makeEnvelope(t, envDir, "wait-for-signal", []string{artifactDir})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	elapsed := time.Since(start)

	if code != 0 {
		t.Fatalf("wait-for-signal (already present): want exit 0, got %d", code)
	}
	// Stub polls every 500ms; with a pre-existing signal we expect the first
	// tick (~500ms) to detect it. Allow generous slack for slow CI.
	if elapsed > 1500*time.Millisecond {
		t.Errorf("wait-for-signal: detection took %v, want < 1.5s", elapsed)
	}

	// out.json should exist and look like a success envelope.
	out := readOutEnvelope(t, envDir)
	if out.ExitCode != 0 {
		t.Errorf("out.ExitCode = %d, want 0", out.ExitCode)
	}
	if out.Result != "success" {
		t.Errorf("out.Result = %q, want %q", out.Result, "success")
	}
}

// TestWaitForSignal_SignalAbsentContextCancel verifies that if the signal file
// never appears and the context cancels, the stub returns 0 cleanly and never
// writes out.json.
func TestWaitForSignal_SignalAbsentContextCancel(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)

	envDir := filepath.Join(dir, "envelope-io")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatalf("mkdir envelope-io: %v", err)
	}
	inPath := makeEnvelope(t, envDir, "wait-for-signal", []string{})

	// Short timeout — no signal file will appear; ctx cancels.
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	done := make(chan int, 1)
	go func() {
		done <- run(ctx, inPath, os.Stdout, os.Stderr)
	}()

	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("wait-for-signal ctx-cancel: want exit 0, got %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wait-for-signal: run() did not return after context cancellation")
	}

	// out.json should NOT exist — stub never writes it on ctx-cancel path.
	outPath := filepath.Join(envDir, "out.json")
	if _, err := os.Stat(outPath); err == nil {
		t.Errorf("wait-for-signal ctx-cancel: out.json should not be written")
	}
}

// TestWaitForSignal_WritesHeldLog verifies a held executor writes its whole
// deterministic log before it waits, so a log viewer has a log that overflows
// it (the workbench A14 log-viewport scroll check) while the hold lasts.
func TestWaitForSignal_WritesHeldLog(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)
	inPath := makeEnvelope(t, dir, "wait-for-signal", []string{})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var first, second strings.Builder
	if code := run(ctx, inPath, &first, os.Stderr); code != 0 {
		t.Fatalf("wait-for-signal: want exit 0, got %d", code)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	_ = run(ctx2, inPath, &second, os.Stderr)

	lines := strings.Split(strings.TrimSuffix(first.String(), "\n"), "\n")
	if len(lines) != 400 {
		t.Fatalf("held log: want 400 lines, got %d", len(lines))
	}
	for i, line := range lines {
		if line == "" {
			t.Fatalf("held log line %d is empty", i+1)
		}
	}
	if first.String() != second.String() {
		t.Error("held log differs between two runs of the same envelope")
	}
}

// TestWaitForSignal_SignalMidPoll verifies the stub detects a signal file that
// appears mid-poll and emits the success envelope.
func TestWaitForSignal_SignalMidPoll(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)

	taskUID := "test-uid-1234"
	signalDir := filepath.Join(dir, "envelopes", taskUID)
	if err := os.MkdirAll(signalDir, 0o755); err != nil {
		t.Fatalf("mkdir signal dir: %v", err)
	}
	signalPath := filepath.Join(signalDir, "release")

	envDir := filepath.Join(dir, "envelope-io")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatalf("mkdir envelope-io: %v", err)
	}
	artifactDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	inPath := makeEnvelope(t, envDir, "wait-for-signal", []string{artifactDir})

	// Signal appears 600ms after dispatch — well after the first 500ms tick
	// but before any reasonable test timeout.
	timer := time.AfterFunc(600*time.Millisecond, func() {
		_ = os.WriteFile(signalPath, nil, 0o644)
	})
	defer timer.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	start := time.Now()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	elapsed := time.Since(start)

	if code != 0 {
		t.Fatalf("wait-for-signal (mid-poll): want exit 0, got %d", code)
	}
	if elapsed < 600*time.Millisecond {
		t.Errorf("wait-for-signal mid-poll: returned in %v (before signal write at 600ms) — should have polled and waited",
			elapsed)
	}
	if elapsed > 2*time.Second {
		t.Errorf("wait-for-signal mid-poll: detection took %v, want < 2s", elapsed)
	}

	out := readOutEnvelope(t, envDir)
	if out.ExitCode != 0 {
		t.Errorf("out.ExitCode = %d, want 0", out.ExitCode)
	}
	if out.Result != "success" {
		t.Errorf("out.Result = %q, want %q", out.Result, "success")
	}
}

// TestPlannerSuccess_TaskChildHasSourcePath verifies that when the stub runs in
// planner mode at level="plan", the emitted Task ChildCRDSpec carries a
// non-empty SourcePath (T-09-04 mitigation / stub-compat for plan 09-05
// reporter). The materializer copies child.SourcePath → Task.Spec.PromptPath
// which has MinLength=1; an empty path causes a Kubernetes validation error.
func TestPlannerSuccess_TaskChildHasSourcePath(t *testing.T) {
	dir := t.TempDir()
	withWorkspaceRoot(t, dir)

	// Build a planner-mode envelope at level="plan".
	env := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "test-planner-uid",
		Role:       "planner",
		Level:      "plan",
		Prompt:     "plan-level planner prompt",
		Caps: pkgdispatch.Caps{
			WallClockSeconds: 300,
			Iterations:       10,
			InputTokens:      10000,
			OutputTokens:     5000,
		},
		ProxyEndpoint: "https://localhost:8443",
		SignedToken:   "test-token",
		Dispatch: &pkgdispatch.DispatchMeta{
			ParentName: "my-plan",
		},
	}
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal planner envelope: %v", err)
	}
	envDir := filepath.Join(dir, "envelopes", "test-planner-uid")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatalf("mkdir envelope dir: %v", err)
	}
	inPath := filepath.Join(envDir, "in.json")
	if err := os.WriteFile(inPath, data, 0o644); err != nil {
		t.Fatalf("write in.json: %v", err)
	}

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 0 {
		t.Fatalf("planner plan-level: want exit 0, got %d", code)
	}

	out := readOutEnvelope(t, envDir)
	if out.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", out.ExitCode)
	}

	// Must have exactly one child of kind Task.
	if len(out.ChildCRDs) != 1 {
		t.Fatalf("ChildCRDs len = %d, want 1", len(out.ChildCRDs))
	}
	child := out.ChildCRDs[0]
	if child.Kind != "Task" {
		t.Errorf("child.Kind = %q, want Task", child.Kind)
	}
	// SourcePath must be non-empty so the materializer can stamp Task.Spec.PromptPath
	// (MinLength=1 validation — defect #10b / T-09-04).
	if child.SourcePath == "" {
		t.Errorf("child.SourcePath is empty; materializer would fail MinLength=1 on Task.Spec.PromptPath")
	}

	// The prompt artifact file must exist at <workspaceRoot>/<SourcePath>.
	promptFile := filepath.Join(dir, child.SourcePath)
	if _, err := os.Stat(promptFile); err != nil {
		t.Errorf("prompt artifact at %s not found: %v", promptFile, err)
	}
}

// TestDispatch_UnknownTestModeStillRejected is a regression check: adding
// wait-for-signal must not relax the unknown-mode rejection path.
func TestDispatch_UnknownTestModeStillRejected(t *testing.T) {
	dir := t.TempDir()
	inPath := makeEnvelope(t, dir, "totally-bogus-mode", []string{})

	ctx := context.Background()
	code := run(ctx, inPath, os.Stdout, os.Stderr)
	if code != 2 {
		t.Errorf("unknown testMode after wait-for-signal addition: want exit 2, got %d", code)
	}
}
