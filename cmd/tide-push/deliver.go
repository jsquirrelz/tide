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
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/jsquirrelz/tide/internal/gitleaks"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// envelopeKindDelivery is the Kind deliver-mode envelopes carry. The
// controller accepts a delivery only from this Kind with the exact Project
// UID, branch and commit it asked for.
const envelopeKindDelivery = "DeliveryResult"

// deliveryScanLimit bounds the commits a delivery scans for secrets. Stage
// work descends from the Project base through integrated Task branches, so a
// walk that exceeds it, or reaches a root without the base, is not integrated
// history and fails closed.
const deliveryScanLimit = 4096

// Deliver-mode envelope reasons beyond the shared push vocabulary.
const (
	deliveryReasonAlready      = "already-delivered"
	deliveryReasonNotOnBranch  = "commit-not-on-branch"
	deliveryReasonUnverifiable = "history-unverifiable"
)

// runDeliver pushes the accepted Stage result: origin's run branch is created
// or fast-forwarded to exactly cfg.DeliverCommit, which the local run branch
// must contain. cfg.LastPushedSHA is the commit the previous delivery left on
// origin; any other remote state fails closed (pkggit.DeliverCommit). Every
// commit between the Project base (or that lease) and the delivered commit is
// scanned for secrets first, so a secret added and later removed by an
// executor never leaves the cluster in history. Repeating a delivery that
// landed reports already-delivered.
func runDeliver(ctx context.Context, cfg pushConfig, stderr io.Writer) int {
	pat := os.Getenv("GIT_PAT") // empty PAT is fine for public repos
	exit, reason := runDeliverSteps(ctx, cfg, pat, stderr)
	writeDeliveryEnvelope(cfg, exit, reason)
	return exit
}

func runDeliverSteps(ctx context.Context, cfg pushConfig, pat string, stderr io.Writer) (int, string) {
	switch {
	case cfg.Workspace == "" || cfg.ProjectUID == "" || filepath.Base(cfg.ProjectUID) != cfg.ProjectUID:
		fmt.Fprintf(stderr, "tide-push: deliver requires --workspace and --project-uid\n")
		return exitInvariant, "invalid-request"
	case cfg.Branch == "" || cfg.Branch == "main" || cfg.Branch == "master" || plumbing.NewBranchReferenceName(cfg.Branch).Validate() != nil:
		fmt.Fprintf(stderr, "tide-push: deliver requires a run --branch, got %q\n", cfg.Branch)
		return exitInvariant, "invalid-branch"
	case !plumbing.IsHash(cfg.DeliverCommit) || !plumbing.IsHash(cfg.BaseSHA) || cfg.LastPushedSHA != "" && !plumbing.IsHash(cfg.LastPushedSHA):
		fmt.Fprintf(stderr, "tide-push: deliver requires --deliver-commit and --base-sha commits\n")
		return exitInvariant, "invalid-request"
	}
	repo, err := gogit.PlainOpen(filepath.Join(cfg.Workspace, "repo.git"))
	if err != nil {
		fmt.Fprintf(stderr, "tide-push: deliver open repository: %v\n", err)
		return exitGenericFail, "no-repository"
	}
	stops := []plumbing.Hash{plumbing.NewHash(cfg.BaseSHA)}
	if cfg.LastPushedSHA != "" {
		stops = append(stops, plumbing.NewHash(cfg.LastPushedSHA))
	}
	leaked, err := scanDeliveredHistory(repo, plumbing.NewHash(cfg.DeliverCommit), stops)
	if err != nil {
		fmt.Fprintf(stderr, "tide-push: deliver history: %v\n", err)
		return exitInvariant, deliveryReasonUnverifiable
	}
	if leaked {
		// Never log the diff or finding: they carry the matched secret.
		fmt.Fprintf(stderr, "tide-push: gitleaks: at least one finding in delivered history; refusing delivery\n")
		return exitLeakBlocked, "leak-detected"
	}
	already, err := pkggit.DeliverCommit(ctx, repo, cfg.Branch, cfg.DeliverCommit, cfg.LastPushedSHA, pat)
	switch {
	case err == nil && already:
		return exitSuccess, deliveryReasonAlready
	case err == nil:
		return exitSuccess, ""
	case errors.Is(err, pkggit.ErrDeliveryLeaseRejected):
		fmt.Fprintf(stderr, "tide-push: deliver: %v\n", redactPAT(err.Error(), pat))
		return exitLeaseFailed, "lease-rejected"
	case errors.Is(err, pkggit.ErrDeliveryCommitNotOnBranch):
		fmt.Fprintf(stderr, "tide-push: deliver: %v\n", err)
		return exitInvariant, deliveryReasonNotOnBranch
	}
	exit, reason := classifyPushError(err)
	fmt.Fprintf(stderr, "tide-push: deliver failed (reason=%s): %v\n", reason, redactPAT(err.Error(), pat))
	return exit, reason
}

// scanDeliveredHistory scans each commit reachable from commit, stopping at
// stops, against its first parent. It reports a finding, or an error when the
// walk reaches a root or exceeds deliveryScanLimit.
func scanDeliveredHistory(repo *gogit.Repository, commit plumbing.Hash, stops []plumbing.Hash) (bool, error) {
	seen := map[plumbing.Hash]bool{}
	for _, stop := range stops {
		seen[stop] = true
	}
	queue := []plumbing.Hash{commit}
	for len(queue) > 0 {
		hash := queue[0]
		queue = queue[1:]
		if seen[hash] {
			continue
		}
		seen[hash] = true
		if len(seen) > deliveryScanLimit+len(stops) {
			return false, fmt.Errorf("more than %d commits above the Project base", deliveryScanLimit)
		}
		c, err := repo.CommitObject(hash)
		if err != nil {
			return false, err
		}
		if len(c.ParentHashes) == 0 {
			return false, fmt.Errorf("commit %s reaches a root without the Project base", hash)
		}
		diff, err := computeUnifiedDiff(repo, c.ParentHashes[0], hash)
		if err != nil {
			return false, err
		}
		found, _, err := gitleaks.ScanDiff(diff)
		if err != nil {
			return false, err
		}
		if found {
			return true, nil
		}
		queue = append(queue, c.ParentHashes...)
	}
	return false, nil
}

// writeDeliveryEnvelope writes the deliver result to /dev/termination-log and,
// keyed by Project and commit, to the PVC. Both writes are best-effort, as in
// writeCloneEnvelope; the controller reads only the termination message.
func writeDeliveryEnvelope(cfg pushConfig, exit int, reason string) {
	data, err := json.Marshal(pushResult{APIVersion: envelopeAPIVersion, Kind: envelopeKindDelivery,
		ProjectUID: cfg.ProjectUID, Branch: cfg.Branch, HeadSHA: cfg.DeliverCommit, BaseSHA: cfg.BaseSHA,
		ExitCode: exit, Reason: reason})
	if err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: marshal delivery envelope: %v\n", err)
		return
	}
	if err := os.WriteFile(terminationMessagePath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: write terminationMessage (best-effort): %v\n", err)
	}
	if cfg.ProjectUID == "" || filepath.Base(cfg.ProjectUID) != cfg.ProjectUID || !plumbing.IsHash(cfg.DeliverCommit) {
		return
	}
	envDir := filepath.Join(cfg.Workspace, "envelopes", "delivery")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: mkdir delivery envelope dir %s: %v\n", envDir, err)
		return
	}
	envPath := filepath.Join(envDir, cfg.ProjectUID+"-"+cfg.DeliverCommit+".json")
	if err := os.WriteFile(envPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "tide-push: write delivery envelope %s: %v\n", envPath, err)
	}
}
