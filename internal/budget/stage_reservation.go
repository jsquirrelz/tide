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

// StageAccountingFinalizer protects an execution receipt until Project settlement.
// Stage dispatch admission must install this before publishing a reservation.
const StageAccountingFinalizer = "tideproject.k8s/stage-accounting"

// stageReservations reads durable financial obligations, including terminal and
// deleting Stages. Current graph membership is deliberately irrelevant: old work
// still owes settlement. A bounded failed scan never publishes a partial result.
func stageReservations(ctx context.Context, reader client.Reader) ([]Obligation, error) {
	var result []Obligation
	projects := make(map[client.ObjectKey]*tidev1.Project)
	seen := make(map[string]bool)
	tokens := make(map[string]bool)
	token, version := "", ""
	count := 0
	for range 4096 {
		var scopes tidev1.StageList
		if err := reader.List(ctx, &scopes, client.Limit(128), client.Continue(token)); err != nil {
			return nil, err
		}
		count += len(scopes.Items)
		if count > 4096 {
			return nil, fmt.Errorf("stage reservation scan exceeds 4096 records")
		}
		if token != "" && (version == "" || scopes.ResourceVersion != version) {
			return nil, fmt.Errorf("stage reservation list snapshot changed")
		}
		version = scopes.ResourceVersion
		for i := range scopes.Items {
			for _, lane := range []string{"", "verifier"} {
				obligation, err := stageLaneReservation(ctx, reader, &scopes.Items[i], projects, lane)
				if err != nil {
					return nil, err
				}
				if obligation == nil {
					continue
				}
				if seen[obligation.Key] {
					return nil, fmt.Errorf("duplicate Stage reservation identity")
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
			return nil, fmt.Errorf("stage reservation pagination repeated")
		}
		tokens[token] = true
	}
	return nil, fmt.Errorf("stage reservation scan exceeds 4096 pages")
}

func stageLaneReservation(ctx context.Context, reader client.Reader, scope *tidev1.Stage, projects map[client.ObjectKey]*tidev1.Project, lane string) (*Obligation, error) {
	execution := stageLaneExecution(scope, lane)
	if execution == nil {
		return nil, nil
	}
	if err := validateStageOutcomeAccounting(scope, lane); err != nil {
		return nil, err
	}
	if execution.Reservation == nil {
		return nil, nil
	}
	terminal := execution.State == stageCompletedState || execution.State == stageFailedState || execution.State == stageUnknownState
	if execution.Settled {
		if !terminal {
			return nil, fmt.Errorf("active Stage reservation claims settlement")
		}
		return nil, nil
	}
	receipt := execution.Reservation
	if scope.Namespace == "" || scope.UID == "" || execution.OwnerUID != string(scope.UID) || execution.ID == "" || receipt.Cents < 1 || receipt.ReservedAt.IsZero() || receipt.ReservedAt.Before(&execution.RequestedAt) || (!terminal && execution.State != stageRequestedState && execution.State != "Running") {
		return nil, fmt.Errorf("invalid Stage reservation identity or receipt")
	}
	if !slices.Contains(scope.Finalizers, StageAccountingFinalizer) {
		return nil, fmt.Errorf("stage reservation lacks deletion protection")
	}
	ref := scope.Spec.ProjectRef
	if ref.Kind != "Project" || ref.Name == "" || ref.UID == "" {
		return nil, fmt.Errorf("stage reservation lacks Project identity")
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
		return nil, fmt.Errorf("stage reservation Project identity changed")
	}
	return &Obligation{Namespace: scope.Namespace, ProjectUID: ref.UID, SourceUID: string(scope.UID), Key: execution.ID, DispatchID: execution.ID, Cents: receipt.Cents}, nil
}
