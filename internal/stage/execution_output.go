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
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const plannerOutputMaxBytes = 2 * 1024 * 1024
const retainedOutputPath = "out.json"

// retainedOutputScope carries receipt identity only; it never substitutes a
// Stage owner for a Task or grants current execution/settlement authority.
type retainedOutputScope struct {
	metav1.ObjectMeta
	Execution          *tidev1.StagePlannerExecution
	Kind               string
	ReferenceNamespace string
}

// errRetainedOutputMissing means the initial direct retained-reference lookup found no receipt.
var errRetainedOutputMissing = errors.New("execution output receipt absent")

// retainedOutputWriter retains the terminal transport, not an accepted plan.
// CheckCurrent must validate the original terminal Job, execution and Project
// Lease. Receipt persistence cannot authorize child creation or settlement alone.
type retainedOutputWriter struct {
	Repository              *gogit.Repository
	Scope                   *retainedOutputScope
	AuthorName, AuthorEmail string
	CheckCurrent            func(context.Context) error
	AllowDeleting           bool
}

func (w retainedOutputWriter) Persist(ctx context.Context, out dispatch.EnvelopeOut) (*tidev1.StageArtifactRef, error) {
	if err := w.check(ctx); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if _, err := decodeRetainedOutput(raw, w.Scope); err != nil {
		return nil, err
	}
	e := w.Scope.Execution
	base, err := w.Repository.CommitObject(plumbing.NewHash(e.Input.Commit))
	if err != nil {
		return nil, err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{retainedOutputPath: raw})
	if err != nil {
		return nil, err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return nil, err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: " + w.Scope.Kind + " output " + string(w.Scope.UID) + " " + e.ID + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return nil, err
	}
	hashes = append(hashes, treeHash, hash)
	refName := retainedOutputReference(w.Scope)
	if err := shareRootArtifactDirectories(ctx, w.Repository, refName, hashes...); err != nil {
		return nil, err
	}
	if err := w.check(ctx); err != nil {
		return nil, err
	}
	if err := retainRootArtifact(ctx, w.Repository, refName, hash); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	ref := &tidev1.StageArtifactRef{Path: retainedOutputPath, Commit: hash.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(w.Scope.UID), ExecutionID: e.ID}
	if _, err := readRetainedOutput(ctx, w.Repository, w.Scope, *ref); err != nil {
		return nil, err
	}
	if err := w.check(ctx); err != nil {
		return nil, err
	}
	return ref, nil
}

func (w retainedOutputWriter) check(ctx context.Context) error {
	if w.Repository == nil || w.CheckCurrent == nil || w.Scope == nil || w.Scope.Execution == nil {
		return fmt.Errorf("execution output requires retained execution and authority checks")
	}
	e := w.Scope.Execution
	cleanupRole := w.Scope.Kind == kindTask && w.Scope.ReferenceNamespace == taskCheckOutputNamespace || w.Scope.Kind == kindStage && w.Scope.ReferenceNamespace == outcomeOutputNamespace
	deletionHeld := !w.Scope.DeletionTimestamp.IsZero() && (!w.AllowDeleting || !cleanupRole)
	if w.Scope.UID == "" || w.Scope.ResourceVersion == "" || deletionHeld || e.OwnerUID != string(w.Scope.UID) || !boundedText(e.ID, 253) || e.JobUID == "" || e.DispatchStartedAt == nil || e.Reservation == nil || !validRootCommit(e.Input.Commit) {
		return fmt.Errorf("execution output requires an identified dispatched attempt")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return fmt.Errorf("execution output requires valid author identity")
	}
	return w.CheckCurrent(ctx)
}

func retainedOutputReference(scope *retainedOutputScope) plumbing.ReferenceName {
	owner := sha256.Sum256([]byte(scope.UID))
	attempt := sha256.Sum256([]byte(scope.Execution.ID))
	return plumbing.ReferenceName("refs/tide/" + scope.ReferenceNamespace + "/" + hex.EncodeToString(owner[:]) + "/" + hex.EncodeToString(attempt[:]))
}

// readRetainedOutput verifies retained reference, lineage and exact receipt bytes.
// Caller owns Project repository selection and current execution authority.
func readRetainedOutput(ctx context.Context, repo *gogit.Repository, scope *retainedOutputScope, ref tidev1.StageArtifactRef) (dispatch.EnvelopeOut, error) {
	if repo == nil || scope == nil || scope.Execution == nil || ref.SourceUID != string(scope.UID) || ref.ExecutionID != scope.Execution.ID || ref.Path != retainedOutputPath {
		return dispatch.EnvelopeOut{}, fmt.Errorf("execution output identity mismatch")
	}
	retained, err := repo.Reference(retainedOutputReference(scope), false)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	if retained.Type() != plumbing.HashReference || retained.Hash().String() != ref.Commit {
		return dispatch.EnvelopeOut{}, fmt.Errorf("execution output retained reference changed")
	}
	raw, err := readGitArtifact(ctx, repo, ref, plannerOutputMaxBytes)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != scope.Execution.Input.Commit {
		return dispatch.EnvelopeOut{}, fmt.Errorf("execution output input lineage changed")
	}
	return decodeRetainedOutput(raw, scope)
}

