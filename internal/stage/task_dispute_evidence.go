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
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// A request can select a repair only while publishing a new intent. For an
// existing intent, recover the operator's selection from the immutable input.
// The caller compares the entire rebuilt input with that retained snapshot.
func disputeSelection(repo *gogit.Repository, task *tidev1.Task, source TaskRepairSource) (TaskDispute, error) {
	var d TaskDispute
	check := task.Status.StageCheckExecution
	if source.version != 0 {
		if source.version < taskInputVersion || len(source.retained) == 0 {
			return d, ErrRepairEvidence
		}
		target, err := verificationTarget(task)
		if err != nil {
			return d, err
		}
		d.Target, d.OutputSHA256 = target, check.Output.SHA256
		for _, f := range source.retained {
			if f.Cause == nil || len(f.Cause.Paths) != 1 {
				return d, ErrRepairEvidence
			}
			d.Reason = f.Cause.Observed
			if path := f.Cause.Paths[0]; !slices.Contains(d.Paths, path) {
				d.Paths = append(d.Paths, path)
			}
		}
		return d, d.Validate()
	}
	raw := task.Annotations[disputeAnnotation]
	if raw == "" || json.Unmarshal([]byte(raw), &d) != nil || d.Target.ExecutionID != check.ID {
		return d, ErrTaskNotRepairable
	}
	encoded, err := json.Marshal(d)
	if err != nil || string(encoded) != raw || d.checkTask(task) != nil {
		return d, ErrRepairEvidence
	}
	review, err := ReviewRequested(repo, check)
	if err != nil {
		return d, err
	}
	if review || selectedChallenge(task) != nil {
		return d, fmt.Errorf("%w: conflicting independent reconsideration", ErrRepairEvidence)
	}
	return d, nil
}

// Only a resolved dispute with a complete passing invocation ledger can be
// returned. The selected requirement, path and checkpoint come from the
// authenticated check. No verifier-suggested edits are forwarded.
func (d TaskDispute) passingCommands(out dispatch.EnvelopeOut) ([]string, error) {
	r := out.StageTaskCheck
	if r == nil || r.ID != d.Target.ExecutionID || r.InfrastructureFailure != "" || out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictBlocked || len(r.CommandDigests) == 0 || r.ValidateInvocations(dispatch.VerdictBlocked) != nil {
		return nil, ErrRepairEvidence
	}
	disputed := false
	for _, f := range out.Verdict.Findings {
		if strings.EqualFold(f.Severity, "blocker") {
			if f.Dimension != "disputed-requirement" {
				return nil, ErrRepairEvidence
			}
			disputed = true
		}
	}
	if !disputed {
		return nil, ErrRepairEvidence
	}
	commands := slices.Clone(r.Commands)
	if r.IntegrationGateResult != nil {
		commands = append(commands, *r.IntegrationGateResult)
	}
	preserve := make([]string, 0, len(commands))
	for _, c := range commands {
		if c.ExitCode != 0 {
			return nil, ErrRepairEvidence
		}
		preserve = append(preserve, dispatch.CommandDigest(c.Command))
	}
	return preserve, nil
}

func (d TaskDispute) findings(out dispatch.EnvelopeOut, declared []string) ([]dispatch.RepairFinding, error) {
	preserve, err := d.passingCommands(out)
	if err != nil {
		return nil, err
	}
	r := out.StageTaskCheck
	matched := map[string]bool{}
	var findings []dispatch.RepairFinding
	for i, req := range r.Requirements {
		for j, o := range req.Observations {
			if o.Outcome != dispatch.StageCheckDisputed || !slices.Contains(d.Paths, o.Path) {
				continue
			}
			if !slices.Contains(declared, o.Path) || o.Guessed != "" || o.Sentence < 1 || o.Sentence > len(req.Sentences) || !slices.Contains(o.Sentences, o.Sentence) || len(findings) >= taskRepairFindingsMaxCount {
				return nil, ErrRepairEvidence
			}
			cause := &dispatch.RepairCause{
				Owner: d.Target.UID, Criterion: req.ID, CheckedCommit: r.CheckedCommit,
				Paths: []string{o.Path}, Preserve: preserve, Expected: req.Sentences[o.Sentence-1],
				Observed: d.Reason, Evidence: fmt.Sprintf("%s/requirements/%d/observations/%d/operator/%s", r.ID, i+1, j+1, d.OutputSHA256),
			}
			if !validRepairCause(cause, d.Target.UID, r.ID) {
				return nil, ErrRepairEvidence
			}
			matched[o.Path] = true
			findings = append(findings, dispatch.RepairFinding{Severity: "blocker", Cause: cause, Summary: "Operator reviewed a disputed requirement. Repair the recorded gap within the approved Task and preserve passing checks."})
		}
	}
	if len(matched) != len(d.Paths) || len(findings) == 0 {
		return nil, ErrRepairEvidence
	}
	return findings, nil
}

// OperatorRequested distinguishes an explicit return from an automatic repair.
func (r *TaskRepair) OperatorRequested() bool {
	return r.CheckID != "" && len(r.Findings) > 0 && r.Findings[0].Cause != nil && strings.Contains(r.Findings[0].Cause.Evidence, "/operator/")
}
