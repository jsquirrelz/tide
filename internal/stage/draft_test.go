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
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/memory"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func assertDraftReceipt(t *testing.T, repo *gogit.Repository, src *TaskInput, task *tidev1.Task, commit string) {
	t.Helper()
	e := task.Status.StageExecution
	ref, _, err := ReadTaskSettlement(t.Context(), repo, src.Namespace, *src.Spec.ProjectRef, src.Task, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	d := DraftSource{Task: src.Task, Stage: e.Parent, ExecutorID: e.ID, SettlementSHA256: ref.SHA256, BaseCommit: src.BaseCommit, Commit: commit}
	dest := *src
	dest.Spec = *src.Spec.DeepCopy()
	dest.Task.UID = "new-task"
	dest.Spec.StageRef.Revision += 2
	dest.Spec.StageRef.ChildKey = "renamed"
	if err = VerifyDraft(t.Context(), repo, d, &dest); err != nil {
		t.Fatal("verified historical candidate declined", err)
	}
	for name, edit := range map[string]func(*DraftSource){
		"foreign":       func(s *DraftSource) { s.Task.UID = "other" },
		"stage":         func(s *DraftSource) { s.Stage.UID = "other" },
		"unpaid":        func(s *DraftSource) { s.ExecutorID = "unknown" },
		"substituted":   func(s *DraftSource) { s.Commit = strings.Repeat("f", 40) },
		"settlement":    func(s *DraftSource) { s.SettlementSHA256 = strings.Repeat("0", 64) },
		"wrong kind":    func(s *DraftSource) { s.Checkpoint = true },
		"same revision": func(s *DraftSource) { s.Stage.Revision += 2 },
		"changed base":  func(s *DraftSource) { s.BaseCommit = strings.Repeat("b", 40) },
	} {
		changed := d
		edit(&changed)
		if VerifyDraft(t.Context(), repo, changed, &dest) == nil {
			t.Fatal("accepted", name)
		}
	}
}

func TestDraftDeltaIncludesEarlierEdits(t *testing.T) {
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	base := progressCommit(t, repo, map[string]string{"a": "base"}, "")
	mid := progressCommit(t, repo, map[string]string{"a": "old repair"}, "", base)
	end := progressCommit(t, repo, map[string]string{"a": "old repair", "b": "new change"}, "", mid)
	d := DraftSource{BaseCommit: base.String(), Commit: end.String()}
	paths := []string{"a", "b"}
	if err = d.verifyDelta(t.Context(), repo, paths, paths); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2][]string{{paths, {"b"}}, {{"b"}, paths}} {
		if d.verifyDelta(t.Context(), repo, pair[0], pair[1]) == nil {
			t.Fatal("omitted earlier violation")
		}
	}
}
