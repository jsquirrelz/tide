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

import tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"

// ApprovalMatches checks the operator record against the current proposal and
// resolved policy digest. Stale records remain inspectable; this function never
// clears them. A plan sent back for changes can no longer be approved. Callers must independently validate ancestry, canonical proposal
// content, admission, holds and acceptance. Matching alone authorizes no Job.
func ApprovalMatches(stage *tidev1alpha3.Stage, effectivePolicyDigest string) bool {
	if !bindingInputsValid(stage, effectivePolicyDigest) || PlanChangesPending(stage) {
		return false
	}
	approval := stage.Status.Approval
	if approval == nil || approval.ApprovedAt.IsZero() || approval.Actor == "" {
		return false
	}
	plan := stage.Spec.Plan
	return approval.ProjectUID == stage.Spec.ProjectRef.UID && approval.StageUID == string(stage.UID) &&
		approval.Key.Revision == plan.Revision && approval.Key.PlanDigest == plan.Digest &&
		approval.ArtifactHash == plan.Artifact.SHA256 && validDigest(plan.Artifact.SHA256) &&
		approval.EffectivePolicyDigest == effectivePolicyDigest
}

// AdmissionMatches checks the current sealed record's revision and artifact
// bindings. It is not a substitute for verifying the manifest, child UID seal,
// current policy/ancestry or dispatch constraints through authoritative reads.
func AdmissionMatches(stage *tidev1alpha3.Stage, effectivePolicyDigest string) bool {
	if !bindingInputsValid(stage, effectivePolicyDigest) {
		return false
	}
	admitted := stage.Status.AdmittedRevision
	if admitted == nil || admitted.AdmittedAt == nil || admitted.AdmittedAt.IsZero() || !validDigest(admitted.Seal) {
		return false
	}
	plan := stage.Spec.Plan
	return admitted.Key.Revision == plan.Revision && admitted.Key.PlanDigest == plan.Digest &&
		admitted.Artifact == plan.Artifact && admitted.Manifest == plan.ChildrenManifest &&
		admitted.ManifestDigest == plan.ChildrenManifest.SHA256 && validDigest(admitted.ManifestDigest) &&
		admitted.EffectivePolicyDigest == effectivePolicyDigest && admitted.ChildMode == plan.ChildMode
}

// planPins says which revisions of a Stage a dependent may still name. A pin is
// set before the Stage has a plan, so it means the work from that revision on.
// The Stage's planner replaces its own plan when an operator sends it back
// unapproved or when the independent check refuses its result. Neither plan was
// accepted and the goal stays, so every pin from answered on waits for the
// current plan. A rescope brings new work: it withdraws the pins up to and
// including withdrawn until their owners are revised. A supplied plan answers
// for its own revision only, because no planner of the Stage can replace it.
func planPins(stage *tidev1alpha3.Stage) (answered, withdrawn int64) {
	plan := stage.Spec.Plan
	if plan == nil {
		return 1, 0
	}
	for _, prior := range stage.Status.Superseded {
		if prior.Admission.Key == prior.Request.From && prior.Admission.Seal != "" && prior.Request.ToRevision <= plan.Revision {
			withdrawn = max(withdrawn, prior.Request.From.Revision)
		}
	}
	if plan.Artifact.ExecutionID == "" {
		return plan.Revision, withdrawn
	}
	return withdrawn + 1, withdrawn
}

func bindingInputsValid(stage *tidev1alpha3.Stage, digest string) bool {
	return stage != nil && stage.UID != "" && stage.Spec.ProjectRef.Kind == kindProject && stage.Spec.ProjectRef.UID != "" &&
		stage.Spec.Plan != nil && stage.Spec.Plan.Revision > 0 && validDigest(stage.Spec.Plan.Digest) && validDigest(digest)
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}
