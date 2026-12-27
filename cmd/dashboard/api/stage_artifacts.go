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

package api

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	artifactStateError     = "error"
	artifactStateAvailable = "available"
	scopeStateAccepted     = "Accepted"
)

func (h *ArtifactsHandler) getStageArtifacts(w http.ResponseWriter, r *http.Request, cached *tidev1.Project, kind, name string) {
	ns, projectUID, scopeUID := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid"), r.URL.Query().Get("scopeUid")
	if ns == "" || projectUID == "" || scopeUID == "" {
		writeError(w, 400, "namespace, projectUid and scopeUid are required for Stage artifacts")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	for range stageSnapshotAttempts {
		if !h.readStageArtifacts(w, ctx, reader, cached, ns, projectUID, scopeUID, kind, name) {
			return
		}
	}
	writeError(w, 409, "Stage artifacts changed during read")
}

func (h *ArtifactsHandler) readStageArtifacts(w http.ResponseWriter, ctx context.Context, reader client.Reader, cached *tidev1.Project, ns, projectUID, scopeUID, kind, name string) bool {
	var project tidev1.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(cached), &project); err != nil {
		writeError(w, 503, "Stage artifact Project read failed")
		return false
	}
	if string(project.UID) != projectUID || project.Spec.TopologyMode.Effective() != tidev1.TopologyModeStages {
		writeError(w, 409, "Stage artifact Project identity changed")
		return false
	}
	inventory := DispatchesHandler{Client: h.Client, JobsReader: reader}
	members, objects, err := inventory.scopeMembers(ctx, &project)
	if err != nil {
		writeError(w, 503, "Stage artifact membership unavailable")
		return false
	}
	member, found := members[scopeUID]
	if !found || strings.ToLower(member.Kind) != kind || member.Name != name {
		writeError(w, 409, "Stage artifact scope identity changed")
		return false
	}
	var scope client.Object = &project
	if scopeUID != projectUID {
		for _, entry := range objects {
			if string(entry.object.GetUID()) == scopeUID {
				scope = entry.object
				break
			}
		}
	}
	result := emptyState("absent")
	result.ProjectUID, result.ScopeUID, result.Namespace = projectUID, scopeUID, ns
	result.Source, result.Branch = "retained-workspace", project.Status.Git.BranchName
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, projectUID)
	if err == nil {
		defer closeRepo()
		result.Files, result.ScopeState, err = readStageScopeArtifacts(ctx, reader, repo, scope)
	}
	if err != nil {
		// Report no partial batch. A missing/corrupt acceptance record must not
		// leave a rendered subset labelled as authenticated accepted evidence.
		result.State, result.Error, result.Files = artifactStateError, err.Error(), []artifactFile{}
	} else if len(result.Files) > 0 {
		result.State = artifactStateAvailable
		result.CommitSHA = result.Files[0].Reference.Commit
	}
	// Re-read all native membership and object versions before releasing bytes.
	var finalProject tidev1.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(&project), &finalProject); err != nil {
		writeError(w, 503, "Stage artifact final Project read failed")
		return false
	}
	if err := checkStageSnapshot(ctx, reader, &project, &finalProject); err != nil {
		if errors.Is(err, errStageSnapshotAdvanced) {
			return true
		}
		writeError(w, 409, "Project changed during Stage artifact read")
		return false
	}
	finalMembers, finalObjects, err := inventory.scopeMembers(ctx, &finalProject)
	if err != nil {
		writeError(w, 503, "Stage artifact final membership unavailable")
		return false
	}
	if !maps.Equal(members, finalMembers) {
		writeError(w, 409, "Stage artifact membership changed")
		return false
	}
	if err := checkArtifactSnapshots(ctx, reader, objects, finalObjects); err != nil {
		if errors.Is(err, errStageSnapshotAdvanced) {
			return true
		}
		writeError(w, 409, "Scope ancestry changed during Stage artifact read")
		return false
	}
	writeJSON(w, 200, result)
	return false
}

