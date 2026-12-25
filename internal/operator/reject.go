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

package operator

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
)

// RejectProject fetches the Project, refuses one of the removed fixed
// hierarchy, writes the reject annotation with the supplied reason, and
// Patches via MergeFrom.
//
// Empty reason defaults to "rejected by operator" so a bare `tide reject foo`
// still carries a meaningful value (D-G4: empty value is treated as
// no-rejection by gates.CheckRejected, so the default must be non-empty).
func RejectProject(ctx context.Context, c client.Client, ns, projectName, reason string) error {
	if reason == "" {
		reason = "rejected by operator"
	}

	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: project %q not found in namespace %q", projectName, ns)
		}
		return fmt.Errorf("get project: %w", err)
	}
	if err := RequireStageProject(&proj); err != nil {
		return err
	}

	patch := client.MergeFrom(proj.DeepCopy())
	anno := proj.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[gates.AnnotationReject] = reason
	proj.SetAnnotations(anno)

	if err := c.Patch(ctx, &proj, patch); err != nil {
		return fmt.Errorf("patch project: %w", err)
	}
	return nil
}
