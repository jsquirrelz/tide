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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// PlannerArtifactWriter commits one completed authoring attempt without moving
// HEAD or touching a worktree. CheckCurrent must fence the observed Stage/Project,
// immutable execution inputs and Project admission Lease throughout the call.
// Validate must perform whole-batch semantic validation. Neither callback may
// create children. The returned binding is a proposal, not admission authority.
type PlannerArtifactWriter struct {
	selection    *plannerSelection
	Repository   *gogit.Repository
	Project      *tidev1.Project
	Stage        *tidev1.Stage
	Revision     int64
	ExecutionID  string
	BaseCommit   string
	Policy       ResolvedPolicy
	AuthorName   string
	AuthorEmail  string
	CheckCurrent func(context.Context) error
	Validate     func(*PlannerProposal) error
}

func (w PlannerArtifactWriter) Persist(ctx context.Context, envelope dispatch.EnvelopeOut) (*tidev1.StagePlanBinding, error) {
	if err := w.check(ctx); err != nil {
		return nil, err
	}
	proposal, err := DecodePlannerEnvelope(envelope, w.Project.Spec.StageLimits, w.Validate)
	if err != nil {
		return nil, err
	}
	manifest, prompts, mode, err := plannerArtifactManifest(proposal)
	if err != nil {
		return nil, err
	}
	limits, err := ResolveLimits(w.Project.Spec.StageLimits)
	if err != nil {
		return nil, err
	}
	if len(manifest) > limits.MaxManifestBytes {
		return nil, fmt.Errorf("persisted planner manifest exceeds Project byte limit")
	}
	// Prompt filenames bind both child identity and content. Thus a prompt-only
	// behavioral change changes the manifest/plan digest and future approval.
	scope, err := plannerArtifactPlan(w.Stage, w.Revision, w.Policy, proposal, manifest, mode)
	if err != nil {
		return nil, err
	}
	digest := scope.Spec.Plan.Digest
	if err := w.check(ctx); err != nil {
		return nil, err
	}
	if err := validateCheckOwners(ctx, w.Repository, scope.Spec.Plan, proposal.Tasks); err != nil {
		return nil, err
	}
	commit, err := w.commit(ctx, proposal.PlanningMarkdown, manifest, prompts, digest)
	if err != nil {
		return nil, err
	}
	binding := scope.Spec.Plan
	binding.Artifact = w.artifactRef("plan.md", commit, []byte(proposal.PlanningMarkdown))
	binding.ChildrenManifest = w.artifactRef("manifest.json", commit, manifest)
	if _, err := ReadGitManifest(ctx, w.Repository, binding.ChildrenManifest, w.Project.Spec.StageLimits); err != nil {
		return nil, err
	}
	// Plan documents have their own 64-KiB ceiling, independent of tighter
	// Project manifest limits; the decoder already checked their exact bytes.
	if _, err := ReadGitManifest(ctx, w.Repository, binding.Artifact, nil); err != nil {
		return nil, err
	}
	if err := w.check(ctx); err != nil {
		return nil, err
	}
	return binding, nil
}

func (w PlannerArtifactWriter) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.Repository == nil || w.CheckCurrent == nil || w.Validate == nil || w.Stage == nil || w.Policy.Policy == nil || w.Revision < 1 || !boundedText(w.ExecutionID, 253) || !validRootCommit(w.BaseCommit) {
		return fmt.Errorf("planner artifact requires complete execution inputs and validation")
	}
	if err := validateRootProject(w.Project); err != nil {
		return err
	}
	if w.Stage.Name == "" || w.Project.ResourceVersion == "" || w.Stage.ResourceVersion == "" || !boundedText(string(w.Stage.UID), 128) || w.Stage.UID == w.Project.UID || w.Stage.Spec.ProjectRef != projectScope(w.Project) || w.Stage.Namespace != w.Project.Namespace || !w.Stage.DeletionTimestamp.IsZero() {
		return fmt.Errorf("planner artifact Stage identity is inconsistent")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return fmt.Errorf("planner artifact requires valid author identity")
	}
	return w.CheckCurrent(ctx)
}

func plannerArtifactManifest(proposal *PlannerProposal) ([]byte, map[string][]byte, string, error) {
	prompts := make(map[string][]byte, len(proposal.TaskPrompts))
	if proposal.Stages != nil {
		raw, err := json.Marshal(proposal.Stages)
		return raw, prompts, childModeStages, err
	}
	normalized := *proposal.Tasks
	normalized.Children = append([]ManifestChild[TaskProposal]{}, proposal.Tasks.Children...)
	for n, child := range normalized.Children {
		text := proposal.TaskPrompts[child.Spec.PromptPath]
		digest, err := contentDigest(struct {
			ChildKey string `json:"childKey"`
			Prompt   string `json:"prompt"`
		}{child.ChildKey, text})
		if err != nil {
			return nil, nil, "", err
		}
		name := digest + ".md"
		spec := *child.Spec
		spec.PromptPath = "task-prompts/" + name
		normalized.Children[n].Spec = &spec
		prompts[name] = []byte(text)
	}
	raw, err := json.Marshal(&normalized)
	return raw, prompts, childModeTasks, err
}

