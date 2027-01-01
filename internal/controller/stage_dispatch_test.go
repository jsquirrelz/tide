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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	ctrl "sigs.k8s.io/controller-runtime"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus/testutil"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageDispatchLostCreate struct {
	client.Client
	calls             int
	lost              error
	losePlan          bool
	planPatches       int
	loseChild         bool
	childCreates      int
	loseDependencies  bool
	dependencyUpdates int
	childUIDs         map[string]string
	loseBinding       bool
	loseActivation    bool
	loseSeal          bool
	sealWrites        int
}

var errStageSealLostResponse = errors.New("lost composed admission seal response")

var errStageBindingLostResponse = errors.New("lost composed binding response")
var errStageActivationLostResponse = errors.New("lost composed activation response")

var errStageDependencyLostResponse = errors.New("lost dependency update response")

var errStageChildLostResponse = errors.New("lost child creation response")

var errStagePlanLostResponse = errors.New("lost plan publication response")

// Kubernetes 1.36 rejects persisted Complete+Active status. This reader fault
// explicitly models a contradictory observation; it is not live Job evidence.
type stagePlannerActiveRead struct{ client.Reader }

func (r stagePlannerActiveRead) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if err := r.Reader.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if job, ok := obj.(*batchv1.Job); ok && isJobTerminal(job) {
		job.Status.Active = 1
	}
	return nil
}

func (c *stageDispatchLostCreate) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	if err := c.Client.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if job, ok := obj.(*batchv1.Job); ok && job.Annotations[stageJobActivatedAnnotation] != "" && c.loseActivation {
		c.loseActivation = false
		return errStageActivationLostResponse
	}
	if scope, ok := obj.(*tidev1.Stage); ok && scope.Spec.Plan != nil {
		c.planPatches++
		if c.losePlan {
			c.losePlan = false
			return errStagePlanLostResponse
		}
	}
	return nil
}

type stageDispatchStatusFault struct {
	client.SubResourceWriter
	owner *stageDispatchLostCreate
}

func (c *stageDispatchLostCreate) Status() client.SubResourceWriter {
	return &stageDispatchStatusFault{SubResourceWriter: c.Client.Status(), owner: c}
}

func (w *stageDispatchStatusFault) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	sealChanged := false
	if scope, ok := obj.(*tidev1.Stage); ok && scope.Status.AdmittedRevision != nil {
		var previous tidev1.Stage
		if err := w.owner.Get(ctx, client.ObjectKeyFromObject(scope), &previous); err != nil {
			return err
		}
		sealChanged = !reflect.DeepEqual(previous.Status.AdmittedRevision, scope.Status.AdmittedRevision)
	}
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	if sealChanged {
		w.owner.sealWrites++
		if w.owner.loseSeal {
			w.owner.loseSeal = false
			return errStageSealLostResponse
		}
	}
	if scope, ok := obj.(*tidev1.Stage); ok && w.owner.loseBinding && scope.Status.PlannerExecution != nil && scope.Status.PlannerExecution.State == stageExecutionRunning && scope.Status.PlannerExecution.JobUID != "" {
		w.owner.loseBinding = false
		return errStageBindingLostResponse
	}
	return nil
}

func (c *stageDispatchLostCreate) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	if err := c.Client.Update(ctx, obj, opts...); err != nil {
		return err
	}
	dependencies := false
	switch child := obj.(type) {
	case *tidev1.Task:
		dependencies = len(child.Spec.ExecutionDependencies) != 0
	case *tidev1.Stage:
		dependencies = len(child.Spec.PlanningPrerequisites) != 0 || len(child.Spec.ExecutionDependencies) != 0
	}
	if dependencies {
		c.dependencyUpdates++
		if c.loseDependencies {
			c.loseDependencies = false
			return errStageDependencyLostResponse
		}
	}
	return nil
}

func (c *stageDispatchLostCreate) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	childKey := ""
	switch child := obj.(type) {
	case *tidev1.Task:
		childKey = child.Spec.StageRef.ChildKey
	case *tidev1.Stage:
		childKey = child.Spec.ParentAdmission.ChildKey
	}
	if childKey != "" {
		// This API/Git fixture uses the suite's explicit schema-only bypass;
		// production Stage Task admission remains disabled.
		obj.SetLabels(map[string]string{"test.tideproject.k8s/schema-only": "true"})
		c.childCreates++
		if err := c.Client.Create(ctx, obj, opts...); err != nil {
			return err
		}
		if c.childUIDs == nil {
			c.childUIDs = make(map[string]string)
		}
		c.childUIDs[childKey] = string(obj.GetUID())
		if c.loseChild {
			c.loseChild = false
			return errStageChildLostResponse
		}
		return nil
	}
	if _, ok := obj.(*batchv1.Job); !ok {
		return c.Client.Create(ctx, obj, opts...)
	}
	c.calls++
	if err := c.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}
	if c.calls == 1 {
		return c.lost
	}
	return nil
}

