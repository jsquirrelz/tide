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

// egress_policy_test.go — Layer B live-cluster proof for the D-10 egress
// boundary (Phase 57 plan 57-12, MIG-01, T-57-12-01..05).
//
// A rendered-YAML assertion can prove a NetworkPolicy + proxy Service exist;
// it cannot prove a real dispatch pod's outbound traffic is actually
// governed by them. This is the honest live check: install the chart with
// subagent.egress.enabled=true, deploy a throwaway pod carrying the SAME
// tideproject.k8s/role label the NetworkPolicy selects, and observe deny,
// allow, direct-egress-denial, and localhost-passthrough from inside it.
//
// TestEgressPolicyBoundary is deliberately a PLAIN go test (not a Ginkgo
// spec folded into TestIntegrationKind's suite): the plan's own acceptance
// criteria require `go test ... -run TestEgress` to work in isolation,
// skipping cleanly with no kind cluster, which only a distinct top-level
// Test function can satisfy. It does not touch the package-level
// ctx/cancel/kubeconfigPath/k8sClient vars suite_test.go's BeforeSuite/
// AfterSuite own — Go does not guarantee this file's Test function runs
// before, after, or instead of TestIntegrationKind in the same invocation,
// and sharing mutable suite state across that uncertain ordering is exactly
// the kind of hidden coupling CLAUDE.md's "NO FLAKE TOLERANCE" doctrine
// warns about. It reuses the read-only package constants (kindClusterName,
// kindControllerNamespace, certManagerVersion) and cluster.yaml, which carry
// no such ordering risk.
package kind_integration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	// egressAllowedHost is the ONE host allowlisted for this test's
	// planner class — a real, stable, third-party package-registry host
	// already curated in this chart's own packageManagers list
	// (hack/helm/egress-proxy.yaml's $pkgHosts), not example.com/
	// example.org: some sandboxed CI/dev networks sinkhole the IANA
	// example domains to a black-holed local address, which would
	// misreport a network-environment quirk as a policy failure.
	egressAllowedHost = "pypi.org"
	// egressDeniedHost is a second real, reachable host deliberately left
	// OFF the allowlist, so the deny case fails via the proxy ACL / the
	// NetworkPolicy — never via DNS, which is explicitly permitted.
	egressDeniedHost = "registry.npmjs.org"

	// egressProbeImage is the curl project's own published image
	// (github.com/curl/curl-container), pinned by digest — matching this
	// repo's existing third-party base-image pinning convention. BusyBox
	// wget (used elsewhere in this suite) only reads http_proxy/ftp_proxy
	// and never NO_PROXY, which the localhost-passthrough assertion below
	// depends on; curl honors HTTPS_PROXY/NO_PROXY correctly and reports
	// a distinguishable exit code for a proxy CONNECT denial (56) versus a
	// DNS failure (6), which the deny assertion depends on.
	egressProbeImage = "curlimages/curl:8.11.0@sha256:83a505ba2ba62f208ed6e410c268b7b9aa48f0f7b403c8108b9773b44199dbba"

	egressPodName            = "tide-egress-policy-probe"
	egressProbeContainer     = "probe"
	egressLoopbackContainer  = "loopback"
	egressLoopbackPort       = 8443
	egressPodRoleLabelKey    = "tideproject.k8s/role"
	egressPodRoleLabelValue  = "planner"
	egressProxyServiceDNS    = "tide-egress-proxy"
	egressNoProxyValue       = "127.0.0.1,localhost,::1,.svc,.svc.cluster.local"
	egressDeploymentName     = "tide-egress-proxy"
	egressLoopbackOKResponse = "tide-loopback-ok"
)

