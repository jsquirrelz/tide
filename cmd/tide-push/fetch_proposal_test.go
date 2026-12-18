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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

func TestRunFetchProposalRetainsNamedCommitWithoutMovingTheRunBranch(t *testing.T) {
	bareSrc, base := seedBareRepo(t, t.TempDir())
	ws := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const runBranch = "tide/run-proposal-1"
	if exit, stderr := stderrAndRun(t, ctx, pushConfig{Mode: "clone", RepoURL: "file://" + bareSrc, Workspace: ws, RunBranch: runBranch}, ""); exit != exitSuccess {
		t.Fatalf("clone exit=%d stderr=%s", exit, stderr)
	}
	createTaskBranchWithFile(t, bareSrc, "operator/replacement", "replacement.json", `{"goal":"replace"}`)
	src, err := gogit.PlainOpen(bareSrc)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := src.Reference(plumbing.NewBranchReferenceName("operator/replacement"), false)
	if err != nil {
		t.Fatal(err)
	}
	const projectUID = "fetch-proposal-uid"
	const secret = "pat-secret-value"
	cfg := pushConfig{Mode: "fetch-proposal", Workspace: ws, ProjectUID: projectUID,
		ProposalRef: "refs/heads/operator/replacement", ProposalCommit: proposal.Hash().String(), BaseSHA: base.String()}
	for attempt := range 2 {
		exit, stderr := stderrAndRun(t, ctx, cfg, "")
		if exit != exitSuccess {
			t.Fatalf("attempt %d exit=%d stderr=%s", attempt, exit, stderr)
		}
		envelope := readProposalEnvelope(t, ws, projectUID, cfg.ProposalCommit)
		if envelope.Kind != envelopeKindProposal || envelope.Reason != pkggit.RescopeProposalRetained || envelope.HeadSHA != cfg.ProposalCommit || envelope.Branch != cfg.ProposalRef || envelope.BaseSHA != cfg.BaseSHA {
			t.Fatalf("attempt %d envelope = %+v", attempt, envelope)
		}
	}
	repo, err := gogit.PlainOpen(filepath.Join(ws, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := pkggit.VerifyRescopeProposal(ctx, repo, projectUID, cfg.ProposalCommit, cfg.BaseSHA); err != nil {
		t.Fatalf("retained proposal: %v", err)
	}
	if branch, err := repo.Reference(plumbing.NewBranchReferenceName(runBranch), false); err != nil || branch.Hash() != base {
		t.Fatalf("run branch moved: %v %v", branch, err)
	}

	missing := cfg
	missing.ProposalRef = "refs/heads/operator/absent"
	missing.ProposalCommit = base.String()
	exit, stderr := stderrAndRun(t, ctx, missing, secret)
	if exit != exitGenericFail || bytes.Contains(stderr, []byte(secret)) {
		t.Fatalf("missing reference exit=%d stderr=%s", exit, stderr)
	}
	if envelope := readProposalEnvelope(t, ws, projectUID, missing.ProposalCommit); envelope.Reason != pkggit.RescopeProposalRefNotFound {
		t.Fatalf("missing reference envelope = %+v", envelope)
	}
	invalid := cfg
	invalid.ProposalRef = "refs/tags/v1"
	if exit, _ := stderrAndRun(t, ctx, invalid, ""); exit != exitInvariant {
		t.Fatalf("tag reference exit=%d", exit)
	}
}

func readProposalEnvelope(t *testing.T, workspace, projectUID, commit string) pushResult {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(workspace, "envelopes", "rescope-proposal", projectUID+"-"+commit+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var result pushResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}
