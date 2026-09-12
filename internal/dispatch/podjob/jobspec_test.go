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
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// buildTestOptions constructs a minimal BuildOptions for executor Kind tests.
func buildTestOptions() BuildOptions {
	task := &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "task-alpha",
			Namespace: "default",
			UID:       types.UID("task-uid-test"),
		},
		Spec: tidev1alpha3.TaskSpec{
			PlanRef:             "plan-alpha",
			FilesTouched:        []string{"foo.go"},
			DeclaredOutputPaths: []string{"out.json"},
			Caps: &tidev1alpha3.Caps{
				WallClockSeconds: 300,
			},
		},
	}
	project := &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "project-alpha",
			Namespace: "default",
			UID:       types.UID("project-uid-test"),
		},
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo:        "https://github.com/example/repo",
			ProviderSecretRef: "provider-secret-alpha",
		},
	}
	return BuildOptions{
		Kind:           JobKindExecutor,
		Task:           task,
		ParentObj:      task,
		Level:          "task",
		Project:        project,
		Attempt:        1,
		SignedToken:    "test-signed-token",
		EnvelopeInJSON: []byte(`{"apiVersion":"dispatch.tideproject.k8s/v1alpha1","kind":"TaskEnvelopeIn"}`),
		SubagentImage:  "ghcr.io/jsquirrelz/tide-stub-subagent:test",
		CredproxyImage: "ghcr.io/jsquirrelz/tide-credproxy:test",
		SecretUID:      "secret-uid-test",
		PVCName:        "tide-projects",
		ProjectUID:     "project-uid-test",
	}
}

// buildPlannerTestOptions constructs a minimal BuildOptions for planner Kind tests.
// Covers milestone-level dispatch (Phase 04.1 P1.2).
func buildPlannerTestOptions() BuildOptions {
	ms := &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "milestone-alpha",
			Namespace: "default",
			UID:       types.UID("milestone-uid-test"),
		},
	}
	project := &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "project-alpha",
			Namespace: "default",
			UID:       types.UID("project-uid-test"),
		},
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo:        "https://github.com/example/repo",
			ProviderSecretRef: "provider-secret-alpha",
		},
	}
	return BuildOptions{
		Kind:           JobKindPlanner,
		ParentObj:      ms,
		Level:          "milestone",
		Project:        project,
		Attempt:        1,
		SignedToken:    "test-planner-signed-token",
		EnvelopeInJSON: []byte(`{"apiVersion":"dispatch.tideproject.k8s/v1alpha1","kind":"TaskEnvelopeIn","role":"planner"}`),
		SubagentImage:  "ghcr.io/jsquirrelz/tide-stub-subagent:test",
		CredproxyImage: "ghcr.io/jsquirrelz/tide-credproxy:test",
		SecretUID:      "secret-uid-test",
		PVCName:        "tide-projects",
		ProjectUID:     "project-uid-test",
	}
}

// buildVerifierTestOptions constructs BuildOptions for JobKindVerifier
// dispatch tests (Phase 51 TASK-04/ESC-04) — same Task/Project fixture as
// the executor options, ReadOnly:true (the verifier's structural read-only
// contract), plus a GateCommand.
func buildVerifierTestOptions() BuildOptions {
	opts := buildTestOptions()
	opts.Kind = JobKindVerifier
	opts.ReadOnly = true
	opts.GateCommand = "make test-int"
	return opts
}

// buildNoSecretTestOptions constructs executor BuildOptions for a Project with NO
// ProviderSecretRef — the $0 acceptance / stub path (cascade-13). credproxy must be
// absent in this configuration.
func buildNoSecretTestOptions() BuildOptions {
	opts := buildTestOptions()
	// Clone the Project so we don't mutate the shared fixture, and clear the secret ref.
	project := *opts.Project
	project.Spec.ProviderSecretRef = ""
	opts.Project = &project
	opts.SecretUID = ""
	return opts
}

// validatePodSpecVolumeMountRefs asserts that every VolumeMount in every container and
// initContainer references a volume that is declared in spec.Volumes. A mount pointing at
// a missing volume is a hard K8s API validation error — this catches the cascade-13 failure
// mode where gating credproxy could orphan the cert-shared mount.
func validatePodSpecVolumeMountRefs(t *testing.T, spec corev1.PodSpec) {
	t.Helper()
	declared := map[string]bool{}
	for _, v := range spec.Volumes {
		declared[v.Name] = true
	}
	check := func(c corev1.Container) {
		for _, vm := range c.VolumeMounts {
			if !declared[vm.Name] {
				t.Errorf("container %q mounts volume %q which is not declared in spec.Volumes (invalid PodSpec)", c.Name, vm.Name)
			}
		}
	}
	for _, c := range spec.InitContainers {
		check(c)
	}
	for _, c := range spec.Containers {
		check(c)
	}
}

func TestBuildJobSpec_Name_FollowsDeterministicFormat(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	want := JobName(opts.Task.UID, opts.Attempt)
	if job.Name != want {
		t.Errorf("job.Name = %q; want %q", job.Name, want)
	}
}

func TestBuildJobSpec_LabelsContainAllFour(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	labels := job.Labels
	keys := []string{
		"tideproject.k8s/task-uid",
		"tideproject.k8s/attempt",
		"tideproject.k8s/provider-secret-uid",
		"tideproject.k8s/role",
	}
	for _, k := range keys {
		if _, ok := labels[k]; !ok {
			t.Errorf("job.Labels missing key %q", k)
		}
	}
}

func TestBuildJobSpec_HasTwoInitContainers_EnvelopeWriterAndCredproxy(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) != 2 {
		t.Fatalf("expected 2 initContainers, got %d", len(initContainers))
	}
	if initContainers[0].Name != ContainerNameEnvelopeWriter {
		t.Errorf("initContainers[0].Name = %q; want %q", initContainers[0].Name, ContainerNameEnvelopeWriter)
	}
	if initContainers[1].Name != ContainerNameCredproxy {
		t.Errorf("initContainers[1].Name = %q; want %q", initContainers[1].Name, ContainerNameCredproxy)
	}
}

// TestBuildJobSpec_CredproxySidecarHasRestartPolicyAlways is the LOAD-BEARING assertion
// that verifies K8s 1.33 native sidecar shape (RestartPolicy: Always on initContainer).
func TestBuildJobSpec_CredproxySidecarHasRestartPolicyAlways(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]
	if credproxy.RestartPolicy == nil {
		t.Fatal("credproxy initContainer.RestartPolicy is nil; want ContainerRestartPolicyAlways")
	}
	if *credproxy.RestartPolicy != corev1.ContainerRestartPolicyAlways {
		t.Errorf("credproxy initContainer.RestartPolicy = %q; want ContainerRestartPolicyAlways", *credproxy.RestartPolicy)
	}
}

func TestBuildJobSpec_BackoffLimitZero(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	if job.Spec.BackoffLimit == nil {
		t.Fatal("job.Spec.BackoffLimit is nil; want *0")
	}
	if *job.Spec.BackoffLimit != 0 {
		t.Errorf("job.Spec.BackoffLimit = %d; want 0", *job.Spec.BackoffLimit)
	}
}

func TestBuildJobSpec_ActiveDeadlineSeconds_HasGrace(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	want := int64(opts.Task.Spec.Caps.WallClockSeconds) + int64(DefaultWallClockGraceSeconds)
	if job.Spec.ActiveDeadlineSeconds == nil {
		t.Fatal("job.Spec.ActiveDeadlineSeconds is nil")
	}
	if *job.Spec.ActiveDeadlineSeconds != want {
		t.Errorf("job.Spec.ActiveDeadlineSeconds = %d; want %d", *job.Spec.ActiveDeadlineSeconds, want)
	}
}

func TestBuildJobSpec_FsGroup1000_RunAsUser1000_OnAllContainers(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	spec := job.Spec.Template.Spec

	// Pod-level fsGroup
	if spec.SecurityContext == nil || spec.SecurityContext.FSGroup == nil {
		t.Fatal("pod SecurityContext.FSGroup is nil; want 1000")
	}
	if *spec.SecurityContext.FSGroup != 1000 {
		t.Errorf("pod FSGroup = %d; want 1000", *spec.SecurityContext.FSGroup)
	}

	// Pod-level RunAsGroup pins the primary gid to 1000 so executor-authored
	// files on the shared PVC are group-owned 1000 (not gid 0), letting the
	// tide-push integration/push Job (uid 65532, group 1000) write them.
	if spec.SecurityContext.RunAsGroup == nil {
		t.Fatal("pod SecurityContext.RunAsGroup is nil; want 1000")
	}
	if *spec.SecurityContext.RunAsGroup != 1000 {
		t.Errorf("pod RunAsGroup = %d; want 1000", *spec.SecurityContext.RunAsGroup)
	}
	// RunAsUser MUST accompany RunAsGroup at the pod level or the docker/CRI
	// runtime rejects the sandbox ("runAsGroup is specified without a runAsUser").
	if spec.SecurityContext.RunAsUser == nil || *spec.SecurityContext.RunAsUser != 1000 {
		t.Errorf("pod RunAsUser = %v; want 1000 (required alongside RunAsGroup)", spec.SecurityContext.RunAsUser)
	}

	// Check all containers have runAsUser=1000 AND runAsGroup=1000. RunAsGroup
	// must be set at the CONTAINER level too (not only pod level): empirically,
	// a container that sets RunAsUser without RunAsGroup created files as gid 0
	// (root) — breaking cross-uid writes for the tide-push Job. The
	// envelope-writer init container that creates /workspace/envelopes needs gid
	// 1000 so the push Job (uid 65532, group 1000) can write under it.
	containers := append(spec.InitContainers, spec.Containers...)
	for _, c := range containers {
		if c.SecurityContext == nil || c.SecurityContext.RunAsUser == nil {
			t.Errorf("container %q has nil SecurityContext.RunAsUser; want 1000", c.Name)
			continue
		}
		if *c.SecurityContext.RunAsUser != 1000 {
			t.Errorf("container %q RunAsUser = %d; want 1000", c.Name, *c.SecurityContext.RunAsUser)
		}
		if c.SecurityContext.RunAsGroup == nil || *c.SecurityContext.RunAsGroup != 1000 {
			t.Errorf("container %q RunAsGroup = %v; want 1000 (gid-0 files break cross-uid PVC writes)", c.Name, c.SecurityContext.RunAsGroup)
		}
	}
}

// Phase 63 D-09: ANTHROPIC_BASE_URL now carries the /anthropic route prefix
// so both providers route symmetrically through one credproxy instance —
// credproxy's own back-compat leg (lookupRoute) still resolves an unprefixed
// pod, so this is the forward-looking symmetric form, not a breaking change.
func TestBuildJobSpec_SubagentEnvHasAnthropicBaseURL_Pointing_127001_8443(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("no containers in pod spec")
	}
	subagent := containers[0]
	var found bool
	for _, e := range subagent.Env {
		if e.Name == "ANTHROPIC_BASE_URL" {
			found = true
			want := "https://127.0.0.1:8443/anthropic"
			if e.Value != want {
				t.Errorf("ANTHROPIC_BASE_URL = %q; want %q", e.Value, want)
			}
		}
	}
	if !found {
		t.Error("subagent container is missing ANTHROPIC_BASE_URL env var")
	}
}

// TestBuildJobSpec_SubagentDoesNotReceiveProviderSecret_envFrom is the D-C4
// LOAD-BEARING security gate — verifies the subagent container's EnvFrom does NOT
// contain the providerSecretRef. Only the sidecar gets it.
func TestBuildJobSpec_SubagentDoesNotReceiveProviderSecret_envFrom(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("no containers in pod spec")
	}
	subagent := containers[0]
	for _, ef := range subagent.EnvFrom {
		if ef.SecretRef != nil && ef.SecretRef.Name == opts.Project.Spec.ProviderSecretRef {
			t.Errorf("subagent container EnvFrom contains providerSecretRef %q; D-C4 violation — only sidecar should have it",
				opts.Project.Spec.ProviderSecretRef)
		}
	}
}

// TestBuildJobSpec_CredproxySidecarHasEnvFromTwoSecrets verifies that the credproxy
// initContainer's EnvFrom references both tide-signing-key AND the Project's
// providerSecretRef (D-C4).
func TestBuildJobSpec_CredproxySidecarHasEnvFromTwoSecrets(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]

	var hasSigningKey, hasProviderSecret bool
	for _, ef := range credproxy.EnvFrom {
		if ef.SecretRef == nil {
			continue
		}
		if ef.SecretRef.Name == "tide-signing-key" {
			hasSigningKey = true
		}
		if ef.SecretRef.Name == opts.Project.Spec.ProviderSecretRef {
			hasProviderSecret = true
		}
	}
	if !hasSigningKey {
		t.Error("credproxy EnvFrom missing tide-signing-key secret ref")
	}
	if !hasProviderSecret {
		t.Errorf("credproxy EnvFrom missing providerSecretRef %q", opts.Project.Spec.ProviderSecretRef)
	}
}

