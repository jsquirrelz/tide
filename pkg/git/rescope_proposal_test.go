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

package git

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const proposalProjectUID = "project-uid"

// proposalOrigin is an operator-owned remote whose commit graph each test
// shapes directly. The manager copy starts as a bare clone of its base.
type proposalOrigin struct {
	t      *testing.T
	repo   *gogit.Repository
	url    string
	base   plumbing.Hash
	serial int
}

func newProposalOrigin(t *testing.T) (*proposalOrigin, *gogit.Repository) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin.git")
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	o := &proposalOrigin{t: t, repo: repo, url: "file://" + dir}
	o.base = o.commit()
	o.branch("master", o.base)
	clone, err := Clone(context.Background(), o.url, filepath.Join(t.TempDir(), "repo.git"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := clone.Storer.SetReference(plumbing.NewHashReference("refs/heads/tide/run", o.base)); err != nil {
		t.Fatal(err)
	}
	return o, clone
}

func (o *proposalOrigin) commit(parents ...plumbing.Hash) plumbing.Hash {
	o.t.Helper()
	o.serial++
	store := func(value interface {
		Encode(plumbing.EncodedObject) error
	}) plumbing.Hash {
		encoded := o.repo.Storer.NewEncodedObject()
		if err := value.Encode(encoded); err != nil {
			o.t.Fatal(err)
		}
		hash, err := o.repo.Storer.SetEncodedObject(encoded)
		if err != nil {
			o.t.Fatal(err)
		}
		return hash
	}
	blob := o.repo.Storer.NewEncodedObject()
	blob.SetType(plumbing.BlobObject)
	writer, err := blob.Writer()
	if err != nil {
		o.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(writer, "proposal %d\n", o.serial); err != nil {
		o.t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		o.t.Fatal(err)
	}
	blobHash, err := o.repo.Storer.SetEncodedObject(blob)
	if err != nil {
		o.t.Fatal(err)
	}
	tree := store(&object.Tree{Entries: []object.TreeEntry{{Name: "proposal.json", Mode: filemode.Regular, Hash: blobHash}}})
	signature := object.Signature{Name: "Operator", Email: "operator@example.invalid", When: time.Unix(int64(o.serial), 0)}
	return store(&object.Commit{Author: signature, Committer: signature, TreeHash: tree, ParentHashes: parents, Message: fmt.Sprintf("commit %d\n", o.serial)})
}

func (o *proposalOrigin) chain(from plumbing.Hash, n int) plumbing.Hash {
	for range n {
		from = o.commit(from)
	}
	return from
}

func (o *proposalOrigin) branch(name string, hash plumbing.Hash) {
	o.t.Helper()
	if err := o.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), hash)); err != nil {
		o.t.Fatal(err)
	}
}

func TestFetchRefFetchesOnlyTheNamedReference(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	origin, repo := newProposalOrigin(t)
	proposal := origin.commit(origin.base)
	origin.branch("proposal", proposal)
	origin.branch("other", origin.commit(origin.base))
	if err := origin.repo.Storer.SetReference(plumbing.NewHashReference("refs/tags/v1", proposal)); err != nil {
		t.Fatal(err)
	}
	const local = "refs/tide/fetch/proposal"
	for attempt := range 2 {
		got, err := FetchRef(ctx, repo, "", "refs/heads/proposal", local)
		if err != nil || got != proposal {
			t.Fatalf("attempt %d fetched %s, %v; want %s", attempt, got, err, proposal)
		}
	}
	for _, name := range []plumbing.ReferenceName{"refs/tags/v1", "refs/remotes/origin/other", "refs/remotes/origin/proposal"} {
		if _, err := repo.Reference(name, false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
			t.Fatalf("FetchRef wrote %s: %v", name, err)
		}
	}
	if _, err := FetchRef(ctx, repo, "", "refs/heads/absent", local); !errors.Is(err, ErrRemoteRefNotFound) {
		t.Fatalf("missing remote reference: %v", err)
	}
}

