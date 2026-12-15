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
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	gitops "github.com/jsquirrelz/tide/pkg/git"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageAcceptancePath = "stage-acceptance.json"

// ErrStageAcceptanceMissing means only that the exact direct reference is absent.
var ErrStageAcceptanceMissing = errors.New("stage acceptance receipt absent")

// StageAcceptanceWriter retains the initial independent outcome's acceptance.
// Check MUST authenticate the original Project Lease, protected owners, cleared
// pending usage, loop financial coverage and original successful stopped Job.
// A nil callback fails closed. This writer grants no new dispatch authority.
type StageAcceptanceWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Stage, *StageAcceptance) error
}

func stageAcceptanceReference(uid, id string) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-acceptances/%x/%x", sha256.Sum256([]byte(uid)), sha256.Sum256([]byte(id))))
}

func (w StageAcceptanceWriter) Persist(ctx context.Context, expected *tidev1.Stage) (*tidev1.StageArtifactRef, error) {
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Status.VerificationExecution == nil {
		return nil, fmt.Errorf("stage acceptance requires observed identity and independent authority")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return nil, fmt.Errorf("stage acceptance requires valid author identity")
	}
	record, err := w.record(ctx, expected)
	if err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(record)
	if err != nil {
		return nil, err
	}
	record, err = decodeStageAcceptance(raw)
	if err != nil {
		return nil, err
	}
	check := func() error { return w.check(ctx, expected, record, raw) }
	if err := check(); err != nil {
		return nil, err
	}
	ref, saved, err := ReadStageAcceptance(ctx, w.Repository, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	if errors.Is(err, ErrStageAcceptanceMissing) {
		if err := w.retain(ctx, record, raw, check); err != nil {
			return nil, err
		}
		ref, saved, err = ReadStageAcceptance(ctx, w.Repository, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	}
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(record, saved) {
		return nil, fmt.Errorf("stage acceptance conflicts with retained evidence")
	}
	return ref, check()
}

func (w StageAcceptanceWriter) record(ctx context.Context, scope *tidev1.Stage) (*StageAcceptance, error) {
	settlement, saved, err := ReadOutcomeExecutionSettlement(ctx, w.Repository, scope)
	if err != nil {
		return nil, err
	}
	loop, err := ReadVerificationLoop(ctx, w.Repository, scope.Namespace, scope.Spec.ProjectRef, saved.Stage, saved.Execution.ID)
	if err != nil {
		return nil, err
	}
	if err := loop.CheckInitialOutcome(scope); err != nil {
		return nil, err
	}
	input, err := ReadOutcomeExecutionInput(ctx, w.Repository, scope)
	if err != nil {
		return nil, err
	}
	record := &StageAcceptance{Version: 1, Namespace: scope.Namespace, Project: scope.Spec.ProjectRef, Stage: saved.Stage, Execution: *scope.Status.VerificationExecution.DeepCopy(), Settlement: *settlement, LoopMember: loop.artifacts[0], CheckedCommit: input.Subject.BaseCommit}
	_, err = validateStageAcceptance(ctx, w.Repository, record)
	return record, err
}

func (w StageAcceptanceWriter) check(ctx context.Context, expected *tidev1.Stage, record *StageAcceptance, raw []byte) error {
	var current tidev1.Stage
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion {
		return fmt.Errorf("stage changed during acceptance publication")
	}
	if err := verifyCurrentStageAcceptance(ctx, w.Reader, w.Repository, &current, record); err != nil {
		return err
	}
	ancestry, err := ReadAncestry(ctx, w.Reader, &current)
	if err != nil {
		return err
	}
	copy, err := decodeStageAcceptance(raw)
	if err != nil {
		return err
	}
	if err := w.Check(ctx, current.DeepCopy(), copy); err != nil {
		return err
	}
	objects := []client.Object{ancestry.Project}
	for _, ancestor := range ancestry.Stages {
		objects = append(objects, ancestor)
	}
	for _, observed := range objects {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() {
			return fmt.Errorf("stage acceptance ancestry changed during authority check")
		}
	}
	return verifyCurrentStageAcceptance(ctx, w.Reader, w.Repository, &current, record)
}

func (w StageAcceptanceWriter) retain(ctx context.Context, record *StageAcceptance, raw []byte, check func() error) error {
	base, err := w.Repository.CommitObject(plumbing.NewHash(record.Execution.Input.Commit))
	if err != nil {
		return err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{stageAcceptancePath: raw})
	if err != nil {
		return err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash, plumbing.NewHash(record.CheckedCommit)}, Message: "tide: Stage acceptance " + record.Execution.ID + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return err
	}
	name := stageAcceptanceReference(record.Stage.UID, record.Execution.ID)
	hashes = append(hashes, treeHash, hash)
	if err := shareRootArtifactDirectories(ctx, w.Repository, name, hashes...); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	root, err := taskSettlementReferenceRoot(w.Repository)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return gitops.RetainStageAcceptance(ctx, root.Name(), record.Stage.UID, record.Execution.ID, hash.String())
}

func decodeStageAcceptance(raw []byte) (*StageAcceptance, error) {
	if len(raw) > plannerInputMaxBytes || !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid bounded Stage acceptance encoding")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[StageAcceptance]())
	if err := manifestJSONErr; err != nil {
		return nil, err
	}
	var record StageAcceptance
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, err
	}
	if err := requireOutcomeSettlementEOF(decoder); err != nil {
		return nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	return &record, nil
}

// ReadStageAcceptance authenticates immutable historical acceptance without
// live Jobs or API objects. Current revision authority is checked separately.
func ReadStageAcceptance(ctx context.Context, repo *gogit.Repository, namespace string, project, scope tidev1.ScopeRef, id string) (*tidev1.StageArtifactRef, *StageAcceptance, error) {
	if repo == nil || !boundedText(namespace, 63) || !validOutcomeSettlementProject(project) || !validBoundScope(scope) || scope.Kind != kindStage || !boundedText(id, 253) {
		return nil, nil, fmt.Errorf("invalid Stage acceptance read identity")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	ctx, reads := withAcceptanceReads(ctx)
	ctx, err := acceptanceReadPath(ctx, acceptancePathKey{}, scope.UID)
	if err != nil {
		return nil, nil, err
	}
	observation, key := nativeAcceptanceObservationFor(ctx, repo, namespace, project, scope, id, reads)
	if cached, err := observation.acceptedReceipt(ctx, key); err != nil {
		return nil, nil, err
	} else if cached != nil {
		record, err := decodeStageAcceptance(cached.Record)
		return &cached.Reference, record, err
	}
	retained, err := repo.Reference(stageAcceptanceReference(scope.UID, id), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil, ErrStageAcceptanceMissing
	}
	if err != nil {
		return nil, nil, err
	}
	if retained.Type() != plumbing.HashReference {
		return nil, nil, fmt.Errorf("stage acceptance reference is not direct")
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, nil, err
	}
	raw, err := readStageAcceptanceBlob(commit)
	if err != nil {
		return nil, nil, err
	}
	record, err := decodeStageAcceptance(raw)
	if err != nil {
		return nil, nil, err
	}
	if record.Namespace != namespace || record.Project != project || record.Stage != scope || record.Execution.ID != id || len(commit.ParentHashes) != 2 || commit.ParentHashes[0].String() != record.Execution.Input.Commit || commit.ParentHashes[1].String() != record.CheckedCommit {
		return nil, nil, fmt.Errorf("stage acceptance ownership or lineage changed")
	}
	ref := tidev1.StageArtifactRef{Path: stageAcceptancePath, Commit: commit.Hash.String(), SHA256: plannerInputDigest(raw), SourceUID: scope.UID, ExecutionID: id}
	if err := reads.observe(ref); err != nil {
		return nil, nil, err
	}
	if _, err := validateStageAcceptance(ctx, repo, record); err != nil {
		return nil, nil, err
	}
	observation.rememberAcceptedReceipt(key, ref, raw)
	return &ref, record, nil
}

func readStageAcceptanceBlob(commit *object.Commit) ([]byte, error) {
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	if len(tree.Entries) != 1 || tree.Entries[0].Name != stageAcceptancePath || tree.Entries[0].Mode != filemode.Regular {
		return nil, fmt.Errorf("stage acceptance tree is not the exact regular receipt")
	}
	file, err := commit.File(stageAcceptancePath)
	if err != nil {
		return nil, err
	}
	if file.Size < 0 || file.Size > plannerInputMaxBytes {
		return nil, fmt.Errorf("stage acceptance blob exceeds byte bound")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, plannerInputMaxBytes+1))
	if err := errors.Join(readErr, reader.Close()); err != nil {
		return nil, err
	}
	if int64(len(raw)) != file.Size || len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("stage acceptance blob size changed")
	}
	return raw, nil
}