func decodeRetainedOutput(raw []byte, scope *retainedOutputScope) (dispatch.EnvelopeOut, error) {
	var out dispatch.EnvelopeOut
	if scope == nil || scope.Execution == nil {
		return out, fmt.Errorf("execution output requires receipt identity")
	}
	if len(raw) > plannerOutputMaxBytes {
		return out, fmt.Errorf("execution output exceeds byte bound")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[dispatch.EnvelopeOut]())
	if err := manifestJSONErr; err != nil {
		return out, err
	}
	if scope.ReferenceNamespace == taskCheckOutputNamespace {
		var fields struct {
			Check map[string]json.RawMessage `json:"stageTaskCheck"`
		}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return out, err
		}
		if fields.Check["commandDigests"] != nil {
			if err := processFields(fields.Check); err != nil {
				return out, err
			}
		}
	}
	if scope.ReferenceNamespace == outcomeOutputNamespace {
		if err := outcomeOutputRequiredFields(raw); err != nil {
			return out, err
		}
	}
	if scope.ReferenceNamespace == taskCheckOutputNamespace || scope.ReferenceNamespace == outcomeOutputNamespace {
		if err := manifestFieldsErr; err != nil {
			return out, err
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out); err != nil {
		return out, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return out, fmt.Errorf("execution output has trailing content")
	}
	e := scope.Execution
	if e.DispatchStartedAt == nil || e.OwnerUID != string(scope.UID) {
		return out, fmt.Errorf("execution output execution identity is incomplete")
	}
	if out.APIVersion != dispatch.APIVersionV1Alpha1 || out.Kind != dispatch.KindTaskEnvelopeOut || out.TaskUID != string(scope.UID) || out.AttemptID != e.ID || out.CompletedAt.IsZero() || out.CompletedAt.Before(e.DispatchStartedAt.Time) {
		return out, fmt.Errorf("execution output transport identity or completion time mismatch")
	}
	u := out.Usage
	if u.EstimatedCostCents < 0 || u.InputTokens < 0 || u.OutputTokens < 0 || u.OutputTokens > math.MaxInt64-u.InputTokens {
		return out, fmt.Errorf("execution output has invalid usage")
	}
	if err := out.Execution.Validate(); err != nil {
		return out, err
	}
	return out, nil
}

// recoverRetainedOutput finds a receipt committed before the Stage status write.
// It needs no Pod, Job, mutable branch or caller-supplied output bytes.
func recoverRetainedOutput(ctx context.Context, repo *gogit.Repository, scope *retainedOutputScope) (*tidev1.StageArtifactRef, dispatch.EnvelopeOut, error) {
	var out dispatch.EnvelopeOut
	if err := ctx.Err(); err != nil {
		return nil, out, err
	}
	if repo == nil || scope == nil || scope.UID == "" || scope.Execution == nil || scope.Execution.ID == "" {
		return nil, out, fmt.Errorf("execution output recovery requires execution identity")
	}
	retained, err := repo.Reference(retainedOutputReference(scope), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, out, errRetainedOutputMissing
	}
	if err != nil {
		return nil, out, err
	}
	if retained.Type() != plumbing.HashReference {
		return nil, out, fmt.Errorf("execution output recovery requires a direct retained reference")
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, out, err
	}
	file, err := commit.File(retainedOutputPath)
	if err != nil {
		return nil, out, err
	}
	if file.Size < 0 || file.Size > plannerOutputMaxBytes {
		return nil, out, fmt.Errorf("execution output recovery exceeds byte bound")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, out, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, plannerOutputMaxBytes+1))
	closeErr := reader.Close()
	if readErr != nil {
		return nil, out, readErr
	}
	if closeErr != nil {
		return nil, out, closeErr
	}
	if len(raw) > plannerOutputMaxBytes || int64(len(raw)) != file.Size {
		return nil, out, fmt.Errorf("execution output recovery size mismatch")
	}
	sum := sha256.Sum256(raw)
	ref := &tidev1.StageArtifactRef{Path: retainedOutputPath, Commit: retained.Hash().String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(scope.UID), ExecutionID: scope.Execution.ID}
	out, err = readRetainedOutput(ctx, repo, scope, *ref)
	if err != nil {
		return nil, out, err
	}
	return ref, out, nil
}
