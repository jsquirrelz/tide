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
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sentinel errors let the service map storage outcomes onto fail-closed
// responses without leaking private detail.
var (
	ErrDenied      = errors.New("memory operation denied")
	ErrConflict    = errors.New("memory ingest conflicts with an existing receipt")
	ErrResurrected = errors.New("deleted memory content cannot be resurrected")
	ErrQuota       = errors.New("memory scope quota exhausted")
	ErrStale       = errors.New("memory generation precondition failed")
)

const (
	// Live (non-tombstoned) records and bytes per scope.
	QuotaRecords    = 4096
	QuotaBytes      = 64 << 20
	manifestsToKeep = 2
)

type manifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	Generation    uint64            `json:"generation"`
	Records       map[string]string `json:"records"`
	Dedup         map[string]string `json:"dedup"`
	Ingests       map[string]string `json:"ingests"`
	Tombstones    map[string]string `json:"tombstones"`
	UpdatedAt     time.Time         `json:"updatedAt"`
}

func emptyManifest() *manifest {
	return &manifest{SchemaVersion: SchemaVersion, Records: map[string]string{}, Dedup: map[string]string{},
		Ingests: map[string]string{}, Tombstones: map[string]string{}}
}

// Store is the single-writer file backend: immutable record files published
// under an atomic generation manifest, with tombstones that survive index
// rebuilds. One process owns Base; more writers are not a scaling strategy.
type Store struct {
	Base      string
	Retention time.Duration
	Now       func() time.Time
	// Zero means the package defaults; smaller fixtures may narrow, never widen.
	MaxRecords int
	MaxBytes   int64

	mu sync.Mutex
}

func (s *Store) quotaRecords() int {
	if s.MaxRecords > 0 && s.MaxRecords < QuotaRecords {
		return s.MaxRecords
	}
	return QuotaRecords
}

func (s *Store) quotaBytes() int64 {
	if s.MaxBytes > 0 && s.MaxBytes < QuotaBytes {
		return s.MaxBytes
	}
	return QuotaBytes
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) retention() time.Duration {
	if s.Retention <= 0 || s.Retention > MaxRetention {
		return MaxRetention
	}
	return s.Retention
}

func (s *Store) scopeDir(scope Scope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", err
	}
	// The scope digest is the only path component: no caller-controlled
	// names reach the filesystem, and hashing keeps segments uniform.
	return filepath.Join(s.Base, scope.Digest()), nil
}

// Receipt is a trusted ingest payload; its idempotency key is the dispatch
// plus the artifact digest, so replays are no-ops and conflicts reject.
type Receipt struct {
	DispatchUID    string   `json:"dispatchUID"`
	ArtifactDigest string   `json:"artifactDigest"`
	Records        []Record `json:"records"`
	// TTLSeconds optionally NARROWS the stamped expiry for every record in
	// this trusted receipt. Zero means the service retention; a value past
	// the retention bound is rejected, never widened.
	TTLSeconds int `json:"ttlSeconds,omitempty"`
}

func recordPath(dir, id string) string {
	return filepath.Join(dir, "records", id+".json")
}

func fsyncDir(path string) error {
	handle, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

func writeDurable(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	handle, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = handle.Write(raw); err == nil {
		err = handle.Sync()
	}
	if closeErr := handle.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	return fsyncDir(filepath.Dir(path))
}

// load selects the highest complete generation: the manifest must parse and
// every referenced record file must exist with its recorded digest. A torn
// publish therefore falls back to the previous accepted generation.
func (s *Store) load(dir string) (*manifest, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "manifests"))
	if errors.Is(err, os.ErrNotExist) {
		return emptyManifest(), nil
	}
	if err != nil {
		return nil, err
	}
	type candidate struct {
		generation uint64
		name       string
	}
	var candidates []candidate
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "manifest-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		generation, parseErr := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, "manifest-"), ".json"), 10, 64)
		if parseErr != nil {
			continue
		}
		candidates = append(candidates, candidate{generation, name})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].generation > candidates[j].generation })
	for _, entry := range candidates {
		raw, readErr := os.ReadFile(filepath.Join(dir, "manifests", entry.name))
		if readErr != nil {
			continue
		}
		var m manifest
		if json.Unmarshal(raw, &m) != nil || m.SchemaVersion != SchemaVersion || m.Generation != entry.generation {
			continue
		}
		complete := true
		for id, digest := range m.Records {
			body, recordErr := os.ReadFile(recordPath(dir, id))
			if recordErr != nil || fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
				complete = false
				break
			}
		}
		if complete {
			return &m, nil
		}
	}
	if len(candidates) > 0 {
		return nil, errors.New("no complete memory generation")
	}
	return emptyManifest(), nil
}

