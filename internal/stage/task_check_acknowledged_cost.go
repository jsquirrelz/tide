package stage

import (
	"context"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func (v *TaskAcknowledgedCosts) readCheckCosts(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, limit int) error {
	archive, err := ReadTaskCheckSettlementInventory(ctx, repo, project.Namespace, projectScope(project), limit)
	if err != nil {
		return err
	}
	projection := &TaskCheckSettlementInventory{entries: archive.Settlements(), references: map[plumbing.ReferenceName]plumbing.Hash{}}
	byAttempt := make(map[plumbing.ReferenceName]TaskCheckSettlement, len(projection.entries))
	for _, record := range projection.entries {
		byAttempt[taskCheckSettlementReference(record.Task.UID, record.Execution.ID)] = record
	}
	if len(v.projection.entries)+len(projection.entries) > limit {
		return fmt.Errorf("acknowledged Task and check receipt union exceeds bound")
	}
	for n := range v.observed.Tasks {
		task := &v.observed.Tasks[n]
		e := task.Status.StageCheckExecution
		if e == nil {
			continue
		}
		prior, archived := byAttempt[taskCheckSettlementReference(string(task.UID), e.ID)]
		if !e.Settled {
			if archived {
				return fmt.Errorf("archived Task check is no longer acknowledged")
			}
			continue
		}
		owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
		input, err := ReadTaskCheckInputArtifact(ctx, repo, owner, e.Input)
		if err != nil {
			return err
		}
		// A retained check can refer to an earlier executor after repair. Authenticate
		// its original subject, never substitute the current executor or ancestry.
		record := TaskCheckSettlement{Version: 1, Namespace: task.Namespace, Project: *task.Spec.ProjectRef, Task: owner, Ancestry: input.Subject.Ancestry, Execution: *e.DeepCopy()}
		if err := validateTaskCheckSettlement(ctx, repo, &record); err != nil {
			return err
		}
		if archived {
			if !reflect.DeepEqual(prior, record) {
				return fmt.Errorf("live and archived Task check acknowledgments conflict")
			}
			continue
		}
		if len(v.projection.entries)+len(projection.entries) >= limit {
			return fmt.Errorf("acknowledged Task and check receipt union exceeds bound")
		}
		projection.entries = append(projection.entries, record)
	}
	v.checkArchive, v.checkProjection = archive, projection
	return nil
}

// CheckCost attributes acknowledged independent checks to original ancestors.
// It never contributes to an executor envelope or changes the Project ledger.
func (v *TaskAcknowledgedCosts) CheckCost(scope tidev1.ScopeRef) (int64, error) {
	if v == nil || v.checkProjection == nil {
		return 0, fmt.Errorf("uninitialized acknowledged Task check cost view")
	}
	return v.checkProjection.CheckCost(scope)
}