// TestBuildJobSpec_CredproxyReadinessProbeIsExecCheckReady is the RED regression
// for the credproxy startup race (61-08 D-15 assertions 4-5): credproxy binds
// loopback-only (127.0.0.1:8443), so a TCPSocketAction ReadinessProbe (dialed by
// kubelet FROM THE NODE against the Pod IP) can structurally never succeed. The
// probe must be an ExecAction that runs inside the container's own network
// namespace, invoking the credproxy binary's own -check-ready mode.
func TestBuildJobSpec_CredproxyReadinessProbeIsExecCheckReady(t *testing.T) {
	opts := buildTestOptions() // has ProviderSecretRef set, credproxy enabled
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]
	if credproxy.ReadinessProbe == nil {
		t.Fatal("credproxy ReadinessProbe is nil")
	}
	if credproxy.ReadinessProbe.TCPSocket != nil {
		t.Error("credproxy ReadinessProbe.TCPSocket is non-nil; a node-dialed TCPSocketAction can never reach the loopback-only bind")
	}
	if credproxy.ReadinessProbe.Exec == nil {
		t.Fatal("credproxy ReadinessProbe.Exec is nil; want an ExecAction invoking the credproxy binary's -check-ready mode")
	}
	wantCmd := []string{"/usr/local/bin/credproxy", "-check-ready"}
	if !reflect.DeepEqual(credproxy.ReadinessProbe.Exec.Command, wantCmd) {
		t.Errorf("credproxy ReadinessProbe.Exec.Command = %v; want %v", credproxy.ReadinessProbe.Exec.Command, wantCmd)
	}
}

// TestBuildJobSpec_CredproxyHasStartupProbeExecCheckReady is the RED regression
// for the missing ordering gate: with no StartupProbe, the K8s 1.33 native-sidecar
// mechanism (RestartPolicy: Always) starts the main subagent container as soon as
// credproxy's process begins running — NOT once its TLS listener is bound — racing
// the subagent's first HTTPS call against credproxy's cert-mint + net.Listen().
func TestBuildJobSpec_CredproxyHasStartupProbeExecCheckReady(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]
	if credproxy.StartupProbe == nil {
		t.Fatal("credproxy StartupProbe is nil; want a StartupProbe gating the main container's start on credproxy readiness")
	}
	if credproxy.StartupProbe.Exec == nil {
		t.Fatal("credproxy StartupProbe.Exec is nil; want an ExecAction invoking the credproxy binary's -check-ready mode")
	}
	wantCmd := []string{"/usr/local/bin/credproxy", "-check-ready"}
	if !reflect.DeepEqual(credproxy.StartupProbe.Exec.Command, wantCmd) {
		t.Errorf("credproxy StartupProbe.Exec.Command = %v; want %v", credproxy.StartupProbe.Exec.Command, wantCmd)
	}
	// The native-sidecar ordering mechanism this StartupProbe relies on: kubelet
	// only advances past a native sidecar (RestartPolicy: Always initContainer)
	// to start subsequent app containers once its StartupProbe succeeds.
	if credproxy.RestartPolicy == nil || *credproxy.RestartPolicy != corev1.ContainerRestartPolicyAlways {
		t.Error("credproxy RestartPolicy must be ContainerRestartPolicyAlways for the StartupProbe to gate the main container's start (native-sidecar semantics)")
	}
}

// TestBuildJobSpec_CredproxyHasNoDeadProxyListenEnv is the RED regression for the
// dead TIDE_PROXY_LISTEN=0.0.0.0:8443 env var: cmd/credproxy/main.go never reads
// it (loopback-only bind is a deliberate security property), so leaving it in the
// Job spec misrepresents the container's actual bind behavior.
func TestBuildJobSpec_CredproxyHasNoDeadProxyListenEnv(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]
	for _, e := range credproxy.Env {
		if e.Name == "TIDE_PROXY_LISTEN" {
			t.Errorf("credproxy Env contains dead TIDE_PROXY_LISTEN=%q; cmd/credproxy/main.go never reads it and the loopback-only bind must not be silently overridable", e.Value)
		}
	}
}

func TestBuildJobSpec_VolumesIncludeProjectWorkspaceAndCertShared(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	volumes := job.Spec.Template.Spec.Volumes

	var foundWorkspace, foundCert bool
	for _, v := range volumes {
		if v.Name == VolumeProjectWorkspace {
			foundWorkspace = true
			if v.PersistentVolumeClaim == nil {
				t.Errorf("volume %q has no PVC source", VolumeProjectWorkspace)
			} else if v.PersistentVolumeClaim.ClaimName != opts.PVCName {
				t.Errorf("volume %q claimName = %q; want %q", VolumeProjectWorkspace, v.PersistentVolumeClaim.ClaimName, opts.PVCName)
			}
		}
		if v.Name == VolumeCertShared {
			foundCert = true
			if v.EmptyDir == nil {
				t.Errorf("volume %q is not an emptyDir", VolumeCertShared)
			}
		}
	}
	if !foundWorkspace {
		t.Errorf("volumes missing %q", VolumeProjectWorkspace)
	}
	if !foundCert {
		t.Errorf("volumes missing %q", VolumeCertShared)
	}

	// Verify subagent container's project-workspace volumeMount has correct subPath
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("no containers in pod spec")
	}
	subagent := containers[0]
	wantSubPath := opts.ProjectUID + "/workspace"
	var foundMount bool
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeProjectWorkspace {
			foundMount = true
			if vm.SubPath != wantSubPath {
				t.Errorf("subagent volumeMount %q SubPath = %q; want %q", VolumeProjectWorkspace, vm.SubPath, wantSubPath)
			}
		}
	}
	if !foundMount {
		t.Errorf("subagent container missing volumeMount %q", VolumeProjectWorkspace)
	}

	// Verify envelope-writer initContainer also has correct subPath (writes to same slice)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) == 0 {
		t.Fatal("no initContainers in pod spec")
	}
	envelopeWriter := initContainers[0]
	var foundInitMount bool
	for _, vm := range envelopeWriter.VolumeMounts {
		if vm.Name == VolumeProjectWorkspace {
			foundInitMount = true
			if vm.SubPath != wantSubPath {
				t.Errorf("envelope-writer volumeMount %q SubPath = %q; want %q", VolumeProjectWorkspace, vm.SubPath, wantSubPath)
			}
		}
	}
	if !foundInitMount {
		t.Errorf("envelope-writer initContainer missing volumeMount %q", VolumeProjectWorkspace)
	}
}

func TestBuildJobSpec_SubagentWorkingDirIsWorkspace(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("no containers in pod spec")
	}
	subagent := containers[0]
	if subagent.WorkingDir != "/workspace" {
		t.Fatalf("subagent WorkingDir = %q, want /workspace", subagent.WorkingDir)
	}
}

func TestBuildJobSpec_EnvelopeWriterCommand_DecodesB64ToInJson(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) == 0 {
		t.Fatal("no initContainers")
	}
	ew := initContainers[0]

	// Command should contain base64 -d
	found := false
	for _, arg := range ew.Command {
		if strings.Contains(arg, "base64") {
			found = true
		}
	}
	for _, arg := range ew.Args {
		if strings.Contains(arg, "base64") {
			found = true
		}
	}
	if !found {
		t.Error("envelope-writer command does not contain 'base64'")
	}

	// Should have ENVELOPE_IN_B64 env set to a valid base64 string
	var envB64 string
	for _, e := range ew.Env {
		if e.Name == envelopeInBase64Env {
			envB64 = e.Value
			break
		}
	}
	if envB64 == "" {
		t.Fatal("envelope-writer missing ENVELOPE_IN_B64 env var")
	}
	decoded, err := base64.StdEncoding.DecodeString(envB64)
	if err != nil {
		t.Errorf("ENVELOPE_IN_B64 is not valid base64: %v", err)
	}
	if string(decoded) != string(opts.EnvelopeInJSON) {
		t.Errorf("decoded ENVELOPE_IN_B64 = %q; want %q", decoded, opts.EnvelopeInJSON)
	}
}

// ---- Phase 04.1 P1.2: JobKindPlanner tests ----

// TestBuildJobSpec_Planner_NameFollowsPlannerFormat verifies the deterministic
// Job name for a planner dispatch: tide-<level>-<parentUID>-<attempt>.
func TestBuildJobSpec_Planner_NameFollowsPlannerFormat(t *testing.T) {
	opts := buildPlannerTestOptions()
	job := BuildJobSpec(opts)
	want := PlannerJobName("milestone", "milestone-uid-test", 1)
	if job.Name != want {
		t.Errorf("planner job.Name = %q; want %q", job.Name, want)
	}
}

// TestBuildJobSpec_Planner_LabelsContainRolePlannerAndLevel verifies the planner
// label set: role=planner, level=milestone, milestone-uid=<uid>, task-uid=<uid>.
// Planner pods carry task-uid (equal to parentUID) so that PodStatusEnvelopeReader,
// which queries by task-uid, can find planner pods using the same code path as executor
// pods. Both the level-specific label and task-uid are required.
func TestBuildJobSpec_Planner_LabelsContainRolePlannerAndLevel(t *testing.T) {
	opts := buildPlannerTestOptions()
	job := BuildJobSpec(opts)
	labels := job.Labels
	if labels["tideproject.k8s/role"] != "planner" {
		t.Errorf("planner job label role = %q; want \"planner\"", labels["tideproject.k8s/role"])
	}
	if labels["tideproject.k8s/level"] != "milestone" {
		t.Errorf("planner job label level = %q; want \"milestone\"", labels["tideproject.k8s/level"])
	}
	if labels["tideproject.k8s/milestone-uid"] != "milestone-uid-test" {
		t.Errorf("planner job label milestone-uid = %q; want \"milestone-uid-test\"", labels["tideproject.k8s/milestone-uid"])
	}
	// Planner pods MUST also carry task-uid (=parentUID) so PodStatusEnvelopeReader
	// finds them via the shared label query. This dual-label is intentional.
	if labels["tideproject.k8s/task-uid"] != "milestone-uid-test" {
		t.Errorf("planner job label task-uid = %q; want \"milestone-uid-test\" (parentUID for shared reader lookup)", labels["tideproject.k8s/task-uid"])
	}
}

// TestBuildJobSpec_Planner_HasTwoInitContainers_EnvelopeWriterAndCredproxy
// verifies that the Kind-invariant init container topology applies to planner Jobs.
func TestBuildJobSpec_Planner_HasTwoInitContainers_EnvelopeWriterAndCredproxy(t *testing.T) {
	opts := buildPlannerTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) != 2 {
		t.Fatalf("planner job: expected 2 initContainers, got %d", len(initContainers))
	}
	if initContainers[0].Name != ContainerNameEnvelopeWriter {
		t.Errorf("initContainers[0].Name = %q; want %q", initContainers[0].Name, ContainerNameEnvelopeWriter)
	}
	if initContainers[1].Name != ContainerNameCredproxy {
		t.Errorf("initContainers[1].Name = %q; want %q", initContainers[1].Name, ContainerNameCredproxy)
	}
}

// TestBuildJobSpec_Planner_CredproxySidecarHasRestartPolicyAlways verifies that
// the native-sidecar marker applies to planner Jobs as well as executor Jobs.
func TestBuildJobSpec_Planner_CredproxySidecarHasRestartPolicyAlways(t *testing.T) {
	opts := buildPlannerTestOptions()
	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("planner job: expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]
	if credproxy.RestartPolicy == nil {
		t.Fatal("planner credproxy initContainer.RestartPolicy is nil; want ContainerRestartPolicyAlways")
	}
	if *credproxy.RestartPolicy != corev1.ContainerRestartPolicyAlways {
		t.Errorf("planner credproxy RestartPolicy = %q; want ContainerRestartPolicyAlways", *credproxy.RestartPolicy)
	}
}

// TestBuildJobSpec_Planner_PVCMountWithSubPathIsolation verifies that planner
// Jobs mount the PVC with the same {project-uid}/workspace subPath as executor Jobs.
func TestBuildJobSpec_Planner_PVCMountWithSubPathIsolation(t *testing.T) {
	opts := buildPlannerTestOptions()
	job := BuildJobSpec(opts)
	volumes := job.Spec.Template.Spec.Volumes

	var foundWorkspace bool
	for _, v := range volumes {
		if v.Name == VolumeProjectWorkspace {
			foundWorkspace = true
			if v.PersistentVolumeClaim == nil {
				t.Errorf("planner volume %q has no PVC source", VolumeProjectWorkspace)
			} else if v.PersistentVolumeClaim.ClaimName != opts.PVCName {
				t.Errorf("planner PVC claimName = %q; want %q", v.PersistentVolumeClaim.ClaimName, opts.PVCName)
			}
		}
	}
	if !foundWorkspace {
		t.Errorf("planner volumes missing %q", VolumeProjectWorkspace)
	}

	// Verify subagent container uses subPath {project-uid}/workspace
	wantSubPath := opts.ProjectUID + "/workspace"
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("planner job: no containers")
	}
	subagent := containers[0]
	var foundMount bool
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeProjectWorkspace {
			foundMount = true
			if vm.SubPath != wantSubPath {
				t.Errorf("planner subagent volumeMount SubPath = %q; want %q", vm.SubPath, wantSubPath)
			}
		}
	}
	if !foundMount {
		t.Errorf("planner subagent container missing volumeMount %q", VolumeProjectWorkspace)
	}
}

