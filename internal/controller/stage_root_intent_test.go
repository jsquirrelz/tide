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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type rootIntentStatusClient struct {
	client.Client
	writer client.SubResourceWriter
}

func (c *rootIntentStatusClient) Status() client.SubResourceWriter { return c.writer }

var _ = Describe("Stage root intent through Project reconciliation", Label("envtest", "stage-root-intent"), func() {
	for _, failure := range []string{"lost response", "conflict"} {
		It("recovers "+failure+" without child admission or bootstrap Jobs", func() {
			ctx := context.Background()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "root-intent-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}},
				Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver the requested outcome", Git: &tidev1.GitConfig{RepoURL: "https://example.invalid/repo.git"}}}
			Expect(k8sClient.Create(ctx, project)).To(Succeed())
			DeferCleanup(func() {
				var leases coordinationv1.LeaseList
				Expect(k8sClient.List(ctx, &leases, client.InNamespace(project.Namespace))).To(Succeed())
				for n := range leases.Items {
					if metav1.IsControlledBy(&leases.Items[n], project) {
						Expect(k8sClient.Delete(ctx, &leases.Items[n])).To(Succeed())
					}
				}
				Expect(k8sClient.Delete(ctx, project)).To(Succeed())
			})
			root := GinkgoT().TempDir()
			repoPath := filepath.Join(root, string(project.UID), "workspace", "repo.git")
			Expect(os.MkdirAll(filepath.Dir(repoPath), 0750)).To(Succeed())
			repo, err := gogit.PlainInit(repoPath, true)
			Expect(err).NotTo(HaveOccurred())
			source, base := admissionManifestRepository(project, []byte("base repository fixture"))
			objects, err := source.Storer.IterEncodedObjects(plumbing.AnyObject)
			Expect(err).NotTo(HaveOccurred())
			Expect(objects.ForEach(func(obj plumbing.EncodedObject) error { _, err := repo.Storer.SetEncodedObject(obj); return err })).To(Succeed())
			project.Status.Git.CloneComplete = true
			project.Status.Git.BranchName = "tide/run-existing"
			project.Status.Git.BaseSHA = base.Commit
			Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
			pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: project.Name, Namespace: project.Namespace}, Spec: corev1.PersistentVolumeClaimSpec{AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}, Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}}}}
			Expect(k8sClient.Create(ctx, pvc)).To(Succeed())
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, pvc)).To(Succeed()) })
			pvc.Status.Phase = corev1.ClaimBound
			Expect(k8sClient.Status().Update(ctx, pvc)).To(Succeed())
			lost := errors.New("lost root intent status response")
			writer := &admissionStorageWriter{SubResourceWriter: k8sClient.Status()}
			if failure == "lost response" {
				writer.lost = lost
			} else {
				writer.race = true
			}
			deps := PlannerReconcilerDeps{Dispatcher: &stubDispatcher{}}
			reconciler := &ProjectReconciler{Client: &rootIntentStatusClient{Client: k8sClient, writer: writer}, SettlementReader: k8sClient, Scheme: k8sClient.Scheme(), SharedPVCName: pvc.Name, StageWorkspaceRoot: root, Deps: deps}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
			_, err = reconciler.Reconcile(ctx, request)
			if failure == "lost response" {
				Expect(errors.Is(err, lost)).To(BeTrue())
			} else {
				Expect(apierrors.IsConflict(err)).To(BeTrue())
			}
			Expect(writer.updates).To(Equal(1))
			var current tidev1.Project
			Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
			if failure == "lost response" {
				Expect(current.Status.StageRootPending).NotTo(BeNil())
			} else {
				Expect(current.Status.StageRootPending).To(BeNil())
				Expect(current.Annotations["test.tideproject.k8s/concurrent"]).To(Equal("preserved"))
			}
			restarted := &ProjectReconciler{Client: k8sClient, SettlementReader: k8sClient, Scheme: k8sClient.Scheme(), SharedPVCName: pvc.Name, StageWorkspaceRoot: root, Deps: deps}
			_, err = restarted.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
			pending := current.Status.StageRootPending.DeepCopy()
			Expect(pending).NotTo(BeNil())
			Expect(pending.Seal).To(BeEmpty())
			Expect(pending.AdmittedAt).To(BeNil())
			Expect(current.Status.StageRootAdmission).To(BeNil())
			raw, err := stageadmission.ReadGitManifest(ctx, repo, pending.Manifest, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(raw)).To(ContainSubstring(project.Spec.OutcomePrompt))
			version := current.ResourceVersion
			_, err = restarted.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
			Expect(current.Status.StageRootPending).To(Equal(pending))
			Expect(current.ResourceVersion).To(Equal(version))
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace(project.Namespace))).To(Succeed())
			for n := range jobs.Items {
				Expect(metav1.IsControlledBy(&jobs.Items[n], project)).To(BeFalse())
			}
			var stages tidev1.StageList
			Expect(k8sClient.List(ctx, &stages, client.InNamespace(project.Namespace))).To(Succeed())
			for n := range stages.Items {
				Expect(stages.Items[n].Spec.ProjectRef.UID).NotTo(Equal(string(project.UID)))
			}
		})
	}
})

