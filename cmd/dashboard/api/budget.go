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

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type projectBudgetLimit struct {
	Kind          string `json:"kind"`
	CapCents      *int64 `json:"capCents"`
	Source        string `json:"source"`
	HeadroomCents *int64 `json:"headroomCents,omitempty"`
}

type projectBudgetSnapshot struct {
	Attribution              *stageAttribution     `json:"attribution,omitempty"`
	ScopeUID                 string                `json:"scopeUid,omitempty"`
	Envelopes                []scopeBudgetEnvelope `json:"envelopes,omitempty"`
	AncestorCoverage         string                `json:"ancestorCoverage,omitempty"`
	Limits                   []projectBudgetLimit  `json:"limits"`
	ProjectUID               string                `json:"projectUid"`
	Namespace                string                `json:"namespace"`
	FetchedAt                metav1.Time           `json:"fetchedAt"`
	RecordedCents            int64                 `json:"recordedCents"`
	ReservedCents            int64                 `json:"reservedCents"`
	UnknownCostDispatches    int64                 `json:"unknownCostDispatches"`
	TokensSpent              int64                 `json:"tokensSpent"`
	WindowStart              *metav1.Time          `json:"windowStart,omitempty"`
	ExplicitCapCents         int64                 `json:"explicitCapCents"`
	ExplicitCapHeadroomCents *int64                `json:"explicitCapHeadroomCents,omitempty"`
	ReservationCount         int                   `json:"reservationCount"`
}

// budgetProjectReader pins obligation projection to the already-read Project.
// Source Gets remain authoritative; the final Project version check rejects
// concurrent settlement. This also avoids an unbounded namespace Project List.
type budgetProjectReader struct {
	client.Reader
	project *tidev1.Project
}

func (r budgetProjectReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if projects, ok := list.(*tidev1.ProjectList); ok {
		projects.Items = []tidev1.Project{*r.project.DeepCopy()}
		return nil
	}
	return r.Reader.List(ctx, list, opts...)
}

