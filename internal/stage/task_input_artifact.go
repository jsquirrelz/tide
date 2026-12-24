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
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const taskInputPath = "task-input.json"

// TaskInputWriter durably retains a snapshot before any attempt status or Job.
// Check must reconstruct current inputs, validate all execution gates, and fence
// exclusive Project ownership. Storage alone is not dispatch authorization.
type TaskInputWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Task, *TaskInput) error
}

func (w TaskInputWriter) Persist(ctx context.Context, expected *tidev1.Task, input *TaskInput) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return empty, fmt.Errorf("task input storage requires observed identity and authoritative checks")
	}
	raw, err := encodeTaskInput(input)
	if err != nil {
		return empty, err
	}
	input, err = DecodeTaskInput(raw)
	if err != nil {
		return empty, err
	}
	if err := w.check(ctx, expected, input); err != nil {
		return empty, err
	}
	ref, err := w.persist(ctx, input, raw, func() error { return w.check(ctx, expected, input) })
	if err != nil {
		return empty, err
	}
	if _, err := ReadTaskInputArtifact(ctx, w.Repository, input.Task, ref); err != nil {
		return empty, err
	}
	if err := w.check(ctx, expected, input); err != nil {
		return empty, err
	}
	return ref, nil
}

func (w TaskInputWriter) check(ctx context.Context, expected *tidev1.Task, input *TaskInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var current tidev1.Task
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.Namespace != input.Namespace || current.Name != input.Task.Name || string(current.UID) != input.Task.UID {
		return fmt.Errorf("task changed during input publication")
	}
	if err := FenceVersion("task changed during input publication", expected, &current, current.DeletionTimestamp.IsZero()); err != nil {
		return err
	}
	actual, err := canonicalJSON(current.Spec)
	if err != nil {
		return err
	}
	wanted, err := canonicalJSON(input.Spec)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, wanted) {
		return fmt.Errorf("task input content changed")
	}
	raw, err := encodeTaskInput(input)
	if err != nil {
		return err
	}
	copy, err := DecodeTaskInput(raw)
	if err != nil {
		return err
	}
	return w.Check(ctx, current.DeepCopy(), copy)
}

func (w TaskInputWriter) persist(ctx context.Context, input *TaskInput, raw []byte, check func() error) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return empty, fmt.Errorf("task input requires valid author identity")
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(input.BaseCommit))
	if err != nil {
		return empty, err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{taskInputPath: raw})
	if err != nil {
		return empty, err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return empty, err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage Task input " + plannerInputDigest(raw) + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return empty, err
	}
	uidHash := sha256.Sum256([]byte(input.Task.UID))
	reference := plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-inputs/%x/%s", uidHash, hash))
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
	return tidev1.StageArtifactRef{Path: taskInputPath, Commit: hash.String(), SHA256: plannerInputDigest(raw), SourceUID: input.Task.UID}, nil
}

// ReadTaskInputArtifact verifies immutable content, owner identity and base
// lineage. Current API authority must still be checked before acting on it.
func ReadTaskInputArtifact(ctx context.Context, repo *gogit.Repository, task tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*TaskInput, error) {
	if repo == nil || task.Kind != kindTask || ref.SourceUID != task.UID || ref.Path != taskInputPath || ref.ExecutionID != "" {
		return nil, fmt.Errorf("invalid Task input artifact binding")
	}
	raw, err := ReadGitManifest(ctx, repo, ref, nil)
	if err != nil {
		return nil, err
	}
	input, err := DecodeTaskInput(raw)
	if err != nil {
		return nil, err
	}
	if input.Task != task {
		return nil, fmt.Errorf("stored Task input owner changed")
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		return nil, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.BaseCommit {
		return nil, fmt.Errorf("task input commit has different base lineage")
	}
	return input, nil
}
