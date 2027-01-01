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
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestRequiredCheckAcceptance(t *testing.T) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	repo, err := gogit.Init(memory.NewStorage(), nil)
	must(err)
	path := requiredPrefix + "handoff.json"
	contract := requiredCheck{ID: "handoff", Criterion: "storage", Owner: "task/write", TestSHA256: dispatch.CommandDigest("probe"), Runner: dispatch.CommandDigest("runner"), Platform: "linux/amd64", Timeout: 15, Cases: []string{"truncate", "evidence"}}
	raw, err := json.Marshal(contract)
	must(err)
	tree, _, err := storePlannerFiles(ctx, repo, map[string][]byte{"handoff.json": raw})
	must(err)
	th, err := storeRootObject(ctx, repo, tree)
	must(err)
	for _, dir := range []string{"required", ".tide"} {
		th, err = storeRootObject(ctx, repo, &object.Tree{Entries: []object.TreeEntry{{Name: dir, Mode: filemode.Dir, Hash: th}}})
		must(err)
	}
	who := object.Signature{Name: "Reviewer", Email: "reviewer@example.invalid", When: time.Unix(1, 0)}
	ch, err := storeRootObject(ctx, repo, &object.Commit{Author: who, Committer: who, TreeHash: th, Message: "review"})
	must(err)
	pin := tidev1.StageArtifactRef{Path: path, Commit: ch.String(), SHA256: plannerInputDigest(raw), SourceUID: "review"}
	plan := &tidev1.StagePlanBinding{Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "storage", CheckRefs: []tidev1.StageArtifactRef{pin}}}}
	tasks := &ChildManifest[TaskProposal]{Children: []ManifestChild[TaskProposal]{{ChildKey: "later"}}}
	if validateCheckOwners(ctx, repo, plan, tasks) == nil || validateCheckOwners(ctx, repo, plan, nil) == nil {
		t.Fatal("orphaned check was not caught at plan review")
	}
	tasks.Children[0].ChildKey = "write"
	must(validateCheckOwners(ctx, repo, plan, tasks))
	subject := strings.Repeat("a", 40)
	receipt := checkReceipt{Contract: pin.SHA256, Subject: subject, TestSHA256: contract.TestSHA256, Runner: contract.Runner, Platform: contract.Platform, Status: "passed", Seconds: 2, Results: map[string]string{"truncate": "passed", "evidence": "passed"}, OutputSHA256: dispatch.CommandDigest("log")}
	if verifyRequiredChecks(ctx, repo, plan, "task/write", subject) == nil {
		t.Fatal("missing evidence accepted")
	}
	must(verifyRequiredChecks(ctx, repo, plan, "task/later", subject))
	data, err := json.Marshal(receipt)
	must(err)
	o := repo.Storer.NewEncodedObject()
	o.SetType(plumbing.BlobObject)
	w, err := o.Writer()
	must(err)
	_, err = w.Write(data)
	must(err)
	must(w.Close())
	hash, err := repo.Storer.SetEncodedObject(o)
	must(err)
	ref := plumbing.ReferenceName("refs/tide/required-checks/" + pin.SHA256 + "/" + subject)
	must(repo.Storer.SetReference(plumbing.NewHashReference(ref, hash)))
	review := CheckReview{CheckID: "check-1", OutputSHA256: strings.Repeat("c", 64), Checkpoint: subject}
	if review.collect(ctx, repo, plan, "task/write") == nil {
		t.Fatal("pass alone authorized reconsideration")
	}
	for _, name := range []plumbing.ReferenceName{taskCheckpointRef(review.CheckID), reviewRef(review.OutputSHA256)} {
		must(repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(subject))))
	}
	if review.collect(ctx, repo, plan, "task/other") == nil {
		t.Fatal("unrelated owner's check counted")
	}
	must(review.collect(ctx, repo, plan, "task/write"))
	if len(review.Proof) != 1 || !strings.Contains(review.prompt(), pin.SHA256) {
		t.Fatal("missing machine proof")
	}
	check := &tidev1.StageTaskCheckExecution{Attempt: 1, Output: &tidev1.StageArtifactRef{SHA256: review.OutputSHA256}}
	if ok, err := ReviewRequested(repo, check); err != nil || !ok {
		t.Fatal("request ignored", err)
	}
	check.Attempt++
	if ok, _ := ReviewRequested(repo, check); ok {
		t.Fatal("second review permitted")
	}
	review.Checkpoint = strings.Repeat("d", 40)
	if review.collect(ctx, repo, plan, "task/write") == nil {
		t.Fatal("changed subject accepted")
	}
	for _, owner := range []string{"task/write", "stage"} {
		must(verifyRequiredChecks(ctx, repo, plan, owner, subject))
		if verifyRequiredChecks(ctx, repo, plan, owner, strings.Repeat("b", 40)) == nil {
			t.Fatal("accepted stale evidence")
		}
	}
	for name, edit := range map[string]func(*checkReceipt){
		"skip":           func(r *checkReceipt) { r.Results = map[string]string{"truncate": "skipped", "evidence": "passed"} },
		"failed":         func(r *checkReceipt) { r.Results = map[string]string{"truncate": "failed", "evidence": "passed"} },
		"omitted":        func(r *checkReceipt) { r.Results = map[string]string{"truncate": "passed"} },
		"empty":          func(r *checkReceipt) { r.Results = nil },
		"timeout":        func(r *checkReceipt) { r.Seconds = 16 },
		"wrong platform": func(r *checkReceipt) { r.Platform = "other" },
		"stale":          func(r *checkReceipt) { r.Subject = "old" },
		"setup":          func(r *checkReceipt) { r.Status = "failed" },
		"runner":         func(r *checkReceipt) { r.Runner = "other" },
		"test":           func(r *checkReceipt) { r.TestSHA256 = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := receipt
			edit(&changed)
			if contract.verify(changed, pin.SHA256, subject) == nil {
				t.Fatal("accepted invalid run")
			}
		})
	}
	must(preserveChecks(plan, plan.DeepCopy(), ""))
	next := plan.DeepCopy()
	next.Acceptance[0].CheckRefs[0].SHA256 = dispatch.CommandDigest("replacement")
	if preserveChecks(plan, next, "no reason") == nil || preserveChecks(plan, nil, "") == nil {
		t.Fatal("silent retirement")
	}
	must(preserveChecks(plan, next, "retire "+path+" storage/"+pin.SHA256+" by reviewer because the storage contract changed"))
	after, err := repo.Reference(ref, false)
	must(err)
	if after.Hash() != hash {
		t.Fatal("original receipt changed")
	}
}

