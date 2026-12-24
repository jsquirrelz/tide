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

// Package memory implements the independent scoped project-memory service:
// bounded durable records on a private file backend with an atomic
// generation manifest, a rebuildable lexical index and five scoped
// operations (search/get/propose/ingest/forget). The service stamps
// identity, timestamps and scope; clients cannot set acceptance, move a
// record across scopes or manufacture trusted evidence (see
// docs/mcp-memory-design.md, "Memory contract").
package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Bounds are load-bearing: every record is small, every proposal finite.
const (
	SchemaVersion         = 1
	MaxClaimBytes         = 2048
	MaxRecordsPerProposal = 16
	MaxRecordBytes        = 8192
	MaxPaths              = 8
	MaxPathBytes          = 256
	MaxSignatureBytes     = 128
	MaxEvidenceRefs       = 8
	MaxSearchLimit        = 16
)

// Retention clamps service-stamped expiry; expired records are invisible
// immediately and physically purged by operator maintenance.
const MaxRetention = 90 * 24 * time.Hour

const (
	StatusProposed = "proposed"
	StatusAccepted = "accepted"
)

// KindHandoff is reserved for trusted ingest; proposals cannot use it.
const KindHandoff = "handoff"

var proposalKinds = map[string]bool{"observation": true, "outcome": true, "lesson": true}

var (
	namespacePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	identityPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,252}$`)
	signaturePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)
	// Evidence references embed the owning scope digest so a proposal cannot
	// cite another scope's artifacts; the artifact store re-authorizes reads.
	evidenceRefPattern = regexp.MustCompile(`^mem-ev:[a-f0-9]{64}:[a-f0-9]{64}$`)
)

// Scope is the authoritative namespace key, derived from trusted claims and
// never from model-supplied input.
type Scope struct {
	Namespace  string `json:"namespace"`
	ProjectUID string `json:"projectUID"`
	RepoID     string `json:"repoID"`
}

func (s Scope) Validate() error {
	if !namespacePattern.MatchString(s.Namespace) || !identityPattern.MatchString(s.ProjectUID) ||
		!identityPattern.MatchString(s.RepoID) {
		return errors.New("invalid memory scope")
	}
	return nil
}

// Digest is the scope's opaque identity used in evidence references and
// deduplication keys; it never reveals low-entropy private content.
func (s Scope) Digest() string {
	sum := sha256.Sum256([]byte(s.Namespace + "\x00" + s.ProjectUID + "\x00" + s.RepoID))
	return hex.EncodeToString(sum[:])
}

type Keys struct {
	Paths     []string `json:"paths,omitempty"`
	Signature string   `json:"signature,omitempty"`
}

type Source struct {
	DispatchRef  string   `json:"dispatchRef"`
	Revision     string   `json:"revision"`
	EvidenceRefs []string `json:"evidenceRefs,omitempty"`
}

// Record is the minimal durable record from the design. Confidence is
// evidence quality; there is no model-reported probability field.
type Record struct {
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	Claim         string    `json:"claim"`
	Keys          Keys      `json:"keys"`
	Source        Source    `json:"source"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"createdAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
	Supersedes    string    `json:"supersedes,omitempty"`
}

// Expired reports whether the record is invisible at the given instant.
func (r Record) Expired(now time.Time) bool {
	return !r.ExpiresAt.After(now)
}

// DedupDigest collapses identical content within one scope. Identity is
// content-derived, so a colliding proposal is the same proposal.
func (r Record) DedupDigest(scope Scope) string {
	parts := []string{scope.Digest(), r.Kind, r.Claim, r.Keys.Signature, strings.Join(r.Keys.Paths, "\x00")}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

func validateKeys(k Keys) error {
	if len(k.Paths) > MaxPaths {
		return errors.New("too many memory key paths")
	}
	for _, p := range k.Paths {
		if p == "" || len(p) > MaxPathBytes || strings.HasPrefix(p, "/") ||
			strings.Contains(p, "..") || strings.ContainsAny(p, "\\\x00\r\n") {
			return errors.New("invalid memory key path")
		}
	}
	if k.Signature != "" && !signaturePattern.MatchString(k.Signature) {
		return errors.New("invalid memory key signature")
	}
	return nil
}

func validateContent(r Record, scope Scope) error {
	if r.Claim == "" || len(r.Claim) > MaxClaimBytes {
		return errors.New("invalid memory claim length")
	}
	if err := validateKeys(r.Keys); err != nil {
		return err
	}
	if !identityPattern.MatchString(r.Source.DispatchRef) || !identityPattern.MatchString(r.Source.Revision) {
		return errors.New("invalid memory record source")
	}
	if len(r.Source.EvidenceRefs) > MaxEvidenceRefs {
		return errors.New("too many memory evidence references")
	}
	for _, ref := range r.Source.EvidenceRefs {
		if !evidenceRefPattern.MatchString(ref) {
			return errors.New("invalid memory evidence reference")
		}
		if !strings.HasPrefix(ref, "mem-ev:"+scope.Digest()+":") {
			return errors.New("memory evidence reference outside the caller scope")
		}
	}
	return nil
}

// ValidateProposal admits exactly the client-authored subset. Any attempt to
// set service-stamped identity, acceptance, expiry or supersession is a
// rejection, never a silent correction.
func ValidateProposal(r Record, scope Scope) error {
	if r.ID != "" || r.Status != "" || !r.CreatedAt.IsZero() || !r.ExpiresAt.IsZero() || r.Supersedes != "" {
		return errors.New("proposal sets service-stamped fields")
	}
	if r.SchemaVersion != SchemaVersion {
		return errors.New("unsupported memory schema version")
	}
	if !proposalKinds[r.Kind] {
		return errors.New("invalid proposal kind")
	}
	return validateContent(r, scope)
}

// ValidateIngest admits trusted receipt records (handoff and accepted
// outcomes) authored by the bounded post-completion ingest path.
func ValidateIngest(r Record, scope Scope) error {
	if r.ID != "" || r.Status != "" || !r.CreatedAt.IsZero() || !r.ExpiresAt.IsZero() || r.Supersedes != "" {
		return errors.New("ingest record sets service-stamped fields")
	}
	if r.SchemaVersion != SchemaVersion {
		return errors.New("unsupported memory schema version")
	}
	if r.Kind != KindHandoff && !proposalKinds[r.Kind] {
		return errors.New("invalid ingest kind")
	}
	return validateContent(r, scope)
}