// TestEgressPolicyBoundary proves, on a live kind cluster, that the
// deny-all-except-{proxy,DNS} NetworkPolicy (plan 57-09) plus the
// hostname-ACL forward proxy (plans 57-05/57-09) plus the pod-side env
// wiring (plan 57-10) compose into a real enforcement boundary — not merely
// a set of objects that render correctly.
func TestEgressPolicyBoundary(t *testing.T) {
	if os.Getenv("SKIP_KIND_TESTS") == "true" {
		t.Skip("SKIP_KIND_TESTS=true; skipping Layer B kind tests")
	}
	if testing.Short() {
		t.Skip("skipping kind integration tests in short mode")
	}
	for _, bin := range []string{"kind", "docker", "helm", "kubectl"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not found in PATH; skipping live egress-policy test (install kind v0.31+, Docker, Helm 3, kubectl)", bin)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	egressEnsureKindCluster(t, ctx)
	kubeconfig := egressGetKindKubeconfig(t, ctx)
	egressApplyCRDs(t, ctx, kubeconfig)
	egressInstallCertManager(t, ctx, kubeconfig)

	chartDir := egressChartDir(t)

	// Restore the release to egress-DISABLED before this test returns.
	// t.Cleanup runs even on assertion failure, so a subsequent test/spec
	// in the same `go test` invocation never inherits the override — this
	// plan's own explicit instruction, and the reason a bare `defer` is not
	// enough (a t.Fatalf from inside a t.Run subtest unwinds that subtest
	// only, not the parent's defers, but t.Cleanup on the parent still
	// fires when the parent test function returns).
	t.Cleanup(func() {
		restoreCtx, restoreCancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer restoreCancel()
		if err := egressHelmApply(restoreCtx, kubeconfig, chartDir, false); err != nil {
			t.Logf("egress-policy cleanup: failed to restore chart to egress-disabled: %v", err)
		}
	})

	if err := egressHelmApply(ctx, kubeconfig, chartDir, true); err != nil {
		t.Fatalf("helm upgrade --install (egress enabled) failed: %v", err)
	}

	// Wait for the proxy Deployment to become Ready before asserting
	// anything — a not-yet-Ready proxy makes both the allow and deny cases
	// fail for the wrong reason, and a test that cannot distinguish
	// "blocked by policy" from "proxy not up" proves nothing.
	if err := egressWaitDeploymentReady(ctx, kubeconfig, kindControllerNamespace, egressDeploymentName, 90*time.Second); err != nil {
		t.Fatalf("%s Deployment did not become Ready: %v\n%s", egressDeploymentName, err, egressProxyDiagnostics(kubeconfig))
	}

	egressCreateProbePod(t, ctx, kubeconfig)
	t.Cleanup(func() {
		delCtx, delCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer delCancel()
		_ = exec.CommandContext(delCtx, "kubectl", "--kubeconfig", kubeconfig,
			"-n", kindControllerNamespace, "delete", "pod", egressPodName,
			"--ignore-not-found=true", "--timeout=20s").Run()
	})
	egressWaitPodReady(t, ctx, kubeconfig, 90*time.Second)

	// Deny: an outbound request (through the proxy) to a host NOT on the
	// allowlist must fail — and the failure must NOT be a DNS resolution
	// error, since DNS is explicitly permitted by the NetworkPolicy. A DNS
	// error here would mean the policy is wrong in a different way than
	// intended (T-57-12-01).
	t.Run("deny_unallowlisted_host_via_proxy", func(t *testing.T) {
		_, stderr, exitCode, err := egressExec(ctx, kubeconfig, egressProbeContainer,
			"curl", "-sS", "-o", "/dev/null", "--max-time", "10",
			"https://"+egressDeniedHost+"/")
		if err != nil {
			t.Fatalf("kubectl exec failed: %v", err)
		}
		if exitCode == 0 {
			t.Fatalf("expected the proxy to DENY %s (not on the allowlist), but curl exited 0", egressDeniedHost)
		}
		if exitCode == 6 || strings.Contains(stderr, "Could not resolve host") {
			t.Fatalf("deny case failed via DNS resolution (curl exit %d), not a proxy/connection refusal — "+
				"DNS is explicitly permitted, so this means the policy is wrong in a different way than intended\nstderr=%s",
				exitCode, stderr)
		}
		t.Logf("deny case: curl exited %d (expected nonzero, non-DNS) — stderr=%s", exitCode, stderr)
	})

	// Allow: an outbound request to the single allowlisted host must
	// succeed through the proxy.
	t.Run("allow_allowlisted_host_via_proxy", func(t *testing.T) {
		stdout, stderr, exitCode, err := egressExec(ctx, kubeconfig, egressProbeContainer,
			"curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", "15",
			"https://"+egressAllowedHost+"/")
		if err != nil {
			t.Fatalf("kubectl exec failed: %v", err)
		}
		if exitCode != 0 {
			t.Fatalf("expected the proxy to ALLOW the allowlisted host %s, curl exited %d\nstderr=%s",
				egressAllowedHost, exitCode, stderr)
		}
		httpCode := strings.TrimSpace(stdout)
		if !strings.HasPrefix(httpCode, "2") && !strings.HasPrefix(httpCode, "3") {
			t.Fatalf("expected a 2xx/3xx response from the allowlisted host %s, got http_code=%q", egressAllowedHost, httpCode)
		}
	})

	// Direct-egress denial: a request to the allowlisted host with the
	// proxy env vars UNSET must still fail — proving the NetworkPolicy,
	// not just the proxy ACL, is doing work (T-57-12-02). A test that only
	// exercises the proxy would pass even with the NetworkPolicy absent.
	t.Run("direct_egress_denied_without_proxy_env", func(t *testing.T) {
		_, stderr, exitCode, err := egressExec(ctx, kubeconfig, egressProbeContainer,
			"env", "-u", "HTTPS_PROXY", "-u", "https_proxy", "-u", "HTTP_PROXY", "-u", "http_proxy",
			"-u", "NO_PROXY", "-u", "no_proxy",
			"curl", "-sS", "-o", "/dev/null", "--max-time", "10",
			"https://"+egressAllowedHost+"/")
		if err != nil {
			t.Fatalf("kubectl exec failed: %v", err)
		}
		if exitCode == 0 {
			t.Fatalf("expected direct egress (proxy env unset) to the allowlisted host %s to be BLOCKED by the "+
				"NetworkPolicy, but curl succeeded — this means only the proxy ACL was proven, with the "+
				"NetworkPolicy absent or mis-selected (T-57-12-02)", egressAllowedHost)
		}
		t.Logf("direct-egress case: curl exited %d (expected nonzero — NetworkPolicy blocked it) — stderr=%s", exitCode, stderr)
	})

	// Localhost passthrough: a request to 127.0.0.1 must not be proxied,
	// even with the proxy env vars set — the credproxy-topology regression
	// guard from plan 57-10, observed live rather than asserted on a
	// PodSpec (T-57-12-03).
	t.Run("localhost_not_proxied", func(t *testing.T) {
		stdout, stderr, exitCode, err := egressExec(ctx, kubeconfig, egressProbeContainer,
			"curl", "-sS", "-o", "-", "--max-time", "10",
			fmt.Sprintf("http://127.0.0.1:%d/", egressLoopbackPort))
		if err != nil {
			t.Fatalf("kubectl exec failed: %v", err)
		}
		if exitCode != 0 {
			t.Fatalf("expected a request to 127.0.0.1 to succeed unproxied, curl exited %d\nstderr=%s", exitCode, stderr)
		}
		if !strings.Contains(stdout, egressLoopbackOKResponse) {
			t.Fatalf("expected the loopback sidecar's response body %q, got %q", egressLoopbackOKResponse, stdout)
		}
	})
}

// egressProxyDiagnostics describes the proxy pods and returns their logs,
// including a crashed container's previous run. The suite deletes the cluster
// before a workflow's own log collection step runs.
func egressProxyDiagnostics(kubeconfig string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	selector := "control-plane=egress-proxy"
	var b strings.Builder
	for _, args := range [][]string{
		{"describe", "pods", "-l", selector},
		{"logs", "-l", selector, "--tail=50"},
		{"logs", "-l", selector, "--tail=50", "--previous"},
	} {
		args = append([]string{"--kubeconfig", kubeconfig, "-n", kindControllerNamespace}, args...)
		out, err := exec.CommandContext(ctx, "kubectl", args...).CombinedOutput()
		fmt.Fprintf(&b, "=== kubectl %s (err=%v)\n%s\n", strings.Join(args[4:], " "), err, out)
	}
	return b.String()
}

// TestEgressProxyBoundsItsDescriptorTable runs the image under a high open-file
// limit. Squid reserves memory per permitted descriptor, so inheriting a
// runtime's limit near 2^30 kills it before it listens.
func TestEgressProxyBoundsItsDescriptorTable(t *testing.T) {
	if os.Getenv("SKIP_KIND_TESTS") == "true" || testing.Short() {
		t.Skip("skipping Docker-backed proxy image test")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found in PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--ulimit", "nofile=1048576:1048576",
		"ghcr.io/jsquirrelz/tide-egress-proxy:test").Output()
	if err != nil {
		t.Fatalf("start the proxy image: %v", err)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })

	const available = "file descriptors available"
	var logs string
	for !strings.Contains(logs, available) {
		if ctx.Err() != nil {
			t.Fatalf("squid never reported its descriptor limit:\n%s", logs)
		}
		time.Sleep(200 * time.Millisecond)
		raw, _ := exec.CommandContext(ctx, "docker", "logs", id).CombinedOutput()
		logs = string(raw)
	}
	if !strings.Contains(logs, "With 65536 "+available) {
		t.Fatalf("squid must cap its descriptor table at 65536 under a 1048576 limit:\n%s", logs)
	}
}

