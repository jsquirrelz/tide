package stage

import (
	"context"
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyTaskCheckCapacity counts durable independent intents, including
// unreserved and deleting work, against Project and every ancestor ceiling.
// The caller must hold the original Project Lease through the following write.
func VerifyTaskCheckCapacity(ctx context.Context, reader client.Reader, task *tidev1.Task, projectLimit int) error {
	if projectLimit < 1 {
		return fmt.Errorf("task check requires a positive Project verifier ceiling")
	}
	return verifyTaskCapacity(ctx, reader, task, func(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory) error {
		return checkTaskVerifierCapacity(task, ancestry, inventory, projectLimit)
	})
}

func checkTaskVerifierCapacity(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory, projectLimit int) error {
	return checkVerifierCapacity(tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, ancestry, inventory, projectLimit)
}

func taskCheckOccupied(task *tidev1.Task) (bool, error) {
	e := task.Status.StageCheckExecution
	if e == nil {
		return false, nil
	}
	if err := validateTaskCheckExecution(task, e); err != nil {
		return false, err
	}
	return !e.Settled, nil
}
