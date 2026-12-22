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

// Command tide-reporter is the in-namespace reader Job binary (Phase 9 Option C).
//
// The reporter Job is spawned by the Manager after a dispatch Job completes. It
// runs in one of two modes:
//
//   - Combined (materialization) mode: mounts the project-namespace PVC at
//     /workspace (subPath {project-uid}/workspace), reads out.json from
//     /workspace/envelopes/{task-uid}/out.json — a SAME-namespace read (the
//     #11/#12 fix) — resolves the parent CR by name to obtain its live UID,
//     and creates the child CRs via an in-cluster controller-runtime client
//     using the least-privilege tide-reporter SA. Before any of that, it
//     best-effort synthesizes LLM message-array spans from events.jsonl
//     (Phase 44 MSG-01) — placed before the client build so a failed
//     planner Job with no/partial out.json still emits its conversation
//     spans (D-05).
//   - Trace-only mode (--trace-only, Phase 44 MSG-01): reads events.jsonl
//     only, emits message-array spans parented under --traceparent, and
//     always exits 0 — no child-CR materialization, no K8s client built.
//
// Idempotent by the spec-ref guard in internal/reporter.ChildrenAlreadyMaterialized.
//
// Exit-code map:
//
//	0 — success: children created (or already existed — idempotent); ALWAYS
//	    for a --trace-only run regardless of synth/export outcome
//	1 — generic failure (K8s API error, unmarshal error)
//	2 — invariant violation (missing args, parent not found, allowlist rejection)
//
// A distinct, non-exit-code-affecting failure class (Phase 44 D-10): LLM
// message-array synth/export errors are logged to stderr but NEVER change
// the exit code above — in trace-only mode the run still exits 0, and in
// combined mode the materialization outcome above is authoritative.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/otelinit"
	"github.com/jsquirrelz/tide/internal/reporter"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// newTracerProvider is a package-level seam over otelinit.NewTracerProvider
// so tests can inject a stub TracerProvider/ShutdownFunc pair — otelinit
// itself reads OTEL_EXPORTER_OTLP_ENDPOINT and sets the global provider, so
// tests cannot inject an exporter through it directly. Mirrors
// buildFakeClient's "construct only what the test needs" minimalism.
var newTracerProvider = otelinit.NewTracerProvider

// reporterConfig is the parsed CLI configuration passed by value into run()
// so tests can drive it without setting os.Args.
type reporterConfig struct {
	Workspace        string // root, default "/workspace"; out.json at <workspace>/envelopes/<taskUID>/out.json
	ProjectUID       string // informational — the PVC mount already resolves the subPath
	TaskUID          string // keys out.json under <workspace>/envelopes/<taskUID>/out.json
	ParentName       string // K8s metadata.name of the parent CR
	ParentNamespace  string // K8s namespace of the parent CR
	ParentKind       string // Kind of the parent CR: Project | Milestone | Phase | Plan
	TraceParent      string // W3C traceparent for this level's own span (consumed starting Phase 44)
	TraceOnly        bool   // Phase 44 MSG-01: synthesize LLM message-array spans only, no materialization
	SkipMessageSpans bool   // Phase 45 ADAPT-01/D-05: self-instrumenting vendor — skip synthesizeSpans entirely
	SessionID        string // 46 D-05/OBS-02: TIDE's run identity (Project UID), stamped on every emitted LLM span
	MetadataJSON     string // 46 D-05/OBS-03: manager-pre-JSON-encoded metadata, stamped opaquely (never re-marshaled)
	TagsCSV          string // 46 D-05/OBS-03: comma-separated tags, split before threading into EmitSpans
	AttemptID        string // 50 D-01/D-05: Execution-loop attempt identity, stamped as loop.run_id on every LLM span
	LoopRunID        string // 50 D-01/D-05: parent Task-loop run (taskUID); signature symmetry only, not yet stamped
	RequireChildren  bool   // Plan 57-19: hard-fail (exitInvariant) on zero ChildCRDs instead of a green zero-materialize
	WinnerCarry      bool   // Plan 57-23 DEFECT-3 fix: skip step-7 ChildrenAlreadyMaterialized (its *Plan case
	// false-positives on the tidepool group's own sibling Tasks); MaterializeChildCRDs's
	// per-child AlreadyExists idempotency still protects retries.
	WriteRoundPrompt bool // Plan 59-14: write-round-prompt mode — Get the round seed Task by RoundTaskName
	// and write its own inline candidate prompt to the project PVC; no child-CR materialization.
	RoundTaskName string // Plan 59-14: the round seed Task's metadata.name (--round-task-name).
}

