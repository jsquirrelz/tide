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
	"slices"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	gitops "github.com/jsquirrelz/tide/pkg/git"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const outcomeSettlementPath = "outcome-settlement.json"
const outcomeSettlementReferencePrefix = "refs/tide/stage-outcome-settlements/"

// ErrOutcomeSettlementMissing denotes absence of the direct archive reference only.
var ErrOutcomeSettlementMissing = errors.New("stage outcome settlement archive absent")

// OutcomeSettlement retains one Stage verifier charge and original ancestry.
// It is not a second money ledger and grants no accepted-outcome authority.
type OutcomeSettlement struct {
	Version   int                          `json:"version"`
	Namespace string                       `json:"namespace"`
	Project   tidev1.ScopeRef              `json:"project"`
	Stage     tidev1.ScopeRef              `json:"stage"`
	Ancestry  []TaskInputAncestor          `json:"ancestry"`
	Execution tidev1.StageOutcomeExecution `json:"execution"`
}

// OutcomeSettlementWriter requires the original Project Lease, exact Project
// charge, cleared pending transaction, protected source and stopped original
// work in Check. Zero unstarted charges require positive absence proof there.
// Deleting owners remain eligible while protected; no finalizer is removed.
type OutcomeSettlementWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Stage) error
}

func (w OutcomeSettlementWriter) Persist(ctx context.Context, expected *tidev1.Stage) (*tidev1.StageArtifactRef, error) {
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Status.VerificationExecution == nil || !slices.Contains(expected.Finalizers, "tideproject.k8s/stage-accounting") {
		return nil, fmt.Errorf("stage outcome settlement requires observed identity and authoritative storage")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return nil, fmt.Errorf("stage outcome settlement requires valid author identity")
	}
	input, err := ReadOutcomeExecutionInput(ctx, w.Repository, expected)
	if err != nil {
		return nil, err
	}
	record := &OutcomeSettlement{Version: 1, Namespace: expected.Namespace, Project: expected.Spec.ProjectRef, Stage: input.Subject.Stage, Ancestry: input.Subject.Ancestry, Execution: *expected.Status.VerificationExecution.DeepCopy()}
	if err := validateOutcomeSettlement(ctx, w.Repository, record); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(record)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("stage outcome settlement exceeds byte bound")
	}
	check := func() error { return w.checkCurrent(ctx, expected) }
	if err := check(); err != nil {
		return nil, err
	}
	if err := w.retain(ctx, record, raw, check); err != nil {
		return nil, err
	}
	ref, saved, err := ReadOutcomeSettlement(ctx, w.Repository, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(record, saved) {
		return nil, fmt.Errorf("stage outcome settlement readback changed")
	}
	if err := check(); err != nil {
		return nil, err
	}
	return ref, nil
}

func (w OutcomeSettlementWriter) retain(ctx context.Context, record *OutcomeSettlement, raw []byte, check func() error) error {
	_, existing, err := ReadOutcomeSettlement(ctx, w.Repository, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	if err == nil {
		if !reflect.DeepEqual(existing, record) {
			return fmt.Errorf("stage outcome settlement retained receipt conflicts with current charge")
		}
		return nil
	}
	if !errors.Is(err, ErrOutcomeSettlementMissing) {
		return err
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(record.Execution.Input.Commit))
	if err != nil {
		return err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{outcomeSettlementPath: raw})
	if err != nil {
		return err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage outcome settlement " + record.Execution.ID + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return err
	}
	name := outcomeSettlementReference(record.Stage.UID, record.Execution.ID)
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
	return writeNative(ctx, w.Repository, func() error {
		return gitops.RetainStageOutcomeSettlement(ctx, root.Name(), record.Stage.UID, record.Execution.ID, hash.String())
	})
}

func outcomeSettlementReference(uid, id string) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-outcome-settlements/%x/%x", sha256.Sum256([]byte(uid)), sha256.Sum256([]byte(id))))
}

