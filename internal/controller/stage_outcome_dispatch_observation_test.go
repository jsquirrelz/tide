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

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Preserve filesystem access so the native boundary proof still uses an
// independent uncached storer. Count only initial validation traversals.
type outcomeDispatchObservationCounter struct {
	storage.Storer
	fs         billy.Filesystem
	reads      map[plumbing.Hash]int
	beforeRead func() error
}

// The original counting storer retains its own filesystem. Only the independent
// uncached boundary storer receives this wrapper, so these are separate reads
// from the initial validation traversal count.
type outcomeFinalReadFilesystem struct {
	billy.Filesystem
	mu       sync.Mutex
	objects  map[plumbing.Hash]int
	catalogs atomic.Int64
	packs    atomic.Int64
}

func (f *outcomeFinalReadFilesystem) Open(name string) (billy.File, error) {
	file, err := f.Filesystem.Open(name)
	if err == nil && strings.HasPrefix(filepath.ToSlash(name), "objects/pack/") && strings.HasSuffix(name, ".pack") {
		f.packs.Add(1)
	}
	if err == nil && strings.HasPrefix(filepath.ToSlash(name), "objects/") {
		hash := strings.ReplaceAll(strings.TrimPrefix(filepath.ToSlash(name), "objects/"), "/", "")
		if len(hash) == 40 {
			f.mu.Lock()
			f.objects[plumbing.NewHash(hash)]++
			f.mu.Unlock()
		}
	}
	return file, err
}

func (f *outcomeFinalReadFilesystem) ReadDir(name string) ([]os.FileInfo, error) {
	if filepath.Clean(name) == "refs" {
		f.catalogs.Add(1)
	}
	return f.Filesystem.ReadDir(name)
}

func (f *outcomeFinalReadFilesystem) check(t testing.TB, initial map[plumbing.Hash]int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	packed := 0
	for hash := range initial {
		_, err := f.Stat(filepath.Join("objects", hash.String()[:2], hash.String()[2:]))
		if os.IsNotExist(err) {
			packed++
			continue
		}
		if err != nil || f.objects[hash] == 0 {
			t.Fatal("initial loose object lacked its independent uncached final reread", hash, err)
		}
	}
	if packed > 0 && f.packs.Load() == 0 || f.catalogs.Load() == 0 {
		t.Fatal("read-only replay omitted fresh packed-object or catalog authority")
	}
	t.Logf("independent filesystem final reads: looseObjects=%d packedObjects=%d packOpens=%d catalogTraversals=%d", len(f.objects), packed, f.packs.Load(), f.catalogs.Load())
}

func (s *outcomeDispatchObservationCounter) Filesystem() billy.Filesystem { return s.fs }

func (s *outcomeDispatchObservationCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	if s.beforeRead != nil {
		if err := s.beforeRead(); err != nil {
			return nil, err
		}
	}
	s.reads[hash]++
	return s.Storer.EncodedObject(kind, hash)
}