// TestBuildJobSpec_Planner_SubagentHasSignedTokenEnv verifies that the planner
// Job's subagent container receives the signed token env (D-C1 contract).
func TestBuildJobSpec_Planner_SubagentHasSignedTokenEnv(t *testing.T) {
	opts := buildPlannerTestOptions()
	job := BuildJobSpec(opts)
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("planner job: no containers")
	}
	subagent := containers[0]
	var foundToken bool
	for _, e := range subagent.Env {
		if e.Name == "ANTHROPIC_API_KEY" && e.Value != "" {
			foundToken = true
		}
	}
	if !foundToken {
		t.Error("planner subagent container missing ANTHROPIC_API_KEY env var (signed token)")
	}
}

// TestBuildJobSpec_Planner_ActiveDeadlineUsesPlanner600sFloor verifies that when
// no caps are passed the planner floor (600s + grace) is applied via DefaultCaps.
func TestBuildJobSpec_Planner_ActiveDeadlineUsesPlanner600sFloor(t *testing.T) {
	opts := buildPlannerTestOptions()
	opts.Caps = nil // explicitly nil → planner floor applies
	job := BuildJobSpec(opts)
	want := int64(plannerCapsFloorSeconds) + DefaultWallClockGraceSeconds
	if job.Spec.ActiveDeadlineSeconds == nil {
		t.Fatal("planner job.Spec.ActiveDeadlineSeconds is nil")
	}
	if *job.Spec.ActiveDeadlineSeconds != want {
		t.Errorf("planner ActiveDeadlineSeconds = %d; want %d (600s floor + %ds grace)",
			*job.Spec.ActiveDeadlineSeconds, want, DefaultWallClockGraceSeconds)
	}
}

// TestBuildJobSpec_Planner_ContainerTopologyMatchesExecutor verifies that the
// planner Job has the same container count (2 main containers) and init container
// count (2) as the executor Job — the Kind-invariant PodSpec contract.
func TestBuildJobSpec_Planner_ContainerTopologyMatchesExecutor(t *testing.T) {
	plannerJob := BuildJobSpec(buildPlannerTestOptions())
	executorJob := BuildJobSpec(buildTestOptions())

	plannerInits := len(plannerJob.Spec.Template.Spec.InitContainers)
	executorInits := len(executorJob.Spec.Template.Spec.InitContainers)
	if plannerInits != executorInits {
		t.Errorf("init container count mismatch: planner=%d executor=%d (should match Kind-invariant PodSpec)", plannerInits, executorInits)
	}

	plannerContainers := len(plannerJob.Spec.Template.Spec.Containers)
	executorContainers := len(executorJob.Spec.Template.Spec.Containers)
	if plannerContainers != executorContainers {
		t.Errorf("main container count mismatch: planner=%d executor=%d (should match Kind-invariant PodSpec)", plannerContainers, executorContainers)
	}
}

// ---- cascade-13: credproxy injection gated on ProviderSecretRef ----

// TestBuildJobSpec_Credproxy_PresentWhenProviderSecretRefSet verifies that the
// credproxy native sidecar IS injected when the Project carries a ProviderSecretRef,
// and that the cert-shared volume + subagent cert plumbing accompany it.
func TestBuildJobSpec_Credproxy_PresentWhenProviderSecretRefSet(t *testing.T) {
	opts := buildTestOptions() // has ProviderSecretRef set
	if opts.Project.Spec.ProviderSecretRef == "" {
		t.Fatal("test fixture invariant broken: expected a ProviderSecretRef")
	}
	job := BuildJobSpec(opts)
	spec := job.Spec.Template.Spec

	// credproxy initContainer present.
	var hasCredproxy bool
	for _, c := range spec.InitContainers {
		if c.Name == ContainerNameCredproxy {
			hasCredproxy = true
		}
	}
	if !hasCredproxy {
		t.Error("credproxy initContainer should be present when ProviderSecretRef is set")
	}

	// cert-shared volume present.
	var hasCertVolume bool
	for _, v := range spec.Volumes {
		if v.Name == VolumeCertShared {
			hasCertVolume = true
		}
	}
	if !hasCertVolume {
		t.Errorf("volume %q should be present when credproxy is injected", VolumeCertShared)
	}

	// subagent cert mount + ANTHROPIC_BASE_URL present.
	subagent := spec.Containers[0]
	var hasCertMount bool
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeCertShared {
			hasCertMount = true
		}
	}
	if !hasCertMount {
		t.Errorf("subagent should mount %q when credproxy is injected", VolumeCertShared)
	}
	var hasBaseURL bool
	for _, e := range subagent.Env {
		if e.Name == "ANTHROPIC_BASE_URL" {
			hasBaseURL = true
		}
	}
	if !hasBaseURL {
		t.Error("subagent should have ANTHROPIC_BASE_URL when credproxy is injected")
	}

	validatePodSpecVolumeMountRefs(t, spec)
}

// TestBuildJobSpec_Credproxy_AbsentWhenNoProviderSecretRef verifies the cascade-13 fix:
// with no ProviderSecretRef ($0 stub path), credproxy and the cert-shared volume/mount +
// subagent cert env are all skipped, and the PodSpec remains valid (no orphaned mount).
func TestBuildJobSpec_Credproxy_AbsentWhenNoProviderSecretRef(t *testing.T) {
	opts := buildNoSecretTestOptions()
	if opts.Project.Spec.ProviderSecretRef != "" {
		t.Fatal("test fixture invariant broken: expected empty ProviderSecretRef")
	}
	job := BuildJobSpec(opts)
	spec := job.Spec.Template.Spec

	// Only envelope-writer should remain as an initContainer.
	if len(spec.InitContainers) != 1 {
		t.Fatalf("expected exactly 1 initContainer (envelope-writer only), got %d", len(spec.InitContainers))
	}
	if spec.InitContainers[0].Name != ContainerNameEnvelopeWriter {
		t.Errorf("sole initContainer = %q; want %q", spec.InitContainers[0].Name, ContainerNameEnvelopeWriter)
	}
	for _, c := range spec.InitContainers {
		if c.Name == ContainerNameCredproxy {
			t.Error("credproxy initContainer must be ABSENT when ProviderSecretRef is empty")
		}
	}

	// cert-shared volume must be absent.
	for _, v := range spec.Volumes {
		if v.Name == VolumeCertShared {
			t.Errorf("volume %q must be ABSENT when credproxy is skipped", VolumeCertShared)
		}
	}

	// subagent must NOT mount cert-shared and must NOT carry cert/base-url env.
	subagent := spec.Containers[0]
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeCertShared {
			t.Errorf("subagent must not mount %q when credproxy is skipped (orphaned mount → invalid PodSpec)", VolumeCertShared)
		}
	}
	for _, e := range subagent.Env {
		if e.Name == "ANTHROPIC_BASE_URL" || e.Name == "SSL_CERT_FILE" || e.Name == "NODE_EXTRA_CA_CERTS" {
			t.Errorf("subagent must not carry %q when credproxy is skipped", e.Name)
		}
	}
	// The signed token env must still be present (subagent identity is unchanged).
	var hasToken bool
	for _, e := range subagent.Env {
		if e.Name == "ANTHROPIC_API_KEY" && e.Value == opts.SignedToken {
			hasToken = true
		}
	}
	if !hasToken {
		t.Error("subagent should still carry ANTHROPIC_API_KEY (signed token) even without credproxy")
	}

	// PodSpec must be valid: no mount references a missing volume.
	validatePodSpecVolumeMountRefs(t, spec)

	// envelope-writer (the surviving init container) must still mount the workspace.
	var hasWorkspaceMount bool
	for _, vm := range spec.InitContainers[0].VolumeMounts {
		if vm.Name == VolumeProjectWorkspace {
			hasWorkspaceMount = true
		}
	}
	if !hasWorkspaceMount {
		t.Errorf("envelope-writer must still mount %q in the no-secret path", VolumeProjectWorkspace)
	}
}

// TestBuildJobSpec_PodSpecValid_BothSecretConfigurations is a belt-and-suspenders check
// that the rendered PodSpec validates (no mount→missing-volume) WITH and WITHOUT a
// ProviderSecretRef, for both executor and planner Kinds.
func TestBuildJobSpec_PodSpecValid_BothSecretConfigurations(t *testing.T) {
	cases := map[string]BuildOptions{
		"executor-with-secret":    buildTestOptions(),
		"executor-without-secret": buildNoSecretTestOptions(),
		"planner-with-secret":     buildPlannerTestOptions(),
		"planner-without-secret": func() BuildOptions {
			o := buildPlannerTestOptions()
			p := *o.Project
			p.Spec.ProviderSecretRef = ""
			o.Project = &p
			return o
		}(),
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			job := BuildJobSpec(opts)
			validatePodSpecVolumeMountRefs(t, job.Spec.Template.Spec)
		})
	}
}

// TestPlannerJobName_Format verifies the tide-<level>-<uid>-<attempt> format.
func TestPlannerJobName_Format(t *testing.T) {
	tests := []struct {
		level    string
		uid      string
		attempt  int
		expected string
	}{
		{"milestone", "abc-123", 1, "tide-milestone-abc-123-1"},
		{"phase", "def-456", 2, "tide-phase-def-456-2"},
		{"plan", "ghi-789", 1, "tide-plan-ghi-789-1"},
	}
	for _, tt := range tests {
		got := PlannerJobName(tt.level, tt.uid, tt.attempt)
		if got != tt.expected {
			t.Errorf("PlannerJobName(%q, %q, %d) = %q; want %q", tt.level, tt.uid, tt.attempt, got, tt.expected)
		}
	}
}

// ---- Phase 14 D-02: TIDE_PRICING_OVERRIDES_JSON env transport ----

// TestBuildJobSpec_PricingOverridesJSON_PresentWhenSet verifies that a non-empty
// BuildOptions.PricingOverridesJSON stamps TIDE_PRICING_OVERRIDES_JSON on both
// JobKindExecutor and JobKindPlanner subagent containers (D-02 transport).
func TestBuildJobSpec_PricingOverridesJSON_PresentWhenSet(t *testing.T) {
	const pricingJSON = `{"claude-haiku-4-5":{"inputCentsPerMTok":200,"outputCentsPerMTok":1000}}`

	cases := map[string]BuildOptions{
		"executor": func() BuildOptions {
			o := buildTestOptions()
			o.PricingOverridesJSON = pricingJSON
			return o
		}(),
		"planner": func() BuildOptions {
			o := buildPlannerTestOptions()
			o.PricingOverridesJSON = pricingJSON
			return o
		}(),
	}

	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			job := BuildJobSpec(opts)
			containers := job.Spec.Template.Spec.Containers
			if len(containers) == 0 {
				t.Fatal("no containers in pod spec")
			}
			subagent := containers[0]
			var found bool
			var gotVal string
			for _, e := range subagent.Env {
				if e.Name == "TIDE_PRICING_OVERRIDES_JSON" {
					found = true
					gotVal = e.Value
				}
			}
			if !found {
				t.Errorf("%s: subagent missing TIDE_PRICING_OVERRIDES_JSON env var when PricingOverridesJSON is set", name)
			}
			if gotVal != pricingJSON {
				t.Errorf("%s: TIDE_PRICING_OVERRIDES_JSON = %q; want %q", name, gotVal, pricingJSON)
			}
		})
	}
}

// ---- Phase 36 SIGN-01 (D-03): agent-identity env transport ----

// TestBuildJobSpec_AgentIdentityEnv verifies that BuildOptions.AgentName/AgentEmail
// stamp TIDE_AGENT_NAME/TIDE_AGENT_EMAIL (via pkggit.EnvAgentName/EnvAgentEmail)
// unconditionally on BOTH executor and planner subagent containers, with the exact
// controller-resolved values. Non-default values are used deliberately — the compiled
// default backstop silently masks a missed injection surface (Pitfall 3).
func TestBuildJobSpec_AgentIdentityEnv(t *testing.T) {
	const (
		wantName  = "Custom Agent"
		wantEmail = "custom@example.com"
	)

	cases := map[string]BuildOptions{
		"executor": func() BuildOptions {
			o := buildTestOptions()
			o.AgentName = wantName
			o.AgentEmail = wantEmail
			return o
		}(),
		"planner": func() BuildOptions {
			o := buildPlannerTestOptions()
			o.AgentName = wantName
			o.AgentEmail = wantEmail
			return o
		}(),
	}

	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			job := BuildJobSpec(opts)
			containers := job.Spec.Template.Spec.Containers
			if len(containers) == 0 {
				t.Fatal("no containers in pod spec")
			}
			env := map[string]string{}
			for _, e := range containers[0].Env {
				env[e.Name] = e.Value
			}
			if got := env[pkggit.EnvAgentName]; got != wantName {
				t.Errorf("%s: %s = %q; want %q", name, pkggit.EnvAgentName, got, wantName)
			}
			if got := env[pkggit.EnvAgentEmail]; got != wantEmail {
				t.Errorf("%s: %s = %q; want %q", name, pkggit.EnvAgentEmail, got, wantEmail)
			}
		})
	}
}

