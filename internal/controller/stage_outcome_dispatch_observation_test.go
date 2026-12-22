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
// financial and Job mutation. One Lease-held session reads each retained
// object once and shares that snapshot; a fence rereads what the session has
// read since the last fence, objects and catalog, through an independent
// uncached storer before each of those mutations.
func TestStageOutcomeCompleteAdmissionPreservesNativeBoundaries(t *testing.T) {
	t.Parallel()
	r, project, scope, api := configuredSyntheticOutcomeDispatch(t)
	repo, err := r.stageRepository(scope)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	operations := map[string]int{}
	ctx := stageadmission.WithAdmissionTiming(context.Background(), func(event stageadmission.AdmissionTiming) {
		mu.Lock()
		defer mu.Unlock()
		if event.Status == "success" {
			operations[event.Operation]++
		}
	})
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "complete-admission-boundaries")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	disk := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: disk.Filesystem(), reads: make(map[plumbing.Hash]int)}
	counted := *repo
	counted.Storer = counter
	var prepareFences int
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		mu.Lock()
		prepareFences = operations["native-revalidation"]
		mu.Unlock()
		original := prepared.Status.VerificationExecution.DeepCopy()
		_, bound, job, err := r.dispatchStageOutcomeWithLease(ctx, &counted, prepared, lease)
		if err != nil {
			return err
		}
		e := bound.Status.VerificationExecution
		if e.ID != original.ID || e.Input != original.Input || !e.RequestedAt.Equal(&original.RequestedAt) || e.Reservation == nil || e.Reservation.Cents != 10 || e.JobUID != string(job.UID) || e.DispatchStartedAt == nil || api.creates != 1 || e.Settled || job.Spec.Suspend == nil || *job.Spec.Suspend {
			t.Fatal("complete chain lost original protected attempt or duplicated work")
		}
		if reads := counter.reads[plumbing.NewHash(original.Input.Commit)]; reads != 0 {
			t.Fatalf("dispatch reread the input its session had already read: %d reads", reads)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	// Preparation fences before its intent and loop writes; dispatch fences
	// six times for its reservation, claim, Job create, bind and activation.
	// The catalog is read once for the session, once per fence and once after
	// each of its two own reference writes.
	if fences := operations["native-revalidation"]; prepareFences != 2 || fences != 8 {
		t.Fatalf("complete admission changed its native fences: %d in preparation, %d in all", prepareFences, fences)
	}
	if catalogs := operations["native-catalog"]; catalogs != 11 {
		t.Fatalf("complete admission changed its catalog reads: %d", catalogs)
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
		// Preparation read the input in this session; the input observation
		// and both financial observations answer from that snapshot.
		if counter.reads[commit] != 0 {
			t.Fatalf("one dispatch validation reread the retained input its session had read: %d reads", counter.reads[commit])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A Git change during a Lease-held session fails it closed: the read answers
// from the session's snapshot or fails at its own fence, and the fence before
// any write or at the session's end refuses the changed evidence, so nothing
// is reserved or created. A later session reads the evidence afresh.
func TestStageOutcomeDispatchObservationFencesGitChanges(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"changed catalog during input read", "branch removed after validation"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, repo, project, scope, _ := configuredOutcomePreparation(t)
			ctx := context.Background()
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "dispatch-observation-fence")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Release(ctx) }()
			var prepared *tidev1.Stage
			var readErr error
			var original *plumbing.Reference
			api := &outcomeDispatchAPI{Client: r.Client}
			runErr := lease.Run(ctx, func(ctx context.Context) error {
				prepared, err = r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
				if err != nil {
					return err
				}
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
					readErr = err
					if !fired || err != nil && read != nil {
						t.Fatal("the catalog change did not reach the read", fired, readErr)
					}
				} else {
					if _, err := r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, lease); err != nil {
						return err
					}
					branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
					if original, err = repo.Reference(branch, false); err != nil {
						return err
					}
					if err := repo.Storer.RemoveReference(branch); err != nil {
						return err
					}
					_, readErr = r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, lease)
				}
				if prepared.Status.VerificationExecution.Reservation != nil || prepared.Status.VerificationExecution.JobUID != "" || api.creates != 0 {
					t.Fatal("read-only observation reserved money or created work")
				}
				return nil
			})
			if !errors.Is(readErr, stageadmission.ErrNativeReferencesChanged) && !errors.Is(runErr, stageadmission.ErrNativeReferencesChanged) {
				t.Fatal("changed Git evidence escaped the session", readErr, runErr)
			}
			if original != nil {
				if err := repo.Storer.SetReference(original); err != nil {
					t.Fatal(err)
				}
			}
			next, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "dispatch-observation-fence-next")
			if err != nil {
				t.Fatal(err)
			}
			if err := next.Run(ctx, func(ctx context.Context) error {
				_, err := r.readStageOutcomeDispatchInput(ctx, repo, prepared, project, next)
				return err
			}); err != nil {
				t.Fatal("a new session inherited the failed one", err)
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
// authoritative reads: within one Lease-held session they answer from the
// session's snapshot, which a fence rereads before the session ends.
func TestStageOutcomeExistingIntentReadWork(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	var mu sync.Mutex
	fences := 0
	ctx := stageadmission.WithAdmissionTiming(context.Background(), func(event stageadmission.AdmissionTiming) {
		if event.Operation == "native-revalidation" && event.Status == "success" {
			mu.Lock()
			fences++
			mu.Unlock()
		}
	})
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "existing-intent-read-work")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	before := 0
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		if err != nil {
			return err
		}
		disk := repo.Storer.(interface{ Filesystem() billy.Filesystem })
		counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: disk.Filesystem(), reads: make(map[plumbing.Hash]int)}
		counted := *repo
		counted.Storer = counter
		previous := prepared.DeepCopy()
		api := &outcomePreparationReadCounter{Client: r.Client}
		r.APIReader = api
		mu.Lock()
		before = fences
		mu.Unlock()
		again, err := r.prepareStageOutcomeWithLease(ctx, &counted, prepared, lease)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(previous, again) {
			t.Fatal("read-only replay changed original input, clock or receipt")
		}
		t.Logf("existing-intent lease-held native work: storerObjectReads=%d", len(counter.reads))
		t.Logf("existing-intent current API work: reads=%d workspaceReads=%d", api.apiReads.Load(), api.workspaceReads.Load())
		if len(counter.reads) != 0 {
			t.Fatalf("read-only replay reread retained objects its session had read: %d objects", len(counter.reads))
		}
		if api.workspaceReads.Load() != 2 {
			t.Fatalf("retained intent repeats full current preparation before independent dispatch boundaries: %d workspace reads", api.workspaceReads.Load())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if fences <= before {
		t.Fatal("read-only replay ended its session without fencing what it read")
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
			t.Parallel()
			r, repo, project, scope, tasks := configuredOutcomePreparation(t)
			ctx := context.Background()
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "existing-intent-fence")
			if err != nil {
				t.Fatal(err)
			}
			checked := false
			gitScenario := scenario == "corrupt loop" || scenario == "changed native catalog" || scenario == "branch removed"
			var prepareErr error
			runErr := lease.Run(ctx, func(ctx context.Context) error {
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
					api.afterGet = func(context.Context, client.Object) error {
						if fired {
							return nil
						}
						fired = true
						return repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/observation/existing-intent-drift", plumbing.NewHash(prepared.Status.VerificationExecution.Input.Commit)))
					}
				case "branch removed":
					if err := repo.Storer.RemoveReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName)); err != nil {
						return err
					}
				}
				before := prepared.Status.VerificationExecution.DeepCopy()
				// A Git change may be answered from the session's snapshot; it
				// fails the session closed at its fence instead.
				result, err := r.prepareStageOutcomeWithLease(ctx, repo, prepared, lease)
				if gitScenario {
					prepareErr = err
				} else if err == nil || result != nil {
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
			})
			if gitScenario {
				if !errors.Is(prepareErr, stageadmission.ErrNativeReferencesChanged) && !errors.Is(runErr, stageadmission.ErrNativeReferencesChanged) {
					t.Fatal("changed Git evidence escaped the existing-intent session", scenario, prepareErr, runErr)
				}
			} else if runErr != nil && scenario != "lost lease" {
				t.Fatal(runErr)
			}
			if !checked {
				t.Fatal("negative authority case did not reach its checked rejection")
			}
		})
	}
}

