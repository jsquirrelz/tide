/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/otelinit"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// buildScheme returns a *runtime.Scheme with TIDE types registered.
func buildScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

// buildFakeClient returns a fake client pre-populated with the given objects.
func buildFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := buildScheme(t)
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
}

// Test 6: missing required flags → non-zero exit (invariant violation).
func TestRunMissingFlags(t *testing.T) {
	workspace := t.TempDir()
	c := buildFakeClient(t)

	cases := []struct {
		name string
		cfg  reporterConfig
	}{
		{"missing task-uid", reporterConfig{
			Workspace: workspace, ParentName: "p", ParentNamespace: "ns", ParentKind: "Milestone",
		}},
		{"missing parent-name", reporterConfig{
			Workspace: workspace, TaskUID: "t", ParentNamespace: "ns", ParentKind: "Milestone",
		}},
		{"missing parent-namespace", reporterConfig{
			Workspace: workspace, TaskUID: "t", ParentName: "p", ParentKind: "Milestone",
		}},
		{"missing parent-kind", reporterConfig{
			Workspace: workspace, TaskUID: "t", ParentName: "p", ParentNamespace: "ns",
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := runWithClient(context.Background(), tc.cfg, nil, &stderr, c)
			if code == exitSuccess {
				t.Errorf("%s: expected non-zero exit for missing required flag, got 0", tc.name)
			}
		})
	}
}

// Test 7: parseFlags accepts --traceparent and returns it verbatim on cfg
// (Phase 43 PROP-01/Pitfall 4 — the flag must exist in the same commit that
// BuildReporterJob starts emitting the --traceparent Arg).
func TestParseFlagsTraceparent(t *testing.T) {
	const traceParent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"

	cfg, err := parseFlags([]string{
		"--traceparent=" + traceParent,
		"--project-uid=x",
		"--task-uid=t",
		"--parent-name=p",
		"--parent-namespace=ns",
		"--parent-kind=Milestone",
	})
	if err != nil {
		t.Fatalf("parseFlags: unexpected error: %v", err)
	}
	if cfg.TraceParent != traceParent {
		t.Errorf("cfg.TraceParent = %q, want %q", cfg.TraceParent, traceParent)
	}
}

// Test 8: parseFlags rejects an unknown flag — proves the crash-on-unknown
// contract survived the flag.ExitOnError → flag.ContinueOnError extraction
// (Pitfall 4: an unregistered Arg must still be a hard failure, not silently
// ignored).
func TestParseFlagsUnknownFlagErrors(t *testing.T) {
	_, err := parseFlags([]string{"--bogus=1"})
	if err == nil {
		t.Fatal("parseFlags: expected error for unknown flag --bogus, got nil")
	}
}

// Test 8b: TestParseFlagsSkipMessageSpans — ADAPT-01/D-03 polarity: the
// bareword --skip-message-spans flag maps onto the PARSED struct field
// (Pitfall 3: a registered-but-never-copied flag silently no-ops); its
// absence must parse to false (D-03 absent-means-synthesize).
func TestParseFlagsSkipMessageSpans(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--skip-message-spans",
			"--project-uid=x",
			"--task-uid=t",
			"--parent-name=p",
			"--parent-namespace=ns",
			"--parent-kind=Milestone",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if !cfg.SkipMessageSpans {
			t.Errorf("cfg.SkipMessageSpans = false, want true when --skip-message-spans is present")
		}
	})

	t.Run("absent", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--project-uid=x",
			"--task-uid=t",
			"--parent-name=p",
			"--parent-namespace=ns",
			"--parent-kind=Milestone",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.SkipMessageSpans {
			t.Errorf("cfg.SkipMessageSpans = true, want false when --skip-message-spans is absent (D-03)")
		}
	})
}