// ---- Phase 14 D-05: EstimatedCostCents label tests ----

// TestBuildJobSpec_EstimatedCostCents_PresentOnExecutorWhenSet verifies that
// BuildOptions.EstimatedCostCents > 0 stamps tideproject.k8s/estimated-cost on the
// executor Job's labels. This label enables budget.RederiveReservations to restore
// the in-process ReservationStore after a manager restart (D-05 restart rederivation).
func TestBuildJobSpec_EstimatedCostCents_PresentOnExecutorWhenSet(t *testing.T) {
	opts := buildTestOptions()
	opts.EstimatedCostCents = 250
	job := BuildJobSpec(opts)
	got, ok := job.Labels["tideproject.k8s/estimated-cost"]
	if !ok {
		t.Fatal("executor Job labels missing tideproject.k8s/estimated-cost when EstimatedCostCents=250")
	}
	if got != "250" {
		t.Errorf("tideproject.k8s/estimated-cost = %q; want \"250\"", got)
	}
}

// TestBuildJobSpec_EstimatedCostCents_AbsentWhenZero verifies that
// BuildOptions.EstimatedCostCents == 0 does NOT stamp the label (pre-Phase-14
// compatibility — RederiveReservations treats label absence as 0 reserved).
func TestBuildJobSpec_EstimatedCostCents_AbsentWhenZero(t *testing.T) {
	opts := buildTestOptions()
	opts.EstimatedCostCents = 0 // default
	job := BuildJobSpec(opts)
	if _, ok := job.Labels["tideproject.k8s/estimated-cost"]; ok {
		t.Error("executor Job labels must NOT carry tideproject.k8s/estimated-cost when EstimatedCostCents=0")
	}
}

// TestBuildJobSpec_EstimatedCostCents_PresentOnVerifierWhenSet verifies the
// verifier Job also carries tideproject.k8s/estimated-cost so a manager restart
// while the verifier is in-flight can rederive its reservation (TASK-05/ESC-04):
// the verifier shares the executor's per-task reservation key, but the
// terminated executor Job is skipped on rederive, so an unlabeled verifier Job
// would silently drop the reservation.
func TestBuildJobSpec_EstimatedCostCents_PresentOnVerifierWhenSet(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.EstimatedCostCents = 250
	job := BuildJobSpec(opts)
	got, ok := job.Labels["tideproject.k8s/estimated-cost"]
	if !ok {
		t.Fatal("verifier Job labels missing tideproject.k8s/estimated-cost when EstimatedCostCents=250")
	}
	if got != "250" {
		t.Errorf("tideproject.k8s/estimated-cost = %q; want \"250\"", got)
	}
}

// TestBuildJobSpec_PricingOverridesJSON_AbsentWhenEmpty verifies that an empty
// BuildOptions.PricingOverridesJSON does NOT stamp TIDE_PRICING_OVERRIDES_JSON
// on the subagent container (D-02 transport — clean PodSpec when not configured).
func TestBuildJobSpec_PricingOverridesJSON_AbsentWhenEmpty(t *testing.T) {
	cases := map[string]BuildOptions{
		"executor": buildTestOptions(),        // PricingOverridesJSON is zero value = ""
		"planner":  buildPlannerTestOptions(), // same
	}

	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			if opts.PricingOverridesJSON != "" {
				t.Fatalf("%s: test fixture invariant broken: expected empty PricingOverridesJSON", name)
			}
			job := BuildJobSpec(opts)
			containers := job.Spec.Template.Spec.Containers
			if len(containers) == 0 {
				t.Fatal("no containers in pod spec")
			}
			subagent := containers[0]
			for _, e := range subagent.Env {
				if e.Name == "TIDE_PRICING_OVERRIDES_JSON" {
					t.Errorf("%s: subagent should NOT carry TIDE_PRICING_OVERRIDES_JSON when PricingOverridesJSON is empty", name)
				}
			}
		})
	}
}

// ---- Phase 43 PROP-01: TRACEPARENT env transport ----

// TestBuildJobSpec_TraceparentEnvPresentWhenSet verifies that BuildOptions.TraceParent,
// when non-empty, stamps TRACEPARENT on the subagent container with the exact value —
// on both executor and planner Kinds (D-05: all five levels' dispatch Jobs).
func TestBuildJobSpec_TraceparentEnvPresentWhenSet(t *testing.T) {
	const traceParent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"

	cases := map[string]BuildOptions{
		"executor": func() BuildOptions {
			o := buildTestOptions()
			o.TraceParent = traceParent
			return o
		}(),
		"planner": func() BuildOptions {
			o := buildPlannerTestOptions()
			o.TraceParent = traceParent
			return o
		}(),
	}

	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			job := BuildJobSpec(opts)
			containers := job.Spec.Template.Spec.Containers
			if len(containers) == 0 {
				t.Fatal("no containers in pod spec")
			}
			subagent := containers[0]
			var found bool
			var gotVal string
			for _, e := range subagent.Env {
				if e.Name == "TRACEPARENT" {
					found = true
					gotVal = e.Value
				}
			}
			if !found {
				t.Errorf("%s: subagent missing TRACEPARENT env var when TraceParent is set", name)
			}
			if gotVal != traceParent {
				t.Errorf("%s: TRACEPARENT = %q; want %q", name, gotVal, traceParent)
			}
		})
	}
}

// ---- Phase 51 TASK-04/ESC-04: JobKindVerifier dispatch wiring ----

// TestBuildJobSpec_Verifier_NameUsesVerifierJobName verifies that
// Kind=JobKindVerifier produces the deterministic tide-verifier-<uid>-<attempt>
// name (VerifierJobName), grep-distinct from the executor's
// tide-task-<uid>-<attempt> form — Plan 06 only needs to set opts.Kind for
// this to take effect (caller-ready).
func TestBuildJobSpec_Verifier_NameUsesVerifierJobName(t *testing.T) {
	opts := buildVerifierTestOptions()
	job := BuildJobSpec(opts)
	want := VerifierJobName(opts.Level, string(opts.ParentObj.GetUID()), opts.Attempt)
	if job.Name != want {
		t.Errorf("verifier job.Name = %q; want %q", job.Name, want)
	}
	if job.Name == JobName(opts.Task.UID, opts.Attempt) {
		t.Error("verifier job.Name collides with the executor's JobName form")
	}
}

// TestBuildJobSpec_Verifier_NonTaskParentObj_NoPanic proves the Pitfall-1
// nil-panic regression fix (RESEARCH.md Pitfall 1): a JobKindVerifier
// dispatch for a non-Task level (Task: nil, ParentObj: a Plan) must build
// successfully — not panic on a nil opts.Task dereference — and stamp
// tideproject.k8s/level with the dispatched level.
func TestBuildJobSpec_Verifier_NonTaskParentObj_NoPanic(t *testing.T) {
	opts := buildVerifierTestOptions()
	plan := &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "plan-alpha",
			Namespace: "default",
			UID:       types.UID("plan-uid-test"),
		},
	}
	opts.Task = nil
	opts.ParentObj = plan
	opts.Level = "plan"

	job := BuildJobSpec(opts) // must not panic

	wantName := VerifierJobName("plan", string(plan.UID), opts.Attempt)
	if job.Name != wantName {
		t.Errorf("verifier job.Name = %q; want %q", job.Name, wantName)
	}
	if got := job.Labels["tideproject.k8s/level"]; got != "plan" {
		t.Errorf("verifier job label level = %q; want \"plan\"", got)
	}
	if got := job.Labels["tideproject.k8s/plan-uid"]; got != string(plan.UID) {
		t.Errorf("verifier job label plan-uid = %q; want %q", got, plan.UID)
	}
}

// TestBuildJobSpec_Verifier_RoleLabelIsVerifier verifies ESC-04: a verifier
// Job carries tideproject.k8s/role=verifier (distinct from executor/planner),
// the label-selector target Plan 06's verifierInFlightCount counts against.
func TestBuildJobSpec_Verifier_RoleLabelIsVerifier(t *testing.T) {
	opts := buildVerifierTestOptions()
	job := BuildJobSpec(opts)
	if got := job.Labels["tideproject.k8s/role"]; got != "verifier" {
		t.Errorf("verifier job label role = %q; want \"verifier\"", got)
	}
	if got := job.Labels["tideproject.k8s/task-uid"]; got != string(opts.Task.UID) {
		t.Errorf("verifier job label task-uid = %q; want %q", got, opts.Task.UID)
	}
}

// TestBuildJobSpec_Verifier_UsesVerifyCapsFloor verifies that a verifier Job
// with nil/zero caps applies verifierCapsFloorSeconds (shorter than the
// executor floor per TASK-04), not the executor's 1200s floor.
func TestBuildJobSpec_Verifier_UsesVerifyCapsFloor(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.Caps = nil
	job := BuildJobSpec(opts)
	want := int64(verifierCapsFloorSeconds) + DefaultWallClockGraceSeconds
	if job.Spec.ActiveDeadlineSeconds == nil {
		t.Fatal("verifier job.Spec.ActiveDeadlineSeconds is nil")
	}
	if *job.Spec.ActiveDeadlineSeconds != want {
		t.Errorf("verifier ActiveDeadlineSeconds = %d; want %d (verify floor + grace)",
			*job.Spec.ActiveDeadlineSeconds, want)
	}
}

// ---- Phase 51 TASK-04: TIDE_GATE_COMMAND env transport ----

// TestBuildJobSpec_GateCommandEnvPresentWhenSet verifies that a non-empty
// BuildOptions.GateCommand stamps TIDE_GATE_COMMAND on the subagent
// container with the exact value (mirrors the PricingOverridesJSON/
// TraceParent conditional-append shape). GateCommand carries ONLY the
// canonical single gateCommand for the LLM's run_gate_command tool — the
// full pass-criteria list travels via the envelope (VerifyContext.Commands),
// not this env var.
func TestBuildJobSpec_GateCommandEnvPresentWhenSet(t *testing.T) {
	opts := buildVerifierTestOptions()
	job := BuildJobSpec(opts)
	containers := job.Spec.Template.Spec.Containers
	if len(containers) == 0 {
		t.Fatal("no containers in pod spec")
	}
	subagent := containers[0]
	var found bool
	var gotVal string
	for _, e := range subagent.Env {
		if e.Name == "TIDE_GATE_COMMAND" {
			found = true
			gotVal = e.Value
		}
	}
	if !found {
		t.Fatal("subagent missing TIDE_GATE_COMMAND env var when GateCommand is set")
	}
	if gotVal != opts.GateCommand {
		t.Errorf("TIDE_GATE_COMMAND = %q; want %q", gotVal, opts.GateCommand)
	}
}

// TestBuildJobSpec_GateCommandEnvAbsentWhenEmpty verifies that an empty
// BuildOptions.GateCommand does NOT stamp TIDE_GATE_COMMAND — non-verifier
// dispatches never carry it.
func TestBuildJobSpec_GateCommandEnvAbsentWhenEmpty(t *testing.T) {
	opts := buildTestOptions() // GateCommand is zero value = ""
	if opts.GateCommand != "" {
		t.Fatal("test fixture invariant broken: expected empty GateCommand")
	}
	job := BuildJobSpec(opts)
	for _, e := range job.Spec.Template.Spec.Containers[0].Env {
		if e.Name == "TIDE_GATE_COMMAND" {
			t.Error("subagent should NOT carry TIDE_GATE_COMMAND when GateCommand is empty")
		}
	}
}

// ---- Plan 54-04 D-11: OTLP env wiring on verifier/subagent Jobs ----

// TestBuildJobSpec_OTLPEndpointEnvPresentWhenSet verifies that a non-empty
// BuildOptions.OTLPEndpoint stamps OTEL_EXPORTER_OTLP_ENDPOINT and the
// hardcoded OTEL_BSP_MAX_EXPORT_BATCH_SIZE=6 literal on the subagent
// container — mirrors reporter_jobspec.go:373-396's env-block shape exactly.
func TestBuildJobSpec_OTLPEndpointEnvPresentWhenSet(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.OTLPEndpoint = "otel-collector:4317"
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]
	var gotEndpoint, gotBatchSize string
	var foundEndpoint, foundBatchSize bool
	for _, e := range subagent.Env {
		switch e.Name {
		case "OTEL_EXPORTER_OTLP_ENDPOINT":
			foundEndpoint = true
			gotEndpoint = e.Value
		case "OTEL_BSP_MAX_EXPORT_BATCH_SIZE":
			foundBatchSize = true
			gotBatchSize = e.Value
		}
	}
	if !foundEndpoint {
		t.Fatal("subagent missing OTEL_EXPORTER_OTLP_ENDPOINT env var when OTLPEndpoint is set")
	}
	if gotEndpoint != opts.OTLPEndpoint {
		t.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT = %q; want %q", gotEndpoint, opts.OTLPEndpoint)
	}
	if !foundBatchSize {
		t.Fatal("subagent missing OTEL_BSP_MAX_EXPORT_BATCH_SIZE env var when OTLPEndpoint is set")
	}
	if gotBatchSize != "6" {
		t.Errorf("OTEL_BSP_MAX_EXPORT_BATCH_SIZE = %q; want %q", gotBatchSize, "6")
	}
}

