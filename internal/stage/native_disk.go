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
	"bufio"
	"bytes"
	"container/list"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/helper/chroot"
	"github.com/go-git/go-billy/v5/helper/polyfill"
	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// A nativeDisk remembers what native observation last read from one
// repository directory, so a catalog read or an object read costs an Lstat
// per file instead of go-billy's Lstat per path component, an open and a read.
//
// Reference files and directories are remembered with their stamp: device,
// inode, mode, size, and modification and change times. A read reuses what it
// remembered only when an Lstat finds the very same stamp, and it remembered it
// only if the stamp had settled when it was read: both times lay settle or
// more in the past, so no later write, which sets the change time to its own
// time, can share it. A write in place changes the change time, a rename over
// a file its inode, an added or removed entry its directory's times. Whatever
// the catalog walk does not recognise (a symbolic link, an empty or oversized
// reference file, a packed-refs go-git would reject) is read by go-git, so the
// catalog is exactly DotGit.Refs.
//
// Objects are content addressed: bytes that hash to an object's name are that
// object wherever they were read. nativeObjects keeps verified loose objects
// with the stamp of the file they were read from and serves one only while an
// Lstat still finds that file, so a removed or rewritten object is read from
// disk, and fails, as before. Packed objects are always read through go-git.
//
// Rejected: directory times alone (go-git rewrites a reference in place and
// leaves its directory untouched); a stamp taken within the settle window (two
// writes in one timestamp granule share it); serving a cached object without
// its file (a pruned or tampered object would no longer fail its fence); and
// objects keyed by hash alone (each repository must hold what it serves).
// The window is 100 ms on a local filesystem, whose timestamps come from this
// host's clock at a granularity of at most a scheduler tick, and 2 s on any
// other, such as NFS, whose server's clock is assumed within that of ours.
type nativeDisk struct {
	root   string
	id     nativeStamp
	settle time.Duration
	mu     sync.Mutex
	files  map[string]nativeFile
}

// nativeStamp identifies one state of a file.
type nativeStamp struct {
	dev, ino     uint64
	mode         uint32
	size         int64
	mtime, ctime int64
}

func (s nativeStamp) isDir() bool     { return s.mode&0o170000 == 0o040000 }
func (s nativeStamp) isRegular() bool { return s.mode&0o170000 == 0o100000 }

type nativeFile struct {
	stamp nativeStamp
	data  []byte
	names []string
	// packed holds the parsed references of a packed-refs file.
	packed []*plumbing.Reference
}

// A local filesystem stamps a write with this host's clock, coarse by at most
// a scheduler tick; any other may stamp it with another host's clock.
const nativeLocalSettleWindow = 100 * time.Millisecond
const nativeSettleWindow = 2 * time.Second
const nativeDiskLimit = 256
const nativeDiskFileLimit = 4 * nativeObservationReferenceLimit
const nativeReferenceFileBytes = 4096
const nativePackedReferenceBytes = 16 << 20

var nativeDisks = struct {
	sync.Mutex
	byRoot map[string]*nativeDisk
}{byRoot: map[string]*nativeDisk{}}

// settled reports whether every later change of the file must change its
// stamp: both of its times lie at least window before now.
func (s nativeStamp) settled(now time.Time, window time.Duration) bool {
	limit := now.Add(-window).UnixNano()
	return s.mtime < limit && s.ctime < limit
}

func lstamp(path string) (nativeStamp, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nativeStamp{}, nil, err
	}
	stamp, ok := stampOf(info)
	if !ok {
		return nativeStamp{}, nil, errNativeUnstamped
	}
	return stamp, info, nil
}

var errNativeUnstamped = errors.New("native file has no stamp")

// nativeDiskOf returns the disk of a plain go-git filesystem storer on the
// operating system's filesystem, and nil for anything else: a forwarding or
// in-memory storer, or a billy filesystem that may not be the disk.
func nativeDiskOf(store any) *nativeDisk {
	switch plain := store.(type) {
	case *filesystem.Storage:
		return nativeDiskFor(plain.Filesystem())
	case *nativeStorage:
		return nativeDiskFor(plain.Filesystem())
	}
	return nil
}

// nativeStorage is the go-git storage of a Stage workspace: plain filesystem
// storage whose object reads, inside a native observation or not, are served
// from nativeObjects while the loose file they were read from is unchanged.
type nativeStorage struct {
	*filesystem.Storage
	disk *nativeDisk
}

// newNativeStorage wraps plain filesystem storage on the disk; anything else is
// returned as it is.
func newNativeStorage(store storage.Storer) storage.Storer {
	plain, ok := store.(*filesystem.Storage)
	if !ok {
		return store
	}
	disk := nativeDiskFor(plain.Filesystem())
	if disk == nil {
		return store
	}
	return &nativeStorage{Storage: plain, disk: disk}
}

