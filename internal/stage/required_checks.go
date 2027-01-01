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
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// A reserved, opt-in subset of CheckRefs. Ordinary evidence stays descriptive.
// The approved contract pins the test separately from the candidate's tree.
const requiredStageOwner = "stage"
const requiredPrefix = ".tide/required/"
const requiredLimit = 16 << 10

var requiredID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

type requiredCheck struct {
	ID         string   `json:"id"`
	Criterion  string   `json:"criterion"`
	Owner      string   `json:"owner"`
	TestSHA256 string   `json:"testSHA256"`
	Runner     string   `json:"runner"`
	Platform   string   `json:"platform"`
	Timeout    int      `json:"timeoutSeconds"`
	Cases      []string `json:"cases"`
}

type checkReceipt struct {
	Contract     string            `json:"contract"`
	Subject      string            `json:"subject"`
	TestSHA256   string            `json:"testSHA256"`
	Runner       string            `json:"runner"`
	Platform     string            `json:"platform"`
	Status       string            `json:"status"`
	Seconds      float64           `json:"seconds"`
	Results      map[string]string `json:"results"`
	OutputSHA256 string            `json:"outputSHA256"`
}

func checkDocument[T any](raw []byte, v *T) error {
	if len(raw) == 0 || len(raw) > requiredLimit {
		return fmt.Errorf("invalid check document size")
	}
	a, b := inspectManifestJSON(raw, reflect.TypeFor[T]())
	if b != nil {
		return b
	}
	if a != nil {
		return a
	}
	return json.Unmarshal(raw, v)
}

func (c requiredCheck) validate(path, criterion string) error {
	if !requiredID.MatchString(c.ID) || path != requiredPrefix+c.ID+".json" || c.Criterion != criterion || !boundedText(c.Criterion, 64) ||
		(c.Owner != requiredStageOwner && (!strings.HasPrefix(c.Owner, "task/") || !boundedText(strings.TrimPrefix(c.Owner, "task/"), 64))) ||
		!validDigest(c.TestSHA256) || !validDigest(c.Runner) || !boundedText(c.Platform, 64) ||
		c.Timeout < 1 || c.Timeout > 1800 || len(c.Cases) < 1 || len(c.Cases) > 64 {
		return fmt.Errorf("invalid protected check contract %s", path)
	}
	seen := map[string]bool{}
	for _, name := range c.Cases {
		if !boundedText(name, 128) || seen[name] {
			return fmt.Errorf("invalid or repeated case in %s", path)
		}
		seen[name] = true
	}
	return nil
}

func (c requiredCheck) verify(receipt checkReceipt, digest, subject string) error {
	if receipt.Contract != digest || receipt.Subject != subject || receipt.TestSHA256 != c.TestSHA256 || receipt.Runner != c.Runner {
		return fmt.Errorf("check %s has stale or substituted evidence", c.ID)
	}
	if receipt.Platform != c.Platform {
		return fmt.Errorf("check %s requires platform %s", c.ID, c.Platform)
	}
	if receipt.Status != "passed" || receipt.Seconds <= 0 || receipt.Seconds > float64(c.Timeout) || !validDigest(receipt.OutputSHA256) {
		return fmt.Errorf("check %s lacks a successful run within its deadline (%q)", c.ID, firstBytes(receipt.Status, 32))
	}
	if len(receipt.Results) != len(c.Cases) {
		return fmt.Errorf("check %s did not run the required case set", c.ID)
	}
	for _, name := range c.Cases {
		if receipt.Results[name] != "passed" {
			return fmt.Errorf("check %s lacks a pass for %s", c.ID, name)
		}
	}
	return nil
}

// Only the independent runner writes this protected ref, never the executor.
// Immutable blobs keep past subjects available without executing code on the
// controller or reading the checkout. A missing ref means evidence is pending.
func readCheckReceipt(repo *gogit.Repository, digest, subject string) (checkReceipt, error) {
	var receipt checkReceipt
	ref, err := repo.Reference(plumbing.ReferenceName("refs/tide/required-checks/"+digest+"/"+subject), false)
	if err != nil {
		return receipt, err
	}
	if ref.Type() != plumbing.HashReference {
		return receipt, fmt.Errorf("indirect receipt")
	}
	blob, err := repo.BlobObject(ref.Hash())
	if err != nil {
		return receipt, err
	}
	if blob.Size <= 0 || blob.Size > requiredLimit {
		return receipt, fmt.Errorf("receipt size exceeds limit")
	}
	reader, err := blob.Reader()
	if err != nil {
		return receipt, err
	}
	raw, err := io.ReadAll(io.LimitReader(reader, requiredLimit+1))
	closeErr := reader.Close()
	if err != nil {
		return receipt, err
	}
	if closeErr != nil {
		return receipt, closeErr
	}
	err = checkDocument(raw, &receipt)
	return receipt, err
}

