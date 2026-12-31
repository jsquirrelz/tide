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
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// A native pass is one piece of Lease-held admission work (AdmissionLease.Run).
// Every native observation it makes of a filesystem repository shares one
// capture of that repository's reference catalog and one buffer of
// hash-verified objects. Each observation still owns its own proofs, receipts
// and validation inventory; only the evidence read from disk is shared.
//
// Without a pass every observation read the whole catalog when it started and
// again when it ended, and reread every object it had buffered. A Task
// acceptance made about a hundred catalog reads, a dispatch sixty, all while
// every other Task of the Project waited on the same Lease.
//
// A single fence at the end of the pass was rejected: the pass's reservation,
// Job and status writes would then rest on evidence no fence had checked, and
// a change would surface only after the money was committed.
//
// The pass fences its evidence instead of each observation doing so: at the
// end of each guard verification (ReuseVerifiedInput), before each API write
// the pass sends (ReadSessionTransport), before each of this process's own Git
// writes (writeNative) and when the work ends. A fence rereads every object
// read since the last one, from disk or the buffer, through the uncached
// storer, and the whole catalog, and fails closed with ErrNativeReferencesChanged on any
// difference. A fence is skipped when the pass has read nothing since the
// last, so catalog reads follow the pass's guards and writes, not the
// artifacts it reads, and no write or financial decision rests on unfenced
// evidence. A failed fence fails its caller and every observation that was
// still reading the evidence it checked; the pass then forgets that evidence,
// so a later observation, such as a caller's retry, captures the catalog
// again, as an independent observation would.
type nativePass struct {
	mu    sync.Mutex
	repos map[string]*nativePassRepository
	order []string
}

type nativePassRepository struct {
	mu     sync.Mutex
	pass   *nativePass
	root   string
	storer storage.Storer
	fresh  storage.Storer
	// disk serves verified objects and rechecks unchanged ones by stamp.
	disk       *nativeDisk
	references map[plumbing.ReferenceName]*plumbing.Reference
	objects    map[plumbing.Hash]nativeObservedObject
	// unchecked holds the objects read, from disk or the buffer, since the
	// last fence; dirty records that the pass has read this repository since
	// then.
	unchecked map[plumbing.Hash]struct{}
	dirty     bool
	// reading counts the observations still reading this evidence; relied
	// counts the decisions that rested on it since the last fence: successful
	// observations and reused verifications.
	reading, relied int
	bytes           int64
	failed          error
}

type nativePassKey struct{}

// withNativePass starts a pass. finish fences every repository the pass read.
func withNativePass(ctx context.Context) (context.Context, func(context.Context) error) {
	pass := &nativePass{repos: map[string]*nativePassRepository{}}
	return context.WithValue(ctx, nativePassKey{}, pass), pass.finish
}

func nativePassFrom(ctx context.Context) *nativePass {
	pass, _ := ctx.Value(nativePassKey{}).(*nativePass)
	return pass
}

// nativePassRoot names the repository a storer reads, through any observation
// views around it. A storer with no filesystem has no pass.
func nativePassRoot(repo *gogit.Repository) (storage.Storer, billy.Filesystem, bool) {
	if repo == nil {
		return nil, nil, false
	}
	store := repo.Storer
	for {
		scoped, ok := store.(interface{ nativeObjectObservation() *nativeObservation })
		if !ok {
			break
		}
		store = scoped.nativeObjectObservation().Storer
	}
	disk, ok := store.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		return nil, nil, false
	}
	return store, disk.Filesystem(), true
}

// nativePassFor returns the pass evidence for repo, reading its catalog on
// first use. It returns nil outside a pass, for a storer with no filesystem,
// and for a catalog over the observation bound; those reads observe on their
// own as before.
func nativePassFor(ctx context.Context, repo *gogit.Repository) (*nativePassRepository, error) {
	pass := nativePassFrom(ctx)
	if pass == nil {
		return nil, nil
	}
	store, disk, ok := nativePassRoot(repo)
	if !ok {
		return nil, nil
	}
	root := disk.Root()
	pass.mu.Lock()
	defer pass.mu.Unlock()
	if entry, found := pass.repos[root]; found {
		return entry, nil
	}
	refs, within, err := nativeObservationReferences(ctx, store)
	if err != nil {
		return nil, err
	}
	var entry *nativePassRepository
	if within {
		fresh := filesystem.NewStorage(disk, cache.NewObjectLRU(0))
		entry = &nativePassRepository{pass: pass, root: root, storer: store, fresh: fresh, disk: nativeDiskOf(fresh), references: refs, objects: make(map[plumbing.Hash]nativeObservedObject), unchecked: make(map[plumbing.Hash]struct{}), dirty: true}
	}
	pass.repos[root] = entry
	if !slices.Contains(pass.order, root) {
		pass.order = append(pass.order, root)
	}
	return entry, nil
}

