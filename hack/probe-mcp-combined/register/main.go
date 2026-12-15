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

// Register combined negative-matrix fixtures through the production issuer and
// ledger, signing with the owned run's existing manager key so gateway/policy
// trust is unchanged. All output files contain disposable credentials and must
// live in a private temp directory. This never mints production authority.
package main

import (
	"context"
	"encoding/json"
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

// The battery holds one authorized family per denial class. Every family other
// than "unregistered" is registered through the authenticated production path.
const expiredLifetime = 10 * time.Second

func run() error {
	if len(os.Args) != 5 && len(os.Args) != 6 {
		return fmt.Errorf("requires private directory, registrar kubeconfig, signing key file, " +
			"project UID and optional issue-only mode")
	}
	issueOnly, prefix := false, ""
	if len(os.Args) == 6 {
		switch os.Args[5] {
		case "issue-only":
			issueOnly = true
		case "recovered":
			// Post-recovery registrations must use fresh dispatch
			// identities; restored entries keep their original names.
			prefix = "recovered-"
		default:
			return fmt.Errorf("unsupported fixture mode")
		}
	}
	dir, kubeconfigPath, keyPath, projectUID := os.Args[1], os.Args[2], os.Args[3], os.Args[4]
	pem, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	var ledger *mcp.Ledger
	if !issueOnly {
		cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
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
		ledger = &mcp.Ledger{Client: c, Namespace: "mcp-ledger"}
	}
	signer, err := mcp.NewIssuer(pem, "https://issuer.invalid", "fixture")
	if err != nil {
		return err
	}
	schema := json.RawMessage(`{"type":"object","properties":{"key":{"type":"string","maxLength":64}},` +
		`"required":["key"],"additionalProperties":false}`)
	digest, err := mcp.SchemaDigest(schema)
	if err != nil {
		return err
	}
	tool := func(server string) []dispatch.MCPTool {
		return []dispatch.MCPTool{{ReadOnly: true, Server: server, Name: "read", InputSchema: schema, SchemaDigest: digest}}
	}
	tokens, names := map[string]string{}, map[string]string{}
	expiries := map[string]string{}
	families := []struct {
		name       string
		tools      []dispatch.MCPTool
		registered bool
		lifetime   time.Duration
	}{
		{"exhaust", tool("alpha"), true, 300 * time.Second},
		{"error", tool("alpha"), true, 300 * time.Second},
		{"overlap", tool("beta"), true, 300 * time.Second},
		{"unregistered", tool("alpha"), false, 300 * time.Second},
		{"expired", tool("alpha"), true, expiredLifetime},
		// Foreign scope claims deny at the pinned route authorization before
		// any ledger interaction; issuing without registration keeps the
		// ledger clean and still exercises the exact rule clauses.
		{"foreign-project", tool("alpha"), false, 300 * time.Second},
		{"foreign-namespace", tool("alpha"), false, 300 * time.Second},
	}
	if issueOnly {
		families = families[3:4]
	}
	for _, family := range families {
		grantNamespace, grantProject := "mcp-work", projectUID
		switch family.name {
		case "foreign-project":
			grantProject = "11111111-2222-4333-8444-555555555555"
		case "foreign-namespace":
			grantNamespace = "mcp-foreign"
		}
		g := dispatch.MCPGrant{Gateway: "tools", URL: "https://gateway-a.mcp-ledger.svc.cluster.local:8443/mcp",
			Revision: "v1", Protocol: "2025-11-25", CASecretName: "gateway-ca", Namespace: grantNamespace,
			ProjectUID: grantProject, Role: "executor", DispatchID: prefix + "negative-" + family.name,
			Tools: family.tools, Limits: dispatch.MCPLimits{MaxCalls: 2, MaxResultBytes: 4096, TimeoutSeconds: 5}}
		g = g.WithDigest()
		issued := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Second)
		var token string
		if family.registered {
			token, err = signer.RegisterAndIssue(context.Background(), ledger, &g, issued, family.lifetime)
		} else {
			token, err = signer.Issue(&g, issued, family.lifetime)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", family.name, err)
		}
		tokens[family.name] = token
		names[family.name] = mcp.GrantName("https://issuer.invalid", g.DispatchID)
		expiries[family.name] = issued.Add(family.lifetime).Format(time.RFC3339)
	}
	raw, err := json.Marshal(map[string]any{"tokens": tokens, "names": names, "expiries": expiries})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "negative-grants.json"), raw, 0600)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "negative fixture registration failed:", err)
		os.Exit(1)
	}
}