// ReadOutcomeSettlement authenticates original input, ancestry, charge and
// retained output without live sources. Missing archives never imply zero cost.
func ReadOutcomeSettlement(ctx context.Context, repo *gogit.Repository, namespace string, project, scope tidev1.ScopeRef, id string) (*tidev1.StageArtifactRef, *OutcomeSettlement, error) {
	if repo == nil || !boundedText(namespace, 63) || !validOutcomeSettlementProject(project) || !validBoundScope(scope) || scope.Kind != kindStage || !boundedText(id, 253) {
		return nil, nil, fmt.Errorf("invalid Stage outcome settlement identity")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	retained, err := repo.Reference(outcomeSettlementReference(scope.UID, id), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil, ErrOutcomeSettlementMissing
	}
	if err != nil {
		return nil, nil, err
	}
	ref, record, err := readOutcomeSettlementReference(ctx, repo, retained)
	if err != nil {
		return nil, nil, err
	}
	if record.Namespace != namespace || record.Project != project || record.Stage != scope || record.Execution.ID != id {
		return nil, nil, fmt.Errorf("stage outcome settlement owner changed")
	}
	return ref, record, nil
}

// ReadOutcomeExecutionSettlement authenticates the archive for the current
// historical slot before replacement or cleanup. The caller still owns Project
// Lease, pending-transaction, stopped-work and new-admission checks.
func ReadOutcomeExecutionSettlement(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*tidev1.StageArtifactRef, *OutcomeSettlement, error) {
	read, err := observeNativeRead(ctx, repo, func(observed *gogit.Repository) (outcomeExecutionSettlementObservation, error) {
		ref, record, err := readOutcomeExecutionSettlement(ctx, observed, scope)
		return outcomeExecutionSettlementObservation{reference: ref, record: record}, err
	})
	return read.reference, read.record, err
}

type outcomeExecutionSettlementObservation struct {
	reference *tidev1.StageArtifactRef
	record    *OutcomeSettlement
}

// Share original input proof only inside one synchronous historical observation.
// Top-level reads authenticate all objects and the catalog before return;
// recursive reads share their enclosing observation. Publication and financial
// authority keep their separate checks.
func readOutcomeExecutionSettlement(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*tidev1.StageArtifactRef, *OutcomeSettlement, error) {
	// The input, accepted descendants and output belong to one historical read.
	// Keep its bounded receipt inventory through every recursive validator.
	ctx, _ = withAcceptanceReads(ctx)
	if scope == nil || scope.Status.VerificationExecution == nil {
		return nil, nil, fmt.Errorf("stage outcome settlement requires its original receipt")
	}
	e := scope.Status.VerificationExecution
	if _, err := ReadOutcomeExecutionInput(ctx, repo, scope); err != nil {
		return nil, nil, err
	}
	ref, saved, err := ReadOutcomeSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, e.ID)
	if err != nil {
		return nil, nil, err
	}
	if !reflect.DeepEqual(saved.Execution, *e) {
		return nil, nil, fmt.Errorf("stage outcome charge archive differs from original status receipt")
	}
	return ref, saved, nil
}

func readOutcomeSettlementReference(ctx context.Context, repo *gogit.Repository, retained *plumbing.Reference) (*tidev1.StageArtifactRef, *OutcomeSettlement, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if retained.Type() != plumbing.HashReference {
		return nil, nil, fmt.Errorf("stage outcome settlement reference is not direct")
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, nil, err
	}
	if len(tree.Entries) != 1 || tree.Entries[0].Name != outcomeSettlementPath || tree.Entries[0].Mode != filemode.Regular {
		return nil, nil, fmt.Errorf("stage outcome archive tree is not the exact regular receipt")
	}
	file, err := commit.File(outcomeSettlementPath)
	if err != nil {
		return nil, nil, err
	}
	if file.Size < 0 || file.Size > plannerInputMaxBytes || file.Mode != filemode.Regular {
		return nil, nil, fmt.Errorf("stage outcome settlement exceeds byte bound")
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
		return nil, nil, fmt.Errorf("invalid Stage outcome settlement encoding")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[OutcomeSettlement]())
	if err := manifestJSONErr; err != nil {
		return nil, nil, err
	}
	var record OutcomeSettlement
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, nil, err
	}
	if err := requireOutcomeSettlementEOF(decoder); err != nil {
		return nil, nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, nil, err
	}
	if retained.Name() != outcomeSettlementReference(record.Stage.UID, record.Execution.ID) {
		return nil, nil, fmt.Errorf("stage outcome settlement reference does not match receipt identity")
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != record.Execution.Input.Commit {
		return nil, nil, fmt.Errorf("stage outcome settlement input lineage changed")
	}
	if err := validateOutcomeSettlement(ctx, repo, &record); err != nil {
		return nil, nil, err
	}
	return &tidev1.StageArtifactRef{Path: outcomeSettlementPath, Commit: retained.Hash().String(), SHA256: plannerInputDigest(raw), SourceUID: record.Stage.UID, ExecutionID: record.Execution.ID}, &record, nil
}