// Real API/Git fixture: no Job controller, Pods or provider calls.
func assertStagePlannerDispatchAPI(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, pvc, scenario string) {
	signing := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: stageSigningSecret, Namespace: project.Namespace}, Data: map[string][]byte{stageSigningKey: r.Deps.SigningKey}}
	provider := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: project.Spec.ProviderSecretRef, Namespace: project.Namespace}, Data: map[string][]byte{"ANTHROPIC_API_KEY": []byte("fixture-value")}}
	for _, secret := range []*corev1.Secret{signing, provider} {
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		defer func() { Expect(k8sClient.Delete(ctx, secret)).To(Succeed()) }()
	}
	// Exercise consumption inside composition, not just recovery of an old claim.
	delete(project.Annotations, budget.StageBypassClaimAnnotation)
	project.Annotations["tideproject.k8s/bypass-budget"] = "true"
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	ready := false
	r.Deps.EndpointAdmission = &podjob.EndpointAdmission{Reader: k8sClient, ReadyForDispatch: func() bool { return ready }}
	fault := &stageDispatchLostCreate{Client: k8sClient, lost: errors.New("lost composed Job create response")}
	r.Client = fault
	defer func() { r.Client = k8sClient }()
	r.SharedPVCName = pvc
	r.PlannerDispatchEnabled = true
	defer func() { r.PlannerDispatchEnabled = false }()
	reconcileDispatch := func() (*tidev1.Stage, *batchv1.Job, error) {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		if err != nil {
			return nil, nil, err
		}
		var current tidev1.Stage
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
			return nil, nil, err
		}
		var job batchv1.Job
		if err := k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: current.Status.PlannerExecution.JobName}, &job); err != nil {
			return nil, nil, err
		}
		return &current, &job, nil
	}
	_, _, err := reconcileDispatch()
	Expect(err).To(HaveOccurred())
	Expect(fault.calls).To(Equal(0))
	ready = true
	_, _, err = reconcileDispatch()
	Expect(errors.Is(err, fault.lost)).To(BeTrue(), "composed dispatch error: %v", err)
	var retained batchv1.Job
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Status.PlannerExecution.JobName}, &retained)).To(Succeed())
	defer func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &retained, client.PropagationPolicy(metav1.DeletePropagationBackground), client.Preconditions{UID: &retained.UID}))).To(Succeed())
	}()
	Expect(*retained.Spec.Suspend).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Annotations["tideproject.k8s/bypass-budget"]).To(BeEmpty())
	Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(Equal(string(project.UID) + "/" + string(scope.UID) + "/" + scope.Status.PlannerExecution.ID))
	var workspace corev1.PersistentVolumeClaim
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: pvc}, &workspace)).To(Succeed())
	Expect(retained.Annotations[stageJobWorkspaceAnnotation]).To(Equal(string(workspace.UID)))
	workspace.Status.Phase = corev1.ClaimLost
	Expect(k8sClient.Status().Update(ctx, &workspace)).To(Succeed())
	_, _, err = reconcileDispatch()
	Expect(err).To(HaveOccurred(), "unavailable workspace must prevent activation")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&retained), &retained)).To(Succeed())
	Expect(*retained.Spec.Suspend).To(BeTrue())
	Expect(fault.calls).To(Equal(1))
	workspace.Status.Phase = corev1.ClaimBound
	Expect(k8sClient.Status().Update(ctx, &workspace)).To(Succeed())
	fault.loseBinding = true
	_, _, err = reconcileDispatch()
	Expect(errors.Is(err, errStageBindingLostResponse)).To(BeTrue(), "binding response loss: %v", err)
	var committed tidev1.Stage
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), &committed)).To(Succeed())
	Expect(committed.Status.PlannerExecution.JobUID).To(Equal(string(retained.UID)))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&retained), &retained)).To(Succeed())
	Expect(*retained.Spec.Suspend).To(BeTrue(), "failed binding response must not activate the Job")
	fault.loseActivation = true
	_, _, err = reconcileDispatch()
	Expect(errors.Is(err, errStageActivationLostResponse)).To(BeTrue(), "activation response loss: %v", err)
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&retained), &retained)).To(Succeed())
	Expect(*retained.Spec.Suspend).To(BeFalse(), "activation was committed before response loss")
	Expect(retained.Annotations[stageJobActivatedAnnotation]).To(Equal(string(retained.UID)))
	activationVersion := retained.ResourceVersion
	bound, started, err := reconcileDispatch()
	Expect(err).NotTo(HaveOccurred())
	Expect(started.UID).To(Equal(retained.UID))
	Expect(started.ResourceVersion).To(Equal(activationVersion), "lost activation recovery must be observational")
	Expect(*started.Spec.Suspend).To(BeFalse())
	Expect(bound.Status.PlannerExecution.JobUID).To(Equal(string(retained.UID)))
	Expect(started.Annotations[stageJobActivatedAnnotation]).To(Equal(string(retained.UID)))
	key := r.Deps.SigningKey
	r.Deps.SigningKey = nil
	defer func() { r.Deps.SigningKey = key }()
	observed, actual, err := reconcileDispatch()
	Expect(err).NotTo(HaveOccurred(), "activated recovery must not rebuild credentials")
	Expect(observed.ResourceVersion).To(Equal(bound.ResourceVersion))
	Expect(actual.ResourceVersion).To(Equal(started.ResourceVersion))
	Expect(fault.calls).To(Equal(1))
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(observed.UID), AttemptID: observed.Status.PlannerExecution.ID, ExitCode: 0, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Result: "fixture planner finished", Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
	fixture, err := os.ReadFile("../../pkg/dispatch/testdata/stage_planner_envelope.json")
	Expect(err).NotTo(HaveOccurred())
	var proposed dispatch.EnvelopeOut
	Expect(json.Unmarshal(fixture, &proposed)).To(Succeed())
	// Add a dependent Task without changing the shared single-child wire fixture.
	var wire map[string]json.RawMessage
	Expect(json.Unmarshal(proposed.StageProposal, &wire)).To(Succeed())
	var manifest stageadmission.ChildManifest[stageadmission.TaskProposal]
	Expect(json.Unmarshal(wire["manifest"], &manifest)).To(Succeed())
	manifest.Children[0].Spec.Verification.GateCommand = "test -f out.txt"
	manifest.Children = append(manifest.Children, stageadmission.ManifestChild[stageadmission.TaskProposal]{ChildKey: "check", Spec: &stageadmission.TaskProposal{PromptPath: "prompts/check.md", FilesTouched: []string{"check.txt"}, DeclaredOutputPaths: []string{"check.txt"}, ExecutionDependencies: []stageadmission.ProposalPrerequisite{{ChildKey: "work", Evidence: "accepted"}}}})
	manifest.Children[1].Spec.Verification.GateCommand = "test -f check.txt"
	if scenario == "missing Task acceptance contract" {
		manifest.Children[1].Spec.Verification.GateCommand = ""
	}
	if scenario == "Task executor failed" {
		manifest.Children = append(manifest.Children, stageadmission.ManifestChild[stageadmission.TaskProposal]{ChildKey: "apart", Spec: &stageadmission.TaskProposal{PromptPath: "prompts/apart.md", FilesTouched: []string{"apart.txt"}, DeclaredOutputPaths: []string{"apart.txt"}}})
		manifest.Children[2].Spec.Verification.GateCommand = "test -f apart.txt"
	}
	proposedChildren := len(manifest.Children)
	wire["manifest"], err = json.Marshal(manifest)
	Expect(err).NotTo(HaveOccurred())
	var prompts map[string]string
	Expect(json.Unmarshal(wire["taskPrompts"], &prompts)).To(Succeed())
	prompts["prompts/check.md"] = "Check the produced output"
	if scenario == "Task executor failed" {
		prompts["prompts/apart.md"] = "Produce unrelated output"
	}
	wire["taskPrompts"], err = json.Marshal(prompts)
	Expect(err).NotTo(HaveOccurred())
	taskProposal, err := json.Marshal(wire)
	Expect(err).NotTo(HaveOccurred())
	nested := scenario == "nested stages" || nestedReplanScenario(scenario)
	if nested {
		nestedManifest := stageadmission.ChildManifest[stageadmission.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stageadmission.ManifestChild[stageadmission.StageProposal]{
			{ChildKey: "work", Spec: &stageadmission.StageProposal{Title: "Build", Goal: "Produce the requested output"}},
			{ChildKey: "check", Spec: &stageadmission.StageProposal{Title: "Check", Goal: "Check the output", PlanningPrerequisites: []stageadmission.ProposalPrerequisite{{ChildKey: "work", Evidence: "plan"}}, ExecutionDependencies: []stageadmission.ProposalPrerequisite{{ChildKey: "work", Evidence: "accepted"}}}},
			{ChildKey: "apart", Spec: &stageadmission.StageProposal{Title: "Document", Goal: "Describe the unrelated part"}},
		}}
		if scenario == nestedCorrectionScenario {
			accepted := []stageadmission.ProposalPrerequisite{{ChildKey: "work", Evidence: "accepted"}}
			nestedManifest.Children[1].Spec.PlanningPrerequisites, nestedManifest.Children[1].Spec.ExecutionDependencies = accepted, accepted
			accepted = append(slices.Clone(accepted), stageadmission.ProposalPrerequisite{ChildKey: "check", Evidence: "accepted"})
			nestedManifest.Children[2].Spec.PlanningPrerequisites, nestedManifest.Children[2].Spec.ExecutionDependencies = accepted, accepted
		}
		proposedChildren = len(nestedManifest.Children)
		wire["manifest"], err = json.Marshal(nestedManifest)
		Expect(err).NotTo(HaveOccurred())
		delete(wire, "taskPrompts")
	}
	noWork := stageRepairScenario(scenario) || scenario == "no work" || scenario == "invalid no-work evidence"
	if noWork {
		setNoWorkProposal(wire, project, scenario)
	}
	out.StageProposal, err = json.Marshal(wire)
	Expect(err).NotTo(HaveOccurred())
	outputPath := filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", string(observed.UID)+"-"+observed.Status.PlannerExecution.ID, "out.json")
	Expect(os.MkdirAll(filepath.Dir(outputPath), 0755)).To(Succeed())
	raw, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	if scenario == "terminal invalid output" {
		raw = []byte(`{"usage":null}`)
	}
	if scenario != "terminal missing output" {
		Expect(os.WriteFile(outputPath, raw, 0644)).To(Succeed())
	}
	_, err = r.recoverStagePlannerOutput(ctx, observed)
	Expect(err).To(HaveOccurred(), "saved output cannot settle a still-active Job")
	finished := metav1.NewTime(time.Now().UTC())
	actual.Status.StartTime = observed.Status.PlannerExecution.DispatchStartedAt.DeepCopy()
	actual.Status.CompletionTime = &finished
	actual.Status.Succeeded = 1
	actual.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, actual)).To(Succeed())
	originalReader := r.APIReader
	r.APIReader = stagePlannerActiveRead{Reader: originalReader}
	_, err = r.recoverStagePlannerOutput(ctx, observed)
	Expect(err).To(HaveOccurred(), "terminal condition cannot settle an active planner Job")
	var held tidev1.Stage
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), &held)).To(Succeed())
	Expect(held.Status.PlannerExecution.Output).To(BeNil(), "active Job must not publish terminal output")
	Expect(held.Status.PlannerExecution.Settled).To(BeFalse(), "active Job must not advance accounting")
	r.APIReader = originalReader
	lostStatus := errors.New("lost terminal output status response")
	r.Client = &stageBindFaultClient{Client: k8sClient, target: 1, after: true, failure: lostStatus}
	_, err = r.recoverStagePlannerOutput(ctx, observed)
	Expect(errors.Is(err, lostStatus)).To(BeTrue(), "output recovery error: %v", err)
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
	repo, err := r.stageRepository(observed)
	Expect(err).NotTo(HaveOccurred())
	ref, _, err := stageadmission.RecoverPlannerOutput(ctx, repo, observed)
	Expect(err).NotTo(HaveOccurred())
	Expect(observed.Status.PlannerExecution.Output).To(Equal(ref))
	removeErr := os.Remove(outputPath)
	Expect(removeErr == nil || os.IsNotExist(removeErr)).To(BeTrue(), "runtime file removal failed: %v", removeErr)
	Expect(observed.Status.PlannerExecution.Settled).To(BeFalse())
	r.Client = fault
	Expect(k8sClient.Delete(ctx, actual, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	if noWork {
		assertStageNoWorkPublication(ctx, r, observed, project, fault, scenario != "invalid no-work evidence")
		if stageRepairScenario(scenario) {
			r.Deps.SigningKey = key
			r.Client = k8sClient
			assertStageRepairAPI(ctx, r, observed, project, scenario)
		}
		return
	}
	if scenario == stagePlanSentBackScenario {
		r.Deps.SigningKey = key
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		assertStagePlanSentBackAPI(ctx, r, observed, project)
		return
	}
	if scenario == nestedPlanSentBackScenario {
		r.Deps.SigningKey = key
		assertNestedPlanSentBackAPI(ctx, r, observed, project, taskProposal)
		return
	}
	if scenario == nestedCorrectionScenario {
		r.Deps.SigningKey = key
		assertNestedCorrectionAPI(ctx, r, observed, project, taskProposal)
		return
	}
	if scenario == nestedRecoveryScenario {
		r.Deps.SigningKey = key
		assertNestedRecoveryAPI(ctx, r, observed, project, taskProposal)
		return
	}
	if scenario == "missing Task acceptance contract" {
		assertStageTaskContractPublicationHeld(ctx, r, observed, project, fault)
		return
	}
	validProposal := scenario != "terminal missing output" && scenario != "terminal invalid output"
	if validProposal {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		if !nested {
			taskModel := project.Spec.Subagent.Levels.Task.Model
			project.Spec.Subagent.Levels.Task.Model = ""
			Expect(k8sClient.Update(ctx, project)).To(Succeed())
			expectPlanRefused(ctx, r, observed, "task provider: ")
			Expect(observed.Status.PlannerExecution.Settled).To(BeTrue(), "publication hold must not block accounting")
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			project.Spec.Subagent.Levels.Task.Model = taskModel
			Expect(k8sClient.Update(ctx, project)).To(Succeed())
		}
		fault.losePlan = true
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(errors.Is(err, errStagePlanLostResponse)).To(BeTrue(), "publication should expose lost response: %v", err)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
		Expect(observed.Spec.Plan).NotTo(BeNil())
	}
	if validProposal {
		fault.loseChild = true
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(errors.Is(err, errStageChildLostResponse)).To(BeTrue(), "materialization should expose lost response: %v", err)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
	}
	if validProposal {
		fault.loseDependencies = true
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(errors.Is(err, errStageDependencyLostResponse)).To(BeTrue(), "dependency finalization should expose lost response: %v", err)
		Expect(fault.childCreates).To(Equal(proposedChildren))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
		Expect(observed.Status.AdmittedRevision).To(BeNil())
	}
	var sealed *tidev1.StageAdmissionRecord
	if validProposal {
		if nested {
			assertPendingNestedStages(ctx, r, observed, fault, proposedChildren, nil)
		} else {
			assertStageTasksPending(ctx, r, observed, proposedChildren)
		}
		fault.loseSeal = true
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(errors.Is(err, errStageSealLostResponse)).To(BeTrue(), "seal publication should expose lost response: %v", err)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
		Expect(observed.Status.AdmittedRevision).NotTo(BeNil())
		sealed = observed.Status.AdmittedRevision.DeepCopy()
	}
	for range 2 {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
	}
	wantState, wantCents, wantUnknown := stageExecutionCompleted, int64(37), int64(0)
	if scenario == "terminal missing output" || scenario == "terminal invalid output" {
		wantState, wantCents, wantUnknown = stageExecutionFailed, 250, 1
		expectPlannerFailureParked(ctx, r, observed, "tide retry-planner stage/")
	}
	Expect(observed.Status.PlannerExecution.State).To(Equal(wantState))
	Expect(observed.Status.PlannerExecution.Settled).To(BeTrue())
	Expect(observed.Status.PlannerExecution.SettledCostCents).To(Equal(new(wantCents)))
	_, plannerArchive, archiveErr := stageadmission.ReadPlannerExecutionSettlement(ctx, repo, observed)
	Expect(archiveErr).NotTo(HaveOccurred(), "normal planner completion must retain the exact charge before publication")
	Expect(plannerArchive.Execution).To(Equal(*observed.Status.PlannerExecution))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(wantCents))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(wantUnknown))
	if validProposal {
		Expect(observed.Status.AdmittedRevision).To(Equal(sealed), "recovery must preserve the original seal and timestamp")
		Expect(fault.sealWrites).To(Equal(1), "lost response retry must not republish admission")
	} else {
		Expect(observed.Status.AdmittedRevision).To(BeNil())
	}
	if wantState == stageExecutionCompleted {
		lease := projectLeaseVersion(ctx, GinkgoT(), k8sClient, project)
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(err).NotTo(HaveOccurred())
		Expect(projectLeaseVersion(ctx, GinkgoT(), k8sClient, project)).To(Equal(lease), "settled planner observation must not contend for the Project Lease")
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
		Expect(observed.Spec.Plan).NotTo(BeNil())
		Expect(observed.Status.PendingRevision).NotTo(BeNil())
		Expect(observed.Status.PendingRevision.Manifest).To(Equal(observed.Spec.Plan.ChildrenManifest))
		Expect(observed.Status.PendingRevision.Seal).To(BeEmpty())
		Expect(observed.Spec.Plan.Artifact.ExecutionID).To(Equal(observed.Status.PlannerExecution.ID))
		Expect(fault.planPatches).To(Equal(1), "lost response retry must not rewrite the plan")
		Expect(fault.childCreates).To(Equal(proposedChildren), "lost response retry must not recreate children")
		Expect(fault.dependencyUpdates).To(Equal(1), "lost response retry must not rewrite dependencies")
		if nested {
			assertPendingNestedStages(ctx, r, observed, fault, proposedChildren, func(children map[string]*tidev1.Stage) {
				r.Deps.SigningKey = key
				assertStageFailureHoldsOnlyDependents(ctx, r, project, children)
			})
		} else {
			var tasks tidev1.TaskList
			Expect(k8sClient.List(ctx, &tasks, client.InNamespace(observed.Namespace))).To(Succeed())
			matched := 0
			for n := range tasks.Items {
				task := &tasks.Items[n]
				if task.Spec.StageRef != nil && task.Spec.StageRef.UID == string(observed.UID) {
					matched++
					Expect(string(task.UID)).To(Equal(fault.childUIDs[task.Spec.StageRef.ChildKey]))
					if task.Spec.StageRef.ChildKey == "check" {
						Expect(task.Spec.ExecutionDependencies).To(HaveLen(1))
						ref := task.Spec.ExecutionDependencies[0]
						Expect(ref.Target.Kind).To(Equal("Task"))
						Expect(ref.Target.UID).To(Equal(fault.childUIDs["work"]))
						Expect(ref.Revision).To(Equal(observed.Spec.Plan.Revision))
						Expect(ref.Evidence).To(Equal("accepted"))
					} else {
						Expect(task.Spec.ExecutionDependencies).To(BeEmpty())
					}
					Expect(task.Spec.StageRef.PlanDigest).To(Equal(observed.Spec.Plan.Digest))
					Expect(task.Status.Phase).To(BeEmpty())

				}
			}
			Expect(matched).To(Equal(proposedChildren))
			if scenario == "Task hop latency" {
				assertStageTaskHopLatency(ctx, r, observed, project)
			} else if scenario == "Task dispatch" || scenario == "Task executor failed" || strings.HasPrefix(scenario, "Task repair") || scenario == "Task integration failure" || scenario == "Task verifier blocked" || scenario == "Task acceptance" || stageTaskRecheckScenario(scenario) {
				assertStageTaskNormalDispatch(ctx, r, observed, project, scenario != "Task dispatch" && scenario != "Task verifier blocked")
			} else {
				assertStageTaskAdmissionObservation(ctx, r, observed, project, scenario)
			}
			for n := range tasks.Items {
				task := &tasks.Items[n]
				if task.Spec.StageRef != nil && task.Spec.StageRef.UID == string(observed.UID) {
					Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, task))).To(Succeed())
				}
			}
		}
	} else {
		Expect(observed.Spec.Plan).To(BeNil())
	}
	Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(BeEmpty())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	if scenario == "terminal invalid output" {
		failed := observed.DeepCopy()
		original := observed.DeepCopy()
		annotations := observed.GetAnnotations()
		if annotations == nil {
			annotations = map[string]string{}
		}
		annotations["tideproject.k8s/retry-planner"] = failed.Status.PlannerExecution.ID
		observed.SetAnnotations(annotations)
		Expect(k8sClient.Patch(ctx, observed, client.MergeFrom(original))).To(Succeed())
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
		// The first attempt used this fixture's one-time budget bypass.
		// Its 250 cent charge already exceeds the synthetic 200 cent cap.
		Expect(observed.Status.PlannerExecution).To(Equal(failed.Status.PlannerExecution))
		Expect(meta.FindStatusCondition(observed.Status.Conditions, stageWaitingCondition).Reason).To(Equal("PlanningHeld"))
		project.Spec.Budget.AbsoluteCapCents = 1000
		Expect(k8sClient.Update(ctx, project)).To(Succeed())
		r.Deps.SigningKey = key
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(observed)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(observed), observed)).To(Succeed())
		next := observed.Status.PlannerExecution
		Expect(next.Attempt).To(Equal(int32(2)), "conditions: %+v", observed.Status.Conditions)
		Expect(next.ID).NotTo(Equal(failed.Status.PlannerExecution.ID))
		Expect(next.TargetRevision).To(Equal(int64(1)))
		Expect(next.Input).To(Equal(failed.Status.PlannerExecution.Input))
		Expect(next.State).To(Equal("Requested"))
		Expect(observed.Spec).To(Equal(failed.Spec))
		Expect(observed.Status.AdmittedRevision).To(BeNil())
		_, archived, err := stageadmission.ReadPlannerExecutionSettlement(ctx, repo, failed)
		Expect(err).NotTo(HaveOccurred())
		Expect(archived).To(Equal(plannerArchive))
		// The retry annotation is still present on every read. Normal
		// dispatch must create only the second Job and reserve it once.
		retry, retryJob, dispatchErr := reconcileDispatch()
		Expect(dispatchErr).NotTo(HaveOccurred())
		defer func() {
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, retryJob, client.PropagationPolicy(metav1.DeletePropagationBackground), client.Preconditions{UID: &retryJob.UID}))).To(Succeed())
		}()
		Expect(retryJob.UID).NotTo(Equal(retained.UID))
		Expect(retry.Status.PlannerExecution.ID).To(Equal(next.ID))
		Expect(*retryJob.Spec.Suspend).To(BeFalse())
		replay, sameJob, dispatchErr := reconcileDispatch()
		Expect(dispatchErr).NotTo(HaveOccurred())
		Expect(replay.Status.PlannerExecution).To(Equal(retry.Status.PlannerExecution))
		Expect(sameJob.UID).To(Equal(retryJob.UID))
		Expect(fault.calls).To(Equal(2))
		Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(Equal(int64(250)))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(wantCents))
	}
}

