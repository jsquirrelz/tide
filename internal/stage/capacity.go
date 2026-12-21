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

import "fmt"

// Reasons a batch parks on an exhausted Project-wide bound. A current member
// leaving (culled, superseded or deleted) or a raised Project limit clears it.
const (
	ProjectCapacityExceeded       = "ProjectCapacityExceeded"
	ProjectGraphEdgeLimitExceeded = "ProjectGraphEdgeLimitExceeded"
)

// Current revision members, including unsealed children, occupy admission
// capacity. Historical superseded membership is excluded by CurrentGraph.
// Planner completion, failure holds and deletion requests do not retire a
// scope. Terminal capacity reclamation requires the future Stage disposition
// protocol; a status condition alone must not release a slot prematurely.
func (i *ProjectInventory) validateActiveCapacity(graph *CurrentProjectGraph) error {
	limits, err := ResolveLimits(i.Project.Spec.StageLimits)
	if err != nil {
		return err
	}
	stages, tasks := 0, 0
	for _, member := range graph.Scopes {
		switch member.Scope.Kind {
		case kindStage:
			stages++
		case kindTask:
			tasks++
		default:
			return fmt.Errorf("unsupported capacity member kind")
		}
	}
	if stages > limits.MaxActiveStages || tasks > limits.MaxActiveTasks {
		return Park(ProjectCapacityExceeded, fmt.Errorf("project active capacity exceeded: Stages %d/%d, Tasks %d/%d", stages, limits.MaxActiveStages, tasks, limits.MaxActiveTasks))
	}
	return nil
}
