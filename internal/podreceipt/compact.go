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

package podreceipt

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
)

const MinAge = 10 * time.Minute

type Report struct{ Eligible, Removed, Held int }

type scan struct {
	reader client.Reader
	writer client.Writer
	cutoff time.Time
	apply  bool
}

// Sweep uses live reads, never a controller cache. A partial list or conflicting
// ownership cannot establish that a Job has a unique terminal worker.
func Sweep(ctx context.Context, reader client.Reader, writer client.Writer, ns string, age time.Duration, apply bool, limit int) (Report, error) {
	var report Report
	if ns == "" || age < MinAge || limit < 1 {
		return report, fmt.Errorf("invalid Pod retention settings")
	}
	var pods corev1.PodList
	if err := reader.List(ctx, &pods, client.InNamespace(ns)); err != nil {
		return report, err
	}
	if pods.Continue != "" {
		return report, fmt.Errorf("partial Pod inventory")
	}
	counts := map[types.UID]int{}
	for i := range pods.Items {
		if ref := metav1.GetControllerOf(&pods.Items[i]); ref != nil {
			counts[ref.UID]++
		}
	}
	s := scan{reader: reader, writer: writer, cutoff: time.Now().Add(-age), apply: apply}
	var failures []error
	for i := range pods.Items {
		p := &pods.Items[i]
		if report.Eligible >= limit || ctx.Err() != nil {
			break
		}
		if !candidate(p, counts) {
			continue
		}
		eligible, err := s.compact(ctx, p)
		if err != nil {
			failures = append(failures, fmt.Errorf("worker %s: %w", p.Name, err))
			report.Held++
			continue
		}
		if !eligible {
			report.Held++
			continue
		}
		report.Eligible++
		if apply {
			report.Removed++
		}
	}
	return report, errors.Join(ctx.Err(), errors.Join(failures...))
}

func candidate(p *corev1.Pod, counts map[types.UID]int) bool {
	ref := metav1.GetControllerOf(p)
	if ref == nil || ref.Kind != "Job" || ref.UID == "" || !strings.HasPrefix(ref.Name, "tide-stage-") || counts[ref.UID] != 1 {
		return false
	}
	return (p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed) &&
		p.Labels["batch.kubernetes.io/controller-uid"] == string(ref.UID) && p.ResourceVersion != "" &&
		p.DeletionTimestamp == nil && len(p.Finalizers) == 0
}

func (s scan) ready(j *batchv1.Job, p *corev1.Pod) bool {
	if !belongs(j, p) || !budget.AcknowledgedStageJob(j) || j.ResourceVersion == "" || j.DeletionTimestamp != nil ||
		j.Spec.TTLSecondsAfterFinished != nil || j.Status.Active != 0 || j.Status.Succeeded+j.Status.Failed != 1 ||
		j.Labels[roleLabel] != p.Labels[roleLabel] || j.Status.Terminating != nil && *j.Status.Terminating != 0 {
		return false
	}
	for _, c := range j.Status.Conditions {
		terminal := c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed
		if terminal && c.Status == corev1.ConditionTrue && !c.LastTransitionTime.IsZero() && c.LastTransitionTime.Time.Before(s.cutoff) {
			return true
		}
	}
	return false
}

// Stage workers publish immutable Git inputs and outputs independently of Pod
// termination messages. Require settled output for the current execution.
// Earlier attempts retain their exact Job acknowledgement across replacement.
func (s scan) consumed(ctx context.Context, j *batchv1.Job) (bool, error) {
	ref := metav1.GetControllerOf(j)
	k := client.ObjectKey{Namespace: j.Namespace, Name: ref.Name}
	var src client.Object
	switch ref.Kind {
	case "Task":
		src = &tide.Task{}
	case "Stage":
		src = &tide.Stage{}
	default:
		return false, nil
	}
	if err := s.reader.Get(ctx, k, src); err != nil {
		return false, err
	}
	if src.GetUID() != ref.UID || src.GetDeletionTimestamp() != nil {
		return false, nil
	}
	completed := func(name, uid string, settled bool, out *tide.StageArtifactRef) bool {
		if name != j.Name && uid != string(j.UID) {
			return true
		}
		return name == j.Name && uid == string(j.UID) && settled && out != nil
	}
	switch v := src.(type) {
	case *tide.Task:
		if v.Spec.StageRef == nil || v.Spec.PlanRef != "" {
			return false, nil
		}
		if e := v.Status.StageExecution; e != nil && !completed(e.JobName, e.JobUID, e.Settled, e.Output) {
			return false, nil
		}
		if e := v.Status.StageCheckExecution; e != nil && !completed(e.JobName, e.JobUID, e.Settled, e.Output) {
			return false, nil
		}
	case *tide.Stage:
		if v.Spec.ProjectRef.UID != j.Labels["tideproject.k8s/project-uid"] {
			return false, nil
		}
		if e := v.Status.PlannerExecution; e != nil && !completed(e.JobName, e.JobUID, e.Settled, e.Output) {
			return false, nil
		}
		if e := v.Status.VerificationExecution; e != nil && !completed(e.JobName, e.JobUID, e.Settled, e.Output) {
			return false, nil
		}
	}
	return true, nil
}

func (s scan) compact(ctx context.Context, p *corev1.Pod) (bool, error) {
	key := client.ObjectKey{Namespace: p.Namespace, Name: metav1.GetControllerOf(p).Name}
	var j batchv1.Job
	if err := s.reader.Get(ctx, key, &j); err != nil {
		return false, err
	}
	if !s.ready(&j, p) {
		return false, nil
	}
	if ok, err := s.consumed(ctx, &j); err != nil || !ok {
		return false, err
	}
	raw, err := encode(&j, p)
	if err != nil {
		return false, err
	}
	previous, exists := j.Annotations[Key]
	if exists && previous != raw {
		return false, fmt.Errorf("conflicting worker archive")
	}
	if !s.apply {
		return true, nil
	}
	if !exists {
		patch := client.MergeFromWithOptions(j.DeepCopy(), client.MergeFromWithOptimisticLock{})
		j.Annotations[Key] = raw
		if err := s.writer.Patch(ctx, &j, patch); err != nil {
			return false, fmt.Errorf("archive write failed for %s", j.Name)
		}
	}
	var fresh batchv1.Job
	if err := s.reader.Get(ctx, key, &fresh); err != nil {
		return false, err
	}
	if !s.ready(&fresh, p) || fresh.Annotations[Key] != raw {
		return false, fmt.Errorf("worker archive readback changed")
	}
	if _, err := Read(&fresh); err != nil {
		return false, err
	}
	pre := client.Preconditions{UID: &p.UID, ResourceVersion: &p.ResourceVersion}
	if err := s.writer.Delete(ctx, p, pre); err != nil {
		return false, err
	}
	return true, nil
}
