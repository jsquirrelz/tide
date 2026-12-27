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

package stage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const nativeObservationReferenceLimit = 8192
const nativeObservationObjectLimit = 16384
const nativeObservationByteLimit = 64 << 20

// nativeRevalidation names the admission timing of every native fence.
const nativeRevalidation = "native-revalidation"
const nativeObservationObjectByteLimit = 16 << 20

// ErrNativeReferencesChanged means the reference catalog changed during an
// otherwise valid read. A caller may start a new, bounded full observation
// before attempting a write; this error never authorizes stale evidence.
var ErrNativeReferencesChanged = ObservationChanged("native retained references changed during observation")

type nativeInputObservationKey struct {
	owner          tidev1.ScopeRef
	artifact       tidev1.StageArtifactRef
	reads          *acceptanceReads
	historicalPath string
	currentPath    string
	taskProof      bool
}

type nativeAcceptanceObservationKey struct {
	namespace                   string
	project, owner              tidev1.ScopeRef
	id                          string
	reads                       *acceptanceReads
	historicalPath, currentPath string
}

type nativeAcceptedReceipt struct {
	Reference tidev1.StageArtifactRef
	Record    json.RawMessage
	Stages    []tidev1.StageArtifactRef
	Tasks     []tidev1.StageArtifactRef
}

type nativeObservedObject struct {
	kind  plumbing.ObjectType
	bytes []byte
}
type nativeObservation struct {
	storage.Storer
	fresh        storage.Storer
	objects      map[plumbing.Hash]nativeObservedObject
	references   map[plumbing.ReferenceName]*plumbing.Reference
	bytes        int64
	active       bool
	inputs       map[nativeInputObservationKey][]byte
	acceptances  map[nativeAcceptanceObservationKey][]byte
	exhausted    bool
	defaultReads *acceptanceReads
	// disk serves verified objects of the original storer; freshDisk lets a
	// fence recheck an unchanged loose object by its stamp.
	disk, freshDisk *nativeDisk
	// pass is set when this observation shares the evidence of a native pass:
	// references and objects are then the pass's own maps.
	pass *nativePassRepository
}
type filesystemNativeObservation struct {
	*nativeObservation
	fs billy.Filesystem
}

func (s *filesystemNativeObservation) Filesystem() billy.Filesystem      { return s.fs }
func (s *nativeObservation) nativeObjectObservation() *nativeObservation { return s }

// ObserveNativeRead starts an independent native observation, including when
// repo is already a buffered view. Use it at authority boundaries so a nested
// caller cannot inherit proofs across its own checks or mutations.
// The callback must be synchronous and read-only.
func ObserveNativeRead[T any](ctx context.Context, repo *gogit.Repository, read func(*gogit.Repository) (T, error)) (T, error) {
	for repo != nil {
		scoped, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation })
		if !ok {
			break
		}
		original := *repo
		original.Storer = scoped.nativeObjectObservation().Storer
		repo = &original
	}
	return MeasureAdmission(ctx, "native-observation", func() (T, error) { return observeNativeRead(ctx, repo, read) })
}

