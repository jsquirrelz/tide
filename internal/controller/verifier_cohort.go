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
	"encoding/json"
	"fmt"
	"strconv"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const verifierCohortAnnotation = "tideproject.k8s/verifier-cohort"

// One configuration per Task attempt survives manager configuration changes and
// partial seat creation. It is persisted before the first Job can be created.
type verifierCohort struct {
	SourceUID  string               `json:"sourceUID"`
	ProjectUID string               `json:"projectUID"`
	Attempt    int                  `json:"attempt"`
	Panel      dispatch.VerifyPanel `json:"panel"`
}

func decodeVerifierCohort(raw string, task *tide.Task, projectUID string) (*dispatch.VerifyPanel, error) {
	var saved verifierCohort
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return nil, err
	}
	p := &saved.Panel
	if saved.SourceUID != string(task.UID) || saved.Attempt != task.Status.Attempt || saved.ProjectUID == "" || (projectUID != "" && saved.ProjectUID != projectUID) {
		return nil, fmt.Errorf("verifier cohort source, Project or attempt mismatch")
	}
	if p.K < 1 || p.K > 7 || (p.K > 1 && len(p.Seats) != p.K) || (p.K == 1 && len(p.Seats) != 0) ||
		(p.Reduce.Strategy != dispatch.ReducePanelStrategyDominance && p.Reduce.Strategy != dispatch.ReducePanelStrategyQuorum) || p.Reduce.MinSuccess < 1 || p.Reduce.MinSuccess > p.K {
		return nil, fmt.Errorf("invalid verifier cohort configuration")
	}
	return p, nil
}

func (r *TaskReconciler) usesBoundReceipts() bool {
	_, ok := r.Deps.EnvReader.(podjob.CompletedEnvelopeReader)
	return ok
}

// taskVerifierCohort reads authoritative metadata for production receipt paths.
// Before dispatch an absent checkpoint is allowed; completion requires it.
func (r *TaskReconciler) taskVerifierCohort(ctx context.Context, task *tide.Task, projectUID string, required bool) (*dispatch.VerifyPanel, error) {
	if !r.usesBoundReceipts() {
		return r.Deps.VerifyDefaults.Levels["task"].Panel, nil
	}
	fresh := &tide.Task{}
	reader := completionAPIReader(r.Deps.CompletionReader, r.Client)
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
		return nil, err
	}
	if fresh.UID != task.UID || fresh.Status.Attempt != task.Status.Attempt {
		return nil, fmt.Errorf("verifier cohort Task changed")
	}
	raw := fresh.Annotations[verifierCohortAnnotation]
	if raw == "" {
		if required {
			return nil, fmt.Errorf("original verifier cohort configuration unavailable")
		}
		return r.Deps.VerifyDefaults.Levels["task"].Panel, nil
	}
	// A previous attempt's checkpoint is replaced only by the dispatch writer.
	var old verifierCohort
	if !required && json.Unmarshal([]byte(raw), &old) == nil && old.SourceUID == string(task.UID) && old.Attempt < task.Status.Attempt {
		return r.Deps.VerifyDefaults.Levels["task"].Panel, nil
	}
	return decodeVerifierCohort(raw, fresh, projectUID)
}

func (r *TaskReconciler) pinVerifierCohort(ctx context.Context, task *tide.Task, project *tide.Project) (*dispatch.VerifyPanel, error) {
	reader := completionAPIReader(r.Deps.CompletionReader, r.Client)
	fresh := &tide.Task{}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
		return nil, err
	}
	if task.UID == "" || project.UID == "" || task.Namespace != project.Namespace || fresh.UID != task.UID || fresh.Status.Attempt != task.Status.Attempt || fresh.Status.Phase != tide.LevelPhaseVerifying {
		return nil, fmt.Errorf("verifier dispatch Task changed")
	}
	raw := fresh.Annotations[verifierCohortAnnotation]
	if raw != "" {
		var saved verifierCohort
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			return nil, err
		}
		if saved.Attempt >= task.Status.Attempt || saved.SourceUID != string(task.UID) {
			return decodeVerifierCohort(raw, fresh, string(project.UID))
		}
	}
	// Existing Jobs without a checkpoint cannot establish the original reduction
	// policy. Never stamp today's policy over that historical ambiguity.
	var jobs batchv1.JobList
	if err := reader.List(ctx, &jobs, client.InNamespace(task.Namespace)); err != nil {
		return nil, err
	}
	for i := range jobs.Items {
		j := &jobs.Items[i]
		ref := metav1.GetControllerOf(j)
		if ref != nil && ref.UID == task.UID && j.Labels["tideproject.k8s/role"] == "verifier" && j.Labels["tideproject.k8s/attempt"] == strconv.Itoa(task.Status.Attempt) {
			return nil, fmt.Errorf("existing verifier Jobs have no original cohort checkpoint")
		}
	}
	panel := dispatch.VerifyPanel{K: 1, Reduce: dispatch.VerifyPanelReduce{Strategy: dispatch.ReducePanelStrategyDominance, MinSuccess: 1}}
	if configured := r.Deps.VerifyDefaults.Levels["task"].Panel; configured != nil && configured.K > 1 {
		panel = *configured
		panel.Seats = resolveVerifyPanelSeats(project, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
	}
	saved := verifierCohort{SourceUID: string(task.UID), ProjectUID: string(project.UID), Attempt: task.Status.Attempt, Panel: panel}
	encoded, err := json.Marshal(saved)
	if err != nil {
		return nil, err
	}
	validated, err := decodeVerifierCohort(string(encoded), fresh, string(project.UID))
	if err != nil {
		return nil, err
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if fresh.Annotations == nil {
		fresh.Annotations = map[string]string{}
	}
	fresh.Annotations[verifierCohortAnnotation] = string(encoded)
	if err := r.Patch(ctx, fresh, patch); err != nil {
		return nil, err
	}
	task.ObjectMeta = fresh.ObjectMeta
	return validated, nil
}
