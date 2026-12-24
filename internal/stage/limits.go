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
	"fmt"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// EffectiveLimits are Project-tightened qualified ceilings. Resolving values
// does not count active work or validate manifest bytes; those admission checks
// must consume their corresponding limits at the boundary they protect.
type EffectiveLimits struct {
	MaxDepth, MaxChildren, MaxActiveStages, MaxActiveTasks int
	MaxDependencies, MaxExpandedEdges, MaxManifestBytes    int
}

// ResolveLimits rejects invalid overrides rather than clamping or silently
// replacing them. An absent leaf retains the qualified product ceiling.
func ResolveLimits(overrides *tidev1alpha3.StageLimits) (EffectiveLimits, error) {
	out := EffectiveLimits{MaxDepth: 4, MaxChildren: 16, MaxActiveStages: 64, MaxActiveTasks: 256, MaxDependencies: 32, MaxExpandedEdges: 4096, MaxManifestBytes: 262144}
	if overrides == nil {
		return out, nil
	}
	fields := []struct {
		name   string
		value  *int32
		target *int
	}{
		{"maxDepth", overrides.MaxDepth, &out.MaxDepth},
		{"maxChildren", overrides.MaxChildren, &out.MaxChildren},
		{"maxActiveStages", overrides.MaxActiveStages, &out.MaxActiveStages},
		{"maxActiveTasks", overrides.MaxActiveTasks, &out.MaxActiveTasks},
		{"maxDependencies", overrides.MaxDependencies, &out.MaxDependencies},
		{"maxExpandedEdges", overrides.MaxExpandedEdges, &out.MaxExpandedEdges},
		{"maxManifestBytes", overrides.MaxManifestBytes, &out.MaxManifestBytes},
	}
	for _, field := range fields {
		if field.value == nil {
			continue
		}
		value := int(*field.value)
		if value < 1 || value > *field.target {
			return EffectiveLimits{}, fmt.Errorf("invalid Project Stage limit %s", field.name)
		}
		*field.target = value
	}
	return out, nil
}
