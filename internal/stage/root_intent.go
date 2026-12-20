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
	"encoding/json"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// RootIntentWriter records the complete root proposal before any child writes.
// Reader must bypass caches; Policy must resolve current installation/Project
// policy and reject applicable holds. CheckExclusive must guard the same Project
// admission acquisition throughout artifact persistence and status publication.
// A pending record is recoverable intent, never permission to dispatch.
type RootIntentWriter struct {
	Reader         client.Reader
	Status         client.SubResourceWriter
	Repository     *gogit.Repository
	Author         func(*tidev1.Project) (string, string)
	Policy         func(context.Context, *tidev1.Project) (ResolvedPolicy, error)
	CheckExclusive func(context.Context) error
}

// Ensure writes one immutable pending root intent. Lost responses recover by
// reading matching committed intent on the next call. Conflicts are returned
// without retry; changed pending inputs require an explicit recovery decision.
func (w RootIntentWriter) Ensure(ctx context.Context, expected *tidev1.Project) (*tidev1.Project, error) {
	if w.Reader == nil || w.Status == nil || w.Repository == nil || w.Policy == nil || w.Author == nil || w.CheckExclusive == nil || expected == nil || expected.UID == "" {
		return nil, fmt.Errorf("root intent requires authoritative readers, repository, policy and exclusive admission")
	}
	current, err := w.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if current.Status.StageRootAdmission != nil {
		return current, nil
	}
	if !current.Status.Git.CloneComplete || current.Status.Git.BranchName == "" || !validRootCommit(current.Status.Git.BaseSHA) {
		return nil, fmt.Errorf("root intent requires initialized workspace provenance")
	}
	manifest, err := readRootManifest(ctx, w.Repository, current)
	if err != nil {
		return nil, err
	}
	policy, err := w.Policy(ctx, current)
	if err != nil {
		return nil, err
	}
	digest, err := RootManifestDigest(current, manifest, policy)
	if err != nil {
		return nil, err
	}
	policyDigest, err := PolicyDigest(policy)
	if err != nil {
		return nil, err
	}
	if current.Status.StageRootPending != nil {
		if err := w.verifyPending(ctx, current, manifest, digest, policyDigest); err != nil {
			return nil, err
		}
		return w.unchanged(ctx, current, policyDigest)
	}
	if err := w.CheckExclusive(ctx); err != nil {
		return nil, err
	}
	name, email := w.Author(current)
	artifact, err := persistRootManifest(ctx, w.Repository, current, manifest, name, email)
	if err != nil {
		return nil, err
	}
	record := &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}, Artifact: artifact, Manifest: artifact, ManifestDigest: artifact.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages}
	fresh, err := w.unchanged(ctx, current, policyDigest)
	if err != nil {
		return nil, err
	}
	fresh.Status.StageRootPending = record
	if err := w.Status.Update(ctx, fresh); err != nil {
		return nil, fmt.Errorf("record pending root admission: %w", err)
	}
	observed, err := w.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(observed.Status.StageRootPending, record) {
		return nil, fmt.Errorf("pending root admission readback mismatch")
	}
	return observed, nil
}

func (w RootIntentWriter) read(ctx context.Context, expected *tidev1.Project) (*tidev1.Project, error) {
	if err := w.CheckExclusive(ctx); err != nil {
		return nil, err
	}
	var current tidev1.Project
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" {
		return nil, fmt.Errorf("root Project identity changed")
	}
	if err := validateRootProject(&current); err != nil {
		return nil, err
	}
	return &current, nil
}

func (w RootIntentWriter) unchanged(ctx context.Context, expected *tidev1.Project, policyDigest string) (*tidev1.Project, error) {
	current, err := w.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, ObservationChanged("project changed during root intent validation")
	}
	policy, err := w.Policy(ctx, current)
	if err != nil {
		return nil, err
	}
	digest, err := PolicyDigest(policy)
	if err != nil {
		return nil, err
	}
	if digest != policyDigest {
		return nil, fmt.Errorf("root policy changed during intent validation")
	}
	if err := w.CheckExclusive(ctx); err != nil {
		return nil, err
	}
	return current, nil
}

func (w RootIntentWriter) verifyPending(ctx context.Context, project *tidev1.Project, manifest *ChildManifest[StageProposal], digest, policyDigest string) error {
	record := project.Status.StageRootPending
	if err := validatePublicationIntent(record); err != nil {
		return err
	}
	if record.Key.Revision != 1 || record.Key.PlanDigest != digest || record.EffectivePolicyDigest != policyDigest || record.ChildMode != childModeStages || record.Artifact != record.Manifest || record.Manifest.SourceUID != string(project.UID) || record.Manifest.ExecutionID != "" {
		return fmt.Errorf("pending root intent differs from current root proposal")
	}
	if !validRootCommit(record.Manifest.Commit) {
		return fmt.Errorf("invalid pending root artifact commit")
	}
	commit, err := w.Repository.CommitObject(plumbing.NewHash(record.Manifest.Commit))
	if err != nil {
		return err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != project.Status.Git.BaseSHA {
		return fmt.Errorf("pending root artifact base lineage changed")
	}
	raw, err := ReadGitManifest(ctx, w.Repository, record.Manifest, project.Spec.StageLimits)
	if err != nil {
		return err
	}
	expected, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if string(raw) != string(expected) {
		return fmt.Errorf("pending root artifact differs from current root proposal")
	}
	return nil
}

// Explicit roots must be readable at the initialized Project base. A digest
// alone cannot authorize unrelated objects in a shared Git object database.
func readRootManifest(ctx context.Context, repo *gogit.Repository, project *tidev1.Project) (*ChildManifest[StageProposal], error) {
	ref := project.Spec.StageRootManifest
	if ref == nil {
		return DefaultRootManifest(project)
	}
	if err := validateRootProject(project); err != nil {
		return nil, err
	}
	if !project.Status.Git.CloneComplete || !validRootCommit(project.Status.Git.BaseSHA) || ref.Commit != project.Status.Git.BaseSHA {
		return nil, fmt.Errorf("explicit root manifest must be pinned to the initialized Project base")
	}
	raw, err := ReadGitManifest(ctx, repo, *ref, project.Spec.StageLimits)
	if err != nil {
		return nil, err
	}
	var header struct {
		APIVersion string `json:"apiVersion"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, manifestInvalid(err)
	}
	if header.APIVersion == importVersion {
		_, roots, err := decodeImportReview(ctx, repo, project, raw)
		return roots, err
	}
	manifest, err := DecodeStageProposalsWithLimits(raw, project.Spec.StageLimits, func(p *StageProposal) error {
		for _, contextRef := range p.ContextRefs {
			if _, err := ReadRetainedArtifact(ctx, repo, contextRef); err != nil {
				return fmt.Errorf("root context reference: %w", err)
			}
		}
		return nil
	})
	return manifest, manifestInvalid(err)
}