// egressEnsureKindCluster creates the shared kind cluster if it does not
// already exist, mirroring ensureKindCluster()'s reuse-if-present behavior
// with a local ctx rather than the package-level one (see file doc comment).
func egressEnsureKindCluster(t *testing.T, ctx context.Context) {
	t.Helper()
	out, err := exec.Command("kind", "get", "clusters").CombinedOutput()
	if err == nil && slices.Contains(strings.Split(strings.TrimSpace(string(out)), "\n"), kindClusterName) {
		t.Logf("reusing existing kind cluster %q", kindClusterName)
		return
	}
	cmd := exec.CommandContext(ctx, "kind", "create", "cluster",
		"--name", kindClusterName, "--config", "cluster.yaml", "--wait", "120s")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("kind create cluster failed: %v\n%s", err, out)
	}
}

// egressGetKindKubeconfig writes the kind kubeconfig to a temp file and
// returns its path — a local equivalent of getKindKubeconfig() that avoids
// mutating the package-level kubeconfigPath var.
func egressGetKindKubeconfig(t *testing.T, ctx context.Context) string {
	t.Helper()
	out, err := exec.CommandContext(ctx, "kind", "get", "kubeconfig", "--name", kindClusterName).Output()
	if err != nil {
		t.Fatalf("kind get kubeconfig failed: %v", err)
	}
	f, err := os.CreateTemp("", "tide-egress-kubeconfig-*.yaml")
	if err != nil {
		t.Fatalf("create temp kubeconfig file: %v", err)
	}
	if _, err := f.Write(out); err != nil {
		t.Fatalf("write temp kubeconfig file: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close temp kubeconfig file: %v", err)
	}
	return f.Name()
}

