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
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	mcpauth "github.com/jsquirrelz/tide/internal/mcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const MCPRequestAnnotation = "tideproject.k8s/mcp-request"
const MCPGrantAnnotation = "tideproject.k8s/mcp-grant"
const mcpTokenEnv = "TIDE_MCP_TOKEN"
const mcpCAPath = "/etc/tide/mcp/ca.crt"

// MCPAdmission is opt-in operator configuration. The catalog is read afresh on
// each admission; use atomic file replacement (not a subPath ConfigMap mount).
// Tokens already issued expire within five minutes; no refresh exists.
type MCPAdmission struct {
	CatalogPath string
	Issuer      *mcpauth.Issuer
	Ledger      *mcpauth.Ledger
}

func ReadMCPCatalog(path string) (*mcpauth.Catalog, error) {
	raw, err := readMCPFile(path, mcpauth.MaxCatalogBytes)
	if err != nil {
		return nil, err
	}
	return mcpauth.ParseCatalog(raw)
}

func readMCPFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("MCP configuration file unavailable")
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("invalid MCP configuration file size")
	}
	return raw, nil
}

// LoadMCPAdmission fails startup on partial configuration. The dedicated key is
// read only by the manager, independently of inference signing credentials.
func LoadMCPAdmission(catalogPath, keyPath, issuer, keyID, ledgerNamespace string) (*MCPAdmission, error) {
	if catalogPath == "" && keyPath == "" && issuer == "" && keyID == "" && ledgerNamespace == "" {
		return nil, nil
	}
	if catalogPath == "" || keyPath == "" || issuer == "" || keyID == "" || ledgerNamespace == "" {
		return nil, errors.New("incomplete MCP issuer configuration")
	}
	if len(validation.IsDNS1035Label(ledgerNamespace)) != 0 {
		return nil, errors.New("invalid MCP ledger namespace")
	}
	if _, err := ReadMCPCatalog(catalogPath); err != nil {
		return nil, err
	}
	pem, err := readMCPFile(keyPath, 16384)
	if err != nil {
		return nil, err
	}
	signer, err := mcpauth.NewIssuer(pem, issuer, keyID)
	if err != nil {
		return nil, err
	}
	return &MCPAdmission{CatalogPath: catalogPath, Issuer: signer, Ledger: &mcpauth.Ledger{Namespace: ledgerNamespace}}, nil
}

// BuildJobSpecChecked guards both endpoint and MCP inputs for every role.
func BuildJobSpecChecked(opts BuildOptions) (*batchv1.Job, error) {
	if err := validateStageTaskTransport(opts); err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if len(opts.EnvelopeInJSON) > 0 && (dispatch.RejectDuplicateJSONKeys(opts.EnvelopeInJSON) != nil || json.Unmarshal(opts.EnvelopeInJSON, &raw) != nil) {
		return nil, errors.New("invalid dispatch envelope")
	}
	if _, exists := raw["mcp"]; exists {
		return nil, errors.New("MCP grant must be resolved by Job admission")
	}
	if _, exists := raw["stageOutcomeCheck"]; exists && opts.StageOutcomeCheck == nil {
		return nil, errors.New("native Stage outcome requires explicit transport")
	}
	job, err := buildInferenceJobSpecChecked(opts)
	if err != nil {
		return nil, err
	}
	if stageTaskTransportID(opts) != "" {
		job.Spec.Suspend = new(true)
	}
	if opts.Project != nil && opts.Project.Spec.MCP != nil {
		request, marshalErr := json.Marshal(opts.Project.Spec.MCP)
		if marshalErr != nil {
			return nil, errors.New("invalid MCP request")
		}
		if job.Annotations == nil {
			job.Annotations = map[string]string{}
		}
		job.Annotations[MCPRequestAnnotation] = string(request)
	}
	return job, nil
}

// prepareMCP returns a copy; a failed Create never leaves a credential or grant
// on the caller's retry object. Existing Jobs are never reissued credentials.
func (a *EndpointAdmission) prepareMCP(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error) {
	requested := job.Annotations[MCPRequestAnnotation] != ""
	if !requested && (a == nil || a.MCP == nil) {
		return job, nil
	}
	if a == nil || a.Reader == nil {
		return nil, errors.New("MCP admission requires an uncached reader")
	}
	var existing batchv1.Job
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(job), &existing); err == nil {
		return nil, apierrors.NewAlreadyExists(batchv1.Resource("jobs"), job.Name)
	} else if !apierrors.IsNotFound(err) {
		return nil, err
	}
	project, err := a.mcpProject(ctx, job)
	if err != nil {
		return nil, err
	}
	if project.Spec.MCP == nil {
		if requested {
			return nil, errors.New("MCP Project request was revoked")
		}
		return job, nil
	}
	request, _ := json.Marshal(project.Spec.MCP)
	if string(request) != job.Annotations[MCPRequestAnnotation] {
		return nil, errors.New("MCP Project request changed before admission")
	}
	if a.MCP == nil || a.MCP.Issuer == nil || a.MCP.Ledger == nil {
		return nil, errors.New("MCP gateway admission is not configured")
	}
	return a.bindMCP(ctx, job, project)
}

