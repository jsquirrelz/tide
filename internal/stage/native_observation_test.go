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
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

type catalogReadCounter struct {
	storage.Storer
	fs    billy.Filesystem
	scans int
}

func (s *catalogReadCounter) Filesystem() billy.Filesystem { return s.fs }
func (s *catalogReadCounter) IterReferences() (storer.ReferenceIter, error) {
	s.scans++
	return s.Storer.IterReferences()
}

func TestNativeStageAcceptanceObservationBoundsCatalogScans(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, writer := stageAcceptanceFixture(t)
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal(err)
	}
	count := &catalogReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
	view := *repo
	view.Storer = count
	if _, _, err := VerifyAcceptedStage(ctx, api, &view, scope); err != nil {
		t.Fatal(err)
	}
	// One initial catalog and one revalidation through the forwarding storer.
	// The final uncached filesystem fence runs independently.
	if count.scans != 2 {
		t.Fatalf("one read-only verification traversed the reference catalog %d times", count.scans)
	}
	if err := repo.Storer.RemoveReference(stageAcceptanceReference(string(scope.UID), scope.Status.VerificationExecution.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyAcceptedStage(ctx, api, &view, scope); err == nil {
		t.Fatal("a later verification reused the removed acceptance")
	}
}

func observationFixture(t *testing.T) (*gogit.Repository, plumbing.Hash, plumbing.ReferenceName, string) {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	object := &plumbing.MemoryObject{}
	object.SetType(plumbing.BlobObject)
	_, _ = object.Write([]byte("original"))
	hash, err := repo.Storer.SetEncodedObject(object)
	if err != nil {
		t.Fatal(err)
	}
	name := plumbing.ReferenceName("refs/tide/observation/original")
	if err := repo.Storer.SetReference(plumbing.NewHashReference(name, hash)); err != nil {
		t.Fatal(err)
	}
	return repo, hash, name, dir
}
func observedBlob(ctx context.Context, repo *gogit.Repository, h plumbing.Hash) (string, error) {
	return ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (string, error) {
		obj, err := view.Storer.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			return "", err
		}
		raw, err := readObservedObject(obj)
		return string(raw), err
	})
}
func overwriteObservedBlob(t *testing.T, dir string, h plumbing.Hash) {
	t.Helper()
	path := filepath.Join(dir, "objects", h.String()[:2], h.String()[2:])
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zlib.NewWriter(f)
	if _, err := fmt.Fprintf(z, "blob %d%c%s", len("tampered"), 0, "tampered"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// nativeEvidenceChanges are the changes to retained native evidence an
// observation, or a native pass, must refuse to vouch for.
var nativeEvidenceChanges = []struct {
	name   string
	change func(*testing.T, *gogit.Repository, plumbing.Hash, plumbing.ReferenceName, string)
}{
	{"removed reference", func(t *testing.T, r *gogit.Repository, h plumbing.Hash, n plumbing.ReferenceName, d string) {
		if err := r.Storer.RemoveReference(n); err != nil {
			t.Fatal(err)
		}
	}},
	{"moved reference", func(t *testing.T, r *gogit.Repository, h plumbing.Hash, n plumbing.ReferenceName, d string) {
		if err := r.Storer.SetReference(plumbing.NewHashReference(n, plumbing.NewHash("1111111111111111111111111111111111111111"))); err != nil {
			t.Fatal(err)
		}
	}},
	{"added reference", func(t *testing.T, r *gogit.Repository, h plumbing.Hash, n plumbing.ReferenceName, d string) {
		if err := r.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/new", h)); err != nil {
			t.Fatal(err)
		}
	}},
	{"removed object", func(t *testing.T, r *gogit.Repository, h plumbing.Hash, n plumbing.ReferenceName, d string) {
		if err := os.Remove(filepath.Join(d, "objects", h.String()[:2], h.String()[2:])); err != nil {
			t.Fatal(err)
		}
	}},
	{"same hash object tamper", func(t *testing.T, r *gogit.Repository, h plumbing.Hash, n plumbing.ReferenceName, d string) {
		overwriteObservedBlob(t, d, h)
	}},
}

// settleNativeDisk makes the native disk of repo trust every stamp already in
// the past and waits until the fixture's files are, then primes its caches
// with one observation, so later reads are served from them wherever they may
// be.
func settleNativeDisk(t *testing.T, repo *gogit.Repository, h plumbing.Hash) *nativeDisk {
	t.Helper()
	disk := nativeDiskOf(repo.Storer)
	if disk == nil {
		t.Fatal("the fixture repository has no native disk")
	}
	disk.settle = 0
	time.Sleep(20 * time.Millisecond)
	if value, err := observedBlob(context.Background(), repo, h); err != nil || value != "original" {
		t.Fatal(value, err)
	}
	if _, ok := disk.object(h); !ok {
		t.Fatal("a settled loose object was not cached")
	}
	return disk
}

func TestNativeObservationFencesChangesDuringRead(t *testing.T) {
	t.Parallel()
	for _, test := range nativeEvidenceChanges {
		for _, settled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/settled=%v", test.name, settled), func(t *testing.T) {
				t.Parallel()
				repo, h, name, dir := observationFixture(t)
				if settled {
					settleNativeDisk(t, repo, h)
				}
				result, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (string, error) {
					obj, err := view.Storer.EncodedObject(plumbing.BlobObject, h)
					if err != nil {
						return "", err
					}
					if _, err := readObservedObject(obj); err != nil {
						return "", err
					}
					test.change(t, repo, h, name, dir)
					if _, err := view.Storer.EncodedObject(plumbing.BlobObject, h); err != nil {
						return "", err
					}
					return "validated", nil
				})
				if err == nil || result != "" {
					t.Fatal("changed evidence escaped final observation fence", err, result)
				}
			})
		}
	}
}

