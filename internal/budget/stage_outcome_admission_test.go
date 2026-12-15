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
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageOutcomeAdmissionFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	c, p, s := stageOutcomeAccountingFixture(t)
	p.Finalizers = []string{ProjectAccountingFinalizer}
	p.Spec.Budget.AbsoluteCapCents = 1000
	if err := c.Update(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	e := s.Status.VerificationExecution
	e.State, e.JobUID, e.Reservation, e.DispatchStartedAt, e.FinishedAt, e.Output = stageRequestedState, "", nil, nil, nil, nil
	if err := c.Status().Update(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return c, p, s
}

func TestStageOutcomeReservationAdmission(t *testing.T) {
	ctx := context.Background()
	c, p, s := stageOutcomeAdmissionFixture(t)
	planner := s.Status.PlannerExecution.DeepCopy()
	store := NewReservationStore()
	a := StageOutcomeReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
	got, err := a.Reserve(ctx, s, 600)
	if err != nil {
		t.Fatal(err)
	}
	e := got.Status.VerificationExecution
	if e.Reservation == nil || e.Reservation.Cents != 600 || store.TotalReservedForProject(p) != 600 || !store.nonExecutor[e.ID] || !reflect.DeepEqual(planner, got.Status.PlannerExecution) {
		t.Fatal("outcome reservation overwrote authoring or entered executor envelope")
	}
	if err := a.CheckReservedHeadroom(ctx, got, p); err != nil {
		t.Fatal(err)
	}
	stamp := e.Reservation.ReservedAt
	store.ReserveNonExecutorForProject(p, e.ID, 750)
	got, err = a.Reserve(ctx, s, 999)
	if err != nil || got.Status.VerificationExecution.Reservation.Cents != 600 || !got.Status.VerificationExecution.Reservation.ReservedAt.Equal(&stamp) || store.ReservedFor(e.ID) != 750 {
		t.Fatal("retry changed durable receipt or lowered conservative coverage", err)
	}
	p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
	if err := c.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	claimed, err := a.ClaimBypass(ctx, got)
	if err != nil {
		t.Fatal(err)
	}
	if !IsStageOutcomeBudgetBypassed(claimed, got, time.Now()) || IsStageBudgetBypassed(claimed, got, time.Now()) {
		t.Fatal("grant escaped original outcome role")
	}
}

func TestStageOutcomeAdmissionFinancialAndAuthorityGates(t *testing.T) {
	for _, name := range []string{"one cent below", "strict boundary", "bypass", "bypass cannot waive holds", "pending", "recovering", "missing authority", "Project protection", "Stage protection", "stale Stage", "changed input", "negative spend", "overflow", "unscoped reservation", "already bound", "already started", "wrong revision", "wrong ID", "callback mutation"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := stageOutcomeAdmissionFixture(t)
			store := NewReservationStore()
			a := StageOutcomeReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
			wantErr := name != "one cent below" && name != "bypass" && name != "callback mutation"
			p.Spec.Budget.AbsoluteCapCents = 1000
			switch name {
			case "strict boundary":
				p.Spec.Budget.AbsoluteCapCents = 100
			case "one cent below", "callback mutation":
				p.Spec.Budget.AbsoluteCapCents = 101
			case "bypass", "bypass cannot waive holds":
				p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			case "pending":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			case "recovering":
				a.Store = NewRecoveringReservationStore()
			case "missing authority":
				a.Check = nil
			case "Project protection":
				p.Finalizers = nil
			case "Stage protection":
				s.Finalizers = nil
			case "negative spend":
				p.Status.Budget.CostSpentCents = -1
			case "overflow":
				p.Status.Budget.CostSpentCents = math.MaxInt64
				p.Spec.Budget.AbsoluteCapCents = 0
			case "unscoped reservation":
				store.Reserve("ambiguous", 900)
			case "already bound":
				s.Status.VerificationExecution.JobUID = "unexpected"
			case "already started":
				s.Status.VerificationExecution.DispatchStartedAt = &s.Status.VerificationExecution.RequestedAt
			case "wrong revision":
				s.Status.VerificationExecution.Revision.Revision++
			case "wrong ID":
				s.Status.VerificationExecution.ID = "wrong"
			}
			if name == "bypass cannot waive holds" {
				a.Check = func(context.Context, *tidev1.Project, *tidev1.Stage) error { return errors.New("verification halt") }
			}
			if name == "callback mutation" {
				a.Check = func(_ context.Context, p *tidev1.Project, s *tidev1.Stage) error {
					p.Status.Budget.CostSpentCents = 999
					s.Status.PlannerExecution = nil
					s.Status.VerificationExecution = nil
					return nil
				}
			}
			ps, ss := p.Status.DeepCopy(), s.Status.DeepCopy()
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			p.Status = *ps
			if err := c.Status().Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			if err := c.Update(ctx, s); err != nil {
				t.Fatal(err)
			}
			s.Status = *ss
			if err := c.Status().Update(ctx, s); err != nil {
				t.Fatal(err)
			}
			if name == "stale Stage" {
				s.ResourceVersion = "stale"
			}
			if name == "changed input" {
				s.Status.VerificationExecution.Input.SHA256 = strings.Repeat("f", 64)
			}
			got, err := a.Reserve(ctx, s, 100)
			if (err != nil) != wantErr {
				t.Fatal("financial or authority gate result differs", err)
			}
			if wantErr {
				var actual tidev1.Stage
				if err := c.Get(ctx, client.ObjectKeyFromObject(s), &actual); err != nil {
					t.Fatal(err)
				}
				if actual.Status.VerificationExecution.Reservation != nil || store.ReservedFor(actual.Status.VerificationExecution.ID) != 0 {
					t.Fatal("held outcome acquired money protection")
				}
			}
			if !wantErr && (got.Status.VerificationExecution.Reservation.Cents != 100 || got.Status.PlannerExecution == nil) {
				t.Fatal("admitted outcome changed unrelated authoring")
			}
		})
	}
}