func (a *EndpointAdmission) mcpProject(ctx context.Context, job *batchv1.Job) (*tidev1.Project, error) {
	var projects tidev1.ProjectList
	if err := a.Reader.List(ctx, &projects, client.InNamespace(job.Namespace)); err != nil {
		return nil, errors.New("MCP Project lookup failed")
	}
	for i := range projects.Items {
		p := &projects.Items[i]
		if string(p.UID) == job.Labels["tideproject.k8s/project-uid"] && p.UID != "" && p.DeletionTimestamp.IsZero() {
			return p, nil
		}
	}
	return nil, errors.New("MCP Project identity unavailable")
}

func (a *EndpointAdmission) bindMCP(ctx context.Context, job *batchv1.Job, p *tidev1.Project) (*batchv1.Job, error) {
	prepared := job.DeepCopy()
	writer, runtime, raw, err := mcpEnvelope(prepared)
	if err != nil {
		return nil, err
	}
	var in dispatch.EnvelopeIn
	encodedInput, _ := json.Marshal(raw)
	if json.Unmarshal(encodedInput, &in) != nil {
		return nil, errors.New("invalid MCP dispatch envelope")
	}
	role, err := a.mcpRuntimeRole(ctx, job, p, in)
	if err != nil {
		return nil, err
	}
	catalog, err := ReadMCPCatalog(a.MCP.CatalogPath)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 16)
	if _, err = rand.Read(nonce); err != nil {
		return nil, errors.New("MCP dispatch identity unavailable")
	}
	grant, err := catalog.Resolve(p.Spec.MCP, job.Namespace, string(p.UID), role, hex.EncodeToString(nonce), runtime.Image)
	if err != nil {
		return nil, err
	}
	if grant == nil {
		return prepared, nil
	}
	if in.Reduce != nil {
		return nil, errors.New("MCP tools are disabled for reducer dispatches")
	}
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds < 1 || *job.Spec.ActiveDeadlineSeconds > mcpauth.MaxTokenSeconds {
		return nil, errors.New("MCP Job deadline must fit the 300-second credential lifetime")
	}
	var ca corev1.Secret
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: grant.CASecretName}, &ca); err != nil {
		return nil, errors.New("MCP gateway trust bundle unavailable")
	}
	pool := x509.NewCertPool()
	if len(ca.Data["ca.crt"]) > 65536 || !pool.AppendCertsFromPEM(ca.Data["ca.crt"]) {
		return nil, errors.New("invalid MCP gateway trust bundle")
	}
	// Capture a single validity interval before durable registration. Scheduling,
	// retries and signing consume this interval rather than extending it.
	issued := time.Now().UTC().Truncate(time.Second)
	token, err := a.MCP.Issuer.RegisterAndIssue(ctx, a.MCP.Ledger, grant, issued, time.Duration(*job.Spec.ActiveDeadlineSeconds)*time.Second)
	if err != nil {
		return nil, err
	}
	raw["mcp"], err = json.Marshal(grant)
	if err != nil {
		return nil, errors.New("invalid MCP resolved grant")
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, errors.New("invalid MCP dispatch encoding")
	}
	for i := range writer.Env {
		if writer.Env[i].Name == envelopeInBase64Env {
			writer.Env[i].Value = base64.StdEncoding.EncodeToString(encoded)
		}
	}
	runtime.Env = append(runtime.Env, corev1.EnvVar{Name: mcpTokenEnv, Value: token}, corev1.EnvVar{Name: "TIDE_MCP_CA_FILE", Value: mcpCAPath})
	runtime.VolumeMounts = append(runtime.VolumeMounts, corev1.VolumeMount{Name: "mcp-ca", MountPath: "/etc/tide/mcp", ReadOnly: true})
	prepared.Spec.Template.Spec.Volumes = append(prepared.Spec.Template.Spec.Volumes, corev1.Volume{Name: "mcp-ca", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: grant.CASecretName, Items: []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}}}})
	if prepared.Annotations == nil {
		prepared.Annotations = map[string]string{}
	}
	prepared.Annotations[MCPGrantAnnotation] = grant.Digest
	return prepared, nil
}

