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
	"errors"
	"fmt"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// deliveryJobDeadline bounds one delivery Job, every pod attempt included.
const deliveryJobDeadline = int64(600)

// deliveryJobBackoff bounds pod retries of transient failures inside one
// delivery Job. A Job that exhausts it parks delivery until an operator
// deletes the Job; deterministic refusals fail the Job on the first attempt.
const deliveryJobBackoff = int32(2)

// deliveryJobLabel marks delivery Jobs so finished ones for an earlier commit
// can be removed without touching any other tide-push Job.
const deliveryJobLabel = "tideproject.k8s/delivery"

// deliveryEnvelopeReadCutoff bounds how long a succeeded delivery Job may lack
// a readable result before it parks as unverified, as cloneEnvelopeReadCutoff
// does for the clone Job.
const deliveryEnvelopeReadCutoff = 60 * time.Second

// deliveryPoll is the backstop while a delivery Job runs; its completion
// arrives through the Owns(Job) watch.
const deliveryPoll = 30 * time.Second

// tide-push deliver-mode result vocabulary (cmd/tide-push/deliver.go).
const (
	deliveryEnvelopeKind   = "DeliveryResult"
	deliveryAlreadyReason  = "already-delivered"
	deliveryLeaseExitCode  = 11
	deliveryLeakExitCode   = 10
	deliveryAuthExitCode   = 12
	deliveryInvalidRequest = 2
)

// deliveryFailureReasons maps a failed delivery Job's envelope reason to its
// Delivered condition reason. Anything else is DeliveryFailed.
var deliveryFailureReasons = map[string]string{
	"lease-rejected": tidev1.ReasonDeliveryLeaseRejected,
	"leak-detected":  tidev1.ReasonDeliveryLeakDetected,
	"auth-failed":    tidev1.ReasonDeliveryAuthFailed,
}

// deliveryJobName is deterministic for one Project incarnation and accepted
// commit, so a restarted manager observes the same Job instead of pushing
// again.
func deliveryJobName(uid types.UID, commit string) string {
	return fmt.Sprintf("tide-deliver-%x", sha256.Sum256([]byte(string(uid)+"\x00"+commit)))[:54]
}

// buildDeliveryJob reuses the clone Job's pod boundary: the tide-push
// ServiceAccount, the Project credential Secret, the Project workspace subPath
// and the termination-message envelope. Only the arguments, retry and
// lifetime differ. The lease is the commit the last verified delivery left on
// the remote.
func (r *ProjectReconciler) buildDeliveryJob(project *tidev1.Project, commit string) *batchv1.Job {
	job := buildCloneJob(project, r.sharedPVCName(), CloneOptions{TidePushImage: r.Deps.TidePushImage}, r.Scheme)
	job.Name = deliveryJobName(project.UID, commit)
	job.Labels = map[string]string{"tideproject.k8s/project-uid": string(project.UID), deliveryJobLabel: "true"}
	job.Spec.Template.Labels = map[string]string{"tideproject.k8s/project-uid": string(project.UID), deliveryJobLabel: "true"}
	job.Spec.BackoffLimit = new(deliveryJobBackoff)
	job.Spec.TTLSecondsAfterFinished = nil
	job.Spec.ActiveDeadlineSeconds = new(deliveryJobDeadline)
	job.Spec.PodFailurePolicy = &batchv1.PodFailurePolicy{Rules: []batchv1.PodFailurePolicyRule{{
		Action: batchv1.PodFailurePolicyActionFailJob,
		OnExitCodes: &batchv1.PodFailurePolicyOnExitCodesRequirement{ContainerName: new(pushContainerName), Operator: batchv1.PodFailurePolicyOnExitCodesOpIn,
			Values: []int32{deliveryInvalidRequest, deliveryLeakExitCode, deliveryLeaseExitCode, deliveryAuthExitCode}},
	}}}
	container := &job.Spec.Template.Spec.Containers[0]
	container.Args = []string{"--mode=deliver", "--workspace=/workspace", "--project-uid=" + string(project.UID),
		"--branch=" + project.Status.Git.BranchName, "--deliver-commit=" + commit, "--base-sha=" + project.Status.Git.BaseSHA}
	if d := project.Status.Delivery; d != nil {
		container.Args = append(container.Args, "--last-pushed-sha="+d.Commit)
	}
	if project.Spec.Git.CredsSecretRef == "" {
		container.EnvFrom = nil
	}
	return job
}

