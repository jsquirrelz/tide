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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
)

type settlementNoPrefetchStore struct {
	storage.Storer
	fs     billy.Filesystem
	called bool
}

func (s *settlementNoPrefetchStore) Filesystem() billy.Filesystem { return s.fs }
func (s *settlementNoPrefetchStore) IterReferences() (storer.ReferenceIter, error) {
	s.called = true
	return nil, errors.New("unbounded reference iterator used")
}

func TestTaskSettlementReferenceScanAvoidsPrefetch(t *testing.T) {
	t.Parallel()
	repo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	store := &settlementNoPrefetchStore{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
	repo.Storer = store
	refs, err := scanTaskSettlementReferences(context.Background(), repo, 4)
	if err != nil || store.called || len(refs) != 0 {
		t.Fatal("scan invoked unbounded reference storage", err)
	}
}

func TestTaskSettlementNativeReferenceScan(t *testing.T) {
	t.Parallel()
	testTaskSettlementNativeReferenceScan(t, taskSettlementReferencePrefix)
}

func TestTaskCheckSettlementNativeReferenceScan(t *testing.T) {
	t.Parallel()
	testTaskSettlementNativeReferenceScan(t, taskCheckSettlementReferencePrefix)
}

func TestTaskCheckSettlementOwnerNativeReferenceScan(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"loose", "packed", "loose overrides packed", "owner bound", "missing loose owner", "unrelated symlink", "owner symlink", "receipt symlink", "invalid slot", "invalid owner", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			repo, err := gogit.PlainInit(dir, true)
			if err != nil {
				t.Fatal(err)
			}
			owner, slot, hash := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 40)
			prefix := taskCheckSettlementReferencePrefix
			name := prefix + owner + "/" + slot
			put := func(name, contents string) {
				t.Helper()
				full := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// Two other owners exceed the selected Task's one-receipt bound.
			// Their history must never occupy its slots or invoke prefetch.
			other := prefix + strings.Repeat("d", 64) + "/" + slot
			another := prefix + strings.Repeat("e", 64) + "/" + slot
			workCtx := context.Background()
			wantError := false
			switch mode {
			case "packed", "missing loose owner", "loose overrides packed":
				put("packed-refs", hash+" "+name+"\n"+hash+" "+other+"\n"+hash+" "+another+"\n")
				if mode == "loose overrides packed" {
					put(name, strings.Repeat("f", 40)+"\n")
					hash = strings.Repeat("f", 40)
				}
			default:
				put(name, hash+"\n")
				put(other, hash+"\n")
				put(another, hash+"\n")
			}
			switch mode {
			case "owner bound":
				put(prefix+owner+"/"+strings.Repeat("f", 64), hash+"\n")
				wantError = true
			case "unrelated symlink", "owner symlink":
				directory := strings.Repeat("d", 64)
				if mode == "owner symlink" {
					directory, wantError = owner, true
				}
				original := filepath.Join(dir, prefix, directory)
				if err := os.Rename(original, original+"-retained"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(original+"-retained", original); err != nil {
					t.Fatal(err)
				}
			case "receipt symlink":
				full := filepath.Join(dir, name)
				if err := os.Rename(full, filepath.Join(dir, "retained")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(dir, "retained"), full); err != nil {
					t.Fatal(err)
				}
				wantError = true
			case "invalid slot":
				put(prefix+owner+"/invalid", hash+"\n")
				wantError = true
			case "invalid owner":
				owner, wantError = "../other", true
			case "cancelled":
				var cancel context.CancelFunc
				workCtx, cancel = context.WithCancel(workCtx)
				cancel()
				wantError = true
			}
			store := &settlementNoPrefetchStore{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
			repo.Storer = store
			refs, err := scanSettlementOwnerReferences(workCtx, repo, 1, prefix, owner)
			if store.called {
				t.Fatal("owner history invoked unbounded Git reference prefetch")
			}
			if wantError {
				if err == nil || refs != nil {
					t.Fatal("ambiguous owner scan returned partial history", refs, err)
				}
			} else if err != nil || len(refs) != 1 || refs[plumbing.ReferenceName(name)].String() != hash {
				t.Fatal("owner history lost its exact receipt or included other Tasks", refs, err)
			}
		})
	}
}

func TestVerificationLoopTaskInputNativeReferenceScan(t *testing.T) {
	t.Parallel()
	testTaskSettlementNativeReferenceScan(t, verificationLoopTaskInputPrefix)
}