// egressApplyCRDs applies the TIDE CRDs — required before the manager
// Deployment (part of the chart this test installs) can start its
// informers without crash-looping.
func egressApplyCRDs(t *testing.T, ctx context.Context, kubeconfig string) {
	t.Helper()
	crdDir := filepath.Join("..", "..", "..", "config", "crd", "bases")
	cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig,
		"apply", "-f", crdDir, "--timeout=30s")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("kubectl apply CRDs failed: %v\n%s", err, out)
	}
}

// egressInstallCertManager installs cert-manager, required for the chart's
// selfsigned-issuer/serving-cert Certificate CRs (config/default's webhook
// cert) to be valid API objects at all — without cert-manager's CRDs
// registered, `helm upgrade --install` fails outright creating them.
func egressInstallCertManager(t *testing.T, ctx context.Context, kubeconfig string) {
	t.Helper()
	version := os.Getenv("TIDE_CERT_MANAGER_VERSION")
	if version == "" {
		version = certManagerVersion
	}
	url := fmt.Sprintf("https://github.com/cert-manager/cert-manager/releases/download/%s/cert-manager.yaml", version)
	applyCmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig, "apply", "-f", url, "--timeout=120s")
	if out, err := applyCmd.CombinedOutput(); err != nil {
		t.Fatalf("cert-manager apply failed: %v\n%s", err, out)
	}
	for _, deploy := range []string{"cert-manager", "cert-manager-cainjector", "cert-manager-webhook"} {
		waitCmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig,
			"-n", "cert-manager", "rollout", "status", "deployment/"+deploy, "--timeout=120s")
		if out, err := waitCmd.CombinedOutput(); err != nil {
			t.Fatalf("cert-manager %s not ready: %v\n%s", deploy, err, out)
		}
	}
}