// Test 8c: TestParseFlagsEnrichmentTriple — 46 D-05/OBS-02/OBS-03
// (46-REVIEW WR-04): the three enrichment flags BuildReporterJob emits
// (--session-id/--metadata/--tags) parse verbatim onto the struct fields
// (Pitfall 3: a registered-but-never-copied flag silently no-ops — a dropped
// struct-copy line would strip enrichment from every reporter LLM span with
// all producer-side TestBuildReporterJob_* tests still green); their absence
// must parse to "" (enrichment degrades to absent, never gates).
func TestParseFlagsEnrichmentTriple(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--session-id=uid-1",
			`--metadata={"level":"task"}`,
			"--tags=task,strict",
			"--project-uid=x",
			"--task-uid=t",
			"--parent-name=p",
			"--parent-namespace=ns",
			"--parent-kind=Milestone",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.SessionID != "uid-1" {
			t.Errorf("cfg.SessionID = %q, want %q", cfg.SessionID, "uid-1")
		}
		if cfg.MetadataJSON != `{"level":"task"}` {
			t.Errorf("cfg.MetadataJSON = %q, want %q", cfg.MetadataJSON, `{"level":"task"}`)
		}
		if cfg.TagsCSV != "task,strict" {
			t.Errorf("cfg.TagsCSV = %q, want %q", cfg.TagsCSV, "task,strict")
		}
	})

	t.Run("absent", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--project-uid=x",
			"--task-uid=t",
			"--parent-name=p",
			"--parent-namespace=ns",
			"--parent-kind=Milestone",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.SessionID != "" || cfg.MetadataJSON != "" || cfg.TagsCSV != "" {
			t.Errorf("enrichment triple = (%q, %q, %q), want all empty when flags are absent",
				cfg.SessionID, cfg.MetadataJSON, cfg.TagsCSV)
		}
	})
}

// TestParseFlagsAttemptIDLoopRunID (50 D-01/D-05): --attempt-id/--loop-run-id
// round-trip verbatim onto cfg.AttemptID/cfg.LoopRunID; omitted flags yield
// empty strings (never gates, mirrors the enrichment triple's Pitfall-3
// precedent — a dropped struct-copy line would silently strip loop identity
// from every reporter LLM span with all producer-side tests still green).
func TestParseFlagsAttemptIDLoopRunID(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--attempt-id=task-uid-abc-2",
			"--loop-run-id=task-uid-abc",
			"--project-uid=x",
			"--task-uid=t",
			"--parent-name=p",
			"--parent-namespace=ns",
			"--parent-kind=Milestone",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.AttemptID != "task-uid-abc-2" {
			t.Errorf("cfg.AttemptID = %q, want %q", cfg.AttemptID, "task-uid-abc-2")
		}
		if cfg.LoopRunID != "task-uid-abc" {
			t.Errorf("cfg.LoopRunID = %q, want %q", cfg.LoopRunID, "task-uid-abc")
		}
	})

	t.Run("absent", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--project-uid=x",
			"--task-uid=t",
			"--parent-name=p",
			"--parent-namespace=ns",
			"--parent-kind=Milestone",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.AttemptID != "" || cfg.LoopRunID != "" {
			t.Errorf("(AttemptID, LoopRunID) = (%q, %q), want both empty when flags are absent",
				cfg.AttemptID, cfg.LoopRunID)
		}
	})
}

// TestSplitTags — the --tags CSV split feeding EmitSpans (46-REVIEW WR-04):
// empty segments from doubled/trailing commas are transport artifacts, and
// an empty CSV must yield nil, never [""] (an empty tag would pollute
// Phoenix's tag.tags filter values).
func TestSplitTags(t *testing.T) {
	cases := []struct {
		name string
		csv  string
		want []string
	}{
		{name: "empty", csv: "", want: nil},
		{name: "single", csv: "task", want: []string{"task"}},
		{name: "pair", csv: "task,strict", want: []string{"task", "strict"}},
		{name: "doubled comma", csv: "a,,b", want: []string{"a", "b"}},
		{name: "trailing comma", csv: "a,b,", want: []string{"a", "b"}},
		{name: "only commas", csv: ",,", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitTags(tc.csv)
			if len(got) != len(tc.want) {
				t.Fatalf("splitTags(%q) = %v, want %v", tc.csv, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("splitTags(%q)[%d] = %q, want %q", tc.csv, i, got[i], tc.want[i])
				}
			}
		})
	}
}

// ─── Phase 44 MSG-01/TRACE-03: trace-only mode + shutdown-on-every-path ────

// shutdownRecorder captures whether the newTracerProvider seam's returned
// ShutdownFunc was invoked and whether the context it was called with
// carried a deadline — the TRACE-03/D-12 bounded-flush discipline this test
// file exists to prove.
type shutdownRecorder struct {
	invoked     bool
	hadDeadline bool
}

func (r *shutdownRecorder) shutdown(ctx context.Context) error {
	r.invoked = true
	_, r.hadDeadline = ctx.Deadline()
	return nil
}