// TestBuildJobSpec_OTLPHeadersSecretEnvPresentWhenSet verifies that
// OTLPEndpoint + OTLPHeadersSecret together stamp OTEL_EXPORTER_OTLP_HEADERS
// sourced via secretKeyRef {name: OTLPHeadersSecret, key:
// OTEL_EXPORTER_OTLP_HEADERS, Optional: true} — mirrors
// reporter_jobspec.go's ReporterOTLPHeadersSecretKey contract; degrades to
// unauthenticated export rather than blocking dispatch when the secret is
// absent at runtime.
func TestBuildJobSpec_OTLPHeadersSecretEnvPresentWhenSet(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.OTLPEndpoint = "otel-collector:4317"
	opts.OTLPHeadersSecret = "tide-otlp-headers"
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]
	var found bool
	for _, e := range subagent.Env {
		if e.Name != otlpHeadersEnvVarName {
			continue
		}
		found = true
		if e.ValueFrom == nil || e.ValueFrom.SecretKeyRef == nil {
			t.Fatalf("%s should be sourced via secretKeyRef, got plain Value=%q", otlpHeadersEnvVarName, e.Value)
		}
		ref := e.ValueFrom.SecretKeyRef
		if ref.Name != opts.OTLPHeadersSecret {
			t.Errorf("secretKeyRef.Name = %q; want %q", ref.Name, opts.OTLPHeadersSecret)
		}
		if ref.Key != otlpHeadersEnvVarName {
			t.Errorf("secretKeyRef.Key = %q; want %q", ref.Key, otlpHeadersEnvVarName)
		}
		if ref.Optional == nil || !*ref.Optional {
			t.Error("secretKeyRef.Optional should be true (missing secret degrades to unauthenticated export)")
		}
	}
	if !found {
		t.Fatalf("subagent missing %s env var when OTLPHeadersSecret is set", otlpHeadersEnvVarName)
	}
}

// TestBuildJobSpec_OTLPEnvAbsentWhenEndpointEmpty verifies that an empty
// OTLPEndpoint suppresses ALL THREE OTLP env vars — tracing-dark no-op
// (otelinit precedent) — even when OTLPHeadersSecret is non-empty.
func TestBuildJobSpec_OTLPEnvAbsentWhenEndpointEmpty(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.OTLPHeadersSecret = "tide-otlp-headers" // set despite empty endpoint
	if opts.OTLPEndpoint != "" {
		t.Fatal("test fixture invariant broken: expected empty OTLPEndpoint")
	}
	job := BuildJobSpec(opts)
	for _, e := range job.Spec.Template.Spec.Containers[0].Env {
		switch e.Name {
		case "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_BSP_MAX_EXPORT_BATCH_SIZE", otlpHeadersEnvVarName:
			t.Errorf("subagent should NOT carry %s when OTLPEndpoint is empty (tracing-dark)", e.Name)
		}
	}
}

// ---- Phase 51 TASK-04: RW envelopes/ subPath mount (out.json write-back) ----

// TestBuildJobSpec_Verifier_RWEnvelopesSubPathMount verifies the jobspec.go
// :199-204 forward-note resolution: under the ReadOnly verifier variant, the
// subagent gets a SECOND VolumeMount of the SAME project-workspace volume,
// scoped via subPath to envelopes/<uid>/ and read-write, so out.json can be
// written even though /workspace itself stays ReadOnly.
func TestBuildJobSpec_Verifier_RWEnvelopesSubPathMount(t *testing.T) {
	opts := buildVerifierTestOptions()
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]

	wantMountPath := "/workspace/envelopes/" + string(opts.Task.UID)
	wantSubPath := opts.ProjectUID + "/workspace/envelopes/" + string(opts.Task.UID)

	var found bool
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeProjectWorkspace && vm.MountPath == wantMountPath {
			found = true
			if vm.ReadOnly {
				t.Error("envelopes RW mount ReadOnly = true; want false (out.json write-back)")
			}
			if vm.SubPath != wantSubPath {
				t.Errorf("envelopes RW mount SubPath = %q; want %q", vm.SubPath, wantSubPath)
			}
		}
	}
	if !found {
		t.Fatalf("subagent missing RW envelopes/ mount at %q", wantMountPath)
	}

	// The primary /workspace mount must still be ReadOnly (RO worktree preserved).
	var primaryFound bool
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeProjectWorkspace && vm.MountPath == "/workspace" {
			primaryFound = true
			if !vm.ReadOnly {
				t.Error("primary /workspace mount ReadOnly = false; want true (RO worktree preserved)")
			}
		}
	}
	if !primaryFound {
		t.Fatal("subagent missing primary /workspace mount")
	}

	validatePodSpecVolumeMountRefs(t, job.Spec.Template.Spec)
}

// TestBuildJobSpec_Verifier_RWEnvelopesMountAbsentWhenNotReadOnly verifies
// the RW envelopes/ mount is scoped to the ReadOnly variant only — the
// normal RW executor path already has full /workspace write access and
// does not need a second overlapping mount.
func TestBuildJobSpec_Verifier_RWEnvelopesMountAbsentWhenNotReadOnly(t *testing.T) {
	opts := buildTestOptions() // ReadOnly unset == false
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]
	wantMountPath := "/workspace/envelopes/" + string(opts.Task.UID)
	for _, vm := range subagent.VolumeMounts {
		if vm.MountPath == wantMountPath {
			t.Errorf("unexpected envelopes RW mount %q present when ReadOnly=false", wantMountPath)
		}
	}
}

// ---- Phase 58 FAN-03: EnvelopeSeatSuffix (K-panel envelope-path collision fix) ----

// TestBuildJobSpec_Verifier_EnvelopeSeatSuffix_DistinctPVCPath pins the fix
// for a K-panel envelope-path collision: without a per-seat distinguisher,
// every seat's envelope-writer init container would write in.json to the
// SAME /workspace/envelopes/<taskUID> PVC path (since all K seats verify
// the SAME Task), so whichever seat's pod writes last would silently
// overwrite every other seat's envelope — every seat's subagent would then
// read the SAME (wrong) Lens/vendor/model instead of its own, defeating
// the panel's diversity guarantee. A non-empty EnvelopeSeatSuffix gives the
// envelope-writer's write target, the subagent's read-side
// TIDE_ENVELOPE_PATH override (already honored by claude-subagent and the
// tide-langgraph-verifier Python entrypoint), and the second (RW
// envelopes/) VolumeMount all a DISTINCT per-seat directory — while
// TIDE_TASK_UID (credproxy's D-C3 token-subject binding) and the
// task-uid Job/Pod LABEL stay the real parent UID unconditionally, so a
// panel's seats share ONE credproxy identity, never K distinct ones.
func TestBuildJobSpec_Verifier_EnvelopeSeatSuffix_DistinctPVCPath(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.EnvelopeSeatSuffix = "-seat0"
	job := BuildJobSpec(opts)

	wantEnvelopeDir := "/workspace/envelopes/" + string(opts.Task.UID) + "-seat0"

	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) == 0 {
		t.Fatal("no initContainers")
	}
	ew := initContainers[0]
	var gotDir, ewTaskUID string
	for _, e := range ew.Env {
		switch e.Name {
		case "TIDE_ENVELOPE_DIR":
			gotDir = e.Value
		case "TIDE_TASK_UID":
			ewTaskUID = e.Value
		}
	}
	if gotDir != wantEnvelopeDir {
		t.Errorf("envelope-writer TIDE_ENVELOPE_DIR = %q, want %q", gotDir, wantEnvelopeDir)
	}
	if ewTaskUID != string(opts.Task.UID) {
		t.Errorf("envelope-writer TIDE_TASK_UID = %q, want the real task UID %q (D-C3 credproxy binding must not shift)", ewTaskUID, opts.Task.UID)
	}

	subagent := job.Spec.Template.Spec.Containers[0]
	var gotPath, subagentTaskUID string
	for _, e := range subagent.Env {
		switch e.Name {
		case "TIDE_ENVELOPE_PATH":
			gotPath = e.Value
		case "TIDE_TASK_UID":
			subagentTaskUID = e.Value
		}
	}
	wantPath := wantEnvelopeDir + "/in.json"
	if gotPath != wantPath {
		t.Errorf("subagent TIDE_ENVELOPE_PATH = %q, want %q", gotPath, wantPath)
	}
	if subagentTaskUID != string(opts.Task.UID) {
		t.Errorf("subagent TIDE_TASK_UID = %q, want the real task UID %q", subagentTaskUID, opts.Task.UID)
	}

	var mountFound bool
	for _, vm := range subagent.VolumeMounts {
		if vm.Name == VolumeProjectWorkspace && vm.MountPath == wantEnvelopeDir {
			mountFound = true
			wantSubPath := opts.ProjectUID + "/workspace/envelopes/" + string(opts.Task.UID) + "-seat0"
			if vm.SubPath != wantSubPath {
				t.Errorf("seat envelopes RW mount SubPath = %q, want %q", vm.SubPath, wantSubPath)
			}
		}
	}
	if !mountFound {
		t.Fatalf("subagent missing seat-suffixed RW envelopes/ mount at %q", wantEnvelopeDir)
	}

	validatePodSpecVolumeMountRefs(t, job.Spec.Template.Spec)
}

// TestBuildJobSpec_EnvelopeSeatSuffix_EmptyIsByteIdentical pins the
// backward-compat guarantee: every pre-Phase-58 caller leaves
// EnvelopeSeatSuffix empty (the zero value), so BuildJobSpec's envelope
// directory stays EXACTLY today's /workspace/envelopes/<parentUID> literal
// and no TIDE_ENVELOPE_PATH override is stamped anywhere.
func TestBuildJobSpec_EnvelopeSeatSuffix_EmptyIsByteIdentical(t *testing.T) {
	cases := map[string]BuildOptions{
		"executor": buildTestOptions(),
		"verifier": buildVerifierTestOptions(),
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			if opts.EnvelopeSeatSuffix != "" {
				t.Fatalf("%s: test fixture invariant broken: expected empty EnvelopeSeatSuffix", name)
			}
			job := BuildJobSpec(opts)
			for _, c := range job.Spec.Template.Spec.Containers {
				for _, e := range c.Env {
					if e.Name == "TIDE_ENVELOPE_PATH" {
						t.Errorf("%s: container %q should NOT carry TIDE_ENVELOPE_PATH when EnvelopeSeatSuffix is empty", name, c.Name)
					}
				}
			}
			ew := job.Spec.Template.Spec.InitContainers[0]
			var gotDir string
			for _, e := range ew.Env {
				if e.Name == "TIDE_ENVELOPE_DIR" {
					gotDir = e.Value
				}
			}
			wantDir := "/workspace/envelopes/" + string(opts.Task.UID)
			if gotDir != wantDir {
				t.Errorf("%s: envelope-writer TIDE_ENVELOPE_DIR = %q, want %q (byte-identical to the pre-Phase-58 hardcoded path)", name, gotDir, wantDir)
			}
		})
	}
}

// TestBuildJobSpec_TraceparentEnvAbsentWhenEmpty verifies that an empty
// BuildOptions.TraceParent does NOT stamp TRACEPARENT on any container — zero
// behavior change for the sole genuinely-parentless case (Project's own dispatch).
func TestBuildJobSpec_TraceparentEnvAbsentWhenEmpty(t *testing.T) {
	cases := map[string]BuildOptions{
		"executor": buildTestOptions(),        // TraceParent is zero value = ""
		"planner":  buildPlannerTestOptions(), // same
	}

	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			if opts.TraceParent != "" {
				t.Fatalf("%s: test fixture invariant broken: expected empty TraceParent", name)
			}
			job := BuildJobSpec(opts)
			for _, c := range job.Spec.Template.Spec.Containers {
				for _, e := range c.Env {
					if e.Name == "TRACEPARENT" {
						t.Errorf("%s: container %q should NOT carry TRACEPARENT when TraceParent is empty", name, c.Name)
					}
				}
			}
			for _, c := range job.Spec.Template.Spec.InitContainers {
				for _, e := range c.Env {
					if e.Name == "TRACEPARENT" {
						t.Errorf("%s: init container %q should NOT carry TRACEPARENT when TraceParent is empty", name, c.Name)
					}
				}
			}
		})
	}
}

