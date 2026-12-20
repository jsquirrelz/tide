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

package stage

import (
	"context"
	"fmt"
	"slices"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Ancestry holds read snapshots in Project, outer Stage, local Stage order.
// Admission must fence their resourceVersions before sealing; these reads are
// not a cross-object transaction and do not prove manifest membership.
type Ancestry struct {
	Project *tidev1alpha3.Project
	Stages  []*tidev1alpha3.Stage
}

// PolicyLayers supplies immutable source identities in inheritance order.
// Installation fallbacks, if any, precede these layers when resolving policy.
func (a *Ancestry) PolicyLayers() []PolicyLayer {
	layers := make([]PolicyLayer, 0, 1+len(a.Stages))
	layers = append(layers, PolicyLayer{Source: PolicySource{Kind: kindProject, Name: a.Project.Name, UID: string(a.Project.UID)}, Policy: a.Project.Spec.StageDefaults})
	for _, scope := range a.Stages {
		layers = append(layers, PolicyLayer{Source: PolicySource{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, Policy: scope.Spec.Policy})
	}
	return layers
}

// ReadAncestry validates same-namespace/project immutable parent identity and
// bounded containment using an authoritative API reader, not an informer cache.
// proposed may be an admission-create object without a UID. For existing objects,
// it rejects replacement, stale resourceVersion and changed immutable membership.
// It does not validate plan content, seals, dependencies or dispatch permission.
func ReadAncestry(ctx context.Context, apiReader client.Reader, proposed *tidev1alpha3.Stage) (*Ancestry, error) {
	if apiReader == nil || proposed == nil || proposed.Name == "" || proposed.Namespace == "" {
		return nil, fmt.Errorf("stage identity and API reader are required")
	}
	ref := proposed.Spec.ProjectRef
	if ref.Kind != kindProject || ref.Name == "" || ref.UID == "" {
		return nil, fmt.Errorf("stage requires an immutable Project reference")
	}
	if err := validateCurrentStage(ctx, apiReader, proposed); err != nil {
		return nil, err
	}
	var project tidev1alpha3.Project
	if err := apiReader.Get(ctx, client.ObjectKey{Namespace: proposed.Namespace, Name: ref.Name}, &project); err != nil {
		return nil, fmt.Errorf("read Stage Project: %w", err)
	}
	if project.Name != ref.Name || project.Namespace != proposed.Namespace || string(project.UID) != ref.UID {
		return nil, fmt.Errorf("project identity changed")
	}
	if project.Spec.TopologyMode.Effective() != tidev1alpha3.TopologyModeStages || !project.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("project is not an active Stage-mode Project")
	}
	limit := int32(4)
	if project.Spec.StageLimits != nil && project.Spec.StageLimits.MaxDepth != nil {
		limit = *project.Spec.StageLimits.MaxDepth
	}
	if limit < 1 || limit > 4 {
		return nil, fmt.Errorf("invalid Project Stage depth limit")
	}
	return readStageParents(ctx, apiReader, proposed, &project, int(limit))
}

func validateCurrentStage(ctx context.Context, reader client.Reader, proposed *tidev1alpha3.Stage) error {
	if proposed.UID == "" {
		return nil
	}
	var current tidev1alpha3.Stage
	if err := reader.Get(ctx, client.ObjectKeyFromObject(proposed), &current); err != nil {
		return fmt.Errorf("read current Stage: %w", err)
	}
	if current.UID != proposed.UID || current.Name != proposed.Name || current.Namespace != proposed.Namespace {
		return fmt.Errorf("stage identity changed")
	}
	if !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("current Stage is deleting")
	}
	if proposed.ResourceVersion != "" && current.ResourceVersion != proposed.ResourceVersion {
		return ObservationChanged("stage resourceVersion changed")
	}
	if current.Spec.ProjectRef != proposed.Spec.ProjectRef || current.Spec.ParentRef != proposed.Spec.ParentRef || current.Spec.ParentAdmission != proposed.Spec.ParentAdmission {
		return fmt.Errorf("stage immutable membership changed")
	}
	return nil
}

func readStageParents(ctx context.Context, reader client.Reader, proposed *tidev1alpha3.Stage, project *tidev1alpha3.Project, limit int) (*Ancestry, error) {
	out := &Ancestry{Project: project}
	seenNames, seenUIDs := map[string]bool{}, map[string]bool{}
	current := proposed.DeepCopy()
	for {
		if len(out.Stages) >= limit {
			return nil, fmt.Errorf("stage depth exceeds Project limit %d", limit)
		}
		if seenNames[current.Name] || current.UID != "" && seenUIDs[string(current.UID)] {
			return nil, fmt.Errorf("stage containment cycle")
		}
		if current.Namespace != project.Namespace || current.Spec.ProjectRef != proposed.Spec.ProjectRef || !current.DeletionTimestamp.IsZero() {
			return nil, fmt.Errorf("stage ancestor has foreign identity or is deleting")
		}
		seenNames[current.Name] = true
		if current.UID != "" {
			seenUIDs[string(current.UID)] = true
		}
		out.Stages = append(out.Stages, current)
		parent := current.Spec.ParentRef
		if parent.Kind == kindProject {
			if parent != proposed.Spec.ProjectRef {
				return nil, fmt.Errorf("root Stage parent differs from its Project")
			}
			slices.Reverse(out.Stages)
			return out, nil
		}
		if parent.Kind != kindStage || parent.Name == "" || parent.UID == "" {
			return nil, fmt.Errorf("invalid Stage parent reference")
		}
		var next tidev1alpha3.Stage
		if err := reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: parent.Name}, &next); err != nil {
			return nil, fmt.Errorf("read parent Stage %s: %w", parent.Name, err)
		}
		if next.Name != parent.Name || next.Namespace != project.Namespace || string(next.UID) != parent.UID {
			return nil, fmt.Errorf("parent Stage identity changed")
		}
		current = &next
	}
}
