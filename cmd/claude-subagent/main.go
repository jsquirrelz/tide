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

// Command claude-subagent — Phase 3 real-Claude swap of stub-subagent. Thin
// shim: load EnvelopeIn → anthropic.Run → write EnvelopeOut. Ignores the
// envelope's Dev struct (PATTERNS.md line 442 / D-F1).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/jsquirrelz/tide/internal/harness"
	"github.com/jsquirrelz/tide/internal/subagent/anthropic"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// parsePricingOverridesFromEnv reads TIDE_PRICING_OVERRIDES_JSON and parses it.
// An empty or missing env var returns a nil map (no overrides). An invalid JSON
// value logs a loud stderr warning and returns nil (bad override must not fail
// the session — Plan 14-05 validates at manager startup; this is defense in depth).
func parsePricingOverridesFromEnv(stderr io.Writer) map[string]pkgdispatch.PriceOverride {
	raw := os.Getenv("TIDE_PRICING_OVERRIDES_JSON")
	if raw == "" {
		return nil
	}
	overrides, err := pkgdispatch.ParsePricingOverrides(raw)
	if err != nil {
		fmt.Fprintf(stderr, "pricing: invalid TIDE_PRICING_OVERRIDES_JSON, ignoring overrides: %v\n", err)
		return nil
	}
	return overrides
}

type anthropicRunner interface {
	Run(ctx context.Context, in pkgdispatch.EnvelopeIn) (pkgdispatch.EnvelopeOut, error)
}

var newSubagent = func(
	claudeBinary, workspaceRoot string,
	pricingOverrides map[string]pkgdispatch.PriceOverride,
) anthropicRunner {
	return anthropic.New(anthropic.Options{
		ClaudeBinary:     claudeBinary,
		WorkspaceRoot:    workspaceRoot,
		PricingOverrides: pricingOverrides,
	})
}
var ensureWorktreeFunc = harness.EnsureWorktree
var commitWorktreeFunc = func(worktreeDir, taskUID string) (plumbing.Hash, bool, error) {
	return harness.CommitWorktree(worktreeDir, taskUID)
}

