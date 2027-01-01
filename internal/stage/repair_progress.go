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
	"errors"
	"fmt"
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrRepairStalled stops new work only. Reconstructing historical inputs must
// continue to produce exactly the same bytes after an upgrade.
var ErrRepairStalled = errors.New("same candidate and integrated trees failed the same checks twice. Review the owning Stage before replacing this work")

func requireRepairProgress(repo *gogit.Repository, before, after *TaskRepair) error {
	if before == nil || after == nil || before.CheckID == "" || after.CheckID == "" || before.CheckID == after.CheckID ||
		len(before.Findings) == 0 || len(before.Findings) != len(after.Findings) {
		return nil
	}
	for i, a := range before.Findings {
		b := after.Findings[i]
		if a.Cause == nil || b.Cause == nil || !reflect.DeepEqual(progressFinding(a, before.CheckID), progressFinding(b, after.CheckID)) {
			return nil
		}
	}
	// Compare the two candidate snapshots and the integration snapshots. A
	// concurrent sibling can change the latter even on an unchanged candidate.
	for _, pair := range [][2]string{
		{before.StartCommit, after.StartCommit},
		{before.Findings[0].Cause.CheckedCommit, after.Findings[0].Cause.CheckedCommit},
	} {
		var trees [2]plumbing.Hash
		for i, sha := range pair {
			if !validRootCommit(sha) {
				return fmt.Errorf("invalid retained repair commit")
			}
			commit, err := repo.CommitObject(plumbing.NewHash(sha))
			if err != nil {
				return err
			}
			trees[i] = commit.TreeHash
		}
		if trees[0] != trees[1] {
			return nil
		}
	}
	return ErrRepairStalled
}

func progressFinding(f dispatch.RepairFinding, check string) dispatch.RepairFinding {
	cause := *f.Cause
	cause.CheckedCommit = ""
	cause.Evidence = strings.TrimPrefix(cause.Evidence, check+"/")
	// A new receipt digest alone does not show progress on the same dispute.
	if ref, _, ok := strings.Cut(cause.Evidence, "/operator/"); ok {
		cause.Evidence = ref + "/operator"
	}
	f.Cause = &cause
	return f
}