// Parsing may do less pure work inside each payload, but the complete durable
// chain must still authenticate its input before every original preparation,
// financial and Job mutation: in full after each write, and otherwise through
// the verification made since that write (ReuseVerifiedInput).
func TestStageOutcomeCompleteAdmissionPreservesNativeBoundaries(t *testing.T) {
	r, project, scope, api := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	repo, err := r.stageRepository(scope)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "complete-admission-boundaries")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		original := prepared.Status.VerificationExecution.DeepCopy()
		disk := repo.Storer.(interface{ Filesystem() billy.Filesystem })
		final := &outcomeFinalReadFilesystem{Filesystem: disk.Filesystem(), objects: make(map[plumbing.Hash]int)}
		counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: final, reads: make(map[plumbing.Hash]int)}
		counted := *repo
		counted.Storer = counter
		_, bound, job, err := r.dispatchStageOutcomeWithLease(ctx, &counted, prepared, lease)
		if err != nil {
			return err
		}
		e := bound.Status.VerificationExecution
		if e.ID != original.ID || e.Input != original.Input || !e.RequestedAt.Equal(&original.RequestedAt) || e.Reservation == nil || e.Reservation.Cents != 10 || e.JobUID != string(job.UID) || e.DispatchStartedAt == nil || api.creates != 1 || e.Settled || job.Spec.Suspend == nil || *job.Spec.Suspend {
			t.Fatal("complete chain lost original protected attempt or duplicated work")
		}
		// One retained preparation, one estimate, and twelve dispatch guards.
		// The five guards that follow a write verify in full, each with one
		// input observation and two separate financial observations; the other
		// seven reuse the verification made since that write.
		inputReads := counter.reads[plumbing.NewHash(original.Input.Commit)]
		if inputReads != 17 {
			t.Fatalf("complete admission changed independent input obligations: %d", inputReads)
		}
		final.check(t, counter.reads)
		if final.catalogs.Load() != 17 {
			t.Fatalf("complete admission omitted independent fresh catalogs: %d", final.catalogs.Load())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStageOutcomeDispatchInputSharesOnlyReadOnlyObservation(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "dispatch-observation-test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		disk, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
		if !ok {
			t.Fatal("fixture must retain real filesystem authority")
		}
		counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: disk.Filesystem(), reads: make(map[plumbing.Hash]int)}
		counted := *repo
		counted.Storer = counter
		input, err := r.verifyStageOutcomeDispatchInput(ctx, &counted, prepared, project, lease, false)
		if err != nil {
			return err
		}
		if input == nil {
			t.Fatal("validation returned no independent input")
		}
		commit := plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit)
		t.Logf("initial outcome-input commit reads: %d", counter.reads[commit])
		// One input/loop observation plus the two independent financial reads.
		if counter.reads[commit] != 3 {
			t.Fatalf("one dispatch validation repeatedly traversed the same retained input: %d reads", counter.reads[commit])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStageOutcomeDispatchObservationFencesGitChanges(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"changed catalog during input read", "fresh validation after branch removal"} {
		t.Run(name, func(t *testing.T) {
			r, repo, project, scope, _ := configuredOutcomePreparation(t)
			ctx := context.Background()
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "dispatch-observation-fence")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Release(ctx) }()
			if err := lease.Run(ctx, func(ctx context.Context) error {
				prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
				if err != nil {
					return err
				}
				api := &outcomeDispatchAPI{Client: r.Client}
				r.Client, r.APIReader = api, api
				if name == "changed catalog during input read" {
					fired := false
					api.afterGet = func(_ context.Context, obj client.Object) error {
						if _, ok := obj.(*tidev1.Project); !ok || fired {
							return nil
						}
						fired = true
						return repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/mid-dispatch", plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit)))
					}
					read, err := r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, lease)
					if !fired || err == nil || read != nil {
						t.Fatal("changed Git catalog escaped the current observation", fired, err)
					}
				} else {
					if _, err := r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, lease); err != nil {
						return err
					}
					branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
					original, err := repo.Reference(branch, false)
					if err != nil {
						return err
					}
					if err := repo.Storer.RemoveReference(branch); err != nil {
						return err
					}
					if read, err := r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, lease); err == nil || read != nil {
						t.Fatal("another validation reused the preceding Git proof")
					}
					if err := repo.Storer.SetReference(original); err != nil {
						return err
					}
					if _, err := r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, lease); err != nil {
						return err
					}
				}
				if prepared.Status.VerificationExecution.Reservation != nil || prepared.Status.VerificationExecution.JobUID != "" || api.creates != 0 {
					t.Fatal("read-only observation reserved money or created work")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

var _ storage.Storer = (*outcomeDispatchObservationCounter)(nil)

type outcomePreparationReadCounter struct {
	client.Client
	workspaceReads atomic.Int64
	apiReads       atomic.Int64
}

func (a *outcomePreparationReadCounter) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	a.apiReads.Add(1)
	if _, ok := obj.(*corev1.PersistentVolumeClaim); ok {
		a.workspaceReads.Add(1)
	}
	return a.Client.Get(ctx, key, obj, opts...)
}

