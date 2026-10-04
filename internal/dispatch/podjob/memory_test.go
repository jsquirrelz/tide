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
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/memory"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func memoryFixture(t *testing.T, kind JobKind) (BuildOptions, *EndpointAdmission, *memory.Verifier) {
	t.Helper()
	opts := buildTestOptions()
	opts.Kind = kind
	opts.ReadOnly = kind == JobKindVerifier
	opts.SubagentImage = "example.invalid/runtime@sha256:" + strings.Repeat("a", 64)
	opts.Task.Spec.Caps.WallClockSeconds = 120
	opts.Caps = opts.Task.Spec.Caps
	opts.Project.Spec.Memory = &tidev1.MemoryRequest{Mode: "project", Recall: memoryRecallOptional, MaxPromptTokens: 1500}
	opts.EnvelopeInJSON, _ = json.Marshal(dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1,
		Kind: dispatch.KindTaskEnvelopeIn, TaskUID: string(opts.Task.UID), Role: string(kind)})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	issuer, err := memory.NewIssuer(private, "https://memory.invalid", "memory-key")
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := memory.NewVerifier(public, "https://memory.invalid")
	if err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project).Build()
	admission := &EndpointAdmission{Reader: c, MemoryService: &MemoryAdmission{Issuer: issuer,
		URL: "https://memory.mcp-work.svc.cluster.local:9443", CASecretName: "memory-ca"}}
	return opts, admission, verifier
}

func runtimeContainer(t *testing.T, job *batchv1.Job) *corev1.Container {
	t.Helper()
	for i := range job.Spec.Template.Spec.Containers {
		if job.Spec.Template.Spec.Containers[i].Name == ContainerNameSubagent {
			return &job.Spec.Template.Spec.Containers[i]
		}
	}
	t.Fatal("runtime container missing")
	return nil
}

func envValue(container *corev1.Container, name string) string {
	for _, e := range container.Env {
		if e.Name == name {
			return e.Value
		}
	}
	return ""
}

