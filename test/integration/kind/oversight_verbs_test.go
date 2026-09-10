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

// oversight_verbs_test.go — Layer B real-pod proofs for the three oversight
// verbs (Phase 62 OVR-01/OVR-05): a real Pod dying under `tide cull`, a real
// budget-exhaustion park that stays scoped to its own subtree, and a real
// rescope hold that stops new dispatch under the named node — each paired
// with an unaffected sibling so a globally-destructive regression fails
// (T-62-13-01).
//
// TestOversightCullKillsInFlightPod / TestOversightBudgetEnvelopeParksSubtreeOnly /
// TestOversightRescopeHoldsDispatchUnderNode are deliberately PLAIN go tests
// (not Ginkgo specs folded into TestIntegrationKind's suite): the plan's own
// acceptance criteria require `go test ... -run TestOversight...` to select
// and exercise real assertions in isolation — a Ginkgo It() block cannot be
// selected by go test's -run at all (CLAUDE.md's own documented "-run
// silently no-ops on zero matches" gotcha), so satisfying that criterion
// honestly (not via a vacuous zero-match "pass") requires a literal top-level
// Test function. This mirrors egress_policy_test.go's precedent exactly: it
// does not touch the package-level ctx/cancel/kubeconfigPath/k8sClient vars
// suite_test.go's BeforeSuite/AfterSuite own (Go does not guarantee this
// file's Test functions run before, after, or instead of TestIntegrationKind
// in the same `go test` invocation), reuses egress_policy_test.go's own
// local-ctx cluster/CRD/cert-manager bootstrap helpers (same package, no
// egress-specific behavior in them), and reuses suite_test.go's
// helmControllerArgs (a pure function) for the shared "tide" release so no
// second controller image/value set needs to be maintained. The kind cluster
// itself (kindClusterName) and the "tide" helm release are the SAME shared
// ones every other Layer B file uses — idempotent create-or-reuse, so this
// costs at most one extra `helm upgrade --install` per test function, never
// a second cluster (T-62-13-03).
package kind_integration

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// -----------------------------------------------------------------------
// Shared bootstrap (per-test-function; see file doc comment for why this
// does not reuse the package-level suite vars).
// -----------------------------------------------------------------------

// oversightEnv bundles one standalone test function's local cluster access —
// its own bounded ctx, kubeconfig path, and typed client — so every helper
// below takes an *oversightEnv receiver instead of repeating three params.
type oversightEnv struct {
	t          *testing.T
	ctx        context.Context
	kubeconfig string
	cli        client.Client
}

// oversightNewEnv skips per WR-09/T-62-13 precedent when prerequisites are
// missing, then stands up (or reuses) the shared kind cluster + CRDs +
// cert-manager + the "tide" helm release, and returns a ready oversightEnv.
func oversightNewEnv(t *testing.T) *oversightEnv {
	t.Helper()
	if os.Getenv("SKIP_KIND_TESTS") == "true" {
		t.Skip("SKIP_KIND_TESTS=true; skipping Layer B kind tests")
	}
	if testing.Short() {
		t.Skip("skipping kind integration tests in short mode")
	}
	for _, bin := range []string{"kind", "docker", "helm", "kubectl"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not found in PATH; skipping live oversight test (install kind v0.31+, Docker, Helm 3, kubectl)", bin)
		}
	}

	bctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	t.Cleanup(cancel)

	egressEnsureKindCluster(t, bctx)
	kubeconfig := egressGetKindKubeconfig(t, bctx)
	egressApplyCRDs(t, bctx, kubeconfig)
	egressInstallCertManager(t, bctx, kubeconfig)

	if err := tideprojectv1alpha3.AddToScheme(scheme.Scheme); err != nil {
		t.Fatalf("register TIDE scheme: %v", err)
	}
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		t.Fatalf("build rest.Config from kubeconfig: %v", err)
	}
	cli, err := client.New(cfg, client.Options{Scheme: scheme.Scheme})
	if err != nil {
		t.Fatalf("build controller-runtime client: %v", err)
	}

	chartDir := egressChartDir(t)
	nonce := fmt.Sprintf("%d", time.Now().UnixNano())
	helmCmd := exec.CommandContext(bctx, "helm", oversightHelmArgs(chartDir, kubeconfig, nonce)...)
	if out, err := helmCmd.CombinedOutput(); err != nil {
		t.Fatalf("helm upgrade --install tide failed: %v\n%s", err, out)
	}
	oversightWaitControllerReady(t, bctx, kubeconfig)

	return &oversightEnv{t: t, ctx: bctx, kubeconfig: kubeconfig, cli: cli}
}

// oversightHelmArgs reuses helmControllerArgs (suite_test.go, a pure
// function apart from its embedded package-level kubeconfigPath) and
// substitutes this env's own local kubeconfig in place of the package var —
// the one seam that pure function cannot be called with directly.
func oversightHelmArgs(chartDir, kubeconfig, rolloutNonce string) []string {
	args := helmControllerArgs(chartDir, rolloutNonce)
	for i, a := range args {
		if a == "--kubeconfig" && i+1 < len(args) {
			args[i+1] = kubeconfig
		}
	}
	return args
}

// oversightWaitControllerReady polls up to 90s for the shared controller
// Deployment to report 1 ready replica — mirrors waitForControllerReady's
// core loop (suite_test.go), parameterized on a local kubeconfig, using
// wait.PollUntilContextTimeout rather than a raw sleep loop.
func oversightWaitControllerReady(t *testing.T, ctx context.Context, kubeconfig string) {
	t.Helper()
	err := wait.PollUntilContextTimeout(ctx, 2*time.Second, 90*time.Second, true, func(pctx context.Context) (bool, error) {
		cmd := exec.CommandContext(pctx, "kubectl", "--kubeconfig", kubeconfig,
			"get", "deployment", kindControllerDeployment, "-n", kindControllerNamespace,
			"-o", "jsonpath={.status.readyReplicas}")
		out, cerr := cmd.Output()
		return cerr == nil && strings.TrimSpace(string(out)) == "1", nil
	})
	if err != nil {
		t.Fatalf("%s not ready in namespace %q after 90s", kindControllerDeployment, kindControllerNamespace)
	}
}

// applyYAML applies a YAML document via kubectl stdin against e's kubeconfig.
func (e *oversightEnv) applyYAML(yamlDoc string) error {
	cmd := exec.CommandContext(e.ctx, "kubectl", "--kubeconfig", e.kubeconfig, "apply", "-f", "-", "--timeout=30s")
	cmd.Stdin = strings.NewReader(yamlDoc)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubectl apply failed: %w\n%s", err, out)
	}
	return nil
}