// A07-merge: a sibling's settlement rewrote native objects while an accepted
// Task's proof was observed, and the plain failure revoked its acceptance. A
// change between a read and the observation's fence is a read race: the next
// observation reads the current bytes and validates them, so callers poll
// instead of concluding anything from it.
func TestNativeObservationObjectChangeIsAReadRace(t *testing.T) {
	repo, h, _, dir := observationFixture(t)
	_, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (string, error) {
		obj, err := view.Storer.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			return "", err
		}
		if _, err := readObservedObject(obj); err != nil {
			return "", err
		}
		overwriteObservedBlob(t, dir, h)
		return "validated", nil
	})
	if o, ok := OutcomeOf(err); !ok || o.Reason != "ObservationChanged" || !errors.Is(err, ErrObservationChanged) {
		t.Fatalf("an object changed during observation is not a read race: %v", err)
	}
	resized := &plumbing.MemoryObject{}
	resized.SetType(plumbing.BlobObject)
	if _, err := resized.Write([]byte("short")); err != nil {
		t.Fatal(err)
	}
	resized.SetSize(64)
	if _, err := readObservedObject(resized); !errors.Is(err, ErrObservationChanged) {
		t.Fatalf("an object resized during observation is not a read race: %v", err)
	}
}

func TestNativeObservationDoesNotSurviveItsBoundary(t *testing.T) {
	t.Parallel()
	for _, settled := range []bool{false, true} {
		t.Run(fmt.Sprintf("settled=%v", settled), func(t *testing.T) {
			t.Parallel()
			testNativeObservationDoesNotSurviveItsBoundary(t, settled)
		})
	}
}

func testNativeObservationDoesNotSurviveItsBoundary(t *testing.T, settled bool) {
	repo, h, name, dir := observationFixture(t)
	if settled {
		settleNativeDisk(t, repo, h)
	}
	ctx := context.Background()
	var escaped *gogit.Repository
	result, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (string, error) { escaped = view; return observedBlob(ctx, view, h) })
	if err != nil || result != "original" {
		t.Fatal(result, err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	if _, err := escaped.Reference(name, false); err == nil {
		t.Fatal("escaped observation retained its old reference")
	}
	overwriteObservedBlob(t, dir, h)
	if value, err := observedBlob(ctx, repo, h); err == nil || value != "" {
		t.Fatal("shared context concealed changed object", value, err)
	}
}
func TestNativeObservationCancellationFencesResult(t *testing.T) {
	t.Parallel()
	repo, h, _, _ := observationFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	value, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (string, error) {
		obj, err := view.Storer.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			return "", err
		}
		cancel()
		raw, err := readObservedObject(obj)
		return string(raw), err
	})
	if err == nil || value != "" {
		t.Fatal("cancelled observation returned a proof", value, err)
	}
}

