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

// Register anonymous fixtures through the production issuer/ledger. All output
// files contain disposable credentials and must live in a private temp directory.
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/mcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Diagnostics are restricted to anonymous fixture API operations and private
// evidence files; production Ledger errors deliberately carry no resource data.
type observedClient struct {
	client.Client
	directory string
}

func (c observedClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object,
	opts ...client.GetOption) error {
	err := c.Client.Get(ctx, key, obj, opts...)
	if err != nil {
		_ = os.WriteFile(filepath.Join(c.directory, "api-get-error.log"), []byte(err.Error()), 0600)
	}
	return err
}

func (c observedClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	err := c.Client.Create(ctx, obj, opts...)
	if err != nil {
		_ = os.WriteFile(filepath.Join(c.directory, "api-create-error.log"), []byte(err.Error()), 0600)
	}
	return err
}

func run() error {
	if len(os.Args) != 3 && len(os.Args) != 4 {
		return fmt.Errorf("requires private directory, explicit registrar kubeconfig and optional recovered generation")
	}
	prefix := ""
	if len(os.Args) == 4 {
		if os.Args[3] != "recovered" {
			return fmt.Errorf("unsupported fixture generation")
		}
		prefix = "recovered-"
	}
	dir := os.Args[1]
	cfg, err := clientcmd.BuildConfigFromFlags("", os.Args[2])
	if err != nil {
		return err
	}
	cfg.Timeout = 5 * time.Second
	scheme := runtime.NewScheme()
	if err = tidev1.AddToScheme(scheme); err != nil {
		return err
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return err
	}
	ledger := &mcp.Ledger{Client: observedClient{Client: c, directory: dir}, Namespace: "mcp-ledger"}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	signer, err := mcp.NewIssuer(privatePEM, "https://issuer.invalid", "fixture")
	if err != nil {
		return err
	}
	jwks, err := signer.JWKS()
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "jwks.json"), jwks, 0600); err != nil {
		return err
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	if err = os.WriteFile(filepath.Join(dir, "public.pem"), publicPEM, 0600); err != nil {
		return err
	}
	schema := json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}},
        "required":["key"],"additionalProperties":false}`)
	digest, err := mcp.SchemaDigest(schema)
	if err != nil {
		return err
	}
	tokens, names := map[string]string{}, map[string]string{}
	for _, name := range []string{"normal", "burst", "revoked", "outage", "missing", "recovery", "resource", "bounds"} {
		g := dispatch.MCPGrant{Gateway: "tools", URL: "https://gateway.mcp-ledger.svc.cluster.local:8443/mcp",
			Revision: "v1", Protocol: "2025-11-25", CASecretName: "ca", Namespace: "fixture",
			ProjectUID: "fixture", Role: "executor", DispatchID: prefix + name,
			Tools: []dispatch.MCPTool{{ReadOnly: true, Server: "docs", Name: "read",
				InputSchema: schema, SchemaDigest: digest}},
			Limits: dispatch.MCPLimits{MaxCalls: 2, MaxResultBytes: 4096, TimeoutSeconds: 5}}
		if name == "resource" || name == "bounds" {
			g.Limits.MaxCalls = 64
		}
		g = g.WithDigest()
		issued := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Second)
		var token string
		if name == "missing" {
			token, err = signer.Issue(&g, issued, 300*time.Second)
		} else {
			token, err = signer.RegisterAndIssue(context.Background(), ledger, &g, issued, 300*time.Second)
		}
		if err != nil {
			return err
		}
		tokens[name] = token
		names[name] = mcp.GrantName("https://issuer.invalid", prefix+name)
	}
	raw, err := json.Marshal(map[string]any{"tokens": tokens, "names": names})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "grants.json"), raw, 0600)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fixture registration failed:", err)
		os.Exit(1)
	}
}