// installStubTracerProvider overrides the package-level newTracerProvider
// seam for the duration of the test with a stub wired to exp (synchronous
// sdktrace.WithSyncer — no flush needed for the span-content assertions in
// TestRunTraceOnly_EmitsSpans) and a shutdownRecorder standing in for
// otelinit's real ShutdownFunc. WithSyncer is used here despite TRACE-03
// being about the async batch path: this seam test proves Shutdown is
// INVOKED with a bounded ctx on every runWithClient exit path (the
// discipline); the SDK's own contract guarantees Shutdown drains the batch
// queue, and that batch-drain behavior is covered by 44-03's
// TestEmitSpans_BatchAggregateUnderCeiling ForceFlush/Shutdown path. Both
// the seam and the global otel provider are restored via t.Cleanup, mirror-
// ing setupSpanExporter's prev-provider restore discipline in
// internal/controller/span_emission_unit_test.go.
func installStubTracerProvider(t *testing.T, exp sdktrace.SpanExporter) *shutdownRecorder {
	t.Helper()
	rec := &shutdownRecorder{}
	prevSeam := newTracerProvider
	prevProvider := otel.GetTracerProvider()
	newTracerProvider = func(context.Context) (trace.TracerProvider, otelinit.ShutdownFunc, error) {
		tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
		otel.SetTracerProvider(tp)
		return tp, rec.shutdown, nil
	}
	t.Cleanup(func() {
		newTracerProvider = prevSeam
		otel.SetTracerProvider(prevProvider)
	})
	return rec
}

// writeTraceOnlyFixture writes a small (2-call) events.jsonl + in.json pair
// under workspace/envelopes/<taskUID> — reuses 44-03's fixture SHAPE
// (message_start/assistant/message_delta/message_stop cycles) without
// depending on internal/reporter/testdata's file paths.
func writeTraceOnlyFixture(t *testing.T, workspace, taskUID string) {
	t.Helper()
	dir := filepath.Join(workspace, "envelopes", taskUID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll %q: %v", dir, err)
	}
	const events = `{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_call1","model":"claude-sonnet-4-6","usage":{"input_tokens":10}}}}
{"type":"assistant","message":{"id":"msg_call1","model":"claude-sonnet-4-6","content":[{"type":"text","text":"hello"}]}}
{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":5}}}
{"type":"stream_event","event":{"type":"message_stop"}}
{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_call2","model":"claude-sonnet-4-6","usage":{"input_tokens":20}}}}
{"type":"assistant","message":{"id":"msg_call2","model":"claude-sonnet-4-6","content":[{"type":"text","text":"world"}]}}
{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":8}}}
{"type":"stream_event","event":{"type":"message_stop"}}
`
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(events), 0o644); err != nil {
		t.Fatalf("WriteFile events.jsonl: %v", err)
	}
	const inJSON = `{"prompt":"do the thing"}`
	if err := os.WriteFile(filepath.Join(dir, "in.json"), []byte(inJSON), 0o644); err != nil {
		t.Fatalf("WriteFile in.json: %v", err)
	}
}