func (s *nativeStorage) EncodedObject(kind plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	object, ok := s.disk.object(h)
	if !ok {
		object, ok = s.disk.readObject(h)
	}
	if !ok {
		return s.Storage.EncodedObject(kind, h)
	}
	if kind != plumbing.AnyObject && object.kind != kind {
		return nil, plumbing.ErrObjectNotFound
	}
	return observedMemoryObject(object), nil
}

func nativeDiskFor(fs billy.Filesystem) *nativeDisk {
	switch f := fs.(type) {
	case *chroot.ChrootHelper:
		underlying := f.Underlying()
		if wrapped, ok := underlying.(*polyfill.Polyfill); ok {
			underlying = wrapped.Underlying()
		}
		// go-git's PlainOpen still builds its storage on the default ChrootOS.
		if _, ok := underlying.(*osfs.ChrootOS); !ok { //nolint:staticcheck // SA1019: recognises, never constructs, the deprecated default
			return nil
		}
	case *osfs.BoundOS:
	default:
		return nil
	}
	root := fs.Root()
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil
	}
	id, info, err := lstamp(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	nativeDisks.Lock()
	defer nativeDisks.Unlock()
	disk := nativeDisks.byRoot[root]
	if disk != nil && disk.id.dev == id.dev && disk.id.ino == id.ino {
		return disk
	}
	if len(nativeDisks.byRoot) >= nativeDiskLimit {
		for root, disk := range nativeDisks.byRoot {
			if id, _, err := lstamp(root); err != nil || id.dev != disk.id.dev || id.ino != disk.id.ino {
				delete(nativeDisks.byRoot, root)
			}
		}
		if len(nativeDisks.byRoot) >= nativeDiskLimit {
			clear(nativeDisks.byRoot)
		}
	}
	disk = &nativeDisk{root: root, id: id, settle: nativeSettleWindowFor(root), files: map[string]nativeFile{}}
	nativeDisks.byRoot[root] = disk
	return disk
}

func (d *nativeDisk) lookup(rel string, stamp nativeStamp) (nativeFile, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	file, ok := d.files[rel]
	return file, ok && file.stamp == stamp
}

func (d *nativeDisk) remember(rel string, file nativeFile, now time.Time) {
	if !file.stamp.settled(now, d.settle) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.files[rel]; !ok && len(d.files) >= nativeDiskFileLimit {
		clear(d.files)
	}
	d.files[rel] = file
}

// nativeWalk is one catalog read of a disk. It stats each entry by its path
// under the repository directory, one call each, and reads only what it does
// not remember, through root, the confined repository directory, opened on
// the first such read: an Lstat of every directory on the way has found a real
// directory, and a read must open the very file its stat found. ok turns false
// when the walk meets anything it does not read as go-git would; go-git then
// reads the catalog.
type nativeWalk struct {
	disk  *nativeDisk
	root  *os.Root
	now   time.Time
	limit int
	count int
	refs  map[plumbing.ReferenceName]*plumbing.Reference
	seen  map[plumbing.ReferenceName]bool
}

// references reads the catalog as DotGit.Refs does: HEAD, then every loose
// reference under refs, then every packed reference not already seen. handled
// is false when go-git must read it instead.
func (d *nativeDisk) references(limit int) (refs map[plumbing.ReferenceName]*plumbing.Reference, within, handled bool) {
	w := &nativeWalk{disk: d, now: time.Now(), limit: limit, refs: map[plumbing.ReferenceName]*plumbing.Reference{}, seen: map[plumbing.ReferenceName]bool{}}
	defer func() {
		if w.root != nil {
			_ = w.root.Close()
		}
	}()
	ok, within := w.entry("HEAD", false)
	if ok && within {
		ok, within = w.refsDirectory()
	}
	if ok && within {
		ok, within = w.packed()
	}
	if !ok {
		return nil, false, false
	}
	if id, _, err := lstamp(d.root); err != nil || id.dev != d.id.dev || id.ino != d.id.ino {
		return nil, false, false
	}
	if !within {
		return nil, false, true
	}
	return w.refs, true, true
}

func (w *nativeWalk) stat(rel string) (nativeStamp, error) {
	stamp, _, err := lstamp(filepath.Join(w.disk.root, filepath.FromSlash(rel)))
	return stamp, err
}

// open opens rel through the confined root.
func (w *nativeWalk) open(rel string) (*os.File, error) {
	if w.root == nil {
		root, err := os.OpenRoot(w.disk.root)
		if err != nil {
			return nil, err
		}
		if !sameRootStamp(root, w.disk.id) {
			_ = root.Close()
			return nil, errNativeUnstamped
		}
		w.root = root
	}
	return w.root.Open(rel)
}

