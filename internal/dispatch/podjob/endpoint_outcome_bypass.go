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

package podjob

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Endpoint financial validation honors only the consumed native outcome grant
// already arbitrated under its original Project Lease. Mutable Job labels and
// an unclaimed annotation alone cannot waive Project caps at this boundary.
func stageOutcomeEndpointBypass(ctx context.Context, reader client.Reader, project *tidev1.Project, job *batchv1.Job) (bool, error) {
	if job.Labels["tideproject.k8s/role"] != "verifier" || !strings.HasPrefix(job.Name, "tide-stage-outcome-") {
		return false, nil
	}
	owner := metav1.GetControllerOf(job)
	if owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != "Stage" || owner.UID == "" {
		return false, nil
	}
	var scope tidev1.Stage
	if err := reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: owner.Name}, &scope); err != nil {
		return false, err
	}
	if !stageOutcomeEndpointOwnerProtected(project, &scope, owner) {
		return false, nil
	}
	e := scope.Status.VerificationExecution
	if !stageOutcomeEndpointAttemptMatches(e, job) {
		return false, nil
	}
	if err := stageadmission.ValidateOutcomeExecutionReceipt(&scope, e); err != nil {
		return false, err
	}
	claim := string(project.UID) + "/" + string(scope.UID) + "/" + e.ID
	if project.Annotations[budget.StageBypassClaimAnnotation] != claim {
		return false, nil
	}
	for _, object := range []client.Object{project, &scope} {
		fresh := object.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(object), fresh); err != nil {
			return false, err
		}
		if object.GetResourceVersion() == "" || fresh.GetUID() != object.GetUID() || fresh.GetResourceVersion() != object.GetResourceVersion() {
			return false, fmt.Errorf("stage outcome endpoint bypass authority changed")
		}
	}
	return true, ctx.Err()
}

func stageOutcomeEndpointOwnerProtected(project *tidev1.Project, scope *tidev1.Stage, owner *metav1.OwnerReference) bool {
	return scope.UID == owner.UID && scope.Spec.ProjectRef == (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) && project.Spec.TopologyMode == tidev1.TopologyModeStages && project.Status.Budget.PendingUsage == nil && scope.DeletionTimestamp.IsZero() && project.DeletionTimestamp.IsZero() && slices.Contains(scope.Finalizers, budget.StageAccountingFinalizer) && slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer)
}

// stageAttemptRequested is the native attempt state before a Job is bound.
const stageAttemptRequested = "Requested"

// Admission classifies a proposed Job before its creation intent is written:
// only an uncreated candidate of the unstarted requested attempt may lack it.
func stageOutcomeEndpointAttemptMatches(e *tidev1.StageOutcomeExecution, job *batchv1.Job) bool {
	proposed := e != nil && e.DispatchStartedAt == nil && e.State == stageAttemptRequested && e.JobUID == "" && job.UID == "" && job.ResourceVersion == ""
	return e != nil && e.ID == job.Name && e.Reservation != nil && e.Reservation.Cents > 0 && (e.DispatchStartedAt != nil || proposed) && !e.Settled && (e.State == stageAttemptRequested || e.State == "Running") && (e.JobUID == "" || e.JobUID == string(job.UID))
}
