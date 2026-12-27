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

// Package operator holds what an operator can do to a Project or Stage, for the
// CLI and for the dashboard: Stage approval, Project rejection and the fenced
// Stage write. The caller supplies the client; the package reads no flags and
// prints nothing.
package operator

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageApprovalOptions names the exact Stage revision an operator reviewed.
type StageApprovalOptions struct {
	Revision, Generation           int64
	Digest, Actor, UID, ProjectUID string
}

// ValidateStageApproval checks the request alone and returns the Stage's name.
func ValidateStageApproval(target string, options StageApprovalOptions) (string, error) {
	name, ok := strings.CutPrefix(target, "stage/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 {
		return "", fmt.Errorf("tide: Stage approval requires stage/name")
	}
	if options.Revision < 1 ||
		!ApprovalDigest(options.Digest) ||
		options.UID == "" ||
		options.ProjectUID == "" ||
		options.Generation < 1 ||
		!utf8.ValidString(options.Actor) ||
		strings.TrimSpace(options.Actor) == "" ||
		utf8.RuneCountInString(options.Actor) > 253 {
		return "", fmt.Errorf("tide: Stage approval requires --revision, --digest, --actor, " +
			"--expected-uid, --project-uid and --generation")
	}
	return name, nil
}

// ApprovalDigest reports whether value is a lowercase SHA-256 in hex.
func ApprovalDigest(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// ApproveStage records review of one inspected revision. The controller must
// independently verify content, policy, admission, holds and dispatch eligibility.
// Actor is operator-supplied provenance; Kubernetes RBAC authorizes the status write.
//
// The fence is what the operator reviewed: the Stage and Project identities,
// the Stage's spec generation and the pending revision bound to the reviewed
// plan artifact. A running Stage's controller writes its status every few
// seconds, so the resourceVersion is deliberately not part of it: the status
// patch carries an optimistic lock on a fresh read, and a status write racing
// it rereads and retries while the fence holds.
func ApproveStage(
	ctx context.Context, c client.Client, ns, target string, options StageApprovalOptions,
) error {
	name, err := ValidateStageApproval(target, options)
	if err != nil {
		return err
	}
	if ns == "" {
		return fmt.Errorf("tide: Stage approval requires a namespace")
	}
	// The first fenced read pins the pending effective-policy digest the
	// record binds; a retry never records a policy that changed under it.
	var policy string
	fence := func(stage *tidev1.Stage) error {
		if err := checkReviewedPlan(stage, options); err != nil {
			return err
		}
		if policy == "" {
			policy = stage.Status.PendingRevision.EffectivePolicyDigest
		} else if stage.Status.PendingRevision.EffectivePolicyDigest != policy {
			return fmt.Errorf("tide: Stage pending effective policy changed during approval; inspect again")
		}
		return nil
	}
	key := client.ObjectKey{Namespace: ns, Name: name}
	err = WriteFenced(ctx, c, key, fence, func(stage *tidev1.Stage) error {
		if stageadmission.PlanChangesPending(stage) {
			return fmt.Errorf("tide: revision %d was sent back for changes and cannot be approved; "+
				"wait for the next revision", options.Revision)
		}
		if _, err := stageadmission.ReadAncestry(ctx, c, stage); err != nil {
			return fmt.Errorf("tide: Stage ancestry could not be verified: %w", err)
		}
		if err := stageadmission.CheckPinsCurrent(ctx, c, stage); err != nil {
			return fmt.Errorf("tide: revision %d cannot be approved: %w. %s", options.Revision, err, stageadmission.OutdatedPlanRemedy(stage))
		}
		plan, pending := stage.Spec.Plan, stage.Status.PendingRevision
		if stageadmission.ApprovalMatches(stage, pending.EffectivePolicyDigest) {
			return nil
		}
		original := stage.DeepCopy()
		stage.Status.Approval = &tidev1.StageApprovalRecord{
			ProjectUID: options.ProjectUID, StageUID: options.UID, Key: pending.Key,
			ArtifactHash: plan.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest,
			ApprovedAt: metav1.Now(), Actor: options.Actor,
		}
		patch := client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{})
		if err := c.Status().Patch(ctx, stage, patch); err != nil {
			return fmt.Errorf("tide: Stage approval failed; inspect again before retrying: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

// checkReviewedPlan fences what the operator reviewed: the Stage and Project
// identities, the spec generation and the pending revision with its artifact.
func checkReviewedPlan(stage *tidev1.Stage, options StageApprovalOptions) error {
	if string(stage.UID) != options.UID ||
		!stage.DeletionTimestamp.IsZero() ||
		stage.Spec.ProjectRef.UID != options.ProjectUID {
		return fmt.Errorf("tide: Stage snapshot or Project identity changed; inspect again")
	}
	if stage.Generation != options.Generation {
		return fmt.Errorf("tide: Stage snapshot or Project identity changed; inspect again "+
			"(generation %d, inspected %d)", stage.Generation, options.Generation)
	}
	return ValidateStageApprovalBinding(stage, options)
}

// ValidateStageApprovalBinding checks that options name the Stage's pending,
// unsealed revision and its reviewed artifact.
func ValidateStageApprovalBinding(stage *tidev1.Stage, options StageApprovalOptions) error {
	key := tidev1.StageRevisionKey{Revision: options.Revision, PlanDigest: options.Digest}
	plan, pending := stage.Spec.Plan, stage.Status.PendingRevision
	if plan == nil ||
		pending == nil ||
		plan.Revision != options.Revision ||
		plan.Digest != options.Digest ||
		pending.Key != key ||
		pending.Artifact != plan.Artifact ||
		pending.Manifest != plan.ChildrenManifest ||
		pending.ManifestDigest != plan.ChildrenManifest.SHA256 ||
		pending.ChildMode != plan.ChildMode ||
		!ApprovalDigest(plan.Artifact.SHA256) ||
		!ApprovalDigest(pending.ManifestDigest) ||
		!ApprovalDigest(pending.EffectivePolicyDigest) ||
		pending.Seal != "" ||
		pending.AdmittedAt != nil {
		return fmt.Errorf("tide: Stage has no matching pending revision and reviewed artifact; inspect again")
	}
	return nil
}