// createNamespace creates ns plus every namespace-local resource a Task
// dispatch Job's PodSpec references by name (tide-subagent SA, tide-projects
// PVC, mirrored tide-signing-key, and a dummy tide-provider-secret) —
// mirrors createNamespace/ensureProviderSecret (failure_test.go/
// suite_test.go), parameterized on e's local ctx/kubeconfig.
func (e *oversightEnv) createNamespace(ns string) {
	e.t.Helper()
	if err := e.applyYAML(fmt.Sprintf("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: %s\n", ns)); err != nil {
		e.t.Fatalf("create namespace %s: %v", ns, err)
	}
	if err := e.applyYAML(fmt.Sprintf(
		"apiVersion: v1\nkind: ServiceAccount\nmetadata:\n  name: tide-subagent\n  namespace: %s\nautomountServiceAccountToken: true\n",
		ns)); err != nil {
		e.t.Fatalf("create tide-subagent SA in %s: %v", ns, err)
	}
	if err := e.applyYAML(fmt.Sprintf(
		"apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata:\n  name: tide-projects\n  namespace: %s\nspec:\n  accessModes:\n    - ReadWriteOnce\n  resources:\n    requests:\n      storage: 1Gi\n",
		ns)); err != nil {
		e.t.Fatalf("create tide-projects PVC in %s: %v", ns, err)
	}
	keyData := e.signingKeyData()
	if err := e.applyYAML(fmt.Sprintf(
		"apiVersion: v1\nkind: Secret\nmetadata:\n  name: tide-signing-key\n  namespace: %s\ntype: Opaque\ndata:\n  TIDE_SIGNING_KEY: %s\n",
		ns, keyData)); err != nil {
		e.t.Fatalf("mirror tide-signing-key into %s: %v", ns, err)
	}
	// Dummy key — the stub subagent never makes a real provider call.
	if err := e.applyYAML(fmt.Sprintf(
		"apiVersion: v1\nkind: Secret\nmetadata:\n  name: tide-provider-secret\n  namespace: %s\ntype: Opaque\ndata:\n  ANTHROPIC_API_KEY: dGVzdC1hcGkta2V5LXN0dWItc3ViYWdlbnQtZG9lcy1ub3QtdXNlLWl0\n",
		ns)); err != nil {
		e.t.Fatalf("create tide-provider-secret in %s: %v", ns, err)
	}
	// 62-15: TestOversightRescopeSupersedeSparesAnchor is the first
	// oversightEnv fixture whose planner re-dispatch reaches a real reporter
	// Job (to materialize the fresh re-plan's Plan/Task) — without this RBAC
	// the reporter Job's pod cannot start ("serviceaccount tide-reporter not
	// found") and the anchor never leaves its held state (62-14 RESULT.md §0
	// lesson 1). tide-push RBAC is included too, though this spec's fixture
	// carries no Spec.Git (triggerArtifactPush no-ops on a nil Spec.Git) —
	// mirrors 62-14's own live-proof namespace exactly and costs nothing
	// extra for the other three specs sharing this helper.
	e.ensurePushSARBAC(ns)
	e.ensureReporterSARBAC(ns)
}

// ensurePushSARBAC creates the tide-push ServiceAccount + Role + RoleBinding
// in ns — mirrors failure_test.go's package-level ensurePushSARBAC,
// parameterized on e's local ctx/kubeconfig instead of the package-level
// applyYAML/ctx this file's other Test functions deliberately do not touch.
func (e *oversightEnv) ensurePushSARBAC(ns string) {
	e.t.Helper()
	rbacYAML := fmt.Sprintf(`apiVersion: v1
kind: ServiceAccount
metadata:
  name: tide-push
  namespace: %s
automountServiceAccountToken: true
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: tide-push
  namespace: %s
rules:
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["get"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: tide-push
  namespace: %s
subjects:
  - kind: ServiceAccount
    name: tide-push
    namespace: %s
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: tide-push
`, ns, ns, ns, ns)
	if err := e.applyYAML(rbacYAML); err != nil {
		e.t.Fatalf("apply tide-push RBAC in %s: %v", ns, err)
	}
}

// ensureReporterSARBAC creates the tide-reporter ServiceAccount + Role +
// RoleBinding in ns — mirrors failure_test.go's package-level
// ensureReporterSARBAC, parameterized on e's local ctx/kubeconfig.
func (e *oversightEnv) ensureReporterSARBAC(ns string) {
	e.t.Helper()
	rbacYAML := fmt.Sprintf(`apiVersion: v1
kind: ServiceAccount
metadata:
  name: tide-reporter
  namespace: %s
automountServiceAccountToken: true
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: tide-reporter
  namespace: %s
rules:
  - apiGroups: ["tideproject.k8s"]
    resources: ["milestones", "phases", "plans", "tasks", "waves"]
    verbs: ["create", "get", "list"]
  - apiGroups: ["tideproject.k8s"]
    resources: ["projects"]
    verbs: ["get"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: tide-reporter
  namespace: %s
subjects:
  - kind: ServiceAccount
    name: tide-reporter
    namespace: %s
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: tide-reporter
`, ns, ns, ns, ns)
	if err := e.applyYAML(rbacYAML); err != nil {
		e.t.Fatalf("apply tide-reporter RBAC in %s: %v", ns, err)
	}
}

// signingKeyData reads the helm-created tide-signing-key Secret's data out
// of kindControllerNamespace, for mirroring into a per-test namespace.
func (e *oversightEnv) signingKeyData() string {
	e.t.Helper()
	cmd := exec.CommandContext(e.ctx, "kubectl", "--kubeconfig", e.kubeconfig,
		"get", "secret", "tide-signing-key", "-n", kindControllerNamespace,
		"-o", "jsonpath={.data.TIDE_SIGNING_KEY}")
	out, err := cmd.Output()
	if err != nil {
		e.t.Fatalf("read tide-signing-key from %s: %v", kindControllerNamespace, err)
	}
	keyData := strings.TrimSpace(string(out))
	if keyData == "" {
		e.t.Fatalf("tide-signing-key secret in %s has empty data.TIDE_SIGNING_KEY", kindControllerNamespace)
	}
	return keyData
}

// deleteNamespace fire-and-forgets namespace teardown with a fresh
// background context (mirrors deleteNamespace's suite_test.go precedent).
func (e *oversightEnv) deleteNamespace(ns string) {
	if os.Getenv("KEEP_KIND_NAMESPACES") == "true" {
		e.t.Logf("KEEP_KIND_NAMESPACES=true; keeping namespace %s for debug inspection", ns)
		return
	}
	cmd := exec.CommandContext(context.Background(), "kubectl", "--kubeconfig", e.kubeconfig,
		"delete", "namespace", ns, "--ignore-not-found=true", "--timeout=30s")
	_, _ = cmd.CombinedOutput()
}