func TestNativeObservationInputReusePreservesValidationContext(t *testing.T) {
	t.Parallel()
	_, repo, _, scopes := nestedOutcomeFixture(t, true)
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scopes[1].Name, UID: string(scopes[1].UID)}
	ref := scopes[1].Status.VerificationExecution.Input
	for _, test := range []struct {
		name    string
		context func(context.Context) context.Context
	}{
		{"cancelled nested read", func(ctx context.Context) context.Context {
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			return cancelled
		}},
		{"cyclic path", func(ctx context.Context) context.Context {
			return context.WithValue(ctx, acceptancePathKey{}, []string{string(scopes[3].UID)})
		}},
		{"excessive depth", func(ctx context.Context) context.Context {
			return context.WithValue(ctx, acceptancePathKey{}, []string{"a", "b", "c", "d"})
		}},
		{"independent conflicting observation", func(context.Context) context.Context {
			ctx, reads := withAcceptanceReads(context.Background())
			reads.tasks[string(scopes[3].UID)] = tidev1.StageArtifactRef{SourceUID: string(scopes[3].UID)}
			return ctx
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, _ := withAcceptanceReads(context.Background())
			_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
				if _, err := ReadOutcomeCheckInputArtifact(ctx, view, owner, ref); err != nil {
					return false, err
				}
				if input, err := ReadOutcomeCheckInputArtifact(test.context(ctx), view, owner, ref); err == nil || input != nil {
					t.Fatal("reused input bypassed validation context", err)
				}
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	ctx, _ := withAcceptanceReads(context.Background())
	_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		original, err := ReadOutcomeCheckInputArtifact(ctx, view, owner, ref)
		if err != nil {
			return false, err
		}
		want := original.Caps.Iterations
		original.Caps.Iterations++
		original.Subject.Children[0].Binding.ChildKey = "mutated"
		fresh, err := ReadOutcomeCheckInputArtifact(ctx, view, owner, ref)
		if err != nil {
			return false, err
		}
		if fresh.Caps.Iterations != want || fresh.Subject.Children[0].Binding.ChildKey == "mutated" {
			t.Fatal("returned input aliases the retained proof")
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type nativeAcceptanceReadCounter struct {
	storage.Storer
	state *nativeObservation
	fs    billy.Filesystem
	reads int
}

func (s *nativeAcceptanceReadCounter) Filesystem() billy.Filesystem { return s.fs }
func (s *nativeAcceptanceReadCounter) nativeObjectObservation() *nativeObservation {
	return s.state
}
func (s *nativeAcceptanceReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	s.reads++
	return s.Storer.EncodedObject(kind, hash)
}

// Count validation traversal through the active view, including buffered-object
// hits. The separate uncached boundary proof is excluded. Repeated complete
// receipt reads must not repeatedly traverse their already-validated subtree.
func TestNativeObservationAcceptanceReuseLimitsTraversal(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{kindStage, kindTask} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			var repo *gogit.Repository
			var read func(context.Context, *gogit.Repository) (*tidev1.StageArtifactRef, string, error)
			var reference plumbing.ReferenceName
			if kind == kindStage {
				_, r, _, scopes := nestedOutcomeFixture(t, true)
				repo = r
				s := scopes[1]
				owner := tidev1.ScopeRef{Kind: kindStage, Name: s.Name, UID: string(s.UID)}
				id := s.Status.VerificationExecution.ID
				reference = stageAcceptanceReference(owner.UID, id)
				read = func(ctx context.Context, view *gogit.Repository) (*tidev1.StageArtifactRef, string, error) {
					ref, record, err := ReadStageAcceptance(ctx, view, s.Namespace, s.Spec.ProjectRef, owner, id)
					if err != nil {
						return nil, "", err
					}
					job := record.Execution.JobUID
					record.Execution.JobUID = "mutated returned record"
					return ref, job, nil
				}
			} else {
				_, r, p, _, tasks := outcomeSubjectFixture(t)
				repo = r
				task := tasks[0]
				owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
				id := task.Status.StageExecution.ID
				reference = taskAcceptanceReference(owner.UID, id)
				read = func(ctx context.Context, view *gogit.Repository) (*tidev1.StageArtifactRef, string, error) {
					ref, record, err := ReadTaskAcceptance(ctx, view, task.Namespace, tidev1.ScopeRef{Kind: kindProject, Name: p.Name, UID: string(p.UID)}, owner, id)
					if err != nil {
						return nil, "", err
					}
					job := record.Execution.JobUID
					record.Execution.JobUID = "mutated returned record"
					return ref, job, nil
				}
			}
			ctx, _ := withAcceptanceReads(context.Background())
			for range 2 {
				_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
					counter := &nativeAcceptanceReadCounter{Storer: view.Storer, state: view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation(), fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
					counted := *view
					counted.Storer = counter
					ref, job, err := read(ctx, &counted)
					if err != nil {
						return false, err
					}
					first := counter.reads
					counter.reads = 0
					again, freshJob, err := read(ctx, &counted)
					if err != nil || *ref != *again || job != freshJob || first <= 8 {
						t.Fatal("receipt proof missing, shared or not freshly observed", first, err)
					}
					t.Logf("first receipt traversal %d; repeated traversal %d", first, counter.reads)
					if counter.reads > 8 {
						t.Errorf("repeated validated receipt traversal exceeds budget: %d > 8", counter.reads)
					}
					return true, nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			retained, err := repo.Reference(reference, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.Storer.RemoveReference(reference); err != nil {
				t.Fatal(err)
			}
			if _, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
				_, _, err := read(ctx, view)
				return err == nil, err
			}); err == nil {
				t.Fatal("prior observation concealed missing native acceptance")
			}
			if err := repo.Storer.SetReference(retained); err != nil {
				t.Fatal(err)
			}
			if _, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
				_, _, err := read(ctx, view)
				return err == nil, err
			}); err != nil {
				t.Fatal("restored acceptance failed fresh authentication", err)
			}
		})
	}
}