// Within one observation, recursive native reads share a bounded proof buffer.
// Before success, every buffered object and the reference catalog are reread.
// Filesystem verification bypasses the original storer's object cache. No
// proof is retained across observations or reused merely because context is
// shared; only the native disk (nativeDisk) remembers file contents, and only
// while each file's stamp shows it unchanged. Oversized inventories and
// objects use the original unbuffered read path.
func observeNativeRead[T any](ctx context.Context, repo *gogit.Repository, read func(*gogit.Repository) (T, error)) (T, error) {
	var zero T
	if repo == nil {
		return read(repo)
	}
	if scoped, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation }); ok && scoped.nativeObjectObservation().active {
		return read(repo)
	}
	entry, err := nativePassFor(ctx, repo)
	if err != nil {
		return zero, err
	}
	if entry != nil {
		return observePassRead(ctx, repo, entry, read)
	}
	refs, within, err := nativeObservationReferences(ctx, repo.Storer)
	if err != nil {
		return zero, err
	}
	if !within {
		return read(repo)
	}
	_, defaultReads := withAcceptanceReads(ctx)
	s := &nativeObservation{Storer: repo.Storer, fresh: repo.Storer, objects: make(map[plumbing.Hash]nativeObservedObject), references: refs, active: true, defaultReads: defaultReads, inputs: make(map[nativeInputObservationKey][]byte), acceptances: make(map[nativeAcceptanceObservationKey][]byte), disk: nativeDiskOf(repo.Storer)}
	observed := *repo
	observed.Storer = s
	if disk, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem }); ok {
		s.fresh = filesystem.NewStorage(disk.Filesystem(), cache.NewObjectLRU(0))
		s.freshDisk = nativeDiskOf(s.fresh)
		observed.Storer = &filesystemNativeObservation{nativeObservation: s, fs: disk.Filesystem()}
	}
	defer func() {
		s.active = false
		s.objects = nil
		s.references = nil
		s.inputs = nil
		s.acceptances = nil
		s.defaultReads = nil
	}()
	value, err := read(&observed)
	if err != nil {
		return zero, err
	}
	if err := MeasureAdmissionError(ctx, nativeRevalidation, func() error { return s.check(ctx) }); err != nil {
		return zero, err
	}
	return value, nil
}

// Receipt reuse belongs only to this synchronous native observation and this
// exact validation path/inventory. Current API checks remain outside this memo.
func nativeAcceptanceObservationFor(ctx context.Context, repo *gogit.Repository, namespace string, project, owner tidev1.ScopeRef, id string, reads *acceptanceReads) (*nativeObservation, nativeAcceptanceObservationKey) {
	historicalPath, _ := ctx.Value(acceptancePathKey{}).([]string)
	currentPath, _ := ctx.Value(currentAcceptancePathKey{}).([]string)
	key := nativeAcceptanceObservationKey{namespace: namespace, project: project, owner: owner, id: id, reads: reads, historicalPath: fmt.Sprintf("%q", historicalPath), currentPath: fmt.Sprintf("%q", currentPath)}
	if scoped, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation }); ok {
		state := scoped.nativeObjectObservation()
		if state.active && !state.exhausted {
			return state, key
		}
	}
	return nil, key
}

func (s *nativeObservation) acceptedReceipt(ctx context.Context, key nativeAcceptanceObservationKey) (*nativeAcceptedReceipt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil {
		return nil, nil
	}
	raw, found := s.acceptances[key]
	if !found {
		return nil, nil
	}
	var receipt nativeAcceptedReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return nil, err
	}
	// Replay receipt inventory obligations, including descendants. A new
	// conflict cannot be hidden merely because the same inventory is reused.
	for _, ref := range receipt.Stages {
		if err := key.reads.observe(ref); err != nil {
			return nil, err
		}
	}
	for _, ref := range receipt.Tasks {
		if err := key.reads.observeTask(ref); err != nil {
			return nil, err
		}
	}
	return &receipt, nil
}

func (s *nativeObservation) rememberAcceptedReceipt(key nativeAcceptanceObservationKey, ref tidev1.StageArtifactRef, record []byte) {
	if s == nil || !s.active || s.exhausted || len(s.inputs)+len(s.acceptances) >= nativeObservationObjectLimit {
		return
	}
	receipt := nativeAcceptedReceipt{Reference: ref, Record: record}
	for _, observed := range key.reads.owners {
		receipt.Stages = append(receipt.Stages, observed)
	}
	for _, observed := range key.reads.tasks {
		receipt.Tasks = append(receipt.Tasks, observed)
	}
	raw, err := json.Marshal(receipt)
	if err != nil || s.bytes+int64(len(raw)) > nativeObservationByteLimit {
		return
	}
	s.acceptances[key] = raw
	s.bytes += int64(len(raw))
}

// nativeObservationReferences reads the whole reference catalog of store, the
// cost every native fence pays; each read is measured as native-catalog.
func nativeObservationReferences(ctx context.Context, store storage.Storer) (map[plumbing.ReferenceName]*plumbing.Reference, bool, error) {
	var within bool
	refs, err := MeasureAdmission(ctx, "native-catalog", func() (map[plumbing.ReferenceName]*plumbing.Reference, error) {
		refs, ok, err := readNativeReferences(store)
		within = ok
		return refs, err
	})
	return refs, within, err
}