// createFixture persists obj via e's local client, treating AlreadyExists as
// success — mirrors createFixture's (fixtures_test.go) idempotency contract.
func (e *oversightEnv) createFixture(obj client.Object) {
	e.t.Helper()
	if err := e.cli.Create(e.ctx, obj); err != nil && !apierrors.IsAlreadyExists(err) {
		e.t.Fatalf("create fixture %T %q: %v", obj, obj.GetName(), err)
	}
}

// -----------------------------------------------------------------------
// Bounded polling — plain go test equivalents of Ginkgo's Eventually/
// Consistently, built on k8s.io/apimachinery/pkg/util/wait (a Ticker-based
// poll loop, never a raw fixed-duration pause) rather than Gomega: a
// standalone Test function in this package must not touch Gomega's global
// default fail handler, which TestIntegrationKind's RegisterFailHandler(Fail)
// also installs process-wide — the exact hidden-ordering coupling
// egress_policy_test.go's own file doc comment warns against.
// -----------------------------------------------------------------------

// eventually polls cond every interval until it returns (true, _) or timeout
// elapses, failing the test with the last observed message on timeout.
func (e *oversightEnv) eventually(timeout, interval time.Duration, desc string, cond func() (bool, string)) {
	e.t.Helper()
	var lastMsg string
	err := wait.PollUntilContextTimeout(e.ctx, interval, timeout, true, func(_ context.Context) (bool, error) {
		ok, msg := cond()
		lastMsg = msg
		return ok, nil
	})
	if err != nil {
		e.t.Fatalf("timed out after %s waiting for: %s (last observed: %s)", timeout, desc, lastMsg)
	}
}

// consistently polls cond every interval across the whole duration, failing
// immediately the first time cond returns (false, _). A clean context-deadline
// exit (wait.Interrupted) is the SUCCESS case here — it means cond held true
// for the entire window without ever reporting false.
func (e *oversightEnv) consistently(duration, interval time.Duration, desc string, cond func() (bool, string)) {
	e.t.Helper()
	err := wait.PollUntilContextTimeout(e.ctx, interval, duration, true, func(_ context.Context) (bool, error) {
		ok, msg := cond()
		if !ok {
			return false, fmt.Errorf("%s", msg)
		}
		return false, nil // never "done" early — keep polling until the window elapses
	})
	if err != nil && !wait.Interrupted(err) {
		e.t.Fatalf("condition broke during consistently-window: %s (%v)", desc, err)
	}
}

// -----------------------------------------------------------------------
// Live-object read/patch helpers shared by all three specs.
// -----------------------------------------------------------------------

// stampPlanValidated patches Plan.Status.ValidationState="Validated" on the
// named directly-applied stub Plan. Production stamps Validated from
// planner-Job completion (plan_controller.go handlePlannerJobCompletion),
// the reporter follow-up, or the import flow — a fixture-created Plan
// bypasses all three, and reconcileWaveMaterialization's Step-1 gate is a
// silent no-op until the stamp lands. Mirrors integration_miss_test.go's
// stampPlanValidated / tidepool_ceiling_test.go's inline precedent.
func (e *oversightEnv) stampPlanValidated(ns, name string) {
	e.t.Helper()
	e.eventually(30*time.Second, time.Second, fmt.Sprintf("Plan %s/%s ValidationState=Validated stamp", ns, name), func() (bool, string) {
		var pl tideprojectv1alpha3.Plan
		if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &pl); err != nil {
			return false, err.Error()
		}
		if pl.Status.ValidationState == "Validated" {
			return true, ""
		}
		patch := client.MergeFrom(pl.DeepCopy())
		pl.Status.ValidationState = "Validated"
		if err := e.cli.Status().Patch(e.ctx, &pl, patch); err != nil {
			return false, err.Error()
		}
		return true, ""
	})
}

func (e *oversightEnv) taskUID(ns, name string) string {
	e.t.Helper()
	var t tideprojectv1alpha3.Task
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &t); err != nil {
		e.t.Fatalf("get Task %s/%s: %v", ns, name, err)
	}
	return string(t.UID)
}

func (e *oversightEnv) taskPhase(ns, name string) string {
	var t tideprojectv1alpha3.Task
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &t); err != nil {
		return ""
	}
	return t.Status.Phase
}

func (e *oversightEnv) planPhase(ns, name string) string {
	var pl tideprojectv1alpha3.Plan
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &pl); err != nil {
		return ""
	}
	return pl.Status.Phase
}

// phasePhase returns the named live Phase's Status.Phase, or "" if unreadable.
func (e *oversightEnv) phasePhase(ns, name string) string {
	var ph tideprojectv1alpha3.Phase
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &ph); err != nil {
		return ""
	}
	return ph.Status.Phase
}

// milestonePhase returns the named live Milestone's Status.Phase, or "" if unreadable.
func (e *oversightEnv) milestonePhase(ns, name string) string {
	var ms tideprojectv1alpha3.Milestone
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &ms); err != nil {
		return ""
	}
	return ms.Status.Phase
}

// freshChildPlanUnderPhase returns the name of a live Plan in ns whose
// Spec.PhaseRef matches phaseRef and which does NOT carry
// owner.LabelSupersededByRescope — the fresh re-plan's own output
// (dispatchPlannerSuccess's deterministic "stub-plan-1" for a phase-level
// planner dispatch), distinct from the old, rescope-superseded Plan. Returns
// "" if none is found yet.
func (e *oversightEnv) freshChildPlanUnderPhase(ns, phaseRef string) string {
	var plans tideprojectv1alpha3.PlanList
	if err := e.cli.List(e.ctx, &plans, client.InNamespace(ns)); err != nil {
		return ""
	}
	for i := range plans.Items {
		p := &plans.Items[i]
		if p.Spec.PhaseRef != phaseRef {
			continue
		}
		if _, superseded := p.Labels[owner.LabelSupersededByRescope]; superseded {
			continue
		}
		return p.Name
	}
	return ""
}

// tideApprove invokes the REAL `tide approve` binary (D-62-15d: the plan's
// live re-lap requires the actual CLI-triggered approve path, not a direct
// annotation patch — Task 1's RED-first regression already covers the
// direct-patch seam). Fatals on a non-zero exit; callers that need to Skip
// when the binary is unbuilt should call resolveTideBinary() themselves
// before this is ever invoked (mirrors import_resume_test.go's own
// BeforeEach-time Skip, not a Skip buried inside a poll callback).
func (e *oversightEnv) tideApprove(tideBin, ns, project string) {
	e.t.Helper()
	cmd := exec.CommandContext(e.ctx, tideBin, "--kubeconfig", e.kubeconfig, "-n", ns, "approve", project)
	if out, err := cmd.CombinedOutput(); err != nil {
		e.t.Fatalf("tide approve %s -n %s failed: %v\n%s", project, ns, err, out)
	}
}