// observePassRead is observeNativeRead inside a pass: the observation reads
// the pass's catalog and object buffer, and the pass fences them later.
func observePassRead[T any](ctx context.Context, repo *gogit.Repository, entry *nativePassRepository, read func(*gogit.Repository) (T, error)) (T, error) {
	var zero T
	entry.mu.Lock()
	failed := entry.failed
	entry.dirty = true
	entry.reading++
	entry.mu.Unlock()
	if failed != nil {
		_ = entry.finishReading(false)
		return zero, failed
	}
	_, defaultReads := withAcceptanceReads(ctx)
	s := &nativeObservation{Storer: repo.Storer, fresh: entry.fresh, objects: entry.objects, references: entry.references, active: true, defaultReads: defaultReads, inputs: make(map[nativeInputObservationKey][]byte), acceptances: make(map[nativeAcceptanceObservationKey][]byte), pass: entry, freshDisk: entry.disk}
	if repo.Storer == entry.storer {
		s.disk = nativeDiskOf(repo.Storer)
	}
	observed := *repo
	observed.Storer = s
	if disk, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem }); ok {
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
	if failed := entry.finishReading(err == nil); err != nil {
		return zero, err
	} else if failed != nil {
		return zero, failed
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return value, nil
}

// finishReading ends one observation and returns any failure a fence found
// while it read. Evidence that only failed observations read, with nothing
// still reading it, rests no decision: the pass forgets it, as an independent
// observation that failed would leave nothing behind, so a caller that
// handles the failure and reads on captures the catalog again.
func (p *nativePassRepository) finishReading(succeeded bool) error {
	p.mu.Lock()
	p.reading--
	if succeeded {
		p.relied++
	}
	failed, unused := p.failed, !succeeded && p.relied == 0 && p.reading == 0
	p.mu.Unlock()
	if unused {
		p.pass.forget(p.root, p)
	}
	return failed
}

// fence rereads the objects read since the last fence and the whole
// catalog, when the pass has read the repository since then. The caller holds
// p.mu. A failure is kept on p, which the pass then forgets (forget).
func (p *nativePassRepository) fence(ctx context.Context) error {
	if p.failed != nil {
		return p.failed
	}
	if !p.dirty {
		return nil
	}
	err := MeasureAdmissionError(ctx, nativeRevalidation, func() error {
		for h := range p.unchecked {
			if err := recheckNativeObject(ctx, p.disk, p.fresh, h, p.objects[h]); err != nil {
				return err
			}
		}
		if err := recheckNativeCatalog(ctx, p.storer, p.fresh, p.references); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		p.failed = err
		return err
	}
	clear(p.unchecked)
	p.dirty, p.relied = false, 0
	return nil
}

// fenceNativePass fences every repository the pass under ctx has read since
// its last fence. It is what a guard's verification and every write of the
// pass wait for: nothing the pass read reaches a write or a financial decision
// unfenced. Outside a pass it does nothing.
func fenceNativePass(ctx context.Context) error {
	if pass := nativePassFrom(ctx); pass != nil {
		return pass.finish(ctx)
	}
	return nil
}

func (p *nativePass) finish(ctx context.Context) error {
	p.mu.Lock()
	roots := make([]string, 0, len(p.order))
	entries := make([]*nativePassRepository, 0, len(p.order))
	for _, root := range p.order {
		if entry := p.repos[root]; entry != nil {
			roots, entries = append(roots, root), append(entries, entry)
		}
	}
	p.mu.Unlock()
	for n, entry := range entries {
		entry.mu.Lock()
		err := entry.fence(ctx)
		entry.mu.Unlock()
		if err != nil {
			p.forget(roots[n], entry)
			return err
		}
	}
	return nil
}

// forget drops failed evidence, so the next observation of root captures the
// catalog again.
func (p *nativePass) forget(root string, entry *nativePassRepository) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.repos[root] == entry {
		delete(p.repos, root)
	}
}

// writeNative runs one of this process's own Git reference writes to repo.
// Inside a pass that has read repo, the pass first fences everything it has
// read, so no evidence a write rests on escapes its check, and then captures
// the catalog again, so later observations in the pass see the write. Outside
// a pass, or before the pass has read repo, it only runs write.
func writeNative(ctx context.Context, repo *gogit.Repository, write func() error) error {
	pass := nativePassFrom(ctx)
	_, disk, ok := nativePassRoot(repo)
	if pass == nil || !ok {
		return write()
	}
	root := disk.Root()
	pass.mu.Lock()
	entry := pass.repos[root]
	pass.mu.Unlock()
	if entry == nil {
		return write()
	}
	written, err := entry.write(ctx, write)
	if err != nil {
		pass.forget(root, entry)
	}
	return errors.Join(written, err)
}

// write fences the evidence, runs write and captures the catalog it left. The
// error of write itself is returned apart from a failure of the pass.
func (p *nativePassRepository) write(ctx context.Context, write func() error) (error, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.fence(ctx); err != nil {
		return nil, err
	}
	written := write()
	refs, within, err := nativeObservationReferences(ctx, p.storer)
	if err == nil && !within {
		err = fmt.Errorf("native reference catalog exceeded its observation bound")
	}
	if err != nil {
		p.failed = err
		return written, err
	}
	clear(p.references)
	maps.Copy(p.references, refs)
	return written, nil
}

// passReferenceCatalog digests the pass's catalog of repo, when the pass has
// one, without reading the catalog again.
func passReferenceCatalog(ctx context.Context, repo *gogit.Repository) (string, bool, bool) {
	entry, err := nativePassFor(ctx, repo)
	if err != nil {
		return "", false, true
	}
	if entry == nil {
		return "", false, false
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.failed != nil {
		return "", false, true
	}
	return digestReferences(entry.references), true, true
}

// relyOnNativePass records a decision that rests on the pass's evidence of
// repo without reading it, such as a guard answered from a kept verification:
// the next fence checks that evidence again.
func relyOnNativePass(ctx context.Context, repo *gogit.Repository) {
	pass := nativePassFrom(ctx)
	_, disk, ok := nativePassRoot(repo)
	if pass == nil || !ok {
		return
	}
	pass.mu.Lock()
	entry := pass.repos[disk.Root()]
	pass.mu.Unlock()
	if entry == nil {
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	entry.dirty = true
	entry.relied++
}

// FenceAdmissionReads completes outstanding native proof work before a
// clock-sensitive dispatch boundary. The transport still fences writes.
func FenceAdmissionReads(ctx context.Context) error { return fenceNativePass(ctx) }
