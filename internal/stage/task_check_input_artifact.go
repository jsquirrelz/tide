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
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const taskCheckInputPath = "task-check-input.json"

// TaskCheckInputWriter retains the exact acknowledged executor subject and
// independent runtime before any check status or financial reservation. Check
// must fence current contract/configuration, all admission gates and the Lease.
type TaskCheckInputWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Task, *TaskCheckInput) error
}

func (w TaskCheckInputWriter) Persist(ctx context.Context, expected *tidev1.Task, input *TaskCheckInput) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return empty, fmt.Errorf("task check input requires observed identity and authoritative checks")
	}
	raw, err := encodeTaskCheckInput(input)
	if err != nil {
		return empty, err
	}
	input, err = DecodeTaskCheckInput(raw)
	if err != nil {
		return empty, err
	}
	check := func() error { return w.check(ctx, expected, input) }
	if err := check(); err != nil {
		return empty, err
	}
	ref, err := w.persist(ctx, input, raw, check)
	if err != nil {
		return empty, err
	}
	if _, err := ReadTaskCheckInputArtifact(ctx, w.Repository, input.Subject.Task, ref); err != nil {
		return empty, err
	}
	if err := check(); err != nil {
		return empty, err
	}
	return ref, nil
}

func (w TaskCheckInputWriter) check(ctx context.Context, expected *tidev1.Task, input *TaskCheckInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var current tidev1.Task
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.Namespace != input.Subject.Namespace || current.Name != input.Subject.Task.Name || string(current.UID) != input.Subject.Task.UID {
		return fmt.Errorf("task changed during independent input publication")
	}
	if err := FenceVersion("task changed during independent input publication", expected, &current, current.DeletionTimestamp.IsZero() && reflect.DeepEqual(current.Spec, input.Subject.Spec) && reflect.DeepEqual(current.Status.StageExecution, &input.Executor)); err != nil {
		return err
	}
	if err := validateRetainedTaskCheckSubject(ctx, w.Repository, input); err != nil {
		return err
	}
	raw, err := encodeTaskCheckInput(input)
	if err != nil {
		return err
	}
	copy, err := DecodeTaskCheckInput(raw)
	if err != nil {
		return err
	}
	return w.Check(ctx, current.DeepCopy(), copy)
}

func taskCheckInputReference(owner, digest string) plumbing.ReferenceName {
	uid := sha256.Sum256([]byte(owner))
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-check-inputs/%x/%s", uid, digest))
}

func (w TaskCheckInputWriter) persist(ctx context.Context, input *TaskCheckInput, raw []byte, check func() error) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	digest := plannerInputDigest(raw)
	reference := taskCheckInputReference(input.Subject.Task.UID, digest)
	retained, err := w.Repository.Reference(reference, false)
	if err == nil {
		ref := tidev1.StageArtifactRef{Path: taskCheckInputPath, Commit: retained.Hash().String(), SHA256: digest, SourceUID: input.Subject.Task.UID}
		stored, err := ReadTaskCheckInputArtifact(ctx, w.Repository, input.Subject.Task, ref)
		if err != nil {
			return empty, err
		}
		actual, err := encodeTaskCheckInput(stored)
		if err != nil || !bytes.Equal(actual, raw) {
			return empty, fmt.Errorf("retained Task check input differs from exact snapshot")
		}
		return ref, check()
	}
	if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return empty, err
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return empty, fmt.Errorf("task check input requires valid author identity")
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(input.Executor.Input.Commit))
	if err != nil {
		return empty, err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{taskCheckInputPath: raw})
	if err != nil {
		return empty, err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return empty, err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash,
		ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage Task check input " + digest + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return empty, err
	}
	hashes = append(hashes, treeHash, hash)
	if err := shareRootArtifactDirectories(ctx, w.Repository, reference, hashes...); err != nil {
		return empty, err
	}
	if err := check(); err != nil {
		return empty, err
	}
	if err := retainRootArtifact(ctx, w.Repository, reference, hash); err != nil {
		return empty, err
	}
	return tidev1.StageArtifactRef{Path: taskCheckInputPath, Commit: hash.String(), SHA256: digest, SourceUID: input.Subject.Task.UID}, nil
}