func main() {
	fs := flag.NewFlagSet("claude-subagent", flag.ExitOnError)
	envelopePath := fs.String("envelope-path", "",
		"path to EnvelopeIn JSON (default: $TIDE_ENVELOPE_PATH or /workspace/envelopes/$TIDE_TASK_UID/in.json)")
	workspaceRoot := fs.String("workspace-root", "/workspace", "PVC mount root")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	// Resolve envelope path: flag → $TIDE_ENVELOPE_PATH → per-task-uid default.
	// This MUST match stub-subagent (cmd/stub-subagent/main.go) and the
	// controller's write location, which is /workspace/envelopes/$TIDE_TASK_UID/in.json
	// (the controller passes no --envelope-path arg, so it relies on this default).
	// The previous hardcoded /workspace/envelopes/in.json default did not include
	// the per-task-uid subdirectory, so the real claude planner/executor could never
	// find its input envelope. Only surfaced in live real-Claude runs — CI exercises
	// the stub, whose default already matched.
	if *envelopePath == "" {
		if p := os.Getenv("TIDE_ENVELOPE_PATH"); p != "" {
			*envelopePath = p
		} else {
			*envelopePath = fmt.Sprintf("/workspace/envelopes/%s/in.json", os.Getenv("TIDE_TASK_UID"))
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	os.Exit(run(ctx, *envelopePath, *workspaceRoot, os.Stdout, os.Stderr))
}

// run is the testable entry point. Does NOT branch on env.Dev.TestMode.
//
// Every exit path maps to an explicit [pkgdispatch.TerminalReason] per the
// 50-PATTERNS.md mapping table (D-02/EXEC-02 — "never a silent default"):
//
//	invalid-envelope       -> invalid_output
//	worktree-setup-failed  -> tool_failure
//	subagent-error         -> tool_failure
//	commit-failed          -> tool_failure
//	empty-diff             -> blocked
//	(success)              -> completed (set by anthropic.Run()'s base literal;
//	                          not re-set here)
//
//nolint:unparam // stdout is part of the shared subagent-binary (stdout, stderr) entry-point contract
func run(ctx context.Context, envelopePath, workspaceRoot string, stdout, stderr io.Writer) int {
	outPath := filepath.Join(filepath.Dir(envelopePath), "out.json")
	env, err := harness.ReadEnvelopeIn(envelopePath)
	if err != nil {
		// env does not exist yet at this failure point, so the envelope
		// carries empty LoopRunID/AttemptID — unavoidable; the controller's
		// synthetic fallback (Plan 50-06) covers span identity for this case.
		return failOut(stderr, outPath, pkgdispatch.EnvelopeIn{}, err, 2, "invalid-envelope",
			pkgdispatch.TerminalReasonInvalidOutput)
	}
	if err := ensureWorktreeFunc(env, workspaceRoot, env.Branch); err != nil {
		return failOut(stderr, outPath, env, err, 1, "worktree-setup-failed", pkgdispatch.TerminalReasonToolFailure)
	}
	// D-02: read pricing overrides from TIDE_PRICING_OVERRIDES_JSON env.
	// Invalid JSON logs a loud warning and falls back to compiled table (defense in depth).
	pricingOverrides := parsePricingOverridesFromEnv(stderr)
	out, runErr := newSubagent("claude", workspaceRoot, pricingOverrides).Run(ctx, env)
	if runErr != nil {
		fmt.Fprintf(stderr, "claude-subagent: %v\n", runErr)
		out = failEnvelope(env, runErr, 1, "subagent-error", pkgdispatch.TerminalReasonToolFailure)
	}
	// EXEC-02/EXEC-03: only a run anthropic.Run() classified "completed" enters
	// the commit path. A run that already terminated cap_exceeded / tool_failure
	// / invalid_output is returned as (out, nil) with that reason stamped — it
	// must be written verbatim. Without the TerminalReasonCompleted gate the
	// commit branch would downgrade an already-classified failure (a capped run
	// with no diff shipping as blocked, a commit error rebuilding a cap_exceeded
	// run as tool_failure) and commit a suspect capped run's partial work as a
	// normal head commit — defeating the exact classification Phase 51 consumes.
	//
	// Gated on env.IsRepoWriteCapable() (Role=="executor" || Rung!=""), not a
	// locally re-spelled env.Role=="executor" — plan 57-18 gap closure. 57-17
	// wired cmd.Dir and a prompt directive telling a rung-marked planner
	// sibling to `git commit` itself via its OWN Bash tool call, but a live
	// cheap-tier lap showed that call never lands: `--permission-mode
	// acceptEdits` (this package's claude CLI invocation, see subagent.go)
	// auto-approves only the Write/Edit tools, not Bash, so the model's own
	// commit attempt is silently denied in this headless run and the sibling
	// reports exitCode=0/Succeeded having written PLAN.md/children/*.json but
	// never run `git add`/`git commit` — DEFECTS.md #2 was only half-closed.
	// The LangGraph sibling never had this gap: its commit is this SAME kind
	// of deterministic post-loop step (verifier.commit.commit_worktree),
	// never an agent-invoked tool. This mirrors that discipline on the Go
	// side for every write-capable dispatch, not just executors — safe for
	// the executor path too since CommitWorktree stages+commits unconditionally
	// and creates no empty commit, so a planner that DID commit via its own
	// Bash call (e.g. a non-restricted future permission mode) hits isEmpty
	// and no-ops here.
	if runErr == nil && env.IsRepoWriteCapable() && out.TerminalReason == pkgdispatch.TerminalReasonCompleted {
		worktreeDir := filepath.Join(workspaceRoot, "worktrees", env.TaskUID)
		hash, isEmpty, commitErr := commitWorktreeFunc(worktreeDir, env.TaskUID)
		if commitErr != nil {
			// EXEC-03: preserve the RunEvidence anthropic.Run() already
			// assembled (Model/PromptVersion/RuntimeVersion/Commands) — a commit
			// failure is a routine executor failure mode and must stay
			// debuggable, not lose provenance to a from-scratch failEnvelope.
			failed := failEnvelope(env, commitErr, 1, "commit-failed", pkgdispatch.TerminalReasonToolFailure)
			failed.RunEvidence = out.RunEvidence
			out = failed
		} else if isEmpty {
			out.ExitCode = 1
			out.Result = "empty-diff"
			out.Reason = "executor produced no changes in worktree"
			out.TerminalReason = pkgdispatch.TerminalReasonBlocked
		} else {
			out.Git = &pkgdispatch.GitOutput{HeadSHA: hash.String()}
			// D-03/EXEC-03: complete the RunEvidence the anthropic layer
			// started (Model/PromptVersion/RuntimeVersion/Commands) with the
			// changed-file manifest from the commit CommitWorktree just made.
			completeRunEvidenceWithChangedFiles(stderr, &out, worktreeDir)
		}
	}
	// Phase 56 FAN-01 D-04: a judge reduce dispatch (Role=="reduce") never
	// commits — its ONLY output is the winner selection task_reduce.tmpl
	// instructs it to write to reduce.json, in the same envelope directory
	// out.json lives in. A missing file (a run that never reached the write,
	// or a non-"reduce" dispatch) is not an error here — the controller's
	// fail-closed winner validation (D-08/D-09) already treats a nil
	// EnvelopeOut.Reduce identically to an empty winner name.
	if runErr == nil && env.Role == "reduce" && out.TerminalReason == pkgdispatch.TerminalReasonCompleted {
		outcome, rErr := readReduceOutcome(filepath.Dir(outPath))
		if rErr != nil {
			fmt.Fprintf(stderr, "claude-subagent: read reduce.json: %v\n", rErr)
		}
		out.Reduce = outcome
	}
	if err := writeEnvelope(outPath, out); err != nil {
		fmt.Fprintf(stderr, "claude-subagent: write out.json: %v\n", err)
		return 2
	}
	return out.ExitCode
}

// completeRunEvidenceWithChangedFiles fetches the bounded changed-file
// manifest for worktreeDir's HEAD commit and merges it onto out.RunEvidence
// (creating one if the anthropic layer left it nil). A manifest error is
// non-fatal — evidence collection never fails a successful attempt; it logs
// to stderr and leaves ChangedFiles empty.
func completeRunEvidenceWithChangedFiles(stderr io.Writer, out *pkgdispatch.EnvelopeOut, worktreeDir string) {
	files, total, manifestErr := harness.ChangedFileManifest(worktreeDir, pkgdispatch.MaxRunEvidenceChangedFiles)
	if manifestErr != nil {
		fmt.Fprintf(stderr, "claude-subagent: changed-file manifest: %v\n", manifestErr)
		return
	}
	evidence := pkgdispatch.RunEvidence{}
	if out.RunEvidence != nil {
		evidence = *out.RunEvidence
	}
	evidence.ChangedFiles = files
	evidence.ChangedFileTotal = total
	bounded := evidence.Bounded()
	out.RunEvidence = &bounded
}

// readReduceOutcome reads reduce.json ({"winner":"<task-name>"}) from dir
// (the sibling of out.json) into a *pkgdispatch.ReduceOutcome for a
// Role=="reduce" dispatch (Phase 56 FAN-01 D-04's judge strategy). A missing
// file returns (nil, nil) — not an error: only a judge dispatch ever
// produces it, and a genuinely failed judge attempt (model never wrote the
// file) must fall through to a nil Reduce, which the controller's
// fail-closed winner validation already treats as an invalid winner (empty),
// never guessing a default (D-08/D-09, the P51 nil-verdict-relay lesson). A
// present-but-malformed file returns a non-nil error for stderr visibility;
// the caller still proceeds with a nil outcome rather than failing the whole
// dispatch — the SAME fail-closed controller-side validation covers it.
func readReduceOutcome(dir string) (*pkgdispatch.ReduceOutcome, error) {
	data, err := os.ReadFile(filepath.Join(dir, "reduce.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read reduce.json: %w", err)
	}
	var outcome pkgdispatch.ReduceOutcome
	if err := json.Unmarshal(data, &outcome); err != nil {
		return nil, fmt.Errorf("parse reduce.json: %w", err)
	}
	return &outcome, nil
}

// failEnvelope builds a failure-shaped EnvelopeOut. TaskUID/LoopRunID/AttemptID
// are echoed from env — env is the zero value at the one call site
// (invalid-envelope) that fails before an envelope was successfully read, so
// those fields are empty there by construction, not by omission.
func failEnvelope(env pkgdispatch.EnvelopeIn, err error, exitCode int, result string,
	terminalReason pkgdispatch.TerminalReason,
) pkgdispatch.EnvelopeOut {
	return pkgdispatch.EnvelopeOut{
		APIVersion: pkgdispatch.APIVersionV1Alpha1, Kind: pkgdispatch.KindTaskEnvelopeOut,
		TaskUID: env.TaskUID, ExitCode: exitCode, Result: result, Reason: err.Error(),
		CompletedAt:    time.Now().UTC(),
		TerminalReason: terminalReason,
		LoopRunID:      env.LoopRunID,
		AttemptID:      env.AttemptID,
	}
}

func failOut(stderr io.Writer, outPath string, env pkgdispatch.EnvelopeIn, err error, exitCode int, result string,
	terminalReason pkgdispatch.TerminalReason,
) int {
	fmt.Fprintf(stderr, "claude-subagent: %v\n", err)
	_ = writeEnvelope(outPath, failEnvelope(env, err, exitCode, result, terminalReason))
	return exitCode
}

func writeEnvelope(path string, out pkgdispatch.EnvelopeOut) error {
	// Write the full envelope to the PVC (audit artifact + reporter Job input).
	// This is UNCHANGED — out.json on the PVC carries ChildCRDs + verbose Result.
	if err := harness.WriteEnvelopeOut(path, out); err != nil {
		return err
	}
	// Write only the tiny TerminationStub to the termination message path.
	// The stub carries ExitCode/Reason/Usage/HeadSHA and stays <4KB regardless
	// of ChildCRDs or Result size (#11 root cause fix; T-09-03 mitigation).
	stub := pkgdispatch.NewTerminationStub(out)
	data, _ := json.Marshal(stub)
	tp := os.Getenv("TIDE_TERMINATION_MESSAGE_PATH")
	if tp == "" {
		tp = "/dev/termination-log"
	}
	_ = os.WriteFile(tp, data, 0o644)
	return nil
}
