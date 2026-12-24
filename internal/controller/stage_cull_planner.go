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
	"errors"
	"fmt"
	"io/fs"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// A retained creation intent always belongs to ordinary completion. Before
// creation, settle only the original receipt with its exact input and owner.
func (r *StageReconciler) cullStageAttempts(ctx context.Context, b *stageCullBatch, s *tidev1.Stage) (bool, error) {
	if e := s.Status.PlannerExecution; e != nil {
		if e.DispatchStartedAt == nil {
			needed, err := r.cullPlannerSettlementNeeded(ctx, b, s)
			if err != nil {
				return false, err
			}
			if needed {
				if err := stageadmission.VerifyContainingAdmission(ctx, r.APIReader, b.repo, s); err != nil {
					return false, err
				}
				return true, r.finishUnstartedPlanner(ctx, b, s)
			}
		} else if !e.Settled {
			if err := r.cullStageJob(ctx, b, s, e.ID, e.JobName, e.JobUID); err != nil {
				return false, err
			}
		}
	}
	e := s.Status.VerificationExecution
	if e == nil {
		return false, nil
	}
	if e.DispatchStartedAt != nil {
		if !e.Settled {
			return false, r.cullStageJob(ctx, b, s, e.ID, e.JobName, e.JobUID)
		}
		return false, nil
	}
	if e.Reservation != nil {
		needed, err := r.stageOutcomeSettlementRecoveryNeeded(ctx, b.repo, s, b.project)
		if err != nil || !needed {
			return false, err
		}
	} else if e.Settled {
		return false, nil
	}
	if err := r.checkCullRequest(ctx, b); err != nil {
		return false, err
	}
	return true, r.finishStageOutcomeCompletion(ctx, b.repo, s, b.project, b.lease)
}

func (r *StageReconciler) cullPlannerSettlementNeeded(ctx context.Context, b *stageCullBatch, s *tidev1.Stage) (bool, error) {
	e := s.Status.PlannerExecution
	if !e.Settled {
		return true, nil
	}
	if e.Reservation == nil {
		return false, nil
	}
	_, _, err := stageadmission.ReadPlannerExecutionSettlement(ctx, b.repo, s)
	if errors.Is(err, stageadmission.ErrPlannerSettlementMissing) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	claim := string(b.project.UID) + "/" + string(s.UID) + "/" + e.ID
	if b.project.Annotations[budget.StageBypassClaimAnnotation] == claim {
		return true, nil
	}
	r.Deps.Reservations.Release(e.ID)
	return false, nil
}

func (r *StageReconciler) finishUnstartedPlanner(ctx context.Context, b *stageCullBatch, s *tidev1.Stage) error {
	e := s.Status.PlannerExecution
	input, err := stageadmission.ReadPlannerExecutionInput(ctx, b.repo, s)
	if err != nil {
		return err
	}
	check := func(ctx context.Context, current *tidev1.Stage) error {
		return r.checkUnstartedPlannerCull(ctx, b, current, e.ID)
	}
	if err := check(ctx, s); err != nil {
		return err
	}
	if !e.Settled {
		next := e.DeepCopy()
		next.State = stageExecutionFailed
		if next.FinishedAt == nil {
			next.FinishedAt = cullFinishedAt(e.RequestedAt, e.Reservation)
		}
		if e.Reservation == nil {
			next.Settled = true
			next.SettledCostCents = new(int64)
		}
		store := stageadmission.PlannerExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StagePlannerExecution) error {
			return check(ctx, current)
		}}
		s, err = store.Write(ctx, s, next)
		if err != nil || e.Reservation == nil {
			return err
		}
		if err := check(ctx, s); err != nil {
			return err
		}
		usage := dispatch.Usage{CostSource: "unstarted-planner-culled"}
		if endpoint := input.Provider.Endpoint; endpoint != nil {
			usage.EndpointName, usage.EndpointDigest = endpoint.Name, endpoint.Digest
		}
		if err := budget.RollUpPlannerUsage(ctx, r.Client, b.project, s, usage, e.ID); err != nil {
			return err
		}
	}
	if err := r.persistStagePlannerSettlement(ctx, s, b.project, b.lease, check); err != nil {
		return err
	}
	if err := r.checkCullRequest(ctx, b); err != nil {
		return err
	}
	if err := budget.ReleaseStageBypassClaim(ctx, r.APIReader, r.Client, s); err != nil {
		return err
	}
	r.Deps.Reservations.Release(e.ID)
	return nil
}

func (r *StageReconciler) checkUnstartedPlannerCull(ctx context.Context, b *stageCullBatch, current *tidev1.Stage, id string) error {
	attempt := current.Status.PlannerExecution
	if attempt == nil || attempt.ID != id || attempt.DispatchStartedAt != nil || attempt.JobUID != "" || attempt.Output != nil || attempt.State != stageExecutionRequested && attempt.State != stageExecutionFailed || attempt.SettledCostCents != nil && *attempt.SettledCostCents != 0 || !slices.Contains(current.Finalizers, budget.StageAccountingFinalizer) {
		return fmt.Errorf("cull requires original protected unstarted planner")
	}
	if err := r.checkUnstartedStageWorkAbsent(ctx, current, attempt, "verifier"); err != nil {
		return err
	}
	if _, _, err := stageadmission.RecoverPlannerOutput(ctx, b.repo, current); !errors.Is(err, stageadmission.ErrPlannerOutputMissing) {
		if err != nil {
			return err
		}
		return fmt.Errorf("unstarted planner has retained output")
	}
	if _, err := stageadmission.ReadRuntimePlannerOutput(ctx, r.WorkspaceRoot, current); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("unstarted planner has runtime output")
	}
	return r.checkCullRequest(ctx, b)
}
