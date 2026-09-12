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
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return &Store{Base: t.TempDir()}
}

func otherScope() Scope {
	return Scope{Namespace: "mcp-other", ProjectUID: "99999999-8888-4777-8666-555555555555", RepoID: "repo-2"}
}

func receipt(records ...Record) Receipt {
	return Receipt{DispatchUID: "dispatch-1", ArtifactDigest: strings.Repeat("d", 64), Records: records}
}

func handoff(claim string) Record {
	return Record{SchemaVersion: SchemaVersion, Kind: KindHandoff, Claim: claim,
		Keys:   Keys{Paths: []string{"internal/pkg"}, Signature: "handoff-boundary"},
		Source: Source{DispatchRef: "dispatch-1", Revision: "abc123"}}
}

func TestProposeStampsAndRoundTrips(t *testing.T) {
	store := newStore(t)
	ids, err := store.Propose(testScope(), []Record{proposal()})
	if err != nil || len(ids) != 1 {
		t.Fatalf("propose failed: %v %v", ids, err)
	}
	got, err := store.Get(testScope(), ids)
	if err != nil || len(got) != 1 {
		t.Fatalf("get failed: %v %v", got, err)
	}
	record := got[0]
	if record.Status != StatusProposed || record.ID != ids[0] || record.CreatedAt.IsZero() ||
		!record.ExpiresAt.After(record.CreatedAt) {
		t.Fatalf("service stamping missing: %+v", record)
	}
}

func TestProposalDeduplicatesWithinScope(t *testing.T) {
	store := newStore(t)
	first, err := store.Propose(testScope(), []Record{proposal()})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Propose(testScope(), []Record{proposal()})
	if err != nil {
		t.Fatal(err)
	}
	if first[0] != second[0] {
		t.Fatal("identical proposal produced a second record")
	}
	generation, _ := store.Generation(testScope())
	if generation != 1 {
		t.Fatalf("no-op duplicate bumped the generation: %d", generation)
	}
}

func TestIngestIsIdempotentAndConflictsReject(t *testing.T) {
	store := newStore(t)
	ids, err := store.Ingest(testScope(), receipt(handoff("verified: fixture landed")))
	if err != nil || len(ids) != 1 {
		t.Fatalf("ingest failed: %v %v", ids, err)
	}
	replay, err := store.Ingest(testScope(), receipt(handoff("verified: fixture landed")))
	if err != nil || replay[0] != ids[0] {
		t.Fatalf("identical replay was not a no-op: %v %v", replay, err)
	}
	if _, err = store.Ingest(testScope(), receipt(handoff("different content, same receipt key"))); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting replay accepted: %v", err)
	}
	got, _ := store.Get(testScope(), ids)
	if len(got) != 1 || got[0].Status != StatusAccepted {
		t.Fatalf("ingested record not accepted: %+v", got)
	}
}

func TestScopesAreIsolated(t *testing.T) {
	store := newStore(t)
	ids, err := store.Propose(testScope(), []Record{proposal()})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := store.Get(otherScope(), ids)
	if err != nil || len(foreign) != 0 {
		t.Fatalf("cross-scope get leaked: %v %v", foreign, err)
	}
	matches, err := store.Search(otherScope(), "integration fixture", Keys{}, 4)
	if err != nil || len(matches) != 0 {
		t.Fatalf("cross-scope search leaked: %v %v", matches, err)
	}
}

func TestSearchRanksAcceptedAboveProposedAndFiltersExpired(t *testing.T) {
	now := time.Now().UTC()
	clock := now
	store := &Store{Base: t.TempDir(), Now: func() time.Time { return clock }}
	if _, err := store.Propose(testScope(), []Record{proposal()}); err != nil {
		t.Fatal(err)
	}
	accepted := handoff("integration fixture must be running before the suite")
	if _, err := store.Ingest(testScope(), receipt(accepted)); err != nil {
		t.Fatal(err)
	}
	matches, err := store.Search(testScope(), "integration fixture", Keys{}, 4)
	if err != nil || len(matches) != 2 {
		t.Fatalf("expected both records: %v %v", matches, err)
	}
	if matches[0].Status != StatusAccepted {
		t.Fatalf("accepted did not rank first: %+v", matches[0])
	}
	clock = now.Add(MaxRetention + time.Second)
	matches, err = store.Search(testScope(), "integration fixture", Keys{}, 4)
	if err != nil || len(matches) != 0 {
		t.Fatalf("expired records remained visible: %v %v", matches, err)
	}
}

