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
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-logr/logr"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/planreview"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// maxNamedStages bounds the Stages an ambiguous request is answered with.
const maxNamedStages = 16

// PlanHandler serves one plan revision of a Stage for review. It reads the
// Stage from the API and the plan from the retained workspace, and writes neither.
type PlanHandler struct {
	StageWorkspaceRoot string
	Client             client.Client
	JobsReader         client.Reader
	Log                logr.Logger
}

// Get implements GET /api/v1/projects/{name}/plan?namespace=<ns>[&stage=<name>][&revision=<n>].
// Without a Stage it serves the only one that waits for approval, or else the
// only one with a plan. Without a revision it serves the current one.
func (h *PlanHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	namespace, query := r.URL.Query().Get("namespace"), r.URL.Query()
	if namespace == "" {
		writeError(w, http.StatusBadRequest, "missing required query parameter: namespace")
		return
	}
	var revision int64
	if raw := query.Get("revision"); raw != "" {
		var err error
		if revision, err = strconv.ParseInt(raw, 10, 64); err != nil || revision < 1 {
			writeError(w, http.StatusBadRequest, "revision must be a positive number")
			return
		}
	}
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	var project tidev1.Project
	key := client.ObjectKey{Namespace: namespace, Name: chi.URLParam(r, "name")}
	if err := reader.Get(ctx, key, &project); err != nil {
		if apierrors.IsNotFound(err) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("project %s not found in namespace %s", key.Name, key.Namespace))
			return
		}
		h.Log.Error(err, "plan review Project read failed", "project", key.Name, "namespace", key.Namespace)
		writeError(w, http.StatusServiceUnavailable, "the Project could not be read")
		return
	}
	scope, status, err := findPlannedStage(ctx, reader, &project, query.Get("stage"))
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Sprintf("the Project's retained work could not be opened, so its plans cannot be read: %s", err))
		return
	}
	defer closeRepo()
	view, err := readPlan(ctx, reader, repo, &project, scope, revision)
	if err != nil {
		h.Log.Info("plan review refused", "project", key.Name, "stage", scope.Name, "reason", err.Error())
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	// The view names the identity to approve, so it must describe one state.
	var current tidev1.Stage
	if err := reader.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil || current.UID != scope.UID || current.Generation != scope.Generation {
		writeError(w, http.StatusConflict, "the Stage changed while its plan was read; try again")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func readPlan(ctx context.Context, reader client.Reader, repo *gogit.Repository, project *tidev1.Project, scope *tidev1.Stage, revision int64) (*planreview.Plan, error) {
	ancestry, err := stageadmission.ReadAncestry(ctx, reader, scope)
	if err != nil {
		return nil, err
	}
	policy := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
	return stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*planreview.Plan, error) {
		plans, err := stageadmission.PlanBindings(ctx, observed, scope)
		if err != nil {
			return nil, err
		}
		n := len(plans) - 1
		if revision != 0 {
			n = slices.IndexFunc(plans, func(plan tidev1.StagePlanBinding) bool { return plan.Revision == revision })
		}
		if n < 0 {
			return nil, fmt.Errorf("stage %s retains no revision %d; it has %s", scope.Name, revision, revisionList(plans))
		}
		content, err := stageadmission.ReadPlanRevision(ctx, observed, ancestry, plans[n])
		if err != nil {
			return nil, err
		}
		view, err := planreview.Build(project, scope, plans, content, policy)
		if err != nil || !view.Undecided() {
			return view, err
		}
		return view, checkPlannedWork(ctx, reader, observed, ancestry, view)
	})
}

// checkPlannedWork compares an undecided plan with the accepted work it depends
// on now, which may have changed since its planner ran.
func checkPlannedWork(ctx context.Context, reader client.Reader, repo *gogit.Repository, ancestry *stageadmission.Ancestry, view *planreview.Plan) error {
	scope := ancestry.Stages[len(ancestry.Stages)-1]
	if err := stageadmission.CheckPinsCurrent(ctx, reader, scope); errors.Is(err, stageadmission.ErrPrerequisiteRevisionChanged) {
		view.Outdate(err.Error(), stageadmission.OutdatedPlanRemedy(scope))
		return nil
	} else if err != nil {
		return err
	}
	view.CompareCommit(stageadmission.PlanningBase(ctx, reader, repo, ancestry))
	return nil
}

func revisionList(plans []tidev1.StagePlanBinding) string {
	names := make([]string, len(plans))
	for n, plan := range plans {
		names[n] = strconv.FormatInt(plan.Revision, 10)
	}
	return strings.Join(names, ", ")
}

func findPlannedStage(ctx context.Context, reader client.Reader, project *tidev1.Project, name string) (*tidev1.Stage, int, error) {
	owner := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	if name != "" {
		var scope tidev1.Stage
		if err := reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: name}, &scope); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, http.StatusNotFound, fmt.Errorf("stage %s not found in namespace %s", name, project.Namespace)
			}
			return nil, http.StatusServiceUnavailable, fmt.Errorf("the Stage could not be read")
		}
		if scope.Spec.ProjectRef != owner {
			return nil, http.StatusConflict, fmt.Errorf("stage %s belongs to another Project", name)
		}
		if scope.Spec.Plan == nil {
			return nil, http.StatusNotFound, fmt.Errorf("stage %s has no plan yet", name)
		}
		return &scope, 0, nil
	}
	var list tidev1.StageList
	if err := reader.List(ctx, &list, client.InNamespace(project.Namespace)); err != nil {
		return nil, http.StatusServiceUnavailable, fmt.Errorf("the Stages could not be listed")
	}
	var planned, waiting []*tidev1.Stage
	for n := range list.Items {
		scope := &list.Items[n]
		if scope.Spec.ProjectRef != owner || scope.Spec.Plan == nil || !scope.DeletionTimestamp.IsZero() {
			continue
		}
		planned = append(planned, scope)
		if ready := currentScopeCondition(scope.Status.Conditions, scope.Generation, "Ready"); ready != nil && (ready.Reason == stageadmission.ApprovalRequiredReason || ready.Reason == stageadmission.PlanOutdatedReason) {
			waiting = append(waiting, scope)
		}
	}
	switch {
	case len(waiting) == 1:
		return waiting[0], 0, nil
	case len(planned) == 1:
		return planned[0], 0, nil
	case len(planned) == 0:
		return nil, http.StatusNotFound, fmt.Errorf("project %s has no plan yet", project.Name)
	}
	names := make([]string, 0, maxNamedStages)
	for _, scope := range planned[:min(len(planned), maxNamedStages)] {
		names = append(names, scope.Name)
	}
	slices.Sort(names)
	return nil, http.StatusConflict, fmt.Errorf("project %s has %d planned Stages; name one: %s", project.Name, len(planned), strings.Join(names, ", "))
}