func (w PlannerArtifactWriter) commit(ctx context.Context, markdown string, manifest []byte, prompts map[string][]byte, digest string) (plumbing.Hash, error) {
	base, err := w.Repository.CommitObject(plumbing.NewHash(w.BaseCommit))
	if err != nil {
		return plumbing.ZeroHash, err
	}
	files := map[string][]byte{"plan.md": []byte(markdown), "manifest.json": manifest}
	if w.selection != nil {
		record, err := json.Marshal(w.selection)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		files["planning-round.json"] = record
	}
	root, hashes, err := storePlannerFiles(ctx, w.Repository, files)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if len(prompts) > 0 {
		tree, objects, err := storePlannerFiles(ctx, w.Repository, prompts)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		hash, err := storeRootObject(ctx, w.Repository, tree)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		hashes = append(hashes, objects...)
		hashes = append(hashes, hash)
		root.Entries = append(root.Entries, object.TreeEntry{Name: "task-prompts", Mode: filemode.Dir, Hash: hash})
	}
	treeHash, err := storeRootObject(ctx, w.Repository, root)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	identity, err := json.Marshal(struct {
		StageUID    string
		ExecutionID string
		Revision    int64
		PlanDigest  string
	}{string(w.Stage.UID), w.ExecutionID, w.Revision, digest})
	if err != nil {
		return plumbing.ZeroHash, err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage proposal " + string(identity) + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	hashes = append(hashes, treeHash, hash)
	stageSum, executionSum := sha256.Sum256([]byte(w.Stage.UID)), sha256.Sum256([]byte(w.ExecutionID))
	reference := plumbing.ReferenceName("refs/tide/stage-proposals/" + hex.EncodeToString(stageSum[:]) + "/" + hex.EncodeToString(executionSum[:]))
	if err := shareRootArtifactDirectories(ctx, w.Repository, reference, hashes...); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := w.check(ctx); err != nil {
		return plumbing.ZeroHash, err
	}
	// One immutable receipt per execution, rather than a ref per content hash:
	// retrying the same execution with different output must be a collision.
	if err := retainRootArtifact(ctx, w.Repository, reference, hash); err != nil {
		return plumbing.ZeroHash, err
	}
	return hash, nil
}

func storePlannerFiles(ctx context.Context, repo *gogit.Repository, files map[string][]byte) (*object.Tree, []plumbing.Hash, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	tree := &object.Tree{Entries: make([]object.TreeEntry, 0, len(names))}
	hashes := make([]plumbing.Hash, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		blob := repo.Storer.NewEncodedObject()
		blob.SetType(plumbing.BlobObject)
		blob.SetSize(int64(len(files[name])))
		writer, err := blob.Writer()
		if err != nil {
			return nil, nil, err
		}
		_, writeErr := writer.Write(files[name])
		closeErr := writer.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			return nil, nil, err
		}
		hash, err := repo.Storer.SetEncodedObject(blob)
		if err != nil {
			return nil, nil, err
		}
		tree.Entries = append(tree.Entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: hash})
		hashes = append(hashes, hash)
	}
	return tree, hashes, nil
}

func (w PlannerArtifactWriter) artifactRef(path string, commit plumbing.Hash, raw []byte) tidev1.StageArtifactRef {
	sum := sha256.Sum256(raw)
	return tidev1.StageArtifactRef{Path: path, Commit: commit.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(w.Stage.UID), ExecutionID: w.ExecutionID}
}

func plannerArtifactPlan(stage *tidev1.Stage, revision int64, policy ResolvedPolicy, proposal *PlannerProposal, manifest []byte, mode string) (*tidev1.Stage, error) {
	scope := stage.DeepCopy()
	scope.Spec.Plan = &tidev1.StagePlanBinding{Revision: revision, ChildMode: mode, Acceptance: proposal.Acceptance, NoWork: proposal.NoWork}
	var digest string
	var err error
	if mode == childModeStages {
		digest, err = ManifestPlanDigest(scope, proposal.Stages, policy)
	} else {
		normalized, decodeErr := DecodeTaskProposalsWithLimits(manifest, nil, func(*TaskProposal) error { return nil })
		if decodeErr != nil {
			return nil, decodeErr
		}
		digest, err = ManifestPlanDigest(scope, normalized, policy)
	}
	if err != nil {
		return nil, err
	}
	scope.Spec.Plan.Digest = digest
	return scope, nil
}