func mcpEnvelope(job *batchv1.Job) (*corev1.Container, *corev1.Container, map[string]json.RawMessage, error) {
	var writer, runtime *corev1.Container
	for i := range job.Spec.Template.Spec.InitContainers {
		if job.Spec.Template.Spec.InitContainers[i].Name == ContainerNameEnvelopeWriter {
			writer = &job.Spec.Template.Spec.InitContainers[i]
		}
	}
	for i := range job.Spec.Template.Spec.Containers {
		if job.Spec.Template.Spec.Containers[i].Name == ContainerNameSubagent {
			runtime = &job.Spec.Template.Spec.Containers[i]
		}
	}
	if writer == nil || runtime == nil {
		return nil, nil, nil, errors.New("MCP requires the standard dispatch containers")
	}
	for _, e := range runtime.Env {
		if e.Name == mcpTokenEnv || e.Name == "TIDE_MCP_CA_FILE" {
			return nil, nil, nil, errors.New("MCP credentials must originate at admission")
		}
	}
	var raw map[string]json.RawMessage
	count := 0
	for _, e := range writer.Env {
		if e.Name != envelopeInBase64Env {
			continue
		}
		count++
		data, err := base64.StdEncoding.DecodeString(e.Value)
		if err != nil || dispatch.RejectDuplicateJSONKeys(data) != nil || json.Unmarshal(data, &raw) != nil || raw == nil {
			return nil, nil, nil, errors.New("invalid MCP dispatch envelope")
		}
	}
	if count != 1 {
		return nil, nil, nil, errors.New("ambiguous MCP dispatch envelope")
	}
	if _, exists := raw["mcp"]; exists {
		return nil, nil, nil, errors.New("MCP grant must originate at admission")
	}
	var in dispatch.EnvelopeIn
	encoded, _ := json.Marshal(raw)
	if json.Unmarshal(encoded, &in) != nil || in.APIVersion != dispatch.APIVersionV1Alpha1 || in.Kind != dispatch.KindTaskEnvelopeIn ||
		in.TaskUID == "" || in.TaskUID != job.Labels["tideproject.k8s/task-uid"] {
		return nil, nil, nil, errors.New("MCP envelope identity mismatch")
	}
	return writer, runtime, raw, nil
}

// Planner-rung Tasks use executor Jobs for lifecycle and receipt accounting.
// Their MCP authority follows the actual runtime role, validated against the
// current owning Task; the executor accounting label must never grant tools to
// a planner. Other dispatches retain the exact role match requirement.
func (a *EndpointAdmission) mcpRuntimeRole(ctx context.Context, job *batchv1.Job, project *tidev1.Project, in dispatch.EnvelopeIn) (string, error) {
	jobRole := job.Labels["tideproject.k8s/role"]
	if jobRole == in.Role && (jobRole != "executor" || in.Rung == "" || in.Rung == "task") {
		return in.Role, nil
	}
	fail := func() (string, error) { return "", errors.New("MCP envelope identity mismatch") }
	if jobRole != "executor" || in.Role != "planner" || in.Level != in.Rung || in.Dispatch == nil || in.Reduce != nil {
		return fail()
	}
	switch in.Rung {
	case "plan", "phase", "milestone", "project":
	default:
		return fail()
	}
	ref := metav1.GetControllerOf(job)
	if ref == nil || ref.APIVersion != tidev1.GroupVersion.String() || ref.Kind != "Task" || string(ref.UID) != in.TaskUID || ref.Name != in.Dispatch.ParentName ||
		job.Labels["tideproject.k8s/attempt"] == "" || in.AttemptID != in.TaskUID+"-"+job.Labels["tideproject.k8s/attempt"] {
		return fail()
	}
	var task tidev1.Task
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: ref.Name}, &task); err != nil {
		return "", errors.New("MCP planner-rung source lookup failed")
	}
	if task.UID != ref.UID || !task.DeletionTimestamp.IsZero() || task.Spec.Rung != in.Rung ||
		task.Labels["tideproject.k8s/project"] != project.Name || (task.Spec.Tidepool != nil && task.Spec.Tidepool.Reduce != nil) {
		return fail()
	}
	return in.Role, nil
}