// ---- Phase 52 D-07: level-verify worktree-checkout init container ----

// TestBuildJobSpec_Verifier_WorktreeCheckout covers the three statics named
// in 52-05-PLAN.md Task 2 acceptance criteria: (a) present — fields set on a
// JobKindVerifier dispatch composes a second init container after
// envelope-writer, workspace mounted RW in it, main container workspace
// still ReadOnly; (b) credential-absence — no ANTHROPIC_API_KEY / secret
// refs on the checkout container; (c) absent — a task-shaped dispatch
// (fields empty) has no worktree-checkout container.
//
// buildVerifierTestOptions/buildTestOptions carry a ProviderSecretRef, so
// credproxy is ALSO present in these fixtures (pre-existing
// TestBuildJobSpec_HasTwoInitContainers_EnvelopeWriterAndCredproxy
// precedent) — assertions below check container identity/position, not a
// raw total count that would conflate the two orthogonal gates.
func TestBuildJobSpec_Verifier_WorktreeCheckout(t *testing.T) {
	t.Run("present: second init container after envelope-writer, RW workspace, main stays RO", func(t *testing.T) {
		opts := buildVerifierTestOptions()
		opts.WorktreeCheckoutImage = "ghcr.io/jsquirrelz/tide-push:test"
		opts.WorktreeBranch = "tide/run-alpha-1"
		job := BuildJobSpec(opts)

		initContainers := job.Spec.Template.Spec.InitContainers
		if len(initContainers) != 3 {
			t.Fatalf("initContainers count = %d; want 3 (envelope-writer, worktree-checkout, credproxy)", len(initContainers))
		}
		if initContainers[0].Name != ContainerNameEnvelopeWriter {
			t.Errorf("initContainers[0].Name = %q; want %q", initContainers[0].Name, ContainerNameEnvelopeWriter)
		}
		checkout := initContainers[1]
		if checkout.Name != "worktree-checkout" {
			t.Errorf("initContainers[1].Name = %q; want \"worktree-checkout\"", checkout.Name)
		}
		if checkout.Image != opts.WorktreeCheckoutImage {
			t.Errorf("checkout.Image = %q; want %q", checkout.Image, opts.WorktreeCheckoutImage)
		}

		argsJoined := strings.Join(checkout.Args, " ")
		wantParentUID := string(opts.Task.UID)
		for _, want := range []string{
			"--mode=worktree-checkout",
			"--uid=" + wantParentUID,
			"--branch=" + opts.WorktreeBranch,
		} {
			if !strings.Contains(argsJoined, want) {
				t.Errorf("checkout.Args = %q; missing %q", argsJoined, want)
			}
		}

		var wsMount *corev1.VolumeMount
		for i := range checkout.VolumeMounts {
			if checkout.VolumeMounts[i].Name == VolumeProjectWorkspace {
				wsMount = &checkout.VolumeMounts[i]
			}
		}
		if wsMount == nil {
			t.Fatal("worktree-checkout container missing project-workspace VolumeMount")
		}
		if wsMount.MountPath != "/workspace" {
			t.Errorf("checkout workspace MountPath = %q; want \"/workspace\"", wsMount.MountPath)
		}
		if wsMount.ReadOnly {
			t.Error("checkout workspace VolumeMount ReadOnly = true; want false (RW — git worktree add must write)")
		}

		// The verifier's own MAIN container /workspace mount stays ReadOnly —
		// unaffected by the new init container's RW mount of the same volume.
		subagent := job.Spec.Template.Spec.Containers[0]
		var mainWSMount *corev1.VolumeMount
		for i := range subagent.VolumeMounts {
			if subagent.VolumeMounts[i].Name == VolumeProjectWorkspace && subagent.VolumeMounts[i].MountPath == "/workspace" {
				mainWSMount = &subagent.VolumeMounts[i]
			}
		}
		if mainWSMount == nil {
			t.Fatal("subagent missing primary /workspace mount")
		}
		if !mainWSMount.ReadOnly {
			t.Error("subagent primary /workspace mount ReadOnly = false; want true (RO worktree preserved)")
		}

		validatePodSpecVolumeMountRefs(t, job.Spec.Template.Spec)
	})

	t.Run("credential-absence: no ANTHROPIC_API_KEY or secret refs on the checkout container", func(t *testing.T) {
		opts := buildVerifierTestOptions()
		opts.WorktreeCheckoutImage = "ghcr.io/jsquirrelz/tide-push:test"
		opts.WorktreeBranch = "tide/run-alpha-1"
		job := BuildJobSpec(opts)

		checkout := job.Spec.Template.Spec.InitContainers[1]
		for _, e := range checkout.Env {
			if e.Name == "ANTHROPIC_API_KEY" || e.Name == "ANTHROPIC_AUTH_TOKEN" {
				t.Errorf("worktree-checkout container carries credential env %q", e.Name)
			}
		}
		if len(checkout.EnvFrom) != 0 {
			t.Errorf("worktree-checkout container has %d EnvFrom source(s); want 0 (no secret refs)", len(checkout.EnvFrom))
		}
	})

	t.Run("absent: task-shaped dispatch (fields empty, no provider secret) has exactly one init container", func(t *testing.T) {
		opts := buildNoSecretTestOptions() // WorktreeCheckoutImage/WorktreeBranch zero value = ""; no credproxy either
		if opts.WorktreeCheckoutImage != "" || opts.WorktreeBranch != "" {
			t.Fatal("test fixture invariant broken: expected empty WorktreeCheckoutImage/WorktreeBranch")
		}
		job := BuildJobSpec(opts)
		initContainers := job.Spec.Template.Spec.InitContainers
		if len(initContainers) != 1 {
			t.Fatalf("initContainers count = %d; want 1 (envelope-writer only)", len(initContainers))
		}
		if initContainers[0].Name != ContainerNameEnvelopeWriter {
			t.Errorf("initContainers[0].Name = %q; want %q", initContainers[0].Name, ContainerNameEnvelopeWriter)
		}
	})

	t.Run("absent: JobKindVerifier with fields empty never composes a worktree-checkout container", func(t *testing.T) {
		opts := buildVerifierTestOptions() // WorktreeCheckoutImage/WorktreeBranch zero value = ""
		job := BuildJobSpec(opts)
		for _, c := range job.Spec.Template.Spec.InitContainers {
			if c.Name == "worktree-checkout" {
				t.Fatal("worktree-checkout container present despite empty WorktreeCheckoutImage/WorktreeBranch")
			}
		}
	})
}

// TestBuildJobSpec_WorktreeCheckoutAbsentOnPlannerEvenIfFieldsSet proves the
// gate is Kind==JobKindVerifier, not merely "fields set" — a planner
// dispatch never gets a worktree-checkout container even if a caller
// mistakenly populated the fields.
func TestBuildJobSpec_WorktreeCheckoutAbsentOnPlannerEvenIfFieldsSet(t *testing.T) {
	opts := buildPlannerTestOptions()
	opts.WorktreeCheckoutImage = "ghcr.io/jsquirrelz/tide-push:test"
	opts.WorktreeBranch = "tide/run-alpha-1"
	job := BuildJobSpec(opts)
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == "worktree-checkout" {
			t.Fatal("planner dispatch composed a worktree-checkout init container; want none (Kind must be JobKindVerifier)")
		}
	}
}

// ---- Phase 57 MIG-01 (plan 57-10): egress-proxy env vars ----

// proxyEnvVarNames are the six env var names (both letter cases) the egress
// block stamps when opts.EgressProxyEndpoint is set.
var proxyEnvVarNames = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy"}

// findEnvVar returns the value and presence of the named env var in env.
func findEnvVar(env []corev1.EnvVar, name string) (string, bool) {
	for _, e := range env {
		if e.Name == name {
			return e.Value, true
		}
	}
	return "", false
}

// TestBuildJobSpec_EgressProxyEnvAbsentWhenEndpointEmpty verifies that an
// empty EgressProxyEndpoint appends none of the six proxy env vars, and that
// the subagent env slice is byte-identical to what buildTestOptions()
// already produces without ever touching EgressProxyEndpoint — so an
// accidental reordering of the surrounding env assembly also fails this test,
// not just a presence check.
func TestBuildJobSpec_EgressProxyEnvAbsentWhenEndpointEmpty(t *testing.T) {
	baseline := BuildJobSpec(buildTestOptions())
	opts := buildTestOptions()
	if opts.EgressProxyEndpoint != "" {
		t.Fatal("test fixture invariant broken: expected empty EgressProxyEndpoint")
	}
	job := BuildJobSpec(opts)
	gotEnv := job.Spec.Template.Spec.Containers[0].Env
	wantEnv := baseline.Spec.Template.Spec.Containers[0].Env
	if len(gotEnv) != len(wantEnv) {
		t.Fatalf("subagent env length = %d; want %d (byte-identical to pre-egress baseline)", len(gotEnv), len(wantEnv))
	}
	for i := range wantEnv {
		if gotEnv[i] != wantEnv[i] {
			t.Errorf("subagent env[%d] = %+v; want %+v (byte-identical to pre-egress baseline)", i, gotEnv[i], wantEnv[i])
		}
	}
	for _, name := range proxyEnvVarNames {
		if _, found := findEnvVar(gotEnv, name); found {
			t.Errorf("subagent carries %s env var when EgressProxyEndpoint is empty", name)
		}
	}
}

// TestBuildJobSpec_EgressProxyEnvPresentWhenEndpointSet verifies that a
// non-empty EgressProxyEndpoint stamps all six proxy env vars, that the four
// proxy variables equal the configured endpoint, and that NO_PROXY covers
// the loopback + in-cluster DNS suffixes.
func TestBuildJobSpec_EgressProxyEnvPresentWhenEndpointSet(t *testing.T) {
	opts := buildTestOptions()
	opts.EgressProxyEndpoint = "http://tide-egress-proxy.tide-system.svc.cluster.local:3128"
	job := BuildJobSpec(opts)
	env := job.Spec.Template.Spec.Containers[0].Env

	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		val, found := findEnvVar(env, name)
		if !found {
			t.Errorf("subagent missing %s env var when EgressProxyEndpoint is set", name)
			continue
		}
		if val != opts.EgressProxyEndpoint {
			t.Errorf("%s = %q; want %q", name, val, opts.EgressProxyEndpoint)
		}
	}
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		val, found := findEnvVar(env, name)
		if !found {
			t.Errorf("subagent missing %s env var when EgressProxyEndpoint is set", name)
			continue
		}
		for _, want := range []string{"127.0.0.1", "localhost", ".svc.cluster.local"} {
			if !strings.Contains(val, want) {
				t.Errorf("%s = %q; want it to contain %q", name, val, want)
			}
		}
	}
}

// TestBuildJobSpec_EgressProxyExcludesCredproxyLoopback is the direct
// regression pin for T-57-10-01 (the "credentials routed through the egress
// proxy" failure): with both credproxy AND the egress proxy configured,
// ANTHROPIC_BASE_URL must still point at the loopback credproxy sidecar, and
// that URL's host (127.0.0.1) must appear in NO_PROXY.
func TestBuildJobSpec_EgressProxyExcludesCredproxyLoopback(t *testing.T) {
	opts := buildTestOptions() // Project.Spec.ProviderSecretRef set -> credproxyEnabled
	opts.EgressProxyEndpoint = "http://tide-egress-proxy.tide-system.svc.cluster.local:3128"
	job := BuildJobSpec(opts)
	env := job.Spec.Template.Spec.Containers[0].Env

	baseURL, found := findEnvVar(env, "ANTHROPIC_BASE_URL")
	if !found {
		t.Fatal("subagent missing ANTHROPIC_BASE_URL env var when credproxy is enabled")
	}
	wantBaseURL := "https://127.0.0.1:8443/anthropic"
	if baseURL != wantBaseURL {
		t.Fatalf("ANTHROPIC_BASE_URL = %q; want %q", baseURL, wantBaseURL)
	}

	noProxy, found := findEnvVar(env, "NO_PROXY")
	if !found {
		t.Fatal("subagent missing NO_PROXY env var when EgressProxyEndpoint is set")
	}
	if !strings.Contains(noProxy, "127.0.0.1") {
		t.Errorf("NO_PROXY = %q; must contain 127.0.0.1 (ANTHROPIC_BASE_URL's host) or credproxy traffic would route through the egress proxy", noProxy)
	}
}

// TestBuildJobSpec_EgressProxyEnvPresentForEveryJobKind proves the egress
// block is applied unconditionally for JobKindExecutor, JobKindPlanner, and
// JobKindVerifier — a future refactor cannot quietly exempt one dispatch
// class (T-57-10-04).
func TestBuildJobSpec_EgressProxyEnvPresentForEveryJobKind(t *testing.T) {
	endpoint := "http://tide-egress-proxy.tide-system.svc.cluster.local:3128"
	cases := []struct {
		name string
		opts BuildOptions
	}{
		{"JobKindExecutor", buildTestOptions()},
		{"JobKindPlanner", buildPlannerTestOptions()},
		{"JobKindVerifier", buildVerifierTestOptions()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.EgressProxyEndpoint = endpoint
			job := BuildJobSpec(opts)
			env := job.Spec.Template.Spec.Containers[0].Env
			for _, name := range proxyEnvVarNames {
				if _, found := findEnvVar(env, name); !found {
					t.Errorf("subagent missing %s env var for %s when EgressProxyEndpoint is set", name, tc.name)
				}
			}
		})
	}
}

