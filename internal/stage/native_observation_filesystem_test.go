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
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"github.com/prometheus/client_golang/prometheus/testutil"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type observationCatalogFilesystem struct {
	billy.Filesystem
	catalogs int
}

func (f *observationCatalogFilesystem) ReadDir(path string) ([]os.FileInfo, error) {
	if filepath.Clean(path) == "refs" {
		f.catalogs++
	}
	return f.Filesystem.ReadDir(path)
}

type observationForwardingReferences struct {
	*filesystem.Storage
	calls   int
	failure error
}

func (s *observationForwardingReferences) IterReferences() (storer.ReferenceIter, error) {
	s.calls++
	if s.calls == 2 {
		return nil, s.failure
	}
	return s.Storage.IterReferences()
}

func TestNativeObservationFilesystemCatalogBoundary(t *testing.T) {
	t.Parallel()
	t.Run("fresh plain filesystem observations", func(t *testing.T) {
		repo, hash, _, _ := observationFixture(t)
		disk := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
		fs := &observationCatalogFilesystem{Filesystem: disk}
		repo.Storer = filesystem.NewStorage(fs, cache.NewObjectLRU(0))
		ctx := context.Background()
		for n := range 2 {
			before := fs.catalogs
			value, err := observedBlob(ctx, repo, hash)
			if err != nil || value != "original" {
				t.Fatal(value, err)
			}
			reads := fs.catalogs - before
			t.Logf("plain filesystem observation %d: catalog traversals=%d", n+1, reads)
			if reads != 2 {
				t.Fatalf("plain filesystem must capture once and independently authenticate once; got %d traversals", reads)
			}
		}
	})
	t.Run("uncached catalog rejects change after object proof", func(t *testing.T) {
		repo, hash, _, _ := observationFixture(t)
		value, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (string, error) {
			object, err := view.Storer.EncodedObject(plumbing.BlobObject, hash)
			if err != nil {
				return "", err
			}
			if _, err := readObservedObject(object); err != nil {
				return "", err
			}
			if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/added-after-proof", hash)); err != nil {
				return "", err
			}
			return "validated", nil
		})
		if !errors.Is(err, ErrNativeReferencesChanged) || value != "" {
			t.Fatal("fresh filesystem catalog must reject changed proof", value, err)
		}
	})
	t.Run("a running worker's checkpoint disturbs no observation", func(t *testing.T) {
		repo, hash, _, dir := observationFixture(t)
		progress := plumbing.ReferenceName(dispatch.TaskProgressReference("task-uid", "attempt"))
		packed := dispatch.TaskProgressReference("task-uid", "packed attempt")
		steps := []func() error{
			func() error { return repo.Storer.SetReference(plumbing.NewHashReference(progress, hash)) },
			func() error {
				return repo.Storer.SetReference(plumbing.NewHashReference(progress, plumbing.NewHash(strings.Repeat("1", 40))))
			},
			func() error {
				return os.WriteFile(filepath.Join(dir, "packed-refs"), []byte(hash.String()+" "+packed+"\n"), 0o600)
			},
			func() error { return repo.Storer.RemoveReference(progress) },
		}
		forwarded := &observationForwardingReferences{Storage: repo.Storer.(*filesystem.Storage)}
		for n, step := range steps {
			forwarded.calls = 2 // past the failure that this store injects
			for name, store := range map[string]storage.Storer{"native": forwarded.Storage, "go-git": forwarded} {
				observed := &gogit.Repository{Storer: store}
				value, err := ObserveNativeRead(context.Background(), observed, func(view *gogit.Repository) (string, error) {
					object, err := view.Storer.EncodedObject(plumbing.BlobObject, hash)
					if err != nil {
						return "", err
					}
					if _, err := readObservedObject(object); err != nil {
						return "", err
					}
					return "validated", step()
				})
				if err != nil || value != "validated" {
					t.Fatal("a checkpoint interrupted an unrelated observation", n, name, value, err)
				}
			}
		}
		// It can still be read, as it is now and not as it was when the observation began.
		value, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (string, error) {
			if err := repo.Storer.SetReference(plumbing.NewHashReference(progress, hash)); err != nil {
				return "", err
			}
			ref, err := view.Storer.Reference(progress)
			if err != nil {
				return "", err
			}
			return ref.Hash().String(), nil
		})
		if err != nil || value != hash.String() {
			t.Fatal("a checkpoint is unreadable within an observation", value, err)
		}
	})
	t.Run("forwarding store retains its own final check", func(t *testing.T) {
		repo, hash, _, _ := observationFixture(t)
		original := repo.Storer.(*filesystem.Storage)
		failure := errors.New("synthetic forwarding reference failure")
		forwarded := &observationForwardingReferences{Storage: original, failure: failure}
		repo.Storer = forwarded
		value, err := observedBlob(context.Background(), repo, hash)
		if !errors.Is(err, failure) || value != "" || forwarded.calls != 2 {
			t.Fatal("forwarding store final authority check was skipped", value, err, forwarded.calls)
		}
	})
	t.Run("cached packed references still use uncached final catalog", func(t *testing.T) {
		repo, hash, _, dir := observationFixture(t)
		disk := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
		packed := filepath.Join(dir, "packed-refs")
		name := "refs/tide/observation/packed"
		if err := os.WriteFile(packed, []byte(hash.String()+" "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		repo.Storer = filesystem.NewStorageWithOptions(disk, cache.NewObjectLRU(8), filesystem.Options{ExclusiveAccess: true})
		// Prime the original storer's packed-reference cache, then change disk
		// after the object proof. The independent final storer must see it.
		refs, err := repo.Storer.IterReferences()
		if err != nil {
			t.Fatal(err)
		}
		refs.Close()
		value, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (string, error) {
			object, err := view.Storer.EncodedObject(plumbing.BlobObject, hash)
			if err != nil {
				return "", err
			}
			if _, err := readObservedObject(object); err != nil {
				return "", err
			}
			if err := os.WriteFile(packed, []byte("1111111111111111111111111111111111111111 "+name+"\n"), 0o600); err != nil {
				return "", err
			}
			return "validated", nil
		})
		if !errors.Is(err, ErrNativeReferencesChanged) || value != "" {
			t.Fatal("original packed-reference cache concealed changed disk catalog", value, err)
		}
	})
}

