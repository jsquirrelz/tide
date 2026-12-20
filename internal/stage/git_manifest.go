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
	"errors"
	"fmt"
	"io"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ReadGitManifest reads only the exact committed regular-file blob and verifies
// its raw SHA-256 within the Project's byte limit. It never reads the worktree,
// resolves a branch, fetches, or follows a symlink. The caller must supply the
// correct Project repository and validate source/execution provenance. Successful
// reading is not schema, plan-digest, policy, approval or admission validation.
// The installed go-git object format must match the supplied commit identifier.
func ReadGitManifest(ctx context.Context, repo *gogit.Repository, ref tidev1alpha3.StageArtifactRef, overrides *tidev1alpha3.StageLimits) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return nil, err
	}
	return readGitArtifact(ctx, repo, ref, limits.MaxManifestBytes)
}

// ReadRetainedArtifact authenticates exact committed bytes for a read-only
// evidence surface. It uses the same bound as accepted Task artifacts and
// execution output; it never reads a mutable checkout or follows a branch tip.
func ReadRetainedArtifact(ctx context.Context, repo *gogit.Repository, ref tidev1alpha3.StageArtifactRef) ([]byte, error) {
	return readGitArtifact(ctx, repo, ref, plannerOutputMaxBytes)
}

func readGitArtifact(ctx context.Context, repo *gogit.Repository, ref tidev1alpha3.StageArtifactRef, maxBytes int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if repo == nil || !validProposalPath(ref.Path) || !validDigest(ref.SHA256) || !boundedText(ref.SourceUID, 128) || (ref.ExecutionID != "" && !boundedText(ref.ExecutionID, 253)) {
		return nil, fmt.Errorf("complete manifest artifact identity and repository are required")
	}
	// NewHash otherwise silently truncates/zero-pads malformed identifiers.
	if len(ref.Commit) != len(plumbing.ZeroHash.String()) {
		return nil, fmt.Errorf("manifest commit does not match repository reader object format")
	}
	for _, c := range ref.Commit {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return nil, fmt.Errorf("manifest commit must be a full lowercase object identifier")
		}
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		return nil, fmt.Errorf("read pinned manifest commit: %w", err)
	}
	file, err := commit.File(ref.Path)
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, manifestInvalid(fmt.Errorf("read pinned manifest file: %w", err))
	}
	if err != nil {
		return nil, fmt.Errorf("read pinned manifest file: %w", err)
	}
	if !file.Mode.IsRegular() && file.Mode != filemode.Executable {
		return nil, manifestInvalid(fmt.Errorf("manifest must be a committed regular file"))
	}
	if file.Size < 0 || file.Size > int64(maxBytes) {
		return nil, manifestInvalid(fmt.Errorf("manifest blob exceeds configured byte limit"))
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, int64(maxBytes)+1))
	closeErr := reader.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read manifest blob: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close manifest blob: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(raw) > maxBytes || int64(len(raw)) != file.Size {
		return nil, fmt.Errorf("manifest blob size changed or exceeded configured limit")
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != ref.SHA256 {
		return nil, manifestInvalid(fmt.Errorf("manifest content does not match pinned SHA-256"))
	}
	return raw, nil
}
