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

package v1alpha3

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages,verbs=get;list;watch

// SetupStageWebhookWithManager uses authoritative reads. New Stage creation
// remains disabled by default; explicit development is confined to one namespace.
func SetupStageWebhookWithManager(mgr ctrl.Manager, stageAdmissionNamespace string) error {
	return SetupStageWebhookWithWorkspace(mgr, stageAdmissionNamespace, "/workspaces")
}

func SetupStageWebhookWithWorkspace(mgr ctrl.Manager, stageAdmissionNamespace, workspace string) error {
	return ctrl.NewWebhookManagedBy(mgr, &tideprojectv1alpha3.Stage{}).
		WithValidator(&StageCustomValidator{Reader: mgr.GetAPIReader(), WorkspaceRoot: workspace, StageAdmissionEnabled: stageAdmissionNamespace != "", StageAdmissionNamespace: stageAdmissionNamespace}).
		WithDefaulter(&StageCustomDefaulter{}).Complete()
}

// +kubebuilder:webhook:path=/mutate-tideproject-k8s-v1alpha3-stage,mutating=true,failurePolicy=fail,sideEffects=None,groups=tideproject.k8s,resources=stages,verbs=create;update,versions=v1alpha3,name=mstage-v1alpha3.kb.io,admissionReviewVersions=v1

// StageCustomDefaulter deliberately leaves authored policy leaves absent.
// Effective defaults are resolved with ancestry and never persisted as overrides.
type StageCustomDefaulter struct{}

func (*StageCustomDefaulter) Default(_ context.Context, _ *tideprojectv1alpha3.Stage) error {
	return nil
}

// +kubebuilder:webhook:path=/validate-tideproject-k8s-v1alpha3-stage,mutating=false,failurePolicy=fail,sideEffects=None,groups=tideproject.k8s,resources=stages;stages/status,verbs=create;update,versions=v1alpha3,name=vstage-v1alpha3.kb.io,admissionReviewVersions=v1

// StageCustomValidator validates identity and preserves recovery writes while
// new admission is disabled. Full proposal/manifest admission is still required
// before enabling StageAdmissionEnabled in the production manager.
type StageCustomValidator struct {
	WorkspaceRoot         string
	Reader                client.Reader
	StageAdmissionEnabled bool
	// Namespace confines enabled development admission; status recovery remains writable.
	StageAdmissionNamespace string
}

func (v *StageCustomValidator) ValidateCreate(ctx context.Context, obj *tideprojectv1alpha3.Stage) (admission.Warnings, error) {
	if obj == nil {
		return nil, fmt.Errorf("stage is required")
	}
	if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, obj.Namespace) {
		return nil, fmt.Errorf("stage admission is disabled")
	}
	if obj.Spec.Rescope != nil {
		return nil, fmt.Errorf("stage rescope requires an admitted revision")
	}
	if obj.Spec.Cull != nil {
		return nil, fmt.Errorf("stage cull requires a previously admitted revision")
	}
	if obj.Spec.PlanChanges != nil {
		return nil, fmt.Errorf("plan changes require a plan that waits for approval")
	}
	// Kubernetes assigns the UID before CREATE admission, but the child is
	// not stored yet. Validate proposed containment and authoritative parents;
	// existing-child incarnation checks remain on the update/runtime paths.
	proposed := obj.DeepCopy()
	proposed.UID = ""
	return nil, rereadRacedInventory(ctx, func() error {
		ancestry, err := stage.ReadAncestry(ctx, v.Reader, proposed)
		if err != nil {
			return err
		}
		if sealedStageParent(ancestry, obj) {
			return fmt.Errorf("cannot add a child to a sealed Stage batch")
		}
		if len(obj.Spec.PlanningPrerequisites)+len(obj.Spec.ExecutionDependencies) == 0 {
			return nil
		}
		return validateDependencyWrite(ctx, v.Reader, ancestry.Project, obj)
	})
}

