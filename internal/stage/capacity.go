package stage

import "fmt"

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
		return fmt.Errorf("project active capacity exceeded: Stages %d/%d, Tasks %d/%d", stages, limits.MaxActiveStages, tasks, limits.MaxActiveTasks)
	}
	return nil
}
