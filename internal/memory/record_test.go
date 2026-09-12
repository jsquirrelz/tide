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

package memory

import (
	"strings"
	"testing"
	"time"
)

func testScope() Scope {
	return Scope{Namespace: "mcp-work", ProjectUID: "11111111-2222-4333-8444-555555555555", RepoID: "repo-1"}
}

func proposal() Record {
	return Record{SchemaVersion: SchemaVersion, Kind: "observation",
		Claim: "The integration test requires a running API fixture.",
		Keys:  Keys{Paths: []string{"test/integration"}, Signature: "missing-api-fixture"},
		Source: Source{DispatchRef: "dispatch-1", Revision: "abc123",
			EvidenceRefs: []string{"mem-ev:" + testScope().Digest() + ":" + strings.Repeat("a", 64)}}}
}

func TestValidProposalPasses(t *testing.T) {
	if err := ValidateProposal(proposal(), testScope()); err != nil {
		t.Fatalf("valid proposal rejected: %v", err)
	}
}

func TestProposalCannotSetServiceStampedFields(t *testing.T) {
	cases := map[string]func(*Record){
		"id":         func(r *Record) { r.ID = "chosen-id" },
		"status":     func(r *Record) { r.Status = StatusAccepted },
		"createdAt":  func(r *Record) { r.CreatedAt = time.Now() },
		"expiresAt":  func(r *Record) { r.ExpiresAt = time.Now().Add(time.Hour) },
		"supersedes": func(r *Record) { r.Supersedes = "other" },
	}
	for name, mutate := range cases {
		r := proposal()
		mutate(&r)
		if err := ValidateProposal(r, testScope()); err == nil {
			t.Fatalf("proposal setting %s was accepted", name)
		}
	}
}

func TestProposalCannotUseTrustedHandoffKind(t *testing.T) {
	r := proposal()
	r.Kind = KindHandoff
	if err := ValidateProposal(r, testScope()); err == nil {
		t.Fatal("handoff kind accepted from an untrusted proposal")
	}
	if err := ValidateIngest(r, testScope()); err != nil {
		t.Fatalf("trusted ingest rejected handoff kind: %v", err)
	}
}

func TestForeignScopeEvidenceReferenceRejected(t *testing.T) {
	foreign := Scope{Namespace: "mcp-other", ProjectUID: "99999999-8888-4777-8666-555555555555", RepoID: "repo-2"}
	r := proposal()
	r.Source.EvidenceRefs = []string{"mem-ev:" + foreign.Digest() + ":" + strings.Repeat("b", 64)}
	if err := ValidateProposal(r, testScope()); err == nil {
		t.Fatal("evidence reference outside the caller scope was accepted")
	}
	r.Source.EvidenceRefs = []string{"../../../etc/passwd"}
	if err := ValidateProposal(r, testScope()); err == nil {
		t.Fatal("malformed evidence reference was accepted")
	}
}

func TestContentBoundsEnforced(t *testing.T) {
	over := proposal()
	over.Claim = strings.Repeat("x", MaxClaimBytes+1)
	if err := ValidateProposal(over, testScope()); err == nil {
		t.Fatal("oversized claim accepted")
	}
	empty := proposal()
	empty.Claim = ""
	if err := ValidateProposal(empty, testScope()); err == nil {
		t.Fatal("empty claim accepted")
	}
	paths := proposal()
	paths.Keys.Paths = []string{"../escape"}
	if err := ValidateProposal(paths, testScope()); err == nil {
		t.Fatal("path traversal key accepted")
	}
	absolute := proposal()
	absolute.Keys.Paths = []string{"/etc"}
	if err := ValidateProposal(absolute, testScope()); err == nil {
		t.Fatal("absolute path key accepted")
	}
}

func TestDedupDigestIsScopeAndContentKeyed(t *testing.T) {
	a, b := proposal(), proposal()
	if a.DedupDigest(testScope()) != b.DedupDigest(testScope()) {
		t.Fatal("identical content produced different dedup digests")
	}
	b.Claim += " changed"
	if a.DedupDigest(testScope()) == b.DedupDigest(testScope()) {
		t.Fatal("different content collided")
	}
	other := Scope{Namespace: "mcp-other", ProjectUID: "99999999-8888-4777-8666-555555555555", RepoID: "repo-2"}
	if a.DedupDigest(testScope()) == a.DedupDigest(other) {
		t.Fatal("scopes shared a dedup digest")
	}
}

func TestExpiryIsImmediateAtTheBoundary(t *testing.T) {
	now := time.Now()
	r := Record{ExpiresAt: now}
	if !r.Expired(now) {
		t.Fatal("record visible at its expiry instant")
	}
	r.ExpiresAt = now.Add(time.Second)
	if r.Expired(now) {
		t.Fatal("unexpired record reported expired")
	}
}
