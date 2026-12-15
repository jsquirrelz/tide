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

package budget

import (
	"context"
	"fmt"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageTaskAccountingFinalizer protects an execution receipt until Project settlement.
// Task dispatch admission must install this before publishing a reservation.
const StageTaskAccountingFinalizer = "tideproject.k8s/stage-task-accounting"

// stageTaskReservations reads durable financial obligations, including terminal and
// deleting Stage-owned Tasks. Current graph membership is deliberately irrelevant: old work
// still owes settlement. A bounded failed scan never publishes a partial result.
func stageTaskReservations(ctx context.Context, reader client.Reader, project *tidev1.Project) ([]Obligation, error) {
	var result []Obligation
	projects := make(map[client.ObjectKey]*tidev1.Project)
	seen := make(map[string]bool)
	tokens := make(map[string]bool)
	token, version := "", ""
	count := 0
	options := []client.ListOption{client.Limit(128)}
	if project != nil {
		options = append(options, client.InNamespace(project.Namespace))
		projects[client.ObjectKeyFromObject(project)] = project
	}
	for range 4096 {
		var scopes tidev1.TaskList
		if err := reader.List(ctx, &scopes, append(options[:len(options):len(options)], client.Continue(token))...); err != nil {
			return nil, err
		}
		count += len(scopes.Items)
		if count > 4096 {
			return nil, fmt.Errorf("stage Task reservation scan exceeds 4096 records")
		}
		if token != "" && (version == "" || scopes.ResourceVersion != version) {
			return nil, fmt.Errorf("stage Task reservation list snapshot changed")
		}
		version = scopes.ResourceVersion
		for i := range scopes.Items {
			task := &scopes.Items[i]
			if project != nil && (task.Spec.ProjectRef == nil || task.Spec.ProjectRef.UID != string(project.UID)) {
				continue
			}
			for _, lane := range []string{"executor", "verifier"} {
				obligation, err := stageTaskLaneReservation(ctx, reader, task, projects, lane)
				if err != nil {
					return nil, err
				}
				if obligation == nil {
					continue
				}
				if seen[obligation.Key] {
					return nil, fmt.Errorf("duplicate Stage Task reservation identity")
				}
				seen[obligation.Key] = true
				result = append(result, *obligation)
			}
		}
		token = scopes.Continue
		if token == "" {
			return result, nil
		}
		if tokens[token] {
			return nil, fmt.Errorf("stage Task reservation pagination repeated")
		}
		tokens[token] = true
	}
	return nil, fmt.Errorf("stage Task reservation scan exceeds 4096 pages")
}

func stageTaskLaneReservation(ctx context.Context, reader client.Reader, scope *tidev1.Task, projects map[client.ObjectKey]*tidev1.Project, lane string) (*Obligation, error) {
	execution := stageTaskLaneExecution(scope, lane)
	if execution == nil || execution.Reservation == nil {
		return nil, nil
	}
	if scope.Spec.StageRef == nil || scope.Spec.PlanRef != "" || execution.Parent != *scope.Spec.StageRef {
		return nil, fmt.Errorf("stage Task reservation membership changed")
	}
	terminal := execution.State == stageCompletedState || execution.State == stageFailedState || execution.State == stageUnknownState
	if execution.Settled {
		return nil, validateStageTaskReservationAcknowledgement(execution, lane, terminal)
	}
	if lane == "verifier" {
		if err := validateStageTaskCheckExecutor(scope); err != nil {
			return nil, err
		}
	}
	receipt := execution.Reservation
	if err := validateStageTaskLaneReservationIdentity(scope, execution, terminal); err != nil {
		return nil, err
	}
	if !slices.Contains(scope.Finalizers, StageTaskAccountingFinalizer) {
		return nil, fmt.Errorf("stage Task reservation lacks deletion protection")
	}
	ref := scope.Spec.ProjectRef
	if ref == nil || ref.Kind != "Project" || ref.Name == "" || ref.UID == "" {
		return nil, fmt.Errorf("stage Task reservation lacks Project identity")
	}
	key := client.ObjectKey{Namespace: scope.Namespace, Name: ref.Name}
	project := projects[key]
	if project == nil {
		project = &tidev1.Project{}
		if err := reader.Get(ctx, key, project); err != nil {
			return nil, err
		}
		projects[key] = project
	}
	if string(project.UID) != ref.UID || project.Spec.TopologyMode.Effective() != tidev1.TopologyModeStages {
		return nil, fmt.Errorf("stage Task reservation Project identity changed")
	}
	return &Obligation{LeafExecutor: lane == "executor" && IsLeafExecutorTask(scope), Namespace: scope.Namespace, ProjectUID: ref.UID, SourceUID: string(scope.UID), Key: execution.ID, DispatchID: execution.ID, Cents: receipt.Cents}, nil
}

func validateStageTaskLaneReservationIdentity(scope *tidev1.Task, execution *tidev1.StageTaskExecution, terminal bool) error {
	receipt := execution.Reservation
	if scope.Namespace == "" || scope.UID == "" || execution.OwnerUID != string(scope.UID) || execution.ID == "" || receipt.Cents < 1 || receipt.ReservedAt.IsZero() || receipt.ReservedAt.Before(&execution.RequestedAt) || (!terminal && execution.State != stageRequestedState && execution.State != "Running") {
		return fmt.Errorf("invalid Stage Task reservation identity or receipt")
	}
	return nil
}

func validateStageTaskReservationAcknowledgement(execution *tidev1.StageTaskExecution, lane string, terminal bool) error {
	if !terminal {
		return fmt.Errorf("active Stage Task reservation claims settlement")
	}
	if lane == "verifier" && (execution.SettledCostCents == nil || *execution.SettledCostCents < 0) {
		return fmt.Errorf("settled Stage Task check lacks exact charged cost")
	}
	return nil
}
