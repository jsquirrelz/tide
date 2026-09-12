package budget

import (
	"context"
	"fmt"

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
