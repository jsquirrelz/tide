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

package controller

import (
	"context"
	"crypto/sha256"
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// rescopeProposalJobDeadline bounds one fetch of an operator branch.
const rescopeProposalJobDeadline = int64(600)

// rescopeProposalJobLabel marks fetch Jobs so finished ones for an earlier
// request can be removed without touching any other tide-push Job.
const rescopeProposalJobLabel = "tideproject.k8s/rescope-proposal"

var rescopeProposalReasons = map[string]string{
	pkggit.RescopeProposalInvalidRequest:    "InvalidRequest",
	pkggit.RescopeProposalRefNotFound:       "RefNotFound",
	pkggit.RescopeProposalNotOnRef:          "CommitNotOnRef",
	pkggit.RescopeProposalNotDescended:      "NotDescendedFromBase",
	pkggit.RescopeProposalHistoryTooWide:    "HistoryTooWide",
	pkggit.RescopeProposalRetentionConflict: "RetentionConflict",
	pkggit.RescopeProposalFetchFailed:       "FetchFailed",
}

// rescopeProposalJobName is deterministic for one Project, branch and commit,
// so replaying a request observes the same Job.
func rescopeProposalJobName(uid types.UID, req stageadmission.RescopeProposalRequest) string {
	return fmt.Sprintf("tide-proposal-%x", sha256.Sum256([]byte(string(uid)+"\x00"+req.RemoteRef+"\x00"+req.Commit)))[:54]
}

func (r *ProjectReconciler) ownProposalJob(job *batchv1.Job, project *tidev1.Project) error {
	return owner.EnsureOwnerRef(job, project, r.Scheme)
}

// buildRescopeProposalJob reuses the clone Job's pod boundary: the tide-push
// ServiceAccount, the Project credential Secret, the Project workspace subPath
// and the termination-message envelope. Only the arguments differ. A failed
// Job is kept as the request's outcome; a verified one is deleted.
func (r *ProjectReconciler) buildRescopeProposalJob(project *tidev1.Project, req stageadmission.RescopeProposalRequest) *batchv1.Job {
	job := buildCloneJob(project, r.sharedPVCName(), CloneOptions{TidePushImage: r.Deps.TidePushImage}, r.Scheme)
	job.Name = rescopeProposalJobName(project.UID, req)
	job.Labels = map[string]string{"tideproject.k8s/project-uid": string(project.UID), rescopeProposalJobLabel: "true"}
	job.Spec.BackoffLimit = new(int32(0))
	job.Spec.TTLSecondsAfterFinished = nil
	job.Spec.ActiveDeadlineSeconds = new(rescopeProposalJobDeadline)
	container := &job.Spec.Template.Spec.Containers[0]
	container.Args = []string{"--mode=fetch-proposal", "--workspace=/workspace", "--project-uid=" + string(project.UID),
		"--proposal-ref=" + req.RemoteRef, "--proposal-commit=" + req.Commit, "--base-sha=" + project.Status.Git.BaseSHA}
	if project.Spec.Git.CredsSecretRef == "" {
		container.EnvFrom = nil
	}
	return job
}

// reconcileStageRescopeProposal serves the Project rescope proposal
// annotation. Git decides the outcome: the condition turns True only when the
// manager itself reads the Project's retained reference at the exact commit
// with narrow history above the base. The Job envelope only explains failure.
// The manager never reads the Project credential, and no ledger is kept.
func (r *ProjectReconciler) reconcileStageRescopeProposal(ctx context.Context, project *tidev1.Project) error {
	raw, ok := project.Annotations[tidev1.AnnotationStageRescopeProposal]
	if !ok {
		return nil
	}
	req, err := stageadmission.ParseRescopeProposalRequest(raw)
	commit := req.Commit
	switch {
	case project.Spec.TopologyMode != tidev1.TopologyModeStages:
		return r.setStageProposalCondition(ctx, project, false, "InvalidRequest", commit, "only Stage Projects retain rescope proposals")
	case err != nil:
		return r.setStageProposalCondition(ctx, project, false, "InvalidRequest", commit, err.Error())
	case !r.StageAdmissionEnabled:
		return r.setStageProposalCondition(ctx, project, false, "StageAdmissionDisabled", commit, "this manager blocks Stage revision admission")
	case !project.Status.Git.CloneComplete || project.Status.Git.BaseSHA == "" || project.Spec.Git == nil || r.StageWorkspaceRoot == "":
		return r.setStageProposalCondition(ctx, project, false, "WorkspaceNotReady", commit, "the Project workspace and base commit are not ready")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return r.setStageProposalCondition(ctx, project, false, "WorkspaceNotReady", commit, err.Error())
	}
	name := rescopeProposalJobName(project.UID, req)
	if err := r.removeFinishedProposalJobs(ctx, project, name); err != nil {
		return err
	}
	if verifyErr := pkggit.VerifyRescopeProposal(ctx, repo, string(project.UID), commit, project.Status.Git.BaseSHA); verifyErr == nil {
		if err := r.removeProposalJob(ctx, project, name); err != nil {
			return err
		}
		return r.setStageProposalCondition(ctx, project, true, "ProposalRetained", commit, "retained from "+req.RemoteRef+" without moving the integration branch")
	}
	var job batchv1.Job
	err = r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: name}, &job)
	if apierrors.IsNotFound(err) {
		if err := r.Create(ctx, r.buildRescopeProposalJob(project, req)); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("create rescope proposal Job: %w", err)
		}
		return r.setStageProposalCondition(ctx, project, false, "Fetching", commit, "fetching "+req.RemoteRef+" in Job "+name)
	}
	if err != nil {
		return err
	}
	if !metav1.IsControlledBy(&job, project) {
		return fmt.Errorf("rescope proposal Job ownership mismatch")
	}
	switch {
	case isJobSucceeded(&job):
		return r.setStageProposalCondition(ctx, project, false, "RetentionUnverified", commit,
			"Job "+name+" reported success but Git does not hold the retained proposal; delete the Job to retry")
	case !isJobFailed(&job):
		return r.setStageProposalCondition(ctx, project, false, "Fetching", commit, "fetching "+req.RemoteRef+" in Job "+name)
	}
	reason := "FetchFailed"
	for _, c := range job.Status.Conditions {
		if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue && c.Reason == jobReasonDeadlineExceeded {
			reason = "TimedOut"
		}
	}
	if envelope, ok := readJobPushEnvelope(ctx, r.Client, project.Namespace, name); ok && reason != "TimedOut" && envelope.HeadSHA == commit {
		if mapped, known := rescopeProposalReasons[envelope.Reason]; known {
			reason = mapped
		}
	}
	return r.setStageProposalCondition(ctx, project, false, reason, commit,
		"fetching "+req.RemoteRef+" failed in Job "+name+"; correct the branch or delete the Job to retry")
}

