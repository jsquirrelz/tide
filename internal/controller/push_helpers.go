/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// CloneOptions carries the clone-mode arguments. Clone is a one-time op
// at Project creation; no Branch/SHA, no commit message — the push Job
// binary handles cloning into <workspace>/repo.git.
type CloneOptions struct {
	// TidePushImage is the image ref for the tide-push container (the binary
	// dispatches on --mode).
	TidePushImage string

	// RunBranch is the per-run branch name (D-B6 format `tide/run-<project>-<unix>`).
	// When non-empty, the clone Job passes --run-branch to tide-push so it
	// calls EnsureRunBranch + provisions the run worktree after the bare clone.
	// Empty means no run branch is provisioned (backward-compat).
	RunBranch string

	// BaseRef is the optional operator-selected ref the run branch is created
	// from (Phase 35 D-01: branch, tag, full 40-hex SHA, or refs/-qualified
	// path). When non-empty the clone Job passes --base-ref to tide-push, which
	// resolves it inside EnsureRunBranch — the single resolution site (D-04);
	// there is no controller-side ls-remote preflight. Empty means the remote
	// default branch (HEAD), unchanged behavior.
	BaseRef string
}

// pushSAName is the dedicated ServiceAccount for the tide-push Job pod.
// Helm chart in plan 03-09 grants it `secrets get` on
// project.Spec.Git.CredsSecretRef ONLY (D-B1 least-privilege).
const pushSAName = "tide-push"

// pushContainerName is the single container's name in the clone-mode Job
// spec.
const pushContainerName = "push"

// pushWorkspaceVolume is the volume name for the per-Project PVC mount.
// Matches the buildInitJob pattern in project_controller.go.
const pushWorkspaceVolume = "project-workspace"

// buildCloneJob constructs the K8s batchv1.Job that performs the
// Project's one-time initial bare-clone into /workspace/repo.git.
//
// Identity:
//
//   - Name: fmt.Sprintf("tide-clone-%s", project.UID). Clone is a
//     one-time op; keeping a deterministic-per-Project name lets the reconciler
//     idempotently detect "clone already attempted" via Get on the
//     known name.
//
// Pod spec: the tide-push SA, envFrom for the PAT (private repo clones need
// it; public repos ignore it), and the PVC mounted at /workspace, with args
// --mode=clone --repo-url=....
func buildCloneJob(project *tideprojectv1alpha3.Project, pvcName string, opts CloneOptions, scheme *runtime.Scheme) *batchv1.Job {
	args := []string{
		"--mode=clone",
		"--repo-url=" + project.Spec.Git.RepoURL,
		"--workspace=/workspace",
		// Phase 35 D-05: --project-uid keys the clone envelope's PVC path
		// (<workspace>/envelopes/clone/<uid>.json). Passed unconditionally so
		// tide-push always writes the provenance copy that carries baseSHA back.
		"--project-uid=" + string(project.UID),
	}
	if opts.RunBranch != "" {
		// B6: pass --run-branch so tide-push calls EnsureRunBranch + provisions
		// the run worktree during the clone phase (B5). This ensures the run
		// worktree exists before any executor is dispatched.
		args = append(args, "--run-branch="+opts.RunBranch)
	}
	if opts.BaseRef != "" {
		// Phase 35 D-01/D-04: base the run branch off this ref; tide-push
		// resolves it inside EnsureRunBranch (the single resolution site). An
		// unresolvable value surfaces as an exit-2 baseref-unresolvable envelope.
		args = append(args, "--base-ref="+opts.BaseRef)
	}

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("tide-clone-%s", project.UID),
			Namespace: project.Namespace,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:            new(int32(2)),
			TTLSecondsAfterFinished: new(int32(300)),
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy:      corev1.RestartPolicyNever,
					ServiceAccountName: pushSAName,
					SecurityContext: &corev1.PodSecurityContext{
						FSGroup: new(int64(1000)),
						// RunAsUser MUST accompany RunAsGroup — the docker/CRI runtime
						// rejects the sandbox ("runAsGroup is specified without a
						// runAsUser") otherwise. 65532 is the tide-push image's nonroot
						// user (D-G3); set explicitly here so the pod-level RunAsGroup
						// is valid.
						RunAsUser: new(int64(65532)),
						// RunAsGroup pins the primary gid to 1000 so files this Job
						// writes on the shared PVC are group-owned 1000, matching the
						// executor (which also runs RunAsGroup=1000). Cross-uid PVC
						// sharing between the clone/push Job (uid 65532) and the
						// executor (uid 1000) requires a shared PRIMARY group; fsGroup
						// is supplemental-only and does not set the gid of created files.
						RunAsGroup: new(int64(1000)),
					},
					Volumes: []corev1.Volume{
						{
							Name: pushWorkspaceVolume,
							VolumeSource: corev1.VolumeSource{
								PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: pvcName,
								},
							},
						},
					},
					Containers: []corev1.Container{
						{
							Name:  pushContainerName,
							Image: opts.TidePushImage,
							Args:  args,
							EnvFrom: []corev1.EnvFromSource{
								{
									SecretRef: &corev1.SecretEnvSource{
										LocalObjectReference: corev1.LocalObjectReference{
											Name: project.Spec.Git.CredsSecretRef,
										},
									},
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      pushWorkspaceVolume,
									MountPath: "/workspace",
									SubPath:   fmt.Sprintf("%s/workspace", project.UID),
								},
							},
							// Phase 35 D-05: termination-message wiring. tide-push writes the
							// CloneResult envelope to /dev/termination-log; the
							// ProjectReconciler reads it off the pod's
							// Terminated.Message to classify baseref-unresolvable and
							// stamp baseSHA — without this the envelope never reaches
							// the controller. FallbackToLogsOnError covers a container
							// that died before writing the file.
							TerminationMessagePath:   "/dev/termination-log",
							TerminationMessagePolicy: corev1.TerminationMessageFallbackToLogsOnError,
						},
					},
				},
			},
		},
	}

	_ = owner.EnsureOwnerRef(job, project, scheme)

	return job
}

// WR-04 fix: joinCSV deleted in favor of strings.Join at the single call
// site above. The original helper rebuilt a CSV via O(n²) string concat;
// strings.Join is O(n) and shipping in the stdlib.
