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

package controller

import (
	"context"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage independent outcome execution schema", Label("envtest", "stage-outcome-schema"), func() {
	It("retains a separate sealed-revision receipt and exact charge through ordered writes", func() {
		ctx := context.Background()
		scope := newStageSchemaFixture()
		Expect(k8sClient.Create(ctx, scope)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, scope)).To(Succeed()) })
		stamp := metav1.NewTime(time.Unix(1000, 0))
		input := tidev1.StageArtifactRef{Path: "stage-outcome-input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(scope.UID)}
		id := "tide-stage-outcome-" + strings.Repeat("d", 40)
		e := &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: id, JobName: id, OwnerUID: string(scope.UID), Input: input, TargetRevision: 1, Attempt: 1, State: stageExecutionRequested, RequestedAt: stamp}, Revision: tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}}
		invalid := scope.DeepCopy()
		invalid.Status.VerificationExecution = e.DeepCopy()
		Expect(k8sClient.Status().Update(ctx, invalid)).NotTo(Succeed(), "unsealed input cannot create an outcome receipt")
		artifact, manifest := input, input
		artifact.Path, manifest.Path = "plan.md", "manifest.json"
		scope.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, Digest: e.Revision.PlanDigest, Artifact: artifact, ChildrenManifest: manifest, ChildMode: "tasks", Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "outcome", Description: "Independently verify the outcome"}}}
		Expect(k8sClient.Update(ctx, scope)).To(Succeed())
		scope.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{Key: e.Revision, Artifact: artifact, Manifest: manifest, ManifestDigest: manifest.SHA256, EffectivePolicyDigest: strings.Repeat("e", 64), ChildMode: "tasks", Seal: strings.Repeat("f", 64), AdmittedAt: &stamp}
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		assertStageOutcomeSchemaRejects(ctx, scope, e, []string{"first attempt", "first terminal", "first reservation", "planner identity", "wrong target revision", "unadmitted revision"})
		scope.Status.VerificationExecution = e
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		assertStageOutcomeSchemaRejects(ctx, scope, e, []string{"erase", "changed revision", "early charge"})
		e = scope.Status.VerificationExecution
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: stamp}
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		e = scope.Status.VerificationExecution
		e.DispatchStartedAt = &stamp
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		e = scope.Status.VerificationExecution
		e.State, e.JobUID = stageExecutionRunning, "independent-stage-check-job"
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		scope.Spec.Plan.Revision++
		scope.Spec.Plan.Digest = strings.Repeat("b", 64)
		Expect(k8sClient.Update(ctx, scope)).To(Succeed(), "rescope must preserve original outcome completion and accounting")
		assertStageOutcomeSchemaRejects(ctx, scope, e, []string{"completed without output"})
		e = scope.Status.VerificationExecution
		e.State, e.FinishedAt = stageExecutionCompleted, &stamp
		output := input
		output.Path, output.ExecutionID = "out.json", id
		e.Output = &output
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		assertStageOutcomeSchemaRejects(ctx, scope, e, []string{"ack without cost", "unsettled hand-over"})
		e = scope.Status.VerificationExecution
		e.Settled, e.SettledCostCents = true, new(int64(1))
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		assertStageOutcomeSchemaRejects(ctx, scope, e, []string{"erase", "changed charge", "rewind", "unsealed replacement", "reserved replacement"})
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
		Expect(scope.Status.PlannerExecution).To(BeNil(), "outcome checks cannot overwrite authoring")
		Expect(scope.Status.VerificationExecution.SettledCostCents).To(Equal(new(int64(1))))

		// Only the hand-over of a rescope clears the receipt it settled.
		handOver := func(from, to string) error {
			GinkgoHelper()
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
			rescope := &tidev1.StageRescopeStatus{RequestID: "replace", From: tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}, ToRevision: 2, State: from}
			scope.Status.Rescope = rescope
			Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
			cleared := scope.DeepCopy()
			cleared.Status.Rescope.State = to
			cleared.Status.VerificationExecution = nil
			return k8sClient.Status().Update(ctx, cleared)
		}
		Expect(handOver("Draining", "Superseding")).NotTo(Succeed())
		Expect(handOver("Draining", "Planning")).NotTo(Succeed())
		Expect(handOver("Superseding", "Complete")).NotTo(Succeed())
		Expect(handOver("Superseding", "Planning")).To(Succeed())
	})
})

func assertStageOutcomeSchemaRejects(ctx context.Context, scope *tidev1.Stage, execution *tidev1.StageOutcomeExecution, faults []string) {
	for _, fault := range faults {
		invalid := scope.DeepCopy()
		invalid.Status.VerificationExecution = execution.DeepCopy()
		e := invalid.Status.VerificationExecution
		switch fault {
		case "first attempt":
			e.Attempt++
		case "first terminal":
			e.State, e.FinishedAt = stageExecutionUnknown, &e.RequestedAt
		case "first reservation":
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: e.RequestedAt}
		case "planner identity":
			e.ID, e.JobName = "tide-stage-plan-"+strings.Repeat("a", 40), "tide-stage-plan-"+strings.Repeat("a", 40)
		case "wrong target revision":
			e.TargetRevision++
		case "unadmitted revision", "changed revision":
			e.Revision.PlanDigest = strings.Repeat("f", 64)
		case "erase":
			invalid.Status.VerificationExecution = nil
		case "unsettled hand-over":
			current := scope.DeepCopy()
			current.Status.Rescope = &tidev1.StageRescopeStatus{RequestID: "replace", From: execution.Revision, ToRevision: 2, State: "Superseding"}
			Expect(k8sClient.Status().Update(ctx, current)).To(Succeed())
			current.DeepCopyInto(scope)
			invalid = scope.DeepCopy()
			invalid.Status.Rescope.State = "Planning"
			invalid.Status.VerificationExecution = nil
		case "early charge", "changed charge":
			e.SettledCostCents = new(int64(11))
		case "completed without output":
			e.State, e.FinishedAt = stageExecutionCompleted, &e.RequestedAt
		case "ack without cost":
			e.Settled = true
		case "rewind":
			e.Settled, e.SettledCostCents = false, nil
		case "unsealed replacement", "reserved replacement":
			e.ID, e.JobName = "tide-stage-outcome-"+strings.Repeat("f", 40), "tide-stage-outcome-"+strings.Repeat("f", 40)
			e.Attempt++
			e.State, e.JobUID, e.DispatchStartedAt, e.FinishedAt, e.Output, e.Settled, e.SettledCostCents = stageExecutionRequested, "", nil, nil, nil, false, nil
			if fault == "unsealed replacement" {
				e.Reservation = nil
			} else {
				e.Revision.PlanDigest = scope.Spec.Plan.Digest
				e.Revision.Revision = scope.Spec.Plan.Revision
				e.TargetRevision = e.Revision.Revision
				invalid.Status.AdmittedRevision.Key = e.Revision
			}
		}
		Expect(k8sClient.Status().Update(ctx, invalid)).NotTo(Succeed(), fault)
	}
}