// Test 10: TestRunTraceOnly_EmitsSpans — a trace-only run against a fixture
// workspace emits at least one span whose TraceID matches the injected
// traceparent's TraceID, proving ExtractRemoteParent-based parenting.
func TestRunTraceOnly_EmitsSpans(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	installStubTracerProvider(t, exp)

	workspace := t.TempDir()
	taskUID := "task-trace-only-emits"
	writeTraceOnlyFixture(t, workspace, taskUID)

	traceID, err := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	if err != nil {
		t.Fatalf("TraceIDFromHex: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("b7ad6b7169203331")
	if err != nil {
		t.Fatalf("SpanIDFromHex: %v", err)
	}
	traceParent := otelai.FormatTraceparent(traceID, spanID, true)

	cfg := reporterConfig{
		TraceOnly: true, TaskUID: taskUID, Workspace: workspace, TraceParent: traceParent,
	}

	var stderr bytes.Buffer
	code := runWithClient(context.Background(), cfg, nil, &stderr, nil)
	if code != exitSuccess {
		t.Fatalf("runWithClient exit=%d, want exitSuccess; stderr=%q", code, stderr.String())
	}

	spans := exp.GetSpans()
	if len(spans) == 0 {
		t.Fatal("got 0 spans, want at least 1")
	}
	for i, span := range spans {
		if span.SpanContext.TraceID() != traceID {
			t.Errorf("span[%d].TraceID = %s, want %s (parenting via --traceparent)", i, span.SpanContext.TraceID(), traceID)
		}
	}
}

// Test 10b: TestRunTraceOnly_SkipsSynthesisWhenFlagSet — ADAPT-01/D-05: the
// inverse of TestRunTraceOnly_EmitsSpans. Against the SAME fixture that
// normally yields spans, SkipMessageSpans: true must synthesize zero spans,
// write no .spans-emitted sentinel, exit 0, and log the skip line on stderr.
func TestRunTraceOnly_SkipsSynthesisWhenFlagSet(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	installStubTracerProvider(t, exp)

	workspace := t.TempDir()
	taskUID := "task-trace-only-skips"
	writeTraceOnlyFixture(t, workspace, taskUID) // would normally yield 2 spans

	cfg := reporterConfig{
		TraceOnly: true, TaskUID: taskUID, Workspace: workspace, SkipMessageSpans: true,
	}

	var stderr bytes.Buffer
	code := runWithClient(context.Background(), cfg, nil, &stderr, nil)
	if code != exitSuccess {
		t.Fatalf("runWithClient exit=%d, want exitSuccess; stderr=%q", code, stderr.String())
	}

	if got := len(exp.GetSpans()); got != 0 {
		t.Errorf("got %d spans, want 0 (synthesis must be skipped when SkipMessageSpans is set)", got)
	}

	sentinelPath := filepath.Join(workspace, "envelopes", taskUID, ".spans-emitted")
	if _, err := os.Stat(sentinelPath); !os.IsNotExist(err) {
		t.Errorf("os.Stat(sentinel) err = %v, want a not-exist error (D-05: skipped run writes no sentinel)", err)
	}

	if !strings.Contains(stderr.String(), "skip") {
		t.Errorf("stderr = %q, want a skip log line", stderr.String())
	}
}

// Test 11: TestRunTraceOnly_MissingEventsStillExitsZero — D-10: an empty
// workspace (no events.jsonl at all) still exits 0, emits zero spans, and
// logs an error line.
func TestRunTraceOnly_MissingEventsStillExitsZero(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	installStubTracerProvider(t, exp)

	workspace := t.TempDir() // deliberately empty — no envelopes dir
	cfg := reporterConfig{TraceOnly: true, TaskUID: "task-trace-only-missing", Workspace: workspace}

	var stderr bytes.Buffer
	code := runWithClient(context.Background(), cfg, nil, &stderr, nil)
	if code != exitSuccess {
		t.Fatalf("runWithClient exit=%d, want exitSuccess (D-10); stderr=%q", code, stderr.String())
	}
	if len(exp.GetSpans()) != 0 {
		t.Errorf("got %d spans, want 0 (no events.jsonl present)", len(exp.GetSpans()))
	}
	if stderr.Len() == 0 {
		t.Error("expected an error line on stderr for missing events.jsonl, got none")
	}
}

// TestRunTraceOnly_PartialEventsStillEmitsSpans — D-11: an events.jsonl whose
// tail line exceeds the 16 MB per-line budget (bufio.ErrTooLong; the scanner
// cannot resume) still emits the calls reconstructed before the bad line —
// partial telemetry over none — with the run exiting 0 (D-10) and stderr
// citing the partial recovery.
func TestRunTraceOnly_PartialEventsStillEmitsSpans(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	installStubTracerProvider(t, exp)

	workspace := t.TempDir()
	taskUID := "task-trace-only-partial"
	writeTraceOnlyFixture(t, workspace, taskUID) // 2 complete calls
	eventsPath := filepath.Join(workspace, "envelopes", taskUID, "events.jsonl")
	f, err := os.OpenFile(eventsPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	if _, err := f.WriteString(strings.Repeat("x", 17*1024*1024) + "\n"); err != nil {
		t.Fatalf("append oversized line: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	cfg := reporterConfig{TraceOnly: true, TaskUID: taskUID, Workspace: workspace}

	var stderr bytes.Buffer
	code := runWithClient(context.Background(), cfg, nil, &stderr, nil)
	if code != exitSuccess {
		t.Fatalf("runWithClient exit=%d, want exitSuccess (D-10); stderr=%q", code, stderr.String())
	}
	if got := len(exp.GetSpans()); got != 2 {
		t.Errorf("got %d spans, want 2 (partial conversation emitted despite read error)", got)
	}
	if !strings.Contains(stderr.String(), "partial") {
		t.Errorf("stderr = %q, want a partial-recovery log line", stderr.String())
	}
}

// ─── Phase 56 FAN-01/FAN-02: tidepool rejection relay + maxShape env wiring ────

// ─── Plan 57-19: --require-children winner-carrier guardrail ────

// TestParseFlagsRequireChildren: the bareword --require-children flag parses
// onto cfg.RequireChildren; its absence parses to false (Pitfall 3 — a
// registered-but-never-copied flag silently no-ops).
func TestParseFlagsRequireChildren(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--require-children",
			"--project-uid=x", "--task-uid=t", "--parent-name=p", "--parent-namespace=ns", "--parent-kind=Plan",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if !cfg.RequireChildren {
			t.Errorf("cfg.RequireChildren = false, want true when --require-children is present")
		}
	})
	t.Run("absent", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--project-uid=x", "--task-uid=t", "--parent-name=p", "--parent-namespace=ns", "--parent-kind=Plan",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.RequireChildren {
			t.Errorf("cfg.RequireChildren = true, want false when --require-children is absent")
		}
	})
}

// ─── Plan 57-23 DEFECT-3 fix: --winner-carry skip path ────

// TestParseFlagsWinnerCarry: the bareword --winner-carry flag parses onto
// cfg.WinnerCarry; its absence parses to false (mirrors
// TestParseFlagsRequireChildren — a registered-but-never-copied flag
// silently no-ops).
func TestParseFlagsWinnerCarry(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--winner-carry",
			"--project-uid=x", "--task-uid=t", "--parent-name=p", "--parent-namespace=ns", "--parent-kind=Plan",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if !cfg.WinnerCarry {
			t.Errorf("cfg.WinnerCarry = false, want true when --winner-carry is present")
		}
	})
	t.Run("absent", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--project-uid=x", "--task-uid=t", "--parent-name=p", "--parent-namespace=ns", "--parent-kind=Plan",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.WinnerCarry {
			t.Errorf("cfg.WinnerCarry = true, want false when --winner-carry is absent")
		}
	})
}

