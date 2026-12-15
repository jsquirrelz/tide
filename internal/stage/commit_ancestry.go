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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// commitContains reads immutable objects only. Exhausting the traversal bound
// is unavailable evidence, never a negative ancestry result or an implicit pass.
func commitContains(ctx context.Context, repo *gogit.Repository, descendant, ancestor string) (bool, error) {
	if repo == nil || !validRootCommit(descendant) || !validRootCommit(ancestor) {
		return false, fmt.Errorf("commit ancestry requires exact commit identities")
	}
	if _, err := repo.CommitObject(plumbing.NewHash(ancestor)); err != nil {
		return false, err
	}
	queue := []plumbing.Hash{plumbing.NewHash(descendant)}
	seen := map[plumbing.Hash]bool{}
	for len(queue) != 0 {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		hash := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[hash] {
			continue
		}
		if len(seen) >= 8192 {
			return false, fmt.Errorf("commit ancestry exceeds 8192-object observation bound")
		}
		seen[hash] = true
		commit, err := repo.CommitObject(hash)
		if err != nil {
			return false, err
		}
		if hash.String() == ancestor {
			return true, nil
		}
		queue = append(queue, commit.ParentHashes...)
	}
	return false, nil
}

func requireCommitContains(ctx context.Context, repo *gogit.Repository, descendant, ancestor string) error {
	contains, err := commitContains(ctx, repo, descendant, ancestor)
	if err != nil {
		return err
	}
	if !contains {
		return fmt.Errorf("commit %s does not contain required commit %s", descendant, ancestor)
	}
	return nil
}
