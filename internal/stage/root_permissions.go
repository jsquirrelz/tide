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
	"fmt"
	"os"
	"path"
	"strings"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// shareRootArtifactDirectories preserves the clone's shared Git layout for the
// bounded object buckets and retention directories touched by this proposal.
// Immutable object files remain unchanged. Non-filesystem stores own their
// access semantics; the production repository uses filesystem.Storage.
func shareRootArtifactDirectories(ctx context.Context, repo *gogit.Repository, reference plumbing.ReferenceName, hashes ...plumbing.Hash) error {
	storage, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		return nil
	}
	fs := storage.Filesystem()
	changer, ok := fs.(interface {
		Chmod(string, os.FileMode) error
	})
	if !ok {
		return fmt.Errorf("root artifact filesystem cannot preserve shared permissions")
	}
	directories := make([]string, 0, len(hashes)+4)
	for _, hash := range hashes {
		directories = append(directories, path.Join("objects", hash.String()[:2]))
	}
	parts := strings.Split(path.Dir(reference.String()), "/")
	for n := 1; n <= len(parts); n++ {
		directories = append(directories, path.Join(parts[:n]...))
	}
	seen := make(map[string]bool, len(directories))
	for _, directory := range directories {
		if seen[directory] {
			continue
		}
		seen[directory] = true
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fs.MkdirAll(directory, 0770); err != nil {
			return err
		}
		info, err := fs.Lstat(directory)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("root artifact storage directory is not a directory")
		}
		if sharedRootDirectory(info.Mode()) {
			continue
		}
		if err := changer.Chmod(directory, info.Mode()|0070|os.ModeSetgid); err != nil {
			return fmt.Errorf("share root Git directory: %w", err)
		}
		info, err = fs.Lstat(directory)
		if err != nil {
			return err
		}
		if !sharedRootDirectory(info.Mode()) {
			return fmt.Errorf("root Git directory did not retain shared permissions; verify manager workspace group")
		}
	}
	return nil
}

func sharedRootDirectory(mode os.FileMode) bool {
	return mode.Perm()&0070 == 0070 && mode&os.ModeSetgid != 0
}
