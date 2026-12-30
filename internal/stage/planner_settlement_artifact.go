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

const plannerSettlementPath = "planner-settlement.json"
const plannerSettlementReferencePrefix = "refs/tide/stage-planner-settlements/"

// ErrPlannerSettlementMissing denotes absence of the direct archive reference only.
var ErrPlannerSettlementMissing = errors.New("stage planner settlement archive absent")

// PlannerSettlement retains one Stage authoring charge and original ancestry.
// It is not a second money ledger and grants no accepted-outcome authority.
type PlannerSettlement struct {
	Version   int                          `json:"version"`
	Namespace string                       `json:"namespace"`
	Project   tidev1.ScopeRef              `json:"project"`
	Stage     tidev1.ScopeRef              `json:"stage"`
	Ancestry  []TaskInputAncestor          `json:"ancestry"`
	Execution tidev1.StagePlannerExecution `json:"execution"`
}

// PlannerSettlementWriter requires the original Project Lease, exact Project
// charge, cleared pending transaction, protected source and stopped original
// work in Check. Zero unstarted charges require positive absence proof there.
// Deleting owners remain eligible while protected; no finalizer is removed.
type PlannerSettlementWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Stage) error
}

func (w PlannerSettlementWriter) Persist(ctx context.Context, expected *tidev1.Stage) (*tidev1.StageArtifactRef, error) {
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Status.PlannerExecution == nil || !slices.Contains(expected.Finalizers, "tideproject.k8s/stage-accounting") {
		return nil, fmt.Errorf("stage planner settlement requires observed identity and authoritative storage")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return nil, fmt.Errorf("stage planner settlement requires valid author identity")
	}
	input, err := ReadPlannerExecutionInput(ctx, w.Repository, expected)
	if err != nil {
		return nil, err
	}
	record := &PlannerSettlement{Version: 1, Namespace: expected.Namespace, Project: expected.Spec.ProjectRef, Stage: input.Stage, Ancestry: input.Ancestry, Execution: *expected.Status.PlannerExecution.DeepCopy()}
	if err := validatePlannerSettlement(ctx, w.Repository, record, nil); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(record)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("stage planner settlement exceeds byte bound")
	}
	check := func() error { return w.checkCurrent(ctx, expected) }
	if err := check(); err != nil {
		return nil, err
	}
	if err := w.retain(ctx, record, raw, check); err != nil {
		return nil, err
	}
	ref, saved, err := ReadPlannerSettlement(ctx, w.Repository, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(record, saved) {
		return nil, fmt.Errorf("stage planner settlement readback changed")
	}
	if err := check(); err != nil {
		return nil, err
	}
	return ref, nil
}

func (w PlannerSettlementWriter) retain(ctx context.Context, record *PlannerSettlement, raw []byte, check func() error) error {
	_, existing, err := ReadPlannerSettlement(ctx, w.Repository, record.Namespace, record.Project, record.Stage, record.Execution.ID)
	if err == nil {
		if !reflect.DeepEqual(existing, record) {
			return fmt.Errorf("stage planner settlement retained receipt conflicts with current charge")
		}
		return nil
	}
	if !errors.Is(err, ErrPlannerSettlementMissing) {
		return err
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(record.Execution.Input.Commit))
	if err != nil {
		return err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{plannerSettlementPath: raw})
	if err != nil {
		return err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage planner settlement " + record.Execution.ID + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return err
	}
	name := plannerSettlementReference(record.Stage.UID, record.Execution.ID)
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
		return gitops.RetainStagePlannerSettlement(ctx, root.Name(), record.Stage.UID, record.Execution.ID, hash.String())
	})
}

func plannerSettlementReference(uid, id string) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf(plannerSettlementReferencePrefix+"%x/%x", sha256.Sum256([]byte(uid)), sha256.Sum256([]byte(id))))
}

// ReadPlannerSettlement authenticates original input, ancestry, charge and
// retained output without live sources. Missing archives never imply zero cost.
func ReadPlannerSettlement(ctx context.Context, repo *gogit.Repository, namespace string, project, scope tidev1.ScopeRef, id string) (*tidev1.StageArtifactRef, *PlannerSettlement, error) {
	return readPlannerSettlement(ctx, repo, namespace, project, scope, id, nil)
}