// awaitTaskRunning polls until the named Task's Status.Phase reaches Running
// — dispatch created and scheduled its Pod.
func (e *oversightEnv) awaitTaskRunning(ns, name string) {
	e.t.Helper()
	e.eventually(90*time.Second, 2*time.Second, fmt.Sprintf("Task %s/%s reaches Running", ns, name), func() (bool, string) {
		phase := e.taskPhase(ns, name)
		return phase == tideprojectv1alpha3.LevelPhaseRunning, "phase=" + phase
	})
}

// podCountForTaskUID counts live Pods labelled with taskUID (the executor
// Job's own label — tideproject.k8s/task-uid, taskUIDLabel in
// tidepool_ceiling_test.go).
func (e *oversightEnv) podCountForTaskUID(ns, taskUID string) int {
	var pods corev1.PodList
	if err := e.cli.List(e.ctx, &pods, client.InNamespace(ns), client.MatchingLabels{taskUIDLabel: taskUID}); err != nil {
		return -1
	}
	return len(pods.Items)
}

// anyPodRunningForTaskUID reports whether at least one Pod labelled with
// taskUID is currently Running.
func (e *oversightEnv) anyPodRunningForTaskUID(ns, taskUID string) bool {
	var pods corev1.PodList
	if err := e.cli.List(e.ctx, &pods, client.InNamespace(ns), client.MatchingLabels{taskUIDLabel: taskUID}); err != nil {
		return false
	}
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning {
			return true
		}
	}
	return false
}

// jobCountForTaskUID counts dispatch Jobs labelled with taskUID.
func (e *oversightEnv) jobCountForTaskUID(ns, taskUID string) int {
	var jobs batchv1.JobList
	if err := e.cli.List(e.ctx, &jobs, client.InNamespace(ns), client.MatchingLabels{taskUIDLabel: taskUID}); err != nil {
		return -1
	}
	return len(jobs.Items)
}

// cullPlan fetches the named live Plan and applies withCullMarker() via a
// MergeFrom patch — the direct-seed trigger cull_cascade.go's
// collectCullSeeds looks for.
func (e *oversightEnv) cullPlan(ns, name string) {
	e.t.Helper()
	var pl tideprojectv1alpha3.Plan
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &pl); err != nil {
		e.t.Fatalf("get Plan %s/%s: %v", ns, name, err)
	}
	original := pl.DeepCopy()
	withCullMarker()(&pl)
	if err := e.cli.Patch(e.ctx, &pl, client.MergeFrom(original)); err != nil {
		e.t.Fatalf("patch spec.culled on Plan %s/%s: %v", ns, name, err)
	}
}

// nudgePhaseReconcile patches a harmless test-only annotation on the named
// live Phase to force an immediate re-reconcile via PhaseReconciler's own
// self-Watches(&Phase{}, ..., AnnotationChangedPredicate{}) (phase_controller.go
// SetupWithManager — the same seam approve/reject annotations use). Step 4d's
// budget-envelope evaluation runs unconditionally on every Phase reconcile,
// but Phase does not watch Task directly, so noticing a descendant Task's
// fresh reservation otherwise depends on an indirect Plan-status cascade
// whose latency grows sharply under cluster contention (observed live:
// TestOversightBudgetEnvelopeParksSubtreeOnly's condition-wait exceeded even
// a 240s window when run inside the full kind suite, though it cleared in
// under 95s standalone) — the SAME class of failure recurring is a signal to
// fix the trigger, not keep raising the timeout (CLAUDE.md "Stop
// Brute-Forcing"). Forcing the watch directly makes the wait deterministic
// regardless of what else the cluster is doing.
func (e *oversightEnv) nudgePhaseReconcile(ns, name string) {
	e.t.Helper()
	var ph tideprojectv1alpha3.Phase
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &ph); err != nil {
		e.t.Fatalf("get Phase %s/%s: %v", ns, name, err)
	}
	original := ph.DeepCopy()
	if ph.Annotations == nil {
		ph.Annotations = map[string]string{}
	}
	ph.Annotations["oversight-test/nudge"] = time.Now().UTC().Format(time.RFC3339Nano)
	if err := e.cli.Patch(e.ctx, &ph, client.MergeFrom(original)); err != nil {
		e.t.Fatalf("nudge-annotate Phase %s/%s: %v", ns, name, err)
	}
}

// rescopePhase fetches the named live Phase and applies
// withRescopeMarker(revision) via a MergeFrom patch — the trigger
// reconcileRescope's Step 1 (rescope_hold.go) reads off Spec.Rescope.
func (e *oversightEnv) rescopePhase(ns, name string, revision int64) {
	e.t.Helper()
	var ph tideprojectv1alpha3.Phase
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &ph); err != nil {
		e.t.Fatalf("get Phase %s/%s: %v", ns, name, err)
	}
	original := ph.DeepCopy()
	withRescopeMarker(revision)(&ph)
	if err := e.cli.Patch(e.ctx, &ph, client.MergeFrom(original)); err != nil {
		e.t.Fatalf("patch spec.rescope on Phase %s/%s: %v", ns, name, err)
	}
}

// raiseBudgetEnvelope fetches the named live Phase and applies
// withBudgetEnvelope(cents) via a MergeFrom patch — used to assert D-12a
// stickiness (raising the ceiling alone must not clear the park).
func (e *oversightEnv) raiseBudgetEnvelope(ns, name string, cents int64) {
	e.t.Helper()
	var ph tideprojectv1alpha3.Phase
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &ph); err != nil {
		e.t.Fatalf("get Phase %s/%s: %v", ns, name, err)
	}
	original := ph.DeepCopy()
	withBudgetEnvelope(cents)(&ph)
	if err := e.cli.Patch(e.ctx, &ph, client.MergeFrom(original)); err != nil {
		e.t.Fatalf("patch spec.budget on Phase %s/%s: %v", ns, name, err)
	}
}

// phaseCondition returns a deep copy of the named condition on the named
// live Phase, or nil if absent/unreadable.
func (e *oversightEnv) phaseCondition(ns, name, condType string) *metav1.Condition {
	var ph tideprojectv1alpha3.Phase
	if err := e.cli.Get(e.ctx, client.ObjectKey{Name: name, Namespace: ns}, &ph); err != nil {
		return nil
	}
	return meta.FindStatusCondition(ph.Status.Conditions, condType).DeepCopy()
}

func (e *oversightEnv) phaseConditionStatus(ns, name, condType string) metav1.ConditionStatus {
	c := e.phaseCondition(ns, name, condType)
	if c == nil {
		return ""
	}
	return c.Status
}