// Each contract is checked against the actual child set before a revision
// can run. An unknown owner must never silently defer work to Stage acceptance.
func validateCheckOwners(ctx context.Context, repo *gogit.Repository, plan *tidev1.StagePlanBinding, tasks *ChildManifest[TaskProposal]) error {
	owners := map[string]bool{requiredStageOwner: true}
	if tasks != nil {
		for _, child := range tasks.Children {
			owners["task/"+child.ChildKey] = true
		}
	}
	return visitChecks(ctx, repo, plan, func(c requiredCheck, _ string) error {
		if !owners[c.Owner] {
			return fmt.Errorf("protected check %s names missing owner %s", c.ID, c.Owner)
		}
		return nil
	})
}

func visitChecks(ctx context.Context, repo *gogit.Repository, plan *tidev1.StagePlanBinding, visit func(requiredCheck, string) error) error {
	if plan == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, rule := range plan.Acceptance {
		for _, ref := range rule.CheckRefs {
			if !strings.HasPrefix(ref.Path, requiredPrefix) {
				continue
			}
			if seen[ref.Path] {
				return fmt.Errorf("ambiguous check or subject for %s", ref.Path)
			}
			seen[ref.Path] = true
			raw, err := readGitArtifact(ctx, repo, ref, requiredLimit)
			if err != nil {
				return fmt.Errorf("read required check %s: %w", ref.Path, err)
			}
			var check requiredCheck
			if err := checkDocument(raw, &check); err != nil {
				return err
			}
			if err := check.validate(ref.Path, rule.ID); err != nil {
				return err
			}
			if err := visit(check, ref.SHA256); err != nil {
				return err
			}
		}
	}
	return nil
}

func verifyRequiredChecks(ctx context.Context, repo *gogit.Repository, plan *tidev1.StagePlanBinding, owner, subject string) error {
	return visitChecks(ctx, repo, plan, func(check requiredCheck, digest string) error {
		if !validRootCommit(subject) {
			return fmt.Errorf("invalid subject for %s", check.ID)
		}
		// A Stage checks every obligation again at its final integrated commit.
		if owner != requiredStageOwner && owner != check.Owner {
			return nil
		}
		receipt, err := readCheckReceipt(repo, digest, subject)
		if err != nil {
			return fmt.Errorf("check %s pending on %s: %w", check.ID, subject, err)
		}
		if err := check.verify(receipt, digest, subject); err != nil {
			return err
		}
		return nil
	})
}

func protectedRefs(plan *tidev1.StagePlanBinding) map[string]string {
	pins := map[string]string{}
	if plan != nil {
		for _, rule := range plan.Acceptance {
			for _, ref := range rule.CheckRefs {
				if strings.HasPrefix(ref.Path, requiredPrefix) {
					pins[ref.Path] = rule.ID + "/" + ref.SHA256
				}
			}
		}
	}
	return pins
}

// Only an explicit reviewed rescope can replace an obligation. The review
// names the old contract digest and is retained in SupersededStageRevision.
func preserveChecks(prior, next *tidev1.StagePlanBinding, reason string) error {
	current := protectedRefs(next)
	for path, identity := range protectedRefs(prior) {
		if current[path] == identity {
			continue
		}
		token := "retire " + path + " " + identity + " by "
		reviewed := false
		for line := range strings.SplitSeq(reason, "\n") {
			if after, ok := strings.CutPrefix(line, token); ok {
				actor, why, ok := strings.Cut(after, " because ")
				reviewed = ok && boundedText(actor, 128) && boundedText(why, 2048)
			}
		}
		if !reviewed {
			return fmt.Errorf("required check changed without review: %s", path)
		}
	}
	return nil
}