// goGitReferences is the catalog go-git itself reads from disk.
func goGitReferences(t *testing.T, dir string) map[plumbing.ReferenceName]*plumbing.Reference {
	t.Helper()
	iter, err := filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRU(0)).IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	refs := map[plumbing.ReferenceName]*plumbing.Reference{}
	if err := iter.ForEach(func(ref *plumbing.Reference) error { refs[ref.Name()] = ref; return nil }); err != nil {
		t.Fatal(err)
	}
	return refs
}

// nativeCatalog reads the catalog of dir as native observation does.
func nativeCatalog(t *testing.T, dir string) map[plumbing.ReferenceName]*plumbing.Reference {
	t.Helper()
	refs, within, err := readNativeReferences(filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRU(0)))
	if err != nil || !within {
		t.Fatal(within, err)
	}
	return refs
}

// The native catalog is go-git's catalog, and a remembered reference file is
// never served once it changed: in place (go-git's own writes), with its
// modification time restored, renamed over, added, removed, or packed.
func TestNativeDiskCatalogNeverServesStaleReferences(t *testing.T) {
	t.Parallel()
	other := plumbing.NewHash("1111111111111111111111111111111111111111")
	nested := plumbing.ReferenceName("refs/tide/observation/nested/ref")
	changes := []struct {
		name   string
		change func(*testing.T, *gogit.Repository, string)
	}{
		{"rewritten in place", func(t *testing.T, r *gogit.Repository, d string) {
			if err := r.Storer.SetReference(plumbing.NewHashReference(nested, other)); err != nil {
				t.Fatal(err)
			}
		}},
		{"rewritten with its modification time restored", func(t *testing.T, r *gogit.Repository, d string) {
			path := filepath.Join(d, nested.String())
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(other.String()+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}},
		{"renamed over", func(t *testing.T, r *gogit.Repository, d string) {
			path := filepath.Join(d, nested.String())
			if err := os.WriteFile(path+".lock", []byte(other.String()+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path+".lock", path); err != nil {
				t.Fatal(err)
			}
		}},
		{"added", func(t *testing.T, r *gogit.Repository, d string) {
			if err := r.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/nested/added", other)); err != nil {
				t.Fatal(err)
			}
		}},
		{"removed", func(t *testing.T, r *gogit.Repository, d string) {
			if err := os.Remove(filepath.Join(d, nested.String())); err != nil {
				t.Fatal(err)
			}
		}},
		{"packed rewritten in place", func(t *testing.T, r *gogit.Repository, d string) {
			if err := os.WriteFile(filepath.Join(d, "packed-refs"), []byte(other.String()+" refs/tide/observation/packed\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"HEAD retargeted", func(t *testing.T, r *gogit.Repository, d string) {
			if err := r.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, "refs/heads/other")); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range changes {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repo, hash, _, dir := observationFixture(t)
			if err := repo.Storer.SetReference(plumbing.NewHashReference(nested, hash)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "packed-refs"), []byte(hash.String()+" refs/tide/observation/packed\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			disk := settleNativeDisk(t, repo, hash)
			if got, want := nativeCatalog(t, dir), goGitReferences(t, dir); !reflect.DeepEqual(got, want) {
				t.Fatalf("native catalog %v, go-git %v", got, want)
			}
			if _, ok := disk.files[nested.String()]; !ok {
				t.Fatal("a settled reference file was not remembered")
			}
			test.change(t, repo, dir)
			if got, want := nativeCatalog(t, dir), goGitReferences(t, dir); !reflect.DeepEqual(got, want) {
				t.Fatalf("native catalog served a stale reference: %v, go-git %v", got, want)
			}
		})
	}
	t.Run("unsettled files are read every time", func(t *testing.T) {
		t.Parallel()
		repo, _, name, dir := observationFixture(t)
		disk := nativeDiskOf(repo.Storer)
		if disk == nil {
			t.Fatal("the fixture repository has no native disk")
		}
		disk.settle = time.Hour
		nativeCatalog(t, dir)
		if _, ok := disk.files[name.String()]; ok {
			t.Fatal("a reference file written within the settle window was remembered")
		}
	})
	t.Run("remembered files are served", func(t *testing.T) {
		t.Parallel()
		repo, hash, name, dir := observationFixture(t)
		disk := settleNativeDisk(t, repo, hash)
		nativeCatalog(t, dir)
		file, ok := disk.files[name.String()]
		if !ok {
			t.Fatal("a settled reference file was not remembered")
		}
		file.data = []byte(other.String())
		disk.files[name.String()] = file
		if got := nativeCatalog(t, dir)[name]; got == nil || got.Hash() != other {
			t.Fatal("an unchanged reference file was read again", got)
		}
	})
	t.Run("a read is of the file its stat found", func(t *testing.T) {
		t.Parallel()
		repo, hash, name, dir := observationFixture(t)
		disk := settleNativeDisk(t, repo, hash)
		clear(disk.files)
		walk := &nativeWalk{disk: disk, now: time.Now()}
		defer func() {
			if walk.root != nil {
				_ = walk.root.Close()
			}
		}()
		stamp, err := walk.stat(name.String())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Storer.SetReference(plumbing.NewHashReference(name, other)); err != nil {
			t.Fatal(err)
		}
		if _, ok := walk.file(name.String(), stamp, nativeReferenceFileBytes); ok {
			t.Fatal("a reference changed between its stat and its read was read as the file its stat found")
		}
		if _, ok := disk.lookup(name.String(), stamp); ok {
			t.Fatal("a reference changed between its stat and its read was remembered")
		}
		if got := nativeCatalog(t, dir)[name]; got == nil || got.Hash() != other {
			t.Fatal("the catalog missed the change", got)
		}
	})
	t.Run("unusual layouts are go-git's", func(t *testing.T) {
		t.Parallel()
		repo, hash, _, dir := observationFixture(t)
		settleNativeDisk(t, repo, hash)
		if err := os.Symlink("original", filepath.Join(dir, "refs/tide/observation/linked")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "refs/tide/observation/empty"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, native := readNativeReferences(filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRU(0)))
		_, goGit := filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRU(0)).IterReferences()
		if native == nil || goGit == nil || native.Error() != goGit.Error() {
			t.Fatalf("native catalog error %v, go-git %v", native, goGit)
		}
	})
}

// The native storage of a Stage workspace serves a cached object only while
// its loose file is still there, unchanged.
func TestNativeStorageServesOnlyPresentObjects(t *testing.T) {
	t.Parallel()
	repo, hash, _, dir := observationFixture(t)
	settleNativeDisk(t, repo, hash)
	store := newNativeStorage(repo.Storer)
	if _, ok := store.(*nativeStorage); !ok {
		t.Fatal("plain filesystem storage on the disk was not wrapped")
	}
	object, err := store.EncodedObject(plumbing.BlobObject, hash)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := readObservedObject(object); err != nil || string(raw) != "original" {
		t.Fatal(string(raw), err)
	}
	if _, err := store.EncodedObject(plumbing.TreeObject, hash); !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Fatal("a cached object was served as another type", err)
	}
	if err := os.Remove(filepath.Join(dir, "objects", hash.String()[:2], hash.String()[2:])); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EncodedObject(plumbing.BlobObject, hash); !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Fatal("a removed object was served from the cache", err)
	}
}

