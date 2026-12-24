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

// Command issue creates anonymous, disposable qualification credentials using
// the production MCP issuer. Its output contains secrets: use a private temp file.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jsquirrelz/tide/internal/mcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "qualification credential generation failed")
		os.Exit(1)
	}
}

func run() error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	issuer, err := mcp.NewIssuer(pemBytes, "https://issuer.invalid", "qualification")
	if err != nil {
		return err
	}
	jwks, err := issuer.JWKS()
	if err != nil {
		return err
	}
	schema := json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}},
		"required":["key"],"additionalProperties":false}`)
	digest, err := mcp.SchemaDigest(schema)
	if err != nil {
		return err
	}
	projects := map[string]any{}
	for _, project := range []string{"a", "b"} {
		alias := "alpha"
		if project == "b" {
			alias = "beta"
		}
		grant := dispatch.MCPGrant{Gateway: "shared-tools", URL: "https://gateway.mcp-gateway.svc.cluster.local:8443/mcp",
			Revision: "revision-1", Protocol: "2026-07-28", CASecretName: "client", Namespace: "mcp-client-" + project,
			ProjectUID: "project-" + project, Role: "executor", DispatchID: "dispatch-" + project,
			Limits: dispatch.MCPLimits{MaxCalls: 2, MaxResultBytes: 4096, TimeoutSeconds: 2},
			Tools:  []dispatch.MCPTool{{ReadOnly: true, Server: alias, Name: "read", SchemaDigest: digest, InputSchema: schema}}}
		grant = grant.WithDigest()
		token, issueErr := issuer.Issue(&grant, time.Now(), 300*time.Second)
		if issueErr != nil {
			return issueErr
		}
		tokens := map[string]string{"valid": token}
		// Alter the decoded *production-issued* claims with the same ephemeral
		// test key. No workload issuance endpoint or production key is exposed.
		variants := map[string]map[string]any{
			"wrong-project": {"project": "invalid"}, "wrong-namespace": {"namespace": "invalid"},
			"wrong-role": {"role": "verifier"}, "revoked-dispatch": {"dispatch": "revoked"},
			"stale-grant": {"grant": "invalid"}, "stale-revision": {"revision": "revision-0"},
			"expired": {"exp": time.Now().Add(-time.Hour).Unix()}, "future": {"nbf": time.Now().Add(time.Hour).Unix()},
			"wrong-audience": {"aud": "tide-inference"}, "wrong-issuer": {"iss": "https://other.invalid"},
			"no-exp": {"exp": nil}, "no-tools": {"tools": nil}, "wrong-gateway": {"gateway": "other"},
		}
		for name, changes := range variants {
			claims := jwt.MapClaims{}
			if _, _, parseErr := jwt.NewParser().ParseUnverified(token, claims); parseErr != nil {
				return parseErr
			}
			for k, v := range changes {
				if v == nil {
					delete(claims, k)
				} else {
					claims[k] = v
				}
			}
			changed := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
			changed.Header["kid"] = "qualification"
			encoded, signErr := changed.SignedString(key)
			if signErr != nil {
				return signErr
			}
			tokens[name] = encoded
		}
		projects[project] = map[string]any{"grant": grant, "tokens": tokens}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"jwks": json.RawMessage(jwks), "projects": projects})
}
