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
	"errors"
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestSuppliedEvidenceBindsBothCommits(t *testing.T) {
	t.Parallel()
	repo, dir, proof, raw := gitManifestFixture(t)
	changed := commitManifestFixture(t, repo, dir, []byte("different"))
	restored := commitManifestFixture(t, repo, dir, raw)
	later := commitManifestFixture(t, repo, dir, []byte("newer"))
	project := &tidev1.Project{}
	project.UID = "source-uid"
	for _, tc := range []struct {
		name, base, manifest string
		ref                  tidev1.StageArtifactRef
		valid                bool
	}{
		{"same file", restored.Commit, proof.Commit, proof, true},
		{"changed at base", changed.Commit, proof.Commit, proof, false},
		{"changed at origin", restored.Commit, changed.Commit, changed, false},
		{"after plan", restored.Commit, proof.Commit, restored, false},
		{"after initialization", restored.Commit, later.Commit, proof, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project.Status.Git.BaseSHA = tc.base
			if err := VerifySuppliedEvidence(t.Context(), repo, project, tc.manifest, tc.ref); (err == nil) != tc.valid {
				t.Fatalf("expected valid=%t, got %v", tc.valid, err)
			}
		})
	}
}

func TestSuppliedPlanLineage(t *testing.T) {
	t.Parallel()
	repo, dir, child, _ := gitManifestFixture(t)
	parent := commitManifestFixture(t, repo, dir, []byte("containing manifest"))
	base := commitManifestFixture(t, repo, dir, []byte("project base"))
	later := commitManifestFixture(t, repo, dir, []byte("unreviewed"))
	project := &tidev1.Project{}
	project.UID = "source-uid"
	project.Status.Git.BaseSHA = base.Commit
	for _, tc := range []struct {
		name                         string
		manifest, artifact, children tidev1.StageArtifactRef
		valid                        bool
	}{
		{"pinned predecessor", parent, child, child, true},
		{"child after parent but in project", parent, base, base, false},
		{"parent after base", later, child, child, false},
		{"split binding", parent, child, parent, false},
		{"foreign author", parent, child, tidev1.StageArtifactRef{Commit: child.Commit, SourceUID: "other"}, false},
		{"execution claim", parent, tidev1.StageArtifactRef{Commit: child.Commit, SourceUID: child.SourceUID, ExecutionID: "worker"}, child, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := &tidev1.StagePlanBinding{Artifact: tc.artifact, ChildrenManifest: tc.children}
			if err := VerifySuppliedPlanLineage(t.Context(), repo, project, tc.manifest.Commit, plan); (err == nil) != tc.valid {
				t.Fatalf("valid=%t, got %v", tc.valid, err)
			}
		})
	}
}

func TestReadPendingPlanChildren(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"valid", "policy changed", "manifest hash", "plan digest", "approval", "unsealed binding", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w, _ := plannerArtifactFixture(t)
			plan, err := w.Persist(ctx, plannerEnvelopeFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			w.Stage.Spec.Plan = plan
			if scenario == "approval" {
				w.Policy.Policy.Approval.Mode = new("required")
			}
			policyDigest, err := PolicyDigest(w.Policy)
			if err != nil {
				t.Fatal(err)
			}
			record := &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: plan.ChildMode}
			w.Stage.Status.PendingRevision = record
			switch scenario {
			case "policy changed":
				w.Policy.Policy.Failure.Profile = new("conservative")
			case "manifest hash":
				plan.ChildrenManifest.SHA256 = plan.Artifact.SHA256
				record.Manifest = plan.ChildrenManifest
				record.ManifestDigest = plan.ChildrenManifest.SHA256
			case "plan digest":
				plan.Digest = plan.Artifact.SHA256
				record.Key.PlanDigest = plan.Digest
			case "unsealed binding":
				record.Seal = plan.Digest
			case "cancelled":
				cancel()
			}
			before := w.Stage.DeepCopy()
			children, err := ReadPendingPlanChildren(ctx, w.Repository, w.Project, w.Stage, w.Policy)
			if scenario == "valid" {
				if err != nil || len(children) != 1 {
					t.Fatal("complete manifest not reconstructed", err)
				}
				task := children[0].Pending.(*tidev1.Task)
				if task.UID != "" || task.Spec.StageRef.UID != string(w.Stage.UID) || task.Spec.StageRef.PlanDigest != plan.Digest {
					t.Fatal("invalid pending child identity")
				}
			} else if err == nil || children != nil {
				t.Fatal("invalid manifest returned children")
			}
			if scenario == "approval" && !errors.Is(err, ErrApprovalRequired) {
				t.Fatal("approval hold lost", err)
			}
			if !reflect.DeepEqual(before, w.Stage) {
				t.Fatal("reader mutated parent")
			}
		})
	}
}