// movesWhileObserved names the references that running workers move, every half
// minute and Task. An observation that held them would hardly ever end
// unchanged. A checkpoint is read directly, and only once its worker is gone.
func movesWhileObserved(name string) bool {
	return strings.HasPrefix(name, dispatch.TaskProgressReferencePrefix)
}

func readNativeReferences(store storage.Storer) (map[plumbing.ReferenceName]*plumbing.Reference, bool, error) {
	NativeCatalogReadsTotal.Inc()
	if disk := nativeDiskOf(store); disk != nil {
		if refs, within, handled := disk.references(nativeObservationReferenceLimit); handled {
			return refs, within, nil
		}
	}
	iter, err := store.IterReferences()
	if err != nil {
		return nil, false, err
	}
	defer iter.Close()
	refs := make(map[plumbing.ReferenceName]*plumbing.Reference)
	for {
		ref, err := iter.Next()
		if err == io.EOF {
			return refs, true, nil
		}
		if err != nil {
			return nil, false, err
		}
		if movesWhileObserved(string(ref.Name())) {
			continue
		}
		if len(refs) >= nativeObservationReferenceLimit {
			return nil, false, nil
		}
		refs[ref.Name()] = ref
	}
}
func (s *nativeObservation) Reference(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	if !s.active {
		return s.Storer.Reference(name)
	}
	defer s.lock()()
	if ref, ok := s.references[name]; ok {
		return ref, nil
	}
	return s.Storer.Reference(name)
}
func (s *nativeObservation) IterReferences() (storer.ReferenceIter, error) {
	if !s.active {
		return s.Storer.IterReferences()
	}
	defer s.lock()()
	refs := make([]*plumbing.Reference, 0, len(s.references))
	for _, ref := range s.references {
		refs = append(refs, ref)
	}
	return storer.NewReferenceSliceIter(refs), nil
}
func (s *nativeObservation) EncodedObject(kind plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if !s.active {
		return s.Storer.EncodedObject(kind, h)
	}
	defer s.lock()()
	if saved, ok := s.objects[h]; ok {
		if kind != plumbing.AnyObject && saved.kind != kind {
			return nil, plumbing.ErrObjectNotFound
		}
		if s.pass != nil {
			s.pass.unchecked[h] = struct{}{}
		}
		return observedMemoryObject(saved), nil
	}
	if s.disk != nil {
		if cached, ok := s.disk.object(h); ok {
			NativeObjectReadsTotal.WithLabelValues("cache").Inc()
			if kind != plumbing.AnyObject && cached.kind != kind {
				return nil, plumbing.ErrObjectNotFound
			}
			if len(s.objects) >= nativeObservationObjectLimit || s.objectBytes()+int64(len(cached.bytes)) > nativeObservationByteLimit {
				s.exhausted = true
			} else {
				s.buffer(h, cached)
			}
			return observedMemoryObject(cached), nil
		}
	}
	NativeObjectReadsTotal.WithLabelValues("disk").Inc()
	if s.disk != nil {
		if read, ok := s.disk.readObject(h); ok {
			if kind != plumbing.AnyObject && read.kind != kind {
				return nil, plumbing.ErrObjectNotFound
			}
			if len(s.objects) >= nativeObservationObjectLimit || s.objectBytes()+int64(len(read.bytes)) > nativeObservationByteLimit {
				s.exhausted = true
			} else {
				s.buffer(h, read)
			}
			return observedMemoryObject(read), nil
		}
	}
	object, err := s.Storer.EncodedObject(kind, h)
	if err != nil {
		return nil, err
	}
	if len(s.objects) >= nativeObservationObjectLimit || object.Size() < 0 || object.Size() > nativeObservationObjectByteLimit || s.objectBytes()+object.Size() > nativeObservationByteLimit {
		s.exhausted = true
		return object, nil
	}
	raw, err := readObservedObject(object)
	if err != nil {
		return nil, err
	}
	if plumbing.ComputeHash(object.Type(), raw) != h {
		return nil, fmt.Errorf("native Git object content differs from its hash")
	}
	saved := nativeObservedObject{kind: object.Type(), bytes: raw}
	s.buffer(h, saved)
	return observedMemoryObject(saved), nil
}

