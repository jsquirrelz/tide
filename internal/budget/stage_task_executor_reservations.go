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
	"math"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageTaskExecutorReservations attributes outstanding leaf reservations using
// original retained inputs, including old and deleting Tasks. It excludes
// acknowledged charges, which must be supplied separately for envelope checks.
// The caller must hold the Project admission Lease throughout read/check/action.
type StageTaskExecutorReservations struct {
	project *tidev1.Project
	members map[string][2]string
	amounts map[string]int64
	lanes   map[string]bool
	costs   map[tidev1.ScopeRef]int64
}

// ReadStageTaskExecutorReservations reconciles durable receipts, Jobs and local
// reservations using existing Project accounting. Duplicate amounts use max;
// durable role classification wins. Unattributed local leaf reservations hold
// admission rather than silently disappearing from ancestor coverage.
func ReadStageTaskExecutorReservations(ctx context.Context, reader client.Reader, repo *gogit.Repository, store *ReservationStore, project *tidev1.Project) (*StageTaskExecutorReservations, error) {
	view, err := readStageTaskExecutorReservations(ctx, reader, repo, store, project)
	if err != nil {
		return nil, err
	}
	if err := view.Check(ctx, reader, repo, store); err != nil {
		return nil, err
	}
	return view, nil
}

func readStageTaskExecutorReservations(ctx context.Context, reader client.Reader, repo *gogit.Repository, store *ReservationStore, project *tidev1.Project) (*StageTaskExecutorReservations, error) {
	if repo == nil || store == nil || !store.RecoveryReady() {
		return nil, fmt.Errorf("executor reservations require recovered accounting and retained inputs")
	}
	inventory, err := stage.ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return nil, err
	}
	if inventory.Project.Status.Budget.PendingUsage != nil {
		return nil, fmt.Errorf("executor reservations require cleared pending usage")
	}
	projected, err := projectReservations(ctx, reader, store, inventory.Project)
	if err != nil {
		return nil, err
	}
	view := &StageTaskExecutorReservations{project: inventory.Project, members: make(map[string][2]string), amounts: projected.m, lanes: projected.nonExecutor, costs: make(map[tidev1.ScopeRef]int64)}
	tasks := make(map[string]*tidev1.Task)
	for n := range inventory.Tasks {
		task := &inventory.Tasks[n]
		view.members[string(task.UID)] = [2]string{task.Name, task.ResourceVersion}
		if e := task.Status.StageExecution; e != nil {
			if tasks[e.ID] != nil {
				return nil, fmt.Errorf("duplicate Task attempt in reservation inventory")
			}
			tasks[e.ID] = task
		}
	}
	for _, scope := range inventory.Stages {
		view.members[string(scope.UID)] = [2]string{scope.Name, scope.ResourceVersion}
	}
	for key, cents := range view.amounts {
		if cents == 0 || view.lanes[key] {
			continue
		}
		if err := view.attribute(ctx, repo, tasks[key], cents); err != nil {
			return nil, err
		}
	}
	return view, nil
}

// ObserveStageExecutorReservations projects durable obligations for the
// read-only dashboard. Admission also needs manager-local reservations and
// must use ReadStageTaskExecutorReservations and its independent recheck.
func ObserveStageExecutorReservations(ctx context.Context, repo *gogit.Repository, tasks map[string]*tidev1.Task, obligations []Obligation) (*StageTaskExecutorReservations, error) {
	view := &StageTaskExecutorReservations{costs: make(map[tidev1.ScopeRef]int64)}
	seen := make(map[string]bool)
	for _, obligation := range obligations {
		if !obligation.LeafExecutor {
			continue
		}
		task := tasks[obligation.SourceUID]
		if task == nil || task.Spec.ProjectRef == nil || task.Spec.ProjectRef.UID != obligation.ProjectUID ||
			task.Namespace != obligation.Namespace || string(task.UID) != obligation.SourceUID {
			return nil, fmt.Errorf("executor reservation owner unavailable")
		}
		e := task.Status.StageExecution
		if e == nil || e.ID == "" || seen[e.ID] || e.ID != obligation.DispatchID || e.Settled ||
			e.Reservation == nil || e.Reservation.Cents != obligation.Cents || obligation.Cents <= 0 {
			return nil, fmt.Errorf("executor reservation attempt unavailable")
		}
		seen[e.ID] = true
		if err := view.attribute(ctx, repo, task, obligation.Cents); err != nil {
			return nil, err
		}
	}
	return view, nil
}

func (v *StageTaskExecutorReservations) attribute(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, cents int64) error {
	if task == nil || task.Status.StageExecution.Reservation == nil {
		return fmt.Errorf("leaf reservation lacks durable Task attribution")
	}
	e := task.Status.StageExecution
	input, err := stage.ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	if e.Settled {
		if e.SettledCostCents == nil || *e.SettledCostCents < 0 {
			return fmt.Errorf("settled local reservation lacks exact acknowledgment")
		}
		// A stale process-local copy is already represented in acknowledged
		// costs. Do not turn that copy into another financial obligation.
		return nil
	}
	if len(input.Ancestry) == 0 {
		return stage.ErrTaskSettlementAncestryUnknown
	}
	for _, ancestor := range input.Ancestry {
		prior, err := v.ReservedCents(ancestor.Stage)
		if err != nil {
			return err
		}
		if cents < 0 || cents > math.MaxInt64-prior {
			return fmt.Errorf("ancestor executor reservation would overflow")
		}
		v.costs[ancestor.Stage] = prior + cents
	}
	return nil
}

// ReservedCents returns an overlapping ancestor view, never a Project debit.
func (v *StageTaskExecutorReservations) ReservedCents(scope tidev1.ScopeRef) (int64, error) {
	if v == nil || v.costs == nil || scope.Kind != "Stage" || len(scope.Name) == 0 || len(scope.Name) > 253 || len(scope.UID) == 0 || len(scope.UID) > 128 {
		return 0, fmt.Errorf("invalid executor reservation scope")
	}
	for ancestor := range v.costs {
		if ancestor.UID == scope.UID && ancestor != scope {
			return 0, fmt.Errorf("executor reservation ancestor identity changed")
		}
	}
	return v.costs[scope], nil
}

// Check rederives the bounded accounting view and compares Project/member
// versions, amounts, classification and original attribution. It never mutates
// the caller's reservation store or replaces Project Lease serialization.
func (v *StageTaskExecutorReservations) Check(ctx context.Context, reader client.Reader, repo *gogit.Repository, store *ReservationStore) error {
	if v == nil || v.project == nil {
		return fmt.Errorf("uninitialized executor reservation view")
	}
	fresh, err := readStageTaskExecutorReservations(ctx, reader, repo, store, v.project)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(v, fresh) {
		return fmt.Errorf("executor reservation sources changed")
	}
	return nil
}
