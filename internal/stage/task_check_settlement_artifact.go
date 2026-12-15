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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const taskCheckSettlementPath = "check-settlement.json"
const taskCheckSettlementReferencePrefix = "refs/tide/task-check-settlements/"

// ErrTaskCheckSettlementMissing denotes absence of the direct archive reference only.
var ErrTaskCheckSettlementMissing = errors.New("task settlement archive absent")

// TaskCheckSettlement retains an independent acknowledged charge, never a second money ledger.
// Ancestry is the original input's ownership proof; nil preserves legacy absence.
type TaskCheckSettlement struct {
	Version   int                            `json:"version"`
	Namespace string                         `json:"namespace"`
	Project   tidev1.ScopeRef                `json:"project"`
	Task      tidev1.ScopeRef                `json:"task"`
	Ancestry  []TaskInputAncestor            `json:"ancestry,omitempty"`
	Execution tidev1.StageTaskCheckExecution `json:"execution"`
}

// TaskCheckSettlementWriter requires the original Project Lease and cleared pending
// transaction in Check. Deleting owners are permitted while still protected.
type TaskCheckSettlementWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Task) error
}

func (w TaskCheckSettlementWriter) Persist(ctx context.Context, expected *tidev1.Task) (*tidev1.StageArtifactRef, error) {
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Spec.ProjectRef == nil || expected.Status.StageCheckExecution == nil {
		return nil, fmt.Errorf("task settlement requires observed identity and authoritative storage")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return nil, fmt.Errorf("task settlement requires valid author identity")
	}
	input, err := ReadTaskCheckExecutionInput(ctx, w.Repository, expected)
	if err != nil {
		return nil, err
	}
	record := &TaskCheckSettlement{Version: 1, Namespace: expected.Namespace, Project: *expected.Spec.ProjectRef, Task: input.Subject.Task, Ancestry: input.Subject.Ancestry, Execution: *expected.Status.StageCheckExecution.DeepCopy()}
	if err := validateTaskCheckSettlement(ctx, w.Repository, record); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(record)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("task settlement exceeds byte bound")
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var current tidev1.Task
		if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
			return err
		}
		if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || !reflect.DeepEqual(current.Spec.ProjectRef, expected.Spec.ProjectRef) || !reflect.DeepEqual(current.Spec.StageRef, expected.Spec.StageRef) || !reflect.DeepEqual(current.Status.StageCheckExecution, expected.Status.StageCheckExecution) || !reflect.DeepEqual(current.Status.StageExecution, expected.Status.StageExecution) {
			return fmt.Errorf("task changed during settlement retention")
		}
		return w.Check(ctx, current.DeepCopy())
	}
	if err := check(); err != nil {
		return nil, err
	}
	if err := w.retain(ctx, record, raw, check); err != nil {
		return nil, err
	}
	ref, saved, err := ReadTaskCheckSettlement(ctx, w.Repository, record.Namespace, record.Project, record.Task, record.Execution.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(record, saved) {
		return nil, fmt.Errorf("task settlement readback changed")
	}
	if err := check(); err != nil {
		return nil, err
	}
	return ref, nil
}

func (w TaskCheckSettlementWriter) retain(ctx context.Context, record *TaskCheckSettlement, raw []byte, check func() error) error {
	_, existing, err := ReadTaskCheckSettlement(ctx, w.Repository, record.Namespace, record.Project, record.Task, record.Execution.ID)
	if err == nil {
		if !reflect.DeepEqual(existing, record) {
			return fmt.Errorf("task settlement retained receipt conflicts with current charge")
		}
		return nil
	}
	if !errors.Is(err, ErrTaskCheckSettlementMissing) {
		return err
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(record.Execution.Input.Commit))
	if err != nil {
		return err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{taskCheckSettlementPath: raw})
	if err != nil {
		return err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Task settlement " + record.Execution.ID + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return err
	}
	name := taskCheckSettlementReference(record.Task.UID, record.Execution.ID)
	hashes = append(hashes, treeHash, hash)
	if err := shareRootArtifactDirectories(ctx, w.Repository, name, hashes...); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if err := retainRootArtifact(ctx, w.Repository, name, hash); err != nil {
		return err
	}
	return nil
}

func taskCheckSettlementReference(uid, id string) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-check-settlements/%x/%x", sha256.Sum256([]byte(uid)), sha256.Sum256([]byte(id))))
}

