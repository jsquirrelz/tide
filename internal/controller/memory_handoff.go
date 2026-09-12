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
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/memory"
)

// spawnMemoryHandoffIfNeeded persists the deterministic handoff of a
// verified Task through a bounded ingest Job (docs/mcp-memory-design.md M2).
// It runs on the Succeeded short-circuit so every verified Task passes it at
// least once; the durable status marker keeps spawn exactly-once per attempt
// (ingest is server-side idempotent, so a lost marker is waste, not
// duplication). Memory never gates completion: every failure is non-fatal.
func (r *TaskReconciler) spawnMemoryHandoffIfNeeded(ctx context.Context, task *tideprojectv1alpha3.Task) {
	logger := logf.FromContext(ctx)
	if task.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
		return
	}
	admission := r.Deps.EndpointAdmission
	if admission == nil || admission.MemoryService == nil || admission.MemoryService.Issuer == nil ||
		r.Deps.MemoryIngestImage == "" {
		return
	}
	spawnKey := fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt)
	if task.Status.MemoryHandoffSpawnedUID == spawnKey {
		return
	}
	project, err := r.resolveProject(ctx, task)
	if err != nil || project == nil || project.Spec.Memory == nil || project.Spec.Memory.Mode != "project" {
		return
	}
	receipt, err := podjob.BuildMemoryHandoffReceipt(task, project)
	if err != nil {
		logger.Error(err, "memory handoff receipt build failed (non-fatal)", "task", task.Name)
		return
	}
	service := admission.MemoryService
	token, err := service.Issuer.Issue(podjob.MemoryScope(project), receipt.DispatchUID,
		memory.RoleIngest, time.Now().UTC(), 10*time.Minute)
	if err != nil {
		logger.Error(err, "memory ingest credential mint failed (non-fatal)", "task", task.Name)
		return
	}
	job, err := podjob.BuildMemoryIngestJob(task, receipt, podjob.MemoryIngestOptions{
		Image: r.Deps.MemoryIngestImage, Token: token, URL: service.URL, CA: service.CASecretName})
	if err != nil {
		logger.Error(err, "memory ingest Job build failed (non-fatal)", "task", task.Name)
		return
	}
	if err := r.Create(ctx, job); err != nil && !apierrors.IsAlreadyExists(err) {
		logger.Error(err, "memory ingest Job create failed (non-fatal); retried next reconcile", "job", job.Name)
		return
	}
	r.stampMemoryHandoffSpawnedUID(ctx, task, spawnKey)
}

func (r *TaskReconciler) stampMemoryHandoffSpawnedUID(ctx context.Context, task *tideprojectv1alpha3.Task, spawnKey string) {
	logger := logf.FromContext(ctx)
	if mErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tideprojectv1alpha3.Task{}
		if err := r.Get(ctx, client.ObjectKeyFromObject(task), latest); err != nil {
			return err
		}
		if latest.Status.MemoryHandoffSpawnedUID == spawnKey {
			return nil
		}
		markerPatch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
		latest.Status.MemoryHandoffSpawnedUID = spawnKey
		return r.Status().Patch(ctx, latest, markerPatch)
	}); mErr != nil {
		logger.Error(mErr, "MemoryHandoffSpawnedUID marker patch failed (non-fatal); spawn gate stays open", "task", task.Name)
	}
}