// Replaying an already retained intent must not repeat the intent writer's
// mutation callbacks. The current accepted-child proof and native loop remain
// authoritative reads; financial/Job mutation observations are separate.
func TestStageOutcomeExistingIntentReadWork(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "existing-intent-read-work")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		disk := repo.Storer.(interface{ Filesystem() billy.Filesystem })
		finalReads := &outcomeFinalReadFilesystem{Filesystem: disk.Filesystem(), objects: make(map[plumbing.Hash]int)}
		counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: finalReads, reads: make(map[plumbing.Hash]int)}
		counted := *repo
		counted.Storer = counter
		before := prepared.DeepCopy()
		api := &outcomePreparationReadCounter{Client: r.Client}
		r.APIReader = api
		again, err := r.prepareStageOutcomeWithLease(ctx, &counted, prepared, lease)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(before, again) {
			t.Fatal("read-only replay changed original input, clock or receipt")
		}
		total := 0
		for _, count := range counter.reads {
			total += count
		}
		inputReads := counter.reads[plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit)]
		t.Logf("existing-intent lease-held native work: uniqueObjects=%d objectReads=%d inputCommitReads=%d", len(counter.reads), total, inputReads)
		t.Logf("existing-intent current API work: reads=%d workspaceReads=%d", api.apiReads.Load(), api.workspaceReads.Load())
		finalReads.check(t, counter.reads)
		if api.workspaceReads.Load() != 2 {
			t.Fatalf("retained intent repeats full current preparation before independent dispatch boundaries: %d workspace reads", api.workspaceReads.Load())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkStageOutcomeExistingIntentPreparation(b *testing.B) {
	r, repo, project, scope, _ := configuredOutcomePreparation(b)
	ctx := context.Background()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "benchmark-existing-intent")
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		disk := repo.Storer.(interface{ Filesystem() billy.Filesystem })
		counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: disk.Filesystem(), reads: make(map[plumbing.Hash]int)}
		counted := *repo
		counted.Storer = counter
		api := &outcomePreparationReadCounter{Client: r.Client}
		r.APIReader = api
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := r.prepareStageOutcomeWithLease(ctx, &counted, prepared, lease); err != nil {
				return err
			}
		}
		b.StopTimer()
		total := 0
		for _, count := range counter.reads {
			total += count
		}
		b.ReportMetric(float64(total)/float64(b.N), "native-reads/op")
		b.ReportMetric(float64(len(counter.reads)), "native-objects")
		b.ReportMetric(float64(api.workspaceReads.Load())/float64(b.N), "workspace-reads/op")
		b.ReportMetric(float64(api.apiReads.Load())/float64(b.N), "api-reads/op")
		b.ReportMetric(float64(counter.reads[plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit)])/float64(b.N), "input-reads/op")
		return nil
	}); err != nil {
		b.Fatal(err)
	}
}

