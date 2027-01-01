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
	"encoding/hex"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func (r *TaskReconciler) resolveStageTaskCheckRuntime(project *tidev1.Project, task *tidev1.Task) (dispatch.ProviderSpec, string, dispatch.Caps, error) {
	empty := dispatch.ProviderSpec{}
	if project == nil || task == nil {
		return empty, "", dispatch.Caps{}, fmt.Errorf("task check runtime requires observed Project and Task")
	}
	if _, err := r.Deps.HelmProviderDefaults.WorkerEnvironments.verifier(project, task, ""); err != nil {
		return empty, "", dispatch.Caps{}, err
	}
	return resolveStageVerifierRuntime(project, task.Namespace, "task", r.Deps.VerifierImage, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
}

// Both native verifier roles share configured provider, pinned image and bounded
// caps. Level selects an explicit Stage/Task runtime slot, never Stage depth.
func resolveStageVerifierRuntime(project *tidev1.Project, namespace, level, image string, verifyDefaults VerifyDefaults, helmDefaults ProviderDefaults) (dispatch.ProviderSpec, string, dispatch.Caps, error) {
	empty := dispatch.ProviderSpec{}
	image, err := helmDefaults.WorkerEnvironments.verifier(project, nil, image)
	if err != nil {
		return empty, "", dispatch.Caps{}, err
	}
	if ok, message := checkVerifierVendorOverrideRequiresModel(project, level, verifyDefaults, helmDefaults); !ok {
		return empty, "", dispatch.Caps{}, fmt.Errorf("%s check runtime: %s", level, message)
	}
	if panel := verifyDefaults.Levels[level].Panel; panel != nil && panel.K > 1 {
		return empty, "", dispatch.Caps{}, fmt.Errorf("%s verifier panels remain unqualified", level)
	}
	provider := resolveVerifierProvider(project, level, resolveVerifierVendor(project, level, verifyDefaults, helmDefaults), resolveVerifierModel(project, level, verifyDefaults, helmDefaults), helmDefaults)
	if err := stageadmission.ValidateProvider(namespace, provider); err != nil {
		return empty, "", dispatch.Caps{}, err
	}

	name, digest, found := strings.Cut(image, "@sha256:")
	_, digestErr := hex.DecodeString(digest)
	if !found || name == "" || len(name) > 512 || strings.ContainsAny(name, " \t\r\n") || len(digest) != 64 || strings.ToLower(digest) != digest || digestErr != nil {
		return empty, "", dispatch.Caps{}, fmt.Errorf("%s check runtime requires a digest-pinned image", level)
	}
	// The independent verifier uses its own bounded defaults. Authored Task caps
	// describe the executor and cannot implicitly enlarge this check's limits.
	defaults := podjob.DefaultCaps(nil, podjob.JobKindVerifier)
	caps, err := resolveStageTaskCaps(defaults, defaultVerifierIterations)
	return provider, image, caps, err
}