// buffer keeps a verified object as evidence the next fence rechecks.
func (s *nativeObservation) buffer(h plumbing.Hash, saved nativeObservedObject) {
	raw := saved.bytes
	s.objects[h] = saved
	s.bytes += int64(len(raw))
	if s.pass != nil {
		s.pass.bytes += int64(len(raw))
		s.pass.unchecked[h] = struct{}{}
	}
}

func observedMemoryObject(saved nativeObservedObject) plumbing.EncodedObject {
	object := &plumbing.MemoryObject{}
	object.SetType(saved.kind)
	_, _ = object.Write(saved.bytes)
	return object
}
func readObservedObject(object plumbing.EncodedObject) ([]byte, error) {
	reader, err := object.Reader()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(reader, nativeObservationObjectByteLimit+1))
	closeErr := reader.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(raw)) != object.Size() {
		return nil, ObservationChanged("native Git object size changed during observation")
	}
	return raw, nil
}
func (s *nativeObservation) check(ctx context.Context) error {
	for h, saved := range s.objects {
		if err := recheckNativeObject(ctx, s.freshDisk, s.fresh, h, saved); err != nil {
			return err
		}
	}
	if err := recheckNativeCatalog(ctx, s.Storer, s.fresh, s.references); err != nil {
		return err
	}
	return ctx.Err()
}

// recheckNativeObject rereads one buffered object through the uncached
// filesystem storer and requires the same type and bytes. A loose object whose
// file still has the stamp it had when its bytes were verified needs no reread.
func recheckNativeObject(ctx context.Context, disk *nativeDisk, fresh storage.Storer, h plumbing.Hash, saved nativeObservedObject) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if disk != nil && disk.holds(h, saved) {
		NativeObjectReadsTotal.WithLabelValues("fence-stamp").Inc()
		return nil
	}
	NativeObjectReadsTotal.WithLabelValues("fence-disk").Inc()
	if disk != nil {
		if read, ok := disk.readObject(h); ok {
			if read.kind != saved.kind || !bytes.Equal(read.bytes, saved.bytes) {
				return ObservationChanged("native Git object changed during observation")
			}
			return nil
		}
	}
	object, err := fresh.EncodedObject(saved.kind, h)
	if err != nil {
		return err
	}
	raw, err := readObservedObject(object)
	if err != nil {
		return err
	}
	if object.Type() != saved.kind || !bytes.Equal(raw, saved.bytes) {
		return ObservationChanged("native Git object changed during observation")
	}
	return nil
}

// recheckNativeCatalog independently inspects the uncached filesystem catalog.
// A plain filesystem storer, or the native storage around one, needs no
// duplicate traversal of that same catalog;
// forwarding storers still retain their own checks because they may hide
// cached refs.
func recheckNativeCatalog(ctx context.Context, original, fresh storage.Storer, references map[plumbing.ReferenceName]*plumbing.Reference) error {
	sources := []storage.Storer{fresh}
	switch original.(type) {
	case *filesystem.Storage, *nativeStorage:
	default:
		sources = []storage.Storer{original, fresh}
	}
	for _, source := range sources {
		refs, within, err := nativeObservationReferences(ctx, source)
		if err != nil {
			return err
		}
		if !within || !reflect.DeepEqual(refs, references) {
			return ErrNativeReferencesChanged
		}
	}
	return nil
}

func (s *nativeObservation) lock() func() {
	if s.pass == nil {
		return func() {}
	}
	s.pass.mu.Lock()
	return s.pass.mu.Unlock
}

// objectBytes is the object buffer the size bound applies to: the pass's when
// this observation shares one.
func (s *nativeObservation) objectBytes() int64 {
	if s.pass != nil {
		return s.pass.bytes
	}
	return s.bytes
}