// A complete historical output or settlement read needs one receipt inventory.
// Discarding the input reader's derived context fragments the same observation
// into independent traversals and prevents bounded descendant proof reuse.
func TestNativeObservationOutcomeReadsShareReceiptInventory(t *testing.T) {
	t.Parallel()
	api, repo, _, scopes := nestedOutcomeFixture(t, true)
	scope := scopes[0]
	acceptSyntheticNestedStage(t, api, repo, scope, syntheticNestedRuntime())
	for _, kind := range []string{"output", "settlement"} {
		t.Run(kind, func(t *testing.T) {
			for range 2 {
				_, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (bool, error) {
					state := view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
					counter := &nativeAcceptanceReadCounter{Storer: view.Storer, state: state, fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
					counted := *view
					counted.Storer = counter
					if kind == "output" {
						if _, err := ReadOutcomeOutput(context.Background(), &counted, scope, *scope.Status.VerificationExecution.Output); err != nil {
							return false, err
						}
					} else {
						if _, _, err := ReadOutcomeExecutionSettlement(context.Background(), &counted, scope); err != nil {
							return false, err
						}
					}
					inventories := make(map[*acceptanceReads]bool)
					for key := range state.inputs {
						inventories[key.reads] = true
					}
					for key := range state.acceptances {
						inventories[key.reads] = true
					}
					t.Logf("%s receipt inventories %d; validation traversal %d", kind, len(inventories), counter.reads)
					if len(inventories) != 1 || len(state.acceptances) == 0 || counter.reads == 0 {
						t.Errorf("one historical read fragmented its receipt inventory: %d", len(inventories))
					}
					return true, nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// A plain object counter outside any observation. Filesystem passes through, so
// a bounded observation's uncached boundary proof bypasses it.
type nativeObjectReadCounter struct {
	storage.Storer
	fs    billy.Filesystem
	reads int
}

func (s *nativeObjectReadCounter) Filesystem() billy.Filesystem { return s.fs }
func (s *nativeObjectReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	s.reads++
	return s.Storer.EncodedObject(kind, hash)
}

// Dispatch history authenticates every accepted descendant of each outcome
// receipt. A caller outside an observation, such as the dashboard's budget
// attribution, must get the same bounded reuse as one inside it: repeated
// subtree validation exhausted the dashboard's ten-second deadline (A08).
func TestReadSettledDispatchesSharesOneNativeObservation(t *testing.T) {
	t.Parallel()
	api, repo, project, scopes := nestedOutcomeFixture(t, true)
	acceptSyntheticNestedStage(t, api, repo, scopes[0], syntheticNestedRuntime())
	ctx := context.Background()
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	read := func(observe bool) ([]SettledDispatch, int) {
		counter := &nativeObjectReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
		view := *repo
		view.Storer = counter
		history := func(r *gogit.Repository) ([]SettledDispatch, error) {
			return ReadSettledDispatches(ctx, r, project.Namespace, ref, taskSettlementInventoryMax)
		}
		var rows []SettledDispatch
		var err error
		if observe {
			rows, err = ObserveNativeRead(ctx, &view, history)
		} else {
			rows, err = history(&view)
		}
		if err != nil {
			t.Fatal(err)
		}
		return rows, counter.reads
	}
	direct, directReads := read(false)
	observed, observedReads := read(true)
	if len(direct) == 0 || !reflect.DeepEqual(direct, observed) {
		t.Fatalf("direct history %+v differs from observed history %+v", direct, observed)
	}
	if directReads > observedReads {
		t.Fatalf("direct history read %d objects; one bounded observation reads %d", directReads, observedReads)
	}
}

func TestNativeObservationAcceptanceReusePreservesValidationContext(t *testing.T) {
	t.Parallel()
	_, repo, _, scopes := nestedOutcomeFixture(t, true)
	s := scopes[1]
	owner := tidev1.ScopeRef{Kind: kindStage, Name: s.Name, UID: string(s.UID)}
	id := s.Status.VerificationExecution.ID
	grandchild := string(scopes[3].UID)
	for _, scenario := range []string{"cancelled", "cyclic descendant", "excessive depth", "independent conflicting inventory", "changed descendant receipt"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, reads := withAcceptanceReads(context.Background())
			_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
				if _, _, err := ReadStageAcceptance(ctx, view, s.Namespace, s.Spec.ProjectRef, owner, id); err != nil {
					return false, err
				}
				changed := ctx
				switch scenario {
				case "cancelled":
					var cancel context.CancelFunc
					changed, cancel = context.WithCancel(ctx)
					cancel()
				case "cyclic descendant":
					changed = context.WithValue(ctx, acceptancePathKey{}, []string{grandchild})
				case "excessive depth":
					changed = context.WithValue(ctx, acceptancePathKey{}, []string{"a", "b", "c"})
				case "independent conflicting inventory":
					var other *acceptanceReads
					changed, other = withAcceptanceReads(context.Background())
					other.tasks[grandchild] = tidev1.StageArtifactRef{SourceUID: grandchild}
				case "changed descendant receipt":
					reads.owners[grandchild] = tidev1.StageArtifactRef{SourceUID: grandchild, Commit: "conflicting receipt"}
				}
				if ref, record, err := ReadStageAcceptance(changed, view, s.Namespace, s.Spec.ProjectRef, owner, id); err == nil || ref != nil || record != nil {
					t.Fatal("reused acceptance bypassed validation context", err)
				}
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	ctx, _ := withAcceptanceReads(context.Background())
	if accepted, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		if _, _, err := ReadStageAcceptance(ctx, view, s.Namespace, s.Spec.ProjectRef, owner, id); err != nil {
			return false, err
		}
		if err := repo.Storer.RemoveReference(stageAcceptanceReference(owner.UID, id)); err != nil {
			return false, err
		}
		_, _, err := ReadStageAcceptance(ctx, view, s.Namespace, s.Spec.ProjectRef, owner, id)
		return err == nil, err
	}); err == nil || accepted {
		t.Fatal("cached acceptance escaped the final native reference fence", err)
	}
}

func TestNativeObservationAcceptanceReuseFallsBackAtBounds(t *testing.T) {
	t.Parallel()
	_, repo, _, scopes := nestedOutcomeFixture(t)
	s := scopes[2]
	owner := tidev1.ScopeRef{Kind: kindStage, Name: s.Name, UID: string(s.UID)}
	id := s.Status.VerificationExecution.ID
	for _, bound := range []string{"bytes", "memo entries"} {
		t.Run(bound, func(t *testing.T) {
			ctx, _ := withAcceptanceReads(context.Background())
			_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
				state := view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
				if bound == "bytes" {
					state.bytes = nativeObservationByteLimit
				} else {
					for n := range nativeObservationObjectLimit {
						state.inputs[nativeInputObservationKey{owner: tidev1.ScopeRef{UID: fmt.Sprint(n)}}] = nil
					}
				}
				counter := &nativeAcceptanceReadCounter{Storer: view.Storer, state: state, fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
				counted := *view
				counted.Storer = counter
				for range 2 {
					counter.reads = 0
					if _, _, err := ReadStageAcceptance(ctx, &counted, s.Namespace, s.Spec.ProjectRef, owner, id); err != nil {
						return false, err
					}
					if counter.reads <= 8 {
						t.Fatal("exhausted proof bound skipped original receipt validation", counter.reads)
					}
				}
				return true, nil
			})
			if err != nil {
				t.Fatal("proof bound prevented original unbuffered authentication", err)
			}
		})
	}
}

func TestNativeObservationFallsBackWhenReferenceInventoryExceedsBound(t *testing.T) {
	t.Parallel()
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n <= nativeObservationReferenceLimit; n++ {
		name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/observation/%d", n))
		if err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash("1111111111111111111111111111111111111111"))); err != nil {
			t.Fatal(err)
		}
	}
	name := plumbing.ReferenceName("refs/tide/observation/0")
	value, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (bool, error) {
		if err := repo.Storer.RemoveReference(name); err != nil {
			return false, err
		}
		if _, err := view.Reference(name, false); err == nil {
			t.Fatal("oversized inventory retained a stale reference")
		}
		return true, nil
	})
	if err != nil || !value {
		t.Fatal("bounded observation rejected original unbuffered read", value, err)
	}
}

type observationReadCounter struct {
	storage.Storer
	reads int
}

func (s *observationReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	s.reads++
	return s.Storer.EncodedObject(kind, hash)
}
func TestNativeObservationDoesNotRetainOversizedObjects(t *testing.T) {
	t.Parallel()
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	raw := bytes.Repeat([]byte("x"), nativeObservationObjectByteLimit+1)
	object := &plumbing.MemoryObject{}
	object.SetType(plumbing.BlobObject)
	_, _ = object.Write(raw)
	hash, err := repo.Storer.SetEncodedObject(object)
	if err != nil {
		t.Fatal(err)
	}
	counter := &observationReadCounter{Storer: repo.Storer}
	repo.Storer = counter
	_, err = ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (bool, error) {
		for range 2 {
			object, err := view.Storer.EncodedObject(plumbing.BlobObject, hash)
			if err != nil {
				return false, err
			}
			reader, err := object.Reader()
			if err != nil {
				return false, err
			}
			got, err := io.ReadAll(reader)
			closeErr := reader.Close()
			if err != nil {
				return false, err
			}
			if closeErr != nil {
				return false, closeErr
			}
			if !bytes.Equal(got, raw) {
				t.Fatal("unbuffered object lost original bytes")
			}
		}
		return true, nil
	})
	if err != nil || counter.reads != 2 {
		t.Fatal("oversized object retained or rejected", counter.reads, err)
	}
}

// Instrumentation can conceal the private observation interface while still
// forwarding its cached references. Each authority read must also inspect the
// underlying filesystem before returning a proof to that caller.
func TestNativeObservationDoesNotInheritWrappedReferences(t *testing.T) {
	t.Parallel()
	repo, _, name, _ := observationFixture(t)
	ctx := context.Background()
	outerValue, outerErr := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		wrapped := *view
		wrapped.Storer = &nestedInputReadCounter{Storer: view.Storer, fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
		if err := repo.Storer.RemoveReference(name); err != nil {
			return false, err
		}
		value, err := ObserveNativeRead(ctx, &wrapped, func(fresh *gogit.Repository) (bool, error) {
			_, err := fresh.Reference(name, false)
			return err == nil, err
		})
		if err == nil || value {
			t.Fatal("independent boundary accepted a wrapped stale reference", value, err)
		}
		return true, nil
	})
	if outerErr == nil || outerValue {
		t.Fatal("outer observation accepted deleted reference", outerValue, outerErr)
	}
}

