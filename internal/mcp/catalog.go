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

// Package mcp resolves operator-owned MCP policy and issues scoped credentials.
package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const MaxCatalogBytes = 1 << 20
const MaxTokenSeconds = 300

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
var toolPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var imagePattern = regexp.MustCompile(`^[a-zA-Z0-9./:_-]+@sha256:[a-f0-9]{64}$`)
var identityPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,252}$`)

// Permission is operator authorization for one exact Project incarnation/role.
type Permission struct {
	Namespace  string   `json:"namespace"`
	ProjectUID string   `json:"projectUID"`
	Role       string   `json:"role"`
	Tools      []string `json:"tools"`
}

// Binding is one explicitly coupled catalog/failure domain at an exact HTTPS route.
// Signing keys and upstream credentials never belong in this catalog.
type Binding struct {
	Name          string             `json:"name"`
	URL           string             `json:"url"`
	Revision      string             `json:"revision"`
	Protocol      string             `json:"protocol"`
	CASecretName  string             `json:"caSecretName"`
	RuntimeImages []string           `json:"runtimeImages"`
	Tools         []dispatch.MCPTool `json:"tools"`
	Permissions   []Permission       `json:"permissions"`
	Limits        dispatch.MCPLimits `json:"limits"`
}

// Catalog is immutable after parsing. Parsing never echoes private configuration.
type Catalog struct{ bindings map[string]Binding }

func ParseCatalog(raw []byte) (*Catalog, error) {
	if len(raw) == 0 || len(raw) > MaxCatalogBytes {
		return nil, errors.New("invalid MCP catalog size")
	}
	if dispatch.RejectDuplicateJSONKeys(raw) != nil {
		return nil, errors.New("ambiguous MCP catalog JSON")
	}
	var bindings []Binding
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&bindings); err != nil {
		return nil, errors.New("invalid MCP catalog JSON")
	}
	if d.Decode(new(any)) != io.EOF || len(bindings) == 0 || len(bindings) > 16 {
		return nil, errors.New("invalid MCP catalog entries")
	}
	c := &Catalog{bindings: map[string]Binding{}}
	for _, b := range bindings {
		if _, exists := c.bindings[b.Name]; exists {
			return nil, errors.New("duplicate MCP binding")
		}
		if err := validateBinding(b); err != nil {
			return nil, err
		}
		c.bindings[b.Name] = b
	}
	return c, nil
}

func validateBinding(b Binding) error {
	if !namePattern.MatchString(b.Name) || !identityPattern.MatchString(b.Revision) || !namePattern.MatchString(b.CASecretName) ||
		!validProtocol(b.Protocol) {
		return errors.New("invalid MCP binding identity")
	}
	if err := ValidateURL(b.URL); err != nil {
		return err
	}
	if b.Limits.MaxCalls < 1 || b.Limits.MaxCalls > 64 || b.Limits.MaxResultBytes < 1 || b.Limits.MaxResultBytes > 1048576 ||
		b.Limits.TimeoutSeconds < 1 || b.Limits.TimeoutSeconds > 60 {
		return errors.New("invalid MCP limits")
	}
	if len(b.RuntimeImages) == 0 || len(b.RuntimeImages) > 16 {
		return errors.New("MCP requires qualified runtime image digests")
	}
	for _, image := range b.RuntimeImages {
		if !imagePattern.MatchString(image) {
			return errors.New("MCP runtime must be digest pinned")
		}
	}
	tools, err := validateTools(b.Tools)
	if err != nil {
		return err
	}
	return validatePermissions(b.Permissions, tools)
}

// ValidateURL admits exact private Kubernetes Service destinations only in this
// first slice. It does not perform DNS resolution or claim connection-time SSRF
// protection; those are required in the bounded client and network policy.
func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.Contains(raw, "#") || u.RawPath != "" || u.Opaque != "" ||
		u.Path == "" || strings.Contains(u.Path, "//") || u.Host != strings.ToLower(u.Host) {
		return errors.New("invalid MCP gateway URL")
	}
	host := strings.Split(u.Hostname(), ".")
	if len(host) != 5 || !namePattern.MatchString(host[0]) || !namePattern.MatchString(host[1]) ||
		strings.Join(host[2:], ".") != "svc.cluster.local" || (u.Port() != "" && u.Port() != "443" && u.Port() != "8443") {
		return errors.New("MCP gateway must use an approved cluster Service origin")
	}
	for p := range strings.SplitSeq(u.Path, "/") {
		if p == "." || p == ".." || strings.ContainsAny(p, "\\\x00\r\n") {
			return errors.New("invalid MCP gateway path")
		}
	}
	return nil
}

func validateTools(ts []dispatch.MCPTool) (map[string]bool, error) {
	if len(ts) == 0 || len(ts) > 32 {
		return nil, errors.New("invalid MCP tool count")
	}
	names := map[string]bool{}
	for _, t := range ts {
		n := t.Server + "_" + t.Name
		if !t.ReadOnly || !namePattern.MatchString(t.Server) || !toolPattern.MatchString(t.Name) || names[n] {
			return nil, errors.New("invalid or duplicate MCP tool name")
		}
		digest, err := SchemaDigest(t.InputSchema)
		if err != nil || !digestPattern.MatchString(t.SchemaDigest) || digest != t.SchemaDigest {
			return nil, errors.New("invalid or stale MCP schema")
		}
		if len(t.OutputSchema) != 0 || t.OutputSchemaDigest != "" {
			digest, err := SchemaDigest(t.OutputSchema)
			if err != nil || !digestPattern.MatchString(t.OutputSchemaDigest) || digest != t.OutputSchemaDigest {
				return nil, errors.New("invalid or stale MCP output schema")
			}
		}
		names[n] = true
	}
	return names, nil
}

// SchemaDigest pins a bounded object schema. Reference-bearing schemas are
// deliberately unsupported; no remote resolution is ever performed here.
func SchemaDigest(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || len(raw) > 16384 {
		return "", errors.New("invalid MCP schema size")
	}
	if dispatch.RejectDuplicateJSONKeys(raw) != nil {
		return "", errors.New("ambiguous MCP schema JSON")
	}
	var schema map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&schema) != nil || schema == nil || schema["type"] != "object" || !boundedSchema(schema, 0) {
		return "", errors.New("invalid MCP schema shape")
	}
	if err := compileSchema(schema); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(schema)
	if err != nil {
		return "", errors.New("invalid MCP schema encoding")
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func compileSchema(schema map[string]any) error {
	if dialect, present := schema["$schema"]; present && dialect != "https://json-schema.org/draft/2020-12/schema" {
		return errors.New("MCP schemas require JSON Schema 2020-12")
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(noSchemaLoader{})
	const schemaURL = "https://schema.invalid/input"
	if err := c.AddResource(schemaURL, schema); err != nil {
		return errors.New("invalid MCP schema resource")
	}
	if _, err := c.Compile(schemaURL); err != nil {
		return errors.New("invalid MCP JSON Schema")
	}
	return nil
}

type noSchemaLoader struct{}

func (noSchemaLoader) Load(string) (any, error) {
	return nil, errors.New("external MCP schema loading is disabled")
}

func boundedSchema(v any, depth int) bool {
	if depth > 12 {
		return false
	}
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			if (strings.HasPrefix(k, "$") && k != "$schema") || k == "pattern" || k == "patternProperties" || k == "x-mcp-header" {
				return false
			}
			if !boundedSchema(item, depth+1) {
				return false
			}
		}
	case []any:
		for _, item := range x {
			if !boundedSchema(item, depth+1) {
				return false
			}
		}
	}
	return true
}

func validRole(role string) bool {
	return role == "planner" || role == "executor" || role == "verifier"
}

func validatePermissions(ps []Permission, tools map[string]bool) error {
	if len(ps) == 0 || len(ps) > 128 {
		return errors.New("invalid MCP permissions")
	}
	seen := map[string]bool{}
	for _, p := range ps {
		id := p.Namespace + "/" + p.ProjectUID + "/" + p.Role
		if !namePattern.MatchString(p.Namespace) || !identityPattern.MatchString(p.ProjectUID) || !validRole(p.Role) || seen[id] || len(p.Tools) == 0 || len(p.Tools) > 32 {
			return errors.New("invalid MCP permission scope")
		}
		seen[id] = true
		names := map[string]bool{}
		for _, n := range p.Tools {
			if !tools[n] || names[n] {
				return errors.New("invalid MCP permission tools")
			}
			names[n] = true
		}
	}
	return nil
}

// Resolve rejects invalid requests even when the current role has no selected
// tools. A role omitted by a valid Project request receives no credential.
func (c *Catalog) Resolve(req *tidev1.MCPRequest, namespace, projectUID, role, dispatchID, image string) (*dispatch.MCPGrant, error) {
	if req == nil {
		return nil, nil
	}
	if c == nil || !namePattern.MatchString(namespace) || !identityPattern.MatchString(projectUID) || !validRole(role) || !identityPattern.MatchString(dispatchID) {
		return nil, errors.New("invalid MCP dispatch identity")
	}
	b, ok := c.bindings[req.GatewayRef]
	if !ok {
		return nil, errors.New("unknown MCP gateway binding")
	}
	selected, err := resolveTools(req, b, namespace, projectUID, role)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return nil, nil
	}
	if !slices.Contains(b.RuntimeImages, image) {
		return nil, errors.New("MCP runtime image is not qualified")
	}
	g := dispatch.MCPGrant{Gateway: b.Name, URL: b.URL, Revision: b.Revision, Protocol: b.Protocol, CASecretName: b.CASecretName, Namespace: namespace,
		ProjectUID: projectUID, Role: role, DispatchID: dispatchID, Tools: selected, Limits: b.Limits}
	g = g.WithDigest()
	return &g, nil
}

func resolveTools(req *tidev1.MCPRequest, b Binding, ns, uid, role string) ([]dispatch.MCPTool, error) {
	if len(req.Servers) == 0 || len(req.Servers) > 8 {
		return nil, errors.New("invalid MCP server request")
	}
	tools := map[string]dispatch.MCPTool{}
	for _, t := range b.Tools {
		tools[t.Server+"_"+t.Name] = t
	}
	permissions := map[string][]string{}
	for _, p := range b.Permissions {
		if p.Namespace == ns && p.ProjectUID == uid {
			permissions[p.Role] = p.Tools
		}
	}
	var selected []dispatch.MCPTool
	seen := map[string]bool{}
	for _, s := range req.Servers {
		if !namePattern.MatchString(s.Server) || seen[s.Server] || len(s.Roles) == 0 || len(s.Roles) > 3 || len(s.Allow) == 0 || len(s.Allow) > 16 {
			return nil, errors.New("invalid MCP server request")
		}
		seen[s.Server] = true
		roles := map[string]bool{}
		for _, r := range s.Roles {
			if !validRole(r) || roles[r] {
				return nil, errors.New("invalid MCP requested role")
			}
			roles[r] = true
			names := map[string]bool{}
			for _, n := range s.Allow {
				full := s.Server + "_" + n
				t, ok := tools[full]
				if !toolPattern.MatchString(n) || !ok || names[n] || !slices.Contains(permissions[r], full) {
					return nil, errors.New("MCP tool request is not authorized")
				}
				names[n] = true
				if r == role {
					t.InputSchema = bytes.Clone(t.InputSchema)
					t.OutputSchema = bytes.Clone(t.OutputSchema)
					selected = append(selected, t)
				}
			}
		}
	}
	if len(selected) > 32 {
		return nil, errors.New("MCP dispatch tool limit exceeded")
	}
	sort.Slice(selected, func(i, j int) bool {
		return selected[i].Server+"_"+selected[i].Name < selected[j].Server+"_"+selected[j].Name
	})
	return selected, nil
}

func validProtocol(version string) bool {
	return version == "2025-06-18" || version == "2025-11-25" || version == "2026-07-28"
}