// Qualify the pending hold, then verify the committed nested seal before cleanup.
// admitted runs against the sealed children by child key; nil means unsealed.
func assertPendingNestedStages(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, fault *stageDispatchLostCreate, want int, admitted func(map[string]*tidev1.Stage)) {
	var children tidev1.StageList
	Expect(k8sClient.List(ctx, &children, client.InNamespace(parent.Namespace))).To(Succeed())
	matched := map[string]*tidev1.Stage{}
	for n := range children.Items {
		child := &children.Items[n]
		if child.Spec.ParentRef.UID != string(parent.UID) {
			continue
		}
		matched[child.Spec.ParentAdmission.ChildKey] = child
		Expect(string(child.UID)).To(Equal(fault.childUIDs[child.Spec.ParentAdmission.ChildKey]))
		Expect(child.Spec.ParentAdmission.PlanDigest).To(Equal(parent.Spec.Plan.Digest))
		Expect(child.Spec.Plan).To(BeNil())
		if child.Spec.ParentAdmission.ChildKey == "check" {
			Expect(child.Spec.PlanningPrerequisites).To(HaveLen(1))
			Expect(child.Spec.ExecutionDependencies).To(HaveLen(1))
			for _, ref := range []tidev1.StagePrerequisite{child.Spec.PlanningPrerequisites[0], child.Spec.ExecutionDependencies[0]} {
				Expect(ref.Target.Kind).To(Equal("Stage"))
				Expect(ref.Target.UID).To(Equal(fault.childUIDs["work"]))
				Expect(ref.Revision).To(Equal(int64(1)), "unplanned nested Stage pins its first plan revision")
			}
			Expect(child.Spec.PlanningPrerequisites[0].Evidence).To(Equal("plan"))
			Expect(child.Spec.ExecutionDependencies[0].Evidence).To(Equal("accepted"))
		} else {
			Expect(child.Spec.PlanningPrerequisites).To(BeEmpty())
			Expect(child.Spec.ExecutionDependencies).To(BeEmpty())
		}
		if admitted != nil {
			Expect(r.verifyContainingAdmission(ctx, child)).To(Succeed())
		} else {
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(child)}
			_, err := r.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, request.NamespacedName, child)).To(Succeed())
			Expect(meta.IsStatusConditionFalse(child.Status.Conditions, "ContainingAdmissionReady")).To(BeTrue())
			Expect(child.Status.PlannerExecution).To(BeNil())
		}
	}
	Expect(matched).To(HaveLen(want))
	Expect(fault.calls).To(Equal(1), "pending children must not create planner Jobs")
	if admitted != nil {
		admitted(matched)
		for _, child := range matched {
			Expect(k8sClient.Delete(ctx, child)).To(Succeed())
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(child)})
			Expect(err).NotTo(HaveOccurred())
		}
	}
}

