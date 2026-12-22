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

package envtest_integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/controller"
	stage "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	configapi "k8s.io/client-go/tools/clientcmd/api"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageImportNamespace = "stage-import-test"

func stageTestNamespace() *corev1.Namespace {
	GinkgoHelper()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: stageImportNamespace}}
	if err := k8sClient.Create(ctx, ns); !apierrors.IsAlreadyExists(err) {
		Expect(err).NotTo(HaveOccurred())
	}
	return ns
}

func stageHistory(checkout string, source *tidev1.Project) (*gogit.Repository, func(string, any) tidev1.StageArtifactRef) {
	GinkgoHelper()
	repo, err := gogit.PlainInit(checkout, false)
	Expect(err).NotTo(HaveOccurred())
	tree, err := repo.Worktree()
	Expect(err).NotTo(HaveOccurred())
	save := func(path string, value any) tidev1.StageArtifactRef {
		raw, err := json.Marshal(value)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(filepath.Join(checkout, path), raw, 0600)).To(Succeed())
		_, err = tree.Add(path)
		Expect(err).NotTo(HaveOccurred())
		hash, err := tree.Commit(path, &gogit.CommitOptions{Author: &object.Signature{Name: "Test", Email: "fixture@example.invalid", When: time.Unix(1, 0)}})
		Expect(err).NotTo(HaveOccurred())
		return tidev1.StageArtifactRef{Path: path, Commit: hash.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), SourceUID: string(source.UID)}
	}
	return repo, save
}

// Compile the real CLI once for this suite. Both the binary and credentials
// live under the suite's private temporary directory.
var stageCLI = sync.OnceValues(func() (string, error) {
	binary := filepath.Join(stageWorkspaceRoot, "tide")
	// Match the release linker's symbol stripping on this disk-sensitive path.
	build := exec.CommandContext(ctx, "go", "build", "-ldflags=-s -w", "-o", binary, "../../../cmd/tide")
	if output, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build tide: %w: %s", err, output)
	}
	// The first run of a new binary waits for the host's executable checks;
	// on a loaded host that alone can outlast a command's timeout below.
	if output, err := exec.CommandContext(ctx, binary, "--help").CombinedOutput(); err != nil {
		return "", fmt.Errorf("first run of tide: %w: %s", err, output)
	}
	return binary, clientcmd.WriteToFile(configapi.Config{
		Clusters:       map[string]*configapi.Cluster{"test": {Server: cfg.Host, CertificateAuthorityData: cfg.CAData}},
		AuthInfos:      map[string]*configapi.AuthInfo{"test": {ClientCertificateData: cfg.CertData, ClientKeyData: cfg.KeyData}},
		Contexts:       map[string]*configapi.Context{"test": {Cluster: "test", AuthInfo: "test", Namespace: stageImportNamespace}},
		CurrentContext: "test"}, filepath.Join(stageWorkspaceRoot, "kubeconfig"))
})

func runStageCLI(args ...string) ([]byte, error) {
	GinkgoHelper()
	binary, err := stageCLI()
	Expect(err).NotTo(HaveOccurred())
	timeout, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return exec.CommandContext(timeout, binary, append(args, "--kubeconfig", filepath.Join(stageWorkspaceRoot, "kubeconfig"))...).CombinedOutput()
}

