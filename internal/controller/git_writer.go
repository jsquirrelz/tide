/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"encoding/json"
	"sort"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// Phase 34 (D-02/D-03/D-07) shared git-writer helpers. Every Job that merges
// into or pushes the run branch — wave-integration Jobs and boundary-push
// Jobs at all four levels — is labeled with these two keys so a live
// client.List can find in-flight writers before dispatching another
// (gitWriterInFlightCount) and so the cumulative Succeeded-branch set can be
// recomputed from the cluster on every trigger (succeededTaskBranches).

const (
	// gitWriterRoleLabelKey / gitWriterRoleLabelValue mark every Job that
	// merges into or pushes the run branch (wave-integration + boundary
	// push, all four levels). Mirrors the `tideproject.k8s/role: planner`
	// label consumed by plannerInFlightCount (dispatch_helpers.go).
	gitWriterRoleLabelKey   = "tideproject.k8s/role"
	gitWriterRoleLabelValue = "git-writer"
)

// succeededTaskBranches returns the sorted, deterministic list of worktree
// branch names (tide/wt-<uid>) for every Task CR in namespace ns labeled
// tideproject.k8s/project=projectName whose Status.Phase is "Succeeded".
// Empty (nil) slice when no Task has Succeeded yet.
//
// This is the D-03/D-07 cumulative Succeeded-branch set: computed via a live
// List at dispatch time inside the shared trigger, never cached in .status
// (the completeness verdict is always recomputed from git downstream —
// STATE.md binding constraint). sort.Strings gives deterministic Job args
// across retries so a re-dispatch after a transient failure is byte-for-byte
// the same --integrate-task-branches value.
//
// Phase 56 FAN-01 D-07 tidepool exception: "every Succeeded Task's work
// belongs in the run branch" no longer holds unconditionally once a Task
// carries a tidepool role label. A reduce-role Task's own branch NEVER
// integrates — its work product is a winner SELECTION, not code (Assumption
// A2). A sibling-role Task's branch integrates ONLY when it carries
// LabelTidepoolWinner=="true", the D-08/D-09 fail-closed judge/quorum
// selection stamp (internal/controller/tidepool.go) — an un-stamped
// Succeeded sibling (the loser(s) of the group) is excluded exactly like an
// unapproved wave-paused Task above. An ordinary (non-tidepool) Task carries
// no tidepool-role label and passes through unchanged.
//
// Plan 57-19 + Phase 60 D-03 winner-integration guardrail: a winner-labeled
// sibling that is ALSO rung-marked (Spec.Rung != "") is excluded here too —
// its branch is throwaway by design, never something the run branch
// integrates. The two rung classes reach this exclusion for different
// reasons: a planner-rung winner's real product is carried by the
// child-CRD materialization leg (ensureRungWinnerCarried, tidepool.go),
// never by its deliberately-empty tide/wt-<uid> worktree branch
// (57-06/57-08's airtight envelope channel means a rung planner writes
// nothing a git merge can see) — feeding that empty branch into
// --integrate-task-branches would merge as a silent "Already up to date"
// no-op, the exact false-green 57-18 found. A task-rung winner's branch is
// non-empty (it commits real work, SC2) but is still excluded: D-03's
// shadow-pair contract treats it as evidence for the System loop's floor
// judgment, not as work destined for the run branch. An ordinary
// (non-rung) executor winner (Rung=="") is unaffected: its non-empty
// branch is still the carrier, exactly as before Phase 57.
//
// Phase 64.1 D-02 invariant: the returned slice is ALWAYS non-nil, even when
// zero Tasks have Succeeded. This is load-bearing for buildPushJob's
// integratedBranchesAnnotation stamp — a caller passing this result as
// PushOptions.IntegrateTaskBranches must be able to distinguish "this push
// computed a branch set and it was empty" (non-nil, len 0) from "this push
// never computed a branch set at all" (nil, artifact-class/genfilter-class
// pushes). A nil result here would collapse that distinction and reopen the
// unknown-provenance hole isStaleIntegrationPush exists to close.
func succeededTaskBranches(ctx context.Context, c client.Client, ns, projectName string) ([]string, error) {
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &tasks,
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	); err != nil {
		return nil, err
	}
	// Respect PauseBetweenWaves holds across plans: a task carrying the
	// tideproject.k8s/wave-paused label means its plan is holding at an
	// unapproved wave boundary — that plan's own reconcileWaveBoundary gate
	// refuses to integrate its Succeeded branches, and the cumulative set
	// must not let another plan's writer (or a level boundary push) scoop
	// them past the operator instead. Once approved, the labels clear and
	// the branches join the next writer's set. Best-effort by design: the
	// authoritative hold is the plan-local gate; this closes the cross-plan
	// bypass for the durable (labeled) pause state.
	pausedPlans := make(map[string]bool)
	for i := range tasks.Items {
		if _, paused := tasks.Items[i].Labels[owner.LabelWavePaused]; paused {
			pausedPlans[tasks.Items[i].Spec.PlanRef] = true
		}
	}
	branches := []string{}
	for i := range tasks.Items {
		t := &tasks.Items[i]
		if t.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded || pausedPlans[t.Spec.PlanRef] {
			continue
		}
		// Phase 56 D-07 winner-only integration (see doc comment above): a
		// reduce-role Task's own branch is ALWAYS excluded; a sibling-role
		// Task's branch is excluded unless it carries the winner stamp.
		if role := t.Labels[owner.LabelTidepoolRole]; role != "" {
			if role == "reduce" {
				continue
			}
			if role == tidepoolRoleSibling && t.Labels[owner.LabelTidepoolWinner] != "true" {
				continue
			}
			// Plan 57-19 + Phase 60 D-03: a winner-labeled sibling that also
			// carries a rung (planner OR task) never integrates into the run
			// branch — its branch is throwaway by design, exclude it so it
			// can never reach --integrate-task-branches as a silent no-op
			// merge. The two rung classes reach this exclusion for different
			// reasons: a planner-rung winner carries its product via the
			// child-CRD materialization leg (ensureRungWinnerCarried's
			// resolveRungWinnerParent path); a task-rung winner emits no
			// children at all (D-13) — its committed diff is real work, but
			// D-03's shadow-pair contract still treats it as evidence, not
			// something that lands on the run branch. Either way, this
			// condition never needs a redundant Rung != "task" special
			// case — the existing Rung != "" check already covers both.
			if role == tidepoolRoleSibling && t.Labels[owner.LabelTidepoolWinner] == "true" && t.Spec.Rung != "" {
				continue
			}
		}
		branches = append(branches, pkggit.TaskBranchName(string(t.UID)))
	}
	sort.Strings(branches)
	return branches, nil
}

