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

package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageApprovalOptions struct {
	Revision                                int64
	Digest, Actor, UID, ProjectUID, Version string
}

func validateStageApproval(target string, options stageApprovalOptions) (string, error) {
	name, ok := strings.CutPrefix(target, "stage/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 {
		return "", fmt.Errorf("tide: Stage approval requires stage/name")
	}
	if options.Revision < 1 ||
		!approvalDigest(options.Digest) ||
		options.UID == "" ||
		options.ProjectUID == "" ||
		options.Version == "" ||
		!utf8.ValidString(options.Actor) ||
		strings.TrimSpace(options.Actor) == "" ||
		utf8.RuneCountInString(options.Actor) > 253 {
		return "", fmt.Errorf("tide: Stage approval requires --revision, --digest, --actor, " +
			"--expected-uid, --project-uid and --resource-version")
	}
	return name, nil
}

func approvalDigest(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// approveStage records review of one inspected revision. The controller must
// independently verify content, policy, admission, holds and dispatch eligibility.
// Actor is operator-supplied provenance; Kubernetes RBAC authorizes the status write.
func approveStage(
	ctx context.Context, c client.Client, ns, target string, options stageApprovalOptions, out io.Writer,
) error {
	name, err := validateStageApproval(target, options)
	if err != nil {
		return err
	}
	if ns == "" {
		return fmt.Errorf("tide: Stage approval requires a namespace")
	}
	var stage tidev1.Stage
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &stage); err != nil {
		return err
	}
	if string(stage.UID) != options.UID ||
		stage.ResourceVersion != options.Version ||
		!stage.DeletionTimestamp.IsZero() ||
		stage.Spec.ProjectRef.UID != options.ProjectUID {
		return fmt.Errorf("tide: Stage snapshot or Project identity changed; inspect again")
	}
	if _, err := stageadmission.ReadAncestry(ctx, c, &stage); err != nil {
		return fmt.Errorf("tide: Stage ancestry could not be verified: %w", err)
	}
	if err := validateStageApprovalBinding(&stage, options); err != nil {
		return err
	}
	plan, pending := stage.Spec.Plan, stage.Status.PendingRevision
	if !stageadmission.ApprovalMatches(&stage, pending.EffectivePolicyDigest) {
		original := stage.DeepCopy()
		stage.Status.Approval = &tidev1.StageApprovalRecord{
			ProjectUID: options.ProjectUID, StageUID: options.UID, Key: pending.Key,
			ArtifactHash: plan.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest,
			ApprovedAt: metav1.Now(), Actor: options.Actor,
		}
		patch := client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{})
		if err := c.Status().Patch(ctx, &stage, patch); err != nil {
			return fmt.Errorf("tide: Stage approval failed; inspect again before retrying: %w", err)
		}
	}
	if out != nil {
		_, _ = fmt.Fprintf(out, "Recorded approval for %s/%s revision %d (%s); "+
			"admission and dispatch checks remain pending.\n", ns, target, options.Revision, options.Digest)
	}
	return nil
}

func validateStageApprovalBinding(stage *tidev1.Stage, options stageApprovalOptions) error {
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
		!approvalDigest(plan.Artifact.SHA256) ||
		!approvalDigest(pending.ManifestDigest) ||
		!approvalDigest(pending.EffectivePolicyDigest) ||
		pending.Seal != "" ||
		pending.AdmittedAt != nil {
		return fmt.Errorf("tide: Stage has no matching pending revision and reviewed artifact; inspect again")
	}
	return nil
}