// egressChartDir resolves charts/tide to an absolute path, matching
// applyController()'s own resolution so helm respects it regardless of the
// test process's working directory.
func egressChartDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "charts", "tide"))
	if err != nil {
		t.Fatalf("resolve chart dir: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("charts/tide not found at %s: %v", dir, err)
	}
	return dir
}

// egressHelmApply installs/upgrades the chart. With enableEgress=true it
// sets subagent.egress.enabled=true, pins the proxy image to the
// locally-loaded ghcr.io/jsquirrelz/tide-egress-proxy:test (built + kind-
// loaded by `make test-int-kind-prep`), and allowlists exactly ONE host
// for the planner class. With enableEgress=false it omits every egress
// override, so the chart's own default (disabled) takes effect — this is
// the restore-to-baseline call this test's t.Cleanup uses. No --wait: this
// test only needs the proxy Deployment specifically Ready (gated
// separately below), not the whole release's readiness.
func egressHelmApply(ctx context.Context, kubeconfig, chartDir string, enableEgress bool) error {
	args := []string{
		"upgrade", "--install", "tide", chartDir,
		"--create-namespace", "-n", kindControllerNamespace,
		"--kubeconfig", kubeconfig,
		"--set", "controllerManager.manager.image.repository=controller",
		"--set", "controllerManager.manager.image.tag=test",
		"--set", "controllerManager.manager.image.pullPolicy=IfNotPresent",
		"--set", "images.stubSubagent.tag=test",
		"--set", "images.stubSubagent.pullPolicy=IfNotPresent",
		"--set", "subagent.defaults.image=ghcr.io/jsquirrelz/tide-stub-subagent:test",
		"--set", "images.credProxy.tag=test",
		"--set", "images.credProxy.pullPolicy=IfNotPresent",
		"--set", "workspaces.pvc.accessModes={ReadWriteOnce}",
		"--set", "dashboard.enabled=false",
	}
	if enableEgress {
		args = append(args,
			"--set", "subagent.egress.enabled=true",
			"--set", "subagent.egress.proxy.image.tag=test",
			"--set", "subagent.egress.proxy.image.pullPolicy=IfNotPresent",
			"--set", "subagent.egress.classes.planner.allowedHosts={"+egressAllowedHost+"}",
		)
	}
	cmd := exec.CommandContext(ctx, "helm", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("helm upgrade --install (enableEgress=%v) failed: %w\n%s", enableEgress, err, out)
	}
	return nil
}