func TestStageOutcomeReservationAdmissionInterruptedWrite(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", after), func(t *testing.T) {
			ctx := context.Background()
			c, p, s := stageOutcomeAdmissionFixture(t)
			planner := s.Status.PlannerExecution.DeepCopy()
			store := NewReservationStore()
			lost := errors.New("lost outcome reservation response")
			a := StageOutcomeReservationAdmission{Reader: c, Client: &lostStageReservationClient{Client: c, after: after, failure: lost}, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
			if _, err := a.Reserve(ctx, s, 600); !errors.Is(err, lost) {
				t.Fatal("write interruption not observed", err)
			}
			a.Client = c
			if after {
				_, _, other := newStageAdmissionFixture(t)
				other.Name, other.UID, other.ResourceVersion = "other", "other-uid", ""
				other.Status.PlannerExecution.OwnerUID = string(other.UID)
				if err := c.Create(ctx, other); err != nil {
					t.Fatal(err)
				}
				pa := StageReservationAdmission{Reader: c, Client: c, Store: store, Check: a.Check}
				if _, err := pa.Reserve(ctx, other, 400); err == nil {
					t.Fatal("lost outcome response freed durable Project cap")
				}
			}
			got, err := a.Reserve(ctx, s, 600)
			if err != nil {
				t.Fatal(err)
			}
			if store.TotalReservedForProject(p) != 600 || !reflect.DeepEqual(planner, got.Status.PlannerExecution) {
				t.Fatal("recovery duplicated money or changed planner")
			}
			store.Release(got.Status.VerificationExecution.ID)
			got, err = a.Reserve(ctx, got, 999)
			if err != nil || got.Status.VerificationExecution.Reservation.Cents != 600 || store.TotalReservedForProject(p) != 600 {
				t.Fatal("retry replaced immutable original estimate", err)
			}
		})
	}
}

func TestStageOutcomeBypassInterruptedClaimAndRelease(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", after), func(t *testing.T) {
			ctx := context.Background()
			c, p, s := stageOutcomeAdmissionFixture(t)
			p.Spec.Budget.AbsoluteCapCents = 1
			p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true", "preserved": "value"}
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			a := StageOutcomeReservationAdmission{Reader: c, Client: c, Store: NewReservationStore(), Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
			got, err := a.Reserve(ctx, s, 100)
			if err != nil {
				t.Fatal(err)
			}
			lost := errors.New("lost outcome bypass response")
			fault := &stageBypassFaultClient{Client: c, after: after, failure: lost}
			a.Client = fault
			if _, err := a.ClaimBypass(ctx, got); !errors.Is(err, lost) {
				t.Fatal("claim write interruption not observed", err)
			}
			fault.failure = nil
			p, err = a.ClaimBypass(ctx, got)
			if err != nil {
				t.Fatal(err)
			}
			want := 2
			if after {
				want = 1
			}
			if fault.patches != want || !IsStageOutcomeBudgetBypassed(p, got, time.Now()) || IsStageBudgetBypassed(p, got, time.Now()) || p.Annotations["preserved"] != "value" {
				t.Fatal("claim recovery changed role or repeated committed write")
			}
			if err := a.CheckReservedHeadroom(ctx, got, p); err != nil {
				t.Fatal(err)
			}
			if err := ReleaseStageOutcomeBypassClaim(ctx, c, c, got); err == nil {
				t.Fatal("unsettled grant released")
			}
			e := got.Status.VerificationExecution
			stamp := metav1.Now()
			e.State, e.FinishedAt, e.Settled, e.SettledCostCents = stageUnknownState, &stamp, true, new(int64(100))
			if err := c.Status().Update(ctx, got); err != nil {
				t.Fatal(err)
			}
			p.Annotations["tideproject.k8s/bypass-budget"] = "true"
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			fault.patches, fault.failure = 0, lost
			if err := ReleaseStageOutcomeBypassClaim(ctx, c, fault, got); !errors.Is(err, lost) {
				t.Fatal("release write interruption not observed", err)
			}
			fault.failure = nil
			if err := ReleaseStageOutcomeBypassClaim(ctx, c, fault, got); err != nil {
				t.Fatal(err)
			}
			if fault.patches != want {
				t.Fatal("release repeated committed write")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if p.Annotations[StageBypassClaimAnnotation] != "" || p.Annotations["tideproject.k8s/bypass-budget"] != "true" || p.Annotations["preserved"] != "value" {
				t.Fatal("release refunded consumed grant or removed fresh grant")
			}
		})
	}
}