// A planner runs once, so a failed one leaves its Stage waiting on a person. Live
// r2-h2-q4-q4-python reported "planner dispatch is pending" after its planner
// had failed; the Stage must say that it failed, why, and what replaces it.
func expectPlannerFailureParked(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, replacement string) {
	GinkgoHelper()
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	_, out, err := stageadmission.RecoverPlannerOutput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	Expect(out.Reason).NotTo(BeEmpty())
	version := scope.ResourceVersion
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
	Expect(err).NotTo(HaveOccurred())
	Expect(result.RequeueAfter).To(Equal(parkedBackstop))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	Expect(scope.ResourceVersion).To(Equal(version), "an unchanged failure was written again")
	ready, waiting := meta.FindStatusCondition(scope.Status.Conditions, "Ready"), meta.FindStatusCondition(scope.Status.Conditions, stageWaitingCondition)
	Expect(ready).NotTo(BeNil())
	Expect(ready.Reason).To(Equal(stagePlannerFailedReason))
	Expect(ready.Message).To(And(ContainSubstring(scope.Status.PlannerExecution.ID), ContainSubstring(out.Reason), ContainSubstring(replacement)))
	Expect(waiting).NotTo(BeNil())
	Expect(waiting.Status).To(Equal(metav1.ConditionTrue))
	Expect(waiting.Reason).To(Equal(ready.Reason))
	supplied := scope.DeepCopy()
	supplied.Spec.Plan = &tidev1.StagePlanBinding{Revision: scope.Status.PlannerExecution.TargetRevision}
	Expect(stagePlannerFailed(supplied)).To(BeFalse(), "a supplied plan replaces the failed attempt")
}