func testTaskSettlementNativeReferenceScan(t *testing.T, prefix string) {
	t.Helper()
	for _, scenario := range []string{"loose", "packed", "blank packed lines", "loose overrides packed", "peeled tag", "receipt limit", "symbolic loose", "symlink file", "symlink directory", "oversized loose", "duplicate packed", "long packed line", "packed byte bound", "packed line bound", "malformed packed", "orphan peeled", "commondir", "reftable", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			repo, err := gogit.PlainInit(dir, true)
			if err != nil {
				t.Fatal(err)
			}
			owner := strings.Repeat("a", 64)
			slotLength := 64
			if prefix == verificationLoopTaskInputPrefix {
				slotLength = 40
			}
			attempt := strings.Repeat("b", slotLength)
			name := prefix + owner + "/" + attempt
			hash := strings.Repeat("c", 40)
			packed := hash + " " + name + "\n"
			limit := 4
			workCtx := context.Background()
			put := func(name, value string) {
				t.Helper()
				full := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "loose":
				put(name, hash+"\n")
			case "packed":
				put("packed-refs", "# pack-refs with: peeled fully-peeled sorted\n"+packed)
			case "blank packed lines":
				put("packed-refs", "\n# header\n\n"+packed+"\n")
			case "loose overrides packed":
				put("packed-refs", strings.Repeat("d", 40)+" "+name+"\n")
				put(name, hash+"\n")
			case "peeled tag":
				put("packed-refs", hash+" refs/tags/release\n^"+hash+"\n"+packed)
			case "receipt limit":
				limit = 1
				put(name, hash+"\n")
				put(prefix+owner+"/"+strings.Repeat("d", slotLength), hash+"\n")
			case "symbolic loose":
				put(name, "ref: HEAD\n")
			case "symlink file":
				put("target", hash+"\n")
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			case "symlink directory":
				if err := os.MkdirAll(filepath.Join(dir, "target"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(dir, "refs/tide"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, strings.TrimSuffix(prefix, "/"))); err != nil {
					t.Fatal(err)
				}
			case "oversized loose":
				put(name, strings.Repeat("c", 42))
			case "duplicate packed":
				put("packed-refs", packed+packed)
			case "long packed line":
				put("packed-refs", "#"+strings.Repeat("x", taskSettlementPackedLineBytes)+"\n")
			case "packed byte bound":
				put("packed-refs", strings.Repeat("#", taskSettlementPackedBytes+1))
			case "packed line bound":
				put("packed-refs", strings.Repeat("#\n", taskSettlementReferenceScanMax+1))
			case "malformed packed":
				put("packed-refs", "not a hash\n")
			case "orphan peeled":
				put("packed-refs", "^"+hash+"\n")
			case "commondir", "reftable":
				put(scenario, "unsupported")
			case "cancelled":
				var cancel context.CancelFunc
				workCtx, cancel = context.WithCancel(workCtx)
				cancel()
			}
			refs, err := scanSettlementReferences(workCtx, repo, limit, prefix)
			valid := scenario == "loose" || scenario == "packed" || scenario == "blank packed lines" || scenario == "loose overrides packed" || scenario == "peeled tag"
			if !valid {
				if err == nil || refs != nil {
					t.Fatal("unsafe reference scan accepted", err)
				}
				return
			}
			if err != nil || len(refs) != 1 || refs[plumbing.ReferenceName(name)].String() != hash {
				t.Fatal("reference inventory differs from Git semantics", refs, err)
			}
			actual, err := repo.Reference(plumbing.ReferenceName(name), false)
			if err != nil || actual.Hash() != refs[plumbing.ReferenceName(name)] {
				t.Fatal("bounded scan disagrees with Git", err)
			}
		})
	}
}

// A scan reuses a listing or reference file the native disk remembers only
// while its stamp is unchanged: rewrites in place, added receipts and a
// rewritten packed-refs are all seen.
func TestTaskSettlementReferenceScanNeverServesStaleReferences(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	disk := nativeDiskOf(repo.Storer)
	if disk == nil {
		t.Fatal("the fixture repository has no native disk")
	}
	disk.settle = 0
	prefix, owner := taskSettlementReferencePrefix, strings.Repeat("a", 64)
	loose, packed, added := prefix+owner+"/"+strings.Repeat("b", 64), prefix+owner+"/"+strings.Repeat("c", 64), prefix+owner+"/"+strings.Repeat("d", 64)
	first, second := strings.Repeat("1", 40), strings.Repeat("2", 40)
	put := func(name, value string) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan := func(want map[string]string) {
		t.Helper()
		refs, err := scanSettlementOwnerReferences(context.Background(), repo, 4, prefix, owner)
		if err != nil || len(refs) != len(want) {
			t.Fatal("scan differs", refs, err)
		}
		for name, hash := range want {
			if refs[plumbing.ReferenceName(name)].String() != hash {
				t.Fatal("scan served a stale reference", name, refs)
			}
		}
	}
	put(loose, first+"\n")
	put("packed-refs", first+" "+packed+"\n")
	time.Sleep(20 * time.Millisecond)
	scan(map[string]string{loose: first, packed: first})
	if _, ok := disk.files[loose]; !ok {
		t.Fatal("a settled receipt was not remembered")
	}
	if _, ok := disk.files[prefix+owner]; !ok {
		t.Fatal("a settled receipt directory was not remembered")
	}
	scan(map[string]string{loose: first, packed: first})
	put(loose, second+"\n")
	put("packed-refs", second+" "+packed+"\n")
	scan(map[string]string{loose: second, packed: second})
	time.Sleep(20 * time.Millisecond)
	scan(map[string]string{loose: second, packed: second})
	put(added, first+"\n")
	scan(map[string]string{loose: second, packed: second, added: first})
}

func TestTaskSettlementNativeDirectoryBound(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(dir, taskSettlementReferencePrefix)
	if err := os.MkdirAll(parent, 0700); err != nil {
		t.Fatal(err)
	}
	// A small bound proves the same boundary as taskSettlementReferenceScanMax
	// without creating its sixteen thousand directories.
	const bound = 64
	for n := range bound {
		if err := os.Mkdir(filepath.Join(parent, fmt.Sprintf("%064x", n)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if refs, err := scanSettlementOwnerReferencesWithin(context.Background(), repo, 4, taskSettlementReferencePrefix, "", bound); err != nil || len(refs) != 0 {
		t.Fatal("directory scan rejected an inventory at its bound", refs, err)
	}
	if err := os.Mkdir(filepath.Join(parent, fmt.Sprintf("%064x", bound)), 0700); err != nil {
		t.Fatal(err)
	}
	if refs, err := scanSettlementOwnerReferencesWithin(context.Background(), repo, 4, taskSettlementReferencePrefix, "", bound); err == nil || !strings.Contains(err.Error(), "directory scan exceeds bound") || refs != nil {
		t.Fatal("directory scan did not reject the oversized inventory at its bound", err)
	}
}
