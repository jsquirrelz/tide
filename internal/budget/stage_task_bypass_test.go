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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageTaskConsumedBypassHeadroom(t *testing.T) {
	ctx := context.Background()
	c, p, task := newStageTaskAdmissionFixture(t)
	a := StageTaskReservationAdmission{Reader: c, Client: c, Store: NewReservationStore(), Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
	reserved, err := a.Reserve(ctx, task, 600)
	if err != nil {
		t.Fatal(err)
	}
	p.Spec.Budget.AbsoluteCapCents = 1
	p.Annotations = map[string]string{StageBypassClaimAnnotation: string(p.UID) + "/" + string(task.UID) + "/" + reserved.Status.StageExecution.ID}
	if err := c.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckReservedHeadroom(ctx, reserved, p); err != nil {
		t.Fatal("consumed exact Task grant did not survive dispatch recheck", err)
	}
	other := reserved.DeepCopy()
	other.Name, other.UID, other.ResourceVersion = "other", "other", ""
	other.Status.StageExecution.ID, other.Status.StageExecution.OwnerUID = "other-attempt", "other"
	if err := c.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckReservedHeadroom(ctx, other, p); err == nil {
		t.Fatal("another Task used the consumed grant")
	}
}

func TestStageTaskBypassClaimLostResponse(t *testing.T) {
	for _, after := range []bool{false, true} {
		name := "before commit"
		if after {
			name = "after commit"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := newStageTaskAdmissionFixture(t)
			store := NewReservationStore()
			p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true", "preserved": "value"}
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			admission := StageTaskReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			var err error
			s, err = admission.Reserve(ctx, s, 600)
			if err != nil {
				t.Fatal(err)
			}
			lost := errors.New("lost claim response")
			fault := &stageBypassFaultClient{Client: c, after: after, failure: lost}
			admission.Client = fault
			if _, err := admission.ClaimBypass(ctx, s); !errors.Is(err, lost) {
				t.Fatal("missing injected failure", err)
			}
			fault.failure = nil
			claimed, err := admission.ClaimBypass(ctx, s)
			if err != nil {
				t.Fatal(err)
			}
			if claimed.Annotations["tideproject.k8s/bypass-budget"] != "" || claimed.Annotations["preserved"] != "value" || !IsStageTaskBudgetBypassed(claimed, s, time.Now()) {
				t.Fatal("claim did not consume and retain exact authority")
			}
			wantPatches := 2
			if after {
				wantPatches = 1
			}
			if fault.patches != wantPatches {
				t.Fatal("recovery repeated committed claim")
			}
			again, err := admission.ClaimBypass(ctx, s)
			if err != nil || again.ResourceVersion != claimed.ResourceVersion {
				t.Fatal("claim retry rewrote Project", err)
			}
			for _, change := range []string{"sibling", "attempt", "settled", "Project"} {
				changed := s.DeepCopy()
				project := claimed.DeepCopy()
				switch change {
				case "sibling":
					changed.UID = "other"
					changed.Status.StageExecution.OwnerUID = "other"
				case "attempt":
					changed.Status.StageExecution.ID = "other"
				case "settled":
					changed.Status.StageExecution.Settled = true
				case "Project":
					project.UID = "other"
				}
				if IsStageTaskBudgetBypassed(project, changed, time.Now()) {
					t.Fatal("claim escaped exact active attempt", change)
				}
			}
			// A fresh operator grant remains available; recovery cannot consume it again.
			claimed.Annotations["tideproject.k8s/bypass-budget"] = "true"
			if err := c.Update(ctx, claimed); err != nil {
				t.Fatal(err)
			}
			recovered, err := admission.ClaimBypass(ctx, s)
			if err != nil || recovered.Annotations["tideproject.k8s/bypass-budget"] != "true" {
				t.Fatal("recovery consumed a newly issued grant", err)
			}
			other := s.DeepCopy()
			other.Name = "other-stage"
			other.UID = "other-stage"
			other.ResourceVersion = ""
			other.Status.StageExecution.ID = "other-attempt"
			other.Status.StageExecution.OwnerUID = string(other.UID)
			if err := c.Create(ctx, other); err != nil {
				t.Fatal(err)
			}
			if _, err := admission.ClaimBypass(ctx, other); err == nil {
				t.Fatal("another claim revoked the earlier attempt's authority")
			}
			var retained tidev1.Project
			if err := c.Get(ctx, client.ObjectKeyFromObject(recovered), &retained); err != nil {
				t.Fatal(err)
			}
			if retained.Annotations[StageBypassClaimAnnotation] != recovered.Annotations[StageBypassClaimAnnotation] || retained.Annotations["tideproject.k8s/bypass-budget"] != "true" {
				t.Fatal("conflicting claim mutated either grant")
			}
		})
	}
}