// A Stage whose planner Job fails holds the Stage that depends on it. An
// independent sibling under the same parent still starts its own planner Job.
func assertStageFailureHoldsOnlyDependents(ctx context.Context, r *StageReconciler, project *tidev1.Project, children map[string]*tidev1.Stage) {
	GinkgoHelper()
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	project.Spec.Budget.AbsoluteCapCents = 10000
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	reconcile := func(child *tidev1.Stage) {
		GinkgoHelper()
		for range 3 {
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(child)})
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(child), child)).To(Succeed())
		}
	}
	// Each planner Job must start before it can fail without output.
	startAndFail := func(child *tidev1.Stage) {
		GinkgoHelper()
		reconcile(child)
		Expect(child.Status.PlannerExecution).NotTo(BeNil(), "Stage %s must plan: %+v", child.Spec.ParentAdmission.ChildKey, child.Status.Conditions)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: child.Namespace, Name: child.Status.PlannerExecution.JobName}, &job)).To(Succeed())
		Expect(job.Annotations[stageJobActivatedAnnotation]).To(Equal(string(job.UID)))
		failStageTaskJobFixture(&job, child.Status.PlannerExecution.DispatchStartedAt, metav1.NewTime(time.Now().UTC().Truncate(time.Second)))
		reconcile(child)
		Expect(child.Status.PlannerExecution.State).To(Equal(stageExecutionFailed))
		Expect(child.Status.PlannerExecution.Settled).To(BeTrue())
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	}
	startAndFail(children["work"])
	reconcile(children["check"])
	Expect(children["check"].Status.PlannerExecution).To(BeNil(), "a dependent Stage must hold after its prerequisite fails")
	startAndFail(children["apart"])
}

