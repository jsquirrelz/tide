package controller

import (
	"context"
	"testing"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Preserve filesystem access so the native boundary proof still uses an
// independent uncached storer. Count only initial validation traversals.
type outcomeDispatchObservationCounter struct {
	storage.Storer
	fs    billy.Filesystem
	reads map[plumbing.Hash]int
}

func (s *outcomeDispatchObservationCounter) Filesystem() billy.Filesystem { return s.fs }

func (s *outcomeDispatchObservationCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	s.reads[hash]++
	return s.Storer.EncodedObject(kind, hash)
}

func TestStageOutcomeDispatchInputSharesOnlyReadOnlyObservation(t *testing.T) {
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
