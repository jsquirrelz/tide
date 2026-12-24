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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

const rootManifestPath = "root-manifest.json"

// PersistDefaultRootManifest retains a generated proposal in the Project's Git
// object store without changing its run branch, worktree or index. The caller
// supplies the correct Project repository and resolved author identity, and holds
// Project admission serialization throughout. This creates no admission authority.
// Partial failures may leave unreferenced content objects; retry is deterministic.
func PersistDefaultRootManifest(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, authorName, authorEmail string) (tidev1.StageArtifactRef, error) {
	var empty tidev1.StageArtifactRef
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	manifest, err := DefaultRootManifest(project)
	if err != nil {
		return empty, err
	}
	return persistRootManifest(ctx, repo, project, manifest, authorName, authorEmail)
}

// Copy reviewed and generated roots into the same immutable Project-owned
// receipt format. The source reference remains on the Project for replay.
func persistRootManifest(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, manifest *ChildManifest[StageProposal], authorName, authorEmail string) (tidev1.StageArtifactRef, error) {
	var empty tidev1.StageArtifactRef
	if repo == nil || !project.Status.Git.CloneComplete || project.Status.Git.BranchName == "" || !validRootCommit(project.Status.Git.BaseSHA) {
		return empty, fmt.Errorf("root artifact requires initialized Project repository and base commit")
	}
	if !boundedText(authorName, 253) || !boundedText(authorEmail, 253) || strings.ContainsAny(authorName+authorEmail, "\r\n<>") {
		return empty, fmt.Errorf("root artifact requires valid author identity")
	}
	base, err := repo.CommitObject(plumbing.NewHash(project.Status.Git.BaseSHA))
	if err != nil {
		return empty, fmt.Errorf("read root artifact base: %w", err)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return empty, err
	}
	blob := repo.Storer.NewEncodedObject()
	blob.SetType(plumbing.BlobObject)
	blob.SetSize(int64(len(raw)))
	writer, err := blob.Writer()
	if err != nil {
		return empty, err
	}
	_, writeErr := writer.Write(raw)
	closeErr := writer.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return empty, err
	}
	blobHash, err := repo.Storer.SetEncodedObject(blob)
	if err != nil {
		return empty, err
	}
	tree := &object.Tree{Entries: []object.TreeEntry{{Name: rootManifestPath, Mode: filemode.Regular, Hash: blobHash}}}
	treeHash, err := storeRootObject(ctx, repo, tree)
	if err != nil {
		return empty, err
	}
	signature := object.Signature{Name: authorName, Email: authorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash},
		Message: fmt.Sprintf("tide: root proposal for %s/%s (%s)\n", project.Namespace, project.Name, project.UID)}
	commitHash, err := storeRootObject(ctx, repo, commit)
	if err != nil {
		return empty, err
	}
	refName := rootArtifactReference(project, commitHash)
	if err := shareRootArtifactDirectories(ctx, repo, refName, blobHash, treeHash, commitHash); err != nil {
		return empty, err
	}
	if err := retainRootArtifact(ctx, repo, refName, commitHash); err != nil {
		return empty, err
	}
	sum := sha256.Sum256(raw)
	ref := tidev1.StageArtifactRef{Path: rootManifestPath, Commit: commitHash.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(project.UID)}
	if _, err := ReadGitManifest(ctx, repo, ref, project.Spec.StageLimits); err != nil {
		return empty, err
	}
	return ref, nil
}

func validRootCommit(value string) bool {
	if len(value) != len(plumbing.ZeroHash.String()) {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func storeRootObject(ctx context.Context, repo *gogit.Repository, value interface {
	Encode(plumbing.EncodedObject) error
}) (plumbing.Hash, error) {
	if err := ctx.Err(); err != nil {
		return plumbing.ZeroHash, err
	}
	encoded := repo.Storer.NewEncodedObject()
	if err := value.Encode(encoded); err != nil {
		return plumbing.ZeroHash, err
	}
	return repo.Storer.SetEncodedObject(encoded)
}

func rootArtifactReference(project *tidev1.Project, commit plumbing.Hash) plumbing.ReferenceName {
	uidHash := sha256.Sum256([]byte(project.UID))
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/root-proposals/%x/%s", uidHash, commit))
}

func retainRootArtifact(ctx context.Context, repo *gogit.Repository, name plumbing.ReferenceName, hash plumbing.Hash) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := repo.Storer.Reference(name)
	if err == nil {
		if current.Type() != plumbing.HashReference || current.Hash() != hash {
			return fmt.Errorf("root artifact retention reference conflicts with content")
		}
		return nil
	}
	if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return err
	}
	if err := writeNative(ctx, repo, func() error { return repo.Storer.SetReference(plumbing.NewHashReference(name, hash)) }); err != nil {
		return err
	}
	current, err = repo.Storer.Reference(name)
	if err != nil {
		return err
	}
	if current.Type() != plumbing.HashReference || current.Hash() != hash {
		return fmt.Errorf("root artifact retention readback mismatch")
	}
	return ctx.Err()
}
