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

// ChildCRDSpec is the typed child-CRD declaration a planner subagent emits in
// EnvelopeOut.ChildCRDs for the orchestrator to materialize server-side
// (D-A1). It is the authoritative source for the K8s state shaped by a
// planner dispatch: MilestoneReconciler emits Phase ChildCRDSpec entries,
// PhaseReconciler emits Plan entries, PlanReconciler emits Task + Wave
// entries. The companion Markdown artifact (MILESTONE.md / phase brief /
// PLAN.md) committed to the per-run branch is the human-review surface; this
// struct is the contract.
//
// runtime.RawExtension lets each child CRD carry its own Spec schema without
// pkg/dispatch importing api/v1alpha3 (which would invert the dependency
// arrow — controllers depend on pkg/dispatch, not the other way). The
// orchestrator consuming this slice (internal/controller/dispatch_helpers.go,
// plan 03-08) decodes Spec.Raw into the appropriate typed Spec at server-side
// create time.
//
// Consumers MUST validate Kind against an allowlist before server-side
// create — the planner pod has zero K8s verbs (Phase 2 D-A4), so the
// RawExtension is the only channel from a subagent process into the cluster's
// typed CRD graph. Threat T-308 (Tampering / Elevation) is mitigated at the
// consumer site, not in this type. See the threat register in
// 03-01-PLAN.md for the allowlist + ApplySSA validation commitment in plan
// 03-08.
type ChildCRDSpec struct {
	// Kind is the child CRD's Kind string (e.g. "Milestone", "Phase", "Plan",
	// "Task", "Wave"). Required (no omitempty). Consumer-side allowlist is the
	// security gate, not the JSON tag.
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
	// children/<name>.json artifact (e.g. "envelopes/<plannerUID>/children/task-01.json").
	// The orchestrator copies this into Task.Spec.PromptPath at materialization so
	// the executor instruction (.spec.prompt inside that file) can be read fresh
	// from the PVC on every dispatch. Empty for non-Task children and for planner
	// JSON that did not originate from a file read. Not authored by the model.
	SourcePath string `json:"sourcePath,omitempty"`

	// SharedContext is the wave-scoped shared context string to stamp onto this
	// child CRD's Spec.SharedContext at materialization time (Phase 20 D-05).
	// Set by the orchestrator from EnvelopeOut.SharedContext; NOT authored by
	// the LLM (the model emits ChildCRDSpec.Spec, not this field). The
	// materializer copies it into the typed child Spec, mirroring how SourcePath
	// is copied into Task.Spec.PromptPath. omitempty so child JSON stays small
	// when the parent planner emits no SharedContext.
	SharedContext string `json:"sharedContext,omitempty"`

	// Prompt is the ONLY model-authored field beyond Kind/Name/Spec (Phase 63
	// plan 63-14). It carries a Task child's complete executor instruction
	// INLINE on the envelope, because TaskSpec has no prompt field of its own
	// (the prompt lives at .spec.prompt inside a PVC-resident artifact file,
	// never inline on the CRD) and the LangGraph image's generated Pydantic
	// spec models drop any key they do not recognize — an ordinary
	// (non-rung) plan-level planner has no worktree/file-write tool and so
	// cannot populate SourcePath the way a rung-marked write-capable sibling
	// or the CLI subagent can. The orchestrator (internal/reporter, never the
	// model) decides WHERE this content lands on disk and writes it there;
	// Prompt itself never reaches etcd — only the resulting PromptPath does.
	// Task-scoped only: a non-Task child carrying a non-empty Prompt is
	// rejected by MaterializeChildCRDs' pre-flight (T-63-14-04), and a Task
	// carrying BOTH SourcePath and Prompt is rejected as an ambiguous-origin
	// poisoned envelope (T-63-14-04) — neither shipped producer emits both.
	// omitempty so child JSON stays small for every non-inline-prompt child.
	Prompt string `json:"prompt,omitempty"`
}