// ReadTaskCheckSettlement verifies the retained charge and original input without
// consulting live Task/Stage objects. Absence is never a zero-cost receipt.
func ReadTaskCheckSettlement(ctx context.Context, repo *gogit.Repository, namespace string, project, task tidev1.ScopeRef, id string) (*tidev1.StageArtifactRef, *TaskCheckSettlement, error) {
	if repo == nil || !boundedText(namespace, 63) || project.Kind != kindProject || task.Kind != kindTask || !boundedText(project.UID, 128) || !boundedText(task.UID, 128) || !boundedText(id, 253) {
		return nil, nil, fmt.Errorf("invalid Task settlement identity")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	retained, err := repo.Reference(taskCheckSettlementReference(task.UID, id), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil, ErrTaskCheckSettlementMissing
	}
	if err != nil {
		return nil, nil, err
	}
	ref, record, err := readTaskCheckSettlementReference(ctx, repo, retained)
	if err != nil {
		return nil, nil, err
	}
	if record.Namespace != namespace || record.Project != project || record.Task != task || record.Execution.ID != id {
		return nil, nil, fmt.Errorf("task settlement owner changed")
	}
	return ref, record, nil
}

func readTaskCheckSettlementReference(ctx context.Context, repo *gogit.Repository, retained *plumbing.Reference) (*tidev1.StageArtifactRef, *TaskCheckSettlement, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if retained.Type() != plumbing.HashReference {
		return nil, nil, fmt.Errorf("task settlement reference is not direct")
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, nil, err
	}
	file, err := commit.File(taskCheckSettlementPath)
	if err != nil {
		return nil, nil, err
	}
	if file.Size > plannerInputMaxBytes {
		return nil, nil, fmt.Errorf("task settlement exceeds byte bound")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = reader.Close() }()
	raw, err := io.ReadAll(io.LimitReader(reader, plannerInputMaxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(raw) > plannerInputMaxBytes || !utf8.Valid(raw) {
		return nil, nil, fmt.Errorf("invalid Task settlement encoding")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[TaskCheckSettlement]())
	if err := manifestJSONErr; err != nil {
		return nil, nil, err
	}
	var record TaskCheckSettlement
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, nil, err
	}
	if retained.Name() != taskCheckSettlementReference(record.Task.UID, record.Execution.ID) {
		return nil, nil, fmt.Errorf("task settlement reference does not match receipt identity")
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != record.Execution.Input.Commit {
		return nil, nil, fmt.Errorf("task settlement input lineage changed")
	}
	if err := validateTaskCheckSettlement(ctx, repo, &record); err != nil {
		return nil, nil, err
	}
	return &tidev1.StageArtifactRef{Path: taskCheckSettlementPath, Commit: retained.Hash().String(), SHA256: plannerInputDigest(raw), SourceUID: record.Task.UID, ExecutionID: record.Execution.ID}, &record, nil
}

func validateTaskCheckSettlement(ctx context.Context, repo *gogit.Repository, record *TaskCheckSettlement) error {
	_, err := observeNativeRead(ctx, repo, func(observed *gogit.Repository) (bool, error) {
		err := validateObservedTaskCheckSettlement(ctx, observed, record)
		return err == nil, err
	})
	return err
}

func validateObservedTaskCheckSettlement(ctx context.Context, repo *gogit.Repository, record *TaskCheckSettlement) error {
	e := &record.Execution
	if record.Version != 1 || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents < 0 || e.Reservation == nil {
		return fmt.Errorf("task settlement requires acknowledged exact charge")
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: record.Task.Name, Namespace: record.Namespace, UID: types.UID(record.Task.UID)}, Spec: tidev1.TaskSpec{ProjectRef: &record.Project, StageRef: &e.Parent}, Status: tidev1.TaskStatus{StageCheckExecution: e}}
	input, err := ReadTaskCheckInputArtifact(ctx, repo, record.Task, e.Input)
	if err != nil {
		return err
	}
	task.Status.StageExecution = input.Executor.DeepCopy()
	if err := validateTaskCheckExecution(task, e); err != nil {
		return err
	}
	input, err = ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	if input.Subject.Task != record.Task || !reflect.DeepEqual(input.Subject.Ancestry, record.Ancestry) {
		return fmt.Errorf("task settlement ancestry differs from retained input")
	}
	if e.Output != nil {
		out, err := ReadTaskCheckOutput(ctx, repo, task, *e.Output)
		if err != nil {
			return err
		}
		if e.State == plannerCompleted && (out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted) || e.State == plannerFailed && out.ExitCode == 0 {
			return fmt.Errorf("task check settlement outcome differs from retained transport")
		}
	}

	return nil
}