var _ = Describe("Invalid explicit root through Project reconciliation", Label("envtest", "stage-root-refusal"), func() {
	children := map[string]string{
		"self dependency": `[{"childKey":"a","spec":{"title":"a","goal":"Produce a","executionDependencies":[{"childKey":"a","evidence":"accepted"}]}}]`,
		"duplicate key":   `[{"childKey":"a","spec":{"title":"a","goal":"Produce a"}},{"childKey":"a","spec":{"title":"b","goal":"Produce b"}}]`,
	}
	for scenario, want := range map[string]string{"self dependency": "child cannot depend on itself", "duplicate key": "invalid or duplicate manifest child key"} {
		It("settles a "+scenario+" as a published refusal, not an error loop", func() {
			ctx := context.Background()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "root-refusal-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}},
				Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver the requested outcome", Git: &tidev1.GitConfig{RepoURL: "https://example.invalid/repo.git"}}}
			Expect(k8sClient.Create(ctx, project)).To(Succeed())
			DeferCleanup(func() {
				var leases coordinationv1.LeaseList
				Expect(k8sClient.List(ctx, &leases, client.InNamespace(project.Namespace))).To(Succeed())
				for n := range leases.Items {
					if metav1.IsControlledBy(&leases.Items[n], project) {
						Expect(k8sClient.Delete(ctx, &leases.Items[n])).To(Succeed())
					}
				}
				Expect(k8sClient.Delete(ctx, project)).To(Succeed())
			})
			root := GinkgoT().TempDir()
			repoPath := filepath.Join(root, string(project.UID), "workspace", "repo.git")
			Expect(os.MkdirAll(filepath.Dir(repoPath), 0750)).To(Succeed())
			repo, err := gogit.PlainInit(repoPath, true)
			Expect(err).NotTo(HaveOccurred())
			source, ref := admissionManifestRepository(project, []byte(`{"manifestVersion":1,"childMode":"stages","children":`+children[scenario]+`}`))
			objects, err := source.Storer.IterEncodedObjects(plumbing.AnyObject)
			Expect(err).NotTo(HaveOccurred())
			Expect(objects.ForEach(func(obj plumbing.EncodedObject) error { _, err := repo.Storer.SetEncodedObject(obj); return err })).To(Succeed())
			project.Spec.StageRootManifest = &ref
			Expect(k8sClient.Update(ctx, project)).To(Succeed())
			project.Status.Git.CloneComplete = true
			project.Status.Git.BranchName = "tide/run-existing"
			project.Status.Git.BaseSHA = ref.Commit
			Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
			pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: project.Name, Namespace: project.Namespace}, Spec: corev1.PersistentVolumeClaimSpec{AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}, Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}}}}
			Expect(k8sClient.Create(ctx, pvc)).To(Succeed())
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, pvc)).To(Succeed()) })
			pvc.Status.Phase = corev1.ClaimBound
			Expect(k8sClient.Status().Update(ctx, pvc)).To(Succeed())
			reconciler := &ProjectReconciler{Client: k8sClient, SettlementReader: k8sClient, Scheme: k8sClient.Scheme(), SharedPVCName: pvc.Name, StageWorkspaceRoot: root, StageAdmissionEnabled: true, Deps: PlannerReconcilerDeps{Dispatcher: &stubDispatcher{}}}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
			var current tidev1.Project
			version := ""
			for range 2 {
				result, err := reconciler.Reconcile(ctx, request)
				Expect(err).NotTo(HaveOccurred())
				Expect(result.RequeueAfter).To(Equal(parkedBackstop))
				Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
				ready := meta.FindStatusCondition(current.Status.Conditions, "StageReady")
				Expect(ready).NotTo(BeNil())
				Expect(ready.Status).To(Equal(metav1.ConditionFalse))
				Expect(ready.Reason).To(Equal(stageRootRefusedReason))
				Expect(ready.Message).To(ContainSubstring(want))
				waiting := meta.FindStatusCondition(current.Status.Conditions, stageWaitingCondition)
				Expect(waiting).NotTo(BeNil())
				Expect(waiting.Reason).To(Equal(stageRootRefusedReason))
				Expect(current.Status.StageRootAdmission).To(BeNil())
				Expect(current.Status.StageRootPending != nil).To(Equal(scenario == "self dependency"))
				if version != "" {
					Expect(current.ResourceVersion).To(Equal(version), "a settled refusal rewrites nothing")
				}
				version = current.ResourceVersion
			}
			var stages tidev1.StageList
			Expect(k8sClient.List(ctx, &stages, client.InNamespace(project.Namespace))).To(Succeed())
			for n := range stages.Items {
				Expect(stages.Items[n].Spec.ProjectRef.UID).NotTo(Equal(string(project.UID)))
			}
		})
	}
})