func TestStageOutcomeBypassCrossRoleTurnover(t *testing.T) {
	for _, otherRole := range []string{"planner", "Task executor", "Task check"} {
		for _, outcomeFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/outcome first=%v", otherRole, outcomeFirst), func(t *testing.T) {
				ctx := context.Background()
				c, p, s := stageOutcomeAdmissionFixture(t)
				a := StageOutcomeReservationAdmission{Reader: c, Client: c, Store: NewReservationStore(), Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
				var err error
				s, err = a.Reserve(ctx, s, 100)
				if err != nil {
					t.Fatal(err)
				}
				var claimOther func() (*tidev1.Project, error)
				var settleOther func()
				if otherRole == "planner" {
					s.Status.PlannerExecution.State, s.Status.PlannerExecution.Settled, s.Status.PlannerExecution.Reservation, s.Status.PlannerExecution.FinishedAt = stageRequestedState, false, nil, nil
					if err := c.Status().Update(ctx, s); err != nil {
						t.Fatal(err)
					}
					pa := StageReservationAdmission{Reader: c, Client: c, Store: a.Store, Check: a.Check}
					s, err = pa.Reserve(ctx, s, 100)
					if err != nil {
						t.Fatal(err)
					}
					claimOther = func() (*tidev1.Project, error) { return pa.ClaimBypass(ctx, s) }
					settleOther = func() {
						e := s.Status.PlannerExecution
						stamp := metav1.Now()
						e.State, e.Settled, e.FinishedAt = stageUnknownState, true, &stamp
						if err := c.Status().Update(ctx, s); err != nil {
							t.Fatal(err)
						}
					}
				} else {
					var task *tidev1.Task
					if otherRole == "Task check" {
						_, _, task, _ = stageTaskCheckAdmissionFixture(t)
					} else {
						_, _, task = newStageTaskAdmissionFixture(t)
					}
					if otherRole == "Task executor" {
						task.Status.StageExecution.ID = "distinct-task-executor"
					}
					task.ResourceVersion = ""
					if err := c.Create(ctx, task); err != nil {
						t.Fatal(err)
					}
					ta := StageTaskReservationAdmission{Reader: c, Client: c, Store: a.Store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
					lane := "executor"
					if otherRole == "Task check" {
						ta.lane = "verifier"
						lane = "verifier"
					}
					task, err = ta.Reserve(ctx, task, 100)
					if err != nil {
						t.Fatal(err)
					}
					claimOther = func() (*tidev1.Project, error) { return ta.ClaimBypass(ctx, task) }
					settleOther = func() {
						e := stageTaskLaneExecution(task, lane)
						stamp := metav1.Now()
						e.State, e.Settled, e.FinishedAt, e.SettledCostCents = stageUnknownState, true, &stamp, new(int64(100))
						if lane == "verifier" {
							check := task.Status.StageCheckExecution
							check.State, check.Settled, check.FinishedAt, check.SettledCostCents = e.State, e.Settled, e.FinishedAt, e.SettledCostCents
						}
						if err := c.Status().Update(ctx, task); err != nil {
							t.Fatal(err)
						}
					}
				}
				claimOutcome := func() (*tidev1.Project, error) { return a.ClaimBypass(ctx, s) }
				first, second := claimOther, claimOutcome
				if outcomeFirst {
					first, second = claimOutcome, claimOther
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
				if err := c.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
				p, err = first()
				if err != nil {
					t.Fatal(err)
				}
				original := p.Annotations[StageBypassClaimAnnotation]
				p.Annotations["tideproject.k8s/bypass-budget"] = "true"
				if err := c.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
				if _, err := second(); err == nil {
					t.Fatal("turnover revoked unsettled other role")
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if p.Annotations[StageBypassClaimAnnotation] != original || p.Annotations["tideproject.k8s/bypass-budget"] != "true" {
					t.Fatal("held turnover changed grant")
				}
				if outcomeFirst {
					e := s.Status.VerificationExecution
					stamp := metav1.Now()
					e.State, e.Settled, e.FinishedAt, e.SettledCostCents = stageUnknownState, true, &stamp, new(int64(100))
					if err := c.Status().Update(ctx, s); err != nil {
						t.Fatal(err)
					}
				} else {
					settleOther()
				}
				// Both roles can share a Stage; refresh it after the other slot's settlement.
				if err := c.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
				p, err = second()
				if err != nil {
					t.Fatal(err)
				}
				if p.Annotations[StageBypassClaimAnnotation] == original || p.Annotations["tideproject.k8s/bypass-budget"] != "" {
					t.Fatal("settled turnover did not bind fresh role")
				}
			})
		}
	}
}

func TestStageOutcomeReservedHeadroom(t *testing.T) {
	for _, name := range []string{"below boundary", "strict boundary", "larger conservative amount", "pending", "stale Project", "stale Stage", "claimed own grant", "other role grant", "matching Job once"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := stageOutcomeAdmissionFixture(t)
			a := StageOutcomeReservationAdmission{Reader: c, Client: c, Store: NewReservationStore(), Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
			var err error
			s, err = a.Reserve(ctx, s, 100)
			if err != nil {
				t.Fatal(err)
			}
			p.Spec.Budget.AbsoluteCapCents = 101
			switch name {
			case "strict boundary":
				p.Spec.Budget.AbsoluteCapCents = 100
			case "larger conservative amount":
				a.Store.ReserveNonExecutorForProject(p, s.Status.VerificationExecution.ID, 101)
			case "pending":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			case "claimed own grant":
				p.Spec.Budget.AbsoluteCapCents = 1
				p.Annotations = map[string]string{StageBypassClaimAnnotation: string(p.UID) + "/" + string(s.UID) + "/" + s.Status.VerificationExecution.ID}
			case "other role grant":
				p.Spec.Budget.AbsoluteCapCents = 1
				p.Annotations = map[string]string{StageBypassClaimAnnotation: string(p.UID) + "/" + string(s.UID) + "/" + s.Status.PlannerExecution.ID}
			case "matching Job once":
				e := s.Status.VerificationExecution
				e.State, e.JobUID, e.DispatchStartedAt = "Running", "outcome-job-uid", &e.Reservation.ReservedAt
				if err := c.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
				job := stageOutcomeAccountingJob(s)
				job.Status.Conditions = nil
				if err := c.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			status := p.Status.DeepCopy()
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			p.Status = *status
			if err := c.Status().Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			if name == "stale Project" {
				p.ResourceVersion = "stale"
			}
			if name == "stale Stage" {
				s.ResourceVersion = "stale"
			}
			wantErr := name != "below boundary" && name != "claimed own grant" && name != "matching Job once"
			rv, annotations, planner := p.ResourceVersion, p.Annotations, s.Status.PlannerExecution.DeepCopy()
			err = a.CheckReservedHeadroom(ctx, s, p)
			if (err != nil) != wantErr {
				t.Fatal("reserved outcome headroom result differs", err)
			}
			if p.ResourceVersion != rv || !reflect.DeepEqual(annotations, p.Annotations) || !reflect.DeepEqual(planner, s.Status.PlannerExecution) {
				t.Fatal("read-only financial check mutated source or bypass")
			}
		})
	}
}

func TestStageOutcomeAdmissionFreshAuthorityFence(t *testing.T) {
	for _, target := range []string{"Project", "Stage"} {
		for _, boundary := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/check=%d", target, boundary), func(t *testing.T) {
				ctx := context.Background()
				c, p, s := stageOutcomeAdmissionFixture(t)
				store := NewReservationStore()
				calls := 0
				a := StageOutcomeReservationAdmission{Reader: c, Client: c, Store: store, Check: func(ctx context.Context, _ *tidev1.Project, _ *tidev1.Stage) error {
					calls++
					if calls != boundary {
						return nil
					}
					var obj client.Object = s.DeepCopy()
					if target == "Project" {
						obj = p.DeepCopy()
					}
					if err := c.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
						return err
					}
					obj.SetAnnotations(map[string]string{"concurrent": "changed"})
					return c.Update(ctx, obj)
				}}
				_, err := a.Reserve(ctx, s, 100)
				if err == nil {
					t.Fatal("changed observed authority permitted reservation")
				}
				if store.ReservedFor(s.Status.VerificationExecution.ID) != 0 {
					t.Fatal("failed admission published local reservation")
				}
			})
		}
	}
}
