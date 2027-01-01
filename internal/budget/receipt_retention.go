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

package budget

import (
	"context"
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// RecoverRetainedReservations removes legacy dispatch TTLs before publishing the
// startup reservation snapshot. Jobs and their Pod receipts remain owned by the
// source resource: billing acknowledgement is not an outcome-consumption fence.
// Failed or uncertain writes leave admission closed; repeating a successful
// patch is harmless. Already deleted receipts cannot be reconstructed here.
func RecoverRetainedReservations(ctx context.Context, writer client.Client, reader client.Reader, store *ReservationStore) error {
	if store == nil {
		return fmt.Errorf("receipt retention requires a reservation store")
	}
	store.recoveryPending.Store(true)
	if reader == nil || writer == nil {
		return fmt.Errorf("receipt retention requires authoritative read/write clients")
	}
	var jobs batchv1.JobList
	if err := reader.List(ctx, &jobs); err != nil {
		return err
	}
	for i := range jobs.Items {
		job := &jobs.Items[i]
		role := job.Labels["tideproject.k8s/role"]
		if job.Labels[levelLabel] == systemLevel || (role != "planner" && role != "executor" && role != "verifier") {
			continue
		}
		if job.Spec.TTLSecondsAfterFinished == nil {
			continue
		}
		identity, _, err := obligationIdentity(job)
		if err != nil {
			return fmt.Errorf("retain dispatch Job %s: %w", job.Name, err)
		}
		if job.UID == "" || identity.ProjectUID == "" || job.Namespace == "" || !job.DeletionTimestamp.IsZero() {
			return fmt.Errorf("cannot retain unidentified or deleting dispatch Job %s", job.Name)
		}
		patch := client.MergeFromWithOptions(job.DeepCopy(), client.MergeFromWithOptimisticLock{})
		job.Spec.TTLSecondsAfterFinished = nil
		if err := writer.Patch(ctx, job, patch); err != nil {
			return fmt.Errorf("retain dispatch Job %s: %w", job.Name, err)
		}
	}
	return RederiveReservations(ctx, reader, store)
}

// AcknowledgedStageJob checks only the original dispatch and its durable charge.
// Callers must separately establish outcome retention and stopped execution.
func AcknowledgedStageJob(job *batchv1.Job) bool {
	if job == nil || job.UID == "" || job.Labels[projectUIDLabel] == "" || !terminalObligationJob(job) {
		return false
	}
	identity, _, err := obligationIdentity(job)
	return err == nil && identity.DispatchID == job.Name && strings.HasPrefix(job.Name, "tide-stage-") &&
		job.Annotations[usageAcknowledgementAnnotation] == jobAcknowledgement(job, job.Name)
}
