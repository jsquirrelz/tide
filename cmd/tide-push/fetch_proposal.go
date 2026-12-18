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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	gogit "github.com/go-git/go-git/v5"

	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// envelopeKindProposal is the Kind fetch-proposal envelopes carry. Reason is
// one of the pkg/git RescopeProposal* values; the controller re-reads Git
// before trusting a retained result.
const envelopeKindProposal = "RescopeProposalResult"

// runFetchProposal retains one Project-authored replacement commit in the
// local bare repository for Stage rescope. It uses go-git only, runs no gc,
// and changes no branch. Every exit writes a RescopeProposalResult envelope.
func runFetchProposal(ctx context.Context, cfg pushConfig, stderr io.Writer) int {
	pat := os.Getenv("GIT_PAT") // empty PAT is fine for public repos
	var err error
	if cfg.Workspace == "" || cfg.ProjectUID == "" {
		err = fmt.Errorf("%w: requires --workspace and --project-uid", pkggit.ErrInvalidRescopeProposal)
	} else if repo, openErr := gogit.PlainOpen(filepath.Join(cfg.Workspace, "repo.git")); openErr != nil {
		err = openErr
	} else {
		err = pkggit.RetainRescopeProposal(ctx, repo, pat, cfg.ProjectUID, cfg.ProposalRef, cfg.ProposalCommit, cfg.BaseSHA)
	}
	reason := pkggit.RescopeProposalReason(err)
	exit := exitGenericFail
	switch reason {
	case pkggit.RescopeProposalRetained:
		exit = exitSuccess
	case pkggit.RescopeProposalInvalidRequest:
		exit = exitInvariant
	case pkggit.RescopeProposalFetchFailed:
		exit = classifyGitError(err)
	}
	writeProposalEnvelope(cfg, exit, reason)
	if err != nil {
		fmt.Fprintf(stderr, "tide-push: fetch-proposal %s: %v\n", reason, redactPAT(err.Error(), pat))
	}
	return exit
}

// writeProposalEnvelope writes the fetch-proposal result to
// /dev/termination-log and, keyed by Project and commit, to the PVC.
// Both writes are best-effort, as in writeCloneEnvelope.
func writeProposalEnvelope(cfg pushConfig, exit int, reason string) {
	data, err := json.Marshal(pushResult{APIVersion: envelopeAPIVersion, Kind: envelopeKindProposal,
		ProjectUID: cfg.ProjectUID, Branch: cfg.ProposalRef, HeadSHA: cfg.ProposalCommit, BaseSHA: cfg.BaseSHA,
		ExitCode: exit, Reason: reason})
	if err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: marshal proposal envelope: %v\n", err)
		return
	}
	if err := os.WriteFile(terminationMessagePath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: write terminationMessage (best-effort): %v\n", err)
	}
	if cfg.ProjectUID == "" || filepath.Base(cfg.ProjectUID) != cfg.ProjectUID ||
		filepath.Base(cfg.ProposalCommit) != cfg.ProposalCommit {
		return
	}
	envDir := filepath.Join(cfg.Workspace, "envelopes", "rescope-proposal")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: mkdir proposal envelope dir %s: %v\n", envDir, err)
		return
	}
	envPath := filepath.Join(envDir, cfg.ProjectUID+"-"+cfg.ProposalCommit+".json")
	if err := os.WriteFile(envPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: write proposal envelope %s: %v\n", envPath, err)
	}
}
