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
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"github.com/santhosh-tekuri/jsonschema/v6"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const MaxSnapshotBytes = 262144
const ClockMargin = time.Second
const GrantRetention = 10 * time.Minute
const maxDebitAttempts = 16

var ErrDenied = errors.New("MCP admission denied")

// Ledger uses direct Kubernetes reads and resourceVersion-conditional writes.
// Supply an uncached client with the caller's narrowly scoped service account.
// Only the manager calls Register; no registration RPC is exposed to workers.
type Ledger struct {
	Client    client.Client
	Namespace string
	Now       func() time.Time
}

func (l *Ledger) now() time.Time {
	if l.Now != nil {
		return l.Now().UTC()
	}
	return time.Now().UTC()
}

func GrantName(issuer, dispatchID string) string {
	sum := sha256.Sum256([]byte(issuer + "\x00" + dispatchID))
	return "mcp-" + hex.EncodeToString(sum[:])[:59]
}

func validSnapshot(g *dispatch.MCPGrant) bool {
	if g == nil || g.Digest == "" || g.WithDigest().Digest != g.Digest ||
		!namePattern.MatchString(g.Gateway) || !namePattern.MatchString(g.Namespace) || !namePattern.MatchString(g.CASecretName) ||
		!identityPattern.MatchString(g.ProjectUID) || !identityPattern.MatchString(g.DispatchID) || !identityPattern.MatchString(g.Revision) ||
		!validRole(g.Role) || ValidateURL(g.URL) != nil ||
		!validProtocol(g.Protocol) ||
		g.Limits.MaxCalls < 1 || g.Limits.MaxCalls > 64 || g.Limits.MaxResultBytes < 1 || g.Limits.MaxResultBytes > 1048576 ||
		g.Limits.TimeoutSeconds < 1 || g.Limits.TimeoutSeconds > 60 {
		return false
	}
	_, err := validateTools(g.Tools)
	return err == nil
}

// Register is idempotent only for the same snapshot and original validity.
// It never writes status, extends expiry or refunds spent capacity. An ambiguous
// Create returns failure; a retry may read the same immutable registration.
func (l *Ledger) Register(ctx context.Context, g *dispatch.MCPGrant, issuer string, issued, expires time.Time) error {
	if l == nil || l.Client == nil || !namePattern.MatchString(l.Namespace) || !validSnapshot(g) {
		return ErrDenied
	}
	issued, expires = issued.UTC().Truncate(time.Second), expires.UTC().Truncate(time.Second)
	if !validIssuer(issuer) || !validRegistrationWindow(issued, expires, l.now()) {
		return ErrDenied
	}

	raw, err := json.Marshal(g)
	if err != nil || len(raw) > MaxSnapshotBytes {
		return ErrDenied
	}
	spec := tidev1.MCPGrantSpec{Issuer: issuer, Snapshot: string(raw), Digest: g.Digest, IssuedAt: metav1.NewTime(issued), ExpiresAt: metav1.NewTime(expires), Limit: int32(g.Limits.MaxCalls)}
	key := client.ObjectKey{Namespace: l.Namespace, Name: GrantName(issuer, g.DispatchID)}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var existing tidev1.MCPGrant
	if err := l.Client.Get(ctx, key, &existing); err == nil {
		if !sameRegistration(existing.Spec, spec) || !existing.DeletionTimestamp.IsZero() || (existing.Status != nil && existing.Status.Revoked) {
			return ErrDenied
		}
		if !l.now().Before(expires.Add(-ClockMargin)) {
			return ErrDenied
		}
		return nil
	} else if !apierrors.IsNotFound(err) {
		return ErrDenied
	}
	entry := &tidev1.MCPGrant{ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace}, Spec: spec}
	if err := l.Client.Create(ctx, entry); err != nil {
		// A concurrent identical registration is safe. Never retry an uncertain
		// mutation as a new registration with a fresh validity interval.
		if !apierrors.IsAlreadyExists(err) || l.Client.Get(ctx, key, &existing) != nil || !sameRegistration(existing.Spec, spec) ||
			!existing.DeletionTimestamp.IsZero() || (existing.Status != nil && existing.Status.Revoked) {
			return ErrDenied
		}
	}
	if !l.now().Before(expires.Add(-ClockMargin)) {
		return ErrDenied
	}
	return nil
}