func readPlannerSettlement(
	ctx context.Context, repo *gogit.Repository, namespace string, project, scope tidev1.ScopeRef, id string,
	material *PlannerRoundReceipt,
) (*tidev1.StageArtifactRef, *PlannerSettlement, error) {
	if repo == nil || !boundedText(namespace, 63) || !validPlannerSettlementProject(project) || !validBoundScope(scope) || scope.Kind != kindStage || !boundedText(id, 253) {
		return nil, nil, fmt.Errorf("invalid Stage planner settlement identity")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	retained, err := repo.Reference(plannerSettlementReference(scope.UID, id), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil, ErrPlannerSettlementMissing
	}
	if err != nil {
		return nil, nil, err
	}
	ref, record, err := readPlannerSettlementReference(ctx, repo, retained, material)
	if err != nil {
		return nil, nil, err
	}
	if record.Namespace != namespace || record.Project != project || record.Stage != scope || record.Execution.ID != id {
		return nil, nil, fmt.Errorf("stage planner settlement owner changed")
	}
	return ref, record, nil
}

// ReadPlannerExecutionSettlement authenticates the archive for the current
// historical slot before replacement or cleanup. The caller still owns Project
// Lease, pending-transaction, stopped-work and new-admission checks.
func ReadPlannerExecutionSettlement(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*tidev1.StageArtifactRef, *PlannerSettlement, error) {
	if scope == nil || scope.Status.PlannerExecution == nil {
		return nil, nil, fmt.Errorf("stage planner settlement requires its original receipt")
	}
	e := scope.Status.PlannerExecution
	if _, err := ReadPlannerExecutionInput(ctx, repo, scope); err != nil {
		return nil, nil, err
	}
	ref, saved, err := ReadPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, e.ID)
	if err != nil {
		return nil, nil, err
	}
	if !reflect.DeepEqual(saved.Execution, *e) {
		return nil, nil, fmt.Errorf("stage planner charge archive differs from original status receipt")
	}
	return ref, saved, nil
}

func readPlannerSettlementReference(
	ctx context.Context, repo *gogit.Repository, retained *plumbing.Reference, material *PlannerRoundReceipt,
) (*tidev1.StageArtifactRef, *PlannerSettlement, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if retained.Type() != plumbing.HashReference {
		return nil, nil, fmt.Errorf("stage planner settlement reference is not direct")
	}
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, nil, err
	}
	if len(tree.Entries) != 1 || tree.Entries[0].Name != plannerSettlementPath || tree.Entries[0].Mode != filemode.Regular {
		return nil, nil, fmt.Errorf("stage planner archive tree is not the exact regular receipt")
	}
	file, err := commit.File(plannerSettlementPath)
	if err != nil {
		return nil, nil, err
	}
	if file.Size < 0 || file.Size > plannerInputMaxBytes || file.Mode != filemode.Regular {
		return nil, nil, fmt.Errorf("stage planner settlement exceeds byte bound")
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
		return nil, nil, fmt.Errorf("invalid Stage planner settlement encoding")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[PlannerSettlement]())
	if err := manifestJSONErr; err != nil {
		return nil, nil, err
	}
	var record PlannerSettlement
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, nil, err
	}
	if err := requirePlannerSettlementEOF(decoder); err != nil {
		return nil, nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, nil, err
	}
	if retained.Name() != plannerSettlementReference(record.Stage.UID, record.Execution.ID) {
		return nil, nil, fmt.Errorf("stage planner settlement reference does not match receipt identity")
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != record.Execution.Input.Commit {
		return nil, nil, fmt.Errorf("stage planner settlement input lineage changed")
	}
	if err := validatePlannerSettlement(ctx, repo, &record, material); err != nil {
		return nil, nil, err
	}
	return &tidev1.StageArtifactRef{Path: plannerSettlementPath, Commit: retained.Hash().String(), SHA256: plannerInputDigest(raw), SourceUID: record.Stage.UID, ExecutionID: record.Execution.ID}, &record, nil
}