// Only immutable history is shared here. Current Task membership, approvals,
// policy and API fences still execute in the caller. Reusing this entry never
// extends the enclosing synchronous observation or its shared memory bounds.
func observeTaskAcceptanceProof(ctx context.Context, repo *gogit.Repository, record *TaskAcceptance, read func() (*TaskInput, error)) (*TaskInput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if repo == nil || record == nil {
		return MeasureAdmission(ctx, "task-proof-unbuffered", read)
	}
	scoped, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation })
	if !ok {
		return MeasureAdmission(ctx, "task-proof-unbuffered", read)
	}
	state := scoped.nativeObjectObservation()
	if !state.active || state.exhausted {
		return MeasureAdmission(ctx, "task-proof-unbuffered", read)
	}
	raw, err := canonicalJSON(record)
	if err != nil || len(raw) > plannerInputMaxBytes {
		return MeasureAdmission(ctx, "task-proof-unbuffered", read)
	}

	// Kubernetes JSON timestamps omit subsecond precision. The key may represent
	// only the canonical value that was actually validated, never a different
	// in-memory receipt that happens to serialize identically.
	var canonical TaskAcceptance
	if err := json.Unmarshal(raw, &canonical); err != nil || !reflect.DeepEqual(record, &canonical) {
		return MeasureAdmission(ctx, "task-proof-noncanonical", read)
	}
	_, reads := withAcceptanceReads(ctx)
	historicalPath, _ := ctx.Value(acceptancePathKey{}).([]string)
	currentPath, _ := ctx.Value(currentAcceptancePathKey{}).([]string)
	key := nativeInputObservationKey{owner: record.Task, artifact: tidev1.StageArtifactRef{SHA256: fmt.Sprintf("%x", sha256.Sum256(raw))}, reads: reads, historicalPath: fmt.Sprintf("%q", historicalPath), currentPath: fmt.Sprintf("%q", currentPath), taskProof: true}
	if cached, found := state.inputs[key]; found {
		return MeasureAdmission(ctx, "task-proof-reuse", func() (*TaskInput, error) {
			var proof nativeAcceptedReceipt
			if err := json.Unmarshal(cached, &proof); err != nil {
				return nil, err
			}
			for _, ref := range proof.Stages {
				if err := reads.observe(ref); err != nil {
					return nil, err
				}
			}
			for _, ref := range proof.Tasks {
				if err := reads.observeTask(ref); err != nil {
					return nil, err
				}
			}
			var input TaskInput
			if err := json.Unmarshal(proof.Record, &input); err != nil {
				return nil, err
			}
			return &input, nil
		})
	}
	input, err := MeasureAdmission(ctx, "task-proof-read", read)
	if err != nil {
		return nil, err
	}
	if state.exhausted || len(state.inputs)+len(state.acceptances) >= nativeObservationObjectLimit {
		return input, nil
	}
	raw, err = canonicalJSON(input)
	if err != nil {
		return nil, err
	}
	proof := nativeAcceptedReceipt{Record: raw}
	for _, ref := range reads.owners {
		proof.Stages = append(proof.Stages, ref)
	}
	for _, ref := range reads.tasks {
		proof.Tasks = append(proof.Tasks, ref)
	}
	raw, err = canonicalJSON(proof)
	if err != nil {
		return nil, err
	}
	if state.bytes+int64(len(raw)) <= nativeObservationByteLimit {
		state.inputs[key] = raw
		state.bytes += int64(len(raw))
	}
	return input, nil
}

// Independent reader calls with no explicit inventory still share the bounded
// inventory owned by this synchronous observation. Explicit validation contexts
// retain their own inventory and path. This context holds no proof across a
// public observation boundary: every new observation owns a new proof buffer.
func nativeAcceptanceContext(ctx context.Context, repo *gogit.Repository) context.Context {
	if _, ok := ctx.Value(acceptanceReadsKey{}).(*acceptanceReads); ok || repo == nil {
		return ctx
	}
	if scoped, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation }); ok {
		state := scoped.nativeObjectObservation()
		if state.active && !state.exhausted {
			return context.WithValue(ctx, acceptanceReadsKey{}, state.defaultReads)
		}
	}
	return ctx
}