// publish writes new record files first, then the next generation manifest,
// then prunes superseded manifests and any record file no manifest references.
func (s *Store) publish(dir string, m *manifest, added map[string][]byte) error {
	for id, raw := range added {
		if err := writeDurable(recordPath(dir, id), raw); err != nil {
			return err
		}
	}
	m.UpdatedAt = s.now()
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	name := filepath.Join(dir, "manifests", fmt.Sprintf("manifest-%d.json", m.Generation))
	if err = writeDurable(name, raw); err != nil {
		return err
	}
	s.prune(dir, m)
	return nil
}

func (s *Store) prune(dir string, current *manifest) {
	entries, err := os.ReadDir(filepath.Join(dir, "manifests"))
	if err != nil {
		return
	}
	referenced := map[string]bool{}
	for id := range current.Records {
		referenced[id] = true
	}
	for _, entry := range entries {
		name := entry.Name()
		generation, parseErr := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, "manifest-"), ".json"), 10, 64)
		if parseErr != nil {
			continue
		}
		if generation+manifestsToKeep <= current.Generation {
			_ = os.Remove(filepath.Join(dir, "manifests", name))
			continue
		}
		if generation == current.Generation {
			continue
		}
		if raw, readErr := os.ReadFile(filepath.Join(dir, "manifests", name)); readErr == nil {
			var m manifest
			if json.Unmarshal(raw, &m) == nil {
				for id := range m.Records {
					referenced[id] = true
				}
			}
		}
	}
	records, err := os.ReadDir(filepath.Join(dir, "records"))
	if err != nil {
		return
	}
	for _, entry := range records {
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !referenced[id] && strings.HasSuffix(entry.Name(), ".json") {
			_ = os.Remove(filepath.Join(dir, "records", entry.Name()))
		}
	}
}

func (s *Store) stamp(r Record, status string, ttl time.Duration) (Record, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return r, errors.New("memory identity unavailable")
	}
	now := s.now()
	r.ID = hex.EncodeToString(nonce)
	r.Status = status
	r.CreatedAt = now
	r.ExpiresAt = now.Add(ttl)
	return r, nil
}

func (s *Store) admit(dir string, m *manifest, records []Record, status string, scope Scope, ttl time.Duration) ([]string, map[string][]byte, error) {
	live := len(m.Records)
	var liveBytes int64
	for id := range m.Records {
		if info, err := os.Stat(recordPath(dir, id)); err == nil {
			liveBytes += info.Size()
		}
	}
	ids := make([]string, 0, len(records))
	added := map[string][]byte{}
	for _, record := range records {
		dedup := record.DedupDigest(scope)
		if existing, ok := m.Dedup[dedup]; ok {
			if _, gone := m.Tombstones[existing]; gone {
				return nil, nil, ErrResurrected
			}
			ids = append(ids, existing)
			continue
		}
		stamped, err := s.stamp(record, status, ttl)
		if err != nil {
			return nil, nil, err
		}
		raw, err := json.Marshal(stamped)
		if err != nil || len(raw) > MaxRecordBytes {
			return nil, nil, errors.New("memory record too large")
		}
		live++
		liveBytes += int64(len(raw))
		if live > s.quotaRecords() || liveBytes > s.quotaBytes() {
			return nil, nil, ErrQuota
		}
		m.Records[stamped.ID] = fmt.Sprintf("%x", sha256.Sum256(raw))
		m.Dedup[dedup] = stamped.ID
		added[stamped.ID] = raw
		ids = append(ids, stamped.ID)
	}
	return ids, added, nil
}

