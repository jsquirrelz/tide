package controller

import (
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func (r *StageReconciler) resolveStageOutcomeRuntime(project *tidev1.Project, scope *tidev1.Stage) (dispatch.ProviderSpec, string, dispatch.Caps, error) {
	if project == nil || scope == nil {
		return dispatch.ProviderSpec{}, "", dispatch.Caps{}, fmt.Errorf("stage outcome runtime requires observed Project and Stage")
	}
	return resolveStageVerifierRuntime(project, scope.Namespace, "stage", r.Deps.VerifierImage, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
}
