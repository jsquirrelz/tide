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
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskInspection selects a single settled check. A challenge preview never
// exports file contents and always uses the checked tree.
type TaskInspection struct {
	Namespace    string             `json:"namespace"`
	Task         string             `json:"task"`
	Target       VerificationTarget `json:"target"`
	OutputSHA256 string             `json:"outputSHA256"`
	Tree         string             `json:"tree"`
	Source       *SourceRange       `json:"source,omitempty"`
	Challenge    *TaskChallenge     `json:"challenge,omitempty"`
}

type InspectedSource struct {
	SourceRange
	Blob   string `json:"blob"`
	SHA256 string `json:"sha256"`
	Lines  int    `json:"lines"`
	Text   string `json:"text"`
}

type TaskEvidence struct {
	Request   TaskInspection   `json:"request"`
	Base      string           `json:"base"`
	Candidate string           `json:"candidate"`
	Checked   string           `json:"checked"`
	Commands  []string         `json:"commands"`
	Source    *InspectedSource `json:"source,omitempty"`
	Proof     []string         `json:"proof,omitempty"`
}

// InspectTask fences the live membership on either side of one repository
// observation. A failed fence must discard even a previously successful read.
func InspectTask(ctx context.Context, r client.Reader, repo *gogit.Repository, q TaskInspection) (*TaskEvidence, error) {
	var task tidev1.Task
	key := client.ObjectKey{Namespace: q.Namespace, Name: q.Task}
	if err := r.Get(ctx, key, &task); err != nil {
		return nil, err
	}
	if err := checkSelection(ctx, r, &task, q.Target, q.OutputSHA256); err != nil {
		return nil, err
	}
	ev, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (*TaskEvidence, error) {
		return q.inspect(ctx, view, &task)
	})
	if err != nil {
		return nil, err
	}
	if err := checkSelection(ctx, r, &task, q.Target, q.OutputSHA256); err != nil {
		return nil, err
	}
	return ev, nil
}

func (q TaskInspection) inspect(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (*TaskEvidence, error) {
	in, err := ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return nil, err
	}
	e := task.Status.StageCheckExecution
	_, s, err := ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, in.Subject.Task, e.ID)
	if err != nil || !reflect.DeepEqual(&s.Execution, e) {
		return nil, fmt.Errorf("check settlement differs from acknowledgement")
	}
	out, err := ReadTaskCheckOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return nil, err
	}
	result := out.StageTaskCheck
	if result == nil || result.InfrastructureFailure != "" || out.Verdict == nil {
		return nil, fmt.Errorf("require completed integration")
	}
	if err := verifyCheckedTree(repo, result); err != nil {
		return nil, err
	}
	ev := &TaskEvidence{Request: q, Base: in.BaseCommit, Candidate: in.CandidateCommit, Checked: result.CheckedCommit, Commands: commandFacts(result, in.Subject.Prompt)}
	commit := map[string]string{"base": ev.Base, "candidate": ev.Candidate, "checked": ev.Checked}[q.Tree]
	if !validRootCommit(commit) {
		return nil, fmt.Errorf("tree must be base, candidate or checked")
	}
	if q.Challenge != nil {
		if q.Source != nil || q.Tree != "checked" || q.Challenge.Target != q.Target || q.Challenge.OutputSHA256 != q.OutputSHA256 || in.Review != nil {
			return nil, fmt.Errorf("require one original checked verdict")
		}
		if err := q.Challenge.checkTask(task, false); err != nil {
			return nil, err
		}
		if err := firstExecutorCheck(ctx, repo, task); err != nil {
			return nil, err
		}
		if protected, err := ReviewRequested(repo, e); err != nil || protected {
			return nil, fmt.Errorf("conflicting protected review")
		}
		if err := challengeAllowance(in, e, time.Now()); err != nil {
			return nil, err
		}
		if err := in.rebuildReview(ctx, repo, task, e.ID, q.Challenge); err != nil {
			return nil, err
		}
		ev.Proof = in.Review.Proof
	} else if q.Source != nil {
		ev.Source, err = readCheckedSource(repo, commit, *q.Source)
		if err != nil {
			return nil, err
		}
	}
	return ev, nil
}

