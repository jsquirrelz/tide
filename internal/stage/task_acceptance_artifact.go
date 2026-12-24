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
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const taskAcceptancePath = "acceptance.json"

// ErrTaskAcceptanceMissing means the exact per-attempt direct reference is absent.
var ErrTaskAcceptanceMissing = errors.New("task acceptance receipt absent")

// TaskAcceptanceWriter retains acceptance only after current containing
// admission/approval, input, output, settlement, integration and check validation.
// Check MUST fence the original Project Lease and authenticate independent
// stopped integration/check Jobs and their exact inputs/results. A nil callback
// fails closed. No production controller invokes this writer before qualification.
type TaskAcceptanceWriter struct {
	Tidepool                *TidepoolDecision
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Task, *TaskAcceptance) error
}

// TaskAcceptanceRecorded reports whether the direct receipt reference of the
// Task attempt exists. It reads one reference and authenticates nothing, so
// only an observed absence is a fact, and it only means "not yet".
func TaskAcceptanceRecorded(repo *gogit.Repository, taskUID, id string) (bool, error) {
	if repo == nil {
		return false, fmt.Errorf("task acceptance observation requires a repository")
	}
	_, err := repo.Reference(taskAcceptanceReference(taskUID, id), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, nil
	}
	return err == nil, err
}

func taskAcceptanceReference(uid, id string) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-acceptances/%x/%x", sha256.Sum256([]byte(uid)), sha256.Sum256([]byte(id))))
}

func (w TaskAcceptanceWriter) Persist(ctx context.Context, expected *tidev1.Task, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) (*tidev1.StageArtifactRef, error) {
	if err := w.validateConfiguration(expected); err != nil {
		return nil, err
	}
	return w.persist(ctx, expected, integration, verification)
}

func (w TaskAcceptanceWriter) validateConfiguration(expected *tidev1.Task) error {
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.Spec.ProjectRef == nil || expected.Status.StageExecution == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return fmt.Errorf("task acceptance requires observed identity, repository and independent authority checks")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return fmt.Errorf("task acceptance requires valid author identity")
	}
	return nil
}

func (w TaskAcceptanceWriter) persist(ctx context.Context, expected *tidev1.Task, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) (*tidev1.StageArtifactRef, error) {
	record := &TaskAcceptance{Version: 1, Tidepool: w.Tidepool, Namespace: expected.Namespace, Project: *expected.Spec.ProjectRef, Task: tidev1.ScopeRef{Kind: kindTask, Name: expected.Name, UID: string(expected.UID)}, Execution: *expected.Status.StageExecution.DeepCopy(), Integration: integration, Verification: verification}
	raw, err := canonicalJSON(record)
	if err != nil {
		return nil, err
	}
	// Own callback inputs and enforce transport bounds before any authority call.
	record, err = decodeTaskAcceptance(raw)
	if err != nil {
		return nil, err
	}
	check := func() error {
		var current tidev1.Task
		if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
			return err
		}
		if err := FenceVersion("task changed during acceptance retention", expected, &current, reflect.DeepEqual(current.Status.StageExecution, &record.Execution)); err != nil {
			return err
		}
		input, ancestry, err := verifyTaskAcceptanceMembership(ctx, w.Reader, w.Repository, &current, record)
		if err != nil {
			return err
		}
		if err := verifyTaskAcceptanceBranch(ctx, w.Repository, input.Branch, record); err != nil {
			return err
		}
		copy, err := decodeTaskAcceptance(raw)
		if err != nil {
			return err
		}
		if err := w.Check(ctx, current.DeepCopy(), copy); err != nil {
			return err
		}
		if err := fenceTaskApprovalAncestry(ctx, w.Reader, &current, ancestry); err != nil {
			return err
		}
		return verifyTaskAcceptanceBranch(ctx, w.Repository, input.Branch, record)
	}
	if err := check(); err != nil {
		return nil, err
	}
	ref, previous, err := ReadTaskAcceptance(ctx, w.Repository, record.Namespace, record.Project, record.Task, record.Execution.ID)
	if err == nil {
		if !reflect.DeepEqual(previous, record) {
			return nil, fmt.Errorf("task acceptance conflicts with retained evidence")
		}
		return ref, check()
	}
	if !errors.Is(err, ErrTaskAcceptanceMissing) {
		return nil, err
	}
	if err := w.retain(ctx, record, raw, check); err != nil {
		return nil, err
	}
	ref, previous, err = ReadTaskAcceptance(ctx, w.Repository, record.Namespace, record.Project, record.Task, record.Execution.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(previous, record) {
		return nil, fmt.Errorf("task acceptance readback changed")
	}
	return ref, check()
}