const (
	rootLostChildResponse = "lost child response"
	rootLostSealResponse  = "lost seal response"
	rootUnexpectedWork    = "unexpected work"
)

type rootAdmissionFaultClient struct {
	client.Client
	failure                 string
	lost                    error
	childWrites, sealWrites int
}

func (c *rootAdmissionFaultClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	child, ok := obj.(*tidev1.Stage)
	if !ok {
		return c.Client.Create(ctx, obj, opts...)
	}
	c.childWrites++
	if child.Namespace != filterAdmissionNamespace {
		child.Labels = map[string]string{"test.tideproject.k8s/schema-only": "true"}
	}
	if err := c.Client.Create(ctx, child, opts...); err != nil {
		return err
	}
	switch c.failure {
	case rootLostChildResponse:
		c.failure = ""
		return c.lost
	case "changed child":
		child.Spec.Goal += " changed after create"
		return c.Update(ctx, child)
	case "changed policy":
		var project tidev1.Project
		if err := c.Get(ctx, client.ObjectKey{Namespace: child.Namespace, Name: child.Spec.ProjectRef.Name}, &project); err != nil {
			return err
		}
		project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
		return c.Update(ctx, &project)
	}
	return nil
}
func (c *rootAdmissionFaultClient) Status() client.SubResourceWriter {
	return &rootAdmissionStatusWriter{SubResourceWriter: c.Client.Status(), owner: c}
}

type rootAdmissionStatusWriter struct {
	client.SubResourceWriter
	owner *rootAdmissionFaultClient
}

func (w *rootAdmissionStatusWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	project, ok := obj.(*tidev1.Project)
	sealed := ok && project.Status.StageRootAdmission != nil
	if sealed {
		w.owner.sealWrites++
	}
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	if sealed && w.owner.failure == rootLostSealResponse {
		w.owner.failure = ""
		return w.owner.lost
	}
	return nil
}

type stageIntentLostResponse struct {
	client.SubResourceWriter
	cause    error
	injected bool
}

func (w *stageIntentLostResponse) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	if stage, ok := obj.(*tidev1.Stage); ok && stage.Status.PlannerExecution != nil && !w.injected {
		w.injected = true
		return w.cause
	}
	return nil
}

// Each of these drives the whole Project-to-Task pipeline for a minute or more
// of envtest CPU. The full gate (make test-controller-api) runs every scenario;
// the fast loop keeps the cheaper scenarios of each family.
var heavyRootAdmissionScenarios = map[string]bool{
	rootLostSealResponse: true, "missing Task output": true, "recover unbound Task Job": true, "recover started Task Job": true,
	"recover terminal Task Job": true, "recover deleting Task Job": true, "Task hop latency": true, "Task verifier blocked": true,
	"Task acceptance": true, "Task infrastructure recovery": true, "Task infrastructure exhaustion": true, "Task integration recheck": true,
	"Task recheck expiry": true, "Task suspended recheck expiry": true, "Stage quality filter": true, "Stage quality tournament": true,
	"Stage quality repair": true, "Stage quality task": true, "Stage quality bounded": true, "Stage quality planner failed": true,
	filterPlanSentBackScenario: true,
}

func rootAdmissionLabels(scenario string) Labels {
	if heavyRootAdmissionScenarios[scenario] {
		return Label("heavy")
	}
	return Label()
}