// GetBudget derives current all-role reservations from the same durable
// obligation projection used by startup/admission, including retained Jobs.
func (h *DispatchesHandler) GetBudget(w http.ResponseWriter, r *http.Request) {
	ns, uid := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid")
	if ns == "" || uid == "" {
		writeError(w, 400, "namespace and projectUid are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	key := client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}
	scopeUID := r.URL.Query().Get("scopeUid")
	for range stageSnapshotAttempts {
		var project tidev1.Project
		if err := reader.Get(ctx, key, &project); err != nil {
			if apierrors.IsNotFound(err) {
				writeError(w, 404, "project not found")
			} else {
				writeError(w, 503, "project accounting unavailable")
			}
			return
		}
		if string(project.UID) != uid || client.ObjectKeyFromObject(&project) != key {
			writeError(w, 409, "project identity changed")
			return
		}

		result := h.readBudgetSnapshot(ctx, w, reader, &project, scopeUID)
		if result == nil {
			return
		}
		var latest tidev1.Project
		if err := reader.Get(ctx, key, &latest); err != nil {
			writeError(w, 503, "project accounting recheck failed")
			return
		}
		if project.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
			// Only a confirmed advance on the same live Project permits a
			// retry. Rebuild reservations and attribution under the same deadline.
			err := checkStageSnapshot(ctx, reader, &project, &latest)
			if errors.Is(err, errStageSnapshotAdvanced) {
				continue
			}
			if err != nil {
				break
			}
		} else if latest.UID != project.UID || latest.ResourceVersion != project.ResourceVersion {
			break
		}
		writeJSON(w, 200, result)
		return
	}
	writeError(w, 409, "project accounting changed during read; retry snapshot")
}

func (h *DispatchesHandler) readBudgetSnapshot(ctx context.Context, w http.ResponseWriter, reader client.Reader, project *tidev1.Project, scopeUID string) *projectBudgetSnapshot {
	ns, uid := project.Namespace, string(project.UID)
	// PendingUsage is already charged but its source may not yet acknowledge it.
	// Never sum that charge and its still-visible reservation as fresh headroom.
	if project.Status.Budget.PendingUsage != nil {
		writeError(w, 503, "settlement acknowledgement pending; retry accounting snapshot")
		return nil
	}
	var jobs batchv1.JobList
	if err := reader.List(ctx, &jobs, client.InNamespace(ns), client.MatchingLabels{owner.LabelProjectUID: uid}, client.Limit(dispatchInventoryLimit+1)); err != nil {
		writeError(w, 503, "reservation inventory unavailable")
		return nil
	}
	if len(jobs.Items) > dispatchInventoryLimit || jobs.Continue != "" {
		writeError(w, 422, "project reservation inventory exceeds the supported 4096-job read bound")
		return nil
	}
	var obligations []budget.Obligation
	var err error
	if project.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
		obligations, err = budget.ReadProjectObligations(ctx, budgetProjectReader{Reader: reader, project: project}, project, jobs.Items)
	} else {
		obligations, err = budget.OutstandingObligations(ctx, budgetProjectReader{Reader: reader, project: project}, jobs.Items)
	}
	if err != nil {
		writeError(w, 503, "reservation identity or acknowledgement unavailable")
		return nil
	}
	var reserved int64
	for _, o := range obligations {
		reserved += o.Cents
	}
	var envelopes []scopeBudgetEnvelope
	var coverage string
	var attribution *stageAttribution
	if scopeUID != "" {
		members, objects, readErr := h.scopeMembers(ctx, project)
		if readErr != nil {
			writeError(w, 503, "budget scope inventory unavailable")
			return nil
		}
		if _, ok := members[scopeUID]; !ok {
			writeError(w, 409, "selected scope identity changed")
			return nil
		}
		if project.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
			attribution = h.stageCharges(ctx, project, members, objects)
			envelopes, coverage = h.stageBudgetEnvelopes(ctx, reader, project, scopeUID, members, objects, obligations)
		} else {
			envelopes, coverage, readErr = scopeBudgetEnvelopes(scopeUID, members, objects, obligations)
			if readErr != nil {
				writeError(w, 503, "budget ancestor accounting unavailable")
				return nil
			}
		}
	}
	b := project.Status.Budget
	result := projectBudgetSnapshot{ProjectUID: uid, Namespace: ns, FetchedAt: metav1.Now(), RecordedCents: b.CostSpentCents, ReservedCents: reserved, UnknownCostDispatches: b.UnknownCostDispatches, TokensSpent: b.TokensSpent, WindowStart: b.WindowStart, ExplicitCapCents: project.Spec.Budget.AbsoluteCapCents, ReservationCount: len(obligations)}
	if result.ExplicitCapCents > 0 && b.CostSpentCents >= 0 {
		// Clamp before subtraction to avoid overflow and distinguish available
		// headroom from overspend. Other admission limits may be stricter.
		headroom := max(int64(0), result.ExplicitCapCents-b.CostSpentCents)
		headroom = max(int64(0), headroom-reserved)
		result.ExplicitCapHeadroomCents = &headroom
	}
	result.ScopeUID, result.Envelopes, result.AncestorCoverage = scopeUID, envelopes, coverage
	result.Attribution = attribution
	result.Limits = projectBudgetLimits(project, h.BudgetDefaults, reserved)
	return &result
}

// Defaults are known only when the dashboard was configured with the same
// installation values as the manager. Missing configuration is not unlimited.
func projectBudgetLimits(project *tidev1.Project, defaults *budget.Defaults, reserved int64) []projectBudgetLimit {
	d := budget.Defaults{}
	if defaults != nil {
		d = *defaults
	}
	absolute, rolling := budget.EffectiveCaps(project, d)
	rows := []projectBudgetLimit{{Kind: "absolute", Source: "unavailable"}, {Kind: "rolling", Source: "unavailable"}}
	for i, values := range [][2]int64{{project.Spec.Budget.AbsoluteCapCents, absolute}, {project.Spec.Budget.RollingWindowCapCents, rolling}} {
		if values[0] > 0 {
			rows[i].Source = "Project"
		} else if defaults != nil {
			rows[i].Source = "installation configuration"
		} else {
			continue
		}
		cap := values[1]
		rows[i].CapCents = &cap
		if cap > 0 && project.Status.Budget.CostSpentCents >= 0 {
			headroom := max(int64(0), cap-project.Status.Budget.CostSpentCents)
			headroom = max(int64(0), headroom-reserved)
			rows[i].HeadroomCents = &headroom
		}
	}
	return rows
}
