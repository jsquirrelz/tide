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
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const verificationStageReady = "StageReady"
const VerificationBlocked = "StageVerificationBlocked"
const VerificationResolved = "StageVerificationResolved"

// VerificationTarget binds one operator decision to one independent check.
// A Task's revision belongs to the containing Stage.
type VerificationTarget struct {
	ProjectUID, UID, StageUID, ExecutionID string
	Revision                               int64
	Digest                                 string
}

func verificationTarget(obj client.Object) (VerificationTarget, error) {
	var t VerificationTarget
	switch o := obj.(type) {
	case *tidev1.Stage:
		e := o.Status.VerificationExecution
		if err := validateOutcomeExecution(o, e); err != nil {
			return t, err
		}
		if e.State != plannerCompleted || e.Output == nil || o.Status.AdmittedRevision == nil || o.Status.AdmittedRevision.Key != e.Revision || o.Spec.Plan == nil || o.Spec.Plan.Revision != e.Revision.Revision || o.Spec.Plan.Digest != e.Revision.PlanDigest {
			return t, fmt.Errorf("blocked outcome revision changed")
		}
		t = VerificationTarget{ProjectUID: o.Spec.ProjectRef.UID, UID: string(o.UID), StageUID: string(o.UID), ExecutionID: e.ID, Revision: e.Revision.Revision, Digest: e.Revision.PlanDigest}
	case *tidev1.Task:
		e := o.Status.StageCheckExecution
		if err := validateTaskCheckExecution(o, e); err != nil {
			return t, err
		}
		if e.State != plannerCompleted || e.Output == nil {
			return t, fmt.Errorf("blocked Task check requires a completed output")
		}
		t = VerificationTarget{ProjectUID: o.Spec.ProjectRef.UID, UID: string(o.UID), StageUID: e.Parent.UID, ExecutionID: e.ID, Revision: e.Parent.Revision, Digest: e.Parent.PlanDigest}
	default:
		return t, fmt.Errorf("verification requires a Stage or Stage Task")
	}
	return t, nil
}

func verificationConditions(obj client.Object) *[]metav1.Condition {
	if s, ok := obj.(*tidev1.Stage); ok {
		return &s.Status.Conditions
	}
	return &obj.(*tidev1.Task).Status.Conditions
}

func verificationMessage(obj client.Object, t VerificationTarget) string {
	kind := strings.ToLower(kindStage)
	if _, ok := obj.(*tidev1.Task); ok {
		kind = strings.ToLower(kindTask)
	}
	// Never interpolate worker text or an arbitrary flag value into a command.
	for _, value := range []string{obj.GetNamespace(), obj.GetName(), t.UID, t.StageUID, t.ProjectUID, t.ExecutionID, t.Digest} {
		if len(validation.IsDNS1123Subdomain(value)) != 0 {
			return "Verification blocked. Inspect the original receipt before resuming."
		}
	}
	return fmt.Sprintf("Verification blocked. Review the retained verdict before running tide resume %s/%s --namespace %s --project-uid %s --expected-uid %s --stage-uid %s --revision %d --digest %s --execution-id %s", kind, obj.GetName(), obj.GetNamespace(), t.ProjectUID, t.UID, t.StageUID, t.Revision, t.Digest, t.ExecutionID)
}

// The first terminal write records both receipt and hold. A replay of the
// same immutable receipt never overwrites a subsequent operator resolution.
func markVerificationBlocked(obj client.Object) error {
	t, err := verificationTarget(obj)
	if err != nil {
		return err
	}
	c := metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: VerificationBlocked, Message: verificationMessage(obj, t), ObservedGeneration: obj.GetGeneration()}
	conditions := verificationConditions(obj)
	meta.SetStatusCondition(conditions, c)
	c.Type, c.Status = "Ready", metav1.ConditionFalse
	if _, ok := obj.(*tidev1.Task); ok {
		c.Type = verificationStageReady
	}
	meta.SetStatusCondition(conditions, c)
	return nil
}

func (i *ProjectInventory) verificationBlocker() client.Object {
	var selected client.Object
	consider := func(obj client.Object) {
		c := meta.FindStatusCondition(*verificationConditions(obj), tidev1.ConditionVerifyHalt)
		if c != nil && c.Reason == VerificationBlocked && c.Status != metav1.ConditionFalse && (selected == nil || obj.GetUID() < selected.GetUID()) {
			selected = obj
		}
	}
	for n := range i.Stages {
		consider(&i.Stages[n])
	}
	for n := range i.Tasks {
		consider(&i.Tasks[n])
	}
	return selected
}

// VerificationHaltPending reports, without the Project lease, whether
// RepairVerificationHalt would find the Project held or record a new halt.
// Only a false answer lets an observation that writes nothing skip the lease.
func VerificationHaltPending(ctx context.Context, reader client.Reader, project *tidev1.Project) (bool, error) {
	expected := project.DeepCopy()
	expected.ResourceVersion = ""
	inv, err := ReadProjectInventory(ctx, reader, expected)
	if err != nil {
		return true, err
	}
	current := meta.FindStatusCondition(inv.Project.Status.Conditions, tidev1.ConditionVerifyHalt)
	return current != nil && current.Status != metav1.ConditionFalse || inv.verificationBlocker() != nil, nil
}

// RepairVerificationHalt runs under the Project lease before issuing new work.
// A missing owner never clears a Project halt. Only exact operator resume can.
func RepairVerificationHalt(ctx context.Context, reader client.Reader, status client.SubResourceWriter, lease *AdmissionLease, project *tidev1.Project) (bool, error) {
	held, p, err := readVerificationHalt(ctx, reader, project)
	if err != nil || p == nil {
		return held, err
	}
	if err := lease.CheckProject(ctx, p); err != nil {
		return true, err
	}
	return true, status.Update(ctx, p)
}

// VerificationHaltSettled reports a held Project whose published halt needs no
// repair. Only an exact operator resume clears it, so new work can wait on it
// without the Project Lease. Any read failure, unpublished blocker or pending
// repair reports false, and the Lease-held repair decides instead.
func VerificationHaltSettled(ctx context.Context, reader client.Reader, project *tidev1.Project) bool {
	held, repair, err := readVerificationHalt(ctx, reader, project)
	return held && repair == nil && err == nil
}

// readVerificationHalt reports whether new work is held and, when the
// published halt is incomplete, the Project status that repairs it.
func readVerificationHalt(ctx context.Context, reader client.Reader, project *tidev1.Project) (bool, *tidev1.Project, error) {
	expected := project.DeepCopy()
	expected.ResourceVersion = ""
	inv, err := ReadProjectInventory(ctx, reader, expected)
	if err != nil {
		return false, nil, err
	}
	p := inv.Project
	current := meta.FindStatusCondition(p.Status.Conditions, tidev1.ConditionVerifyHalt)
	held := current != nil && current.Status != metav1.ConditionFalse
	if held && current.Reason != VerificationBlocked {
		return true, nil, nil
	}
	blocker := inv.verificationBlocker()
	if blocker == nil {
		return held, nil, nil
	}
	t, err := verificationTarget(blocker)
	if err != nil {
		return true, nil, err
	}
	condition := metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: VerificationBlocked, Message: verificationMessage(blocker, t), ObservedGeneration: p.Generation}
	changed := meta.SetStatusCondition(&p.Status.Conditions, condition)
	condition.Type, condition.Status = verificationStageReady, metav1.ConditionFalse
	if meta.SetStatusCondition(&p.Status.Conditions, condition) || changed {
		return true, p, nil
	}
	return true, nil, nil
}