// The verified object cache holds at most its byte bound, evicting the least
// recently used object, and never an object larger than the bound.
func TestNativeObjectCacheIsBounded(t *testing.T) {
	t.Parallel()
	objects := newNativeObjectCache(100)
	disk := &nativeDisk{}
	key := func(n byte) nativeObjectKey { return nativeObjectKey{disk: disk, hash: plumbing.Hash{n}} }
	object := func(size int) nativeCachedObject {
		return nativeCachedObject{object: nativeObservedObject{kind: plumbing.BlobObject, bytes: make([]byte, size)}}
	}
	for n := range byte(3) {
		objects.put(key(n), object(40))
	}
	if objects.bytes > 100 || len(objects.entries) != 2 {
		t.Fatalf("the cache holds %d bytes in %d objects", objects.bytes, len(objects.entries))
	}
	if _, ok := objects.get(key(0)); ok {
		t.Fatal("the least recently used object was kept")
	}
	objects.get(key(1))
	objects.put(key(3), object(40))
	if _, ok := objects.get(key(1)); !ok {
		t.Fatal("a recently used object was evicted")
	}
	if _, ok := objects.get(key(2)); ok {
		t.Fatal("the least recently used object was kept")
	}
	objects.put(key(4), object(101))
	if _, ok := objects.get(key(4)); ok || objects.bytes > 100 {
		t.Fatal("an object over the bound was cached")
	}
}