// Observe the seal published by normal reconciliation; Task execution remains held.
func assertStageTaskAdmissionObservation(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, project *tidev1.Project, completionScenario string) {
	tr := &TaskReconciler{Client: k8sClient, StageWorkspaceRoot: r.WorkspaceRoot, Deps: TaskReconcilerDeps{CompletionReader: k8sClient}}
	var all tidev1.TaskList
	Expect(k8sClient.List(ctx, &all, client.InNamespace(parent.Namespace))).To(Succeed())
	var children []*tidev1.Task
	var bindings []stageadmission.ChildBinding
	for n := range all.Items {
		task := &all.Items[n]
		if task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(parent.UID) {
			continue
		}
		children = append(children, task)
		bindings = append(bindings, stageadmission.ChildBinding{ChildKey: task.Spec.StageRef.ChildKey, Scope: tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, Revision: task.Spec.StageRef.Revision})
	}
	Expect(children).To(HaveLen(2))
	// The storage/completion fixture prepares the independent child. Hash-derived
	// names do not have workflow order, and a dependent child must remain held.
	if len(children[0].Spec.ExecutionDependencies) != 0 {
		children[0], children[1] = children[1], children[0]
	}
	Expect(children[0].Spec.ExecutionDependencies).To(BeEmpty())
	observe := func(task *tidev1.Task, admitted bool) {
		request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
		_, err := tr.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ContainingAdmissionReady")).To(Equal(admitted))
		Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue())
		Expect(task.Status.Phase).To(BeEmpty())
	}
	repo, err := r.stageRepository(parent)
	Expect(err).NotTo(HaveOccurred())
	raw, err := stageadmission.ReadGitManifest(ctx, repo, parent.Spec.Plan.ChildrenManifest, project.Spec.StageLimits)
	Expect(err).NotTo(HaveOccurred())
	manifest, err := stageadmission.DecodeTaskProposalsWithLimits(raw, project.Spec.StageLimits, func(*stageadmission.TaskProposal) error { return nil })
	Expect(err).NotTo(HaveOccurred())
	seal, err := stageadmission.MaterializationSeal(parent.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, parent.Status.PendingRevision.Key, manifest, bindings)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), parent)).To(Succeed())
	Expect(parent.Status.AdmittedRevision).NotTo(BeNil())
	Expect(parent.Status.AdmittedRevision.Seal).To(Equal(seal))
	parentVersion := parent.ResourceVersion
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(parent)})
	Expect(err).NotTo(HaveOccurred(), "admitted revision must recover without pending child writes")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), parent)).To(Succeed())
	Expect(parent.ResourceVersion).To(Equal(parentVersion), "admitted recovery must preserve the original record")
	for _, task := range children {
		observe(task, true)
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ContainingApprovalReady")).To(BeTrue())
	}
	version := children[0].ResourceVersion
	observe(children[0], true)
	Expect(children[0].ResourceVersion).To(Equal(version), "unchanged admission observation must not rewrite status")
	assertStageTaskExecutionStorage(ctx, r, children[0], project)
	assertStageTaskCapacityObservation(ctx, parent, children, tr)
	assertStageTaskHoldObservation(ctx, project, parent, children[0], tr)
	assertStageTaskApprovalTransitions(ctx, parent, children[0], observe)
	children[1].Spec.SharedContext = "changed sibling content"
	Expect(k8sClient.Update(ctx, children[1])).To(Succeed())
	observe(children[0], false)
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(parent)})
	Expect(err).To(HaveOccurred(), "admitted recovery must reject changed sibling content")
	var jobs batchv1.JobList
	Expect(k8sClient.List(ctx, &jobs, client.InNamespace(parent.Namespace))).To(Succeed())
	for n := range jobs.Items {
		for _, task := range children {
			Expect(metav1.IsControlledBy(&jobs.Items[n], task)).To(BeFalse())
		}
	}
	assertStageTaskCompletionReconcile(ctx, r, children[0], project, completionScenario)
}

func assertStageTaskApprovalTransitions(ctx context.Context, parent *tidev1.Stage, task *tidev1.Task, observe func(*tidev1.Task, bool)) {
	original := parent.Spec.Policy.DeepCopy()
	if parent.Spec.Policy == nil {
		parent.Spec.Policy = &tidev1.StagePolicy{}
	}
	parent.Spec.Policy.Approval = &tidev1.StageApprovalPolicy{Mode: new("required")}
	Expect(k8sClient.Update(ctx, parent)).To(Succeed())
	observe(task, false) // The changed policy also invalidates the retained seal.
	Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "ContainingApprovalReady")).To(BeTrue())
	ancestry, err := stageadmission.ReadTaskAncestry(ctx, k8sClient, task)
	Expect(err).NotTo(HaveOccurred())
	digest, err := stageadmission.PolicyDigest(stageadmission.ResolvePolicy(ancestry.PolicyLayers()...))
	Expect(err).NotTo(HaveOccurred())
	parent.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: parent.Spec.ProjectRef.UID, StageUID: string(parent.UID), Key: tidev1.StageRevisionKey{Revision: parent.Spec.Plan.Revision, PlanDigest: parent.Spec.Plan.Digest}, ArtifactHash: parent.Spec.Plan.Artifact.SHA256, EffectivePolicyDigest: digest, ApprovedAt: metav1.Now(), Actor: "fixture-operator"}
	Expect(k8sClient.Status().Update(ctx, parent)).To(Succeed())
	observe(task, false)
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ContainingApprovalReady")).To(BeTrue())
	parent.Status.Approval.Key.Revision++
	Expect(k8sClient.Status().Update(ctx, parent)).To(Succeed())
	observe(task, false)
	Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "ContainingApprovalReady")).To(BeTrue())
	parent.Spec.Policy = original
	Expect(k8sClient.Update(ctx, parent)).To(Succeed())
	observe(task, true)
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ContainingApprovalReady")).To(BeTrue(), "automatic policy ignores historical approval")
}

func assertStageTasksPending(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, want int) {
	tr := &TaskReconciler{Client: k8sClient, StageWorkspaceRoot: r.WorkspaceRoot, Deps: TaskReconcilerDeps{CompletionReader: k8sClient}}
	// Dispatch of a Task whose parent has not sealed its revision holds without
	// the Project Lease. Siblings that took it to learn this re-took it on every
	// release and starved the parent's seal publication for minutes.
	dispatching := &TaskReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), StageWorkspaceRoot: r.WorkspaceRoot, SharedPVCName: r.SharedPVCName, StageTaskDispatchEnabled: true,
		Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 250, SigningKey: []byte(strings.Repeat("k", 32)), CredproxyImage: "proxy:fixture", TidePushImage: "push:fixture",
			HelmProviderDefaults: ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64)},
			EndpointAdmission:    &podjob.EndpointAdmission{Reader: k8sClient, ExecutorCapacity: 4096, ReadyForDispatch: func() bool { return true }},
		},
	}
	var project tidev1.Project
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: parent.Namespace, Name: parent.Spec.ProjectRef.Name}, &project)).To(Succeed())
	leaseVersion := projectLeaseVersion(ctx, GinkgoT(), k8sClient, &project)
	acquisitions := stageadmission.AdmissionLeaseAcquisitionsTotal.WithLabelValues("task-dispatch")
	acquired := testutil.ToFloat64(acquisitions)
	var tasks tidev1.TaskList
	Expect(k8sClient.List(ctx, &tasks, client.InNamespace(parent.Namespace))).To(Succeed())
	matched := 0
	for n := range tasks.Items {
		task := &tasks.Items[n]
		if task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(parent.UID) {
			continue
		}
		matched++
		request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
		_, err := tr.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
		Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "ContainingAdmissionReady")).To(BeTrue())
		Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue())
		Expect(task.Status.Phase).To(BeEmpty())
		result, err := dispatching.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred(), "an unsealed parent must hold dispatch without an error retry")
		Expect(result.RequeueAfter).To(Equal(30 * time.Second))
		Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
		waiting := meta.FindStatusCondition(task.Status.Conditions, stageWaitingCondition)
		Expect(waiting).NotTo(BeNil(), "an unsealed parent hold must be visible on the Task")
		Expect(waiting.Reason).To(Equal("ParentRevisionUnsealed"))
		Expect(task.Status.StageExecution).To(BeNil())
	}
	Expect(matched).To(Equal(want))
	Expect(projectLeaseVersion(ctx, GinkgoT(), k8sClient, &project)).To(Equal(leaseVersion), "a Task of an unsealed parent claimed the Project Lease")
	Expect(testutil.ToFloat64(acquisitions)).To(Equal(acquired), "a Task of an unsealed parent acquired the Project Lease")
}

