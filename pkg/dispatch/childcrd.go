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

package dispatch

import "k8s.io/apimachinery/pkg/runtime"

// ChildCRDSpec is the typed child-CRD declaration a planner may emit in
// EnvelopeOut.ChildCRDs (D-A1). Stage planners author a StageProposal
// instead, and every Stage consumer refuses an envelope that carries child
// declarations (fail closed); the type stays in the wire contract pinned by the
// Go-emitted golden and mirrored by the Python worker.
//
// runtime.RawExtension lets each child carry its own Spec schema without
// pkg/dispatch importing api/v1alpha3 (which would invert the dependency
// arrow — controllers depend on pkg/dispatch, not the other way).
type ChildCRDSpec struct {
	// Kind is the child CRD's Kind string. Required (no omitempty).
	Kind string `json:"kind"`

	// Name is the metadata.name the orchestrator assigns to the materialized
	// child CRD. Required (no omitempty). Planner is responsible for
	// uniqueness within the parent's namespace.
	Name string `json:"name"`

	// Spec is the raw JSON-encoded child CRD Spec. Decoded into the typed
	// schema by the orchestrator at server-side create time. Required.
	Spec runtime.RawExtension `json:"spec"`

	// SourcePath is set BY THE SUBAGENT (not the planner JSON) when a child file
	// is read off the PVC: the workspace-relative path of the originating
	// children/<name>.json artifact. Empty for planner JSON that did not
	// originate from a file read. Not authored by the model.
	SourcePath string `json:"sourcePath,omitempty"`

	// SharedContext is the shared context string for this child's
	// Spec.SharedContext (Phase 20 D-05); NOT authored by the LLM. omitempty
	// so child JSON stays small when empty.
	SharedContext string `json:"sharedContext,omitempty"`

	// Prompt is the ONLY model-authored field beyond Kind/Name/Spec (Phase 63
	// plan 63-14): a Task child's complete executor instruction carried
	// INLINE on the envelope. Task-scoped only; a child carrying BOTH
	// SourcePath and Prompt is an ambiguous-origin poisoned envelope
	// (T-63-14-04). omitempty so child JSON stays small.
	Prompt string `json:"prompt,omitempty"`
}