func sameRootStamp(root *os.Root, id nativeStamp) bool {
	info, err := root.Stat(".")
	if err != nil {
		return false
	}
	opened, ok := stampOf(info)
	return ok && opened.dev == id.dev && opened.ino == id.ino
}

// refsDirectory walks refs, which go-git requires to be a directory if it
// exists.
func (w *nativeWalk) refsDirectory() (ok, within bool) {
	stamp, err := w.stat("refs")
	if os.IsNotExist(err) {
		return true, true
	}
	if err != nil || !stamp.isDir() {
		return false, false
	}
	return w.directory("refs", stamp)
}

func (w *nativeWalk) add(ref *plumbing.Reference, track bool) bool {
	if track {
		if w.seen[ref.Name()] {
			return true
		}
		w.seen[ref.Name()] = true
	}
	w.count++
	w.refs[ref.Name()] = ref
	return w.count <= w.limit
}

// entry reads one loose reference, or, under refs, a directory of them. A
// reference that has gone since its directory was listed is skipped, as go-git
// skips it.
func (w *nativeWalk) entry(rel string, track bool) (ok, within bool) {
	stamp, err := w.stat(rel)
	if os.IsNotExist(err) {
		return true, true
	}
	if err != nil {
		return false, false
	}
	if stamp.isDir() {
		if !track {
			return false, false
		}
		if movesWhileObserved(rel + "/") {
			return true, true
		}
		return w.directory(rel, stamp)
	}
	file, ok := w.file(rel, stamp, nativeReferenceFileBytes)
	if !ok || len(file.data) == 0 {
		return false, false
	}
	return true, w.add(plumbing.NewReferenceFromStrings(rel, strings.TrimSpace(string(file.data))), track)
}

func (w *nativeWalk) directory(rel string, stamp nativeStamp) (ok, within bool) {
	file, hit := w.disk.lookup(rel, stamp)
	if !hit {
		dir, err := w.open(rel)
		if err != nil {
			return false, false
		}
		names, err := dir.Readdirnames(-1)
		unchanged := sameStamp(dir, stamp)
		_ = dir.Close()
		if err != nil || !unchanged {
			return false, false
		}
		file = nativeFile{stamp: stamp, names: names}
		w.disk.remember(rel, file, w.now)
	}
	for _, name := range file.names {
		if ok, within := w.entry(rel+"/"+name, true); !ok || !within {
			return ok, within
		}
	}
	return true, true
}

func (w *nativeWalk) packed() (ok, within bool) {
	const rel = "packed-refs"
	stamp, err := w.stat(rel)
	if os.IsNotExist(err) {
		return true, true
	}
	if err != nil {
		return false, false
	}
	file, ok := w.file(rel, stamp, nativePackedReferenceBytes)
	if !ok {
		return false, false
	}
	if file.packed == nil {
		refs, ok := parsePackedReferences(file.data)
		if !ok {
			return false, false
		}
		file.packed = refs
		w.disk.remember(rel, file, w.now)
	}
	for _, ref := range file.packed {
		if movesWhileObserved(string(ref.Name())) {
			continue
		}
		if !w.add(ref, true) {
			return true, false
		}
	}
	return true, true
}