// reconcileStageDelivery pushes the accepted commit to the Project remote's
// run branch, once. The delivery is recorded only from the delivery Job's own
// result naming this Project UID, branch and commit; a running Job is a wait,
// and any failure or unverifiable result is a parked hold that the operator
// clears by deleting the kept Job. Acceptance is never changed here.
func (r *ProjectReconciler) reconcileStageDelivery(ctx context.Context, observed *tidev1.Project, commit string) error {
	var project tidev1.Project
	if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(observed), &project); err != nil {
		return err
	}
	if project.UID != observed.UID || !project.DeletionTimestamp.IsZero() {
		return stageadmission.ObservationChanged("project changed before delivery")
	}
	ref := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	if d := project.Status.Delivery; d != nil && d.Commit == commit && commit != "" {
		if err := r.removeFinishedDeliveryJobs(ctx, &project, ""); err != nil {
			return err
		}
		return r.setDeliveryCondition(ctx, &project, metav1.ConditionTrue, tidev1.ReasonDelivered, commit, "the remote "+ref.String()+" names the accepted commit")
	}
	if !r.deliverable(&project, commit) {
		return r.parkDelivery(ctx, &project, tidev1.ReasonDeliveryUnavailable, commit, "the Project lacks a repository, run branch, base commit, accepted commit or tide-push image to deliver")
	}
	name := deliveryJobName(project.UID, commit)
	if err := r.removeFinishedDeliveryJobs(ctx, &project, name); err != nil {
		return err
	}
	var job batchv1.Job
	err := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: name}, &job)
	if apierrors.IsNotFound(err) {
		return r.startDelivery(ctx, &project, commit, name)
	}
	if err != nil {
		return err
	}
	if !metav1.IsControlledBy(&job, &project) {
		return fmt.Errorf("delivery Job ownership mismatch")
	}
	if !isJobSucceeded(&job) && !isJobFailed(&job) {
		return r.waitDelivery(ctx, &project, commit, name)
	}
	return r.settleDeliveryJob(ctx, &project, &job, commit)
}

// deliverable reports whether the Project names everything a delivery Job
// needs: a repository, a valid run branch, the base and accepted commits, and
// a tide-push image.
func (r *ProjectReconciler) deliverable(project *tidev1.Project, commit string) bool {
	branch := project.Status.Git.BranchName
	return plumbing.IsHash(commit) && project.Spec.Git != nil && project.Spec.Git.RepoURL != "" && branch != "" &&
		plumbing.NewBranchReferenceName(branch).Validate() == nil && plumbing.IsHash(project.Status.Git.BaseSHA) && r.Deps.TidePushImage != ""
}

// startDelivery creates the delivery Job unless this manager blocks new Stage
// Job dispatch.
func (r *ProjectReconciler) startDelivery(ctx context.Context, project *tidev1.Project, commit, name string) error {
	if !r.StageDispatchEnabled {
		return r.parkDelivery(ctx, project, tidev1.ReasonDeliveryPaused, commit, "this manager blocks new Stage Job dispatch; delivery starts when it is enabled")
	}
	if err := r.Create(ctx, r.buildDeliveryJob(project, commit)); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create delivery Job: %w", err)
	}
	return r.waitDelivery(ctx, project, commit, name)
}