var _ = Describe("Default root materialization and seal", Label("envtest", "stage-root-admission"), func() {
	for _, scenario := range []string{rootLostChildResponse, rootLostSealResponse, rootUnexpectedWork, "changed child", "changed policy", "terminal missing output", "terminal invalid output", "missing Task output", "unbound Task output", "recover unbound Task Job", "recover started Task Job", "recover terminal Task Job", "recover deleting Task Job", "Task dispatch", "Task hop latency", "Task executor failed", "Task repair", "Task repair deletion", taskCheckpointScenario, taskExhaustedScenario, taskDisputeScenario, taskChallengeScenario, taskChallengeStop, taskChallengeRepairable, taskChallengeFailed, "Task verifier blocked", "Task acceptance", "Task infrastructure recovery", "Task infrastructure exhaustion", "Task integration failure", "Task integration recheck", "Task recheck expiry", "Task suspended recheck expiry", "nested stages", "unsupported planning", "filter planning", "tournament planning", "Stage quality filter", "Stage quality tournament", "Stage quality repair", "Stage quality unsupported", "Stage quality late repair", "Stage quality task", "Stage quality bounded", "Stage quality planner failed", "Stage quality exhaustion", "Stage quality approval", "no work", "invalid no-work evidence", "missing Task acceptance contract", stagePlanSentBackScenario, nestedPlanSentBackScenario, nestedCorrectionScenario, nestedRecoveryScenario, filterPlanSentBackScenario} {
		failure := scenario
		round := scenario == "filter planning" || scenario == "tournament planning" || scenario == filterPlanSentBackScenario || repairRoundScenario(scenario)
		if scenario == "Task dispatch" || scenario == "Task hop latency" || scenario == "Task executor failed" || strings.HasPrefix(scenario, "Task repair") || scenario == "Task integration failure" || scenario == "Task verifier blocked" || scenario == "Task acceptance" || stageTaskRecheckScenario(scenario) || scenario == "recover unbound Task Job" || scenario == "recover started Task Job" || scenario == "recover terminal Task Job" || scenario == "recover deleting Task Job" || scenario == "unbound Task output" || scenario == "missing Task output" || scenario == "terminal missing output" || scenario == "terminal invalid output" || scenario == "nested stages" || scenario == "unsupported planning" || round || stageRepairScenario(scenario) || scenario == "no work" || scenario == "invalid no-work evidence" || scenario == "missing Task acceptance contract" || scenario == stagePlanSentBackScenario || nestedReplanScenario(scenario) {
			failure = rootLostSealResponse
		}
		It("handles "+scenario+" through Project reconciliation", rootAdmissionLabels(scenario), func() {
			ctx := context.Background()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "root-admission-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver the requested outcome", Git: &tidev1.GitConfig{RepoURL: "https://example.invalid/repo.git"}}}
			project.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Vendor: "openai", Model: "fixture-stage", Image: "example.invalid/planner@sha256:" + strings.Repeat("a", 64)}
			project.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Vendor: "openai", Model: "fixture-task"}
			project.Spec.StageLimits = &tidev1.StageLimits{MaxActiveTasks: new(int32(2)), MaxActiveStages: new(int32(1))}
			if scenario == "Task executor failed" {
				project.Spec.StageLimits.MaxActiveTasks = new(int32(3))
			}
			if stageRepairScenario(scenario) {
				v := &tidev1.StageVerificationPolicy{MaxRepairAttempts: new(int32(0)), BudgetCents: new(int64(1000)), Commands: new([]string{"test -s children.json"})}
				if lateRepairWindowScenario(scenario) || scenario == "Stage quality task" || scenario == "Stage quality bounded" || scenario == "Stage quality planner failed" || scenario == "Stage quality unsupported" || round {
					v.MaxRepairAttempts = new(int32(1))
				}
				if scenario == "Stage quality approval" {
					v.OnExhaustion = new("requireApproval")
				}
				if lateRepairWindowScenario(scenario) || scenario == "Stage quality task" {
					// The A05 qualification window: shorter than the default planner
					// and executor caps.
					v.MaxDuration = &metav1.Duration{Duration: 12 * time.Minute}
				}
				project.Spec.StageDefaults = &tidev1.StagePolicy{Verification: v}
			}
			if scenario == stagePlanSentBackScenario || nestedReplanScenario(scenario) || scenario == filterPlanSentBackScenario {
				project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
			}
			if scenario == nestedCorrectionScenario || scenario == nestedRecoveryScenario {
				project.Spec.StageDefaults.Verification = &tidev1.StageVerificationPolicy{Commands: new([]string{"test -s children.json"})}
			}
			if scenario == "Task verifier blocked" {
				project.Annotations = map[string]string{"test.tideproject.k8s/blocked": "true"}
			}
			if scenario == "Task executor failed" {
				project.Annotations = map[string]string{"test.tideproject.k8s/executor-failure": "true"}
				project.Spec.MaxAttemptsPerTask = 1
			}
			if strings.HasPrefix(scenario, "Task repair") {
				project.Annotations = map[string]string{"test.tideproject.k8s/task-repair": scenario}
			}
			if scenario == "Task integration failure" {
				project.Annotations = map[string]string{"test.tideproject.k8s/transport": scenario}
			}
			if stageTaskRecheckScenario(scenario) {
				project.Annotations = map[string]string{"test.tideproject.k8s/integration-recheck": "true"}
				if scenario == "Task recheck expiry" {
					project.Annotations["test.tideproject.k8s/recheck-expiry"] = "true"
				}
				if scenario == "Task suspended recheck expiry" {
					project.Annotations["test.tideproject.k8s/recheck-expiry"] = "suspended"
				}
				project.Spec.StageDefaults = &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{MaxDuration: &metav1.Duration{Duration: 20 * time.Minute}, BudgetCents: new(int64(1000))}}
				if scenario == "Task infrastructure recovery" || scenario == "Task infrastructure exhaustion" {
					project.Annotations["test.tideproject.k8s/transport"] = scenario
					project.Spec.StageDefaults.Integration = &tidev1.StageIntegrationPolicy{MaxInfrastructureAttempts: new(int32(2))}
				}
			}
			if scenario == "nested stages" || nestedReplanScenario(scenario) {
				project.Spec.StageLimits.MaxActiveStages = new(int32(4))
			}
			if round {
				project.Namespace, project.Labels = filterAdmissionNamespace, nil
			}
			if scenario == "unsupported planning" || round {
				strategy := "generateAndFilter"
				if scenario == "tournament planning" || scenario == "Stage quality tournament" {
					strategy = "tournament"
				}
				if project.Spec.StageDefaults == nil {
					project.Spec.StageDefaults = &tidev1.StagePolicy{}
				}
				project.Spec.StageDefaults.Planning = &tidev1.StagePlanningPolicy{Strategy: &strategy, Candidates: new(int32(2))}
				if repairRoundScenario(scenario) {
					project.Spec.Budget.AbsoluteCapCents = 5000
				}
			}
			Expect(k8sClient.Create(ctx, project)).To(Succeed())
			DeferCleanup(func() {
				var tasks tidev1.TaskList
				Expect(k8sClient.List(ctx, &tasks, client.InNamespace(project.Namespace))).To(Succeed())
				for n := range tasks.Items {
					if tasks.Items[n].Spec.ProjectRef != nil && tasks.Items[n].Spec.ProjectRef.UID == string(project.UID) {
						Expect(k8sClient.Delete(ctx, &tasks.Items[n])).To(Succeed())
					}
				}
				var stages tidev1.StageList
				Expect(k8sClient.List(ctx, &stages, client.InNamespace(project.Namespace))).To(Succeed())
				for n := range stages.Items {
					if stages.Items[n].Spec.ProjectRef.UID == string(project.UID) {
						Expect(k8sClient.Delete(ctx, &stages.Items[n])).To(Succeed())
					}
				}
				var leases coordinationv1.LeaseList
				Expect(k8sClient.List(ctx, &leases, client.InNamespace(project.Namespace))).To(Succeed())
				for n := range leases.Items {
					if metav1.IsControlledBy(&leases.Items[n], project) {
						Expect(k8sClient.Delete(ctx, &leases.Items[n])).To(Succeed())
					}
				}
				Expect(k8sClient.Delete(ctx, project)).To(Succeed())
			})
			root := GinkgoT().TempDir()
			if round {
				root = filterAdmissionWorkspace
			}
			repoPath := filepath.Join(root, string(project.UID), "workspace", "repo.git")
			Expect(os.MkdirAll(filepath.Dir(repoPath), 0750)).To(Succeed())
			repo, err := gogit.PlainInit(repoPath, true)
			Expect(err).NotTo(HaveOccurred())
			source, base := admissionManifestRepository(project, []byte("base repository fixture"))
			objects, err := source.Storer.IterEncodedObjects(plumbing.AnyObject)
			Expect(err).NotTo(HaveOccurred())
			Expect(objects.ForEach(func(obj plumbing.EncodedObject) error { _, err := repo.Storer.SetEncodedObject(obj); return err })).To(Succeed())
			project.Status.Git.CloneComplete = true
			project.Status.Git.BranchName = "tide/run-existing"
			project.Status.Git.BaseSHA = base.Commit
			Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
			pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: project.Name, Namespace: project.Namespace}, Spec: corev1.PersistentVolumeClaimSpec{AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}, Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}}}}
			Expect(k8sClient.Create(ctx, pvc)).To(Succeed())
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, pvc)).To(Succeed()) })
			pvc.Status.Phase = corev1.ClaimBound
			Expect(k8sClient.Status().Update(ctx, pvc)).To(Succeed())
			fault := &rootAdmissionFaultClient{Client: k8sClient, failure: failure, lost: fmt.Errorf("injected %s", failure)}
			reconciler := &ProjectReconciler{Client: fault, SettlementReader: k8sClient, Scheme: k8sClient.Scheme(), SharedPVCName: pvc.Name, StageWorkspaceRoot: root, Deps: PlannerReconcilerDeps{Dispatcher: &stubDispatcher{}}}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
			_, err = reconciler.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, request.NamespacedName, project)).To(Succeed())
			manifest, err := stageadmission.DefaultRootManifest(project)
			Expect(err).NotTo(HaveOccurred())
			desired, err := stageadmission.BuildPendingStage(project, project, project.Status.StageRootPending.Key, manifest.Children[0])
			Expect(err).NotTo(HaveOccurred())
			if failure == rootUnexpectedWork {
				rogue := desired.DeepCopy()
				rogue.Name += "-rogue"
				rogue.Spec.ParentAdmission.ChildKey = "rogue"
				rogue.Labels = map[string]string{"test.tideproject.k8s/schema-only": "true"}
				Expect(k8sClient.Create(ctx, rogue)).To(Succeed())
			}
			reconciler.StageAdmissionEnabled = true
			_, err = reconciler.Reconcile(ctx, request)
			Expect(err).To(HaveOccurred())
			var current tidev1.Project
			Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
			if failure == rootLostChildResponse || failure == rootLostSealResponse {
				Expect(errors.Is(err, fault.lost)).To(BeTrue())
				restarted := *reconciler
				_, err = restarted.Reconcile(ctx, request)
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
				Expect(current.Status.StageRootAdmission).NotTo(BeNil())
				Expect(current.Status.StageRootAdmission.Seal).NotTo(BeEmpty())
				timestamp := current.Status.StageRootAdmission.AdmittedAt.DeepCopy()
				Expect(timestamp).NotTo(BeNil())
				var child tidev1.Stage
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(desired), &child)).To(Succeed())
				Expect(child.Spec.Plan).To(BeNil())
				Expect(child.Spec.Policy).To(BeNil())
				scope := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
				recomputed, sealErr := stageadmission.MaterializationSeal(scope, scope, current.Status.StageRootPending.Key, manifest, []stageadmission.ChildBinding{{ChildKey: "root", Scope: tidev1.ScopeRef{Kind: "Stage", Name: child.Name, UID: string(child.UID)}, Revision: 1}})
				Expect(sealErr).NotTo(HaveOccurred())
				Expect(current.Status.StageRootAdmission.Seal).To(Equal(recomputed))
				Expect(metav1.IsControlledBy(&child, project)).To(BeTrue())
				observer := &StageReconciler{Client: k8sClient, APIReader: k8sClient, Scheme: k8sClient.Scheme(), WorkspaceRoot: root, StageAdmissionEnabled: reconciler.StageAdmissionEnabled}
				stageRequest := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&child)}
				if round {
					assertPlanningRoundAPI(ctx, observer, &child, &current, pvc.Name, repoPath, scenario)
					return
				}
				if scenario == "unsupported planning" {
					_, err = observer.Reconcile(ctx, stageRequest)
					Expect(err).NotTo(HaveOccurred(), "unsupported capability is a held condition")
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					condition := meta.FindStatusCondition(child.Status.Conditions, "PlannerIntentReady")
					Expect(condition).NotTo(BeNil())
					Expect(condition.Status).To(Equal(metav1.ConditionFalse))
					Expect(condition.Reason).To(Equal("CapabilityUnavailable"))
					Expect(child.Status.PlannerExecution).To(BeNil())
					var jobs batchv1.JobList
					Expect(k8sClient.List(ctx, &jobs, client.InNamespace(project.Namespace))).To(Succeed())
					for n := range jobs.Items {
						Expect(metav1.IsControlledBy(&jobs.Items[n], &child)).To(BeFalse())
					}
					return
				}

				if failure == rootLostChildResponse {
					meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "FixtureHold", Message: "fixture hold"})
					Expect(k8sClient.Status().Update(ctx, &current)).To(Succeed())
					_, heldErr := observer.Reconcile(ctx, stageRequest)
					Expect(heldErr).NotTo(HaveOccurred())
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					Expect(child.Status.PlannerExecution).To(BeNil())
					Expect(meta.IsStatusConditionFalse(child.Status.Conditions, "PlannerIntentReady")).To(BeTrue())
					meta.RemoveStatusCondition(&current.Status.Conditions, tidev1.ConditionBillingHalt)
					Expect(k8sClient.Status().Update(ctx, &current)).To(Succeed())
					meta.SetStatusCondition(&child.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "FixtureHold", Message: "fixture hold"})
					Expect(k8sClient.Status().Update(ctx, &child)).To(Succeed())
					_, heldErr = observer.Reconcile(ctx, stageRequest)
					Expect(heldErr).NotTo(HaveOccurred())
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					Expect(child.Status.PlannerExecution).To(BeNil())
					meta.RemoveStatusCondition(&child.Status.Conditions, tidev1.ConditionVerifyHalt)
					Expect(k8sClient.Status().Update(ctx, &child)).To(Succeed())
					heldLease, leaseErr := testAdmissionLeaseStore(k8sClient, k8sClient).Acquire(ctx, &current, "other-planner-fixture")
					Expect(leaseErr).NotTo(HaveOccurred())
					_, heldErr = observer.Reconcile(ctx, stageRequest)
					Expect(heldErr).NotTo(HaveOccurred())
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					Expect(child.Status.PlannerExecution).To(BeNil())
					Expect(heldLease.Release(ctx)).To(Succeed())
					lostIntent := errors.New("lost Stage intent response")
					writer := &stageIntentLostResponse{SubResourceWriter: k8sClient.Status(), cause: lostIntent}
					observer.Client = &rootIntentStatusClient{Client: k8sClient, writer: writer}
					_, lostErr := observer.Reconcile(ctx, stageRequest)
					Expect(errors.Is(lostErr, lostIntent)).To(BeTrue())
					Expect(writer.injected).To(BeTrue())
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					Expect(child.Status.PlannerExecution).NotTo(BeNil())
					committed := child.Status.PlannerExecution.DeepCopy()
					observer.Client = k8sClient
					_, recoveredErr := observer.Reconcile(ctx, stageRequest)
					Expect(recoveredErr).NotTo(HaveOccurred())
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					Expect(child.Status.PlannerExecution).To(Equal(committed))
				}

				_, err = observer.Reconcile(ctx, stageRequest)
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
				Expect(meta.IsStatusConditionTrue(child.Status.Conditions, "ContainingAdmissionReady")).To(BeTrue())
				Expect(meta.IsStatusConditionFalse(child.Status.Conditions, "Ready")).To(BeTrue())
				Expect(child.Status.PlannerExecution).NotTo(BeNil(), "sealed Stage has no durable planner intent")
				Expect(child.Status.PlannerExecution.State).To(Equal("Requested"))
				inputBytes, inputErr := stageadmission.ReadGitManifest(ctx, repo, child.Status.PlannerExecution.Input, nil)
				Expect(inputErr).NotTo(HaveOccurred())
				inputSnapshot, inputErr := stageadmission.DecodePlannerInput(inputBytes)
				Expect(inputErr).NotTo(HaveOccurred())
				Expect(inputSnapshot.Provider.Model).To(Equal("fixture-stage"))
				inputEnvelope, inputErr := inputSnapshot.Envelope(child.Status.PlannerExecution)
				Expect(inputErr).NotTo(HaveOccurred())
				Expect(inputEnvelope.AttemptID).To(Equal(child.Status.PlannerExecution.ID))
				Expect(inputEnvelope.Level).To(Equal("stage"))
				Expect(inputEnvelope.SignedToken).To(BeEmpty())
				var preparationJobs batchv1.JobList
				Expect(k8sClient.List(ctx, &preparationJobs, client.InNamespace(project.Namespace))).To(Succeed())
				for n := range preparationJobs.Items {
					Expect(metav1.IsControlledBy(&preparationJobs.Items[n], &child) || metav1.IsControlledBy(&preparationJobs.Items[n], &current)).To(BeFalse(), "preparation created a Job")
				}

				observedVersion := child.ResourceVersion
				_, err = observer.Reconcile(ctx, stageRequest)
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
				Expect(child.ResourceVersion).To(Equal(observedVersion))

				_, err = restarted.Reconcile(ctx, request)
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, request.NamespacedName, &current)).To(Succeed())
				Expect(current.Status.StageRootAdmission.AdmittedAt.Equal(timestamp)).To(BeTrue())
				Expect(fault.childWrites).To(Equal(1))
				Expect(fault.sealWrites).To(Equal(1))
				if failure == rootLostSealResponse {
					observer.Deps.Reservations = budget.NewReservationStore()
					observer.Deps.ReserveEstimateCents = 250
					heldLease, leaseErr := testAdmissionLeaseStore(k8sClient, k8sClient).Acquire(ctx, &current, "reservation-holder-fixture")
					Expect(leaseErr).NotTo(HaveOccurred())
					_, reserveErr := observer.reserveStagePlannerIntent(ctx, &child)
					Expect(errors.Is(reserveErr, stageadmission.ErrAdmissionLeaseBusy)).To(BeTrue())
					Expect(heldLease.Release(ctx)).To(Succeed())
					meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "billing hold"})
					Expect(k8sClient.Status().Update(ctx, &current)).To(Succeed())
					_, reserveErr = observer.reserveStagePlannerIntent(ctx, &child)
					Expect(errors.Is(reserveErr, errStagePlanningHeld)).To(BeTrue())
					meta.RemoveStatusCondition(&current.Status.Conditions, tidev1.ConditionBillingHalt)
					Expect(k8sClient.Status().Update(ctx, &current)).To(Succeed())
					reserved, reserveErr := observer.reserveStagePlannerIntent(ctx, &child)
					Expect(reserveErr).NotTo(HaveOccurred())
					Expect(reserved.Status.PlannerExecution.Reservation.Cents).To(Equal(int64(250)))
					Expect(reserved.Status.PlannerExecution.DispatchStartedAt).To(BeNil())
					_, reserveErr = observer.reserveStagePlannerIntent(ctx, &child)
					Expect(reserveErr).To(MatchError("stage resourceVersion changed"))
					Expect(k8sClient.Get(ctx, stageRequest.NamespacedName, &child)).To(Succeed())
					recovered, reserveErr := observer.reserveStagePlannerIntent(ctx, &child)
					Expect(reserveErr).NotTo(HaveOccurred())
					Expect(recovered.ResourceVersion).To(Equal(reserved.ResourceVersion))
					Expect(observer.Deps.Reservations.TotalReservedForProject(&current)).To(Equal(int64(250)))
					assertStagePlannerJobContract(observer, recovered, &current, inputSnapshot, pvc.Name, repoPath)
					current.Spec.Budget.AbsoluteCapCents = 400
					Expect(k8sClient.Update(ctx, &current)).To(Succeed())
					dispatchLease, leaseErr := testAdmissionLeaseStore(k8sClient, k8sClient).Acquire(ctx, &current, "reserved-headroom-fixture")
					Expect(leaseErr).NotTo(HaveOccurred())
					Expect(dispatchLease.Run(ctx, func(workCtx context.Context) error {
						_, _, err := observer.stagePlannerInput(workCtx, repo, recovered)
						if err != nil {
							return err
						}
						observer.Deps.Reservations.ReserveForProject(&current, "sibling-fixture", 150)
						defer observer.Deps.Reservations.Release("sibling-fixture")
						_, _, err = observer.stagePlannerInput(workCtx, repo, recovered)
						Expect(errors.Is(err, errStagePlanningHeld)).To(BeTrue())
						observer.Deps.Reservations.Release("sibling-fixture")
						current.Spec.Budget.AbsoluteCapCents = 200
						if current.Annotations == nil {
							current.Annotations = map[string]string{}
						}
						current.Annotations["tideproject.k8s/bypass-budget"] = "true"
						if err := k8sClient.Update(workCtx, &current); err != nil {
							return err
						}
						admission := budget.StageReservationAdmission{Reader: k8sClient, Client: k8sClient, Store: observer.Deps.Reservations, Check: func(checkCtx context.Context, p *tidev1.Project, s *tidev1.Stage) error {
							if err := dispatchLease.Check(checkCtx); err != nil {
								return err
							}
							_, fresh, err := observer.stagePlannerInput(checkCtx, repo, s)
							if err != nil {
								return err
							}
							if fresh.ResourceVersion != p.ResourceVersion {
								return fmt.Errorf("Project changed during bypass claim")
							}
							return nil
						}}
						claimed, err := admission.ClaimBypass(workCtx, recovered)
						if err != nil {
							return err
						}
						Expect(claimed.Annotations["tideproject.k8s/bypass-budget"]).To(BeEmpty())
						_, _, err = observer.stagePlannerInput(workCtx, repo, recovered)
						if err != nil {
							return err
						}
						again, err := admission.ClaimBypass(workCtx, recovered)
						if err != nil {
							return err
						}
						Expect(again.ResourceVersion).To(Equal(claimed.ResourceVersion))
						current = *again

						return dispatchLease.Check(workCtx)
					})).To(Succeed())
					assertStagePlannerDispatchAPI(ctx, observer, recovered, &current, pvc.Name, scenario)
					Expect(k8sClient.List(ctx, &preparationJobs, client.InNamespace(project.Namespace))).To(Succeed())
					for n := range preparationJobs.Items {
						Expect(metav1.IsControlledBy(&preparationJobs.Items[n], &child)).To(BeFalse())
					}
				}

			} else {
				Expect(current.Status.StageRootAdmission).To(BeNil())
				Expect(fault.sealWrites).To(Equal(0))
				if failure == rootUnexpectedWork {
					Expect(fault.childWrites).To(Equal(0))
					Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(desired), &tidev1.Stage{}))).To(BeTrue())
				}
			}
		})
	}
})