const (
	exitSuccess = 0
	// exitGenericFail is returned for unexpected K8s API errors or unmarshal failures.
	exitGenericFail = 1
	// exitInvariant is returned for bad arguments or precondition violations
	// (missing required flag, parent not found, Kind not in allowlist).
	exitInvariant = 2
)

// parseFlags parses the reporter's CLI flags into a reporterConfig. Extracted
// from main() so flag parsing is unit-testable (Phase 43 Pitfall 4): an Args
// entry without a registered flag would crash-loop every reporter Job in the
// cluster, so the flag set and BuildReporterJob's Args must stay in sync.
// flag.ContinueOnError (not ExitOnError) lets callers observe the parse error
// instead of the process exiting mid-test.
func parseFlags(args []string) (reporterConfig, error) {
	fs := flag.NewFlagSet("tide-reporter", flag.ContinueOnError)
	workspace := fs.String("workspace", "/workspace",
		"workspace root — out.json at <workspace>/envelopes/<task-uid>/out.json")
	projectUID := fs.String("project-uid", "",
		"UID of the parent Project (informational; PVC mount already resolves the subPath)")
	taskUID := fs.String("task-uid", "", "UID of the dispatch Task — keys the out.json path")
	parentName := fs.String("parent-name", "", "metadata.name of the parent CR (Project/Milestone/Phase/Plan)")
	parentNamespace := fs.String("parent-namespace", "", "namespace of the parent CR")
	parentKind := fs.String("parent-kind", "", "Kind of the parent CR: Project | Milestone | Phase | Plan")
	traceParent := fs.String("traceparent", "", "W3C traceparent for this level's own span (consumed starting Phase 44)")
	traceOnly := fs.Bool("trace-only", false,
		"synthesize LLM message-array spans from events.jsonl only; no child-CR materialization (Phase 44 MSG-01)")
	skipMessageSpans := fs.Bool("skip-message-spans", false,
		"skip LLM message-array-span synthesis (self-instrumenting vendor; D-03 default-safe: absent = synthesize)")
	sessionID := fs.String("session-id", "",
		"TIDE's own run identity (Project UID) stamped on every emitted LLM span (46 D-05/OBS-02)")
	metadataJSON := fs.String("metadata", "",
		"manager-pre-JSON-encoded metadata map, stamped opaquely without re-marshaling (46 D-05/OBS-03)")
	tagsCSV := fs.String("tags", "", "comma-separated tags stamped as a native string list (46 D-05/OBS-03)")
	attemptID := fs.String("attempt-id", "",
		"Execution-loop attempt identity, stamped as loop.run_id on every emitted LLM span (50 D-01/D-05)")
	loopRunID := fs.String("loop-run-id", "",
		"parent Task-loop run (taskUID); threaded for signature symmetry, not yet stamped (50 D-01/D-05)")
	requireChildren := fs.Bool("require-children", false,
		"materialization mode: a zero-ChildCRDs envelope is a hard invariant failure, "+
			"not a green zero-materialize (Plan 57-19 winner-carrier guardrail)")
	winnerCarry := fs.Bool("winner-carry", false,
		"winner-carry dispatch: skip the step-7 ChildrenAlreadyMaterialized pre-check, whose "+
			"*Plan case false-positives on the tidepool group's own pre-existing sibling Tasks "+
			"(Plan 57-23 DEFECT-3 fix); MaterializeChildCRDs's per-child AlreadyExists idempotency "+
			"still protects retries")
	writeRoundPrompt := fs.Bool("write-round-prompt", false,
		"write-round-prompt mode: Get the round seed Task (--round-task-name) and write its own "+
			"inline candidate prompt to the project PVC; no child-CR materialization (Plan 59-14)")
	roundTaskName := fs.String("round-task-name", "",
		"the round seed Task's metadata.name — required when --write-round-prompt is set (Plan 59-14)")

	if err := fs.Parse(args); err != nil {
		return reporterConfig{}, err
	}

	return reporterConfig{
		Workspace:        *workspace,
		ProjectUID:       *projectUID,
		TaskUID:          *taskUID,
		ParentName:       *parentName,
		ParentNamespace:  *parentNamespace,
		ParentKind:       *parentKind,
		TraceParent:      *traceParent,
		TraceOnly:        *traceOnly,
		SkipMessageSpans: *skipMessageSpans,
		SessionID:        *sessionID,
		MetadataJSON:     *metadataJSON,
		TagsCSV:          *tagsCSV,
		AttemptID:        *attemptID,
		LoopRunID:        *loopRunID,
		RequireChildren:  *requireChildren,
		WinnerCarry:      *winnerCarry,
		WriteRoundPrompt: *writeRoundPrompt,
		RoundTaskName:    *roundTaskName,
	}, nil
}