// nativeFenceCounts counts the catalog reads and fences made under ctx.
func nativeFenceCounts(ctx context.Context) (context.Context, func() (int, int)) {
	var mu sync.Mutex
	catalogs, fences := 0, 0
	ctx = WithAdmissionTiming(ctx, func(e AdmissionTiming) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Operation {
		case "native-catalog":
			catalogs++
		case "native-revalidation":
			fences++
		}
	})
	return ctx, func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return catalogs, fences
	}
}

// Every native observation of one pass shares one capture of the catalog and
// one fence at its end, however many artifacts the pass reads.
// Serial: it reads the process-wide native catalog read counter.
func TestNativePassReadsTheCatalogOncePerPass(t *testing.T) {
	repo, hash, _, _ := observationFixture(t)
	ctx, counts := nativeFenceCounts(context.Background())
	reads := testutil.ToFloat64(NativeCatalogReadsTotal)
	pass, finish := withNativePass(ctx)
	digest := ""
	for range 5 {
		if value, err := observedBlob(pass, repo, hash); err != nil || value != "original" {
			t.Fatal(value, err)
		}
		current, ok := nativeReferenceCatalog(pass, repo)
		if !ok || digest != "" && current != digest {
			t.Fatal("pass catalog digest is missing or moved", current, digest)
		}
		digest = current
	}
	if catalogs, fences := counts(); catalogs != 1 || fences != 0 {
		t.Fatalf("five observations in one pass read the catalog %d times and fenced %d times", catalogs, fences)
	}
	if err := finish(pass); err != nil {
		t.Fatal(err)
	}
	if catalogs, fences := counts(); catalogs != 2 || fences != 1 {
		t.Fatalf("the end of the pass read the catalog %d times and fenced %d times in all", catalogs, fences)
	}
	// Nothing read since the last fence: guards and writes fence for free.
	if err := fenceNativePass(pass); err != nil {
		t.Fatal(err)
	}
	if catalogs, fences := counts(); catalogs != 2 || fences != 1 {
		t.Fatalf("a fence with nothing read since the last one read the catalog again: %d reads, %d fences", catalogs, fences)
	}
	outside, ok := nativeReferenceCatalog(ctx, repo)
	if !ok || outside != digest {
		t.Fatal("pass catalog digest differs from the catalog it captured")
	}
	if got := testutil.ToFloat64(NativeCatalogReadsTotal) - reads; got != 3 {
		t.Fatalf("the catalog read metric counted %v reads, want the pass's two and one outside it", got)
	}
}