func (v *StageCustomValidator) ValidateUpdate(ctx context.Context, oldObj, newObj *tideprojectv1alpha3.Stage) (admission.Warnings, error) {
	if oldObj == nil || newObj == nil {
		return nil, fmt.Errorf("old and new Stage are required")
	}
	if !sameStageMembership(oldObj, newObj) {
		return nil, fmt.Errorf("stage identity and parent membership are immutable")
	}
	if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, newObj.Namespace) && !reflect.DeepEqual(oldObj.Status.AdmittedRevision, newObj.Status.AdmittedRevision) {
		return nil, fmt.Errorf("stage admission is disabled; a new revision seal cannot be published")
	}
	// Status, metadata and display-only edits must remain possible for recovery
	// and inspection even if a parent was deleted or admission is disabled.
	oldSpec, newSpec := oldObj.Spec.DeepCopy(), newObj.Spec.DeepCopy()
	oldSpec.Title = ""
	newSpec.Title = ""
	if reflect.DeepEqual(oldSpec, newSpec) {
		return nil, nil
	}
	if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, newObj.Namespace) {
		return nil, fmt.Errorf("stage admission is disabled")
	}
	// validateSpecUpdate consumes the specs it compares; each read gets copies.
	return nil, v.conflictIfMoved(ctx, oldObj, rereadRacedInventory(ctx, func() error {
		return v.validateSpecUpdate(ctx, oldObj, newObj, oldSpec.DeepCopy(), newSpec.DeepCopy())
	}))
}

// inventoryReadAttempts bounds the fresh reads one admission review makes
// while a running Project's controller keeps writing its status.
const inventoryReadAttempts = 4

var inventoryReadBackoff = 50 * time.Millisecond

// rereadRacedInventory runs check again, within the request's context, while
// it fails only on an observation race (stage.ErrObservationChanged): a
// Project inventory or ancestry read saw an object move to a new version. A
// running Project's controller writes status continuously, so that refusal
// says nothing about the write under review;
// check rereads the Project and ancestry from scratch. Every other refusal,
// including a changed identity, UID, generation or admitted revision, stands.
func rereadRacedInventory(ctx context.Context, check func() error) error {
	var err error
	for attempt := range inventoryReadAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return errors.Join(err, ctx.Err())
			case <-time.After(time.Duration(attempt) * inventoryReadBackoff):
			}
		}
		if err = check(); !errors.Is(err, stage.ErrObservationChanged) {
			return err
		}
	}
	return err
}

// conflictIfMoved answers a refusal reached against an old object the API
// server has since replaced as a conflict. A running Stage's controller writes
// its status every few seconds, and the reads here fence the old object's
// resourceVersion; storage would refuse this write on that resourceVersion
// anyway. The conflict lets the writer reread and retry instead of seeing a
// denial a status write caused. It never admits anything.
func (v *StageCustomValidator) conflictIfMoved(ctx context.Context, old *tideprojectv1alpha3.Stage, refusal error) error {
	if refusal == nil || v.Reader == nil {
		return refusal
	}
	var current tideprojectv1alpha3.Stage
	if err := v.Reader.Get(ctx, client.ObjectKeyFromObject(old), &current); err != nil ||
		current.UID != old.UID || current.ResourceVersion == old.ResourceVersion {
		return refusal
	}
	return apierrors.NewConflict(tideprojectv1alpha3.GroupVersion.WithResource("stages").GroupResource(), old.Name, refusal)
}