func TestTornPublishRecoversPreviousGeneration(t *testing.T) {
	store := newStore(t)
	ids, err := store.Propose(testScope(), []Record{proposal()})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(store.Base, testScope().Digest())
	// A crash between record write and manifest write leaves an orphan file;
	// a crash mid-manifest leaves a manifest citing a missing record. Both
	// must fall back to generation one exactly.
	if err := os.WriteFile(filepath.Join(dir, "records", "orphan.json"), []byte(`{"id":"orphan"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	torn := `{"schemaVersion":1,"generation":2,"records":{"missing":"` + strings.Repeat("0", 64) + `"},` +
		`"dedup":{},"ingests":{},"tombstones":{},"updatedAt":"2026-09-12T00:00:00Z"}`
	if err := os.WriteFile(filepath.Join(dir, "manifests", "manifest-2.json"), []byte(torn), 0o600); err != nil {
		t.Fatal(err)
	}
	recovered := &Store{Base: store.Base}
	generation, err := recovered.Generation(testScope())
	if err != nil || generation != 1 {
		t.Fatalf("torn publish did not fall back: generation=%d err=%v", generation, err)
	}
	got, err := recovered.Get(testScope(), ids)
	if err != nil || len(got) != 1 {
		t.Fatalf("previous accepted generation lost: %v %v", got, err)
	}
}

func TestForgetSurvivesRebuildAndBlocksResurrection(t *testing.T) {
	store := newStore(t)
	ids, err := store.Ingest(testScope(), receipt(handoff("to be deleted")))
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Forget(testScope(), ids, 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Get(testScope(), ids); len(got) != 0 {
		t.Fatal("forgotten record still readable")
	}
	rebuilt := &Store{Base: store.Base}
	if got, _ := rebuilt.Get(testScope(), ids); len(got) != 0 {
		t.Fatal("index rebuild resurrected a forgotten record")
	}
	if matches, _ := rebuilt.Search(testScope(), "deleted", Keys{}, 4); len(matches) != 0 {
		t.Fatal("forgotten record still searchable after rebuild")
	}
	other := Receipt{DispatchUID: "dispatch-2", ArtifactDigest: strings.Repeat("e", 64),
		Records: []Record{handoff("to be deleted")}}
	if _, err = rebuilt.Ingest(testScope(), other); !errors.Is(err, ErrResurrected) {
		t.Fatalf("a later ingest resurrected deleted content: %v", err)
	}
}

func TestForgetGenerationPreconditionRefusesStaleOperators(t *testing.T) {
	store := newStore(t)
	ids, err := store.Ingest(testScope(), receipt(handoff("guarded")))
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Forget(testScope(), ids, 7); !errors.Is(err, ErrStale) {
		t.Fatalf("stale generation accepted: %v", err)
	}
	generation, _ := store.Generation(testScope())
	if err = store.Forget(testScope(), ids, generation); err != nil {
		t.Fatalf("matching generation refused: %v", err)
	}
}

func TestTrustedIngestMayNarrowExpiryNeverWiden(t *testing.T) {
	now := time.Now().UTC()
	clock := now
	store := &Store{Base: t.TempDir(), Now: func() time.Time { return clock }}
	short := receipt(handoff("short-lived sentinel"))
	short.TTLSeconds = 15
	ids, err := store.Ingest(testScope(), short)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Get(testScope(), ids); len(got) != 1 || !got[0].ExpiresAt.Equal(now.Add(15*time.Second)) {
		t.Fatalf("narrowed expiry not stamped: %+v", got)
	}
	clock = now.Add(16 * time.Second)
	if got, _ := store.Get(testScope(), ids); len(got) != 0 {
		t.Fatal("narrowed expiry did not hide the record")
	}
	wide := Receipt{DispatchUID: "dispatch-2", ArtifactDigest: strings.Repeat("f", 64),
		Records: []Record{handoff("widening attempt")}, TTLSeconds: int(MaxRetention/time.Second) * 2}
	if _, err = store.Ingest(testScope(), wide); err == nil {
		t.Fatal("a receipt widened retention past the service bound")
	}
}

func TestQuotaRefusesGrowthBeyondTheScopeBound(t *testing.T) {
	store := &Store{Base: t.TempDir(), MaxRecords: 2}
	first := proposal()
	second := proposal()
	second.Claim = "a second distinct claim"
	third := proposal()
	third.Claim = "a third distinct claim"
	if _, err := store.Propose(testScope(), []Record{first, second}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Propose(testScope(), []Record{third}); !errors.Is(err, ErrQuota) {
		t.Fatalf("quota did not refuse growth: %v", err)
	}
}
