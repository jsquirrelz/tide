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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/memory"
)

// Memory environment names on the runtime container. The memory token is a
// dedicated audience: never the inference proxy token, never an MCP token.
const (
	memoryTokenEnv  = "TIDE_MEMORY_TOKEN"
	memoryURLEnv    = "TIDE_MEMORY_URL"
	memoryCAEnv     = "TIDE_MEMORY_CA_FILE"
	memoryRecallEnv = "TIDE_MEMORY_RECALL"
	memoryBudgetEnv = "TIDE_MEMORY_MAX_PROMPT_TOKENS"
	memoryCAPath    = "/etc/tide/memory/ca.crt"
)

const memoryRecallOptional = "optional"

// MemoryScopeAnnotation records the resolved scope digest for evidence.
const MemoryScopeAnnotation = "tideproject.k8s/memory-scope"

// MemoryAdmission mints scoped memory credentials at dispatch. Nil means the
// installation has no memory service; optional recall then degrades and
// required recall refuses the dispatch.
type MemoryAdmission struct {
	Issuer       *memory.Issuer
	URL          string
	CASecretName string
}

// LoadMemoryAdmission builds admission from operator configuration; an empty
// key path disables the capability entirely.
func LoadMemoryAdmission(keyPath, issuer, keyID, url, caSecretName string) (*MemoryAdmission, error) {
	if keyPath == "" {
		return nil, nil
	}
	if issuer == "" || keyID == "" || url == "" || caSecretName == "" {
		return nil, errors.New("memory admission requires issuer, key id, service URL and CA secret")
	}
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New("memory service URL must be https")
	}
	pem, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	signer, err := memory.NewIssuer(pem, issuer, keyID)
	if err != nil {
		return nil, err
	}
	return &MemoryAdmission{Issuer: signer, URL: url, CASecretName: caSecretName}, nil
}

// MemoryRepoID derives the stable repository identity from trusted Project
// configuration. A working directory or worktree name is never identity.
func MemoryRepoID(project *tidev1.Project) string {
	sum := sha256.Sum256([]byte(project.Spec.TargetRepo))
	return "repo-" + hex.EncodeToString(sum[:16])
}

// MemoryScope is the authoritative (namespace, ProjectUID, stableRepoID) key.
func MemoryScope(project *tidev1.Project) memory.Scope {
	return memory.Scope{Namespace: project.Namespace, ProjectUID: string(project.UID), RepoID: MemoryRepoID(project)}
}

func memoryRequested(project *tidev1.Project) bool {
	return project != nil && project.Spec.Memory != nil && project.Spec.Memory.Mode == "project"
}

// prepareMemory attaches a scoped recall credential to executor Jobs of
// memory-enabled Projects. It returns a copy; a failed Create never leaves a
// credential on the caller's retry object.
func (a *EndpointAdmission) prepareMemory(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error) {
	if job.Labels["tideproject.k8s/role"] != "executor" {
		return job, nil
	}
	if a == nil || a.Reader == nil {
		return job, nil
	}
	project, err := a.mcpProject(ctx, job)
	if err != nil {
		// Memory shares the Project identity lookup; a Project that cannot
		// be identified gets no optional capability and fails elsewhere.
		return job, nil
	}
	if !memoryRequested(project) {
		return job, nil
	}
	admission := a.MemoryService
	if admission == nil || admission.Issuer == nil {
		if project.Spec.Memory.Recall == "required" {
			return nil, errors.New("required memory recall is not configured on this installation")
		}
		return job, nil
	}
	deadline := int64(240)
	if job.Spec.ActiveDeadlineSeconds != nil && *job.Spec.ActiveDeadlineSeconds > 0 {
		deadline = *job.Spec.ActiveDeadlineSeconds
	}
	if deadline > memory.MaxTokenSeconds {
		deadline = memory.MaxTokenSeconds
	}
	scope := MemoryScope(project)
	token, err := admission.Issuer.Issue(scope, job.Name, memory.RoleRecall, time.Now().UTC(), time.Duration(deadline)*time.Second)
	if err != nil {
		return nil, err
	}
	prepared := job.DeepCopy()
	// mcpEnvelope's origin guard rejects MCP-credentialed Jobs by design;
	// memory composes AFTER MCP admission and needs only the runtime
	// container, with its own credential-origin guard.
	var runtime *corev1.Container
	for i := range prepared.Spec.Template.Spec.Containers {
		if prepared.Spec.Template.Spec.Containers[i].Name == ContainerNameSubagent {
			runtime = &prepared.Spec.Template.Spec.Containers[i]
		}
	}
	if runtime == nil {
		return nil, errors.New("memory requires the standard dispatch runtime container")
	}
	for _, e := range runtime.Env {
		if e.Name == memoryTokenEnv {
			return nil, errors.New("memory credentials must originate at admission")
		}
	}
	budget := project.Spec.Memory.MaxPromptTokens
	recall := project.Spec.Memory.Recall
	if recall == "" {
		recall = memoryRecallOptional
	}
	runtime.Env = append(runtime.Env,
		corev1.EnvVar{Name: memoryTokenEnv, Value: token},
		corev1.EnvVar{Name: memoryURLEnv, Value: admission.URL},
		corev1.EnvVar{Name: memoryCAEnv, Value: memoryCAPath},
		corev1.EnvVar{Name: memoryRecallEnv, Value: recall},
		corev1.EnvVar{Name: memoryBudgetEnv, Value: fmt.Sprintf("%d", budget)})
	runtime.VolumeMounts = append(runtime.VolumeMounts, corev1.VolumeMount{Name: "memory-ca", MountPath: "/etc/tide/memory", ReadOnly: true})
	prepared.Spec.Template.Spec.Volumes = append(prepared.Spec.Template.Spec.Volumes, corev1.Volume{Name: "memory-ca",
		VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: admission.CASecretName,
			Items: []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}}}})
	if prepared.Annotations == nil {
		prepared.Annotations = map[string]string{}
	}
	prepared.Annotations[MemoryScopeAnnotation] = scope.Digest()
	return prepared, nil
}

