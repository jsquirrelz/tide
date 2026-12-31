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
	"os"
	"reflect"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const recoveryRequest = "tideproject.k8s/activation-recovery"
const recoveryAllowlist = "TIDE_ACTIVATION_RECOVERY"

// An operator pins one exact retired execution on the manager. A separate
// Task metadata CAS requests it. Neither alone can authorize recovery.
func activationGrant(project *tidev1.Project, task *tidev1.Task) string {
	e, p := task.Status.StageExecution, task.Spec.StageRef
	key := fmt.Sprintf("v1/%s/%d/%s/%d/%s/%d/%s/%s/%d/%s/%s", project.UID, project.Generation, task.UID, task.Generation, p.UID, p.Revision, p.PlanDigest, e.ID, e.Attempt, e.JobUID, e.Input.SHA256)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

func requestedActivationRecovery(project *tidev1.Project, task *tidev1.Task) bool {
	v := task.Annotations[recoveryRequest]
	return v != "" && task.Spec.StageRef != nil && task.Status.StageExecution != nil && v == activationGrant(project, task) && slices.Contains(strings.Split(os.Getenv(recoveryAllowlist), ","), v)
}

// Transport failures never manufacture additional work attempts. Stop an
// uninterrupted run of activation failures at the original bound. Only a
// scoped operator grant can restart a revision exhausted entirely before
// activation. All physical IDs and their accounting remain monotone.
func (r *TaskReconciler) transportAllowance(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, task *tidev1.Task, limit int32) error {
	current := task.Status.StageExecution
	if err := checkWorkLimit(project, task, limit); err != nil {
		return err
	}
	owner := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
	id := current.ID
	seen := map[string]bool{}
	var expired int32
	prefix := current.Attempt
	var retired []*tidev1.Task
	var latest *stageadmission.TaskInput
	for n := current.Attempt; n > 0; n-- {
		_, record, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, id)
		if err != nil {
			return err
		}
		e := &record.Execution
		if e.ID != id || e.Attempt != n || e.Parent != *task.Spec.StageRef || e.JobUID != "" && seen[e.JobUID] || n == current.Attempt && !equality.Semantic.DeepEqual(e, current) {
			return fmt.Errorf("inconsistent Task attempt archive")
		}
		seen[e.JobUID] = true
		prior := task.DeepCopy()
		prior.Status.StageExecution = e
		prior.Status.StageCheckExecution = nil
		input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, prior)
		if err != nil {
			return err
		}
		if n == 1 && input.Repair != nil || n > 1 && input.Repair == nil {
			return fmt.Errorf("incomplete Task attempt provenance")
		}
		if input.Repair != nil {
			id = input.Repair.ExecutorID
		}
		if latest == nil {
			latest = input
		}
		if !e.ActivationExpired {
			prefix = n - 1
			continue
		}
		if err := validateRetiredTransport(e, input, latest); err != nil {
			return err
		}
		if err := r.checkRetiredTransport(ctx, repo, prior, input); err != nil {
			return err
		}
		retired = append(retired, prior)
		expired++
	}
	if expired == current.Attempt && (task.Status.StageCheckExecution != nil || latest.Repair != nil && latest.Repair.Unchecked) {
		return stageadmission.ErrTaskNotRepairable
	}
	// A separately reviewed replacement can itself fail to activate. Only
	// the proved all-unstarted prefix can extend past the transport stop.
	// Each such extension still needs a new exact grant. Once work starts,
	// these prefix entries never become real work or extra automatic retries.
	offset := max(int32(0), prefix-limit)
	if offset > 0 && (offset > limit || !meta.IsStatusConditionTrue(task.Status.Conditions, "TaskTransportReplaced")) {
		return stageadmission.ErrTaskNotRepairable
	}
	if err := activationAllowance(current.Attempt-offset, expired-offset, limit, requestedActivationRecovery(project, task)); err != nil {
		return err
	}
	// One fresh bounded inventory per fence covers every retired Job UID.
	return r.noRetiredPods(ctx, retired, false)
}
func activationAllowance(attempt, expired, limit int32, granted bool) error {
	if limit <= 0 || expired < 1 || expired > limit || attempt < expired || attempt-expired >= limit || expired == attempt && !granted {
		return stageadmission.ErrTaskNotRepairable
	}
	return nil
}