// Propose records client-authored candidates as proposed facts.
func (s *Store) Propose(scope Scope, records []Record) ([]string, error) {
	if len(records) == 0 || len(records) > MaxRecordsPerProposal {
		return nil, errors.New("invalid memory proposal size")
	}
	for _, record := range records {
		if err := ValidateProposal(record, scope); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.scopeDir(scope)
	if err != nil {
		return nil, err
	}
	m, err := s.load(dir)
	if err != nil {
		return nil, err
	}
	ids, added, err := s.admit(dir, m, records, StatusProposed, scope, s.retention())
	if err != nil {
		return nil, err
	}
	if len(added) == 0 {
		return ids, nil
	}
	m.Generation++
	return ids, s.publish(dir, m, added)
}

// Ingest records trusted receipt content as accepted facts, idempotently.
func (s *Store) Ingest(scope Scope, receipt Receipt) ([]string, error) {
	if !identityPattern.MatchString(receipt.DispatchUID) || !identityPattern.MatchString(receipt.ArtifactDigest) {
		return nil, errors.New("invalid memory receipt identity")
	}
	if len(receipt.Records) == 0 || len(receipt.Records) > MaxRecordsPerProposal {
		return nil, errors.New("invalid memory receipt size")
	}
	for _, record := range receipt.Records {
		if err := ValidateIngest(record, scope); err != nil {
			return nil, err
		}
	}
	payload, err := json.Marshal(receipt.Records)
	if err != nil {
		return nil, err
	}
	// The TTL is part of the receipt's semantics: a replay that changes it
	// must surface as a conflict, never collapse into a no-op.
	receiptDigest := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(payload, "\x1f%d", receipt.TTLSeconds)))
	key := receipt.DispatchUID + "\x1f" + receipt.ArtifactDigest
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.scopeDir(scope)
	if err != nil {
		return nil, err
	}
	m, err := s.load(dir)
	if err != nil {
		return nil, err
	}
	if existing, ok := m.Ingests[key]; ok {
		if existing != receiptDigest {
			return nil, ErrConflict
		}
		ids := make([]string, 0, len(receipt.Records))
		for _, record := range receipt.Records {
			ids = append(ids, m.Dedup[record.DedupDigest(scope)])
		}
		return ids, nil
	}
	ttl := s.retention()
	if receipt.TTLSeconds != 0 {
		narrowed := time.Duration(receipt.TTLSeconds) * time.Second
		if narrowed < time.Second || narrowed > ttl {
			return nil, errors.New("memory receipt ttl outside the retention bound")
		}
		ttl = narrowed
	}
	ids, added, err := s.admit(dir, m, receipt.Records, StatusAccepted, scope, ttl)
	if err != nil {
		return nil, err
	}
	m.Ingests[key] = receiptDigest
	m.Generation++
	return ids, s.publish(dir, m, added)
}

func (s *Store) visible(dir string, m *manifest, id string) (Record, bool) {
	if _, gone := m.Tombstones[id]; gone {
		return Record{}, false
	}
	digest, ok := m.Records[id]
	if !ok {
		return Record{}, false
	}
	raw, err := os.ReadFile(recordPath(dir, id))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		return Record{}, false
	}
	var record Record
	if json.Unmarshal(raw, &record) != nil || record.Expired(s.now()) {
		return Record{}, false
	}
	return record, true
}

