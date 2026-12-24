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
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RetainStageOutcomeSettlement publishes one immutable Stage verifier archive
// with native Git's create-only compare-and-swap. It authenticates no charge,
// ancestry or Lease; the producer must check those before and after publication.
func RetainStageOutcomeSettlement(ctx context.Context, repoPath, ownerUID, id, commit string) error {
	if ownerUID == "" || len(ownerUID) > 128 || !stageOutcomeName.MatchString(id) ||
		!taskAttemptCommit.MatchString(commit) {
		return fmt.Errorf("stage outcome settlement requires bounded owner, native identity and exact commit")
	}
	return retainStageSettlement(ctx, repoPath, ownerUID, id, commit, "refs/tide/stage-outcome-settlements/")
}

func retainStageSettlement(ctx context.Context, repoPath, ownerUID, id, commit, prefix string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	repo, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return err
	}
	repo, err = filepath.Abs(repo)
	if err != nil {
		return err
	}
	if err := validateTaskCheckCommits(ctx, repo, commit, commit); err != nil {
		return err
	}
	owner, attempt := fmt.Sprintf("%x", sha256.Sum256([]byte(ownerUID))), fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
	for _, part := range []string{"refs", "refs/tide", strings.TrimSuffix(prefix, "/"), prefix + owner} {
		info, err := os.Lstat(filepath.Join(repo, part))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !info.IsDir() {
			return fmt.Errorf("stage outcome settlement reference namespace is not a directory")
		}
	}
	ref := prefix + owner + "/" + attempt
	read := func() (bool, error) {
		actual, err := taskCheckGit(ctx, repo, nil, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", ref)
		if err != nil {
			return false, err
		}
		if actual == "" {
			return false, nil
		}
		if actual != ref+" "+commit {
			return false, fmt.Errorf("stage outcome settlement reference conflicts or became indirect")
		}
		return true, nil
	}
	if present, err := read(); err != nil || present {
		return err
	}
	referenceArgs := []string{"update-ref", "--no-deref", ref, commit, strings.Repeat("0", 40)}
	if _, err := taskCheckGit(ctx, repo, nil, referenceArgs...); err != nil {
		return err
	}
	if present, err := read(); err != nil {
		return err
	} else if !present {
		return fmt.Errorf("stage outcome settlement reference disappeared after publication")
	}
	return nil
}