// ---- quick 260729-lge2: shadow sibling-UID transport ----

// TestBuildJobSpec_ShadowUIDEnvPresentWhenSet verifies that non-empty
// BuildOptions.ShadowCandidateUID/ShadowReferenceUID stamp
// TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID on the subagent
// container with the exact values (mirrors the GateCommand/TraceParent
// conditional-append shape).
func TestBuildJobSpec_ShadowUIDEnvPresentWhenSet(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.ShadowCandidateUID = "candidate-uid-test"
	opts.ShadowReferenceUID = "reference-uid-test"
	job := BuildJobSpec(opts)
	env := job.Spec.Template.Spec.Containers[0].Env

	val, found := findEnvVar(env, "TIDE_SHADOW_CANDIDATE_UID")
	if !found {
		t.Fatal("subagent missing TIDE_SHADOW_CANDIDATE_UID env var when ShadowCandidateUID is set")
	}
	if val != opts.ShadowCandidateUID {
		t.Errorf("TIDE_SHADOW_CANDIDATE_UID = %q; want %q", val, opts.ShadowCandidateUID)
	}

	val, found = findEnvVar(env, "TIDE_SHADOW_REFERENCE_UID")
	if !found {
		t.Fatal("subagent missing TIDE_SHADOW_REFERENCE_UID env var when ShadowReferenceUID is set")
	}
	if val != opts.ShadowReferenceUID {
		t.Errorf("TIDE_SHADOW_REFERENCE_UID = %q; want %q", val, opts.ShadowReferenceUID)
	}
}

// TestBuildJobSpec_ShadowUIDEnvAbsentWhenEmpty verifies that empty
// ShadowCandidateUID/ShadowReferenceUID (every non-shadow dispatch) appends
// neither env var, and that the subagent env slice is byte-identical to the
// untouched baseline — a regression pin mirroring
// TestBuildJobSpec_EgressProxyEnvAbsentWhenEndpointEmpty.
func TestBuildJobSpec_ShadowUIDEnvAbsentWhenEmpty(t *testing.T) {
	baseline := BuildJobSpec(buildTestOptions())
	opts := buildTestOptions()
	if opts.ShadowCandidateUID != "" || opts.ShadowReferenceUID != "" {
		t.Fatal("test fixture invariant broken: expected empty ShadowCandidateUID/ShadowReferenceUID")
	}
	job := BuildJobSpec(opts)
	gotEnv := job.Spec.Template.Spec.Containers[0].Env
	wantEnv := baseline.Spec.Template.Spec.Containers[0].Env
	if len(gotEnv) != len(wantEnv) {
		t.Fatalf("subagent env length = %d; want %d (byte-identical to untouched baseline)", len(gotEnv), len(wantEnv))
	}
	for i := range wantEnv {
		if gotEnv[i] != wantEnv[i] {
			t.Errorf("subagent env[%d] = %+v; want %+v (byte-identical to untouched baseline)", i, gotEnv[i], wantEnv[i])
		}
	}
	for _, name := range []string{"TIDE_SHADOW_CANDIDATE_UID", "TIDE_SHADOW_REFERENCE_UID"} {
		if _, found := findEnvVar(gotEnv, name); found {
			t.Errorf("subagent carries %s env var when ShadowCandidateUID/ShadowReferenceUID are empty", name)
		}
	}
}

// ---- Phase 59 FAN-04: generate-and-filter candidate-UID transport ----

// TestBuildFilterEnv_EmptyProducesNoEnvVar verifies that an empty
// BuildOptions.FilterCandidateUID (every non-filter dispatch) appends no
// TIDE_FILTER_CANDIDATE_UID env var — empty = off, mirrors the shadow-UID
// convention.
func TestBuildFilterEnv_EmptyProducesNoEnvVar(t *testing.T) {
	opts := buildVerifierTestOptions()
	if opts.FilterCandidateUID != "" {
		t.Fatal("test fixture invariant broken: expected empty FilterCandidateUID")
	}
	job := BuildJobSpec(opts)
	env := job.Spec.Template.Spec.Containers[0].Env
	if _, found := findEnvVar(env, "TIDE_FILTER_CANDIDATE_UID"); found {
		t.Error("subagent carries TIDE_FILTER_CANDIDATE_UID env var when FilterCandidateUID is empty")
	}
}

// TestBuildFilterEnv_SetProducesExactlyOneEnvVar verifies that a non-empty
// BuildOptions.FilterCandidateUID stamps exactly one TIDE_FILTER_CANDIDATE_UID
// env var on the subagent container with the exact value.
func TestBuildFilterEnv_SetProducesExactlyOneEnvVar(t *testing.T) {
	opts := buildVerifierTestOptions()
	opts.FilterCandidateUID = "filter-candidate-uid-test"
	job := BuildJobSpec(opts)
	env := job.Spec.Template.Spec.Containers[0].Env

	val, found := findEnvVar(env, "TIDE_FILTER_CANDIDATE_UID")
	if !found {
		t.Fatal("subagent missing TIDE_FILTER_CANDIDATE_UID env var when FilterCandidateUID is set")
	}
	if val != opts.FilterCandidateUID {
		t.Errorf("TIDE_FILTER_CANDIDATE_UID = %q; want %q", val, opts.FilterCandidateUID)
	}

	count := 0
	for _, e := range env {
		if e.Name == "TIDE_FILTER_CANDIDATE_UID" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("TIDE_FILTER_CANDIDATE_UID appears %d times; want exactly 1", count)
	}
}

// TestBuildFilterEnv_IndependentOfShadowEnv verifies that setting
// FilterCandidateUID does not affect the shadow env vars and vice versa —
// the two knobs are independent (Phase 59 FAN-04, D-05).
func TestBuildFilterEnv_IndependentOfShadowEnv(t *testing.T) {
	// FilterCandidateUID set, Shadow* left empty: no shadow env vars appear.
	opts := buildVerifierTestOptions()
	opts.FilterCandidateUID = "filter-candidate-uid-test"
	job := BuildJobSpec(opts)
	env := job.Spec.Template.Spec.Containers[0].Env
	for _, name := range []string{"TIDE_SHADOW_CANDIDATE_UID", "TIDE_SHADOW_REFERENCE_UID"} {
		if _, found := findEnvVar(env, name); found {
			t.Errorf("subagent carries %s env var when only FilterCandidateUID is set", name)
		}
	}

	// Shadow* set, FilterCandidateUID left empty: no filter env var appears.
	opts2 := buildVerifierTestOptions()
	opts2.ShadowCandidateUID = "candidate-uid-test"
	opts2.ShadowReferenceUID = "reference-uid-test"
	job2 := BuildJobSpec(opts2)
	env2 := job2.Spec.Template.Spec.Containers[0].Env
	if _, found := findEnvVar(env2, "TIDE_FILTER_CANDIDATE_UID"); found {
		t.Error("subagent carries TIDE_FILTER_CANDIDATE_UID env var when only Shadow* is set")
	}

	// Both set together: all three env vars present with their own values.
	opts3 := buildVerifierTestOptions()
	opts3.FilterCandidateUID = "filter-candidate-uid-test"
	opts3.ShadowCandidateUID = "candidate-uid-test"
	opts3.ShadowReferenceUID = "reference-uid-test"
	job3 := BuildJobSpec(opts3)
	env3 := job3.Spec.Template.Spec.Containers[0].Env
	if val, found := findEnvVar(env3, "TIDE_FILTER_CANDIDATE_UID"); !found || val != opts3.FilterCandidateUID {
		t.Errorf("TIDE_FILTER_CANDIDATE_UID = %q, found=%v; want %q, found=true", val, found, opts3.FilterCandidateUID)
	}
	if val, found := findEnvVar(env3, "TIDE_SHADOW_CANDIDATE_UID"); !found || val != opts3.ShadowCandidateUID {
		t.Errorf("TIDE_SHADOW_CANDIDATE_UID = %q, found=%v; want %q, found=true", val, found, opts3.ShadowCandidateUID)
	}
	if val, found := findEnvVar(env3, "TIDE_SHADOW_REFERENCE_UID"); !found || val != opts3.ShadowReferenceUID {
		t.Errorf("TIDE_SHADOW_REFERENCE_UID = %q, found=%v; want %q, found=true", val, found, opts3.ShadowReferenceUID)
	}
}

// TestBuildJobSpec_DispatchRoleLabels_SelectedByEgressNetworkPolicy pins
// run_command's load-bearing docstring claim (60-REVIEW.md WR-03): the
// deny-all-except-{proxy,DNS} egress NetworkPolicy
// (charts/tide/templates/dispatch-egress-networkpolicy.yaml) selects
// dispatch pods by tideproject.k8s/role In {planner, executor, verifier} —
// and every dispatch pod class BuildJobSpec produces (including the
// task-rung shadow-pair sibling, which is an ordinary JobKindExecutor
// dispatch) carries a pod-template role label the selector matches. The
// live egress test (test/integration/kind/egress_policy_test.go) probes
// role=planner only and predates the executor role; this unit pin covers
// every role so a chart-selector or label-stamping drift turns red at unit
// speed. run_command grants the model an unrestricted shell whose SOLE
// network containment is this NetworkPolicy — a silent selector mismatch
// would leave that shell unconfined at the network layer.
func TestBuildJobSpec_DispatchRoleLabels_SelectedByEgressNetworkPolicy(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "charts", "tide", "templates", "dispatch-egress-networkpolicy.yaml"))
	if err != nil {
		t.Fatalf("read dispatch-egress-networkpolicy.yaml: %v", err)
	}
	policy := string(raw)

	// Isolate the podSelector's role matchExpressions values block — the
	// selector text is static (never templated), so a plain text scan pins
	// it without a helm render.
	keyIdx := strings.Index(policy, "key: tideproject.k8s/role")
	if keyIdx < 0 {
		t.Fatal("dispatch-egress-networkpolicy.yaml no longer selects on tideproject.k8s/role — re-verify the run_command egress containment claim")
	}
	valuesBlock := policy[keyIdx:]
	if end := strings.Index(valuesBlock, "policyTypes:"); end >= 0 {
		valuesBlock = valuesBlock[:end]
	}

	cases := []struct {
		name string
		opts BuildOptions
	}{
		// The executor case is the WR-03 subject: a task-rung shadow-pair
		// sibling dispatches as an ordinary JobKindExecutor Job.
		{"executor", buildTestOptions()},
		{"planner", buildPlannerTestOptions()},
		{"verifier", buildVerifierTestOptions()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			job := BuildJobSpec(tc.opts)
			role := job.Spec.Template.Labels["tideproject.k8s/role"]
			if role == "" {
				t.Fatal("pod template carries no tideproject.k8s/role label — the egress NetworkPolicy would not select this dispatch pod at all")
			}
			if role != tc.name {
				t.Errorf("pod template role label = %q; want %q", role, tc.name)
			}
			if !strings.Contains(valuesBlock, "- "+role) {
				t.Errorf("NetworkPolicy role matchExpressions does not include %q — the %s dispatch pod's shell egress would be UNCONFINED at the network layer:\n%s", role, tc.name, valuesBlock)
			}
		})
	}
}

// ---- Phase 63 D-10: per-provider ProviderConfig.SecretRef ----

// buildTwoProviderSecretOptions constructs executor BuildOptions for a
// Project carrying the singular ProviderSecretRef PLUS two providers[]
// entries with distinct SecretRef values — the base fixture Task 1's
// dedup/multi-source behavior cases build on.
func buildTwoProviderSecretOptions() BuildOptions {
	opts := buildTestOptions()
	project := *opts.Project
	project.Spec.Providers = []tidev1alpha3.ProviderConfig{
		{Name: "anthropic", SecretRef: "anthropic-key"},
		{Name: "anthropic", SecretRef: "openai-key"},
	}
	opts.Project = &project
	return opts
}