func checkArtifactSnapshots(ctx context.Context, reader client.Reader, before, after []dispatchMemberObject) error {
	if len(before) != len(after) {
		return fmt.Errorf("stage artifact set changed")
	}
	originals := make(map[string]dispatchMemberObject, len(before))
	for _, item := range before {
		originals[string(item.object.GetUID())] = item
	}
	var changed error
	for _, item := range after {
		uid := string(item.object.GetUID())
		old, ok := originals[uid]
		if !ok || item.kind != old.kind {
			return fmt.Errorf("stage artifact identity changed")
		}
		delete(originals, uid)
		if err := checkStageSnapshot(ctx, reader, old.object, item.object); err != nil {
			if !errors.Is(err, errStageSnapshotAdvanced) {
				return err
			}
			changed = err
		}
	}
	return changed
}

type stageArtifactRead struct {
	ref      tidev1.StageArtifactRef
	evidence string
	// owner is the verified UID that wrote the file, when not the scope itself.
	owner string
}

func readStageScopeArtifacts(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope client.Object) ([]artifactFile, string, error) {
	// One read-only batch shares bounded native proofs across deep acceptance
	// and displayed artifacts. The observation independently rereads raw Git
	// objects and refs before releasing bytes; no proof survives this request.
	var state string
	files, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) ([]artifactFile, error) {
		files, observedState, err := readStageScopeArtifactBatch(ctx, reader, observed, scope)
		state = observedState
		return files, err
	})
	return files, state, err
}

func readStageScopeArtifactBatch(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope client.Object) ([]artifactFile, string, error) {
	refs := []stageArtifactRead{}
	add := func(ref *tidev1.StageArtifactRef, evidence string) {
		if ref != nil {
			refs = append(refs, stageArtifactRead{ref: *ref, evidence: evidence})
		}
	}
	state := "Pending"
	switch v := scope.(type) {
	case *tidev1.Project:
		projectState, err := readProjectArtifactState(ctx, reader, repo, v)
		state = projectState
		if err != nil {
			return nil, state, err
		}
		if v.Status.StageRootPending != nil {
			add(&v.Status.StageRootPending.Artifact, "Root proposal")
		}
		if v.Status.StageRootAdmission != nil {
			add(&v.Status.StageRootAdmission.Artifact, "Admitted root proposal")
		}
	case *tidev1.Stage:
		state = stageScopeState(v)
		acceptedRefs, err := readAcceptedStageArtifactRefs(ctx, reader, repo, v)
		if err != nil {
			return nil, state, err
		}
		refs = append(refs, acceptedRefs...)
		planRefs, err := readStagePlanArtifactRefs(ctx, reader, repo, v)
		if err != nil {
			return nil, state, err
		}
		refs = append(refs, planRefs...)
		if e := v.Status.PlannerExecution; e != nil && e.Output != nil {
			if _, err := stageadmission.ReadPlannerOutput(ctx, repo, v, *e.Output); err != nil {
				return nil, state, err
			}
			add(e.Output, "Planner output")
		}
		outcomeRefs, err := readStageOutcomeArtifactRefs(ctx, repo, v)
		if err != nil {
			return nil, state, err
		}
		refs = append(refs, outcomeRefs...)
	case *tidev1.Task:
		state = stageTaskScopeState(v)
		if state == scopeStateAccepted {
			ref, accepted, err := stageadmission.ObserveAcceptedTask(ctx, reader, repo, v)
			if err != nil {
				return nil, state, err
			}
			for _, artifact := range accepted.Verification.Artifacts {
				add(&artifact, "Accepted artifact")
			}
			add(ref, "Task acceptance record")
		}
		if e := v.Status.StageExecution; e != nil && e.Output != nil {
			if _, err := stageadmission.ReadTaskOutput(ctx, repo, v, *e.Output); err != nil {
				return nil, state, err
			}
			add(e.Output, "Executor output")
		}
		if e := v.Status.StageCheckExecution; e != nil && e.Output != nil {
			if _, err := stageadmission.ReadTaskCheckOutput(ctx, repo, v, *e.Output); err != nil {
				return nil, state, err
			}
			add(e.Output, "Independent check output")
		}
	default:
		return nil, state, fmt.Errorf("unsupported Stage artifact scope")
	}
	if len(refs) > 64 {
		return nil, state, fmt.Errorf("stage artifact inventory exceeds bound")
	}
	files := make([]artifactFile, 0, len(refs))
	seen := map[tidev1.StageArtifactRef]bool{}
	total := 0
	for _, item := range refs {
		ref := item.ref
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if ref.SourceUID != cmp.Or(item.owner, string(scope.GetUID())) {
			return nil, state, fmt.Errorf("stage artifact belongs to another scope")
		}
		raw, err := stageadmission.ReadRetainedArtifact(ctx, repo, ref)
		if err != nil {
			return nil, state, err
		}
		total += len(raw)
		if total > 32*1024*1024 {
			return nil, state, fmt.Errorf("stage artifact batch exceeds byte bound")
		}
		file := artifactFile{Name: ref.Path, Path: ref.Path, SizeBytes: int64(len(raw)), Content: string(raw), Reference: &ref, Evidence: item.evidence}
		if !utf8.Valid(raw) {
			file.Encoding, file.Content = "base64", base64.StdEncoding.EncodeToString(raw)
		}
		files = append(files, file)
	}
	return files, state, nil
}

