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
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	mcpauth "github.com/jsquirrelz/tide/internal/mcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func mcpFixture(t *testing.T, kind JobKind) (BuildOptions, *EndpointAdmission, client.Client, *rsa.PrivateKey) {
	t.Helper()
	opts := buildTestOptions()
	opts.Kind = kind
	opts.ReadOnly = kind == JobKindVerifier
	opts.SubagentImage = "example.invalid/runtime@sha256:" + strings.Repeat("a", 64)
	opts.Task.Spec.Caps.WallClockSeconds = 120
	opts.Caps = opts.Task.Spec.Caps
	opts.Project.Spec.MCP = &tidev1.MCPRequest{GatewayRef: "tools", Servers: []tidev1.MCPServerRequest{{Server: "docs", Roles: []string{string(kind)}, Allow: []string{"read"}}}}
	opts.EnvelopeInJSON, _ = json.Marshal(dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn, TaskUID: string(opts.Task.UID), Role: string(kind)})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := mcpauth.NewIssuer(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), "https://issuer.invalid", "mcp-key")
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fixture"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "gateway-ca", Namespace: opts.Project.Namespace}, Data: map[string][]byte{"ca.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}}
	schema := json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`)
	digest, err := mcpauth.SchemaDigest(schema)
	if err != nil {
		t.Fatal(err)
	}
	b := mcpauth.Binding{Name: "tools", URL: "https://gateway.tools.svc.cluster.local:8443/mcp", Revision: "revision-1", Protocol: "2025-11-25", CASecretName: "gateway-ca", RuntimeImages: []string{opts.SubagentImage},
		Tools:       []dispatch.MCPTool{{ReadOnly: true, Server: "docs", Name: "read", InputSchema: schema, SchemaDigest: digest}},
		Permissions: []mcpauth.Permission{{Namespace: opts.Project.Namespace, ProjectUID: string(opts.Project.UID), Role: string(kind), Tools: []string{"docs_read"}}}, Limits: dispatch.MCPLimits{MaxCalls: 4, MaxResultBytes: 65536, TimeoutSeconds: 10}}
	raw, _ := json.Marshal([]mcpauth.Binding{b})
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, ca).WithStatusSubresource(&tidev1.MCPGrant{}).Build()
	return opts, &EndpointAdmission{Reader: c, MCP: &MCPAdmission{CatalogPath: path, Issuer: signer, Ledger: &mcpauth.Ledger{Client: c, Namespace: "ledger"}}}, c, key
}

func jobGrant(t *testing.T, job *batchv1.Job) (*dispatch.MCPGrant, string) {
	t.Helper()
	var in dispatch.EnvelopeIn
	for _, c := range job.Spec.Template.Spec.InitContainers {
		for _, e := range c.Env {
			if e.Name == mcpTokenEnv {
				t.Fatal("credential leaked to init/sidecar")
			}
			if e.Name == envelopeInBase64Env {
				raw, err := base64.StdEncoding.DecodeString(e.Value)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &in); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	token := ""
	for _, c := range job.Spec.Template.Spec.Containers {
		for _, e := range c.Env {
			if e.Name == mcpTokenEnv {
				token = e.Value
			}
		}
	}
	if in.MCP == nil || token == "" {
		t.Fatal("missing scoped grant/credential")
	}
	raw, _ := json.Marshal(in)
	if strings.Contains(string(raw), token) {
		t.Fatal("credential persisted to envelope")
	}
	for _, v := range job.Annotations {
		if strings.Contains(v, token) {
			t.Fatal("credential in annotation")
		}
	}
	return in.MCP, token
}

func TestMCPAdmissionAcrossRoles(t *testing.T) {
	for _, kind := range []JobKind{JobKindPlanner, JobKindExecutor, JobKindVerifier} {
		t.Run(string(kind), func(t *testing.T) {
			opts, a, c, key := mcpFixture(t, kind)
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			original := job.DeepCopy()
			if err := a.Create(context.Background(), c, job); err != nil {
				t.Fatal(err)
			}
			g, signed := jobGrant(t, job)
			token, err := jwt.ParseWithClaims(signed, &mcpauth.Claims{}, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithAudience(mcpauth.Audience), jwt.WithIssuer("https://issuer.invalid"), jwt.WithValidMethods([]string{"RS256"}), jwt.WithExpirationRequired())
			if err != nil {
				t.Fatal(err)
			}
			claims := token.Claims.(*mcpauth.Claims)
			var registration tidev1.MCPGrant
			if err := c.Get(context.Background(), client.ObjectKey{Namespace: "ledger", Name: mcpauth.GrantName(claims.Issuer, g.DispatchID)}, &registration); err != nil {
				t.Fatal("Job credential was not preceded by registration")
			}
			if registration.Spec.Digest != g.Digest || !registration.Spec.IssuedAt.Time.Equal(claims.IssuedAt.Time) || !registration.Spec.ExpiresAt.Time.Equal(claims.ExpiresAt.Time) {
				t.Fatal("registration and credential validity drifted")
			}
			if g.Digest != claims.Grant || g.Role != string(kind) || g.ProjectUID != string(opts.Project.UID) || g.DispatchID != claims.Dispatch || job.Annotations[MCPGrantAnnotation] != g.Digest {
				t.Fatal("grant/identity drift")
			}
			if err := a.Create(context.Background(), c, original); !apierrors.IsAlreadyExists(err) {
				t.Fatalf("retry: %v", err)
			}
			var persisted batchv1.Job
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(job), &persisted); err != nil {
				t.Fatal(err)
			}
			_, oldToken := jobGrant(t, &persisted)
			if oldToken != signed {
				t.Fatal("retry reissued credential")
			}
			if err := c.Delete(context.Background(), &persisted); err != nil {
				t.Fatal(err)
			}
			if err := a.Create(context.Background(), c, original); err != nil {
				t.Fatal(err)
			}
			next, _ := jobGrant(t, original)
			if next.DispatchID == g.DispatchID {
				t.Fatal("recreated Job reused dispatch identity")
			}
			for i, container := range job.Spec.Template.Spec.Containers {
				if container.Name == ContainerNameSubagent {
					before := BuildJobSpec(opts).Spec.Template.Spec.Containers[i]
					aJSON, _ := json.Marshal(container.SecurityContext)
					bJSON, _ := json.Marshal(before.SecurityContext)
					if string(aJSON) != string(bJSON) {
						t.Fatal("security context changed")
					}
					for j, mount := range before.VolumeMounts {
						if container.VolumeMounts[j] != mount {
							t.Fatal("workspace/evidence mount changed")
						}
					}
				}
			}
		})
	}
}

type rejectCreateClient struct{ client.Client }

func (c rejectCreateClient) Create(context.Context, client.Object, ...client.CreateOption) error {
	return errors.New("fixture Create failure")
}

func TestMCPAdmissionFailureAndRevocation(t *testing.T) {
	for _, tc := range []string{"disabled", "registration failed", "catalog revoked", "Project revoked", "Project recreated", "unknown image", "long deadline", "missing CA", "malformed envelope", "spoofed role", "Create failed"} {
		t.Run(tc, func(t *testing.T) {
			opts, a, c, _ := mcpFixture(t, JobKindExecutor)
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			writer := c
			switch tc {
			case "disabled":
				a.MCP = nil
			case "registration failed":
				a.MCP.Ledger.Client = rejectCreateClient{Client: c}
			case "catalog revoked":
				if err := os.WriteFile(a.MCP.CatalogPath, []byte("[]"), 0600); err != nil {
					t.Fatal(err)
				}
			case "Project revoked":
				p := opts.Project.DeepCopy()
				p.Spec.MCP = nil
				if err := c.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "Project recreated":
				if err := c.Delete(ctx, opts.Project); err != nil {
					t.Fatal(err)
				}
				p := opts.Project.DeepCopy()
				p.UID = "new-uid"
				p.ResourceVersion = ""
				if err := c.Create(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "unknown image":
				job.Spec.Template.Spec.Containers[0].Image = "runtime:latest"
			case "long deadline":
				job.Spec.ActiveDeadlineSeconds = new(int64(3600))
			case "missing CA":
				if err := c.Delete(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "gateway-ca", Namespace: job.Namespace}}); err != nil {
					t.Fatal(err)
				}
			case "malformed envelope":
				for i := range job.Spec.Template.Spec.InitContainers {
					for j := range job.Spec.Template.Spec.InitContainers[i].Env {
						if job.Spec.Template.Spec.InitContainers[i].Env[j].Name == envelopeInBase64Env {
							job.Spec.Template.Spec.InitContainers[i].Env[j].Value = "invalid"
						}
					}
				}
			case "spoofed role":
				job.Labels["tideproject.k8s/role"] = "planner"
			case "Create failed":
				writer = rejectCreateClient{c}
			}
			before, _ := json.Marshal(job)
			if err := a.Create(ctx, writer, job); err == nil {
				t.Fatal("invalid dispatch accepted")
			}
			after, _ := json.Marshal(job)
			if string(before) != string(after) {
				t.Fatal("failed admission mutated retry input")
			}
			var jobs batchv1.JobList
			if err := c.List(ctx, &jobs); err != nil || len(jobs.Items) != 0 {
				t.Fatal("failed admission created Job")
			}
		})
	}
}

func TestMCPPreResolvedGrantRejected(t *testing.T) {
	opts := buildTestOptions()
	opts.EnvelopeInJSON = []byte(`{"mcp":null}`)
	if _, err := BuildJobSpecChecked(opts); err == nil {
		t.Fatal("pre-injected grant accepted")
	}
}

func TestMCPReducerRemainsToolFree(t *testing.T) {
	opts, a, c, _ := mcpFixture(t, JobKindPlanner)
	var in dispatch.EnvelopeIn
	if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(in)
	var document map[string]any
	_ = json.Unmarshal(raw, &document)
	document["reduce"] = map[string]any{}
	opts.EnvelopeInJSON, _ = json.Marshal(document)
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Create(context.Background(), c, job); err == nil {
		t.Fatal("reducer received external tools")
	}
}

func TestMCPConfigurationDefaultsAndPartialConfig(t *testing.T) {
	config, err := LoadMCPAdmission("", "", "", "", "")
	if err != nil || config != nil {
		t.Fatal("MCP not disabled by default")
	}
	if _, err := LoadMCPAdmission("private-path", "", "", "", ""); err == nil || strings.Contains(err.Error(), "private-path") {
		t.Fatal("partial configuration accepted or exposed")
	}
}

func TestMCPPlannerRungUsesRuntimePermissions(t *testing.T) {
	for _, rung := range []string{"plan", "phase", "milestone", "project"} {
		for _, permission := range []JobKind{JobKindExecutor, JobKindPlanner} {
			t.Run(rung+"/"+string(permission), func(t *testing.T) {
				opts, a, c, _ := mcpFixture(t, permission)
				opts.Kind = JobKindExecutor
				opts.Task.Spec.Rung = rung
				opts.Task.Labels = map[string]string{"tideproject.k8s/project": opts.Project.Name}
				if err := c.Create(context.Background(), opts.Task); err != nil {
					t.Fatal(err)
				}
				opts.EnvelopeInJSON, _ = json.Marshal(dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn,
					TaskUID: string(opts.Task.UID), Role: "planner", Level: rung, Rung: rung,
					Dispatch: &dispatch.DispatchMeta{ParentName: opts.Task.Name}, AttemptID: string(opts.Task.UID) + "-1"})
				job, err := BuildJobSpecChecked(opts)
				if err != nil {
					t.Fatal(err)
				}
				job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
				if err := a.Create(context.Background(), c, job); err != nil {
					t.Fatal(err)
				}
				if job.Labels["tideproject.k8s/role"] != "executor" {
					t.Fatal("accounting identity changed")
				}
				var grants tidev1.MCPGrantList
				if err := c.List(context.Background(), &grants); err != nil {
					t.Fatal(err)
				}
				if permission == JobKindExecutor {
					if len(grants.Items) != 0 || job.Annotations[MCPGrantAnnotation] != "" {
						t.Fatal("planner inherited executor permission")
					}
				} else {
					grant, _ := jobGrant(t, job)
					if len(grants.Items) != 1 || grant.Role != "planner" {
						t.Fatal("planner runtime permission not used")
					}
				}
			})
		}
	}
}

func TestMCPPlannerRungRejectsUnboundIdentity(t *testing.T) {
	for _, fault := range []string{"missing source", "recreated source", "other project", "changed rung", "reduce source", "missing owner", "owner kind", "owner UID", "parent name", "attempt", "level", "unknown rung", "executor impersonation", "reduce envelope"} {
		t.Run(fault, func(t *testing.T) {
			opts, a, c, _ := mcpFixture(t, JobKindPlanner)
			opts.Kind = JobKindExecutor
			opts.Task.Spec.Rung = "plan"
			opts.Task.Labels = map[string]string{"tideproject.k8s/project": opts.Project.Name}
			in := dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn,
				TaskUID: string(opts.Task.UID), Role: "planner", Level: "plan", Rung: "plan",
				Dispatch: &dispatch.DispatchMeta{ParentName: opts.Task.Name}, AttemptID: string(opts.Task.UID) + "-1"}
			source := opts.Task.DeepCopy()
			switch fault {
			case "recreated source":
				source.UID = "replacement"
			case "other project":
				source.Labels["tideproject.k8s/project"] = "other"
			case "changed rung":
				source.Spec.Rung = "phase"
			case "reduce source":
				source.Spec.Tidepool = &tidev1.TidepoolSpec{Reduce: &tidev1.ReduceSpec{Strategy: "filter"}}
			case "parent name":
				in.Dispatch.ParentName = "other"
			case "attempt":
				in.AttemptID = string(opts.Task.UID) + "-2"
			case "level":
				in.Level = "phase"
			case "unknown rung":
				in.Rung = "unknown"
				in.Level = "unknown"
			case "executor impersonation":
				in.Role = "executor"
			case "reduce envelope":
				in.Reduce = &dispatch.ReduceDispatchContext{}
			}
			if fault != "missing source" {
				if err := c.Create(context.Background(), source); err != nil {
					t.Fatal(err)
				}
			}
			opts.EnvelopeInJSON, _ = json.Marshal(in)
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
			switch fault {
			case "missing owner":
				job.OwnerReferences = nil
			case "owner kind":
				job.OwnerReferences[0].Kind = "Plan"
			case "owner UID":
				job.OwnerReferences[0].UID = "other"
			}
			if err := a.Create(context.Background(), c, job); err == nil {
				t.Fatal("unbound planner admitted")
			}
			var grants tidev1.MCPGrantList
			if err := c.List(context.Background(), &grants); err != nil {
				t.Fatal(err)
			}
			if len(grants.Items) != 0 {
				t.Fatal("rejected dispatch registered a grant")
			}
			var stored batchv1.Job
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(job), &stored); !apierrors.IsNotFound(err) {
				t.Fatalf("rejected Job persisted: %v", err)
			}
		})
	}
}
