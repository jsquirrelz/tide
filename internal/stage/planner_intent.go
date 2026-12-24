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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const plannerInputPath = "planner-input.json"

// PlannerIntentWriter persists input before recording its Requested attempt.
// Check must re-read Project/ancestry, verify containing admission and pinned
// context evidence, resolve current policy/provider/caps, enforce all applicable
// holds and capacity, and fence the same Project Lease throughout. A retry with
// identical inputs recovers an already advanced attempt without starting a Job.
type PlannerIntentWriter struct {
	Reader                  client.Reader
	Status                  client.SubResourceWriter
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Stage, *PlannerInput) error
}

func (w PlannerIntentWriter) Ensure(ctx context.Context, expected *tidev1.Stage, input *PlannerInput, attempt int32, requestedAt metav1.Time) (*tidev1.Stage, error) {
	if w.Reader == nil || w.Status == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("planner intent requires authoritative storage and checks")
	}
	raw, err := encodePlannerInput(input)
	if err != nil {
		return nil, err
	}
	// Own every nested snapshot field before callbacks or IO.
	input, err = DecodePlannerInput(raw)
	if err != nil {
		return nil, err
	}
	storage := PlannerExecutionStore{Reader: w.Reader, Status: w.Status, Check: func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StagePlannerExecution) error {
		return w.check(ctx, current, input)
	}}
	current, err := storage.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := w.check(ctx, current, input); err != nil {
		return nil, err
	}
	if err := input.checkRoundPredecessor(ctx, w.Repository, current, attempt); err != nil {
		return nil, err
	}
	if previous := current.Status.PlannerExecution; previous != nil && previous.Attempt == attempt {
		return w.recover(ctx, current, input, raw)
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage changed before planner intent")
	}
	if err := validatePlannerAttemptNumber(current.Status.PlannerExecution, attempt); err != nil {
		return nil, err
	}
	ref, err := w.persist(ctx, current, input, raw)
	if err != nil {
		return nil, err
	}
	record, err := NewPlannerExecution(current, ref, input.TargetRevision, attempt, requestedAt)
	if err != nil {
		return nil, err
	}
	return storage.Write(ctx, current, record)
}

func validatePlannerAttemptNumber(previous *tidev1.StagePlannerExecution, attempt int32) error {
	if previous == nil {
		if attempt == 1 {
			return nil
		}
		return fmt.Errorf("first planner attempt must be one")
	}
	if !plannerTerminal(previous.State) || !previous.Settled || int64(attempt) != int64(previous.Attempt)+1 {
		return fmt.Errorf("planner replacement requires settled predecessor")
	}
	return nil
}

func (w PlannerIntentWriter) check(ctx context.Context, current *tidev1.Stage, input *PlannerInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if current.Namespace != input.Namespace || string(current.UID) != input.Stage.UID || current.Name != input.Stage.Name {
		return fmt.Errorf("planner snapshot owner changed")
	}
	actual, err := canonicalJSON(plannerScopeInput(current))
	if err != nil {
		return err
	}
	wanted, err := canonicalJSON(input.Scope)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, wanted) {
		return fmt.Errorf("planner scope inputs changed")
	}
	return w.Check(ctx, current, input)
}

func (w PlannerIntentWriter) recover(ctx context.Context, current *tidev1.Stage, input *PlannerInput, raw []byte) (*tidev1.Stage, error) {
	record := current.Status.PlannerExecution
	if err := input.checkExecution(record, raw); err != nil {
		return nil, err
	}
	stored, err := ReadGitManifest(ctx, w.Repository, record.Input, nil)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(stored, raw) {
		return nil, fmt.Errorf("existing planner attempt input content differs")
	}
	commit, err := w.Repository.CommitObject(plumbing.NewHash(record.Input.Commit))
	if err != nil {
		return nil, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.BaseCommit {
		return nil, fmt.Errorf("planner input commit has different base lineage")
	}
	if err := w.check(ctx, current, input); err != nil {
		return nil, err
	}
	fresh, err := (PlannerExecutionStore{Reader: w.Reader}).read(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion {
		return nil, ObservationChanged("stage changed during planner intent recovery")
	}
	return fresh, nil
}

func (w PlannerIntentWriter) persist(ctx context.Context, current *tidev1.Stage, input *PlannerInput, raw []byte) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return empty, fmt.Errorf("planner input requires valid author identity")
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(input.BaseCommit))
	if err != nil {
		return empty, err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{plannerInputPath: raw})
	if err != nil {
		return empty, err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return empty, err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage planner input " + plannerInputDigest(raw) + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return empty, err
	}
	uidHash := sha256.Sum256([]byte(input.Stage.UID))
	reference := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-inputs/%x/%s", uidHash, hash))
	hashes = append(hashes, treeHash, hash)
	if err := shareRootArtifactDirectories(ctx, w.Repository, reference, hashes...); err != nil {
		return empty, err
	}
	if err := w.check(ctx, current, input); err != nil {
		return empty, err
	}
	if err := retainRootArtifact(ctx, w.Repository, reference, hash); err != nil {
		return empty, err
	}
	ref := tidev1.StageArtifactRef{Path: plannerInputPath, Commit: hash.String(), SHA256: plannerInputDigest(raw), SourceUID: input.Stage.UID}
	if _, err := ReadGitManifest(ctx, w.Repository, ref, nil); err != nil {
		return empty, err
	}
	return ref, nil
}
