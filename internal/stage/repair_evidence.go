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
	"slices"
	"strings"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrRepairEvidence holds the checked candidate without spending another attempt.
var ErrRepairEvidence = errors.New("repair held pending independent evidence of an in-scope defect")

func validRepairCause(c *dispatch.RepairCause, owner, id string) bool {
	return c != nil && c.Owner == owner && owner != "" && validRootCommit(c.CheckedCommit) && strings.HasPrefix(c.Evidence, id+"/") && boundedText(c.Expected, 4096) && boundedText(c.Observed, 4096) && boundedText(c.Criterion, 128) && len(c.Preserve) > 0
}

// SupportedRepairCauses constructs fresh instructions from mechanical results and
// confirmed observations only. Free-form findings and suggested fixes grant no
// authority. Existing retained inputs are reconstructed by their original version.
func SupportedRepairCauses(out dispatch.EnvelopeOut, owner string, paths []string, limit, size int) ([]dispatch.RepairFinding, error) {
	if out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictRepairable || out.ExitCode != 0 || out.Git == nil || (out.StageTaskCheck == nil) == (out.StageOutcomeCheck == nil) {
		return nil, ErrRepairEvidence
	}
	var commands []dispatch.StageTaskCommandResult
	var gate *dispatch.StageTaskCommandResult
	var reqs []dispatch.StageCheckRequirement
	var id, commit string
	if r := out.StageTaskCheck; r != nil {
		if err := r.ValidateEvidence(out.Verdict.Verdict); err != nil {
			return nil, ErrRepairEvidence
		}
		id, commit, commands, gate, reqs = r.ID, r.CheckedCommit, slices.Clone(r.Commands), r.IntegrationGateResult, r.Requirements
	} else {
		r := out.StageOutcomeCheck
		if dispatch.ValidateStageCheckEvidence(r.Requirements, out.Verdict.Verdict) != nil {
			return nil, ErrRepairEvidence
		}
		id, commit, commands, gate, reqs = r.ID, r.CheckedCommit, slices.Clone(r.Commands), r.IntegrationGateResult, r.Requirements
	}
	if id == "" || out.AttemptID != id || out.Git.HeadSHA != commit || len(commands) == 0 {
		return nil, ErrRepairEvidence
	}
	if gate != nil {
		commands = append(commands, *gate)
	}
	var preserve []string
	for _, c := range commands {
		preserve = append(preserve, dispatch.CommandDigest(c.Command))
	}
	var findings []dispatch.RepairFinding
	add := func(rule, ref, expected, observed, summary string, affected []string) error {
		cause := &dispatch.RepairCause{Criterion: rule, Owner: owner, CheckedCommit: commit, Evidence: id + "/" + ref, Expected: expected, Observed: observed, Paths: affected, Preserve: preserve}
		if !validRepairCause(cause, owner, id) || len(findings) >= limit || len(summary) > size {
			return ErrRepairEvidence
		}
		findings = append(findings, dispatch.RepairFinding{Severity: "blocker", Summary: summary, Cause: cause})
		return nil
	}
	for i, c := range commands {
		if c.ExitCode == 0 {
			continue
		}
		if c.ExitCode < 1 || c.ExitCode >= 124 {
			return nil, ErrRepairEvidence
		}
		for _, signal := range []string{"setup failed", "connection refused", "command not found", "no such host", "cannot connect to", "network is unreachable", "0 tests ran", "no tests ran", "no tests to run", "timed out", "deadline exceeded", "permission denied", "no space left on device", "no module named"} {
			if strings.Contains(strings.ToLower(c.OutputTail), signal) {
				return nil, ErrRepairEvidence
			}
		}
		kind := "Failed check"
		if gate != nil && i == len(commands)-1 {
			kind = "Failed integration gate"
		}
		ref := fmt.Sprintf("commands/%d", i+1)
		if err := add(ref, ref, "exit 0", fmt.Sprintf("exit %d", c.ExitCode), FailedCommandCause(kind, c, size), paths); err != nil {
			return nil, err
		}
	}
	if err := addObservedConflicts(reqs, paths, out.StageTaskCheck != nil, id, commit, size, add); err != nil {
		return nil, err
	}
	if len(findings) == 0 {
		return nil, ErrRepairEvidence
	}
	return findings, nil
}

func addObservedConflicts(reqs []dispatch.StageCheckRequirement, paths []string, task bool, id, commit string, size int, add func(string, string, string, string, string, []string) error) error {
	for i, r := range reqs {
		for j, o := range r.Observations {
			if o.Outcome != dispatch.StageCheckConflicts || o.Kind != "assertion" && o.Kind != "content" || o.Path == "" || o.Guessed != "" || o.Sentence < 1 || o.Sentence > len(r.Sentences) || !slices.Contains(o.Sentences, o.Sentence) {
				continue
			}
			if task && !slices.Contains(paths, o.Path) {
				continue
			}
			expected := r.Sentences[o.Sentence-1]
			ref := fmt.Sprintf("requirements/%d/observations/%d", i+1, j+1)
			summary := fmt.Sprintf("%s in %s. Expected %s Observed %s (%s).", r.ID, o.Path, expected, o.Result, o.Situation)
			if len(summary) > size {
				summary = firstBytes(fmt.Sprintf("Review confirmed conflict %s/%s on %s.", id, ref, commit), size)
			}
			if err := add(r.ID, ref, expected, o.Result, summary, []string{o.Path}); err != nil {
				return err
			}
		}
	}
	return nil
}
