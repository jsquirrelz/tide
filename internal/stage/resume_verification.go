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
	"context"
	"errors"
	"fmt"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// An execution ID commits to the original Project, owner, input and attempt.
// Keep it with the time fence so a lost response never advances the fence twice.
const verificationResolution = "tideproject.k8s/stage-verify-resolution"

// ResumeVerification releases only the addressed hold. It never edits verdicts,
// execution history, approval, acceptance or billing.
func ResumeVerification(ctx context.Context, c client.Client, owner client.Object, target VerificationTarget) error {
	if err := c.Get(ctx, client.ObjectKeyFromObject(owner), owner); err != nil {
		return err
	}
	actual, err := verificationTarget(owner)
	if err != nil {
		return err
	}
	if actual != target {
		return fmt.Errorf("verification identity or revision changed")
	}
	var ref tidev1.ScopeRef
	switch o := owner.(type) {
	case *tidev1.Stage:
		ref = o.Spec.ProjectRef
	case *tidev1.Task:
		ref = *o.Spec.ProjectRef
	}
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: owner.GetNamespace(), Name: ref.Name, UID: types.UID(ref.UID)}}
	// The manager holds this Lease briefly and often; the target is revalidated under it.
	lease, err := (AdmissionLeaseStore{Reader: c, Writer: c, Site: "operator-resume"}).AcquireForOperator(ctx, p, string(uuid.NewUUID()))
	if err != nil {
		return err
	}
	// The manager writes owner and Project status outside the Lease. A lost
	// optimistic-lock race, or an inventory read that saw only the Project's
	// resourceVersion move, rereads and revalidates; the fence keeps it single.
	return lease.Run(ctx, func(ctx context.Context) error {
		return retry.OnError(retry.DefaultBackoff, resumeRaced, func() error {
			inv, err := ReadProjectInventory(ctx, c, p)
			if err != nil {
				return err
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(owner), owner); err != nil {
				return err
			}
			if err := inv.checkVerificationResume(owner, target); err != nil {
				return err
			}
			return resolveVerification(ctx, c, lease, inv.Project, owner, target)
		})
	})
}

func resumeRaced(err error) bool {
	return apierrors.IsConflict(err) || errors.Is(err, ErrObservationChanged)
}

func (i *ProjectInventory) checkVerificationResume(owner client.Object, t VerificationTarget) error {
	actual, err := verificationTarget(owner)
	if err != nil {
		return err
	}
	if t != actual || !owner.GetDeletionTimestamp().IsZero() {
		return fmt.Errorf("verification owner or execution changed")
	}
	graph, err := i.CurrentGraph()
	if err != nil {
		return err
	}
	if graph.ResourceVersions[t.UID] == "" || graph.ResourceVersions[t.UID] != owner.GetResourceVersion() {
		return fmt.Errorf("verification owner is not current")
	}
	settled := false
	switch o := owner.(type) {
	case *tidev1.Stage:
		settled = o.Status.VerificationExecution.Settled
	case *tidev1.Task:
		settled = o.Status.StageCheckExecution.Settled
	}
	if !settled || i.Project.Status.Budget.PendingUsage != nil {
		return fmt.Errorf("wait for verification settlement before resuming")
	}
	return i.checkAdmittedVerificationStage(graph, t)
}

func (i *ProjectInventory) checkAdmittedVerificationStage(graph *CurrentProjectGraph, t VerificationTarget) error {
	for n := range i.Stages {
		s := &i.Stages[n]
		if string(s.UID) == t.StageUID && graph.ResourceVersions[t.StageUID] == s.ResourceVersion && s.Status.AdmittedRevision != nil && s.Status.AdmittedRevision.Key == (tidev1.StageRevisionKey{Revision: t.Revision, PlanDigest: t.Digest}) && s.DeletionTimestamp.IsZero() {
			return nil
		}
	}
	return fmt.Errorf("verification Stage revision is not admitted")
}

func resolveVerification(ctx context.Context, c client.Client, lease *AdmissionLease, p *tidev1.Project, owner client.Object, t VerificationTarget) error {
	local := meta.FindStatusCondition(*verificationConditions(owner), tidev1.ConditionVerifyHalt)
	project := meta.FindStatusCondition(p.Status.Conditions, tidev1.ConditionVerifyHalt)
	if local == nil || project == nil {
		return fmt.Errorf("verification hold is missing")
	}
	fenced := p.Annotations[verificationResolution] == t.ExecutionID && p.Annotations[tidev1.AnnotationVerifyResumedAt] != ""
	resolved := local.Status == metav1.ConditionFalse && local.Reason == VerificationResolved && fenced
	if resolved && project.Status == metav1.ConditionFalse && project.Reason == VerificationResolved {
		return nil
	}
	if !resolved && (local.Status != metav1.ConditionTrue || local.Reason != VerificationBlocked) {
		return fmt.Errorf("no matching local verification hold")
	}
	if project.Status != metav1.ConditionTrue || project.Reason != VerificationBlocked || project.Message != verificationMessage(owner, t) {
		return fmt.Errorf("project hold changed, inspect the current blocker with tide watch")
	}
	if !fenced {
		if err := stampVerificationResolution(ctx, c, lease, p, t); err != nil {
			return err
		}
	}
	return finishVerificationResume(ctx, c, lease, p, owner, t, resolved)
}

func stampVerificationResolution(ctx context.Context, c client.Client, lease *AdmissionLease, p *tidev1.Project, t VerificationTarget) error {
	if err := lease.CheckProject(ctx, p); err != nil {
		return err
	}
	patch := client.MergeFromWithOptions(p.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if p.Annotations == nil {
		p.Annotations = make(map[string]string)
	}
	p.Annotations[verificationResolution] = t.ExecutionID
	p.Annotations[tidev1.AnnotationVerifyResumedAt] = time.Now().UTC().Format(time.RFC3339Nano)
	return c.Patch(ctx, p, patch)
}

// Keep the Project closed until the exact local resolution is durable.
// If another check also blocked, project its command without a release gap.
func finishVerificationResume(ctx context.Context, c client.Client, lease *AdmissionLease, p *tidev1.Project, owner client.Object, t VerificationTarget, resolved bool) error {
	condition := metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionFalse, Reason: VerificationResolved, ObservedGeneration: owner.GetGeneration(), Message: fmt.Sprintf("Operator released verification hold for %s at Stage %s revision %d digest %s. Independent acceptance remains required.", t.ExecutionID, t.StageUID, t.Revision, t.Digest)}
	if !resolved {
		if err := lease.CheckProject(ctx, p); err != nil {
			return err
		}
		conditions := verificationConditions(owner)
		meta.SetStatusCondition(conditions, condition)
		ready := condition
		ready.Type = verificationStageReady
		if _, ok := owner.(*tidev1.Stage); ok {
			ready.Type = "Ready"
		}
		meta.SetStatusCondition(conditions, ready)
		if err := c.Status().Update(ctx, owner); err != nil {
			return err
		}
	}
	inv, err := ReadProjectInventory(ctx, c, p)
	if err != nil {
		return err
	}
	if inv.verificationBlocker() != nil {
		_, err := RepairVerificationHalt(ctx, c, c.Status(), lease, p)
		return err
	}
	if err := lease.CheckProject(ctx, p); err != nil {
		return err
	}
	condition.ObservedGeneration = p.Generation
	meta.SetStatusCondition(&p.Status.Conditions, condition)
	condition.Type = verificationStageReady
	meta.SetStatusCondition(&p.Status.Conditions, condition)
	return c.Status().Update(ctx, p)
}