func TestRetainRescopeProposal(t *testing.T) {
	t.Parallel()
	type shape struct {
		ref, commit string
		want        error
	}
	cases := map[string]func(o *proposalOrigin, repo *gogit.Repository) shape{
		"retains the named commit": func(o *proposalOrigin, _ *gogit.Repository) shape {
			p := o.commit(o.base)
			o.branch("proposal", o.commit(p))
			return shape{ref: "refs/heads/proposal", commit: p.String()}
		},
		"accepts the bounded history": func(o *proposalOrigin, _ *gogit.Repository) shape {
			p := o.chain(o.base, RescopeProposalHistoryBound)
			o.branch("proposal", p)
			return shape{ref: "refs/heads/proposal", commit: p.String()}
		},
		"missing remote reference": func(o *proposalOrigin, _ *gogit.Repository) shape {
			return shape{ref: "refs/heads/absent", commit: o.commit(o.base).String(), want: ErrRemoteRefNotFound}
		},
		"commit not on the reference": func(o *proposalOrigin, _ *gogit.Repository) shape {
			p := o.commit(o.base)
			o.branch("proposal", o.commit(o.base))
			o.branch("elsewhere", p)
			return shape{ref: "refs/heads/proposal", commit: p.String(), want: ErrProposalNotOnRef}
		},
		"commit not descended from base": func(o *proposalOrigin, _ *gogit.Repository) shape {
			p := o.commit(o.commit())
			o.branch("proposal", p)
			return shape{ref: "refs/heads/proposal", commit: p.String(), want: ErrProposalNotDescended}
		},
		"history wider than the bound": func(o *proposalOrigin, _ *gogit.Repository) shape {
			p := o.chain(o.base, RescopeProposalHistoryBound+1)
			o.branch("proposal", p)
			return shape{ref: "refs/heads/proposal", commit: p.String(), want: ErrProposalHistoryTooWide}
		},
		"merged unrelated root": func(o *proposalOrigin, _ *gogit.Repository) shape {
			p := o.commit(o.commit(o.base), o.commit())
			o.branch("proposal", p)
			return shape{ref: "refs/heads/proposal", commit: p.String(), want: ErrProposalHistoryTooWide}
		},
		"retained reference conflicts": func(o *proposalOrigin, repo *gogit.Repository) shape {
			p := o.commit(o.base)
			o.branch("proposal", p)
			if err := repo.Storer.SetReference(plumbing.NewHashReference(RescopeProposalReference(proposalProjectUID, p.String()), o.base)); err != nil {
				t.Fatal(err)
			}
			return shape{ref: "refs/heads/proposal", commit: p.String(), want: ErrProposalRetentionConflict}
		},
		"symbolic retained reference": func(o *proposalOrigin, repo *gogit.Repository) shape {
			p := o.commit(o.base)
			o.branch("proposal", p)
			if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(RescopeProposalReference(proposalProjectUID, p.String()), "refs/heads/tide/run")); err != nil {
				t.Fatal(err)
			}
			return shape{ref: "refs/heads/proposal", commit: p.String(), want: ErrProposalRetentionConflict}
		},
		"tag reference": func(o *proposalOrigin, _ *gogit.Repository) shape {
			return shape{ref: "refs/tags/v1", commit: o.commit(o.base).String(), want: ErrInvalidRescopeProposal}
		},
		"abbreviated commit": func(o *proposalOrigin, _ *gogit.Repository) shape {
			o.branch("proposal", o.commit(o.base))
			return shape{ref: "refs/heads/proposal", commit: "abc123", want: ErrInvalidRescopeProposal}
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			origin, repo := newProposalOrigin(t)
			c := build(origin, repo)
			err := RetainRescopeProposal(ctx, repo, "", proposalProjectUID, c.ref, c.commit, origin.base.String())
			if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("RetainRescopeProposal = %v; want %v", err, c.want)
			}
			if branch, err := repo.Reference("refs/heads/tide/run", false); err != nil || branch.Hash() != origin.base {
				t.Fatalf("integration branch moved: %v %v", branch, err)
			}
			refs, err := repo.References()
			if err != nil {
				t.Fatal(err)
			}
			_ = refs.ForEach(func(ref *plumbing.Reference) error {
				if strings.HasPrefix(ref.Name().String(), rescopeProposalFetchPrefix) {
					t.Fatalf("temporary fetch reference survived: %s", ref.Name())
				}
				return nil
			})
			retained, refErr := repo.Reference(RescopeProposalReference(proposalProjectUID, c.commit), false)
			if c.want != nil {
				if c.want != ErrProposalRetentionConflict && !errors.Is(refErr, plumbing.ErrReferenceNotFound) {
					t.Fatalf("failed request retained %v: %v", retained, refErr)
				}
				return
			}
			if refErr != nil || retained.Type() != plumbing.HashReference || retained.Hash().String() != c.commit {
				t.Fatalf("retained reference = %v, %v", retained, refErr)
			}
			if err := RetainRescopeProposal(ctx, repo, "", proposalProjectUID, c.ref, c.commit, origin.base.String()); err != nil {
				t.Fatalf("replay: %v", err)
			}
			if err := VerifyRescopeProposal(ctx, repo, proposalProjectUID, c.commit, origin.base.String()); err != nil {
				t.Fatalf("verify retained proposal: %v", err)
			}
		})
	}
}

func TestVerifyRescopeProposalRequiresTheRetainedReference(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	origin, repo := newProposalOrigin(t)
	p := origin.commit(origin.base)
	origin.branch("proposal", p)
	if err := VerifyRescopeProposal(ctx, repo, proposalProjectUID, p.String(), origin.base.String()); !errors.Is(err, ErrProposalNotRetained) {
		t.Fatalf("unretained proposal verified: %v", err)
	}
	if err := RetainRescopeProposal(ctx, repo, "", proposalProjectUID, "refs/heads/proposal", p.String(), origin.base.String()); err != nil {
		t.Fatal(err)
	}
	if err := VerifyRescopeProposal(ctx, repo, "other-project", p.String(), origin.base.String()); !errors.Is(err, ErrProposalNotRetained) {
		t.Fatalf("another Project's proposal verified: %v", err)
	}
	later := origin.commit(p)
	if err := VerifyRescopeProposal(ctx, repo, proposalProjectUID, p.String(), later.String()); err == nil {
		t.Fatal("retained proposal verified against a base it does not contain")
	}
}