func decodeSnapshot(entry *tidev1.MCPGrant) (*dispatch.MCPGrant, error) {
	raw := []byte(entry.Spec.Snapshot)
	if len(raw) == 0 || len(raw) > MaxSnapshotBytes || dispatch.RejectDuplicateJSONKeys(raw) != nil {
		return nil, ErrDenied
	}
	var g dispatch.MCPGrant
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&g) != nil || d.Decode(new(any)) != io.EOF || !validSnapshot(&g) || g.Digest != entry.Spec.Digest || int(entry.Spec.Limit) != g.Limits.MaxCalls {
		return nil, ErrDenied
	}
	return &g, nil
}

func matchesClaims(entry *tidev1.MCPGrant, g *dispatch.MCPGrant, claims *Claims) bool {
	names := make([]string, 0, len(g.Tools))
	for _, t := range g.Tools {
		names = append(names, t.Server+"_"+t.Name)
	}
	return claims.Issuer == entry.Spec.Issuer && claims.Grant == entry.Spec.Digest && claims.ID == g.DispatchID &&
		claims.Subject == g.Namespace+"/"+g.ProjectUID+"/"+g.DispatchID && claims.Namespace == g.Namespace &&
		claims.Project == g.ProjectUID && claims.Role == g.Role && claims.Dispatch == g.DispatchID &&
		claims.Revision == g.Revision && claims.Gateway == g.Gateway && slices.Equal(claims.Tools, names) &&
		claims.IssuedAt != nil && claims.NotBefore != nil && claims.ExpiresAt != nil &&
		claims.IssuedAt.Equal(entry.Spec.IssuedAt.Time) && claims.NotBefore.Equal(entry.Spec.IssuedAt.Time) &&
		claims.ExpiresAt.Equal(entry.Spec.ExpiresAt.Time)
}

func (l *Ledger) active(entry *tidev1.MCPGrant) bool {
	now := l.now()
	return entry.DeletionTimestamp.IsZero() && !now.Add(-ClockMargin).Before(entry.Spec.IssuedAt.Time) &&
		now.Add(ClockMargin).Before(entry.Spec.ExpiresAt.Time) &&
		(entry.Status == nil || (!entry.Status.Revoked && entry.Status.Spent >= 0 && entry.Status.Spent < entry.Spec.Limit))
}

// Debit validates the registered tool and commits one spent slot before success.
// It never retries a write with an uncertain outcome. Every check costs a slot,
// even a repeated RPC ID; no reusable authorization or refund is returned.
func (l *Ledger) Debit(ctx context.Context, claims *Claims, server string, params []byte) error {
	if l == nil || l.Client == nil || !namePattern.MatchString(l.Namespace) || claims == nil ||
		len(params) > 24576 || dispatch.RejectDuplicateJSONKeys(params) != nil {
		return ErrDenied
	}
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		Meta      json.RawMessage `json:"_meta"`
	}
	d := json.NewDecoder(bytes.NewReader(params))
	d.DisallowUnknownFields()
	if d.Decode(&call) != nil || d.Decode(new(any)) != io.EOF || !toolPattern.MatchString(call.Name) || len(call.Arguments) > 16384 {
		return ErrDenied
	}
	if call.Arguments == nil {
		call.Arguments = json.RawMessage(`{}`)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	key := client.ObjectKey{Namespace: l.Namespace, Name: GrantName(claims.Issuer, claims.Dispatch)}
	for range maxDebitAttempts {
		var entry tidev1.MCPGrant
		if ctx.Err() != nil || l.Client.Get(ctx, key, &entry) != nil || !l.active(&entry) {
			return ErrDenied
		}
		g, err := decodeSnapshot(&entry)
		if err != nil || !matchesClaims(&entry, g, claims) {
			return ErrDenied
		}
		var selected *dispatch.MCPTool
		for i := range g.Tools {
			if g.Tools[i].Server == server && g.Tools[i].Name == call.Name {
				selected = &g.Tools[i]
				break
			}
		}
		if selected == nil || validateArguments(selected.InputSchema, call.Arguments) != nil || !validCallMetadata(call.Meta, g.Protocol) {
			return ErrDenied
		}
		if entry.Status == nil {
			entry.Status = &tidev1.MCPGrantStatus{}
		}
		entry.Status.Spent++
		if err := l.Client.Status().Update(ctx, &entry); err != nil {
			if apierrors.IsConflict(err) {
				continue
			}
			return ErrDenied
		}
		// Once committed, capacity remains consumed even if the deadline or expiry
		// wins before the response. Revocation after this admission cannot undo it.
		if ctx.Err() != nil || !l.now().Add(ClockMargin).Before(entry.Spec.ExpiresAt.Time) {
			return ErrDenied
		}
		return nil
	}
	return ErrDenied
}

