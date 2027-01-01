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
	"encoding/json"
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Envelope derives credential-free runtime transport from the retained Task
// snapshot. It does not authorize dispatch or select the integration base.
// Job admission must separately bind the checkout to input.StartCommit and
// enforce current ancestry, capabilities, prerequisites and financial gates.
func (input *TaskInput) Envelope(execution *tidev1.StageTaskExecution) (dispatch.EnvelopeIn, error) {
	raw, err := encodeTaskInput(input)
	if err != nil {
		return dispatch.EnvelopeIn{}, err
	}
	if execution == nil || execution.Input.SHA256 != plannerInputDigest(raw) {
		return dispatch.EnvelopeIn{}, fmt.Errorf("task execution does not match immutable input")
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: input.Task.Name, Namespace: input.Namespace, UID: types.UID(input.Task.UID)}, Spec: input.Spec}
	if err := validateTaskExecution(task, execution); err != nil {
		return dispatch.EnvelopeIn{}, err
	}
	if input.Spec.Tidepool != nil || input.Spec.Rung != "" && input.Spec.Rung != "task" {
		return dispatch.EnvelopeIn{}, fmt.Errorf("task auxiliary execution transport remains unqualified")
	}
	if override := input.Spec.DispatchOverride; override != nil {
		if *override == (tidev1.DispatchOverride{}) || override.Image != "" && override.Image != input.Image || override.Vendor != "" && override.Vendor != input.Provider.Vendor || override.Model != "" && override.Model != input.Provider.Model {
			return dispatch.EnvelopeIn{}, fmt.Errorf("task auxiliary override differs from immutable runtime")
		}
	}
	// Decode gives the transport its own slices and provider maps. The admitted
	// prompt bytes travel inline, avoiding a fresh mutable PVC prompt read.
	copied, err := copyEncodedInput(raw, validateTaskInput)
	if err != nil {
		return dispatch.EnvelopeIn{}, err
	}
	var dev *dispatch.Dev
	if copied.Spec.Dev.TestMode != "" {
		dev = &dispatch.Dev{TestMode: copied.Spec.Dev.TestMode}
	}
	caps := copied.Caps
	caps.CostCents = attemptSpendLimit(execution.Reservation)
	var findings []dispatch.RepairFinding
	unchecked := copied.Draft != nil
	if copied.Repair != nil {
		findings, unchecked = copied.Repair.Findings, copied.Repair.Unchecked
	}
	var verify *dispatch.VerifyContext
	var criteria []dispatch.StageCheckCriterion
	if copied.Version >= taskPlanInputVersion {
		commands, _, err := TaskAcceptanceContract(copied)
		if err != nil {
			return dispatch.EnvelopeIn{}, err
		}
		if len(commands) != 0 {
			verify = &dispatch.VerifyContext{GateCommand: commands[0], Commands: commands}
		}
		criteria = planCriteria(copied.ParentPlan)
	}
	return dispatch.EnvelopeIn{Verify: verify, PlanCriteria: criteria, RepairFindings: findings, StartUnchecked: unchecked, Dev: dev, APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn, TaskUID: copied.Task.UID, Role: "executor", Level: "task", Prompt: copied.Prompt, Branch: copied.Branch, FilesTouched: copied.Spec.FilesTouched, DependsOn: copied.Spec.DependsOn, DeclaredOutputPaths: copied.Spec.DeclaredOutputPaths, SharedContext: copied.Spec.SharedContext, Provider: copied.Provider, Caps: caps, LoopRunID: copied.Task.UID, AttemptID: execution.ID}, nil
}

// attemptSpendLimit is what the attempt's reservation lets it spend, or zero.
func attemptSpendLimit(reservation *tidev1.StagePlannerReservation) int64 {
	if reservation == nil || reservation.LimitCents == nil {
		return 0
	}
	return *reservation.LimitCents
}

// copyEncodedInput is only for bytes just produced by a validated canonical
// encoder in this call. It preserves omitempty normalization, independent maps
// and slices, and typed validation without tokenizing the same JSON again.
// Persisted or external bytes always go through the strict Decode* readers.
func copyEncodedInput[T any](raw []byte, validate func(*T) error) (*T, error) {
	var copy T
	if err := json.Unmarshal(raw, &copy); err != nil {
		return nil, err
	}
	if err := validate(&copy); err != nil {
		return nil, err
	}
	return &copy, nil
}