func TestMemoryCredentialAttachesToExecutorJobs(t *testing.T) {
	opts, admission, verifier := memoryFixture(t, JobKindExecutor)
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := admission.prepareMemory(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	subagent := runtimeContainer(t, prepared)
	token := envValue(subagent, memoryTokenEnv)
	if token == "" {
		t.Fatal("memory credential missing from the runtime container")
	}
	claims, err := verifier.Verify(token, time.Now())
	if err != nil {
		t.Fatalf("minted credential does not verify: %v", err)
	}
	want := MemoryScope(opts.Project)
	if claims.Scope() != want || claims.Role != memory.RoleRecall || claims.Dispatch != prepared.Name {
		t.Fatalf("credential scope/role/dispatch wrong: %+v", claims)
	}
	if envValue(subagent, memoryURLEnv) == "" || envValue(subagent, memoryCAEnv) != memoryCAPath ||
		envValue(subagent, memoryRecallEnv) != memoryRecallOptional || envValue(subagent, memoryBudgetEnv) != "1500" {
		t.Fatal("memory environment incomplete")
	}
	if prepared.Annotations[MemoryScopeAnnotation] != want.Digest() {
		t.Fatal("scope annotation missing")
	}
	for _, init := range prepared.Spec.Template.Spec.InitContainers {
		if envValue(&init, memoryTokenEnv) != "" {
			t.Fatal("memory credential leaked to an init container")
		}
	}
	found := false
	for _, volume := range prepared.Spec.Template.Spec.Volumes {
		if volume.Name == "memory-ca" && volume.Secret != nil && volume.Secret.SecretName == "memory-ca" {
			found = true
		}
	}
	if !found {
		t.Fatal("memory CA volume missing")
	}
}

func TestMemoryComposesAfterMCPAdmission(t *testing.T) {
	// Create runs prepareMCP first; the memory preparer must accept a Job
	// that already carries the admission-issued MCP credential (the combined
	// lap failed exactly here: mcpEnvelope's origin guard is MCP-specific).
	opts, admission, verifier := memoryFixture(t, JobKindExecutor)
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	mcpCarrying := runtimeContainer(t, job)
	mcpCarrying.Env = append(mcpCarrying.Env,
		corev1.EnvVar{Name: "TIDE_MCP_TOKEN", Value: "admission-issued"},
		corev1.EnvVar{Name: "TIDE_MCP_CA_FILE", Value: "/etc/tide/mcp/ca.crt"})
	prepared, err := admission.prepareMemory(context.Background(), job)
	if err != nil {
		t.Fatalf("memory refused an MCP-credentialed Job: %v", err)
	}
	subagent := runtimeContainer(t, prepared)
	token := envValue(subagent, memoryTokenEnv)
	if token == "" || envValue(subagent, "TIDE_MCP_TOKEN") != "admission-issued" {
		t.Fatal("memory credential missing or MCP credential disturbed")
	}
	if _, err := verifier.Verify(token, time.Now()); err != nil {
		t.Fatalf("composed credential does not verify: %v", err)
	}
}

func TestMemoryLeavesNonExecutorAndDisabledProjectsUntouched(t *testing.T) {
	opts, admission, _ := memoryFixture(t, JobKindVerifier)
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := admission.prepareMemory(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if envValue(runtimeContainer(t, prepared), memoryTokenEnv) != "" {
		t.Fatal("verifier role received a memory credential")
	}
	opts, admission, _ = memoryFixture(t, JobKindExecutor)
	opts.Project.Spec.Memory = nil
	job, err = BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	// The fake reader still holds the memory-enabled copy; rebuild admission
	// against the disabled Project so the lookup observes it.
	scheme := runtime2()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project).Build()
	admission = &EndpointAdmission{Reader: c, MemoryService: admission.MemoryService}
	prepared, err = admission.prepareMemory(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if envValue(runtimeContainer(t, prepared), memoryTokenEnv) != "" {
		t.Fatal("memory-disabled Project received a credential")
	}
}

func runtime2() *runtime.Scheme {
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	return scheme
}

func TestRequiredRecallWithoutServiceRefusesDispatch(t *testing.T) {
	opts, admission, _ := memoryFixture(t, JobKindExecutor)
	opts.Project.Spec.Memory.Recall = "required"
	c := fake.NewClientBuilder().WithScheme(runtime2()).WithObjects(opts.Project).Build()
	unconfigured := &EndpointAdmission{Reader: c}
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = unconfigured.prepareMemory(context.Background(), job); err == nil {
		t.Fatal("required recall dispatched without a configured service")
	}
	opts.Project.Spec.Memory.Recall = memoryRecallOptional
	c = fake.NewClientBuilder().WithScheme(runtime2()).WithObjects(opts.Project).Build()
	optional := &EndpointAdmission{Reader: c}
	if _, err = optional.prepareMemory(context.Background(), job); err != nil {
		t.Fatalf("optional recall must degrade, not fail: %v", err)
	}
	_ = admission
}

func TestHandoffReceiptIsDeterministicBoundedAndScoped(t *testing.T) {
	opts, _, _ := memoryFixture(t, JobKindExecutor)
	task := opts.Task
	task.Status.Attempt = 2
	task.Status.LockedSHA = "abc123def"
	task.Spec.DeclaredOutputPaths = []string{"result.txt"}
	first, err := BuildMemoryHandoffReceipt(task, opts.Project)
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildMemoryHandoffReceipt(task, opts.Project)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) {
		t.Fatal("handoff receipt is not deterministic")
	}
	if len(first.Records) != 1 || first.Records[0].Kind != memory.KindHandoff {
		t.Fatalf("unexpected receipt shape: %+v", first)
	}
	if err := memory.ValidateIngest(first.Records[0], MemoryScope(opts.Project)); err != nil {
		t.Fatalf("handoff record fails trusted validation: %v", err)
	}
	if !strings.Contains(first.Records[0].Claim, "attempt 2") || !strings.Contains(first.Records[0].Claim, "abc123def") {
		t.Fatalf("claim lacks attempt/revision anchors: %s", first.Records[0].Claim)
	}
}

func TestIngestJobIsBoundedAndLabeled(t *testing.T) {
	opts, _, _ := memoryFixture(t, JobKindExecutor)
	receipt, err := BuildMemoryHandoffReceipt(opts.Task, opts.Project)
	if err != nil {
		t.Fatal(err)
	}
	job, err := BuildMemoryIngestJob(opts.Task, receipt, MemoryIngestOptions{
		Image: "tide-memory:local", Token: "token", URL: "https://memory.mcp-work.svc:9443", CA: "memory-ca"})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Name) > 63 || job.Labels["tideproject.k8s/role"] != "memory-ingest" {
		t.Fatalf("job identity out of bounds: %s %v", job.Name, job.Labels)
	}
	if job.Spec.Template.Labels["tideproject.k8s/role"] != "memory-ingest" {
		t.Fatal("network-policy-selectable pod label missing")
	}
	container := job.Spec.Template.Spec.Containers[0]
	if container.Args[0] != "-ingest" {
		t.Fatal("ingest mode not selected")
	}
	var decoded memory.Receipt
	if err := json.Unmarshal([]byte(envValue(&container, "TIDE_MEMORY_RECEIPT")), &decoded); err != nil ||
		decoded.DispatchUID != receipt.DispatchUID {
		t.Fatalf("receipt env mangled: %v", err)
	}
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds > 300 ||
		job.Spec.TTLSecondsAfterFinished == nil {
		t.Fatal("ingest job lifetime unbounded")
	}
	if job.Spec.Template.Spec.AutomountServiceAccountToken == nil || *job.Spec.Template.Spec.AutomountServiceAccountToken {
		t.Fatal("ingest job mounts a service-account token")
	}
}