// Evidence that changes while a pass runs fails the pass closed at its end;
// an observation still reading it fails with the fence, and a later one, such
// as a caller's retry, captures the catalog again.
func TestNativePassFencesChangesAtItsEnd(t *testing.T) {
	t.Parallel()
	for _, test := range nativeEvidenceChanges {
		for _, settled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/settled=%v", test.name, settled), func(t *testing.T) {
				t.Parallel()
				repo, h, name, dir := observationFixture(t)
				if settled {
					settleNativeDisk(t, repo, h)
				}
				ctx, counts := nativeFenceCounts(context.Background())
				pass, finish := withNativePass(ctx)
				if value, err := observedBlob(pass, repo, h); err != nil || value != "original" {
					t.Fatal(value, err)
				}
				test.change(t, repo, h, name, dir)
				if err := finish(pass); err == nil {
					t.Fatal("changed evidence escaped the end of the pass")
				}
				before, _ := counts()
				_, _ = ObserveNativeRead(pass, repo, func(*gogit.Repository) (bool, error) { return true, nil })
				if after, _ := counts(); after != before+1 {
					t.Fatal("an observation after a failed fence reused the evidence it failed")
				}
			})
		}
	}
	t.Run("object proven at an earlier fence", func(t *testing.T) {
		repo, h, _, dir := observationFixture(t)
		pass, _ := withNativePass(context.Background())
		if _, err := observedBlob(pass, repo, h); err != nil {
			t.Fatal(err)
		}
		if err := fenceNativePass(pass); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(dir, "objects", h.String()[:2], h.String()[2:])); err != nil {
			t.Fatal(err)
		}
		if _, err := observedBlob(pass, repo, h); err != nil {
			t.Fatal(err)
		}
		if err := fenceNativePass(pass); err == nil {
			t.Fatal("a later guard relied on a buffered object its fence did not reread")
		}
	})
	t.Run("evidence only a failed observation read", func(t *testing.T) {
		for _, relied := range []bool{false, true} {
			repo, h, name, _ := observationFixture(t)
			pass, finish := withNativePass(context.Background())
			if relied {
				if _, err := observedBlob(pass, repo, h); err != nil {
					t.Fatal(err)
				}
			}
			failure := errors.New("caller handles this failure")
			if _, err := ObserveNativeRead(pass, repo, func(*gogit.Repository) (bool, error) { return false, failure }); !errors.Is(err, failure) {
				t.Fatal(err)
			}
			if err := repo.Storer.RemoveReference(name); err != nil {
				t.Fatal(err)
			}
			if err := finish(pass); (err != nil) != relied {
				t.Fatalf("relied=%v: the end of the pass returned %v", relied, err)
			}
		}
	})
	t.Run("overlapping observation", func(t *testing.T) {
		repo, h, name, _ := observationFixture(t)
		pass, _ := withNativePass(context.Background())
		value, err := ObserveNativeRead(pass, repo, func(view *gogit.Repository) (string, error) {
			value, err := observedBlob(pass, view, h)
			if err != nil {
				return "", err
			}
			if err := repo.Storer.RemoveReference(name); err != nil {
				return "", err
			}
			if err := fenceNativePass(pass); !errors.Is(err, ErrNativeReferencesChanged) {
				return "", fmt.Errorf("fence missed the change: %w", err)
			}
			return value, nil
		})
		if err == nil || value != "" {
			t.Fatal("an observation that overlapped a failed fence vouched for its evidence", value, err)
		}
	})
}

