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
	"strings"

	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

var projectlog = logf.Log.WithName("project-webhook-v1alpha3") //nolint:logcheck // controller-runtime logf idiom

// SetupProjectWebhookWithManager registers the v1alpha3.Project validating webhook.
// Phase 04.1 P4.2: rejects PathPrefix values matching admin/billing surfaces
// regardless of operator configuration (defense in depth alongside the
// runtime credproxy enforcer).
func SetupProjectWebhookWithManager(mgr ctrl.Manager, stageAdmissionNamespace string) error {
	return ctrl.NewWebhookManagedBy(mgr, &tideprojectv1alpha3.Project{}).
		WithValidator(&ProjectCustomValidator{StageAdmissionEnabled: stageAdmissionNamespace != "", StageAdmissionNamespace: stageAdmissionNamespace}).
		Complete()
}

// +kubebuilder:webhook:path=/validate-tideproject-k8s-v1alpha3-project,mutating=false,failurePolicy=fail,sideEffects=None,groups=tideproject.k8s,resources=projects;projects/status,verbs=create;update,versions=v1alpha3,name=vproject-v1alpha3.kb.io,admissionReviewVersions=v1

// ProjectCustomValidator validates v1alpha3.Project objects.
//
// Phase 04.1 P4.2: enforces the credproxy-allowlist denylist — PathPrefix
// matching admin/billing surfaces is rejected at admission regardless of
// operator configuration. The hardcoded denylist is the primary gate; the
// runtime credproxy enforcer is the secondary fail-safe.
type ProjectCustomValidator struct {
	// StageAdmissionEnabled controls Stage-mode creation and new root seals. Existing work
	// must remain writable for settlement and recovery while admission is disabled.
	// Manager defaults remain false; isolated development requires explicit opt-in.
	StageAdmissionEnabled bool
	// Namespace confines enabled development admission; status recovery remains writable.
	StageAdmissionNamespace string
}

// errLegacyTopology refuses a Project without Stage topology. Absence no longer
// selects the removed Milestone/Phase/Plan/Wave hierarchy; it is never
// converted to Stage mode either, because the mode is immutable.
var errLegacyTopology = errors.New(`spec.topologyMode must be "stages": the Milestone/Phase/Plan/Wave hierarchy was removed`)

// ValidateCreate is invoked on every Project POST.
func (v *ProjectCustomValidator) ValidateCreate(_ context.Context, obj *tideprojectv1alpha3.Project) (admission.Warnings, error) {
	projectlog.V(1).Info("ValidateCreate (P4.2 denylist enforcement)", "name", obj.GetName())
	if obj.Spec.TopologyMode != tideprojectv1alpha3.TopologyModeStages {
		return nil, errLegacyTopology
	}
	if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, obj.Namespace) {
		return nil, fmt.Errorf("stage admission is disabled")
	}
	return v.validate(obj)
}

// ValidateUpdate is invoked on every Project PUT/PATCH.
func (v *ProjectCustomValidator) ValidateUpdate(_ context.Context, oldObj *tideprojectv1alpha3.Project, newObj *tideprojectv1alpha3.Project) (admission.Warnings, error) {
	projectlog.V(1).Info("ValidateUpdate (P4.2 denylist enforcement)", "name", newObj.GetName())
	if oldObj.Spec.TopologyMode.Effective() != newObj.Spec.TopologyMode.Effective() {
		return nil, fmt.Errorf("project topology mode is immutable")
	}
	if newObj.Spec.TopologyMode == tideprojectv1alpha3.TopologyModeStages {
		if oldObj.Status.StageRootAdmission != nil && !reflect.DeepEqual(oldObj.Spec.StageRootManifest, newObj.Spec.StageRootManifest) {
			return nil, fmt.Errorf("admitted Stage root manifest is immutable")
		}
		if !allowsStageAdmission(v.StageAdmissionEnabled, v.StageAdmissionNamespace, newObj.Namespace) &&
			!reflect.DeepEqual(oldObj.Status.StageRootAdmission, newObj.Status.StageRootAdmission) {
			return nil, fmt.Errorf("stage admission is disabled; a new Project root seal cannot be published")
		}
	}
	return v.validate(newObj)
}

// ValidateDelete is a no-op — denylist enforcement is create/update-only.
func (v *ProjectCustomValidator) ValidateDelete(_ context.Context, _ *tideprojectv1alpha3.Project) (admission.Warnings, error) {
	return nil, nil
}

// validate enforces the credproxy-allowlist denylist (Phase 04.1 P4.2):
// PathPrefix matching admin/billing surfaces is rejected even if the operator
// tries to add them. The hardcoded denylist is intentionally narrow — only
// admin and billing paths.
func (v *ProjectCustomValidator) validate(project *tideprojectv1alpha3.Project) (admission.Warnings, error) {
	denied := []string{"/v1/admin", "/v1/billing"}

	for i, prov := range project.Spec.Providers {
		for j, route := range prov.AllowedRoutes {
			for _, badPrefix := range denied {
				if route.PathPrefix == badPrefix || strings.HasPrefix(route.PathPrefix, badPrefix+"/") {
					return nil, fmt.Errorf(
						"spec.providers[%d].allowedRoutes[%d]: PathPrefix %q is on the denylist (Phase 04.1 P4.2 defense-in-depth)",
						i, j, route.PathPrefix,
					)
				}
			}
		}
	}
	return nil, nil
}

// Enabled development admission requires an exact nonempty namespace.
// Manager defaults and an empty scope both remain fail-closed.
func allowsStageAdmission(enabled bool, namespace, objectNamespace string) bool {
	return enabled && namespace != "" && namespace == objectNamespace
}
