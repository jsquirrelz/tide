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

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Phase 34 (D-02/D-03/D-07) shared git-writer helpers. Every Job that merges
// into or pushes the run branch — wave-integration Jobs and boundary-push
// Jobs at all four levels — is labeled with these two keys so a live
// client.List can find in-flight writers before dispatching another
// (gitWriterInFlightCount) and so the cumulative Succeeded-branch set can be
// recomputed from the cluster on every trigger (succeededTaskBranches).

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