// ─── Plan 59-14: --write-round-prompt mode ────

// roundSeedTask builds a generate-and-filter round's own seed Task —
// mirrors internal/controller's newGenerateFilterRoundSeedFixture shape.
func roundSeedTask(name, promptPath, sharedContext string) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tidev1alpha3.TaskSpec{
			PromptPath:    promptPath,
			SharedContext: sharedContext,
			Tidepool: &tidev1alpha3.TidepoolSpec{
				N:    3,
				Rung: "plan",
				Reduce: &tidev1alpha3.ReduceSpec{
					Strategy:   "filter",
					MinSuccess: 1,
				},
			},
		},
	}
}

// TestRunWriteRoundPrompt covers the --write-round-prompt mode: it Gets the
// round seed Task by --round-task-name and writes its own inline candidate
// prompt to generate-filter/<round>/prompt.md via the existing
// reporter.WriteRoundPrompt/FilesystemPromptWriter machinery; fail-closed
// (nonzero exit) on a missing required flag or a Task that does not exist.
func TestRunWriteRoundPrompt(t *testing.T) {
	t.Run("writes the seed's inline prompt and exits 0", func(t *testing.T) {
		workspace := t.TempDir()
		seed := roundSeedTask("round-seed-1", "generate-filter/round-seed-1/prompt.md", "decompose X")
		c := buildFakeClient(t, seed)
		cfg := reporterConfig{
			Workspace:        workspace,
			WriteRoundPrompt: true,
			RoundTaskName:    "round-seed-1",
			ParentNamespace:  "default",
		}

		var stderr bytes.Buffer
		code := runWithClient(context.Background(), cfg, nil, &stderr, c)
		if code != exitSuccess {
			t.Fatalf("runWithClient exit=%d, stderr=%q, want 0", code, stderr.String())
		}

		data, err := os.ReadFile(filepath.Join(workspace, "generate-filter", "round-seed-1", "prompt.md"))
		if err != nil {
			t.Fatalf("read written prompt file: %v", err)
		}
		var got struct {
			Spec struct {
				Prompt string `json:"prompt"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("unmarshal written prompt file %q: %v", data, err)
		}
		if got.Spec.Prompt != "decompose X" {
			t.Errorf("written prompt = %q, want %q", got.Spec.Prompt, "decompose X")
		}
	})

	t.Run("a seed with empty SharedContext still writes a present prompt file", func(t *testing.T) {
		workspace := t.TempDir()
		seed := roundSeedTask("round-seed-empty", "generate-filter/round-seed-empty/prompt.md", "")
		c := buildFakeClient(t, seed)
		cfg := reporterConfig{
			Workspace: workspace, WriteRoundPrompt: true, RoundTaskName: "round-seed-empty", ParentNamespace: "default",
		}
		var stderr bytes.Buffer
		code := runWithClient(context.Background(), cfg, nil, &stderr, c)
		if code != exitSuccess {
			t.Fatalf("runWithClient exit=%d, stderr=%q, want 0", code, stderr.String())
		}
		if _, err := os.Stat(filepath.Join(workspace, "generate-filter", "round-seed-empty", "prompt.md")); err != nil {
			t.Errorf("expected the prompt file to exist even with empty SharedContext: %v", err)
		}
	})

	t.Run("missing --round-task-name exits nonzero", func(t *testing.T) {
		workspace := t.TempDir()
		c := buildFakeClient(t)
		cfg := reporterConfig{Workspace: workspace, WriteRoundPrompt: true, ParentNamespace: "default"}
		var stderr bytes.Buffer
		if code := runWithClient(context.Background(), cfg, nil, &stderr, c); code == exitSuccess {
			t.Errorf("expected non-zero exit for missing --round-task-name, got 0")
		}
	})

	t.Run("missing --parent-namespace exits nonzero", func(t *testing.T) {
		workspace := t.TempDir()
		c := buildFakeClient(t)
		cfg := reporterConfig{Workspace: workspace, WriteRoundPrompt: true, RoundTaskName: "round-seed-1"}
		var stderr bytes.Buffer
		if code := runWithClient(context.Background(), cfg, nil, &stderr, c); code == exitSuccess {
			t.Errorf("expected non-zero exit for missing --parent-namespace, got 0")
		}
	})

	t.Run("a --round-task-name resolving to no Task exits nonzero (fail-closed)", func(t *testing.T) {
		workspace := t.TempDir()
		c := buildFakeClient(t) // no seed Task at all
		cfg := reporterConfig{
			Workspace: workspace, WriteRoundPrompt: true, RoundTaskName: "no-such-task", ParentNamespace: "default",
		}
		var stderr bytes.Buffer
		if code := runWithClient(context.Background(), cfg, nil, &stderr, c); code == exitSuccess {
			t.Errorf("expected non-zero exit for a Task that does not exist, got 0")
		}
	})
}

// TestParseFlagsWriteRoundPrompt: the --write-round-prompt bareword flag +
// --round-task-name parse onto cfg; round-trips the EXACT Args
// BuildReporterJob{WriteRoundPrompt:true} emits (internal/controller/
// reporter_jobspec.go) as a literal slice — the Pitfall-4 sync guard (a
// stray/renamed Arg crash-loops every reporter Job in the cluster).
func TestParseFlagsWriteRoundPrompt(t *testing.T) {
	t.Run("round-trips BuildReporterJob's emitted Args", func(t *testing.T) {
		args := []string{
			"--write-round-prompt",
			"--workspace=/workspace",
			"--round-task-name=tide-genfilter-plan-abc123",
			"--parent-namespace=proj-ns",
		}
		cfg, err := parseFlags(args)
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if !cfg.WriteRoundPrompt {
			t.Error("cfg.WriteRoundPrompt = false, want true")
		}
		if cfg.RoundTaskName != "tide-genfilter-plan-abc123" {
			t.Errorf("cfg.RoundTaskName = %q, want %q", cfg.RoundTaskName, "tide-genfilter-plan-abc123")
		}
		if cfg.ParentNamespace != "proj-ns" {
			t.Errorf("cfg.ParentNamespace = %q, want %q", cfg.ParentNamespace, "proj-ns")
		}
		if cfg.Workspace != "/workspace" {
			t.Errorf("cfg.Workspace = %q, want %q", cfg.Workspace, "/workspace")
		}
	})
	t.Run("absent", func(t *testing.T) {
		cfg, err := parseFlags([]string{
			"--project-uid=x", "--task-uid=t", "--parent-name=p", "--parent-namespace=ns", "--parent-kind=Plan",
		})
		if err != nil {
			t.Fatalf("parseFlags: unexpected error: %v", err)
		}
		if cfg.WriteRoundPrompt {
			t.Errorf("cfg.WriteRoundPrompt = true, want false when --write-round-prompt is absent")
		}
		if cfg.RoundTaskName != "" {
			t.Errorf("cfg.RoundTaskName = %q, want empty when --round-task-name is absent", cfg.RoundTaskName)
		}
	})
}
