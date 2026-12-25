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

package operator_test

import (
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
)

// testScheme registers the core and TIDE types for the fake clients.
func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(s))
	utilruntime.Must(tidev1.AddToScheme(s))
	return s
}

// makeProject is a Project fixture with optional AwaitingApproval condition.
func makeProject(name string) *tidev1.Project {
	return &tidev1.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo: "https://example.com/repo.git",
		},
		Status: tidev1.ProjectStatus{Phase: "Running"},
	}
}

// makeStageProject is makeProject with Stage topology.
func makeStageProject(name string) *tidev1.Project {
	p := makeProject(name)
	p.Spec.TopologyMode = tidev1.TopologyModeStages
	return p
}

func stageApprovalFixture() (*tidev1.Project, *tidev1.Stage, operator.StageApprovalOptions) {
	project := makeProject("root")
	project.UID = "project-uid"
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	key := tidev1.StageRevisionKey{Revision: 2, PlanDigest: strings.Repeat("a", 64)}
	artifact := tidev1.StageArtifactRef{Path: "plan.md", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: "stage-uid"}
	manifest := artifact
	manifest.Path = "children.json"
	manifest.SHA256 = strings.Repeat("d", 64)
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "selected", Namespace: "default", UID: "stage-uid", ResourceVersion: "4", Generation: 3}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref, ParentAdmission: tidev1.StageParentAdmission{Revision: 1, PlanDigest: strings.Repeat("f", 64), ChildKey: "root"}, Title: "Review", Goal: "Deliver", Plan: &tidev1.StagePlanBinding{Revision: key.Revision, Digest: key.PlanDigest, Artifact: artifact, ChildrenManifest: manifest, ChildMode: "tasks"}}}
	stage.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: artifact, Manifest: manifest, ManifestDigest: manifest.SHA256, EffectivePolicyDigest: strings.Repeat("e", 64), ChildMode: "tasks"}
	return project, stage, operator.StageApprovalOptions{Revision: 2, Digest: key.PlanDigest, Actor: "operator@example.invalid", UID: string(stage.UID), ProjectUID: string(project.UID), Generation: stage.Generation}
}