// ReadTaskCheckInputArtifact verifies retained bytes, exact original executor
// input/output/settlement and lineage. It does not consult current new-work gates.
func ReadTaskCheckInputArtifact(ctx context.Context, repo *gogit.Repository, task tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*TaskCheckInput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return observeNativeRead(ctx, repo, func(observed *gogit.Repository) (*TaskCheckInput, error) {
		var state *nativeObservation
		if observed != nil {
			if scoped, ok := observed.Storer.(interface{ nativeObjectObservation() *nativeObservation }); ok {
				state = scoped.nativeObjectObservation()
			}
		}
		reads, _ := ctx.Value(acceptanceReadsKey{}).(*acceptanceReads)
		historicalPath, _ := ctx.Value(acceptancePathKey{}).([]string)
		currentPath, _ := ctx.Value(currentAcceptancePathKey{}).([]string)
		key := nativeInputObservationKey{owner: task, artifact: ref, reads: reads, historicalPath: fmt.Sprintf("%q", historicalPath), currentPath: fmt.Sprintf("%q", currentPath)}
		// This reader validates executor history, not accepted descendants. Keep
		// any caller inventory/path in the key without creating a new inventory
		// on every recursive read. Never reuse across observation boundaries.
		if state != nil && !state.exhausted {
			if cached, ok := state.inputs[key]; ok {
				// These private bytes came from the fully validated input below.
				// Copy into a fresh value without repeating its JSON/subject proof;
				// the enclosing observation still authenticates native evidence.
				var input TaskCheckInput
				if err := json.Unmarshal(cached, &input); err != nil {
					return nil, err
				}
				return &input, nil
			}
		}
		input, err := readObservedTaskCheckInputArtifact(ctx, observed, task, ref)
		if err != nil {
			return nil, err
		}
		if state != nil && !state.exhausted {
			raw, err := canonicalJSON(input)
			if err != nil {
				return nil, err
			}
			if len(state.inputs)+len(state.acceptances) < nativeObservationObjectLimit && state.bytes+int64(len(raw)) <= nativeObservationByteLimit {
				state.inputs[key] = raw
				state.bytes += int64(len(raw))
			}
		}
		return input, nil
	})
}

func readObservedTaskCheckInputArtifact(ctx context.Context, repo *gogit.Repository, task tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*TaskCheckInput, error) {
	if repo == nil || task.Kind != kindTask || ref.SourceUID != task.UID || ref.Path != taskCheckInputPath || ref.ExecutionID != "" {
		return nil, fmt.Errorf("invalid Task check input artifact binding")
	}
	retained, err := repo.Reference(taskCheckInputReference(task.UID, ref.SHA256), false)
	if err != nil {
		return nil, err
	}
	if retained.Type() != plumbing.HashReference || retained.Hash().String() != ref.Commit {
		return nil, fmt.Errorf("task check input differs from retained private reference")
	}
	raw, err := ReadGitManifest(ctx, repo, ref, nil)
	if err != nil {
		return nil, err
	}
	input, err := DecodeTaskCheckInput(raw)
	if err != nil {
		return nil, err
	}
	if input.Subject.Task != task {
		return nil, fmt.Errorf("task check input owner changed")
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		return nil, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.Executor.Input.Commit {
		return nil, fmt.Errorf("task check input commit has different executor lineage")
	}
	if err := validateRetainedTaskCheckSubject(ctx, repo, input); err != nil {
		return nil, err
	}
	return input, nil
}

func validateRetainedTaskCheckSubject(ctx context.Context, repo *gogit.Repository, input *TaskCheckInput) error {
	subject := input.Subject
	task := taskFromAcceptance(&TaskAcceptance{Version: 1, Namespace: subject.Namespace, Project: *subject.Spec.ProjectRef,
		Task: subject.Task, Execution: input.Executor})
	actual, err := NewTaskCheckInput(ctx, repo, task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	if err != nil {
		return err
	}
	if input.Review != nil {
		if err := actual.RebuildRetainedReview(ctx, repo, task, input.Review); err != nil {
			return err
		}
	}
	if !actual.MatchesRetained(input) {
		return fmt.Errorf("task check subject differs from retained executor evidence")
	}
	return nil
}

// ReadTaskCheckExecutionInput works from the independent receipt and immutable
// history even while new admission is held. Original executor identity must remain.
func ReadTaskCheckExecutionInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (*TaskCheckInput, error) {
	if task == nil || task.Status.StageCheckExecution == nil {
		return nil, fmt.Errorf("task check input requires its independent receipt")
	}
	e := task.Status.StageCheckExecution
	if err := validateTaskCheckExecution(task, e); err != nil {
		return nil, err
	}
	input, err := ReadTaskCheckInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, e.Input)
	if err != nil {
		return nil, err
	}
	if input.Subject.Namespace != task.Namespace || !reflect.DeepEqual(input.Subject.Spec.ProjectRef, task.Spec.ProjectRef) || !reflect.DeepEqual(input.Subject.Spec.StageRef, task.Spec.StageRef) || !reflect.DeepEqual(input.Executor, *task.Status.StageExecution) {
		return nil, fmt.Errorf("task check receipt belongs to another executor or membership")
	}
	if _, err := input.Envelope(e); err != nil {
		return nil, err
	}
	return input, nil
}