// A retained intent whose loop is gone recovers it in the next Lease-held
// session. A loop removed during a session is drift: that session fails
// closed at its fence (TestStageOutcomeExistingIntentPreparationFences).
func TestStageOutcomeExistingIntentRecoversMissingLoop(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	store := stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}
	lease, err := store.Acquire(ctx, project, "missing-loop-recovery")
	if err != nil {
		t.Fatal(err)
	}
	var prepared *tidev1.Stage
	if err := lease.Run(ctx, func(ctx context.Context) error {
		prepared, err = r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, prepared)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := repo.Storer.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	var names []plumbing.ReferenceName
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), "refs/tide/stage-verification-loops/") {
			names = append(names, ref.Name())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 {
		t.Fatal("fixture must have one original outcome loop")
	}
	if err := repo.Storer.RemoveReference(names[0]); err != nil {
		t.Fatal(err)
	}
	e := prepared.Status.VerificationExecution
	if _, err := stageadmission.ReadVerificationLoop(ctx, repo, prepared.Namespace, prepared.Spec.ProjectRef, input.Subject.Stage, e.ID); !errors.Is(err, stageadmission.ErrVerificationLoopMissing) {
		t.Fatal("missing-loop recovery not exercised", err)
	}
	next, err := store.Acquire(ctx, project, "missing-loop-recovery-next")
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Run(ctx, func(ctx context.Context) error {
		before := prepared.DeepCopy()
		again, err := r.prepareStageOutcomeWithLease(ctx, repo, prepared, next)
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