func (e *oversightEnv) phaseConditionReason(ns, name, condType string) string {
	c := e.phaseCondition(ns, name, condType)
	if c == nil {
		return ""
	}
	return c.Reason
}

// -----------------------------------------------------------------------
// Task 1: TestOversightCullKillsInFlightPod
// -----------------------------------------------------------------------

const (
	cullNS        = "oversight-cull-test"
	cullProject   = "cull-project"
	cullMilestone = "cull-milestone"
	cullPhase     = "cull-phase"
	cullPlanA     = "cull-plan-a"
	cullPlanB     = "cull-plan-b"
	cullTaskA     = "cull-task-a"
	cullTaskB     = "cull-task-b"
)

// TestOversightCullKillsInFlightPod proves, on a real kind cluster, that
// culling Plan A kills its Task's real dispatch Pod while Plan B's Pod (a
// sibling under the same Phase) keeps Running — the kill is scoped to the
// target's subtree, not global (T-62-13-01).
func TestOversightCullKillsInFlightPod(t *testing.T) {
	e := oversightNewEnv(t)
	e.createNamespace(cullNS)
	t.Cleanup(func() {
		if t.Failed() {
			dumpNamespaceStateWithKubeconfig(e.kubeconfig, cullNS)
		}
		e.deleteNamespace(cullNS)
	})

	e.createFixture(newStubProject(cullNS, cullProject,
		withTargetRepo("https://github.com/example/"+cullNS+".git"),
		withProviderSecret("tide-provider-secret"), withBudget(100000)))
	e.createFixture(newStubMilestone(cullNS, cullMilestone, cullProject))
	e.createFixture(newStubPhase(cullNS, cullPhase, cullMilestone))
	e.createFixture(newStubPlan(cullNS, cullPlanA, cullPhase, withPlanProjectLabel(cullProject)))
	e.createFixture(newStubPlan(cullNS, cullPlanB, cullPhase, withPlanProjectLabel(cullProject)))
	e.stampPlanValidated(cullNS, cullPlanA)
	e.stampPlanValidated(cullNS, cullPlanB)

	// D-62-13b: a generous wall-clock cap + wait-for-signal gives a
	// deterministic in-flight Pod (the stub subagent polls its release file
	// forever, never completing on its own — cmd/stub-subagent/main.go).
	e.createFixture(newStubTask(cullNS, cullTaskA, cullPlanA,
		withTaskProjectLabel(cullProject), withTestMode("wait-for-signal"), withWallClockCap(300)))
	e.createFixture(newStubTask(cullNS, cullTaskB, cullPlanB,
		withTaskProjectLabel(cullProject), withTestMode("wait-for-signal"), withWallClockCap(300)))

	e.awaitTaskRunning(cullNS, cullTaskA)
	e.awaitTaskRunning(cullNS, cullTaskB)

	taskAUID := e.taskUID(cullNS, cullTaskA)
	taskBUID := e.taskUID(cullNS, cullTaskB)

	e.eventually(60*time.Second, 2*time.Second, "cull-task-a has a Running Pod", func() (bool, string) {
		return e.anyPodRunningForTaskUID(cullNS, taskAUID), "no Running pod yet"
	})
	e.eventually(60*time.Second, 2*time.Second, "cull-task-b has a Running Pod", func() (bool, string) {
		return e.anyPodRunningForTaskUID(cullNS, taskBUID), "no Running pod yet"
	})

	planBPhaseBeforeCull := e.planPhase(cullNS, cullPlanB)

	e.cullPlan(cullNS, cullPlanA)

	// The kill: Plan A's Pod must disappear within a bounded wait.
	e.eventually(90*time.Second, 2*time.Second, "cull-task-a Pod is gone", func() (bool, string) {
		n := e.podCountForTaskUID(cullNS, taskAUID)
		return n == 0, fmt.Sprintf("pod count=%d", n)
	})

	// The scope: Plan B's Pod must NEVER go away — a one-sided assertion
	// would pass on a globally destructive cull (T-62-13-01).
	e.consistently(20*time.Second, 2*time.Second, "cull-task-b Pod stays Running", func() (bool, string) {
		ok := e.anyPodRunningForTaskUID(cullNS, taskBUID)
		return ok, "pod not Running"
	})

	e.eventually(60*time.Second, 2*time.Second, "Plan A reaches Culled", func() (bool, string) {
		p := e.planPhase(cullNS, cullPlanA)
		return p == tideprojectv1alpha3.LevelPhaseCulled, "phase=" + p
	})
	e.eventually(60*time.Second, 2*time.Second, "cull-task-a reaches Culled", func() (bool, string) {
		p := e.taskPhase(cullNS, cullTaskA)
		return p == tideprojectv1alpha3.LevelPhaseCulled, "phase=" + p
	})

	if got := e.planPhase(cullNS, cullPlanB); got != planBPhaseBeforeCull {
		t.Fatalf("Plan B's phase changed by the cull cascade: before=%q after=%q (must be unaffected — cull is scoped to Plan A)",
			planBPhaseBeforeCull, got)
	}
	if got := e.planPhase(cullNS, cullPlanB); got == tideprojectv1alpha3.LevelPhaseCulled {
		t.Fatalf("Plan B was marked Culled — the cull cascade leaked outside Plan A's subtree")
	}
}

// -----------------------------------------------------------------------
// Task 2: TestOversightBudgetEnvelopeParksSubtreeOnly /
// TestOversightRescopeHoldsDispatchUnderNode
// -----------------------------------------------------------------------

const (
	budgetNS        = "oversight-budget-test"
	budgetProject   = "budget-project"
	budgetMilestone = "budget-milestone"
	budgetPhaseA    = "budget-phase-a"
	budgetPhaseB    = "budget-phase-b"
	budgetPlanA     = "budget-plan-a"
	budgetPlanB     = "budget-plan-b"

	// budgetTinyEnvelopeCents sits below the manager's default
	// --budget-reserve-per-dispatch-cents (100, cmd/manager/main.go) so Phase
	// A's own tiny envelope is intact before its first Task dispatches
	// (committed 0 < 50) and breached the instant that Task's dispatch
	// reserves cost (committed >= 100 >= 50).
	budgetTinyEnvelopeCents = 50
)