// BuildMemoryHandoffReceipt derives the deterministic handoff from trusted
// completion data only: no model call, no transcript, bounded content.
func BuildMemoryHandoffReceipt(task *tidev1.Task, project *tidev1.Project) (memory.Receipt, error) {
	if task == nil || project == nil {
		return memory.Receipt{}, errors.New("memory handoff requires a completed Task")
	}
	attempt := fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt)
	revision := task.Status.LockedSHA
	if revision == "" {
		revision = "unrecorded"
	}
	outputs := task.Spec.DeclaredOutputPaths
	if len(outputs) > memory.MaxPaths {
		outputs = outputs[:memory.MaxPaths]
	}
	claim := fmt.Sprintf("Task %s attempt %d completed verified with outputs %s at revision %s.",
		task.Name, task.Status.Attempt, strings.Join(outputs, ", "), revision)
	if len(claim) > memory.MaxClaimBytes {
		claim = claim[:memory.MaxClaimBytes]
	}
	record := memory.Record{SchemaVersion: memory.SchemaVersion, Kind: memory.KindHandoff, Claim: claim,
		Keys:   memory.Keys{Paths: outputs, Signature: "task-handoff"},
		Source: memory.Source{DispatchRef: attempt, Revision: revision}}
	digest := sha256.Sum256([]byte(attempt + "\x1f" + revision + "\x1f" + strings.Join(outputs, "\x1f")))
	return memory.Receipt{DispatchUID: attempt, ArtifactDigest: hex.EncodeToString(digest[:]),
		Records: []memory.Record{record}}, nil
}

// MemoryIngestOptions configure the bounded post-completion ingest Job.
type MemoryIngestOptions struct {
	Image string
	Token string
	URL   string
	CA    string
}

// BuildMemoryIngestJob constructs the bounded Job that delivers one handoff
// receipt. Delivery is idempotent server-side, so retries are safe.
func BuildMemoryIngestJob(task *tidev1.Task, receipt memory.Receipt, opts MemoryIngestOptions) (*batchv1.Job, error) {
	raw, err := json.Marshal(receipt)
	if err != nil || len(raw) > 32<<10 {
		return nil, errors.New("invalid memory handoff receipt")
	}
	name := "tide-memory-" + receipt.DispatchUID
	if len(name) > 63 {
		name = name[:63]
	}
	name = strings.TrimRight(name, "-")
	deadline := int64(120)
	backoff := int32(2)
	ttl := int32(600)
	pod := corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, AutomountServiceAccountToken: new(false),
		SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: new(true), RunAsUser: new(int64(1000)),
			SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		Containers: []corev1.Container{{Name: "ingest", Image: opts.Image, ImagePullPolicy: corev1.PullIfNotPresent,
			Args: []string{"-ingest"},
			Env: []corev1.EnvVar{{Name: "TIDE_MEMORY_RECEIPT", Value: string(raw)},
				{Name: memoryTokenEnv, Value: opts.Token}, {Name: memoryURLEnv, Value: opts.URL},
				{Name: memoryCAEnv, Value: memoryCAPath}},
			SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: new(false), ReadOnlyRootFilesystem: new(true),
				Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
			Resources:    corev1.ResourceRequirements{Limits: corev1.ResourceList{"cpu": resource.MustParse("200m"), "memory": resource.MustParse("64Mi")}},
			VolumeMounts: []corev1.VolumeMount{{Name: "memory-ca", MountPath: "/etc/tide/memory", ReadOnly: true}}}},
		Volumes: []corev1.Volume{{Name: "memory-ca", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
			SecretName: opts.CA, Items: []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}}}}}}
	labels := map[string]string{"tideproject.k8s/role": "memory-ingest", "tideproject.k8s/task-uid": string(task.UID)}
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: task.Namespace, Labels: labels},
		Spec: batchv1.JobSpec{BackoffLimit: &backoff, ActiveDeadlineSeconds: &deadline, TTLSecondsAfterFinished: &ttl,
			// NetworkPolicy selects POD labels; the Job-level copy is for
			// list/inventory ergonomics only.
			Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: pod}}}, nil
}