func assertStageNoWorkPublication(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, project *tidev1.Project, fault *stageDispatchLostCreate, valid bool) {
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(parent)}
	fault.losePlan = true
	_, err := r.Reconcile(ctx, request)
	if valid {
		Expect(errors.Is(err, errStagePlanLostResponse)).To(BeTrue(), "%v", err)
	} else {
		Expect(err).To(HaveOccurred())
	}
	Expect(k8sClient.Get(ctx, request.NamespacedName, parent)).To(Succeed())
	if valid {
		fault.loseSeal = true
		_, err = r.Reconcile(ctx, request)
		Expect(errors.Is(err, errStageSealLostResponse)).To(BeTrue(), "%v", err)
		Expect(k8sClient.Get(ctx, request.NamespacedName, parent)).To(Succeed())
		Expect(parent.Status.AdmittedRevision).NotTo(BeNil())
		record := parent.Status.AdmittedRevision.DeepCopy()
		// Initial outcome observation changes conditions, never this exact seal.
		// Subsequent observations must preserve both the seal and object version.
		_, err = r.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, request.NamespacedName, parent)).To(Succeed())
		Expect(parent.Status.AdmittedRevision).To(Equal(record))
		condition := meta.FindStatusCondition(parent.Status.Conditions, "OutcomeIntentReady")
		Expect(condition).NotTo(BeNil())
		Expect(condition.Reason).To(Equal("OutcomeDispatchDisabled"))
		version := parent.ResourceVersion
		for range 2 {
			_, err = r.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, request.NamespacedName, parent)).To(Succeed())
			Expect(parent.Status.AdmittedRevision).To(Equal(record))
			Expect(parent.ResourceVersion).To(Equal(version))
		}
		Expect(parent.Spec.Plan.NoWork).NotTo(BeNil())
		Expect(fault.sealWrites).To(Equal(1))
	} else {
		Expect(parent.Spec.Plan).To(BeNil())
		Expect(parent.Status.PendingRevision).To(BeNil())
		Expect(parent.Status.AdmittedRevision).To(BeNil())
	}
	Expect(fault.childCreates).To(BeZero())
	Expect(fault.dependencyUpdates).To(BeZero())
	Expect(fault.calls).To(Equal(1))
	Expect(meta.IsStatusConditionTrue(parent.Status.Conditions, "Ready")).To(BeFalse())
	Expect(meta.IsStatusConditionTrue(parent.Status.Conditions, "AcceptanceReady")).To(BeFalse())
	Expect(parent.Status.PlannerExecution.Settled).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(37)))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(BeEmpty())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
}

func assertPlanningRoundAPI(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, pvc, repoPath, scenario string) {
	r.Deps.Reservations = budget.NewReservationStore()
	r.Deps.ReserveEstimateCents = 250
	r.Deps.GenerateFilterDefaults = map[string]dispatch.GenerateFilterLevelDefault{stagePlannerLevel: {Enabled: true, N: 2}}
	r.Deps.VerifierImage = "example.invalid/verifier@sha256:" + strings.Repeat("b", 64)
	if *project.Spec.StageDefaults.Planning.Strategy == "tournament" {
		panel := &dispatch.VerifyPanel{K: 2, Seats: []dispatch.VerifyPanelSeat{{Lens: "scope"}, {Lens: "risk"}}, Reduce: dispatch.VerifyPanelReduce{Strategy: dispatch.ReducePanelStrategyDominance, MinSuccess: 2}}
		r.Deps.TournamentDefaults = map[string]dispatch.TournamentLevelDefault{stagePlannerLevel: {Enabled: true, N: 2, Panel: panel}}
	}
	r.SharedPVCName = pvc
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
	refresh := func() {
		Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	}
	_, err := r.Reconcile(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	refresh()
	Expect(scope.Status.PlannerExecution).NotTo(BeNil(), "configured round was held: %v", scope.Status.Conditions)
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	Expect(input.Round).NotTo(BeNil())
	reserved, err := r.reserveStagePlannerIntent(ctx, scope)
	Expect(err).NotTo(HaveOccurred())
	assertStagePlannerJobContract(r, reserved, project, input, pvc, repoPath)
	signing := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: stageSigningSecret, Namespace: project.Namespace}, Data: map[string][]byte{stageSigningKey: r.Deps.SigningKey}}
	provider := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: project.Spec.ProviderSecretRef, Namespace: project.Namespace}, Data: map[string][]byte{"ANTHROPIC_API_KEY": []byte("fixture-value")}}
	for _, secret := range []*corev1.Secret{signing, provider} {
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		defer func() { Expect(k8sClient.Delete(ctx, secret)).To(Succeed()) }()
	}
	r.Deps.EndpointAdmission = &podjob.EndpointAdmission{Reader: k8sClient, ReadyForDispatch: func() bool { return true }}
	r.PlannerDispatchEnabled = true
	runPlanningSlots(ctx, r, scope, project, repairRoundScenario(scenario))
	if repairRoundScenario(scenario) {
		assertStageRepairAPI(ctx, r, scope, project, scenario)
	}
	if scenario == filterPlanSentBackScenario {
		assertPlanningRoundSentBackAPI(ctx, r, scope, project)
	}
}