// TestOversightBudgetEnvelopeParksSubtreeOnly proves, on a real kind
// cluster, that a breached Phase budget envelope parks exactly that Phase's
// subtree (no new dispatch Job under it) while a sibling Phase with no
// envelope keeps dispatching, and that raising the envelope alone does NOT
// clear the park (D-12a stickiness).
func TestOversightBudgetEnvelopeParksSubtreeOnly(t *testing.T) {
	e := oversightNewEnv(t)
	e.createNamespace(budgetNS)
	t.Cleanup(func() {
		if t.Failed() {
			dumpNamespaceStateWithKubeconfig(e.kubeconfig, budgetNS)
		}
		e.deleteNamespace(budgetNS)
	})

	e.createFixture(newStubProject(budgetNS, budgetProject,
		withTargetRepo("https://github.com/example/"+budgetNS+".git"),
		withProviderSecret("tide-provider-secret"), withBudget(100000)))
	e.createFixture(newStubMilestone(budgetNS, budgetMilestone, budgetProject))
	e.createFixture(newStubPhase(budgetNS, budgetPhaseA, budgetMilestone, withBudgetEnvelope(budgetTinyEnvelopeCents)))
	e.createFixture(newStubPhase(budgetNS, budgetPhaseB, budgetMilestone))
	e.createFixture(newStubPlan(budgetNS, budgetPlanA, budgetPhaseA, withPlanProjectLabel(budgetProject)))
	e.createFixture(newStubPlan(budgetNS, budgetPlanB, budgetPhaseB, withPlanProjectLabel(budgetProject)))
	e.stampPlanValidated(budgetNS, budgetPlanA)
	e.stampPlanValidated(budgetNS, budgetPlanB)

	// Phase A's first Task: wait-for-signal keeps its reservation alive
	// indefinitely (D-62-13b), so committed spend stays >= the tiny envelope
	// for the whole test — no race against settlement zeroing it out.
	e.createFixture(newStubTask(budgetNS, "budget-task-a1", budgetPlanA,
		withTaskProjectLabel(budgetProject), withTestMode("wait-for-signal"), withWallClockCap(300)))
	e.awaitTaskRunning(budgetNS, "budget-task-a1")

	// Phase B's sibling Task: no envelope, must keep flowing to completion.
	e.createFixture(newStubTask(budgetNS, "budget-task-b1", budgetPlanB,
		withTaskProjectLabel(budgetProject), withTestMode("success"), withWallClockCap(300)))
	e.awaitTaskRunning(budgetNS, "budget-task-b1")

	// Force PhaseReconciler to re-evaluate NOW rather than waiting on the
	// indirect Plan-status cascade its Owns(&Plan{}) watch depends on — Phase
	// does not watch Task directly, so under real cluster contention that
	// cascade's latency grew unbounded in a live run (a raised-timeout retry
	// hit the SAME failure at 240s that first appeared at 120s — the "stop
	// brute-forcing, fix the trigger" signal, not "raise it again").
	// nudgePhaseReconcile fires PhaseReconciler's own self-watch, making the
	// wait below deterministic regardless of what else the cluster is doing.
	e.nudgePhaseReconcile(budgetNS, budgetPhaseA)

	e.eventually(60*time.Second, 2*time.Second, "Phase A ConditionBudgetExhausted=True/SubtreeBudgetExhausted", func() (bool, string) {
		status := e.phaseConditionStatus(budgetNS, budgetPhaseA, tideprojectv1alpha3.ConditionBudgetExhausted)
		reason := e.phaseConditionReason(budgetNS, budgetPhaseA, tideprojectv1alpha3.ConditionBudgetExhausted)
		ok := status == metav1.ConditionTrue && reason == tideprojectv1alpha3.ReasonSubtreeBudgetExhausted
		return ok, fmt.Sprintf("status=%q reason=%q", status, reason)
	})

	// No new dispatch Job under the parked Phase: create a second,
	// independent (same-wave) Task under Plan A AFTER confirming the park,
	// so its own dispatch attempt is what checkOversightHolds must refuse.
	e.createFixture(newStubTask(budgetNS, "budget-task-a2", budgetPlanA,
		withTaskProjectLabel(budgetProject), withTestMode("success")))
	var a2UID string
	e.eventually(30*time.Second, time.Second, "budget-task-a2 materializes", func() (bool, string) {
		var task tideprojectv1alpha3.Task
		if err := e.cli.Get(e.ctx, client.ObjectKey{Name: "budget-task-a2", Namespace: budgetNS}, &task); err != nil {
			return false, err.Error()
		}
		a2UID = string(task.UID)
		return a2UID != "", "empty UID"
	})
	e.consistently(20*time.Second, 2*time.Second, "budget-task-a2 never dispatches a Job", func() (bool, string) {
		n := e.jobCountForTaskUID(budgetNS, a2UID)
		return n == 0, fmt.Sprintf("job count=%d", n)
	})
	if phase := e.taskPhase(budgetNS, "budget-task-a2"); phase == tideprojectv1alpha3.LevelPhaseRunning {
		t.Fatalf("budget-task-a2 reached Running while Phase A is budget-parked")
	}

	// The sibling keeps flowing in the same window.
	e.eventually(90*time.Second, 2*time.Second, "budget-task-b1 reaches Succeeded", func() (bool, string) {
		p := e.taskPhase(budgetNS, "budget-task-b1")
		return p == tideprojectv1alpha3.LevelPhaseSucceeded, "phase=" + p
	})

	// D-12a: raising the envelope alone must NOT clear the park.
	e.raiseBudgetEnvelope(budgetNS, budgetPhaseA, 1_000_000)
	e.consistently(20*time.Second, 2*time.Second, "ConditionBudgetExhausted stays True after raising the envelope", func() (bool, string) {
		status := e.phaseConditionStatus(budgetNS, budgetPhaseA, tideprojectv1alpha3.ConditionBudgetExhausted)
		return status == metav1.ConditionTrue, "status=" + string(status)
	})
}

const (
	rescopeNS        = "oversight-rescope-test"
	rescopeProject   = "rescope-project"
	rescopeMilestone = "rescope-milestone"
	rescopePhaseA    = "rescope-phase-a"
	rescopePhaseB    = "rescope-phase-b"
	rescopePlanA     = "rescope-plan-a"
	rescopePlanB     = "rescope-plan-b"
)

