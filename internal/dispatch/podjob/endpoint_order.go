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
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// finishedWorkGrace bounds how long a free endpoint idles for a finished Task
// whose check does not come, such as one that an operator holds.
const finishedWorkGrace = time.Minute

// EndpointRef names the endpoint profile of one dispatch level, or nothing when
// the Project does not use one. A verifier may have its own.
func EndpointRef(subagent *tidev1.SubagentConfig, level *tidev1.LevelConfig, verifier bool) string {
	if verifier && subagent.VerifierEndpoint != "" {
		return subagent.VerifierEndpoint
	}
	if level != nil && level.Endpoint != "" {
		return level.Endpoint
	}
	return subagent.Endpoint
}

type finishedTask struct {
	uid  types.UID
	name string
	at   time.Time
}

// checkFinishedFirst holds a Job while the Tasks that finished before it and wait
// for their checks on the same endpoint need every free slot. Every waiting
// dispatch polls on its own, so without this a slot goes to whichever asks first.
// A finished Task then waits for work that began later, and is checked twice when
// that work moves the run branch meanwhile.
//
// The hold is a preference and never a lock: after finishedWorkGrace of idle
// time the Job goes ahead, and those Tasks hold nothing again. The caller owns
// the admission lock and has checked the capacity.
func (a *EndpointAdmission) checkFinishedFirst(ctx context.Context, job *batchv1.Job, target dispatch.InferenceEndpoint, free int) error {
	switch role := job.Labels["tideproject.k8s/role"]; {
	case role == "executor" || role == "planner":
	case role == "verifier" && job.Labels["tideproject.k8s/level"] == "task":
	default:
		return nil
	}
	waiting, err := a.finishedBefore(ctx, job, target)
	if err != nil {
		return err
	}
	key := capacityKey(target)
	if len(waiting) == 0 {
		delete(a.idleSince, key)
		return nil
	}
	if len(waiting) < free {
		return nil
	}
	now := time.Now()
	if a.now != nil {
		now = a.now()
	}
	if a.idleSince == nil {
		a.idleSince, a.passedOver = map[string]time.Time{}, map[types.UID]bool{}
	}
	since, idle := a.idleSince[key]
	if !idle {
		since, a.idleSince[key] = now, now
	}
	if now.Sub(since) < finishedWorkGrace {
		return fmt.Errorf("%w: finished Task %s is checked first", ErrEndpointCapacityExhausted, waiting[0].name)
	}
	for _, task := range waiting {
		a.passedOver[task.uid] = true
	}
	delete(a.idleSince, key)
	return nil
}

func capacityKey(e dispatch.InferenceEndpoint) string {
	if e.CapacityGroup != "" {
		return "group/" + string(e.CapacityGroup)
	}
	return "endpoint/" + e.Name
}

// finishedBefore lists, oldest first, the Tasks whose check would use target and
// that finished before the Task of job. New work counts as finishing last.
func (a *EndpointAdmission) finishedBefore(ctx context.Context, job *batchv1.Job, target dispatch.InferenceEndpoint) ([]finishedTask, error) {
	var tasks tidev1.TaskList
	if err := a.Reader.List(ctx, &tasks, a.providerInventoryOptions()...); err != nil {
		return nil, err
	}
	var waiting []finishedTask
	var own *finishedTask
	for i := range tasks.Items {
		task := &tasks.Items[i]
		isOwn := string(task.UID) == job.Labels["tideproject.k8s/task-uid"]
		if !isOwn && (!task.DeletionTimestamp.IsZero() || a.passedOver[task.UID]) {
			continue
		}
		at, err := a.awaitsCheckSince(ctx, task)
		if err != nil {
			return nil, err
		}
		if at.IsZero() {
			continue
		}
		finished := finishedTask{uid: task.UID, name: task.Name, at: at}
		if isOwn {
			own = &finished
			continue
		}
		if matches, err := a.checkedOn(ctx, task, target); err != nil {
			return nil, err
		} else if matches {
			waiting = append(waiting, finished)
		}
	}
	order := func(left, right finishedTask) int {
		return cmp.Or(left.at.Compare(right.at), cmp.Compare(left.uid, right.uid))
	}
	if own != nil && job.Labels["tideproject.k8s/role"] == "verifier" {
		waiting = slices.DeleteFunc(waiting, func(other finishedTask) bool { return order(other, *own) > 0 })
	}
	slices.SortFunc(waiting, order)
	return waiting, nil
}

// awaitsCheckSince is when the Task's executor finished, or zero when no check
// of it is outstanding. The status follows the Job by some seconds, in which
// the slot is already free, so a completed Job counts as well.
func (a *EndpointAdmission) awaitsCheckSince(ctx context.Context, task *tidev1.Task) (time.Time, error) {
	if stageadmission.AwaitsTaskCheck(task) {
		return task.Status.StageExecution.FinishedAt.Time, nil
	}
	e := task.Status.StageExecution
	if e == nil || e.State != "Running" || e.JobName == "" {
		return time.Time{}, nil
	}
	var job batchv1.Job
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job); err != nil {
		return time.Time{}, client.IgnoreNotFound(err)
	}
	completed := slices.ContainsFunc(job.Status.Conditions, func(c batchv1.JobCondition) bool {
		return c.Type == batchv1.JobComplete && c.Status == corev1.ConditionTrue
	})
	if string(job.UID) != e.JobUID || !completed || job.Status.CompletionTime == nil {
		return time.Time{}, nil
	}
	return job.Status.CompletionTime.Time, nil
}

func (a *EndpointAdmission) checkedOn(ctx context.Context, task *tidev1.Task, target dispatch.InferenceEndpoint) (bool, error) {
	ref := task.Spec.ProjectRef
	if ref == nil {
		return false, nil
	}
	var project tidev1.Project
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: ref.Name}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	alias := EndpointRef(&project.Spec.Subagent, project.Spec.Subagent.Levels.Task, true)
	return alias != "" && a.matchesAlias(alias, target), nil
}
