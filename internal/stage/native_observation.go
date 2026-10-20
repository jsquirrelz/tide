package stage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

const nativeObservationReferenceLimit = 8192
const nativeObservationObjectLimit = 16384
const nativeObservationByteLimit = 64 << 20
const nativeObservationObjectByteLimit = 16 << 20

// ErrNativeReferencesChanged means the reference catalog changed during an
// otherwise valid read. A caller may start a new, bounded full observation
// before attempting a write; this error never authorizes stale evidence.
var ErrNativeReferencesChanged = errors.New("native retained references changed during observation")

type nativeInputObservationKey struct {
	owner          tidev1.ScopeRef
	artifact       tidev1.StageArtifactRef
	reads          *acceptanceReads
	historicalPath string
	currentPath    string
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
	fresh       storage.Storer
	objects     map[plumbing.Hash]nativeObservedObject
	references  map[plumbing.ReferenceName]*plumbing.Reference
	bytes       int64
	active      bool
	inputs      map[nativeInputObservationKey][]byte
	acceptances map[nativeAcceptanceObservationKey][]byte
	exhausted   bool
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
// Filesystem verification bypasses the original storer's object cache. Nothing
// is retained across observations or reused merely because context is shared.
// Oversized inventories and objects use the original unbuffered read path.
func observeNativeRead[T any](ctx context.Context, repo *gogit.Repository, read func(*gogit.Repository) (T, error)) (T, error) {
	var zero T
	if repo == nil {
		return read(repo)
	}
	if scoped, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation }); ok && scoped.nativeObjectObservation().active {
		return read(repo)
	}
	refs, within, err := nativeObservationReferences(repo.Storer)
	if err != nil {
		return zero, err
	}
	if !within {
		return read(repo)
	}
	s := &nativeObservation{Storer: repo.Storer, fresh: repo.Storer, objects: make(map[plumbing.Hash]nativeObservedObject), references: refs, active: true, inputs: make(map[nativeInputObservationKey][]byte), acceptances: make(map[nativeAcceptanceObservationKey][]byte)}
	observed := *repo
	observed.Storer = s
	if disk, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem }); ok {
		s.fresh = filesystem.NewStorage(disk.Filesystem(), cache.NewObjectLRU(0))
		observed.Storer = &filesystemNativeObservation{nativeObservation: s, fs: disk.Filesystem()}
	}
	defer func() { s.active = false; s.objects = nil; s.references = nil; s.inputs = nil; s.acceptances = nil }()
	value, err := read(&observed)
	if err != nil {
		return zero, err
	}
	if err := MeasureAdmissionError(ctx, "native-revalidation", func() error { return s.check(ctx) }); err != nil {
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
func nativeObservationReferences(store storage.Storer) (map[plumbing.ReferenceName]*plumbing.Reference, bool, error) {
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
	if ref, ok := s.references[name]; ok {
		return ref, nil
	}
	return s.Storer.Reference(name)
}
func (s *nativeObservation) IterReferences() (storer.ReferenceIter, error) {
	if !s.active {
		return s.Storer.IterReferences()
	}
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
	if saved, ok := s.objects[h]; ok {
		if kind != plumbing.AnyObject && saved.kind != kind {
			return nil, plumbing.ErrObjectNotFound
		}
		return observedMemoryObject(saved), nil
	}
	object, err := s.Storer.EncodedObject(kind, h)
	if err != nil {
		return nil, err
	}
	if len(s.objects) >= nativeObservationObjectLimit || object.Size() < 0 || object.Size() > nativeObservationObjectByteLimit || s.bytes+object.Size() > nativeObservationByteLimit {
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
	s.objects[h] = saved
	s.bytes += int64(len(raw))
	return observedMemoryObject(saved), nil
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
		return nil, fmt.Errorf("native Git object size changed during observation")
	}
	return raw, nil
}
func (s *nativeObservation) check(ctx context.Context) error {
	for h, saved := range s.objects {
		if err := ctx.Err(); err != nil {
			return err
		}
		object, err := s.fresh.EncodedObject(saved.kind, h)
		if err != nil {
			return err
		}
		raw, err := readObservedObject(object)
		if err != nil {
			return err
		}
		if object.Type() != saved.kind || !bytes.Equal(raw, saved.bytes) {
			return fmt.Errorf("native Git object changed during observation")
		}
	}
	// Independently inspect the uncached filesystem catalog. A plain filesystem
	// storer needs no duplicate traversal of that same catalog; forwarding
	// storers still retain their own checks because they may hide cached refs.
	sources := []storage.Storer{s.fresh}
	if _, plainFilesystem := s.Storer.(*filesystem.Storage); !plainFilesystem {
		sources = []storage.Storer{s.Storer, s.fresh}
	}
	for _, source := range sources {
		refs, within, err := nativeObservationReferences(source)
		if err != nil {
			return err
		}
		if !within || !reflect.DeepEqual(refs, s.references) {
			return ErrNativeReferencesChanged
		}
	}
	return ctx.Err()
}
