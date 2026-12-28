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

package podjob

import (
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// JobKind discriminates planner from executor Jobs for caps-default purposes.
// Phase 04.1 P1.3 introduces this discriminator so that DefaultCaps can apply
// a Kind-specific wall-clock floor: executor pods need image pull + scheduler
// delay + init container; planner pods need that PLUS Anthropic API call
// latency (per RESEARCH.md §P1.3).
//
// Plan 04.1-05 (P1.2) extends BuildJobSpec's BuildOptions with a Kind field
// that propagates through to DefaultCaps; until that lands, the only consumer
// is the executor path (task_controller.go + jobspec.go for task Jobs), which
// always passes JobKindExecutor.
type JobKind string

const (
	JobKindExecutor JobKind = "executor" // Phase 2 task dispatch — 7200s floor
	JobKindPlanner  JobKind = "planner"  // Phase 3 planner dispatch — 1800s floor
	JobKindVerifier JobKind = "verifier" // Phase 51 verifier dispatch — 3600s floor (TASK-04)
)

// executorCapsFloorSeconds is the wall-clock limit of an executor Job when caps
// is nil or caps.WallClockSeconds <= 0. It is a safety net for a run that hangs,
// not a measure of how long a Task should take: the worker itself ends a run that
// stops changing its files (verifier/agent.py, IDLE_ROUNDS_PER_REMINDER), one
// request has its own timeout, and work that the limit cuts off is kept for the
// next attempt.
//
// It was 300, 480 and then 1200 seconds. Each value was sized to the slowest run
// seen so far, and each time a slower model or a larger Task lost working runs to
// it. Token-mint validity tracks this value through DefaultCaps.
const executorCapsFloorSeconds int32 = 7200

// plannerCapsFloorSeconds is the minimum wall-clock budget applied to planner
// Jobs (Stage planner dispatch) when caps is nil or
// caps.WallClockSeconds <= 0. Sized to cover executor floor + Anthropic API
// call latency on planner pods (RESEARCH.md §P1.3).
//
// Raised 600→1800 after dogfood run 1 (2026-06-11, verified live): heavyweight
// Opus plan-planner sessions ran ~11+ min, well past the 600s floor, and were
// killed by the Job's activeDeadlineSeconds (=floor+grace=660s) — exitCode -1,
// partial envelope flush, EnvelopeReadFailed. 8 planner dispatches were lost
// this way in one run (alongside 10+ tasks on the executor floor). Token-mint
// validity tracks the same floor via DefaultCaps.
const plannerCapsFloorSeconds int32 = 1800

// verifierCapsFloorSeconds is the minimum wall-clock budget applied to
// verifier Jobs (Task-loop evaluator dispatch) when caps is nil or
// caps.WallClockSeconds <= 0. Phase 51 TASK-04: the verifier runs a
// read-only LangGraph evaluator that executes the locked gate command(s)
// out-of-band (a real test/build invocation) and makes one LLM judge pass
// over the resulting evidence — no code-authoring tool loop like the
// executor's — so the floor is deliberately shorter than
// executorCapsFloorSeconds while still giving the gate command(s) + judge
// round-trip real headroom. Claude's Discretion (51-04-PLAN.md); re-raise if
// a live run shows verifier Jobs hitting DeadlineExceeded, mirroring how
// executorCapsFloorSeconds and plannerCapsFloorSeconds were each raised
// after a real run surfaced kills.
//
// Raised 900→3600 when a check began to record what it observes for every
// requirement and to compare each doubtful result by itself: one check of a
// Stage with eight criteria on a slow local model used all 900 seconds.
const verifierCapsFloorSeconds int32 = 3600

// DefaultCaps returns a *Caps with the Kind-appropriate wall-clock floor
// applied. If caps is non-nil and WallClockSeconds > 0, returns caps unchanged
// (no allocation; operator-set values are always honored regardless of Kind).
// Otherwise returns a NEW *Caps with WallClockSeconds set to executorCapsFloorSeconds
// (kind=JobKindExecutor), plannerCapsFloorSeconds (kind=JobKindPlanner), or
// verifierCapsFloorSeconds (kind=JobKindVerifier) and any non-zero fields
// from the input preserved (Iterations, InputTokens, OutputTokens —
// operator-set caps on other dimensions are NOT clobbered).
//
// Used by:
//   - internal/dispatch/podjob/jobspec.go (activeDeadlineSeconds derivation, Kind from BuildOptions)
//   - the Stage dispatch sites' token mint (credproxy.Sign validity)
//
// A nil-caps unit test (caps_test.go) asserts that both consumers' derived
// deadlines match within DefaultWallClockGraceSeconds for EACH Kind, which the
// structural routing makes a tautology — the test fails only if a future
// maintainer routes one consumer around this helper.
func DefaultCaps(caps *tidev1alpha3.Caps, kind JobKind) *tidev1alpha3.Caps {
	if caps != nil && caps.WallClockSeconds > 0 {
		return caps
	}
	floor := executorCapsFloorSeconds
	switch kind {
	case JobKindPlanner:
		floor = plannerCapsFloorSeconds
	case JobKindVerifier:
		floor = verifierCapsFloorSeconds
	}
	out := tidev1alpha3.Caps{
		WallClockSeconds: floor,
	}
	if caps != nil {
		if caps.Iterations > 0 {
			out.Iterations = caps.Iterations
		}
		if caps.InputTokens > 0 {
			out.InputTokens = caps.InputTokens
		}
		if caps.OutputTokens > 0 {
			out.OutputTokens = caps.OutputTokens
		}
	}
	return &out
}
