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
	"path/filepath"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

var errStageRootHeld = stageadmission.Wait("RootAdmissionHeld", 30*time.Second, errors.New("project root admission is held"))

// stageRootRefusedReason names a root whose pinned manifest content can never
// admit. Only a new Project generation re-opens it.
const stageRootRefusedReason = stageadmission.RootManifestRefusedReason

// reconcileStageRootIntent persists the generated default proposal only. Child
// materialization/sealing and Stage execution remain separate admission steps.
func (r *ProjectReconciler) reconcileStageRootIntent(ctx context.Context, project *tidev1.Project) (ctrl.Result, error) {
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	if project.Status.StageRootAdmission != nil {
		return result, nil
	}
	if r.SettlementReader == nil || !filepath.IsAbs(r.StageWorkspaceRoot) || strings.ContainsAny(string(project.UID), "/\\") || project.UID == "." || project.UID == ".." {
		return result, fmt.Errorf("root intent requires direct API reader and absolute Project workspace root")
	}
	store := stageadmission.AdmissionLeaseStore{Reader: r.SettlementReader, Writer: r.Client, Site: "root-intent"}
	lease, err := store.Acquire(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}
	if err != nil {
		return result, err
	}
	err = lease.Run(ctx, func(workCtx context.Context) error {
		repo, err := gogit.PlainOpen(filepath.Join(r.StageWorkspaceRoot, string(project.UID), "workspace", "repo.git"))
		if err != nil {
			return fmt.Errorf("open root proposal repository: %w", err)
		}
		writer := stageadmission.RootIntentWriter{Reader: r.SettlementReader, Status: r.Status(), Repository: repo,
			Author: func(current *tidev1.Project) (string, string) {
				return resolveAgentIdentity(current, r.Deps.HelmProviderDefaults)
			}, CheckExclusive: lease.Check, Policy: r.stageRootPolicy}
		if r.StageAdmissionEnabled {
			_, err = (stageadmission.DefaultRootAdmission{Intent: writer, Children: r.Client}).Admit(workCtx, project)
			return err
		}
		_, err = writer.Ensure(workCtx, project)
		return err
	})
	if errors.Is(err, errStageRootHeld) {
		return result, nil
	}
	err = stageadmission.RefuseManifest(stageRootRefusedReason, err)
	if o, ok := stageadmission.OutcomeOf(err); ok && o.Reason == stageRootRefusedReason {
		return result, errors.Join(err, r.publishStageRootRefusal(ctx, project, err))
	}
	return result, err
}

// A refused root is settled and fails closed: its pending intent stays
// unsealed and no child or Job exists. The refusal is published, and logged,
// once per generation instead of retrying the same pinned content as a failure.
func (r *ProjectReconciler) publishStageRootRefusal(ctx context.Context, project *tidev1.Project, refusal error) error {
	var current tidev1.Project
	if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		return err
	}
	if current.UID != project.UID || !current.DeletionTimestamp.IsZero() || current.Status.StageRootAdmission != nil {
		return nil
	}
	before := current.DeepCopy()
	if !r.setStageProjectConditions(&current, metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: stageRootRefusedReason,
		Message: "Root manifest refused: " + refusal.Error(), ObservedGeneration: current.Generation}) {
		return nil
	}
	if err := r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return err
	}
	logf.FromContext(ctx).Info("Stage root manifest refused", "reason", refusal.Error())
	return nil
}

func stageRootRefused(project *tidev1.Project) bool {
	ready := meta.FindStatusCondition(project.Status.Conditions, "StageReady")
	return ready != nil && ready.Reason == stageRootRefusedReason && ready.ObservedGeneration == project.Generation
}

func (r *ProjectReconciler) stageRootPolicy(ctx context.Context, project *tidev1.Project) (stageadmission.ResolvedPolicy, error) {
	if err := checkStagePlanningConditions(ctx, &stageadmission.Ancestry{Project: project}, "project", project.Name); err != nil {
		return stageadmission.ResolvedPolicy{}, fmt.Errorf("%w: %w", errStageRootHeld, err)
	}
	bypassed := budget.IsBypassed(project, time.Now())
	if project.Status.Phase == tidev1.PhaseBudgetExceeded && !bypassed {
		return stageadmission.ResolvedPolicy{}, errStageRootHeld
	}
	if budget.IsCapExceededWith(project, r.Deps.Reservations.CapDefaults()) && !bypassed && project.Status.Budget.CostSpentCents > project.Status.Budget.BypassBaselineCents {
		return stageadmission.ResolvedPolicy{}, errStageRootHeld
	}
	return stageadmission.ResolvePolicy(stageadmission.PolicyLayer{Source: stageadmission.PolicySource{Kind: "Project", Name: project.Name, UID: string(project.UID)}, Policy: project.Spec.StageDefaults}), nil
}