// egressWaitDeploymentReady blocks until the named Deployment's rollout
// completes, or the given timeout elapses.
func egressWaitDeploymentReady(ctx context.Context, kubeconfig, ns, name string, timeout time.Duration) error {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(waitCtx, "kubectl", "--kubeconfig", kubeconfig,
		"-n", ns, "rollout", "status", "deployment/"+name, fmt.Sprintf("--timeout=%s", timeout))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("rollout status deployment/%s: %w\n%s", name, err, out)
	}
	return nil
}

// egressCreateProbePod applies a two-container throwaway pod: `probe`
// (curl, carrying the proxy env vars a real dispatch pod would have — see
// buildEgressProxyEnv in internal/dispatch/podjob/jobspec.go — plus the
// tideproject.k8s/role label the NetworkPolicy selects) and `loopback`
// (a busybox httpd bound within the same pod network namespace, standing
// in for the credproxy sidecar so the localhost-passthrough assertion has
// a real local endpoint to hit). This deliberately never dispatches a real
// billable subagent — the test must cost nothing.
func egressCreateProbePod(t *testing.T, ctx context.Context, kubeconfig string) {
	t.Helper()
	proxyEndpoint := fmt.Sprintf("http://%s.%s.svc.cluster.local:3128", egressProxyServiceDNS, kindControllerNamespace)
	podYAML := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: %s
  namespace: %s
  labels:
    %s: %s
spec:
  restartPolicy: Never
  containers:
  - name: %s
    image: %s
    command: ["sleep", "600"]
    env:
    - name: HTTPS_PROXY
      value: %q
    - name: https_proxy
      value: %q
    - name: HTTP_PROXY
      value: %q
    - name: http_proxy
      value: %q
    - name: NO_PROXY
      value: %q
    - name: no_proxy
      value: %q
  - name: %s
    image: busybox:1.36
    command: ["sh", "-c", "mkdir -p /www && echo %s > /www/index.html && httpd -f -p %d -h /www"]
`, egressPodName, kindControllerNamespace, egressPodRoleLabelKey, egressPodRoleLabelValue,
		egressProbeContainer, egressProbeImage,
		proxyEndpoint, proxyEndpoint, proxyEndpoint, proxyEndpoint, egressNoProxyValue, egressNoProxyValue,
		egressLoopbackContainer, egressLoopbackOKResponse, egressLoopbackPort)

	cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig, "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(podYAML)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("apply egress probe pod failed: %v\n%s", err, out)
	}
}

// egressWaitPodReady blocks until the probe pod's containers are all Ready.
func egressWaitPodReady(t *testing.T, ctx context.Context, kubeconfig string, timeout time.Duration) {
	t.Helper()
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(waitCtx, "kubectl", "--kubeconfig", kubeconfig,
		"-n", kindControllerNamespace, "wait", "--for=condition=Ready",
		"pod/"+egressPodName, fmt.Sprintf("--timeout=%s", timeout))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("egress probe pod did not become Ready: %v\n%s", err, out)
	}
}

// egressExec runs args inside the named container of the probe pod via
// `kubectl exec`, returning captured stdout/stderr and the remote command's
// own exit code (kubectl exec propagates it faithfully). err is non-nil
// only for a failure in kubectl exec itself (binary missing, API
// unreachable) — never for the remote command's own nonzero exit, which is
// reported via exitCode instead so callers can assert on specific codes.
func egressExec(ctx context.Context, kubeconfig, container string, args ...string) (stdout, stderr string, exitCode int, err error) {
	kubectlArgs := append([]string{
		"--kubeconfig", kubeconfig, "-n", kindControllerNamespace,
		"exec", egressPodName, "-c", container, "--",
	}, args...)
	cmd := exec.CommandContext(ctx, "kubectl", kubectlArgs...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	stdout = outBuf.String()
	stderr = errBuf.String()
	if runErr == nil {
		return stdout, stderr, 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return stdout, stderr, exitErr.ExitCode(), nil
	}
	return stdout, stderr, -1, runErr
}