func (r *TaskReconciler) checkRetiredTransport(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, input *stageadmission.TaskInput) error {
	e := task.Status.StageExecution
	if err := r.absentTaskJob(ctx, task, false); err != nil {
		return err
	}
	if _, _, err := stageadmission.RecoverTaskOutput(ctx, repo, task); !errors.Is(err, stageadmission.ErrTaskOutputMissing) {
		if err != nil {
			return err
		}
		return fmt.Errorf("expired attempt has output")
	}
	progress, err := stageadmission.ReadTaskProgress(ctx, repo, input, e)
	if err != nil {
		return err
	}
	if progress != nil {
		return fmt.Errorf("expired attempt has a checkpoint")
	}
	return nil
}
func (r *TaskReconciler) absentTaskTransport(ctx context.Context, task *tidev1.Task, check bool) error {
	if err := r.absentTaskJob(ctx, task, check); err != nil {
		return err
	}
	return r.noTaskTransportPods(ctx, task, check)
}
func (r *TaskReconciler) absentTaskJob(ctx context.Context, task *tidev1.Task, check bool) error {
	var name string
	if check {
		name = task.Status.StageCheckExecution.JobName
	} else {
		name = task.Status.StageExecution.JobName
	}
	var job batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: name}, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("retired Job reappeared")
	}
	return nil
}

func (r *TaskReconciler) noTaskTransportPods(ctx context.Context, task *tidev1.Task, check bool) error {
	return r.noRetiredPods(ctx, []*tidev1.Task{task}, check)
}
func (r *TaskReconciler) noRetiredPods(ctx context.Context, tasks []*tidev1.Task, check bool) error {
	if len(tasks) == 0 {
		return fmt.Errorf("missing retired Task")
	}
	namespace := tasks[0].Namespace
	for _, task := range tasks {
		if task.Namespace != namespace {
			return fmt.Errorf("inconsistent retired Task namespace")
		}
	}
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(namespace), client.Limit(4097)); err != nil {
		return err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return fmt.Errorf("task activation Pod scan exceeds bound")
	}
	for _, task := range tasks {
		identify := stageTaskUnknownPodIdentity
		uid := task.Status.StageExecution.JobUID
		if check {
			identify = stageTaskCheckUnknownPodIdentity
			uid = task.Status.StageCheckExecution.JobUID
		}
		for i := range pods.Items {
			_, candidate, err := identify(task, &pods.Items[i], uid)
			if err != nil {
				return err
			}
			if candidate {
				return errStageTaskExecutionActive
			}
		}
	}
	return nil
}

func checkWorkLimit(project *tidev1.Project, task *tidev1.Task, limit int32) error {
	current := task.Status.StageExecution
	if current == nil || current.Attempt < limit || limit < 1 || int64(current.Attempt) >= 3*int64(limit) || task.Spec.StageRef == nil || task.Spec.ProjectRef == nil || task.Spec.ProjectRef.UID != string(project.UID) || stageadmission.TaskAttemptLimit(project) != limit || meta.IsStatusConditionTrue(task.Status.Conditions, taskActivationUncertain) {
		return stageadmission.ErrTaskNotRepairable
	}
	return nil
}
func validateRetiredTransport(e *tidev1.StageTaskExecution, input, latest *stageadmission.TaskInput) error {
	if e.State != stageExecutionUnknown || e.Output != nil || !e.Settled || e.SettledCostCents == nil || e.JobUID == "" || e.DispatchStartedAt == nil || e.FinishedAt == nil || !stageTaskActivationExpired(e, e.FinishedAt.Time) || !reflect.DeepEqual(input.Spec, latest.Spec) || input.BaseCommit != latest.BaseCommit || input.Image != latest.Image || !reflect.DeepEqual(input.Provider, latest.Provider) || !reflect.DeepEqual(input.Policy, latest.Policy) || !reflect.DeepEqual(input.Admission, latest.Admission) {
		return fmt.Errorf("inconsistent expired Task attempt")
	}
	return nil
}