// gitWriterInFlightCount returns the count of non-terminal git-writer Jobs
// (role=git-writer, project=projectName) in namespace ns, EXCLUDING the Job
// named excludeJobName. The exclusion parameter is Pitfall 7's self-exclusion
// guard: a state machine that dispatches/observes a deterministic Job name
// must not count that same Job as "another" writer in flight, or the D-02
// gate deadlocks on itself (the boundary-push retry loop blocking on the
// very push Job it manages).
//
// Mirrors plannerInFlightCount's shape (dispatch_helpers.go): skip Jobs with
// a DeletionTimestamp (on their way out, must not hold a slot), count only
// non-terminal Jobs via isJobTerminal.
func gitWriterInFlightCount(ctx context.Context, c client.Client, ns, projectName, excludeJobName string) (int, error) {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs,
		client.InNamespace(ns),
		client.MatchingLabels{
			gitWriterRoleLabelKey: gitWriterRoleLabelValue,
			owner.LabelProject:    projectName,
		},
	); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		if jobs.Items[i].Name == excludeJobName {
			continue
		}
		if jobs.Items[i].DeletionTimestamp != nil {
			continue
		}
		if !isJobTerminal(&jobs.Items[i]) {
			n++
		}
	}
	return n, nil
}

// readJobPushEnvelope returns the parsed pushResultEnvelope from the pods
// labeled job-name=jobName, scanning every pod for a terminated container
// carrying a non-empty termination message and preferring the most recently
// created one; (zero, false) when no pod carries a readable envelope.
//
// The scan matters because these Jobs run with BackoffLimit=2 and
// deterministic names reused across delete-and-recreate retries: a running
// retry pod (no termination message) can sort ahead of the failed pod whose
// envelope holds the real classification, and a lingering pod from a prior
// attempt can carry a stale envelope — latest CreationTimestamp (name as the
// tie-break within the same second) picks the attempt that decided the Job's
// terminal state.
//
// Termination-log only — NEVER the shared PVC envelope path (Pitfall 2: the
// PVC copy is keyed by project UID and collides across every push-mode Job
// for the same Project — a failing wave Job would overwrite the boundary
// push's envelope and vice versa). The termination log is per-pod and
// API-server-mediated, so it is collision-free by construction.
//
// Package-level (not a ProjectReconciler method) so PlanReconciler can use it
// to classify wave-integration Job failures (D-09/D-10) without an import
// cycle or method-promotion trick.
func readJobPushEnvelope(ctx context.Context, c client.Client, namespace, jobName string) (pushResultEnvelope, bool) {
	var pods corev1.PodList
	if err := c.List(ctx, &pods,
		client.InNamespace(namespace),
		client.MatchingLabels{"job-name": jobName},
	); err != nil {
		return pushResultEnvelope{}, false
	}
	var best *corev1.Pod
	for i := range pods.Items {
		pod := &pods.Items[i]
		if len(pod.Status.ContainerStatuses) == 0 {
			continue
		}
		term := pod.Status.ContainerStatuses[0].State.Terminated
		if term == nil || term.Message == "" {
			continue
		}
		if best == nil ||
			best.CreationTimestamp.Before(&pod.CreationTimestamp) ||
			(best.CreationTimestamp.Equal(&pod.CreationTimestamp) && pod.Name > best.Name) {
			best = pod
		}
	}
	if best == nil {
		return pushResultEnvelope{}, false
	}
	var env pushResultEnvelope
	if err := json.Unmarshal([]byte(best.Status.ContainerStatuses[0].State.Terminated.Message), &env); err != nil {
		return pushResultEnvelope{}, false
	}
	return env, true
}