func main() {
	cfg, err := parseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "tide-reporter: flag parse: %v\n", err)
		os.Exit(exitInvariant)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()

	os.Exit(run(ctx, cfg, os.Stdout, os.Stderr))
}

// run is the testable in-process entry point. Tests pass a fake client via
// runWithClient; production uses nil to trigger in-cluster config resolution.
// Stdout is reserved for future structured output; stderr carries log lines.
func run(ctx context.Context, cfg reporterConfig, stdout io.Writer, stderr io.Writer) int {
	return runWithClient(ctx, cfg, stdout, stderr, nil)
}

// runWithClient is the implementation seam that accepts an optional pre-built
// client.Client. Tests pass a fake.Client; production passes nil to trigger
// in-cluster config resolution.
func runWithClient(
	ctx context.Context, cfg reporterConfig, _ io.Writer, stderr io.Writer, clientOverride client.Client,
) int {
	// 0. TracerProvider lifecycle (TRACE-03/D-12) — FIRST action, before any
	// flag validation, so every subsequent exit path (including the
	// invariant-violation returns below) flushes the batch span processor.
	// D-10: otel init failure must never fail the reporter run — log and
	// continue with a no-op shutdown, mirroring the tracing-dark posture.
	tp, otelShutdown, err := newTracerProvider(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "tide-reporter: otel init failed: %v\n", err)
		otelShutdown = func(context.Context) error { return nil }
	}
	_ = tp // captured by the global otel handle set inside newTracerProvider
	defer func() {
		// D-12: bounded flush timeout — a hung collector delays exit by at
		// most this bound; the drop is logged, never fails the run.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := otelShutdown(shutdownCtx); err != nil {
			fmt.Fprintf(stderr, "tide-reporter: otel shutdown failed: %v\n", err)
		}
	}()

	// 1. Trace-only mode (Phase 44 MSG-01, D-10): only --task-uid is
	// required — no parent-CR flags, no K8s client. Always exits 0
	// regardless of synth/export outcome.
	if cfg.TraceOnly {
		if cfg.TaskUID == "" {
			fmt.Fprintf(stderr, "tide-reporter: --task-uid is required\n")
			return exitInvariant
		}
		synthesizeSpans(ctx, cfg, stderr)
		return exitSuccess
	}

	// 1b. Write-round-prompt mode (Plan 59-14, FAN-04 RESULT.md "Root cause
	// #1"): resolves ONE Task (the round's own seed) by name and writes its
	// own inline candidate prompt to the project PVC — no parent-CR
	// materialization (no --parent-name/--parent-kind), no synthesizeSpans
	// (there is no events.jsonl for a controller-created round seed; no
	// subagent ever ran for it). Unlike trace-only, this DOES build a K8s
	// client, since it must Get the seed Task. Self-contained and validated
	// like the trace-only branch above; fail-closed on every error (a
	// missing flag, a missing Task, or a write failure all exit nonzero, so
	// a genuinely failed write surfaces as a Failed Job — never a silent
	// zero-write success).
	if cfg.WriteRoundPrompt {
		if cfg.RoundTaskName == "" {
			fmt.Fprintf(stderr, "tide-reporter: --round-task-name is required\n")
			return exitInvariant
		}
		if cfg.ParentNamespace == "" {
			fmt.Fprintf(stderr, "tide-reporter: --parent-namespace is required\n")
			return exitInvariant
		}
		c, _, exitCode := buildReporterClient(clientOverride, stderr)
		if exitCode != exitSuccess {
			return exitCode
		}
		var seed tidev1alpha3.Task
		if err := c.Get(ctx, client.ObjectKey{Namespace: cfg.ParentNamespace, Name: cfg.RoundTaskName}, &seed); err != nil {
			fmt.Fprintf(stderr, "tide-reporter: get round seed Task %q: %v\n", cfg.RoundTaskName, err)
			return exitInvariant
		}
		wrote, wErr := reporter.WriteRoundPrompt(&seed, reporter.FilesystemPromptWriter(cfg.Workspace))
		if wErr != nil {
			fmt.Fprintf(stderr, "tide-reporter: write round prompt: %v\n", wErr)
			return exitInvariant
		}
		if !wrote {
			fmt.Fprintf(stderr, "tide-reporter: round seed Task %q is not a round that needs a staged prompt "+
				"(Rung empty or PromptPath outside generate-filter/ or tournament/) — no-op\n", cfg.RoundTaskName)
		}
		return exitSuccess
	}

	// Child-CRD materialization served only the removed Milestone/Phase/Plan
	// hierarchy. Stage children are admitted from revision-sealed manifests.
	fmt.Fprintf(stderr, "tide-reporter: child materialization was removed with the legacy hierarchy; "+
		"use --trace-only or --write-round-prompt\n")
	return exitInvariant
}