// Get returns only records that exist in this scope, are unexpired, are not
// tombstoned and whose content matches the published digest.
func (s *Store) Get(scope Scope, ids []string) ([]Record, error) {
	if len(ids) == 0 || len(ids) > MaxSearchLimit {
		return nil, errors.New("invalid memory get size")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.scopeDir(scope)
	if err != nil {
		return nil, err
	}
	m, err := s.load(dir)
	if err != nil {
		return nil, err
	}
	result := make([]Record, 0, len(ids))
	for _, id := range ids {
		if record, ok := s.visible(dir, m, id); ok {
			result = append(result, record)
		}
	}
	return result, nil
}

func tokenize(text string) map[string]bool {
	tokens := map[string]bool{}
	for _, token := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return ('a' > r || r > 'z') && ('0' > r || r > '9')
	}) {
		if len(token) >= 2 {
			tokens[token] = true
		}
	}
	return tokens
}

// Search filters by scope before ranking: accepted before proposed, then
// term overlap against claim/paths/signature, then recency.
func (s *Store) Search(scope Scope, query string, keys Keys, limit int) ([]Record, error) {
	if limit <= 0 || limit > MaxSearchLimit {
		return nil, errors.New("invalid memory search limit")
	}
	if err := validateKeys(keys); err != nil {
		return nil, err
	}
	if len(query) > MaxClaimBytes {
		return nil, errors.New("invalid memory search query")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.scopeDir(scope)
	if err != nil {
		return nil, err
	}
	m, err := s.load(dir)
	if err != nil {
		return nil, err
	}
	terms := tokenize(query)
	type scored struct {
		record Record
		score  int
	}
	var matches []scored
	for id := range m.Records {
		record, ok := s.visible(dir, m, id)
		if !ok {
			continue
		}
		score := 0
		haystack := tokenize(record.Claim + " " + strings.Join(record.Keys.Paths, " ") + " " + record.Keys.Signature)
		for term := range terms {
			if haystack[term] {
				score++
			}
		}
		if keys.Signature != "" && record.Keys.Signature == keys.Signature {
			score += 4
		}
		for _, want := range keys.Paths {
			for _, have := range record.Keys.Paths {
				if have == want || strings.HasPrefix(have, want+"/") || strings.HasPrefix(want, have+"/") {
					score += 2
				}
			}
		}
		if len(terms) > 0 && score == 0 {
			continue
		}
		matches = append(matches, scored{record, score})
	}
	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if (a.record.Status == StatusAccepted) != (b.record.Status == StatusAccepted) {
			return a.record.Status == StatusAccepted
		}
		if a.score != b.score {
			return a.score > b.score
		}
		if !a.record.CreatedAt.Equal(b.record.CreatedAt) {
			return a.record.CreatedAt.After(b.record.CreatedAt)
		}
		return a.record.ID < b.record.ID
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	result := make([]Record, 0, len(matches))
	for _, match := range matches {
		result = append(result, match.record)
	}
	return result, nil
}

// Forget tombstones records and removes their content. The tombstone and the
// dedup key survive rebuilds so old ingest jobs cannot resurrect content.
// A stale expected generation refuses the operation.
func (s *Store) Forget(scope Scope, ids []string, expectedGeneration uint64) error {
	if len(ids) == 0 || len(ids) > MaxRecordsPerProposal {
		return errors.New("invalid memory forget size")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.scopeDir(scope)
	if err != nil {
		return err
	}
	m, err := s.load(dir)
	if err != nil {
		return err
	}
	if expectedGeneration != 0 && expectedGeneration != m.Generation {
		return ErrStale
	}
	stamp := s.now().Format(time.RFC3339)
	changed := false
	for _, id := range ids {
		if _, ok := m.Records[id]; !ok {
			continue
		}
		if _, gone := m.Tombstones[id]; gone {
			continue
		}
		m.Tombstones[id] = stamp
		delete(m.Records, id)
		_ = os.Remove(recordPath(dir, id))
		changed = true
	}
	if !changed {
		return nil
	}
	m.Generation++
	return s.publish(dir, m, nil)
}

// Generation exposes the scope's current accepted generation for operator
// preconditions and qualification evidence.
func (s *Store) Generation(scope Scope) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.scopeDir(scope)
	if err != nil {
		return 0, err
	}
	m, err := s.load(dir)
	if err != nil {
		return 0, err
	}
	return m.Generation, nil
}