// Immutable acceptance validation is shared by the historical receipt and the
// current membership reader inside one proof. API membership remains fresh.
func TestNativeObservationTaskProofReuse(t *testing.T) {
	t.Parallel()
	_, repo, project, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	ctx, _ := withAcceptanceReads(context.Background())
	_, record, err := ReadTaskAcceptance(ctx, repo, task.Namespace, tidev1.ScopeRef{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		state := view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
		counter := &nativeAcceptanceReadCounter{Storer: view.Storer, state: state, fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
		counted := *view
		counted.Storer = counter
		input, err := validateTaskAcceptance(ctx, &counted, record)
		if err != nil {
			return false, err
		}
		first := counter.reads
		counter.reads = 0
		goal := input.Spec.PromptPath
		input.Spec.PromptPath = "mutated returned input"
		again, err := validateTaskAcceptance(ctx, &counted, record)
		if err != nil {
			return false, err
		}
		if again.Spec.PromptPath != goal {
			t.Fatal("immutable proof returned aliased input")
		}
		t.Logf("historical Task proof traversals: first=%d repeated=%d", first, counter.reads)
		if first <= 8 || counter.reads > 8 {
			t.Errorf("duplicate immutable Task proof traversed %d objects after initial %d", counter.reads, first)
		}
		changed := *record
		changed.Verification.CheckedCommit = "1111111111111111111111111111111111111111"
		if value, err := validateTaskAcceptance(ctx, &counted, &changed); err == nil || value != nil {
			t.Fatal("changed complete receipt inherited original proof", err)
		}

		changed = *record
		changed.Execution.RequestedAt.Time = changed.Execution.RequestedAt.Add(time.Nanosecond)
		if value, err := validateTaskAcceptance(ctx, &counted, &changed); err == nil || value != nil {
			t.Fatal("lossy timestamp serialization concealed changed receipt", err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if value, err := validateTaskAcceptance(cancelled, &counted, record); err == nil || value != nil {
			t.Fatal("cancelled read inherited immutable proof", err)
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNativeObservationTaskProofStillChecksCurrentAPI(t *testing.T) {
	t.Parallel()
	api, repo, _, _, tasks := outcomeSubjectFixture(t)
	ctx, _ := withAcceptanceReads(context.Background())
	task := tasks[0]
	_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		if _, _, err := ObserveAcceptedTask(ctx, api, view, task); err != nil {
			return false, err
		}
		task.Spec.PromptPath = "changed after immutable proof"
		if err := api.Update(ctx, task); err != nil {
			return false, err
		}
		if ref, record, err := ObserveAcceptedTask(ctx, api, view, task); err == nil || ref != nil || record != nil {
			t.Fatal("cached immutable proof concealed current API change", err)
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNativeObservationTaskProofRetainsBoundaries(t *testing.T) {
	t.Parallel()
	for _, wrapped := range []bool{false, true} {
		t.Run(fmt.Sprint(wrapped), func(t *testing.T) {
			t.Parallel()
			_, repo, project, _, tasks := outcomeSubjectFixture(t)
			task := tasks[0]
			ctx, _ := withAcceptanceReads(context.Background())
			_, record, err := ReadTaskAcceptance(ctx, repo, task.Namespace, tidev1.ScopeRef{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
			if err != nil {
				t.Fatal(err)
			}
			value, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
				if _, err := validateTaskAcceptance(ctx, view, record); err != nil {
					return false, err
				}
				fs := view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
				hash := plumbing.NewHash(record.Execution.Input.Commit)
				if err := fs.Remove(filepath.Join("objects", hash.String()[:2], hash.String()[2:])); err != nil {
					return false, err
				}
				fresh := *view
				if wrapped {
					fresh.Storer = &nestedInputReadCounter{Storer: view.Storer, fs: fs}
				}
				if proof, err := ObserveNativeRead(ctx, &fresh, func(independent *gogit.Repository) (*TaskInput, error) {
					return validateTaskAcceptance(ctx, independent, record)
				}); err == nil || proof != nil {
					t.Fatal("independent observation inherited deleted immutable Task proof", err)
				}
				return true, nil
			})
			if err == nil || value {
				t.Fatal("outer final fence accepted deleted Task input", value, err)
			}
		})
	}
}

// The production current-membership caller does not receive the historical
// reader's locally derived context. Both still belong to one native proof.
func TestNativeObservationTaskProofSharesBackgroundInventory(t *testing.T) {
	t.Parallel()
	_, repo, project, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	ctx := context.Background()
	_, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		state := view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
		counter := &nativeAcceptanceReadCounter{Storer: view.Storer, state: state, fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
		counted := *view
		counted.Storer = counter
		_, record, err := ReadTaskAcceptance(ctx, &counted, task.Namespace, tidev1.ScopeRef{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
		if err != nil {
			return false, err
		}
		first := counter.reads
		counter.reads = 0
		if _, err := validateTaskAcceptance(ctx, &counted, record); err != nil {
			return false, err
		}
		t.Logf("background historical/current Task proof: first=%d repeated=%d", first, counter.reads)
		if counter.reads > 8 {
			t.Errorf("local reader context fragmented synchronous proof: %d repeated object reads", counter.reads)
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNativeObservationTaskProofReplaysDefaultInventory(t *testing.T) {
	t.Parallel()
	_, repo, project, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	ctx := context.Background()
	ref, record, err := ReadTaskAcceptance(ctx, repo, task.Namespace, tidev1.ScopeRef{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
		state := view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
		state.defaultReads.tasks[string(task.UID)] = *ref
		if _, err := validateTaskAcceptance(ctx, view, record); err != nil {
			return false, err
		}
		changed := *ref
		changed.Commit = "1111111111111111111111111111111111111111"
		state.defaultReads.tasks[string(task.UID)] = changed
		if input, err := validateTaskAcceptance(ctx, view, record); err == nil || input != nil {
			t.Fatal("shared default inventory hid a conflicting receipt", err)
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNativeObservationDefaultInventoryLifetime(t *testing.T) {
	t.Parallel()
	for _, finish := range []string{"success", "error", "panic"} {
		t.Run(finish, func(t *testing.T) {
			repo, _, _, _ := observationFixture(t)
			ctx := context.Background()
			var escaped *gogit.Repository
			var state *nativeObservation
			func() {
				defer func() {
					if v := recover(); finish == "panic" && v != "fixture panic" || finish != "panic" && v != nil {
						t.Fatal("changed panic", v)
					}
				}()
				_, _ = ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (bool, error) {
					escaped = view
					state = view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
					inherited := state.defaultReads
					for _, wrapped := range []bool{false, true} {
						fresh := *view
						if wrapped {
							fresh.Storer = &nestedInputReadCounter{Storer: view.Storer, fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
						}
						if _, err := ObserveNativeRead(ctx, &fresh, func(independent *gogit.Repository) (bool, error) {
							own := independent.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation()
							if own.defaultReads == inherited {
								t.Fatal("independent public observation inherited implicit inventory")
							}
							return true, nil
						}); err != nil {
							return false, err
						}
					}
					switch finish {
					case "error":
						return false, fmt.Errorf("fixture error")
					case "panic":
						panic("fixture panic")
					}
					return true, nil
				})
			}()
			if state == nil || state.active || state.defaultReads != nil || state.inputs != nil || state.acceptances != nil {
				t.Fatal("observation retained default inventory or proofs after exit")
			}
			if nativeAcceptanceContext(ctx, escaped).Value(acceptanceReadsKey{}) != nil {
				t.Fatal("escaped view supplied an expired default inventory")
			}
		})
	}
}
