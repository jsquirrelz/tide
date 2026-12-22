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
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func rootProposalProject() *tidev1.Project {
	return &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "run", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages, OutcomePrompt: "Build the requested outcome.\nPreserve its acceptance criteria."}}
}

func TestDefaultRootManifestPreservesOutcomeAndInheritance(t *testing.T) {
	t.Parallel()
	project := rootProposalProject()
	project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new(approvalModeRequired)}}
	before := project.DeepCopy()
	first, err := DefaultRootManifest(project)
	if err != nil {
		t.Fatal(err)
	}
	second, err := DefaultRootManifest(project)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(before, project) {
		t.Fatal("root proposal changed across retries or mutated Project")
	}
	if len(first.Children) != 1 || first.Children[0].ChildKey != "root" || first.Children[0].Spec.Goal != project.Spec.OutcomePrompt {
		t.Fatal("default decomposition changed authored outcome")
	}
	if first.Children[0].Spec.Policy != nil || first.Children[0].Spec.Plan != nil {
		t.Fatal("default root froze inheritance or invented a plan")
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeStageProposals(raw, func(*StageProposal) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultRootManifestRejectsInvalidBootstrap(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"legacy", "empty", "whitespace", "oversize", "invalid UTF8", "explicit", "deleting", "byte limit"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			project := rootProposalProject()
			switch failure {
			case "legacy":
				project.Spec.TopologyMode = tidev1.TopologyModeLegacy
			case "empty":
				project.Spec.OutcomePrompt = ""
			case "whitespace":
				project.Spec.OutcomePrompt = " \n\t"
			case "oversize":
				project.Spec.OutcomePrompt = strings.Repeat("x", 16385)
			case "invalid UTF8":
				project.Spec.OutcomePrompt = string([]byte{255})
			case "explicit":
				project.Spec.StageRootManifest = &tidev1.StageArtifactRef{}
			case "deleting":
				now := metav1.Now()
				project.DeletionTimestamp = &now
			case "byte limit":
				project.Spec.StageLimits = &tidev1.StageLimits{MaxManifestBytes: new(int32(1))}
			}
			if _, err := DefaultRootManifest(project); err == nil {
				t.Fatal("invalid root bootstrap accepted")
			}
		})
	}
}

func TestRootManifestDigestBindsBehavior(t *testing.T) {
	t.Parallel()
	project := rootProposalProject()
	manifest, err := DefaultRootManifest(project)
	if err != nil {
		t.Fatal(err)
	}
	policy := ResolvePolicy()
	digest, err := RootManifestDigest(project, manifest, policy)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Children[0].Spec.Title = "Renamed display"
	renamed, err := RootManifestDigest(project, manifest, policy)
	if err != nil || renamed != digest {
		t.Fatal("display rename changed behavior digest", err)
	}
	manifest.Children[0].Spec.Goal += " Material change"
	changed, err := RootManifestDigest(project, manifest, policy)
	if err != nil || changed == digest {
		t.Fatal("root behavior change not bound", err)
	}
	manifest.Children[0].Spec.Goal = project.Spec.OutcomePrompt
	policy.Policy.Approval.Mode = new(approvalModeRequired)
	changed, err = RootManifestDigest(project, manifest, policy)
	if err != nil || changed == digest {
		t.Fatal("root policy change not bound", err)
	}
	manifest.Children = nil
	if _, err = RootManifestDigest(project, manifest, policy); err == nil {
		t.Fatal("empty root set accepted without outcome")
	}
}
