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
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fixture struct {
	server  *httptest.Server
	issuer  *Issuer
	foreign *Issuer
	store   *Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	newKey := func() (*Issuer, []byte) {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		private := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
		public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
		issuer, err := NewIssuer(private, "https://memory.invalid", "fixture")
		if err != nil {
			t.Fatal(err)
		}
		return issuer, public
	}
	issuer, public := newKey()
	foreign, _ := newKey()
	verifier, err := NewVerifier(public, "https://memory.invalid")
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{Base: t.TempDir()}
	server := httptest.NewServer((&Service{Store: store, Verifier: verifier}).Handler())
	t.Cleanup(server.Close)
	return &fixture{server: server, issuer: issuer, foreign: foreign, store: store}
}

func (f *fixture) token(t *testing.T, scope Scope, role string) string {
	t.Helper()
	token, err := f.issuer.Issue(scope, "dispatch-1", role, time.Now(), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (f *fixture) call(t *testing.T, path, token string, body any) (int, map[string]json.RawMessage) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, f.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var parsed map[string]json.RawMessage
	_ = json.NewDecoder(response.Body).Decode(&parsed)
	return response.StatusCode, parsed
}

func TestRecallRoundTripThroughTheService(t *testing.T) {
	f := newFixture(t)
	recall := f.token(t, testScope(), RoleRecall)
	status, body := f.call(t, "/v1/propose", recall, proposeRequest{Records: []Record{proposal()}})
	if status != http.StatusOK {
		t.Fatalf("propose status %d", status)
	}
	var ids []string
	if err := json.Unmarshal(body["ids"], &ids); err != nil || len(ids) != 1 {
		t.Fatalf("propose ids: %v %s", err, body["ids"])
	}
	status, body = f.call(t, "/v1/search", recall, searchRequest{Query: "integration fixture", Limit: 4})
	if status != http.StatusOK {
		t.Fatalf("search status %d", status)
	}
	var records []Record
	if err := json.Unmarshal(body["records"], &records); err != nil || len(records) != 1 || records[0].ID != ids[0] {
		t.Fatalf("search results: %v %s", err, body["records"])
	}
	if records[0].Status != StatusProposed {
		t.Fatalf("recall must render proposed status: %+v", records[0])
	}
}

func TestMissingForeignAndWrongAudienceCredentialsDeny(t *testing.T) {
	f := newFixture(t)
	if status, _ := f.call(t, "/v1/search", "", searchRequest{Limit: 4}); status != http.StatusUnauthorized {
		t.Fatalf("missing bearer status %d", status)
	}
	forged, err := f.foreign.Issue(testScope(), "dispatch-1", RoleRecall, time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := f.call(t, "/v1/search", forged, searchRequest{Limit: 4}); status != http.StatusUnauthorized {
		t.Fatalf("foreign-key credential status %d", status)
	}
	expired, err := f.issuer.Issue(testScope(), "dispatch-1", RoleRecall, time.Now().Add(-10*time.Minute), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := f.call(t, "/v1/search", expired, searchRequest{Limit: 4}); status != http.StatusUnauthorized {
		t.Fatalf("expired credential status %d", status)
	}
}

func TestRoleSeparationIsEnforced(t *testing.T) {
	f := newFixture(t)
	recall := f.token(t, testScope(), RoleRecall)
	ingest := f.token(t, testScope(), RoleIngest)
	operator := f.token(t, testScope(), RoleOperator)
	if status, _ := f.call(t, "/v1/ingest", recall, receipt(handoff("h"))); status != http.StatusForbidden {
		t.Fatalf("recall could ingest: %d", status)
	}
	if status, _ := f.call(t, "/v1/forget", recall, forgetRequest{IDs: []string{"x"}}); status != http.StatusForbidden {
		t.Fatalf("recall could forget: %d", status)
	}
	if status, _ := f.call(t, "/v1/propose", ingest, proposeRequest{Records: []Record{proposal()}}); status != http.StatusForbidden {
		t.Fatalf("ingest could propose: %d", status)
	}
	if status, _ := f.call(t, "/v1/ingest", ingest, receipt(handoff("h"))); status != http.StatusOK {
		t.Fatalf("trusted ingest denied: %d", status)
	}
	if status, _ := f.call(t, "/v1/search", operator, searchRequest{Query: "h", Limit: 4}); status != http.StatusOK {
		t.Fatalf("operator search denied: %d", status)
	}
}

func TestScopeComesFromClaimsNotTheBody(t *testing.T) {
	f := newFixture(t)
	own := f.token(t, testScope(), RoleRecall)
	status, body := f.call(t, "/v1/propose", own, proposeRequest{Records: []Record{proposal()}})
	if status != http.StatusOK {
		t.Fatalf("propose status %d", status)
	}
	var ids []string
	_ = json.Unmarshal(body["ids"], &ids)
	other := f.token(t, otherScope(), RoleRecall)
	status, body = f.call(t, "/v1/get", other, getRequest{IDs: ids})
	if status != http.StatusOK {
		t.Fatalf("cross-scope get status %d", status)
	}
	var records []Record
	_ = json.Unmarshal(body["records"], &records)
	if len(records) != 0 {
		t.Fatal("another scope's credential read this scope's records")
	}
}

func TestPoisonedProposalAndConflictMapToExplicitDenials(t *testing.T) {
	f := newFixture(t)
	recall := f.token(t, testScope(), RoleRecall)
	poisoned := proposal()
	poisoned.Status = StatusAccepted
	if status, _ := f.call(t, "/v1/propose", recall, proposeRequest{Records: []Record{poisoned}}); status != http.StatusBadRequest {
		t.Fatalf("self-accepted proposal status %d", status)
	}
	foreignEvidence := proposal()
	foreignEvidence.Source.EvidenceRefs = []string{"mem-ev:" + otherScope().Digest() + ":" + testScope().Digest()}
	if status, _ := f.call(t, "/v1/propose", recall, proposeRequest{Records: []Record{foreignEvidence}}); status != http.StatusBadRequest {
		t.Fatalf("foreign-evidence proposal status %d", status)
	}
	ingest := f.token(t, testScope(), RoleIngest)
	if status, _ := f.call(t, "/v1/ingest", ingest, receipt(handoff("first"))); status != http.StatusOK {
		t.Fatal("seed ingest failed")
	}
	if status, _ := f.call(t, "/v1/ingest", ingest, receipt(handoff("second, same key"))); status != http.StatusConflict {
		t.Fatal("conflicting receipt was not surfaced")
	}
	if status, _ := f.call(t, "/v1/search", recall, map[string]any{"query": "x", "unknown": true}); status != http.StatusBadRequest {
		t.Fatal("unknown request field accepted")
	}
}