// settleDeliveryJob acts on a finished delivery Job. A failure parks with the
// most specific reason its matching result supports; a success is recorded
// only from a matching result, after which the Job is removed.
func (r *ProjectReconciler) settleDeliveryJob(ctx context.Context, project *tidev1.Project, job *batchv1.Job, commit string) error {
	name := job.Name
	ref := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	envelope, read := readJobPushEnvelope(ctx, r.Client, project.Namespace, name)
	matches := read && envelope.Kind == deliveryEnvelopeKind && envelope.ProjectUID == string(project.UID) && envelope.Branch == project.Status.Git.BranchName && envelope.HeadSHA == commit
	if isJobFailed(job) {
		detail := "Job " + name + " failed"
		if matches && envelope.Reason != "" {
			detail += " (" + envelope.Reason + ")"
		}
		return r.parkDelivery(ctx, project, deliveryFailureReason(job, envelope.Reason, matches), commit, detail+"; correct the cause, then delete the Job to retry")
	}
	if !matches || envelope.ExitCode != 0 || envelope.Reason != "" && envelope.Reason != deliveryAlreadyReason {
		if !read && job.Status.CompletionTime != nil && time.Since(job.Status.CompletionTime.Time) < deliveryEnvelopeReadCutoff {
			return r.waitDelivery(ctx, project, commit, name)
		}
		return r.parkDelivery(ctx, project, tidev1.ReasonDeliveryUnverified, commit, "Job "+name+" reported success without a matching delivery result; delete the Job to retry")
	}
	before := project.DeepCopy()
	project.Status.Delivery = &tidev1.ProjectDelivery{Commit: commit, Ref: ref.String(), DeliveredAt: metav1.Now()}
	setDeliveryConditionValue(project, metav1.ConditionTrue, tidev1.ReasonDelivered, commit, "the remote "+ref.String()+" names the accepted commit")
	if err := r.Status().Patch(ctx, project, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return err
	}
	return client.IgnoreNotFound(r.Delete(ctx, job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground)))
}

// deliveryFailureReason is the Delivered reason for a failed delivery Job: a
// deadline is DeliveryTimedOut, a known reason from a matching result maps
// through deliveryFailureReasons, and anything else is DeliveryFailed.
func deliveryFailureReason(job *batchv1.Job, envelopeReason string, matches bool) string {
	for _, c := range job.Status.Conditions {
		if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue && c.Reason == jobReasonDeadlineExceeded {
			return tidev1.ReasonDeliveryTimedOut
		}
	}
	if mapped, known := deliveryFailureReasons[envelopeReason]; matches && known {
		return mapped
	}
	return tidev1.ReasonDeliveryFailed
}

func (r *ProjectReconciler) waitDelivery(ctx context.Context, project *tidev1.Project, commit, name string) error {
	if err := r.setDeliveryCondition(ctx, project, metav1.ConditionFalse, tidev1.ReasonDeliveryPending, commit, "delivering in Job "+name); err != nil {
		return err
	}
	return stageadmission.Wait(tidev1.ReasonDeliveryPending, deliveryPoll, errors.New("delivery Job "+name+" is running"))
}

func (r *ProjectReconciler) parkDelivery(ctx context.Context, project *tidev1.Project, reason, commit, detail string) error {
	if err := r.setDeliveryCondition(ctx, project, metav1.ConditionFalse, reason, commit, detail); err != nil {
		return err
	}
	return stageadmission.Park(reason, errors.New("delivery: "+detail))
}

// Finished delivery Jobs for another commit carry no authority; the delivery
// record does. A failed Job for the current commit is kept as its outcome.
func (r *ProjectReconciler) removeFinishedDeliveryJobs(ctx context.Context, project *tidev1.Project, current string) error {
	var jobs batchv1.JobList
	if err := r.List(ctx, &jobs, client.InNamespace(project.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(project.UID), deliveryJobLabel: "true"}); err != nil {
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

func (r *ProjectReconciler) setDeliveryCondition(ctx context.Context, project *tidev1.Project, status metav1.ConditionStatus, reason, commit, detail string) error {
	before := project.DeepCopy()
	if !setDeliveryConditionValue(project, status, reason, commit, detail) {
		return nil
	}
	return r.Status().Patch(ctx, project, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

func setDeliveryConditionValue(project *tidev1.Project, status metav1.ConditionStatus, reason, commit, detail string) bool {
	subject := "Accepted commit"
	if commit != "" {
		subject += " " + commit
	}
	return meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionDelivered, Status: status,
		Reason: reason, Message: subject + ": " + detail, ObservedGeneration: project.Generation})
}