func readProjectArtifactState(ctx context.Context, reader client.Reader, repo *gogit.Repository, project *tidev1.Project) (string, error) {
	state := stageProjectScopeState(project)
	if state != scopeStateAccepted {
		return state, nil
	}
	_, err := stageadmission.ObserveAcceptedProject(ctx, reader, repo, project)
	return state, err
}

// readStagePlanArtifactRefs lists the files of the Stage's plan. Those of a supplied
// plan belong to the Project, which holds only while a reviewed source names them.
func readStagePlanArtifactRefs(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage) ([]stageArtifactRead, error) {
	plan := scope.Spec.Plan
	if plan == nil {
		return nil, nil
	}
	owner := string(scope.UID)
	if plan.Artifact.ExecutionID == "" {
		ancestry, err := stageadmission.ReadAncestry(ctx, reader, scope)
		if err != nil {
			return nil, err
		}
		if err := stageadmission.VerifyPlanOwner(ctx, repo, ancestry, plan); err != nil {
			return nil, err
		}
		owner = string(ancestry.Project.UID)
	}
	return []stageArtifactRead{{plan.Artifact, "Plan proposal", owner}, {plan.ChildrenManifest, "Children manifest", owner}}, nil
}

func readAcceptedStageArtifactRefs(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage) ([]stageArtifactRead, error) {
	if stageScopeState(scope) != scopeStateAccepted {
		return nil, nil
	}
	ref, accepted, err := stageadmission.VerifyAcceptedStage(ctx, reader, repo, scope)
	if err != nil {
		return nil, err
	}
	out, err := stageadmission.ReadOutcomeOutput(ctx, repo, scope, *accepted.Execution.Output)
	if err != nil {
		return nil, err
	}
	refs := []stageArtifactRead{{ref: *ref, evidence: "Stage acceptance record"}}
	for _, artifact := range out.StageOutcomeCheck.Artifacts {
		refs = append(refs, stageArtifactRead{ref: tidev1.StageArtifactRef{Path: artifact.Path, Commit: accepted.CheckedCommit, SHA256: artifact.SHA256, SourceUID: accepted.Stage.UID, ExecutionID: accepted.Execution.ID}, evidence: "Accepted Stage artifact"})
	}
	return refs, nil
}

func readStageOutcomeArtifactRefs(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) ([]stageArtifactRead, error) {
	e := scope.Status.VerificationExecution
	if e == nil {
		return nil, nil
	}
	if _, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope); err != nil {
		return nil, err
	}
	refs := []stageArtifactRead{{ref: e.Input, evidence: "Independent outcome input"}}
	if e.Output != nil {
		if _, err := stageadmission.ReadOutcomeOutput(ctx, repo, scope, *e.Output); err != nil {
			return nil, err
		}
		refs = append(refs, stageArtifactRead{ref: *e.Output, evidence: "Independent outcome output"})
	}
	if e.Settled {
		ref, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
		if err != nil {
			return nil, err
		}
		refs = append(refs, stageArtifactRead{ref: *ref, evidence: "Outcome charge archive"})
	}
	return refs, nil
}