func validatePlannerSettlement(
	ctx context.Context, repo *gogit.Repository, record *PlannerSettlement, material *PlannerRoundReceipt,
) error {
	e := &record.Execution
	if record.Version != 1 || !validBoundScope(record.Stage) || record.Stage.Kind != kindStage || !validPlannerSettlementProject(record.Project) || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents < 0 {
		return fmt.Errorf("stage planner settlement requires acknowledged exact charge")
	}
	input, err := ReadPlannerInputArtifact(ctx, repo, record.Stage, e.Input)
	if err != nil {
		return err
	}
	if len(input.Ancestry) == 0 || input.Namespace != record.Namespace || input.Scope.ProjectRef != record.Project || input.Stage != record.Stage || !reflect.DeepEqual(input.Ancestry, record.Ancestry) {
		return fmt.Errorf("stage planner settlement ownership differs from retained original ancestry")
	}
	scope := plannerInputStage(input)
	scope.Status.PlannerExecution = e
	// The historical scope was constructed entirely from this verified input.
	// Check the execution against those same bytes, including the input SHA.
	if _, err := input.Envelope(e); err != nil {
		return err
	}
	if err := validatePlannerSettlementCoverage(e, input.Provider.Endpoint, record.Namespace); err != nil {
		return err
	}
	if e.Output != nil {
		out, err := ReadPlannerOutput(ctx, repo, scope, *e.Output)
		if err != nil {
			return err
		}
		if e.State == plannerCompleted && (out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted) || e.State == plannerFailed && out.ExitCode == 0 {
			return fmt.Errorf("stage planner settlement state differs from retained transport")
		}
		if err := validatePlannerSettlementOutputCharge(e, out); err != nil {
			return err
		}
		if material != nil {
			material.Output = &out
		}
	}
	if material != nil {
		material.Input = input
		material.Execution = *e
	}
	return nil
}

func validPlannerSettlementProject(ref tidev1.ScopeRef) bool {
	return ref.Kind == kindProject && boundedText(ref.Name, 253) && boundedText(ref.UID, 128) && len(validation.IsDNS1123Subdomain(ref.Name)) == 0
}

func validatePlannerSettlementCoverage(e *tidev1.StagePlannerExecution, pin *dispatch.InferenceEndpoint, namespace string) error {
	cost := *e.SettledCostCents
	if e.Reservation == nil {
		if cost != 0 || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil {
			return fmt.Errorf("unreserved planner archive requires an acknowledged unstarted zero charge")
		}
		return nil
	}
	if e.DispatchStartedAt != nil && (e.State == plannerUnknown || e.Output == nil) && cost < e.Reservation.Cents {
		if e.State == plannerUnknown && e.Output == nil && cost == 0 && pin.FixedZeroRate() && pin.ValidateResolved(namespace) == nil {
			return nil
		}
		return fmt.Errorf("uncertain started planner archive loses conservative coverage")
	}
	return nil
}

func validatePlannerSettlementOutputCharge(e *tidev1.StagePlannerExecution, out dispatch.EnvelopeOut) error {
	cost := *e.SettledCostCents
	if e.State == plannerUnknown || out.Usage.CostUnknown {
		if cost < out.Usage.EstimatedCostCents || e.Reservation == nil || cost < e.Reservation.Cents {
			return fmt.Errorf("unknown planner archive loses retained usage or reservation coverage")
		}
	} else if cost != out.Usage.EstimatedCostCents {
		return fmt.Errorf("planner archive charge differs from priced retained usage")
	}
	return nil
}

func requirePlannerSettlementEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("stage planner settlement contains trailing JSON data")
	}
	return nil
}

func (w PlannerSettlementWriter) checkCurrent(ctx context.Context, expected *tidev1.Stage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var current tidev1.Stage
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if err := FenceVersion("stage changed during settlement retention", expected, &current, reflect.DeepEqual(current.Spec.ProjectRef, expected.Spec.ProjectRef) && reflect.DeepEqual(current.Spec.ParentRef, expected.Spec.ParentRef) && reflect.DeepEqual(current.Spec.ParentAdmission, expected.Spec.ParentAdmission) && reflect.DeepEqual(current.Status.PlannerExecution, expected.Status.PlannerExecution) && slices.Contains(current.Finalizers, "tideproject.k8s/stage-accounting")); err != nil {
		return err
	}
	return w.Check(ctx, current.DeepCopy())
}
