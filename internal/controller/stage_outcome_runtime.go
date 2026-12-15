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
