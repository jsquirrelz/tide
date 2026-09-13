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

// Package owner — see owner.go for package overview.
//
// This file provides the canonical project-label helper (CUTS-01 / D-01).
// Every child CR create site must call StampProjectLabel before c.Create()
// so that tideproject.k8s/project is present from birth, enabling
// label-filtered discovery by `tide approve` and the dashboard.
package owner

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LabelProject is the canonical TIDE project label key.
// All child CRs created by the reporter or a reconciler must carry this
// label so that `tide approve` label-filtered discovery finds them on the
// first call (CUTS-01 run-1 finding-6).
const LabelProject = "tideproject.k8s/project"

// LabelProjectUID pins the owning Project's IDENTITY, not just its name —
// the same key the dispatch Jobs have always carried for receipt binding.
// Names survive delete-and-recreate; UIDs never do. Resolvers refuse a
// name-resolved Project whose UID contradicts this anchor (260910-jvl open
// finding: historical attribution under mutable ancestor references), so a
// recreated or re-pointed ancestor can never inherit the original's gate
// policy, budget, memory scope or git push target. Absent on legacy
// objects → resolvers keep the historical name-trusting behavior.
const LabelProjectUID = "tideproject.k8s/project-uid"

// LabelWavePaused is stamped on Tasks by PlanReconciler's wave-pause gate
// (value is the paused wave index) and read by the Task dispatch gate and
// git_writer's cumulative-branch scan to hold dispatch/integration at an
// unapproved wave boundary. Cleared by PlanReconciler on wave-approve.
const LabelWavePaused = "tideproject.k8s/wave-paused"

// LabelWaveIndex is stamped on Tasks by the global wave aggregator
// (WaveReconciler/ProjectReconciler) and read by the project status
// roll-up, the dashboard waves/execution-dag API, and the tide CLI to
// group Tasks by their derived global wave.
const LabelWaveIndex = "tideproject.k8s/wave-index"

// LabelAttempt is stamped on dispatch Jobs by the podjob jobspec builder
// (value is the current attempt number) and read by TaskReconciler's
// retry-accounting scan to compute the next attempt.
const LabelAttempt = "tideproject.k8s/attempt"

// LabelTidepoolGroup identifies the tidepool group a sibling or reduce CR
// belongs to. Value is the reduce CR's name — the group ID (Phase 56
// FAN-01 D-15).
const LabelTidepoolGroup = "tideproject.k8s/tidepool-group"

// LabelTidepoolRole distinguishes a tidepool member's role within its
// group: "sibling" or "reduce" (Phase 56 FAN-01 D-15).
const LabelTidepoolRole = "tideproject.k8s/tidepool-role"

// LabelTidepoolIndex carries a sibling's position within its group
// ("0".."N-1"); absent on the reduce CR (Phase 56 FAN-01 D-15).
const LabelTidepoolIndex = "tideproject.k8s/tidepool-index"

// LabelTidepoolWinner is stamped "true" on exactly one sibling by the
// reduce outcome — the D-07 branch-per-sibling integration marker: only the
// winner's git ref integrates into the node's real output line (Phase 56
// FAN-01 D-15).
const LabelTidepoolWinner = "tideproject.k8s/tidepool-winner"

// LabelVerifySeat is stamped on each verifier Job/Pod in a judge panel
// (Phase 58 FAN-03) at Job-create time — the value distinguishes K parallel
// same-attempt verifier pods ("0".."K-1"), the selection key
// ReadVerifierPanelOut groups terminated pod messages by. Absent on a
// single-verifier (non-panel) dispatch.
const LabelVerifySeat = "tideproject.k8s/verify-seat"

// LabelFilterVerifier is stamped "true" on a generate-and-filter round's
// K=1 per-candidate filter-verifier Job/Pod (Phase 59 FAN-04, code review
// WR-02). The filter-verifier is built with the CANDIDATE's own UID as its
// task-uid label plus role=verifier/attempt=1 — the exact triple the
// candidate's OWN task-level verifier pod would carry — so this label is
// the load-bearing disambiguator: ReadVerifierOut (the candidate's own
// verify loop) skips pods carrying it, and ReadFilterVerifierOut (the
// round's verdict fold) selects ONLY pods carrying it. Absent on every
// other dispatch class.
const LabelFilterVerifier = "tideproject.k8s/filter-verifier"

// LabelGenerateFilterHost is stamped "true" on a scratch Plan/Phase created
// by ensureRungHostingChain (Phase 59 FAN-04 D-17) — a materialization
// anchor synthesized to give a phase/milestone/project-rung generate-and-
// filter round a valid PlanRef, never a real planning artifact. The four
// seam reconcilers check this label FIRST in their own
// reconcilePlannerDispatch and short-circuit without dispatching — a
// scratch host CR must never itself be dispatched as a planner
// (T-59-07-02).
const LabelGenerateFilterHost = "tideproject.k8s/generate-filter-host"

// LabelSupersededByRescope is stamped on a rescoped node's pre-existing
// direct children at RESCOPE-TRIGGER time — reconcileRescope Step 2
// (internal/controller/rescope_hold.go), the moment the hold goes on, NOT at
// approval (IN-03 corrected the reverse claim; the distinction is
// load-bearing — the label exists precisely so the old children are already
// selectable and already excluded from idempotency guards while the re-plan
// is still parked). Value is the triggering spec.rescope.revision.
//
// READ at three points: the D-01 supersede cascade selects the old subtree by
// exact revision match at approval time; the four reconcilers' idempotency
// guards and the reporter's ChildrenAlreadyMaterialized exclude labelled
// children so a fresh re-plan can materialize its own; and the reporter
// refuses a fresh child whose name collides with a labelled one (CR-04).
// Re-stamped to the current revision when the operator revises again before
// approving, so no earlier generation is stranded on a stale value (CR-02).
//
// Label-indexed rather than an unbounded name list in status (PERSIST-02).
const LabelSupersededByRescope = "tideproject.k8s/superseded-by-rescope"

// StampProjectLabel stamps the canonical tideproject.k8s/project label on obj.
// Must be called at every child CR create site BEFORE c.Create().
//
// Semantics:
//   - No-op when projectName is empty (fail-open: don't prevent creation when
//     the parent label is absent — RESEARCH Pitfall 1).
//   - Lazily initialises the labels map when nil.
//   - Overwrites any pre-existing tideproject.k8s/project value, including
//     LLM-authored labels (Tampering mitigation T-15-01: the authoritative
//     parent label wins, same doctrine as stampParentRef).
func StampProjectLabel(obj metav1.Object, projectName string) {
	if projectName == "" {
		return
	}
	labels := obj.GetLabels()
	if labels == nil {
		labels = make(map[string]string)
	}
	labels[LabelProject] = projectName
	obj.SetLabels(labels)
}

// StampProjectUIDLabel stamps the LabelProjectUID identity anchor. Same
// semantics as StampProjectLabel: no-op on empty (fail-open at creation
// windows where the UID is not in hand), lazily initialises, and overwrites
// any pre-existing value — the authoritative parent identity wins over an
// LLM-authored label (T-15-01 doctrine).
func StampProjectUIDLabel(obj metav1.Object, projectUID string) {
	if projectUID == "" {
		return
	}
	labels := obj.GetLabels()
	if labels == nil {
		labels = make(map[string]string)
	}
	labels[LabelProjectUID] = projectUID
	obj.SetLabels(labels)
}
