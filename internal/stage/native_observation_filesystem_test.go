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
	"os"
	"path/filepath"
	"testing"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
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