func TestSupportedRepairCauses(t *testing.T) {
	commit := strings.Repeat("a", 40)
	r := &dispatch.StageTaskCheckResult{StageTaskCheckContext: dispatch.StageTaskCheckContext{ID: "check"}, CheckedCommit: commit, Commands: []dispatch.StageTaskCommandResult{{Command: "tests"}}}
	verdict := &dispatch.GateDecision{Verdict: dispatch.VerdictRepairable, Summary: "delete on zero delta", Findings: []dispatch.Finding{{Severity: "blocker", Evidence: "missing second declared command", SuggestedFix: "split sequence by ticker"}}}
	out := dispatch.EnvelopeOut{StageTaskCheck: r, Verdict: verdict, AttemptID: "check", Git: &dispatch.GitOutput{HeadSHA: commit}}
	paths := []string{"book.go"}
	check := func(want int) {
		t.Helper()
		findings, err := SupportedRepairCauses(out, "owner", paths, 32, 3000)
		if len(findings) != want || (want == 0) != errors.Is(err, ErrRepairEvidence) {
			t.Fatalf("got %+v %v", findings, err)
		}
		for _, f := range findings {
			if !validRepairCause(f.Cause, "owner", "check") || strings.Contains(f.Summary, "split") || strings.Contains(f.Summary, "missing second") || strings.Contains(f.Summary, "delete on") {
				t.Fatal("unsupported repair", f)
			}
		}
	}
	check(0)
	r.Requirements = []dispatch.StageCheckRequirement{{ID: "isolation", Sentences: []string{"A gap invalidates both books"}, Observations: []dispatch.StageCheckObservation{{Kind: "assertion", Sentences: []int{1}, Sentence: 1, Outcome: dispatch.StageCheckConflicts, Path: "book.go", Situation: "gap in Y", Result: "X remains usable", Quote: "X.valid"}}}}
	check(1)
	r.Commands[0].ExitCode = 1
	r.Commands[0].OutputTail = "assertion failed"
	check(2)
	if _, err := SupportedRepairCauses(out, "owner", paths, 1, 3000); !errors.Is(err, ErrRepairEvidence) {
		t.Fatal("partial instructions escaped")
	}
	for _, reason := range []string{"setup failed", "connection refused", "command not found", "0 tests ran", "timed out"} {
		r.Commands[0].OutputTail = reason
		check(0)
	}
	r.Commands[0].ExitCode = 124
	check(0)
	r.Commands[0] = dispatch.StageTaskCommandResult{Command: "tests"}
	o := &r.Requirements[0].Observations[0]
	o.Outcome = dispatch.StageCheckDisputed
	check(0)
	o.Outcome = dispatch.StageCheckConflicts
	o.Kind = "not run"
	check(0)
	o.Kind = "assertion"
	o.Path = "unowned"
	check(0)
}