func validateArguments(schemaRaw, raw []byte) error {
	var args map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&args) != nil || args == nil || d.Decode(new(any)) != io.EOF {
		return ErrDenied
	}
	var schema map[string]any
	d = json.NewDecoder(bytes.NewReader(schemaRaw))
	d.UseNumber()
	if d.Decode(&schema) != nil {
		return ErrDenied
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(noSchemaLoader{})
	const origin = "https://schema.invalid/input"
	if c.AddResource(origin, schema) != nil {
		return ErrDenied
	}
	compiled, err := c.Compile(origin)
	if err != nil || compiled.Validate(args) != nil {
		return ErrDenied
	}
	return nil
}

// CollectExpired is for a separate collector principal with get/list/delete,
// never create or status writes. A bounded page and UID/resourceVersion deletion
// preconditions avoid deleting a replacement. No ownerReference permits early GC.
func (l *Ledger) CollectExpired(ctx context.Context) (int, error) {
	if l == nil || l.Client == nil || !namePattern.MatchString(l.Namespace) {
		return 0, ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	deleted := 0
	continuation := ""
	for range 32 {
		var entries tidev1.MCPGrantList
		if err := l.Client.List(ctx, &entries, client.InNamespace(l.Namespace), client.Limit(100), client.Continue(continuation)); err != nil {
			return deleted, ErrDenied
		}
		for i := range entries.Items {
			e := &entries.Items[i]
			if !l.now().After(e.Spec.ExpiresAt.Add(GrantRetention)) {
				continue
			}
			uid, rv := e.UID, e.ResourceVersion
			if err := l.Client.Delete(ctx, e, &client.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}}); err != nil && !apierrors.IsNotFound(err) {
				return deleted, ErrDenied
			}
			deleted++
		}
		continuation = entries.Continue
		if continuation == "" {
			return deleted, nil
		}
	}
	return deleted, ErrDenied
}

// Permit only the modern SDK's empty-capability identity metadata. It grants
// no transport/sampling/elicitation authority; arbitrary extensions are denied.
func validCallMetadata(raw []byte, protocol string) bool {
	if len(raw) == 0 {
		return true
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(raw, &meta) != nil || meta == nil {
		return false
	}
	for key, value := range meta {
		switch key {
		case "io.modelcontextprotocol/protocolVersion":
			var version string
			if json.Unmarshal(value, &version) != nil || version != protocol {
				return false
			}
		case "io.modelcontextprotocol/clientCapabilities":
			var caps map[string]any
			if json.Unmarshal(value, &caps) != nil || caps == nil || len(caps) != 0 {
				return false
			}
		case "io.modelcontextprotocol/clientInfo":
			var info map[string]string
			if json.Unmarshal(value, &info) != nil || len(info) != 2 || len(info["name"]) == 0 || len(info["name"]) > 128 || len(info["version"]) == 0 || len(info["version"]) > 128 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func sameRegistration(a, b tidev1.MCPGrantSpec) bool {
	return a.Issuer == b.Issuer && a.Snapshot == b.Snapshot && a.Digest == b.Digest && a.Limit == b.Limit && a.IssuedAt.Time.Equal(b.IssuedAt.Time) && a.ExpiresAt.Time.Equal(b.ExpiresAt.Time)
}

func validRegistrationWindow(issued, expires, now time.Time) bool {
	return expires.After(issued) && expires.Sub(issued) <= MaxTokenSeconds*time.Second && now.Before(expires.Add(-ClockMargin)) && !issued.After(now.Add(ClockMargin))
}