func validateOutcomeSettlement(ctx context.Context, repo *gogit.Repository, record *OutcomeSettlement) error {
	// The input, accepted descendants and output belong to one historical read.
	// Keep its bounded receipt inventory through every recursive validator.
	ctx, _ = withAcceptanceReads(ctx)
	e := &record.Execution
	if record.Version != 1 || !validBoundScope(record.Stage) || record.Stage.Kind != kindStage || !validOutcomeSettlementProject(record.Project) || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents < 0 {
		return fmt.Errorf("stage outcome settlement requires acknowledged exact charge")
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, record.Stage, e.Input)
	if err != nil {
		return err
	}
	if input.Subject.Namespace != record.Namespace || input.Subject.Scope.ProjectRef != record.Project || input.Subject.Stage != record.Stage || !reflect.DeepEqual(input.Subject.Ancestry, record.Ancestry) {
		return fmt.Errorf("stage outcome settlement ownership differs from retained input")
	}
	scope := outcomeSubjectStage(input.Subject)
	scope.Status.VerificationExecution = e
	if err := validateOutcomeExecutionInputBinding(scope, input); err != nil {
		return err
	}
	if err := validateOutcomeSettlementCoverage(e, input.Provider.Endpoint, record.Namespace); err != nil {
		return err
	}
	if e.Output != nil {
		out, err := ReadOutcomeOutput(ctx, repo, scope, *e.Output)
		if err != nil {
			return err
		}
		if e.State == plannerCompleted && (out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted) || e.State == plannerFailed && out.ExitCode == 0 {
			return fmt.Errorf("stage outcome settlement state differs from retained transport")
		}
		if err := validateOutcomeSettlementOutputCharge(e, out); err != nil {
			return err
		}
	}
	return nil
}

func validOutcomeSettlementProject(ref tidev1.ScopeRef) bool {
	return ref.Kind == kindProject && boundedText(ref.Name, 253) && boundedText(ref.UID, 128) && len(validation.IsDNS1123Subdomain(ref.Name)) == 0
}

func validateOutcomeSettlementCoverage(e *tidev1.StageOutcomeExecution, pin *dispatch.InferenceEndpoint, namespace string) error {
	cost := *e.SettledCostCents
	if e.Reservation == nil {
		if cost != 0 || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil {
			return fmt.Errorf("unreserved outcome archive requires an acknowledged unstarted zero charge")
		}
		return nil
	}
	if e.DispatchStartedAt != nil && (e.State == plannerUnknown || e.Output == nil) && cost < e.Reservation.Cents {
		if e.State == plannerUnknown && e.Output == nil && cost == 0 && pin.FixedZeroRate() && pin.ValidateResolved(namespace) == nil {
			return nil
		}
		return fmt.Errorf("uncertain started outcome archive loses conservative coverage")
	}
	return nil
}

func validateOutcomeSettlementOutputCharge(e *tidev1.StageOutcomeExecution, out dispatch.EnvelopeOut) error {
	cost := *e.SettledCostCents
	if e.State == plannerUnknown || out.Usage.CostUnknown {
		if cost < out.Usage.EstimatedCostCents || e.Reservation == nil || cost < e.Reservation.Cents {
			return fmt.Errorf("unknown outcome archive loses retained usage or reservation coverage")
		}
	} else if cost != out.Usage.EstimatedCostCents {
		return fmt.Errorf("outcome archive charge differs from priced retained usage")
	}
	return nil
}

func requireOutcomeSettlementEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("stage outcome settlement contains trailing JSON data")
	}
	return nil
}

func (w OutcomeSettlementWriter) checkCurrent(ctx context.Context, expected *tidev1.Stage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var current tidev1.Stage
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if err := FenceVersion("stage changed during settlement retention", expected, &current, reflect.DeepEqual(current.Spec.ProjectRef, expected.Spec.ProjectRef) && reflect.DeepEqual(current.Spec.ParentRef, expected.Spec.ParentRef) && reflect.DeepEqual(current.Spec.ParentAdmission, expected.Spec.ParentAdmission) && reflect.DeepEqual(current.Status.VerificationExecution, expected.Status.VerificationExecution) && reflect.DeepEqual(current.Status.PlannerExecution, expected.Status.PlannerExecution) && slices.Contains(current.Finalizers, "tideproject.k8s/stage-accounting")); err != nil {
		return err
	}
	return w.Check(ctx, current.DeepCopy())
}