func (r *ProjectReconciler) removeProposalJob(ctx context.Context, project *tidev1.Project, name string) error {
	var job batchv1.Job
	if err := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: name}, &job); err != nil {
		return client.IgnoreNotFound(err)
	}
	if !metav1.IsControlledBy(&job, project) {
		return fmt.Errorf("rescope proposal Job ownership mismatch")
	}
	return client.IgnoreNotFound(r.Delete(ctx, &job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground)))
}

// Finished fetch Jobs for an earlier request carry no authority; Git does.
func (r *ProjectReconciler) removeFinishedProposalJobs(ctx context.Context, project *tidev1.Project, current string) error {
	var jobs batchv1.JobList
	if err := r.List(ctx, &jobs, client.InNamespace(project.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(project.UID), rescopeProposalJobLabel: "true"}); err != nil {
		return err
	}
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if job.Name == current || !metav1.IsControlledBy(job, project) || !isJobSucceeded(job) && !isJobFailed(job) {
			continue
		}
		if err := r.Delete(ctx, job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	return nil
}

func (r *ProjectReconciler) setStageProposalCondition(ctx context.Context, project *tidev1.Project, retained bool, reason, commit, detail string) error {
	status := metav1.ConditionFalse
	if retained {
		status = metav1.ConditionTrue
	}
	subject := "Rescope proposal"
	if commit != "" {
		subject += " " + commit
	}
	original := project.DeepCopy()
	if !meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionStageProposalRetained, Status: status,
		Reason: reason, Message: subject + ": " + detail, ObservedGeneration: project.Generation}) {
		return nil
	}
	return r.Status().Patch(ctx, project, client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{}))
}
