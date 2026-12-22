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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type outcomeCompletionFault struct {
	client.Client
	boundary     string
	after, fired bool
	planner      bool
	failure      error
	// race, when set, lands a concurrent write before the selected write proceeds.
	race func(context.Context, client.Object) error
}

func (f *outcomeCompletionFault) selected(ctx context.Context, obj client.Object) bool {
	switch next := obj.(type) {
	case *tidev1.Stage:
		if f.boundary == "local resolution" {
			return meta.IsStatusConditionFalse(next.Status.Conditions, tidev1.ConditionVerifyHalt)
		}
		var old tidev1.Stage
		if err := f.Get(ctx, client.ObjectKeyFromObject(next), &old); err != nil {
			return false
		}
		if f.planner {
			e, prior := next.Status.PlannerExecution, old.Status.PlannerExecution
			return e != nil && prior != nil && (f.boundary == "terminal" && e.FinishedAt != nil && prior.FinishedAt == nil || f.boundary == "settlement" && e.Settled && !prior.Settled)
		}
		e, prior := next.Status.VerificationExecution, old.Status.VerificationExecution
		return e != nil && prior != nil && (f.boundary == "output" && e.Output != nil && prior.Output == nil || f.boundary == "terminal" && e.FinishedAt != nil && prior.FinishedAt == nil || f.boundary == "settlement" && e.Settled && !prior.Settled)
	case *tidev1.Project:
		if f.boundary == "resume fence" {
			return next.Annotations[tidev1.AnnotationVerifyResumedAt] != ""
		}
		if f.boundary == "project resolution" {
			return meta.IsStatusConditionFalse(next.Status.Conditions, tidev1.ConditionVerifyHalt)
		}
		if f.boundary == "verification halt" {
			return meta.IsStatusConditionTrue(next.Status.Conditions, tidev1.ConditionVerifyHalt)
		}
		var old tidev1.Project
		if err := f.Get(ctx, client.ObjectKeyFromObject(next), &old); err != nil {
			return false
		}
		return f.boundary == "pending" && next.Status.Budget.PendingUsage != nil && old.Status.Budget.PendingUsage == nil || f.boundary == "clear" && next.Status.Budget.PendingUsage == nil && old.Status.Budget.PendingUsage != nil || f.boundary == "release" && next.Annotations[budget.StageBypassClaimAnnotation] == "" && old.Annotations[budget.StageBypassClaimAnnotation] != ""
	}
	return false
}

func (f *outcomeCompletionFault) cut(ctx context.Context, obj client.Object, write func() error) error {
	if f.fired || !f.selected(ctx, obj) {
		return write()
	}
	f.fired = true
	if f.race != nil {
		if err := f.race(ctx, obj); err != nil {
			return err
		}
		return write()
	}
	if f.after {
		if err := write(); err != nil {
			return err
		}
	}
	return f.failure
}

func (f *outcomeCompletionFault) Status() client.SubResourceWriter {
	return outcomeCompletionFaultStatus{SubResourceWriter: f.Client.Status(), fault: f}
}
func (f *outcomeCompletionFault) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	return f.cut(ctx, obj, func() error { return f.Client.Patch(ctx, obj, patch, opts...) })
}

type outcomeCompletionFaultStatus struct {
	client.SubResourceWriter
	fault *outcomeCompletionFault
}

func (s outcomeCompletionFaultStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	return s.fault.cut(ctx, obj, func() error { return s.SubResourceWriter.Update(ctx, obj, opts...) })
}
func (s outcomeCompletionFaultStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	return s.fault.cut(ctx, obj, func() error { return s.SubResourceWriter.Patch(ctx, obj, patch, opts...) })
}

func TestStageOutcomeCompletionWriteCuts(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"output", "pending", "settlement", "clear", "release"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s after=%v", boundary, after), func(t *testing.T) {
				t.Parallel()
				r, p, s, _ := terminalSyntheticOutcome(t)
				ctx := context.Background()
				planner := s.Status.PlannerExecution.DeepCopy()
				spent := p.Status.Budget.CostSpentCents
				if boundary == "release" {
					if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
						t.Fatal(err)
					}
					p.Annotations = map[string]string{budget.StageBypassClaimAnnotation: string(p.UID) + "/" + string(s.UID) + "/" + s.Status.VerificationExecution.ID, "tideproject.k8s/bypass-budget": "true"}
					if err := r.Update(ctx, p); err != nil {
						t.Fatal(err)
					}
				}
				fault := &outcomeCompletionFault{Client: r.Client, boundary: boundary, after: after, failure: errors.New("synthetic lost completion response")}
				r.Client, r.APIReader = fault, fault
				r.OutcomeDispatchEnabled = false
				request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
				if _, err := r.Reconcile(ctx, request); !errors.Is(err, fault.failure) || !fault.fired {
					t.Fatalf("cut not exercised: %v", err)
				}
				for range 3 {
					if _, err := r.Reconcile(ctx, request); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil || !s.Status.VerificationExecution.Settled || !reflect.DeepEqual(planner, s.Status.PlannerExecution) {
					t.Fatal("recovery changed original charge or planner")
				}
				repo, err := r.stageRepository(s)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s); err != nil {
					t.Fatal(err)
				}
				if r.Deps.Reservations.TotalReservedForProject(p) != 0 {
					t.Fatal("completed archive retained reservation")
				}
				if boundary == "release" && (p.Annotations[budget.StageBypassClaimAnnotation] != "" || p.Annotations["tideproject.k8s/bypass-budget"] != "true") {
					t.Fatal("release lost newer grant or retained consumed claim")
				}
			})
		}
	}
}