// TestBuildJobSpec_PerProviderSecretRef_AddsCredproxyEnvFromSource verifies
// that a single providers[] entry carrying secretRef adds an ADDITIONAL
// credproxy EnvFrom source naming that Secret, alongside the existing
// signing-key + singular-ProviderSecretRef sources.
func TestBuildJobSpec_PerProviderSecretRef_AddsCredproxyEnvFromSource(t *testing.T) {
	opts := buildTestOptions()
	project := *opts.Project
	project.Spec.Providers = []tidev1alpha3.ProviderConfig{
		{Name: "anthropic", SecretRef: "openai-key"},
	}
	opts.Project = &project

	job := BuildJobSpec(opts)
	initContainers := job.Spec.Template.Spec.InitContainers
	if len(initContainers) < 2 {
		t.Fatalf("expected at least 2 initContainers, got %d", len(initContainers))
	}
	credproxy := initContainers[1]

	names := map[string]bool{}
	for _, ef := range credproxy.EnvFrom {
		if ef.SecretRef != nil {
			names[ef.SecretRef.Name] = true
		}
	}
	if !names["tide-signing-key"] {
		t.Error("credproxy EnvFrom missing tide-signing-key secret ref")
	}
	if !names[opts.Project.Spec.ProviderSecretRef] {
		t.Errorf("credproxy EnvFrom missing singular providerSecretRef %q", opts.Project.Spec.ProviderSecretRef)
	}
	if !names["openai-key"] {
		t.Error("credproxy EnvFrom missing per-provider secretRef \"openai-key\"")
	}
	if len(names) != 3 {
		t.Errorf("credproxy EnvFrom carries %d distinct secret names %v; want exactly 3", len(names), names)
	}
}

// TestBuildJobSpec_TwoDistinctPerProviderSecretRefs_ProduceTwoDedupedSources
// verifies that two providers[] entries with distinct secretRef values each
// contribute their own credproxy EnvFrom source, and that repeating a value
// (or matching the singular ProviderSecretRef) does not duplicate a source.
func TestBuildJobSpec_TwoDistinctPerProviderSecretRefs_ProduceTwoDedupedSources(t *testing.T) {
	opts := buildTestOptions()
	project := *opts.Project
	project.Spec.Providers = []tidev1alpha3.ProviderConfig{
		{Name: "anthropic", SecretRef: "openai-key"},
		{Name: "anthropic", SecretRef: "openai-key-2"},
		// Repeats an already-seen per-provider value — must NOT duplicate.
		{Name: "anthropic", SecretRef: "openai-key"},
		// Matches the singular ProviderSecretRef — must NOT duplicate.
		{Name: "anthropic", SecretRef: opts.Project.Spec.ProviderSecretRef},
	}
	opts.Project = &project

	job := BuildJobSpec(opts)
	credproxy := job.Spec.Template.Spec.InitContainers[1]

	var names []string
	seen := map[string]int{}
	for _, ef := range credproxy.EnvFrom {
		if ef.SecretRef == nil {
			continue
		}
		names = append(names, ef.SecretRef.Name)
		seen[ef.SecretRef.Name]++
	}
	for name, count := range seen {
		if count > 1 {
			t.Errorf("credproxy EnvFrom carries secret %q %d times; want exactly 1 (dedup)", name, count)
		}
	}
	wantNames := map[string]bool{"tide-signing-key": true, opts.Project.Spec.ProviderSecretRef: true, "openai-key": true, "openai-key-2": true}
	if len(seen) != len(wantNames) {
		t.Errorf("credproxy EnvFrom secret names = %v; want exactly %v", names, wantNames)
	}
	for want := range wantNames {
		if seen[want] == 0 {
			t.Errorf("credproxy EnvFrom missing expected secret %q; got %v", want, names)
		}
	}
}

// TestBuildJobSpec_ProviderEntryWithNoSecretRef_AddsNoSource verifies that a
// providers[] entry with an empty SecretRef contributes no EnvFrom source
// (K8s rejects an empty SecretRef.Name).
func TestBuildJobSpec_ProviderEntryWithNoSecretRef_AddsNoSource(t *testing.T) {
	opts := buildTestOptions()
	project := *opts.Project
	project.Spec.Providers = []tidev1alpha3.ProviderConfig{
		{Name: "anthropic"}, // SecretRef empty
	}
	opts.Project = &project

	job := BuildJobSpec(opts)
	credproxy := job.Spec.Template.Spec.InitContainers[1]
	if len(credproxy.EnvFrom) != 2 {
		t.Errorf("credproxy EnvFrom has %d sources; want exactly 2 (signing-key + singular providerSecretRef, no source for the secretRef-less provider entry)", len(credproxy.EnvFrom))
	}
}

// TestBuildJobSpec_PerProviderSecretRef_NeverReachesSubagentContainer is the
// D-C4 LOAD-BEARING security gate for Phase 63 D-10: every per-provider
// secretRef must land on the credproxy sidecar ONLY — the subagent
// container's EnvFrom and Env must carry no reference to any provider
// secret name, per-provider or singular.
func TestBuildJobSpec_PerProviderSecretRef_NeverReachesSubagentContainer(t *testing.T) {
	opts := buildTwoProviderSecretOptions()
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]

	forbidden := []string{opts.Project.Spec.ProviderSecretRef, "anthropic-key", "openai-key"}
	for _, ef := range subagent.EnvFrom {
		if ef.SecretRef == nil {
			continue
		}
		for _, f := range forbidden {
			if ef.SecretRef.Name == f {
				t.Errorf("subagent container EnvFrom references provider secret %q; D-C4 violation — only the credproxy sidecar should reference it", f)
			}
		}
	}
	for _, e := range subagent.Env {
		for _, f := range forbidden {
			if e.Value == f {
				t.Errorf("subagent container env var %s=%q carries a provider secret NAME; D-C4 violation", e.Name, e.Value)
			}
		}
	}
}

// TestBuildJobSpec_CredproxyEnabled_WhenOnlyPerProviderSecretRefSet verifies
// that credproxy is injected when a Project carries NO singular
// ProviderSecretRef but DOES carry a providers[] entry with its own
// SecretRef (D-10's "either" enablement condition).
func TestBuildJobSpec_CredproxyEnabled_WhenOnlyPerProviderSecretRefSet(t *testing.T) {
	opts := buildNoSecretTestOptions() // ProviderSecretRef == ""
	project := *opts.Project
	project.Spec.Providers = []tidev1alpha3.ProviderConfig{
		{Name: "anthropic", SecretRef: "openai-key"},
	}
	opts.Project = &project

	job := BuildJobSpec(opts)
	spec := job.Spec.Template.Spec
	var hasCredproxy bool
	for _, c := range spec.InitContainers {
		if c.Name == ContainerNameCredproxy {
			hasCredproxy = true
		}
	}
	if !hasCredproxy {
		t.Error("credproxy initContainer should be present when only a per-provider secretRef is set (no singular ProviderSecretRef)")
	}
	validatePodSpecVolumeMountRefs(t, spec)
}

// TestBuildJobSpec_Credproxy_AbsentWhenNoSecretRefAnywhere verifies that
// credproxy stays absent when NEITHER the singular ProviderSecretRef NOR any
// providers[].secretRef is set — the $0 stub path must remain unaffected by
// the D-10 enablement extension.
func TestBuildJobSpec_Credproxy_AbsentWhenNoSecretRefAnywhere(t *testing.T) {
	opts := buildNoSecretTestOptions()
	project := *opts.Project
	project.Spec.Providers = []tidev1alpha3.ProviderConfig{
		{Name: "anthropic"}, // SecretRef empty
	}
	opts.Project = &project

	job := BuildJobSpec(opts)
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == ContainerNameCredproxy {
			t.Error("credproxy initContainer must stay ABSENT when no secretRef is set anywhere")
		}
	}
}

// ---- Phase 63 D-09: OPENAI_BASE_URL alongside prefixed ANTHROPIC_BASE_URL ----

// TestBuildJobSpec_OpenAIBaseURL_PresentWithOpenAIPrefix verifies that a
// credproxy-enabled dispatch carries OPENAI_BASE_URL pointing at the
// loopback credproxy listener's /openai route prefix, WITH the trailing /v1
// the OpenAI SDK's own base_url convention requires (plan 63-10 Task 1, live
// finding: the OpenAI SDK's resource paths are bare ("/chat/completions")
// and expect /v1 to already be part of base_url, unlike Anthropic's SDK
// whose resource paths embed "/v1/messages" in full — omitting it here means
// every real request 403s at credproxy's own allowlist before ever reaching
// OpenAI).
func TestBuildJobSpec_OpenAIBaseURL_PresentWithOpenAIPrefix(t *testing.T) {
	opts := buildTestOptions() // has ProviderSecretRef set, credproxy enabled
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]
	val, found := findEnvVar(subagent.Env, "OPENAI_BASE_URL")
	if !found {
		t.Fatal("subagent container is missing OPENAI_BASE_URL env var")
	}
	want := "https://127.0.0.1:8443/openai/v1"
	if val != want {
		t.Errorf("OPENAI_BASE_URL = %q; want %q", val, want)
	}
	if !strings.HasSuffix(val, "/openai/v1") {
		t.Errorf("OPENAI_BASE_URL = %q; want a value ending with the /openai/v1 route prefix", val)
	}
}

// TestBuildJobSpec_AnthropicBaseURL_EndsWithAnthropicPrefix is a focused
// suffix assertion (the sibling exact-value test above already pins the
// full string) mirroring the acceptance criterion's own phrasing.
func TestBuildJobSpec_AnthropicBaseURL_EndsWithAnthropicPrefix(t *testing.T) {
	opts := buildTestOptions()
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]
	val, found := findEnvVar(subagent.Env, "ANTHROPIC_BASE_URL")
	if !found {
		t.Fatal("subagent container is missing ANTHROPIC_BASE_URL env var")
	}
	if !strings.HasSuffix(val, "/anthropic") {
		t.Errorf("ANTHROPIC_BASE_URL = %q; want a value ending with the /anthropic route prefix", val)
	}
}

// TestBuildJobSpec_NeitherBaseURLEnvVar_WhenCredproxyDisabled verifies that
// a credproxy-disabled dispatch (the $0 stub path) carries NEITHER
// ANTHROPIC_BASE_URL NOR OPENAI_BASE_URL.
func TestBuildJobSpec_NeitherBaseURLEnvVar_WhenCredproxyDisabled(t *testing.T) {
	opts := buildNoSecretTestOptions()
	job := BuildJobSpec(opts)
	subagent := job.Spec.Template.Spec.Containers[0]
	for _, name := range []string{"ANTHROPIC_BASE_URL", "OPENAI_BASE_URL"} {
		if _, found := findEnvVar(subagent.Env, name); found {
			t.Errorf("subagent container carries %s when credproxy is disabled; want absent", name)
		}
	}
}

// ---- Phase 63 D-09: TIDE_ALLOWED_ROUTES provider tagging ----

// TestMarshalAllowedRoutes_TagsProvider verifies that marshalAllowedRoutes
// stamps the owning ProviderConfig.Name onto each serialized route row, so
// credproxy can bind a Project-supplied extra route to exactly one
// provider's allowlist.
func TestMarshalAllowedRoutes_TagsProvider(t *testing.T) {
	providers := []tidev1alpha3.ProviderConfig{
		{
			Name: "anthropic",
			AllowedRoutes: []tidev1alpha3.RouteSpec{
				{Method: "GET", PathPrefix: "/v1/files"},
			},
		},
	}
	got := marshalAllowedRoutes(providers)
	if !strings.Contains(got, `"provider":"anthropic"`) {
		t.Errorf("marshalAllowedRoutes(...) = %q; want it to carry \"provider\":\"anthropic\"", got)
	}
}

// The sidecar's upstream leg crosses the pod boundary too. Test every
// dispatch class, including disabled egress, without changing chart defaults.
func TestBuildJobSpec_CredproxyUpstreamUsesEgressProxy(t *testing.T) {
	for _, opts := range []BuildOptions{buildTestOptions(), buildPlannerTestOptions(), buildVerifierTestOptions()} {
		for _, endpoint := range []string{"", "http://tide-egress-proxy.tide-system.svc:3128"} {
			opts.EgressProxyEndpoint = endpoint
			job := BuildJobSpec(opts)
			found := false
			for _, c := range job.Spec.Template.Spec.InitContainers {
				if c.Name != ContainerNameCredproxy {
					continue
				}
				found = true
				for _, name := range proxyEnvVarNames {
					value, present := findEnvVar(c.Env, name)
					if endpoint == "" {
						if present {
							t.Errorf("disabled egress injected %s", name)
						}
						continue
					}
					want := endpoint
					if name == "NO_PROXY" || name == "no_proxy" {
						want = "127.0.0.1,localhost,::1"
					}
					if !present || value != want {
						t.Errorf("sidecar %s = %q, want %q", name, value, want)
					}
				}
			}
			if !found {
				t.Fatal("fixture must contain the credential sidecar")
			}
		}
	}
}

// Completion receipts must survive an arbitrarily delayed manager. Billing
// acknowledgement alone does not prove that outcome writes have completed.
func TestDispatchReceiptRetention(t *testing.T) {
	for _, kind := range []JobKind{JobKindExecutor, JobKindPlanner, JobKindVerifier} {
		t.Run(string(kind), func(t *testing.T) {
			opts := buildTestOptions()
			if kind == JobKindPlanner {
				opts = buildPlannerTestOptions()
			}
			opts.Kind = kind
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			if job.Spec.TTLSecondsAfterFinished != nil {
				t.Fatalf("unconsumed receipt expires after %d seconds", *job.Spec.TTLSecondsAfterFinished)
			}
		})
	}
}
