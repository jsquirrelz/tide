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

package dispatch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// MCPTool pins a gateway-visible name and approved schemas. Tool names
// are server + "_" + name; server aliases cannot contain underscores.
type MCPTool struct {
	// ReadOnly is an operator attestation, never inferred from server annotations.
	ReadOnly     bool            `json:"readOnly"`
	Server       string          `json:"server"`
	Name         string          `json:"name"`
	SchemaDigest string          `json:"schemaDigest"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	// OutputSchema and OutputSchemaDigest must both be present or both absent.
	OutputSchemaDigest string          `json:"outputSchemaDigest,omitempty"`
	OutputSchema       json.RawMessage `json:"outputSchema,omitempty"`
}

// MCPLimits bound the client. MaxCalls also bounds independent ledger admissions;
// bytes, deadlines and active requests need separately qualified gateway route
// limits. A request-only policy adapter cannot enforce response bounds.
type MCPLimits struct {
	MaxCalls       int `json:"maxCalls"`
	MaxResultBytes int `json:"maxResultBytes"`
	TimeoutSeconds int `json:"timeoutSeconds"`
}

// MCPGrant contains only the selected authority, never the operator catalog or
// any credentials. Its dispatch ID includes a random nonce to prevent reuse
// when a deterministic Job name is deleted and recreated.
type MCPGrant struct {
	Gateway      string    `json:"gateway"`
	URL          string    `json:"url"`
	Revision     string    `json:"revision"`
	Protocol     string    `json:"protocol"`
	CASecretName string    `json:"caSecretName"`
	Namespace    string    `json:"namespace"`
	ProjectUID   string    `json:"projectUID"`
	Role         string    `json:"role"`
	DispatchID   string    `json:"dispatchID"`
	Tools        []MCPTool `json:"tools"`
	Limits       MCPLimits `json:"limits"`
	Digest       string    `json:"digest"`
}

// WithDigest produces a content identity. Authorization still requires trusted
// resolution and a signature; a digest alone does not confer authority.
func (g MCPGrant) WithDigest() MCPGrant {
	g.Digest = ""
	raw, _ := json.Marshal(g)
	sum := sha256.Sum256(raw)
	g.Digest = hex.EncodeToString(sum[:])
	return g
}