// The pass fences everything it has read before each of its own Git writes,
// and its later observations see the write.
func TestNativePassFencesBeforeItsOwnWrite(t *testing.T) {
	t.Parallel()
	t.Run("own write", func(t *testing.T) {
		repo, h, _, _ := observationFixture(t)
		ctx, counts := nativeFenceCounts(context.Background())
		pass, finish := withNativePass(ctx)
		if value, err := observedBlob(pass, repo, h); err != nil || value != "original" {
			t.Fatal(value, err)
		}
		written := plumbing.ReferenceName("refs/tide/observation/written")
		if err := writeNative(pass, repo, func() error { return repo.Storer.SetReference(plumbing.NewHashReference(written, h)) }); err != nil {
			t.Fatal(err)
		}
		seen, err := ObserveNativeRead(pass, repo, func(view *gogit.Repository) (bool, error) {
			_, err := view.Reference(written, false)
			return err == nil, nil
		})
		if err != nil || !seen {
			t.Fatal("a later observation in the pass missed the pass's own write", err)
		}
		if err := finish(pass); err != nil {
			t.Fatal(err)
		}
		if _, fences := counts(); fences != 2 {
			t.Fatalf("one write and the end of the pass fenced %d times", fences)
		}
	})
	t.Run("changed evidence before own write", func(t *testing.T) {
		repo, h, _, _ := observationFixture(t)
		pass, _ := withNativePass(context.Background())
		if value, err := observedBlob(pass, repo, h); err != nil || value != "original" {
			t.Fatal(value, err)
		}
		if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/other-writer", h)); err != nil {
			t.Fatal(err)
		}
		ran := false
		err := writeNative(pass, repo, func() error { ran = true; return nil })
		if !errors.Is(err, ErrNativeReferencesChanged) || ran {
			t.Fatal("a write ran on evidence the pass could not fence", err, ran)
		}
	})
}

// A guard's verification and every API write the pass sends wait for a fence
// of what the pass has read: changed evidence fails the guard, and a write
// never reaches the API on evidence no fence has checked.
func TestNativePassFencesGuardsAndAPIWrites(t *testing.T) {
	t.Parallel()
	t.Run("guard verification", func(t *testing.T) {
		repo, h, name, _ := observationFixture(t)
		pass, _ := withNativePass(WithReadSession(context.Background()))
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "t", Namespace: "ns", UID: "task-uid", ResourceVersion: "1"}}
		_, err := ReuseVerifiedInput(pass, repo, "executor", []any{task}, func() error { return nil }, func() (string, error) {
			value, err := observedBlob(pass, repo, h)
			if err != nil {
				return "", err
			}
			return value, repo.Storer.RemoveReference(name)
		})
		if !errors.Is(err, ErrNativeReferencesChanged) {
			t.Fatalf("a guard vouched for evidence that changed under it: %v", err)
		}
	})
	t.Run("reused guard", func(t *testing.T) {
		repo, h, name, _ := observationFixture(t)
		pass, _ := withNativePass(WithReadSession(context.Background()))
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "t", Namespace: "ns", UID: "task-uid", ResourceVersion: "1"}}
		guard := func() error {
			_, err := ReuseVerifiedInput(pass, repo, "executor", []any{task}, func() error { return nil }, func() (string, error) { return observedBlob(pass, repo, h) })
			return err
		}
		if err := guard(); err != nil {
			t.Fatal(err)
		}
		if err := repo.Storer.RemoveReference(name); err != nil {
			t.Fatal(err)
		}
		if err := guard(); err != nil {
			t.Fatal(err)
		}
		if err := fenceNativePass(pass); !errors.Is(err, ErrNativeReferencesChanged) {
			t.Fatalf("a write after a reused guard went out unfenced: %v", err)
		}
	})
	t.Run("API write", func(t *testing.T) {
		repo, h, name, _ := observationFixture(t)
		api, rt := newReadSessionAPI()
		pass, _ := withNativePass(WithReadSession(context.Background()))
		if _, err := observedBlob(pass, repo, h); err != nil {
			t.Fatal(err)
		}
		sessionRequest(t, pass, rt, http.MethodGet, sessionTasks)
		if err := repo.Storer.RemoveReference(name); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(pass, http.MethodPatch, "https://api.test"+sessionTasks+"/t", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rt.RoundTrip(req); !errors.Is(err, ErrNativeReferencesChanged) {
			t.Fatalf("an API write went out on unfenced evidence: %v", err)
		}
		if api.calls[http.MethodPatch+" "+sessionTasks+"/t"] != 0 {
			t.Fatal("the unfenced write reached the API")
		}
	})
}
