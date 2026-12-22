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

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// SetupTaskWebhookWithManager preserves legacy Task admission and uses direct
// API reads for Stage references. Stage creation remains disabled by default.
func SetupTaskWebhookWithManager(mgr ctrl.Manager, stageAdmissionNamespace string) error {
	return ctrl.NewWebhookManagedBy(mgr, &tideprojectv1alpha3.Task{}).
		WithValidator(&TaskCustomValidator{Reader: mgr.GetAPIReader(), StageAdmissionEnabled: stageAdmissionNamespace != "", StageAdmissionNamespace: stageAdmissionNamespace}).
		WithDefaulter(&TaskCustomDefaulter{}).Complete()
}

// +kubebuilder:webhook:path=/mutate-tideproject-k8s-v1alpha3-task,mutating=true,failurePolicy=fail,sideEffects=None,groups=tideproject.k8s,resources=tasks,verbs=create;update,versions=v1alpha3,name=mtask-v1alpha3.kb.io,admissionReviewVersions=v1

// TaskCustomDefaulter preserves authored values and existing CRD defaults.
type TaskCustomDefaulter struct{}

func (*TaskCustomDefaulter) Default(_ context.Context, _ *tideprojectv1alpha3.Task) error { return nil }

// +kubebuilder:webhook:path=/validate-tideproject-k8s-v1alpha3-task,mutating=false,failurePolicy=fail,sideEffects=None,groups=tideproject.k8s,resources=tasks,verbs=create;update,versions=v1alpha3,name=vtask-v1alpha3.kb.io,admissionReviewVersions=v1

// TaskCustomValidator validates Stage identity and proposal immutability.
// Full manifest membership and Project-wide admission remain prerequisites to
// enabling StageAdmissionEnabled in the production manager.
type TaskCustomValidator struct {
	Reader                client.Reader
	StageAdmissionEnabled bool
	// Namespace confines enabled development admission; status recovery remains writable.
	StageAdmissionNamespace string
}

// errLegacyTask refuses a Task outside a Stage: the Milestone/Phase/Plan/Wave
// hierarchy that owned such Tasks was removed.
var errLegacyTask = errors.New("spec.stageRef is required: Tasks belong to a Stage; the Milestone/Phase/Plan/Wave hierarchy was removed")

func (v *TaskCustomValidator) ValidateCreate(ctx context.Context, obj *tideprojectv1alpha3.Task) (admission.Warnings, error) {
	if obj == nil {
		return nil, fmt.Errorf("task is required")
	}
	if obj.Spec.StageRef == nil {
		return nil, errLegacyTask
	}
	if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, obj.Namespace) {
		return nil, fmt.Errorf("stage task admission is disabled")
	}
	// The CREATE UID is assigned before storage. Only creation skips the
	// existing-child lookup; authoritative Project/Stage identity and revision
	// validation still apply, and the admission object is left unchanged.
	proposed := obj.DeepCopy()
	proposed.UID = ""
	return nil, rereadRacedInventory(ctx, func() error {
		ancestry, err := stage.ReadTaskAncestry(ctx, v.Reader, proposed)
		if err != nil {
			return err
		}
		parent := ancestry.Stages[len(ancestry.Stages)-1]
		if sealedMembership(parent.Status.AdmittedRevision, obj.Spec.StageRef.Revision) {
			return fmt.Errorf("cannot add a Task to a sealed Stage batch")
		}
		if len(obj.Spec.ExecutionDependencies) == 0 {
			return nil
		}
		return validateDependencyWrite(ctx, v.Reader, ancestry.Project, obj)
	})
}

func (v *TaskCustomValidator) ValidateUpdate(ctx context.Context, oldObj, newObj *tideprojectv1alpha3.Task) (admission.Warnings, error) {
	if oldObj == nil || newObj == nil {
		return nil, fmt.Errorf("old and new Task are required")
	}
	if oldObj.UID != newObj.UID || oldObj.Namespace != newObj.Namespace || oldObj.Name != newObj.Name || oldObj.Spec.PlanRef != newObj.Spec.PlanRef || !reflect.DeepEqual(oldObj.Spec.StageRef, newObj.Spec.StageRef) || !reflect.DeepEqual(oldObj.Spec.ProjectRef, newObj.Spec.ProjectRef) {
		return nil, fmt.Errorf("task identity and parent membership are immutable")
	}
	if newObj.Spec.StageRef == nil {
		return nil, nil
	}
	oldSpec, newSpec := oldObj.Spec.DeepCopy(), newObj.Spec.DeepCopy()
	// Cancellation must remain possible during rollback; existing CRD rules
	// enforce the cull marker's terminal, immutable-once-set semantics.
	oldSpec.Culled = nil
	newSpec.Culled = nil
	if reflect.DeepEqual(oldSpec, newSpec) {
		return nil, nil
	}
	if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, newObj.Namespace) {
		return nil, fmt.Errorf("stage task admission is disabled")
	}
	return nil, rereadRacedInventory(ctx, func() error {
		ancestry, err := stage.ReadTaskAncestry(ctx, v.Reader, newObj)
		if err != nil {
			return err
		}
		parent := ancestry.Stages[len(ancestry.Stages)-1]
		if admitted := parent.Status.AdmittedRevision; admitted != nil && admitted.Key.Revision >= newObj.Spec.StageRef.Revision {
			return fmt.Errorf("admitted task proposal is immutable; rescope its parent Stage")
		}
		if !reflect.DeepEqual(oldSpec.ExecutionDependencies, newSpec.ExecutionDependencies) {
			return validateDependencyWrite(ctx, v.Reader, ancestry.Project, newObj)
		}
		return nil
	})
}

func (*TaskCustomValidator) ValidateDelete(_ context.Context, _ *tideprojectv1alpha3.Task) (admission.Warnings, error) {
	return nil, nil
}