var _ = Describe("Stage import", Label("envtest", "stage-import"), func() {
	It("reviews before create and retains the legacy source and financial history", Label("heavy"), func() {
		dir := GinkgoT().TempDir()
		ns := stageTestNamespace()
		source := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "existing", Namespace: ns.Name}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.invalid/code.git"}}
		source.Spec.Subagent.Levels.Milestone = &tidev1.LevelConfig{Model: "legacy-planner"}
		Expect(k8sClient.Create(ctx, source)).To(Succeed())
		checkout := filepath.Join(dir, "history")
		_, save := stageHistory(checkout, source)
		artifact := save("candidate.json", map[string]int{"answer": 42})
		roots := save("roots.json", json.RawMessage(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"review","spec":{"title":"Review","goal":"Verify the candidate independently"}}]}`))
		sourceKey := client.ObjectKeyFromObject(source)
		Eventually(func() error {
			var current tidev1.Project
			if err := k8sClient.Get(ctx, sourceKey, &current); err != nil {
				return err
			}
			current.Status.Budget.CostSpentCents = 39
			current.Status.Git = tidev1.GitStatus{CloneComplete: true, BaseSHA: artifact.Commit, BranchName: "existing"}
			return k8sClient.Status().Update(ctx, &current)
		}, "10s", "100ms").Should(Succeed())
		target := &tidev1.Project{TypeMeta: metav1.TypeMeta{APIVersion: tidev1.GroupVersion.String(), Kind: "Project"}, ObjectMeta: metav1.ObjectMeta{Name: "fresh", Namespace: ns.Name}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: source.Spec.TargetRepo, OutcomePrompt: "Verify", Git: &tidev1.GitConfig{RepoURL: source.Spec.TargetRepo, CredsSecretRef: "destination"}}}
		review := save("review.json", map[string]any{"apiVersion": "tide.stage-import/v1", "sourceProject": map[string]any{"name": source.Name, "namespace": ns.Name, "uid": source.UID}, "sourceCommit": artifact.Commit, "artifacts": []any{artifact}, "target": map[string]any{"name": target.Name, "namespace": ns.Name, "goal": target.Spec.OutcomePrompt}, "rootProposals": []any{roots}, "mapping": []any{map[string]any{"source": artifact, "targetChildKey": "review", "use": "candidateOutput"}}})
		target.Spec.StageRootManifest = &review
		target.Spec.Subagent.Vendor = "anthropic"
		target.Spec.ProviderSecretRef = "import-provider"
		target.Spec.Budget.AbsoluteCapCents = 1000
		path := filepath.Join(dir, "target.json")
		writeProject := func() {
			raw, err := json.Marshal(target)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.WriteFile(path, raw, 0600)).To(Succeed())
		}
		writeProject()
		run := func(extra ...string) ([]byte, error) {
			args := make([]string, 0, 7+len(extra))
			args = append(args, "stage-import", "-f", path, "--repository", checkout)
			return runStageCLI(append(args, extra...)...)
		}
		output, err := run()
		Expect(err).NotTo(HaveOccurred(), string(output))
		var proposal struct {
			ReviewSHA256 string `json:"reviewSHA256"`
		}
		Expect(json.Unmarshal(output, &proposal)).To(Succeed())
		Expect(proposal.ReviewSHA256).To(HaveLen(64))
		targetKey := client.ObjectKeyFromObject(target)
		var fresh, existing tidev1.Project
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, targetKey, &fresh))).To(BeTrue())
		target.Spec.Git.CredsSecretRef = "changed"
		writeProject()
		_, err = run("--create", proposal.ReviewSHA256)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, targetKey, &fresh))).To(BeTrue())
		target.Spec.Git.CredsSecretRef = "destination"
		writeProject()
		output, err = run("--create", proposal.ReviewSHA256)
		Expect(err).NotTo(HaveOccurred(), string(output))
		Expect(k8sClient.Get(ctx, targetKey, &fresh)).To(Succeed())
		Expect(fresh.UID).NotTo(BeEmpty())
		Expect(fresh.UID).NotTo(Equal(source.UID))
		Expect(fresh.Spec.TopologyMode).To(Equal(tidev1.TopologyModeStages))
		Expect(fresh.Spec.StageRootManifest).To(Equal(&review))
		Expect(fresh.Status.Budget.CostSpentCents).To(BeZero())
		Expect(fresh.Status.StageRootAdmission).To(BeNil())
		_, err = run("--create", proposal.ReviewSHA256)
		Expect(err).To(HaveOccurred())
		repo, err := gogit.PlainCloneContext(ctx, stageRepositoryPath(&fresh), true, &gogit.CloneOptions{URL: checkout})
		Expect(err).NotTo(HaveOccurred())
		verifyImportedRoot(repo, &fresh, artifact, review.Commit)
		verifyImportedDispatch(repo, &fresh, artifact, source)
		Expect(k8sClient.Get(ctx, sourceKey, &existing)).To(Succeed())
		Expect(existing.UID).To(Equal(source.UID))
		Expect(existing.Status.Budget.CostSpentCents).To(Equal(int64(39)))
		Expect(existing.Status.Git.BaseSHA).To(Equal(artifact.Commit))
	})
})

func stageRepositoryPath(project *tidev1.Project) string {
	return filepath.Join(stageWorkspaceRoot, string(project.UID), "workspace", "repo.git")
}

func awaitRootObservation(project *tidev1.Project) {
	GinkgoHelper()
	key := client.ObjectKeyFromObject(project)
	Eventually(func() string {
		var observed tidev1.Project
		if err := k8sClient.Get(ctx, key, &observed); err != nil {
			return err.Error()
		}
		ready := meta.FindStatusCondition(observed.Status.Conditions, "StageReady")
		if observed.UID != project.UID || ready == nil || ready.Status != metav1.ConditionFalse || ready.ObservedGeneration != observed.Generation {
			return ""
		}
		// The controller publishes the condition under the Project Lease.
		// Do not race its release with the next admission attempt.
		var leases coordinationv1.LeaseList
		if err := k8sClient.List(ctx, &leases, client.InNamespace(project.Namespace)); err != nil {
			return err.Error()
		}
		for i := range leases.Items {
			lease := &leases.Items[i]
			if metav1.IsControlledBy(lease, project) && lease.Spec.HolderIdentity == nil {
				return ready.Reason
			}
		}
		return "waiting for Project Lease release"
	}, "10s", "100ms").Should(Equal("RootStagesPending"))
}

func projectRoots(project *tidev1.Project) []tidev1.Stage {
	GinkgoHelper()
	var stages tidev1.StageList
	Expect(k8sClient.List(ctx, &stages, client.InNamespace(project.Namespace))).To(Succeed())
	var roots []tidev1.Stage
	for _, child := range stages.Items {
		if child.Spec.ProjectRef.UID == string(project.UID) && child.Spec.ParentRef.Kind == "Project" {
			roots = append(roots, child)
		}
	}
	return roots
}

func bindStageWorkspace(project *tidev1.Project, base string) {
	GinkgoHelper()
	key := client.ObjectKeyFromObject(project)
	// Observe both manager writes for this generation before publishing
	// the local checkout. Their optimistic updates fence root admission.
	Eventually(func() bool {
		if err := k8sClient.Get(ctx, key, project); err != nil {
			return false
		}
		for _, kind := range []string{"StageReady", "WorkspaceReady"} {
			c := meta.FindStatusCondition(project.Status.Conditions, kind)
			if c == nil || c.ObservedGeneration != project.Generation {
				return false
			}
		}
		return true
	}, "10s", "100ms").Should(BeTrue())
	Eventually(func() error {
		if err := k8sClient.Get(ctx, key, project); err != nil {
			return err
		}
		project.Status.Git = tidev1.GitStatus{CloneComplete: true, BaseSHA: base, BranchName: "fresh"}
		return k8sClient.Status().Update(ctx, project)
	}, "10s", "100ms").Should(Succeed())
}

func rootIntent(repo *gogit.Repository, lease *stage.AdmissionLease) stage.RootIntentWriter {
	return stage.RootIntentWriter{
		Reader: k8sClient, Status: k8sClient.Status(), Repository: repo, CheckExclusive: lease.Check,
		Author: func(*tidev1.Project) (string, string) { return "Test", "fixture@example.invalid" },
		Policy: func(context.Context, *tidev1.Project) (stage.ResolvedPolicy, error) {
			return stage.ResolvePolicy(), nil
		},
	}
}

// Faults bracket actual API writes. Each retry uses another Lease holder
// and starts from the persisted Project, child and Git evidence.
type interruptedChildCreate struct {
	client.Client
	before bool
	fault  error
}

func (w interruptedChildCreate) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	switch obj.(type) {
	case *tidev1.Stage, *tidev1.Task, *batchv1.Job:
	default:
		return w.Client.Create(ctx, obj, opts...)
	}
	if w.before {
		return w.fault
	}
	if err := w.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}
	return w.fault
}

type interruptedStageStatus struct {
	client.Client
	before bool
	fault  error
}

func (w interruptedStageStatus) Status() client.SubResourceWriter {
	return interruptedSeal{SubResourceWriter: w.Client.Status(), before: w.before, fault: w.fault}
}

type interruptedSeal struct {
	client.SubResourceWriter
	before bool
	fault  error
}

func (w interruptedSeal) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	var sealing bool
	switch parent := obj.(type) {
	case *tidev1.Project:
		sealing = parent.Status.StageRootAdmission != nil
	case *tidev1.Stage:
		sealing = parent.Status.AdmittedRevision != nil
	}
	if sealing && w.before {
		return w.fault
	}
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	if sealing {
		return w.fault
	}
	return nil
}

// Exercise the same Lease, Git publication and API readback used by the
// controller. The clone result is supplied by the test's local Git checkout.
func verifyImportedRoot(repo *gogit.Repository, project *tidev1.Project, artifact tidev1.StageArtifactRef, base string) {
	bindStageWorkspace(project, base)
	key := client.ObjectKeyFromObject(project)
	store := stage.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}
	var sealed *tidev1.StageAdmissionRecord
	var pending *tidev1.StageAdmissionRecord
	var originalUID string
	for _, holder := range []string{"before-create", "lost-create", "lost-seal", "restart"} {
		By("reconciling the reviewed root with holder " + holder)
		if holder == "restart" {
			awaitRootObservation(project)
			Expect(k8sClient.Get(ctx, key, project)).To(Succeed())
		}
		fault := errors.New("interrupted " + holder)
		lease, err := store.Acquire(ctx, project, holder)
		Expect(err).NotTo(HaveOccurred())
		err = lease.Run(ctx, func(work context.Context) error {
			intent := rootIntent(repo, lease)
			admission := stage.DefaultRootAdmission{Intent: intent, Children: k8sClient}
			switch holder {
			case "before-create", "lost-create":
				admission.Children = interruptedChildCreate{Client: k8sClient, before: holder == "before-create", fault: fault}
			case "lost-seal":
				admission.Intent.Status = interruptedSeal{SubResourceWriter: k8sClient.Status(), fault: fault}
			}
			_, err := admission.Admit(work, project)
			return err
		})
		if holder == "restart" {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(MatchError(fault))
		}
		Expect(k8sClient.Get(ctx, key, project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(BeZero())
		Expect(project.Status.StageRootPending).NotTo(BeNil())
		if pending == nil {
			pending = project.Status.StageRootPending.DeepCopy()
		}
		Expect(project.Status.StageRootPending).To(Equal(pending))
		children := projectRoots(project)
		if holder == "before-create" {
			Expect(children).To(BeEmpty())
			Expect(project.Status.StageRootAdmission).To(BeNil())
			continue
		}
		Expect(children).To(HaveLen(1))
		child := &children[0]
		Expect(child.Status.PlannerExecution).To(BeNil())
		if holder == "lost-create" {
			Expect(project.Status.StageRootAdmission).To(BeNil())
			Expect(stage.VerifyContainingAdmission(ctx, k8sClient, repo, child)).To(HaveOccurred())
			originalUID = string(child.UID)
			By("rejecting invalid dependency patches while the root batch is pending")
			proposed := child.DeepCopy()
			proposed.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{
				Target:   tidev1.ScopeRef{Kind: "Stage", Name: child.Name, UID: originalUID},
				Revision: 1, Evidence: "accepted",
			}}
			Expect(k8sClient.Update(ctx, proposed, client.DryRunAll)).To(MatchError(ContainSubstring("cannot depend on itself")))
			proposed.Spec.ExecutionDependencies[0].Target.UID = "replaced-stage"
			Expect(k8sClient.Update(ctx, proposed, client.DryRunAll)).To(MatchError(ContainSubstring("dependency target identity")))
			continue
		}
		Expect(string(child.UID)).To(Equal(originalUID))
		Expect(project.Status.StageRootAdmission).NotTo(BeNil())
		if sealed == nil {
			sealed = project.Status.StageRootAdmission.DeepCopy()
		} else {
			Expect(project.Status.StageRootAdmission).To(Equal(sealed))
		}
	}
	roots := projectRoots(project)
	Expect(roots).To(HaveLen(1))
	root := &roots[0]
	Expect(root.UID).NotTo(BeEmpty())
	Expect(root.Spec.ProjectRef.UID).To(Equal(string(project.UID)))
	Expect(root.Spec.ContextRefs).To(Equal([]tidev1.StageArtifactRef{artifact}))
	Expect(root.Status.PlannerExecution).To(BeNil())
	Expect(root.Status.AdmittedRevision).To(BeNil())
	Expect(stage.VerifyContainingAdmission(ctx, k8sClient, repo, root)).To(Succeed())
	By("keeping the imported proposal immutable without blocking display edits")
	rename := root.DeepCopy()
	rename.Spec.Title = "Reviewed outcome"
	Expect(k8sClient.Update(ctx, rename, client.DryRunAll)).To(Succeed())
	change := root.DeepCopy()
	change.Spec.Goal = "Replace the reviewed task"
	Expect(k8sClient.Update(ctx, change, client.DryRunAll)).To(MatchError(ContainSubstring("sealed")))
}

// Restart with a fresh reservation store for each switch change. The API
// server admits real Jobs, but envtest has no scheduler or worker.
func verifyImportedDispatch(repo *gogit.Repository, project *tidev1.Project, artifact tidev1.StageArtifactRef, source *tidev1.Project) {
	GinkgoHelper()
	roots := projectRoots(project)
	Expect(roots).To(HaveLen(1))
	root := &roots[0]
	key := client.ObjectKeyFromObject(root)
	fixture := capacityRuntime(project)
	restart := func(admission, dispatch bool, reserved int64) *controller.StageReconciler {
		GinkgoHelper()
		deps := fixture().Deps
		store := budget.NewRecoveringReservationStore()
		scoped := client.NewNamespacedClient(k8sClient, project.Namespace)
		Expect(budget.RecoverRetainedReservations(ctx, scoped, scoped, store)).To(Succeed())
		Expect(store.TotalReservedForProject(project)).To(Equal(reserved))
		return &controller.StageReconciler{
			Client: k8sClient, APIReader: k8sClient, Scheme: k8sClient.Scheme(),
			StageAdmissionEnabled: admission, PlannerDispatchEnabled: dispatch, OutcomeDispatchEnabled: dispatch,
			WorkspaceRoot: stageWorkspaceRoot, SharedPVCName: project.Name,
			Deps: controller.PlannerReconcilerDeps{
				EndpointAdmission: deps.EndpointAdmission, Reservations: store, ReserveEstimateCents: 250,
				SigningKey: deps.SigningKey, CredproxyImage: deps.CredproxyImage, TidePushImage: deps.TidePushImage,
				HelmProviderDefaults: controller.ProviderDefaults{Image: "example.invalid/planner@sha256:" + strings.Repeat("b", 64), Models: map[string]string{"stage": "claude-haiku-4-5"}},
			},
		}
	}
	reconcile := func(r *controller.StageReconciler) error {
		GinkgoHelper()
		for range 10 {
			result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
			Expect(k8sClient.Get(ctx, key, root)).To(Succeed())
			if err != nil || result.RequeueAfter != time.Second {
				return err
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("import reconciliation did not acquire the Project lease")
	}
	run := func(r *controller.StageReconciler) {
		GinkgoHelper()
		Expect(reconcile(r)).To(Succeed())
	}
	jobs := func() []batchv1.Job {
		GinkgoHelper()
		var list batchv1.JobList
		Expect(k8sClient.List(ctx, &list, client.InNamespace(project.Namespace))).To(Succeed())
		return list.Items
	}
	By("holding a chart-only model that does not match the provider")
	mismatch := restart(true, false, 0)
	mismatch.Deps.HelmProviderDefaults.Models["stage"] = "fixture-planner"
	Eventually(func() string {
		run(mismatch)
		Expect(root.Status.PlannerExecution).To(BeNil())
		if c := meta.FindStatusCondition(root.Status.Conditions, "PlannerIntentReady"); c != nil {
			return c.Message
		}
		return ""
	}, "15s", "100ms").Should(ContainSubstring("vendor override requires an explicit model"))
	Expect(jobs()).To(BeEmpty())

	By("preparing an imported intent without dispatch or inherited execution authority")
	wait := restart(true, false, 0)
	Eventually(func() bool {
		run(wait)
		return root.Status.PlannerExecution != nil
	}, "15s", "100ms").Should(BeTrue(), func() string { return fmt.Sprint(root.Status.Conditions) })
	intent := root.Status.PlannerExecution.DeepCopy()
	Expect(intent.OwnerUID).To(Equal(string(root.UID)))
	Expect(intent.Input.SourceUID).To(Equal(string(root.UID)))
	Expect(intent.ID).NotTo(BeEmpty())
	Expect(intent.Reservation).To(BeNil())
	input, err := stage.ReadPlannerExecutionInput(ctx, repo, root)
	Expect(err).NotTo(HaveOccurred())
	Expect(input.Scope.ProjectRef.UID).To(Equal(string(project.UID)))
	Expect(input.Scope.ContextRefs).To(Equal([]tidev1.StageArtifactRef{artifact}))
	Expect(input.Scope.ContextRefs[0].SourceUID).NotTo(Equal(string(project.UID)))
	Expect(input.Provider.Model).To(Equal("claude-haiku-4-5"))
	Expect(jobs()).To(BeEmpty())
	run(restart(false, false, 0))
	Expect(root.Status.PlannerExecution).To(Equal(intent))
	Expect(jobs()).To(BeEmpty())

	By("losing the Job create response after the API server persisted the suspended planner")
	lost := errors.New("injected loss of planner Job create response")
	dispatching := restart(false, true, 0)
	dispatching.Client = interruptedChildCreate{Client: k8sClient, fault: lost}
	Expect(reconcile(dispatching)).To(MatchError(lost))
	pending := jobs()
	Expect(pending).To(HaveLen(1))
	Expect(pending[0].UID).NotTo(BeEmpty())
	Expect(pending[0].Spec.Suspend).To(HaveValue(BeTrue()))
	Expect(metav1.IsControlledBy(&pending[0], root)).To(BeTrue())
	unbound := root.Status.PlannerExecution.DeepCopy()
	Expect(unbound.ID).To(Equal(intent.ID))
	Expect(unbound.JobName).To(Equal(pending[0].Name))
	Expect(unbound.JobUID).To(BeEmpty())
	Expect(unbound.DispatchStartedAt).NotTo(BeNil())
	Expect(unbound.Reservation).NotTo(BeNil())
	GinkgoWriter.Printf("unbound execution=%s suspendedJob=%s reserved=%d\n", unbound.ID, pending[0].UID, unbound.Reservation.Cents)

	By("leaving the suspended Job untouched while dispatch is disabled")
	run(restart(false, false, 250))
	Expect(root.Status.PlannerExecution).To(Equal(unbound))
	Expect(jobs()).To(ConsistOf(pending[0]))

	By("binding and starting the original Job with admission disabled")
	run(restart(false, true, 250))
	active := jobs()
	Expect(active).To(HaveLen(1))
	job := &active[0]
	Expect(job.UID).To(Equal(pending[0].UID))
	Expect(metav1.IsControlledBy(job, root)).To(BeTrue())
	Expect(job.Spec.Suspend).To(HaveValue(BeFalse()))
	Expect(root.Status.PlannerExecution.ID).To(Equal(intent.ID))
	Expect(root.Status.PlannerExecution.JobUID).To(Equal(string(job.UID)))
	Expect(root.Status.PlannerExecution.Reservation).To(Equal(unbound.Reservation))
	GinkgoWriter.Printf("import source=%s project=%s stage=%s execution=%s job=%s\n", artifact.SourceUID, project.UID, root.UID, intent.ID, job.UID)

	By("dispatching the legacy source planner while the imported planner has a live reservation")
	legacy := reconcileLegacySource(source, project.Name, true, true)
	Expect(legacy.UID).NotTo(Equal(job.UID))
	Expect(jobs()).To(HaveLen(2))
	Expect(root.Status.PlannerExecution.OwnerUID).To(Equal(string(root.UID)))
	GinkgoWriter.Printf("concurrent source=%s legacyJob=%s stageJob=%s\n", source.UID, legacy.UID, job.UID)
	By("recovering a lost planner Job with both switches off")
	stopped := restart(false, false, 250)
	Expect(k8sClient.Delete(ctx, job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	run(stopped)
	Expect(root.Status.PlannerExecution.State).To(Equal("Unknown"))
	Expect(root.Status.PlannerExecution.SettledCostCents).To(HaveValue(Equal(int64(250))))
	ref, receipt, err := stage.ReadPlannerExecutionSettlement(ctx, repo, root)
	Expect(err).NotTo(HaveOccurred())
	Expect(receipt.Execution).To(Equal(*root.Status.PlannerExecution))
	run(restart(true, false, 0))
	replayed, saved, err := stage.ReadPlannerExecutionSettlement(ctx, repo, root)
	Expect(err).NotTo(HaveOccurred())
	Expect(replayed).To(Equal(ref))
	Expect(saved).To(Equal(receipt))
	Expect(saved.Execution.JobUID).To(Equal(string(job.UID)))
	GinkgoWriter.Printf("replayed execution=%s job=%s settlement=%s\n", saved.Execution.ID, saved.Execution.JobUID, ref.SHA256)
	Expect(root.Status.PlannerExecution.ID).To(Equal(intent.ID))
	Expect(root.Status.PlannerExecution.Settled).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
	Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
	By("retaining only the original legacy planner across Stage rollback")
	for _, switches := range [][2]bool{{false, true}, {true, false}, {false, false}} {
		current := reconcileLegacySource(source, project.Name, switches[0], switches[1])
		Expect(current.UID).To(Equal(legacy.UID))
		Expect(current.Spec).To(Equal(legacy.Spec))
		Expect(jobs()).To(ConsistOf(HaveField("UID", legacy.UID)))
	}
	Expect(k8sClient.Delete(ctx, legacy, client.Preconditions{UID: &legacy.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	Expect(jobs()).To(BeEmpty())
}

func reconcileLegacySource(source *tidev1.Project, pvc string, admission, dispatch bool) *batchv1.Job {
	GinkgoHelper()
	r := &controller.ProjectReconciler{
		Client: k8sClient, Scheme: k8sClient.Scheme(), SharedPVCName: pvc,
		StageAdmissionEnabled: admission, StageDispatchEnabled: dispatch,
		Deps: controller.PlannerReconcilerDeps{
			Dispatcher: &stubDispatcher{}, SigningKey: testSigningKey, CredproxyImage: testCredproxyImage,
			HelmProviderDefaults: controller.ProviderDefaults{Image: testSubagentImage},
		},
	}
	key := client.ObjectKeyFromObject(source)
	jobKey := client.ObjectKey{Namespace: source.Namespace, Name: fmt.Sprintf("tide-project-%s-1", source.UID)}
	var job batchv1.Job
	Eventually(func(g Gomega) {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(k8sClient.Get(ctx, jobKey, &job)).To(Succeed())
	}, "15s", "100ms").Should(Succeed())
	Expect(metav1.IsControlledBy(&job, source)).To(BeTrue())
	env := decodeEnvelopeFromJob(&job)
	Expect(env.Level).To(Equal("project"))
	Expect(env.Provider.Model).To(Equal("legacy-planner"))
	Expect(job.Labels["tideproject.k8s/level"]).To(Equal("project"))
	var actual tidev1.Project
	Expect(k8sClient.Get(ctx, key, &actual)).To(Succeed())
	Expect(actual.UID).To(Equal(source.UID))
	Expect(actual.Spec).To(Equal(source.Spec))
	Expect(actual.Status.StageRootAdmission).To(BeNil())
	Expect(actual.Status.Budget.CostSpentCents).To(Equal(int64(39)))
	return &job
}