// TestOversightRescopeHoldsDispatchUnderNode proves, on a real kind cluster,
// that patching a rescope marker on Phase A stops new dispatch under it
// (ConditionRescopeHold=True) while a sibling Phase B keeps dispatching.
// Per D-62-13c this asserts the HOLD only — the full re-plan/supersede
// narrative belongs to 62-14's operator-driven run.
func TestOversightRescopeHoldsDispatchUnderNode(t *testing.T) {
	e := oversightNewEnv(t)
	e.createNamespace(rescopeNS)
	t.Cleanup(func() {
		if t.Failed() {
			dumpNamespaceStateWithKubeconfig(e.kubeconfig, rescopeNS)
		}
		e.deleteNamespace(rescopeNS)
	})

	e.createFixture(newStubProject(rescopeNS, rescopeProject,
		withTargetRepo("https://github.com/example/"+rescopeNS+".git"),
		withProviderSecret("tide-provider-secret"), withBudget(100000)))
	e.createFixture(newStubMilestone(rescopeNS, rescopeMilestone, rescopeProject))
	e.createFixture(newStubPhase(rescopeNS, rescopePhaseA, rescopeMilestone))
	e.createFixture(newStubPhase(rescopeNS, rescopePhaseB, rescopeMilestone))
	e.createFixture(newStubPlan(rescopeNS, rescopePlanA, rescopePhaseA, withPlanProjectLabel(rescopeProject)))
	e.createFixture(newStubPlan(rescopeNS, rescopePlanB, rescopePhaseB, withPlanProjectLabel(rescopeProject)))
	e.stampPlanValidated(rescopeNS, rescopePlanA)
	e.stampPlanValidated(rescopeNS, rescopePlanB)

	// Patch the rescope marker BEFORE any Task exists under Phase A — this
	// spec asserts the hold on NEW dispatch, not the in-flight kill (that is
	// TestOversightCullKillsInFlightPod's job and D-62-13c's own framing).
	e.rescopePhase(rescopeNS, rescopePhaseA, 1)

	e.eventually(60*time.Second, 2*time.Second, "Phase A ConditionRescopeHold=True", func() (bool, string) {
		status := e.phaseConditionStatus(rescopeNS, rescopePhaseA, tideprojectv1alpha3.ConditionRescopeHold)
		return status == metav1.ConditionTrue, "status=" + string(status)
	})

	// No new dispatch Job under the held Phase.
	e.createFixture(newStubTask(rescopeNS, "rescope-task-a1", rescopePlanA,
		withTaskProjectLabel(rescopeProject), withTestMode("success")))
	var a1UID string
	e.eventually(30*time.Second, time.Second, "rescope-task-a1 materializes", func() (bool, string) {
		var task tideprojectv1alpha3.Task
		if err := e.cli.Get(e.ctx, client.ObjectKey{Name: "rescope-task-a1", Namespace: rescopeNS}, &task); err != nil {
			return false, err.Error()
		}
		a1UID = string(task.UID)
		return a1UID != "", "empty UID"
	})
	e.consistently(20*time.Second, 2*time.Second, "rescope-task-a1 never dispatches a Job", func() (bool, string) {
		n := e.jobCountForTaskUID(rescopeNS, a1UID)
		return n == 0, fmt.Sprintf("job count=%d", n)
	})
	if phase := e.taskPhase(rescopeNS, "rescope-task-a1"); phase == tideprojectv1alpha3.LevelPhaseRunning {
		t.Fatalf("rescope-task-a1 reached Running while Phase A carries a rescope hold")
	}

	// The sibling keeps dispatching throughout.
	e.createFixture(newStubTask(rescopeNS, "rescope-task-b1", rescopePlanB,
		withTaskProjectLabel(rescopeProject), withTestMode("success")))
	e.eventually(90*time.Second, 2*time.Second, "rescope-task-b1 dispatches under the unheld sibling", func() (bool, string) {
		p := e.taskPhase(rescopeNS, "rescope-task-b1")
		return p == tideprojectv1alpha3.LevelPhaseRunning || p == tideprojectv1alpha3.LevelPhaseSucceeded, "phase=" + p
	})
}

// -----------------------------------------------------------------------
// Plan 62-15 Task 2: TestOversightRescopeSupersedeSparesAnchor
// -----------------------------------------------------------------------

const (
	rescopeSupersedeNS        = "oversight-rescope-supersede-test"
	rescopeSupersedeProject   = "rescope-supersede-project"
	rescopeSupersedeMilestone = "rescope-supersede-milestone"
	// rescopeSupersedeAnchor is the Milestone's ONLY Phase, so a roll-up one
	// level up (to the Milestone) is observable — mirrors the plan's fixture
	// requirement exactly (D-62-15 Task 2 action).
	rescopeSupersedeAnchor  = "rescope-supersede-anchor-phase"
	rescopeSupersedeOldPlan = "rescope-supersede-old-plan"
	rescopeSupersedeOldTask = "rescope-supersede-old-task"
)