// buildReporterClient constructs (or reuses clientOverride) the K8s client +
// scheme both the combined-materialization path and the write-round-prompt
// mode need. Extracted (Plan 59-14) so the write-round-prompt mode's
// self-contained Get-and-write flow does not duplicate the scheme/in-cluster
// config bootstrap. Behavior is unchanged from the pre-59-14 inline block —
// mechanical extraction only.
func buildReporterClient(clientOverride client.Client, stderr io.Writer) (client.Client, *runtime.Scheme, int) {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(tidev1alpha3.AddToScheme(scheme))

	if clientOverride != nil {
		return clientOverride, scheme, exitSuccess
	}
	restCfg, err := config.GetConfig()
	if err != nil {
		fmt.Fprintf(stderr, "tide-reporter: get in-cluster config: %v\n", err)
		return nil, scheme, exitGenericFail
	}
	c, buildErr := client.New(restCfg, client.Options{Scheme: scheme})
	if buildErr != nil {
		fmt.Fprintf(stderr, "tide-reporter: build client: %v\n", buildErr)
		return nil, scheme, exitGenericFail
	}
	return c, scheme, exitSuccess
}

// splitTags splits the --tags CSV (46 D-05/OBS-03 transport) into its
// non-empty segments: "" yields nil, and empty segments from doubled or
// trailing commas ("a,,b", "a,b,") are transport artifacts, never tags.
// Tag values are manager-authored level/gate/profile enums, so no real tag
// can contain a comma (CRD enum validation enforces it upstream).
func splitTags(csv string) []string {
	var tags []string
	for tag := range strings.SplitSeq(csv, ",") {
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// synthesizeSpans is the best-effort LLM message-array-span step (Phase 44
// MSG-01). It reads events.jsonl (plus in.json for the call-1 seed prompt)
// under cfg.Workspace/envelopes/cfg.TaskUID, extracts the remote parent from
// cfg.TraceParent so emitted spans nest under the level's own AGENT span,
// and calls reporter.EmitSpans on the global tracer newTracerProvider set.
//
// NEVER influences runWithClient's exit code (D-10) — errors are logged to
// stderr and otherwise swallowed. Called from both the trace-only branch and
// the combined-mode path (before the K8s client is built), so a failed
// planner Job with no/partial out.json still gets its conversation spans
// (D-05).
//
// Reporter-synthesized span IDs mint fresh per run, so a retried pod
// (BackoffLimit=2 on the combined shape — e.g. a failed planner's missing
// out.json exits 2 AFTER synth) would re-emit the whole conversation as
// duplicate spans and multi-count llm.token_count.* costs in Phoenix. A
// sentinel file next to the artifact (envelopes/<taskUID>/.spans-emitted,
// written after a successful EmitSpans on the PVC the reporter already
// mounts read-write) makes the step idempotent across attempts. Best-effort
// per D-10: a failed sentinel read/write only logs — it never blocks
// emission or the run.
func synthesizeSpans(ctx context.Context, cfg reporterConfig, stderr io.Writer) {
	if cfg.SkipMessageSpans {
		fmt.Fprintf(stderr, "tide-reporter: self-instrumenting vendor — skipping message-span synthesis (D-05)\n")
		return
	}
	eventsPath := filepath.Join(cfg.Workspace, "envelopes", cfg.TaskUID, "events.jsonl")
	inJSONPath := filepath.Join(cfg.Workspace, "envelopes", cfg.TaskUID, "in.json")
	sentinelPath := filepath.Join(cfg.Workspace, "envelopes", cfg.TaskUID, ".spans-emitted")

	if _, err := os.Stat(sentinelPath); err == nil {
		fmt.Fprintf(stderr,
			"tide-reporter: spans already emitted for task %s (sentinel present) — idempotent skip\n", cfg.TaskUID)
		return
	}

	parentCtx := otelai.ExtractRemoteParent(ctx, cfg.TraceParent)
	if cfg.TraceParent == "" {
		fmt.Fprintf(stderr, "tide-reporter: no --traceparent supplied — spans emit unparented\n")
	}

	calls, err := reporter.ReconstructConversation(eventsPath, inJSONPath, cfg.Workspace)
	if err != nil {
		// D-11 tolerant posture: a read error (e.g. one oversized line
		// tripping bufio.ErrTooLong) still yields the calls reconstructed
		// before it — emit them with the tail call marked Degraded rather
		// than discarding the whole conversation's telemetry.
		fmt.Fprintf(stderr, "tide-reporter: reconstruct conversation (partial, %d calls recovered): %v\n", len(calls), err)
		if n := len(calls); n > 0 {
			calls[n-1].Degraded = true
		}
	}
	if len(calls) == 0 {
		return
	}

	tracer := otel.Tracer("tide.reporter")
	artifactPath := "envelopes/" + cfg.TaskUID + "/events.jsonl"
	err = reporter.EmitSpans(
		parentCtx, tracer, calls, artifactPath,
		cfg.SessionID, cfg.MetadataJSON, splitTags(cfg.TagsCSV),
		cfg.AttemptID, cfg.LoopRunID,
	)
	if err != nil {
		fmt.Fprintf(stderr, "tide-reporter: emit spans: %v\n", err)
		return
	}
	if werr := os.WriteFile(sentinelPath, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644); werr != nil {
		fmt.Fprintf(stderr, "tide-reporter: write spans-emitted sentinel: %v\n", werr)
	}
}