func (w TaskAcceptanceWriter) retain(ctx context.Context, record *TaskAcceptance, raw []byte, check func() error) error {
	base, err := w.Repository.CommitObject(plumbing.NewHash(record.Execution.Input.Commit))
	if err != nil {
		return err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{taskAcceptancePath: raw})
	if err != nil {
		return err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash, plumbing.NewHash(record.Integration.IntegratedCommit)}, Message: "tide: Task acceptance " + record.Execution.ID + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return err
	}
	name := taskAcceptanceReference(record.Task.UID, record.Execution.ID)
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

func decodeTaskAcceptance(raw []byte) (*TaskAcceptance, error) {
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("task acceptance exceeds byte bound")
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid Task acceptance encoding")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[TaskAcceptance]())
	if err := manifestJSONErr; err != nil {
		return nil, err
	}
	var record TaskAcceptance
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	return &record, nil
}

// ReadTaskAcceptance needs no live Jobs or mutable checkout. It verifies the
// direct retention ref, content, exact input/output/charge and check provenance.
// It reads historical acceptance; current membership/approval are separate.
func ReadTaskAcceptance(ctx context.Context, repo *gogit.Repository, namespace string, project, task tidev1.ScopeRef, id string) (*tidev1.StageArtifactRef, *TaskAcceptance, error) {
	ctx = nativeAcceptanceContext(ctx, repo)
	if repo == nil || !boundedText(namespace, 63) || project.Kind != kindProject || task.Kind != kindTask || !boundedText(project.UID, 128) || !boundedText(task.UID, 128) || !boundedText(id, 253) {
		return nil, nil, fmt.Errorf("invalid Task acceptance identity")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	ctx, reads := withAcceptanceReads(ctx)
	observation, key := nativeAcceptanceObservationFor(ctx, repo, namespace, project, task, id, reads)
	if cached, err := observation.acceptedReceipt(ctx, key); err != nil {
		return nil, nil, err
	} else if cached != nil {
		record, err := decodeTaskAcceptance(cached.Record)
		return &cached.Reference, record, err
	}
	ref, record, raw, err := readTaskAcceptanceRecord(ctx, repo, namespace, project, task, id)
	if err != nil {
		return nil, nil, err
	}
	observation.rememberAcceptedReceipt(key, *ref, raw)
	return ref, record, nil
}

func readTaskAcceptanceRecord(ctx context.Context, repo *gogit.Repository, namespace string, project, task tidev1.ScopeRef, id string) (*tidev1.StageArtifactRef, *TaskAcceptance, []byte, error) {
	retained, err := repo.Reference(taskAcceptanceReference(task.UID, id), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil, nil, ErrTaskAcceptanceMissing
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if retained.Type() != plumbing.HashReference {
		return nil, nil, nil, fmt.Errorf("task acceptance reference is not direct")
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, nil, nil, err
	}
	file, err := commit.File(taskAcceptancePath)
	if err != nil {
		return nil, nil, nil, err
	}
	if file.Size < 0 || file.Size > plannerInputMaxBytes || !file.Mode.IsRegular() {
		return nil, nil, nil, fmt.Errorf("task acceptance must be a bounded regular blob")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, nil, nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, plannerInputMaxBytes+1))
	if err := errors.Join(readErr, reader.Close()); err != nil {
		return nil, nil, nil, err
	}
	if len(raw) > plannerInputMaxBytes || int64(len(raw)) != file.Size {
		return nil, nil, nil, fmt.Errorf("task acceptance blob exceeds bound or changed size")
	}
	record, err := decodeTaskAcceptance(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	if record.Namespace != namespace || record.Project != project || record.Task != task || record.Execution.ID != id || len(commit.ParentHashes) != 2 || commit.ParentHashes[0].String() != record.Execution.Input.Commit || commit.ParentHashes[1].String() != record.Integration.IntegratedCommit {
		return nil, nil, nil, fmt.Errorf("task acceptance owner or retained lineage changed")
	}
	input, err := validateTaskAcceptance(ctx, repo, record)
	if err != nil {
		return nil, nil, nil, err
	}
	if record.Tidepool != nil {
		if err := verifyRetainedTidepool(ctx, repo, input, record); err != nil {
			return nil, nil, nil, err
		}
	}
	ref := tidev1.StageArtifactRef{Path: taskAcceptancePath, Commit: commit.Hash.String(), SHA256: plannerInputDigest(raw), SourceUID: task.UID, ExecutionID: id}
	return &ref, record, raw, nil
}