func runPlanningSlots(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, noWork bool) {
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
	refresh := func() {
		Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	}
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	tournament := *project.Spec.StageDefaults.Planning.Strategy == "tournament"
	roles := []string{"planner", "planner", "verifier", "verifier"}
	seats := 1
	if tournament {
		seats = 2
		roles = append(roles, "verifier", "verifier", "planner")
	}
	first := int32(1)
	if scope.Spec.Plan != nil {
		first += int32(len(roles))
	}
	prior := scope.Spec.Plan.DeepCopy()
	sentBack := stageadmission.PlanChangesPending(scope)
	repairing := prior != nil && !sentBack
	initial := project.Status.Budget.CostSpentCents
	ids := make([]string, 0, len(roles))
	for i, role := range roles {
		refresh()
		Expect(scope.Spec.Plan).To(Equal(prior))
		e := scope.Status.PlannerExecution
		Expect(e.Attempt).To(Equal(first + int32(i)))
		if prior != nil {
			in, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
			Expect(err).NotTo(HaveOccurred())
			if sentBack {
				Expect(stageadmission.AnswersPlanChanges(scope, in)).To(BeTrue())
				Expect(in.Changes.Refused.Output.ExecutionID).To(Equal(prior.Artifact.ExecutionID))
			} else {
				Expect(in.Repair).NotTo(BeNil())
				Expect(in.Repair.Outcome).To(Equal(*scope.Status.VerificationExecution.Output))
			}
			Expect(in.Round.Prior).To(HaveLen(i))
			for j, id := range in.Round.Prior {
				Expect(id).To(Equal(ids[j]))
			}
		}
		Expect(ids).NotTo(ContainElement(e.ID))
		ids = append(ids, e.ID)
		if tournament && i == 2 {
			// Restart with dispatch disabled after recording the first review
			// intent. It must never be rebuilt as another author.
			held := *r
			held.PlannerDispatchEnabled = false
			_, err = held.Reconcile(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			refresh()
			Expect(scope.Status.PlannerExecution).To(Equal(e))
			Expect(scope.Status.PlannerExecution.JobUID).To(BeEmpty())
			Expect(project.Status.Budget.CostSpentCents).To(Equal(initial + 74))
		}
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		refresh()
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)).To(Succeed())
		Expect(job.Spec.Suspend).To(Equal(new(false)))
		env, err := stageJobEnvelope(&job)
		Expect(err).NotTo(HaveOccurred())
		Expect(env.Role).To(Equal(role))
		Expect(env.AttemptID).To(Equal(e.ID))
		if role == "verifier" {
			Expect(env.Prompt).To(ContainSubstring(ids[(i-2)/seats]))
			Expect(env.Prompt).To(ContainSubstring("planningMarkdown"))
			if tournament {
				Expect(env.Prompt).To(ContainSubstring("Review lens: " + []string{"scope", "risk"}[i%2]))
			}
		} else if i > 1 {
			Expect(env.Prompt).To(ContainSubstring("Second proposal"))
			Expect(env.Prompt).NotTo(ContainSubstring("First proposal"))
		}
		finishPlanningRoundJob(ctx, r, scope, project, &job, i, seats, noWork)
		if repairing {
			// A repair first settles the Job against the failed evaluation.
			// Only the following reconcile can advance or publish its slot.
			_, err = r.Reconcile(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			refresh()
			Expect(scope.Spec.Plan).To(Equal(prior))
			Expect(scope.Status.PlannerExecution.ID).To(Equal(e.ID))
			Expect(scope.Status.PlannerExecution.Settled).To(BeTrue())
			Expect(project.Status.Budget.CostSpentCents).To(Equal(initial + int64(37*(i+1))))
		}
		if tournament && i == 5 {
			held := *r
			held.PlannerDispatchEnabled = false
			_, err = held.Reconcile(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			refresh()
			Expect(scope.Status.PlannerExecution.ID).To(Equal(e.ID))
			Expect(scope.Status.PlannerExecution.Settled).To(BeTrue())
			Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready")).To(HaveField("Reason", "StageDispatchDisabled"))
			Expect(project.Status.Budget.CostSpentCents).To(Equal(initial + 222))
		}
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		refresh()
		Expect(project.Status.Budget.CostSpentCents).To(Equal(initial + int64(37*(i+1))))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
		Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
		Expect(k8sClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	}
	Expect(scope.Status.PlannerExecution.ID).To(Equal(ids[len(ids)-1]))
	Expect(scope.Spec.Plan).NotTo(BeNil())
	producer := ids[1]
	if tournament {
		producer = ids[len(ids)-1]
	}
	Expect(scope.Spec.Plan.Artifact.ExecutionID).To(Equal(producer))
	if approval := project.Spec.StageDefaults.Approval; approval != nil && *approval.Mode == "required" {
		Expect(scope.Status.AdmittedRevision).To(BeNil())
	} else {
		Expect(scope.Status.AdmittedRevision).NotTo(BeNil())
		Expect(scope.Status.AdmittedRevision.Seal).NotTo(BeEmpty())
	}
	history, err := stageadmission.ReadSettledPlannerRound(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	Expect(history).To(HaveLen(len(roles)))
	if repairing {
		terminal := history[len(history)-1].Input
		loop, err := stageadmission.ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, terminal.Stage, terminal.Repair.LoopID)
		Expect(err).NotTo(HaveOccurred())
		Expect(loop.Members()).To(HaveLen(1 + len(roles)))
		event, err := loop.RepairPlannerEvent(scope, terminal)
		Expect(err).NotTo(HaveOccurred())
		Expect(event.Sequence).To(Equal(1 + len(roles)))
		// Neither an omitted review nor a reordered payment can authorize a replay.
		step := *terminal.Round
		forged := *terminal
		forged.Round = &step
		step.Prior = terminal.Round.Prior[:len(terminal.Round.Prior)-1]
		_, err = loop.RepairPlannerEvent(scope, &forged)
		Expect(err).To(HaveOccurred())
		step.Prior = append([]string(nil), terminal.Round.Prior...)
		step.Prior[0], step.Prior[1] = step.Prior[1], step.Prior[0]
		_, err = loop.RepairPlannerEvent(scope, &forged)
		Expect(err).To(HaveOccurred())
		wrong := scope.Spec.Plan.DeepCopy()
		wrong.Artifact.ExecutionID, wrong.ChildrenManifest.ExecutionID = ids[0], ids[0]
		Expect(stageadmission.ValidatePlanningRoundPlan(ctx, repo, scope, wrong, terminal.Policy)).NotTo(Succeed())
	}
	if tournament && prior == nil {
		rows, err := stageadmission.ReadSettledDispatches(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, len(roles))
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(len(roles)))
		Expect(rows).To(ContainElement(HaveField("Role", "reducer")))
	}
}

func finishPlanningRoundJob(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job, i, seats int, noWork bool) {
	e := scope.Status.PlannerExecution
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
	if i < 2 || i == 2+2*seats {
		fixture, err := os.ReadFile("../../pkg/dispatch/testdata/stage_planner_envelope.json")
		Expect(err).NotTo(HaveOccurred())
		var proposed dispatch.EnvelopeOut
		Expect(json.Unmarshal(fixture, &proposed)).To(Succeed())
		var wire map[string]json.RawMessage
		Expect(json.Unmarshal(proposed.StageProposal, &wire)).To(Succeed())
		var manifest stageadmission.ChildManifest[stageadmission.TaskProposal]
		Expect(json.Unmarshal(wire["manifest"], &manifest)).To(Succeed())
		manifest.Children[0].Spec.Verification.GateCommand = "test -f out.txt"
		wire["manifest"], err = json.Marshal(manifest)
		Expect(err).NotTo(HaveOccurred())
		if noWork {
			setNoWorkProposal(wire, project, "")
			if scope.Spec.Plan != nil {
				revised := scope.Spec.Plan.NoWork.DeepCopy()
				revised.Reason = "The committed children.json contains the required base repository fixture text"
				wire["noWork"], err = json.Marshal(revised)
				Expect(err).NotTo(HaveOccurred())
			}
		}
		wire["planningMarkdown"], err = json.Marshal([]string{"First proposal", "Second proposal", "Merged proposal"}[min(i, 2)])
		Expect(err).NotTo(HaveOccurred())
		out.StageProposal, err = json.Marshal(wire)
		Expect(err).NotTo(HaveOccurred())
	} else {
		out.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictBlocked}
		if i >= 2+seats || seats == 2 && i == 2 {
			out.Verdict.Verdict = dispatch.VerdictApproved
		}
	}
	outputPath := filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", string(scope.UID)+"-"+e.ID, "out.json")
	Expect(os.MkdirAll(filepath.Dir(outputPath), 0755)).To(Succeed())
	raw, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(outputPath, raw, 0644)).To(Succeed())
	finished := metav1.NewTime(out.CompletedAt)
	job.Status.StartTime = e.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime = &finished
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
}

func setNoWorkProposal(wire map[string]json.RawMessage, project *tidev1.Project, scenario string) {
	var err error
	wire["manifest"] = json.RawMessage(`{"manifestVersion":1,"childMode":"stages","children":[]}`)
	delete(wire, "taskPrompts")
	sum := sha256.Sum256([]byte("base repository fixture"))
	ref := tidev1.StageArtifactRef{Path: "children.json", Commit: project.Status.Git.BaseSHA, SHA256: hex.EncodeToString(sum[:]), SourceUID: string(project.UID)}
	if scenario == "invalid no-work evidence" {
		ref.Path = "missing-evidence.json"
	}
	wire["noWork"], err = json.Marshal(tidev1.StageNoWork{Reason: "Requested outcome already exists", EvidenceRefs: []tidev1.StageArtifactRef{ref}})
	Expect(err).NotTo(HaveOccurred())
}