func (v *StageCustomValidator) validateSpecUpdate(ctx context.Context, oldObj, newObj *tideprojectv1alpha3.Stage, oldSpec, newSpec *tideprojectv1alpha3.StageSpec) error {
	if !reflect.DeepEqual(oldSpec.Rescope, newSpec.Rescope) || stage.RescopeInProgress(oldObj) {
		repo, err := stage.OpenStageRepository(v.WorkspaceRoot, oldObj.Spec.ProjectRef.UID)
		if err != nil {
			return err
		}
		return stage.ValidateRescopeUpdate(ctx, v.Reader, repo, oldObj, newObj)
	}
	if oldSpec.Cull != nil || newSpec.Cull != nil {
		return v.validateStageCull(ctx, oldObj, oldSpec, newSpec)
	}
	if !apiequality.Semantic.DeepEqual(oldSpec.PlanChanges, newSpec.PlanChanges) {
		return v.validatePlanChanges(ctx, oldObj, oldSpec, newSpec)
	}
	ancestry, err := stage.ReadAncestry(ctx, v.Reader, newObj)
	if err != nil {
		return err
	}
	if sealedStageParent(ancestry, newObj) {
		// Its pins can follow work that a rescope replaced, until it plans.
		if !apiequality.Semantic.DeepEqual(oldSpec.PlanningPrerequisites, newSpec.PlanningPrerequisites) ||
			!apiequality.Semantic.DeepEqual(oldSpec.ExecutionDependencies, newSpec.ExecutionDependencies) {
			if err := stage.ValidateMovedPins(ctx, v.Reader, ancestry.Project, oldObj, newObj); err != nil {
				return err
			}
			newSpec.PlanningPrerequisites, newSpec.ExecutionDependencies = oldSpec.PlanningPrerequisites, oldSpec.ExecutionDependencies
			if !reflect.DeepEqual(oldSpec, newSpec) {
				return fmt.Errorf("moving a Stage's prerequisites cannot also change its proposal")
			}
			return nil
		}
		// A child can publish its own first plan after its parent seals.
		// A supplied plan is already part of the sealed proposal.
		if oldSpec.Plan == nil && newSpec.Plan != nil {
			policy := stage.ResolvePolicy(ancestry.PolicyLayers()...)
			if err := v.validateFirstStagePlan(ctx, oldObj, newSpec.Plan, policy); err != nil {
				return err
			}
			newSpec.Plan = nil
		} else if oldSpec.Plan != nil && newSpec.Plan != nil && !reflect.DeepEqual(oldSpec.Plan, newSpec.Plan) {
			repo, err := stage.OpenStageRepository(v.WorkspaceRoot, oldObj.Spec.ProjectRef.UID)
			if err != nil {
				return err
			}
			if stage.PlanChangesPending(oldObj) {
				err = stage.ValidatePlanChangesPublication(ctx, repo, oldObj, newSpec.Plan, stage.ResolvePolicy(ancestry.PolicyLayers()...))
			} else {
				err = stage.ValidateRepairPlanUpdate(ctx, repo, oldObj, newSpec.Plan)
			}
			if err != nil {
				return err
			}
			newSpec.Plan = oldSpec.Plan
		}
		if !reflect.DeepEqual(oldSpec, newSpec) {
			return fmt.Errorf("sealed Stage proposal is immutable")
		}
		return nil
	}
	if reflect.DeepEqual(oldSpec.PlanningPrerequisites, newSpec.PlanningPrerequisites) &&
		reflect.DeepEqual(oldSpec.ExecutionDependencies, newSpec.ExecutionDependencies) {
		return nil
	}
	return validateDependencyWrite(ctx, v.Reader, ancestry.Project, newObj)
}

func sameStageMembership(before, after *tideprojectv1alpha3.Stage) bool {
	return before.UID == after.UID && client.ObjectKeyFromObject(before) == client.ObjectKeyFromObject(after) &&
		before.Spec.ProjectRef == after.Spec.ProjectRef && before.Spec.ParentRef == after.Spec.ParentRef &&
		before.Spec.ParentAdmission == after.Spec.ParentAdmission
}

func sealedStageParent(ancestry *stage.Ancestry, obj *tideprojectv1alpha3.Stage) bool {
	record := ancestry.Project.Status.StageRootAdmission
	if n := len(ancestry.Stages); n > 1 {
		record = ancestry.Stages[n-2].Status.AdmittedRevision
	}
	return sealedMembership(record, obj.Spec.ParentAdmission.Revision)
}

func sealedMembership(record *tideprojectv1alpha3.StageAdmissionRecord, revision int64) bool {
	return record != nil && record.Seal != "" && record.Key.Revision >= revision
}

