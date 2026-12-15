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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Envelope derives credential-free runtime transport from the retained Task
// snapshot. It does not authorize dispatch or select the integration base.
// Job admission must separately bind the checkout to input.BaseCommit and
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
	if input.Spec.Tidepool != nil || input.Spec.Rung != "" && input.Spec.Rung != "task" || input.Spec.DispatchOverride != nil {
		return dispatch.EnvelopeIn{}, fmt.Errorf("task auxiliary execution transport remains unqualified")
	}
	// Decode gives the transport its own slices and provider maps. The admitted
	// prompt bytes travel inline, avoiding a fresh mutable PVC prompt read.
	copied, err := DecodeTaskInput(raw)
	if err != nil {
		return dispatch.EnvelopeIn{}, err
	}
	var dev *dispatch.Dev
	if copied.Spec.Dev.TestMode != "" {
		dev = &dispatch.Dev{TestMode: copied.Spec.Dev.TestMode}
	}
	return dispatch.EnvelopeIn{Dev: dev, APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn, TaskUID: copied.Task.UID, Role: "executor", Level: "task", Prompt: copied.Prompt, Branch: copied.Branch, FilesTouched: copied.Spec.FilesTouched, DependsOn: copied.Spec.DependsOn, DeclaredOutputPaths: copied.Spec.DeclaredOutputPaths, SharedContext: copied.Spec.SharedContext, Provider: copied.Provider, Caps: copied.Caps, LoopRunID: copied.Task.UID, AttemptID: execution.ID}, nil
}
