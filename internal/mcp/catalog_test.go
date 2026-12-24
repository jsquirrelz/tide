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

package mcp

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func testBinding(t *testing.T) Binding {
	t.Helper()
	schema := json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`)
	digest, err := SchemaDigest(schema)
	if err != nil {
		t.Fatal(err)
	}
	return Binding{Name: "tools", URL: "https://gateway.tools.svc.cluster.local:8443/mcp", Revision: "revision-1", Protocol: "2025-11-25", CASecretName: "gateway-ca",
		RuntimeImages: []string{"example.invalid/runtime@sha256:" + strings.Repeat("a", 64)},
		Tools:         []dispatch.MCPTool{{Server: "docs", Name: "read", ReadOnly: true, InputSchema: schema, SchemaDigest: digest}, {Server: "other", Name: "read", ReadOnly: true, InputSchema: schema, SchemaDigest: digest}},
		Permissions:   []Permission{{Namespace: "test", ProjectUID: "project-uid", Role: "executor", Tools: []string{"docs_read"}}},
		Limits:        dispatch.MCPLimits{MaxCalls: 4, MaxResultBytes: 65536, TimeoutSeconds: 10}}
}
func testRequest() *tidev1.MCPRequest {
	return &tidev1.MCPRequest{GatewayRef: "tools", Servers: []tidev1.MCPServerRequest{{Server: "docs", Roles: []string{"executor"}, Allow: []string{"read"}}}}
}
func parseBinding(t *testing.T, b Binding) *Catalog {
	t.Helper()
	raw, _ := json.Marshal([]Binding{b})
	c, err := ParseCatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestResolveScopeAndImmutableSnapshot(t *testing.T) {
	b := testBinding(t)
	c := parseBinding(t, b)
	req := testRequest()
	g, err := c.Resolve(req, "test", "project-uid", "executor", "dispatch-1", b.RuntimeImages[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Tools) != 1 || g.Tools[0].Server != "docs" || g.Digest == "" {
		t.Fatal("grant expanded authority")
	}
	first := g.Digest
	g.Tools[0].InputSchema[0] = 'x'
	again, err := c.Resolve(req, "test", "project-uid", "executor", "dispatch-1", b.RuntimeImages[0])
	if err != nil || again.Digest != first {
		t.Fatal("caller mutated catalog")
	}
	for _, role := range []string{"planner", "verifier"} {
		grant, err := c.Resolve(req, "test", "project-uid", role, "dispatch-1", "")
		if err != nil || grant != nil {
			t.Fatal("unrequested role received authority")
		}
	}
	for _, tc := range []struct {
		name, ns, uid, role, image string
		change                     func(*tidev1.MCPRequest)
	}{
		{name: "namespace", ns: "other"}, {name: "recreated Project", uid: "new-project-uid"}, {name: "role", role: "admin"}, {name: "image", image: "example.invalid/runtime:latest"},
		{name: "gateway", change: func(r *tidev1.MCPRequest) { r.GatewayRef = "unknown" }},
		{name: "server", change: func(r *tidev1.MCPRequest) { r.Servers[0].Server = "other" }},
		{name: "tool", change: func(r *tidev1.MCPRequest) { r.Servers[0].Allow = []string{"write"} }},
		{name: "duplicate role", change: func(r *tidev1.MCPRequest) { r.Servers[0].Roles = []string{"executor", "executor"} }},
		{name: "duplicate server", change: func(r *tidev1.MCPRequest) { r.Servers = append(r.Servers, r.Servers[0]) }},
		{name: "ungranted role", change: func(r *tidev1.MCPRequest) { r.Servers[0].Roles = []string{"planner"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRequest()
			ns, uid, role, image := "test", "project-uid", "executor", b.RuntimeImages[0]
			if tc.ns != "" {
				ns = tc.ns
			}
			if tc.uid != "" {
				uid = tc.uid
			}
			if tc.role != "" {
				role = tc.role
			}
			if tc.image != "" {
				image = tc.image
			}
			if tc.change != nil {
				tc.change(r)
			}
			if _, err := c.Resolve(r, ns, uid, role, "dispatch-1", image); err == nil {
				t.Fatal("unauthorized request accepted")
			}
		})
	}
}

func TestCatalogRejectsInvalidPolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Binding)
	}{
		{"public destination", func(b *Binding) { b.URL = "https://example.com/mcp" }},
		{"metadata", func(b *Binding) { b.URL = "https://169.254.169.254/mcp" }},
		{"redirect ambiguity", func(b *Binding) { b.URL += "?next=elsewhere" }},
		{"escaped path", func(b *Binding) { b.URL = "https://gateway.tools.svc.cluster.local/%2e%2e/mcp" }},
		{"mutating tool", func(b *Binding) { b.Tools[0].ReadOnly = false }},
		{"schema drift", func(b *Binding) { b.Tools[0].InputSchema = json.RawMessage(`{"type":"object"}`) }},
		{"duplicate tool", func(b *Binding) { b.Tools = append(b.Tools, b.Tools[0]) }},
		{"collision alias", func(b *Binding) { b.Tools[0].Server = "docs_read" }},
		{"unknown grant", func(b *Binding) { b.Permissions[0].Tools = []string{"unknown"} }},
		{"duplicate permission", func(b *Binding) { b.Permissions = append(b.Permissions, b.Permissions[0]) }},
		{"wildcard Project", func(b *Binding) { b.Permissions[0].ProjectUID = "*" }},
		{"unbounded result", func(b *Binding) { b.Limits.MaxResultBytes = 1 << 30 }},
		{"unqualified image", func(b *Binding) { b.RuntimeImages = []string{"runtime:latest"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := testBinding(t)
			tc.change(&b)
			raw, _ := json.Marshal([]Binding{b})
			if _, err := ParseCatalog(raw); err == nil {
				t.Fatal("invalid policy accepted")
			}
		})
	}
	for _, raw := range []string{"null", "[]", `[{"unknown":"private-value"}]`, strings.Repeat(" ", MaxCatalogBytes+1)} {
		if _, err := ParseCatalog([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatal("invalid catalog accepted or leaked")
		}
	}
	b := testBinding(t)
	raw, _ := json.Marshal([]Binding{b, b})
	if _, err := ParseCatalog(raw); err == nil {
		t.Fatal("duplicate binding accepted")
	}
}

func TestSchemaBoundsAndDigest(t *testing.T) {
	for _, s := range []string{`true`, `{"type":"array"}`, `{"type":"object","properties":42}`, `{"type":"object","type":"object"}`, `{"type":"object","$schema":"file:///private/schema"}`, `{"type":"object","$ref":"https://private.invalid/schema"}`, `{"type":"object","properties":{"x":{"$ref":"#/definitions/x"}}}`} {
		if _, err := SchemaDigest([]byte(s)); err == nil {
			t.Fatal("unsupported schema accepted")
		}
	}
	a, _ := SchemaDigest([]byte(`{"type":"object","properties":{}}`))
	b, _ := SchemaDigest([]byte(`{ "properties": {}, "type":"object" }`))
	if a == "" || a != b {
		t.Fatal("schema fingerprint depends on whitespace/key order")
	}
}

func TestSchemaRejectsClientUnsupportedKeywords(t *testing.T) {
	for _, keyword := range []string{"pattern", "patternProperties", "x-mcp-header"} {
		t.Run(keyword, func(t *testing.T) {
			schema := map[string]any{"type": "object", "properties": map[string]any{"key": map[string]any{"type": "string", keyword: "x"}}}
			if keyword == "patternProperties" {
				schema = map[string]any{"type": "object", keyword: map[string]any{"x": map[string]any{"type": "string"}}}
			}
			raw, _ := json.Marshal(schema)
			if _, err := SchemaDigest(raw); err == nil {
				t.Fatal("manager admitted a schema the bounded client cannot use")
			}
		})
	}
}

func TestOutputSchemaPinningAndGolden(t *testing.T) {
	b := testBinding(t)
	b.Revision = "revision:1"
	b.Tools[0].OutputSchema = json.RawMessage(`{"type":"object","properties":{"fact":{"type":"string"}},"required":["fact"],"additionalProperties":false}`)
	b.Tools[0].OutputSchemaDigest, _ = SchemaDigest(b.Tools[0].OutputSchema)
	catalog := parseBinding(t, b)
	g, err := catalog.Resolve(testRequest(), "test", "project-uid", "executor", "dispatch-1", b.RuntimeImages[0])
	if err != nil {
		t.Fatal(err)
	}
	const path = "../../pkg/dispatch/testdata/mcp_output_grant_golden.json"
	encoded, _ := json.MarshalIndent(g, "", "  ")
	encoded = append(encoded, '\n')
	if os.Getenv("UPDATE_MCP_GOLDEN") == "1" {
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil || string(want) != string(encoded) {
		t.Fatal("Go-issued output grant golden changed; regenerate with UPDATE_MCP_GOLDEN=1")
	}
	first := g.Digest
	g.Tools[0].OutputSchema[0] = 'x'
	again, err := catalog.Resolve(testRequest(), "test", "project-uid", "executor", "dispatch-1", b.RuntimeImages[0])
	if err != nil || again.Digest != first || g.WithDigest().Digest == first {
		t.Fatal("output schema is not isolated and digest-bound")
	}
	for _, change := range []func(*dispatch.MCPTool){
		func(t *dispatch.MCPTool) { t.OutputSchema = nil },
		func(t *dispatch.MCPTool) { t.OutputSchemaDigest = "" },
		func(t *dispatch.MCPTool) { t.OutputSchema = json.RawMessage(`null`) },
		func(t *dispatch.MCPTool) { t.OutputSchema = json.RawMessage(`{"type":"object"}`) },
		func(t *dispatch.MCPTool) { t.OutputSchemaDigest = strings.Repeat("c", 64) },
	} {
		tool := b.Tools[0]
		change(&tool)
		if _, err := validateTools([]dispatch.MCPTool{tool}); err == nil {
			t.Fatal("incomplete or stale output schema accepted")
		}
	}
}

func TestCatalogProtocolVersions(t *testing.T) {
	for _, version := range []string{"2025-06-18", "2025-11-25", "2026-07-28", "2024-11-05", "unknown"} {
		b := testBinding(t)
		b.Protocol = version
		raw, _ := json.Marshal([]Binding{b})
		_, err := ParseCatalog(raw)
		allowed := version == "2025-06-18" || version == "2025-11-25" || version == "2026-07-28"
		if (err == nil) != allowed {
			t.Fatalf("incorrect protocol decision for %s", version)
		}
	}
}