// file returns the bytes of the regular file rel whose Lstat found stamp:
// remembered, or read through the confined root and checked to be that file
// unchanged throughout the read.
func (w *nativeWalk) file(rel string, stamp nativeStamp, limit int64) (nativeFile, bool) {
	if !stamp.isRegular() || stamp.size > limit {
		return nativeFile{}, false
	}
	if file, hit := w.disk.lookup(rel, stamp); hit {
		return file, true
	}
	f, err := w.open(rel)
	if err != nil {
		return nativeFile{}, false
	}
	defer func() { _ = f.Close() }()
	if !sameStamp(f, stamp) {
		return nativeFile{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != stamp.size || !sameStamp(f, stamp) {
		return nativeFile{}, false
	}
	file := nativeFile{stamp: stamp, data: data}
	if rel != "packed-refs" {
		w.disk.remember(rel, file, w.now)
	}
	return file, true
}

// parsePackedReferences parses packed-refs as DotGit.processLine does.
func parsePackedReferences(data []byte) ([]*plumbing.Reference, bool) {
	refs := []*plumbing.Reference{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) == 0 || line[0] == '#' || line[0] == '^' {
			continue
		}
		fields := strings.Split(line, " ")
		if len(fields) != 2 {
			return nil, false
		}
		refs = append(refs, plumbing.NewReferenceFromStrings(fields[1], fields[0]))
	}
	return refs, scanner.Err() == nil
}

func (d *nativeDisk) objectPath(h plumbing.Hash) string {
	hex := h.String()
	return filepath.Join(d.root, "objects", hex[:2], hex[2:])
}

// object returns h when nativeObjects holds it and its loose file is still the
// file it was read from.
func (d *nativeDisk) object(h plumbing.Hash) (nativeObservedObject, bool) {
	cached, ok := nativeObjects.get(nativeObjectKey{disk: d, hash: h})
	if !ok {
		return nativeObservedObject{}, false
	}
	if stamp, _, err := lstamp(d.objectPath(h)); err != nil || stamp != cached.stamp {
		return nativeObservedObject{}, false
	}
	return cached.object, true
}

// holds reports whether disk still holds saved as h without reading it: the
// cached object is saved and its loose file is unchanged.
func (d *nativeDisk) holds(h plumbing.Hash, saved nativeObservedObject) bool {
	object, ok := d.object(h)
	return ok && object.kind == saved.kind && bytes.Equal(object.bytes, saved.bytes)
}

// readObject reads h from its loose file through the confined root, verifies
// that its bytes hash to h, and caches them when the file was one settled file
// throughout. ok is false when h has no such loose file within the cache's
// bounds; go-git then reads it.
func (d *nativeDisk) readObject(h plumbing.Hash) (nativeObservedObject, bool) {
	now := time.Now()
	hex := h.String()
	rel := "objects/" + hex[:2] + "/" + hex[2:]
	path := filepath.Join(d.root, filepath.FromSlash(rel))
	stamp, _, err := lstamp(path)
	if err != nil || !stamp.isRegular() {
		return nativeObservedObject{}, false
	}
	// Its bytes must hash to h, so an object needs no confined open: whatever
	// file the path reaches can only be h itself.
	f, err := os.OpenFile(path, os.O_RDONLY|nativeNoFollow, 0)
	if err != nil {
		return nativeObservedObject{}, false
	}
	defer func() { _ = f.Close() }()
	if !sameStamp(f, stamp) {
		return nativeObservedObject{}, false
	}
	reader, err := objfile.NewReader(f)
	if err != nil {
		return nativeObservedObject{}, false
	}
	defer func() { _ = reader.Close() }()
	kind, size, err := reader.Header()
	if err != nil || size < 0 || size > nativeObjectCacheEntryBytes {
		return nativeObservedObject{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(reader, size+1))
	if err != nil || int64(len(raw)) != size || plumbing.ComputeHash(kind, raw) != h || !sameStamp(f, stamp) {
		return nativeObservedObject{}, false
	}
	object := nativeObservedObject{kind: kind, bytes: raw}
	if stamp.settled(now, d.settle) {
		nativeObjects.put(nativeObjectKey{disk: d, hash: h}, nativeCachedObject{object: object, stamp: stamp})
	}
	return object, true
}

func sameStamp(f *os.File, stamp nativeStamp) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	read, ok := stampOf(info)
	return ok && read == stamp
}

const nativeObjectCacheBytes = 64 << 20
const nativeObjectCacheEntryBytes = 1 << 20

var nativeObjects = newNativeObjectCache(nativeObjectCacheBytes)

type nativeObjectKey struct {
	disk *nativeDisk
	hash plumbing.Hash
}

type nativeCachedObject struct {
	key    nativeObjectKey
	object nativeObservedObject
	stamp  nativeStamp
}

// nativeObjectCache is a least recently used cache of verified objects,
// bounded by the bytes it holds.
type nativeObjectCache struct {
	mu      sync.Mutex
	limit   int64
	bytes   int64
	order   *list.List
	entries map[nativeObjectKey]*list.Element
}

func newNativeObjectCache(limit int64) *nativeObjectCache {
	return &nativeObjectCache{limit: limit, order: list.New(), entries: map[nativeObjectKey]*list.Element{}}
}

func (c *nativeObjectCache) get(key nativeObjectKey) (nativeCachedObject, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		return nativeCachedObject{}, false
	}
	c.order.MoveToFront(element)
	return element.Value.(nativeCachedObject), true
}

func (c *nativeObjectCache) put(key nativeObjectKey, object nativeCachedObject) {
	size := int64(len(object.object.bytes))
	if size > c.limit {
		return
	}
	object.key = key
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		c.bytes -= int64(len(element.Value.(nativeCachedObject).object.bytes))
		c.order.Remove(element)
	}
	c.entries[key] = c.order.PushFront(object)
	c.bytes += size
	for c.bytes > c.limit {
		oldest := c.order.Back()
		evicted := oldest.Value.(nativeCachedObject)
		c.order.Remove(oldest)
		delete(c.entries, evicted.key)
		c.bytes -= int64(len(evicted.object.bytes))
	}
}