func challengeAllowance(in *TaskCheckInput, e *tidev1.StageTaskCheckExecution, now time.Time) error {
	policy := in.Subject.Policy.Policy
	if policy == nil || policy.Integration == nil || policy.Integration.MaxInfrastructureAttempts == nil || *policy.Integration.MaxInfrastructureAttempts < 2 ||
		policy.Verification == nil || policy.Verification.MaxDuration == nil || e.SettledCostCents == nil {
		return fmt.Errorf("no independent check allowance")
	}
	v := policy.Verification
	if !now.Before(e.RequestedAt.Add(v.MaxDuration.Duration)) || v.BudgetCents != nil && *e.SettledCostCents >= *v.BudgetCents {
		return fmt.Errorf("original check duration or budget exhausted")
	}
	return nil
}

func commandFacts(r *dispatch.StageTaskCheckResult, instructions string) []string {
	commands := slices.Clone(r.Commands)
	if r.IntegrationGateResult != nil {
		commands = append(commands, *r.IntegrationGateResult)
	}
	facts := make([]string, 0, len(commands))
	for i, cmd := range commands {
		kind := "command"
		if i == len(r.Commands) {
			kind = "integration"
		}
		fact := fmt.Sprintf("%s #%d sha256=%s exit=%d receipt=%s", kind, i+1, dispatch.CommandDigest(cmd.Command), cmd.ExitCode, cmd.ReceiptSHA256)
		// Locate literal matches without copying potentially sensitive shell text
		// into inspection results, retained proof or the model's instructions.
		if prefix, _, ok := strings.Cut(instructions, cmd.Command); ok && cmd.Command != "" {
			fact += fmt.Sprintf(" exact literal in Task instructions at line %d byte %d length %d bytes", 1+strings.Count(prefix, "\n"), len(prefix)-strings.LastIndexByte(prefix, '\n'), len(cmd.Command))
		}
		facts = append(facts, fact)
	}
	return facts
}

func verifyCheckedTree(repo *gogit.Repository, r *dispatch.StageTaskCheckResult) error {
	ref, err := repo.Reference(taskCheckpointRef(r.ID), false)
	if err != nil || ref.Type() != plumbing.HashReference || ref.Hash().String() != r.CheckedCommit {
		return fmt.Errorf("checked commit ref changed")
	}
	commit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return err
	}
	if r.BaseCommit == r.CandidateCommit {
		if r.CheckedCommit != r.BaseCommit {
			return fmt.Errorf("no-change checkpoint changed")
		}
	} else if len(commit.ParentHashes) != 2 || commit.ParentHashes[0].String() != r.BaseCommit || commit.ParentHashes[1].String() != r.CandidateCommit {
		return fmt.Errorf("checked parents changed")
	}
	return nil
}

func readCheckedSource(repo *gogit.Repository, commit string, s SourceRange) (*InspectedSource, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	obj, err := repo.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		return nil, err
	}
	tree, err := obj.Tree()
	if err != nil {
		return nil, err
	}
	file, err := tree.File(s.Path)
	const maxSize = 4 << 20
	if err != nil || file.Mode != filemode.Regular && file.Mode != filemode.Executable || file.Size < 1 || file.Size > maxSize {
		return nil, fmt.Errorf("expected a tracked regular file of 1 byte to 4 MiB")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxSize+1))
	closeErr := reader.Close()
	if err != nil || closeErr != nil || int64(len(data)) != file.Size || plumbing.ComputeHash(plumbing.BlobObject, data) != file.Hash || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("expected an intact UTF-8 text blob")
	}
	lines := bytes.Count(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) + 1
	if s.End > lines {
		return nil, fmt.Errorf("source has %d lines", lines)
	}
	var excerpt []byte
	i := 0
	for line := range bytes.SplitAfterSeq(data, []byte("\n")) {
		i++
		if i >= s.Start {
			excerpt = append(excerpt, line...)
		}
		if i == s.End {
			break
		}
	}
	if len(excerpt) > 64<<10 {
		return nil, fmt.Errorf("excerpt exceeds 64 KiB")
	}
	return &InspectedSource{SourceRange: s, Blob: file.Hash.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256(excerpt)), Lines: lines, Text: string(excerpt)}, nil
}