func TestStageOutcomeExistingIntentPreparationFences(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"API unavailable", "lost lease", "changed child", "changed owner", "changed input", "corrupt loop", "changed native catalog", "branch removed"} {
		t.Run(scenario, func(t *testing.T) {
			r, repo, project, scope, tasks := configuredOutcomePreparation(t)
			ctx := context.Background()
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "existing-intent-fence")
			if err != nil {
				t.Fatal(err)
			}
			checked := false
			if err := lease.Run(ctx, func(ctx context.Context) error {
				prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
				if err != nil {
					return err
				}
				api := &outcomeDispatchAPI{Client: r.Client}
				r.APIReader = api
				injected := errors.New("unavailable current authority")
				var corruptLoop *plumbing.Reference
				switch scenario {
				case "API unavailable":
					api.afterGet = func(_ context.Context, object client.Object) error {
						if _, ok := object.(*corev1.PersistentVolumeClaim); ok {
							return injected
						}
						return nil
					}
				case "lost lease":
					var leases coordinationv1.LeaseList
					if err := api.List(ctx, &leases); err != nil {
						return err
					}
					if len(leases.Items) != 1 {
						t.Fatal("missing exact fixture lease")
					}
					leases.Items[0].Spec.HolderIdentity = new("other-holder")
					if err := api.Update(ctx, &leases.Items[0]); err != nil {
						return err
					}
				case "changed child":
					child := tasks[0].DeepCopy()
					child.Status.StageCheckExecution.Input.SHA256 = "different"
					if err := api.Status().Update(ctx, child); err != nil {
						return err
					}
				case "changed owner":
					changed := prepared.DeepCopy()
					changed.Spec.Goal += " changed"
					if err := api.Update(ctx, changed); err != nil {
						return err
					}
				case "changed input":
					prepared.Status.VerificationExecution.Input.SHA256 = strings.Repeat("a", 64)
					if err := api.Status().Update(ctx, prepared); err != nil {
						return err
					}
				case "corrupt loop":
					refs, err := repo.Storer.IterReferences()
					if err != nil {
						return err
					}
					defer refs.Close()
					if err := refs.ForEach(func(ref *plumbing.Reference) error {
						if strings.HasPrefix(ref.Name().String(), "refs/tide/stage-verification-loops/") {
							if corruptLoop != nil {
								t.Fatal("fixture has more than one outcome loop")
							}
							corruptLoop = plumbing.NewHashReference(ref.Name(), plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit))
						}
						return nil
					}); err != nil {
						return err
					}
					if corruptLoop == nil {
						t.Fatal("missing original fixture loop")
					}
					if err := repo.Storer.SetReference(corruptLoop); err != nil {
						return err
					}
				case "changed native catalog":
					fired := false
					original := repo
					counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), reads: make(map[plumbing.Hash]int)}
					counter.beforeRead = func() error {
						if !fired {
							fired = true
							return original.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/existing-intent-drift", plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit)))
						}
						return nil
					}
					counted := *repo
					counted.Storer = counter
					repo = &counted
				case "branch removed":
					if err := repo.Storer.RemoveReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName)); err != nil {
						return err
					}
				}
				before := prepared.Status.VerificationExecution.DeepCopy()
				if result, err := r.prepareStageOutcomeWithLease(ctx, repo, prepared, lease); err == nil || result != nil {
					t.Fatal("changed or unavailable authority escaped existing-intent read", scenario, err)
				}
				var after tidev1.Stage
				if err := r.Get(ctx, client.ObjectKeyFromObject(prepared), &after); err != nil {
					return err
				}
				if !reflect.DeepEqual(before, after.Status.VerificationExecution) || api.creates != 0 {
					t.Fatal("failed read changed original intent or created work")
				}
				if corruptLoop != nil {
					ref, err := repo.Reference(corruptLoop.Name(), false)
					if err != nil || ref.String() != corruptLoop.String() {
						t.Fatal("corrupt loop was rewritten through missing-membership fallback", err)
					}
				}
				checked = true
				return nil
			}); err != nil && scenario != "lost lease" {
				t.Fatal(err)
			}
			if !checked {
				t.Fatal("negative authority case did not reach its checked rejection")
			}
		})
	}
}

func TestStageOutcomeExistingIntentRecoversMissingLoop(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "missing-loop-recovery")
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, prepared)
		if err != nil {
			return err
		}
		refs, err := repo.Storer.IterReferences()
		if err != nil {
			return err
		}
		var names []plumbing.ReferenceName
		if err := refs.ForEach(func(ref *plumbing.Reference) error {
			if strings.HasPrefix(ref.Name().String(), "refs/tide/stage-verification-loops/") {
				names = append(names, ref.Name())
			}
			return nil
		}); err != nil {
			return err
		}
		if len(names) != 1 {
			t.Fatal("fixture must have one original outcome loop")
		}
		if err := repo.Storer.RemoveReference(names[0]); err != nil {
			return err
		}
		e := prepared.Status.VerificationExecution
		if _, err := stageadmission.ReadVerificationLoop(ctx, repo, prepared.Namespace, prepared.Spec.ProjectRef, input.Subject.Stage, e.ID); !errors.Is(err, stageadmission.ErrVerificationLoopMissing) {
			t.Fatal("missing-loop recovery not exercised", err)
		}
		before := prepared.DeepCopy()
		again, err := r.prepareStageOutcomeWithLease(ctx, repo, prepared, lease)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(before, again) || r.Deps.Reservations.TotalReserved() != 0 {
			t.Fatal("loop recovery changed original input, clock, attempt or accounting")
		}
		loop, err := stageadmission.ReadVerificationLoop(ctx, repo, again.Namespace, again.Spec.ProjectRef, input.Subject.Stage, e.ID)
		if err != nil || loop.CheckInitialOutcome(again) != nil {
			t.Fatal("loop recovery lost exact original membership", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