// Validate the candidate in the same expanded graph as materialization. The
// API check catches invalid direct writes. Only the serialized batch check
// can guard concurrent writers and grant admission.
func validateDependencyWrite(ctx context.Context, reader client.Reader, project *tideprojectv1alpha3.Project, obj client.Object) error {
	inventory, err := stage.ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return err
	}
	switch proposed := obj.(type) {
	case *tideprojectv1alpha3.Stage:
		inventory.Stages, err = overlayDependencyWrite(inventory.Stages, proposed)
	case *tideprojectv1alpha3.Task:
		inventory.Tasks, err = overlayDependencyWrite(inventory.Tasks, proposed)
	default:
		return fmt.Errorf("unsupported dependency owner")
	}
	if err != nil {
		return err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return err
	}
	if _, ok := graph.ResourceVersions[string(obj.GetUID())]; !ok {
		return fmt.Errorf("dependency owner is outside the current Project revision")
	}
	return graph.CheckCurrentPins(string(obj.GetUID()))
}

func overlayDependencyWrite[T any, P interface {
	*T
	client.Object
}](items []T, obj P) ([]T, error) {
	for i := range items {
		current := P(&items[i])
		if current.GetName() != obj.GetName() {
			continue
		}
		if current.GetUID() != obj.GetUID() || current.GetResourceVersion() != obj.GetResourceVersion() {
			return nil, fmt.Errorf("dependency owner changed during validation")
		}
		items[i] = *obj
		return items, nil
	}
	if obj.GetResourceVersion() != "" || obj.GetUID() == "" {
		return nil, fmt.Errorf("dependency owner is missing")
	}
	// CREATE has an assigned UID but no stored resourceVersion. This value
	// lives only in the private graph projection, never in the admission object.
	candidate := *obj
	P(&candidate).SetResourceVersion("proposed")
	return append(items, candidate), nil
}

func (*StageCustomValidator) ValidateDelete(_ context.Context, _ *tideprojectv1alpha3.Stage) (admission.Warnings, error) {
	return nil, nil
}

func (v *StageCustomValidator) validateStageCull(ctx context.Context, old *tideprojectv1alpha3.Stage, before, after *tideprojectv1alpha3.StageSpec) error {
	if before.Cull != nil {
		return fmt.Errorf("a culled Stage revision is immutable")
	}
	request := after.Cull
	after.Cull = nil
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("stage cull cannot change the selected proposal")
	}
	_, err := stage.CullTargets(ctx, v.Reader, old, request)
	return err
}

// A request stands alone: it never changes the proposal it asks to revise, and
// a recorded one is neither withdrawn nor rewritten while its planner works.
func (v *StageCustomValidator) validatePlanChanges(ctx context.Context, old *tideprojectv1alpha3.Stage, before, after *tideprojectv1alpha3.StageSpec) error {
	request := after.PlanChanges
	before.PlanChanges, after.PlanChanges = nil, nil
	if request == nil {
		return fmt.Errorf("requested plan changes cannot be withdrawn")
	}
	if !apiequality.Semantic.DeepEqual(before, after) {
		return fmt.Errorf("a request for plan changes cannot change the proposal")
	}
	if err := stage.ValidatePlanChangesRequest(ctx, v.Reader, old, request); err != nil {
		return err
	}
	repo, err := stage.OpenStageRepository(v.WorkspaceRoot, old.Spec.ProjectRef.UID)
	if err != nil {
		return fmt.Errorf("read the retained plan: %w", err)
	}
	return stage.CheckPlanChangesFit(ctx, repo, old, request)
}

func (v *StageCustomValidator) validateFirstStagePlan(ctx context.Context, oldObj *tideprojectv1alpha3.Stage, plan *tideprojectv1alpha3.StagePlanBinding, policy stage.ResolvedPolicy) error {
	if !policy.UsesPlanningRound() {
		return stage.ValidatePlannerPlan(oldObj, plan)
	}
	repo, err := stage.OpenStageRepository(v.WorkspaceRoot, oldObj.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	return stage.ValidatePlanningRoundPlan(ctx, repo, oldObj, plan, policy)
}