// TestOversightRescopeSupersedeSparesAnchor proves, on a real kind cluster
// with a real reporter-materialized fresh re-plan, the full rescope
// narrative 62-14 RESULT.md §2c found broken: hold -> re-plan -> park
// despite auto -> approve (via the REAL tide binary) -> old subtree culled
// -> the anchor Phase AND its owning Milestone survive -> the fresh
// re-plan's own child Plan (no supersede label) has materialized —
// dispatch resumed. D-62-15d: approval fires immediately on first observing
// AwaitingApproval, reproducing the live incident's tight window rather
// than waiting for the reporter to safely finish (a spec that waits would
// pass on the unfixed binary and prove nothing).
func TestOversightRescopeSupersedeSparesAnchor(t *testing.T) {
	tideBin := resolveTideBinary()
	if tideBin == "" {
		t.Skip("tide binary not found; build with `make test-int-kind-prep` or set TIDE_BINARY")
	}

	e := oversightNewEnv(t)
	e.createNamespace(rescopeSupersedeNS)
	t.Cleanup(func() {
		if t.Failed() {
			dumpNamespaceStateWithKubeconfig(e.kubeconfig, rescopeSupersedeNS)
		}
		e.deleteNamespace(rescopeSupersedeNS)
	})

	// Applied LEAF-TO-ROOT (Task -> Plan -> Phase -> Milestone -> Project)
	// per 62-14 RESULT.md §0's apply-order lesson: a parent's FIRST reconcile
	// can fire before a later, separate Create() lands its child, so a
	// root-to-leaf apply order races the "already materialized, skip
	// dispatch" idempotency guard and the parent dispatches a REAL extra
	// planner on top of this fixture's own pre-made old Plan/Task —
	// confirmed live on the first attempt at this spec (the anchor's
	// pre-rescope Phase reconcile saw zero children and spawned its own
	// initial planner before the old Plan fixture landed).
	e.createFixture(newStubTask(rescopeSupersedeNS, rescopeSupersedeOldTask, rescopeSupersedeOldPlan,
		withTaskProjectLabel(rescopeSupersedeProject), withTestMode("wait-for-signal"), withWallClockCap(300)))
	e.createFixture(newStubPlan(rescopeSupersedeNS, rescopeSupersedeOldPlan, rescopeSupersedeAnchor,
		withPlanProjectLabel(rescopeSupersedeProject)))
	e.stampPlanValidated(rescopeSupersedeNS, rescopeSupersedeOldPlan)
	e.createFixture(newStubPhase(rescopeSupersedeNS, rescopeSupersedeAnchor, rescopeSupersedeMilestone))
	e.createFixture(newStubMilestone(rescopeSupersedeNS, rescopeSupersedeMilestone, rescopeSupersedeProject))
	e.createFixture(newStubProject(rescopeSupersedeNS, rescopeSupersedeProject,
		withTargetRepo("https://github.com/example/"+rescopeSupersedeNS+".git"),
		withProviderSecret("tide-provider-secret"), withBudget(100000)))

	// D-62-13b: wait-for-signal + a generous wall-clock cap (set above) gives
	// a deterministic in-flight Pod for the old Task before the rescope fires.
	e.awaitTaskRunning(rescopeSupersedeNS, rescopeSupersedeOldTask)
	oldTaskUID := e.taskUID(rescopeSupersedeNS, rescopeSupersedeOldTask)
	e.eventually(60*time.Second, 2*time.Second, "old task has a Running Pod", func() (bool, string) {
		return e.anyPodRunningForTaskUID(rescopeSupersedeNS, oldTaskUID), "no Running pod yet"
	})

	// Step 1: rescope the anchor to revision 1.
	e.rescopePhase(rescopeSupersedeNS, rescopeSupersedeAnchor, 1)

	// Step 2: ConditionRescopeHold=True/RescopeInProgress, and the old
	// Task's in-flight pod is gone (reconcileRescope Steps 1 + 3).
	e.eventually(60*time.Second, 2*time.Second, "anchor ConditionRescopeHold=True/RescopeInProgress", func() (bool, string) {
		status := e.phaseConditionStatus(rescopeSupersedeNS, rescopeSupersedeAnchor, tideprojectv1alpha3.ConditionRescopeHold)
		reason := e.phaseConditionReason(rescopeSupersedeNS, rescopeSupersedeAnchor, tideprojectv1alpha3.ConditionRescopeHold)
		ok := status == metav1.ConditionTrue && reason == tideprojectv1alpha3.ReasonRescopeInProgress
		return ok, fmt.Sprintf("status=%q reason=%q", status, reason)
	})
	e.eventually(90*time.Second, 2*time.Second, "old task's in-flight Pod is gone", func() (bool, string) {
		n := e.podCountForTaskUID(rescopeSupersedeNS, oldTaskUID)
		return n == 0, fmt.Sprintf("pod count=%d", n)
	})

	// Step 3 + 4: the anchor reaches AwaitingApproval DESPITE the project's
	// auto gate profile (rescopeForcesApprovalPark's unconditional override)
	// — approve via the REAL tide binary the instant it is first observed
	// (D-62-15d: tightest possible window, no settling wait).
	e.eventually(120*time.Second, 500*time.Millisecond,
		"anchor reaches AwaitingApproval, approved immediately via the real tide binary (D-62-15d)", func() (bool, string) {
			phase := e.phasePhase(rescopeSupersedeNS, rescopeSupersedeAnchor)
			if phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
				return false, "phase=" + phase
			}
			e.tideApprove(tideBin, rescopeSupersedeNS, rescopeSupersedeProject)
			return true, ""
		})

	// Step 5: the old Plan and old Task reach Culled.
	e.eventually(60*time.Second, 2*time.Second, "old plan reaches Culled", func() (bool, string) {
		p := e.planPhase(rescopeSupersedeNS, rescopeSupersedeOldPlan)
		return p == tideprojectv1alpha3.LevelPhaseCulled, "phase=" + p
	})
	e.eventually(60*time.Second, 2*time.Second, "old task reaches Culled", func() (bool, string) {
		p := e.taskPhase(rescopeSupersedeNS, rescopeSupersedeOldTask)
		return p == tideprojectv1alpha3.LevelPhaseCulled, "phase=" + p
	})

	// Step 6: the 62-14 §2c regression — a consistently window (not a single
	// point read), since the defect's own race manifested only within a
	// narrow window after approval.
	e.consistently(20*time.Second, 2*time.Second, "anchor Phase never reaches Culled", func() (bool, string) {
		p := e.phasePhase(rescopeSupersedeNS, rescopeSupersedeAnchor)
		return p != tideprojectv1alpha3.LevelPhaseCulled, "phase=" + p
	})
	e.consistently(20*time.Second, 2*time.Second, "owning Milestone never reaches Culled", func() (bool, string) {
		p := e.milestonePhase(rescopeSupersedeNS, rescopeSupersedeMilestone)
		return p != tideprojectv1alpha3.LevelPhaseCulled, "phase=" + p
	})

	// Step 7: ConditionRescopeHold removed and the fresh re-plan's own child
	// Plan (no supersede label) has materialized — dispatch resumed.
	e.eventually(30*time.Second, time.Second, "ConditionRescopeHold removed", func() (bool, string) {
		status := e.phaseConditionStatus(rescopeSupersedeNS, rescopeSupersedeAnchor, tideprojectv1alpha3.ConditionRescopeHold)
		return status != metav1.ConditionTrue, "status=" + string(status)
	})
	var freshPlan string
	e.eventually(60*time.Second, 2*time.Second, "fresh child Plan (no supersede label) materializes under the anchor", func() (bool, string) {
		freshPlan = e.freshChildPlanUnderPhase(rescopeSupersedeNS, rescopeSupersedeAnchor)
		return freshPlan != "", "no unlabeled child Plan found yet"
	})
	if freshPlan == rescopeSupersedeOldPlan {
		t.Fatalf("freshChildPlanUnderPhase returned the OLD plan %q — supersede label check is broken", freshPlan)
	}
}

// dumpNamespaceStateWithKubeconfig mirrors dumpNamespaceState
// (integration_miss_test.go) parameterized on a local kubeconfig instead of
// the package-level one, for this file's standalone Test functions.
func dumpNamespaceStateWithKubeconfig(kubeconfig, ns string) {
	dumpCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fmt.Printf("\n===== namespace state dump: %s =====\n", ns)
	for _, args := range [][]string{
		{"get", "project,milestone,phase,plan,task", "-n", ns, "-o", "wide"},
		{"get", "jobs", "-n", ns, "-o", "wide"},
		{"get", "pods", "-n", ns, "-o", "wide"},
		{"get", "events", "-n", ns, "--sort-by=.lastTimestamp"},
	} {
		cmd := exec.CommandContext(dumpCtx, "kubectl", append([]string{"--kubeconfig", kubeconfig}, args...)...)
		out, err := cmd.CombinedOutput()
		fmt.Printf("--- kubectl %s ---\n%s", strings.Join(args, " "), string(out))
		if err != nil {
			fmt.Printf("(kubectl error: %v)\n", err)
		}
	}
	fmt.Printf("===== end namespace state dump: %s =====\n\n", ns)
}
