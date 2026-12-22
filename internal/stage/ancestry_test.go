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
	"fmt"
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func ancestryFixture(t *testing.T, depth int) (*tidev1alpha3.Project, []*tidev1alpha3.Stage) {
	t.Helper()
	project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1alpha3.ProjectSpec{TopologyMode: tidev1alpha3.TopologyModeStages}}
	ref := tidev1alpha3.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	parent := ref
	stages := make([]*tidev1alpha3.Stage, 0, depth)
	for i := range depth {
		name := fmt.Sprintf("stage-%d", i)
		scope := &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: project.Namespace, UID: types.UID(name + "-uid"), ResourceVersion: "1"}, Spec: tidev1alpha3.StageSpec{ProjectRef: ref, ParentRef: parent}}
		stages = append(stages, scope)
		parent = tidev1alpha3.ScopeRef{Kind: "Stage", Name: name, UID: string(scope.UID)}
	}
	return project, stages
}

func ancestryReader(t *testing.T, project *tidev1alpha3.Project, stages []*tidev1alpha3.Stage) client.Reader {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	objects := make([]client.Object, 0, 1+len(stages))
	objects = append(objects, project)
	for _, s := range stages {
		objects = append(objects, s)
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
}

func TestReadAncestryResolvesOrderedPolicy(t *testing.T) {
	t.Parallel()
	project, stages := ancestryFixture(t, 4)
	project.Spec.StageDefaults = &tidev1alpha3.StagePolicy{Approval: &tidev1alpha3.StageApprovalPolicy{Mode: new(approvalModeRequired)}}
	stages[0].Spec.Policy = &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{MaxRepairAttempts: new(int32(4))}}
	stages[3].Spec.Policy = &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{MaxRepairAttempts: new(int32(0))}}
	got, err := ReadAncestry(context.Background(), ancestryReader(t, project, stages), stages[3])
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stages) != 4 {
		t.Fatalf("got %d ancestors", len(got.Stages))
	}
	for i, s := range got.Stages {
		if s.UID != stages[i].UID {
			t.Fatal("incorrect inheritance order")
		}
	}
	policy := ResolvePolicy(got.PolicyLayers()...)
	if *policy.Policy.Approval.Mode != approvalModeRequired || policy.VerificationAttempts() != 1 || policy.Sources["verification.maxRepairAttempts"].UID != string(stages[3].UID) {
		t.Fatalf("incorrect inherited policy: %+v", policy)
	}
	got.Stages[3].Spec.Title = "changed snapshot"
	if stages[3].Spec.Title != "" {
		t.Fatal("snapshot aliases proposal")
	}
}

func TestReadAncestryRejectsInvalidMembership(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, want string
		mutate     func(*tidev1alpha3.Project, []*tidev1alpha3.Stage, *tidev1alpha3.Stage)
	}{
		{"replaced project", "project identity changed", func(p *tidev1alpha3.Project, _ []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) { p.UID = "replacement" }},
		{"replaced parent", "parent Stage identity changed", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[1].UID = "replacement"
		}},
		{"foreign project ancestor", "foreign identity", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[1].Spec.ProjectRef.UID = "foreign"
		}},
		{"cycle", "containment cycle", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[0].Spec.ParentRef = s[2].Spec.ParentRef
		}},
		{"missing parent", "read parent Stage", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[1].Spec.ParentRef.Name = "missing"
			s[1].Spec.ParentRef.Kind = "Stage"
		}},
		{"invalid parent kind", "invalid Stage parent", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[1].Spec.ParentRef.Kind = "Task"
		}},
		{"wrong root", "root Stage parent differs", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[0].Spec.ParentRef.UID = "wrong"
		}},
		{"legacy project", "not an active Stage-mode", func(p *tidev1alpha3.Project, _ []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			p.Spec.TopologyMode = ""
		}},
		{"deleting project", "not an active Stage-mode", func(p *tidev1alpha3.Project, _ []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			p.DeletionTimestamp = new(metav1.Now())
			p.Finalizers = []string{"test"}
		}},
		{"deleting current", "current Stage is deleting", func(_ *tidev1alpha3.Project, s []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			s[2].DeletionTimestamp = new(metav1.Now())
			s[2].Finalizers = []string{"test"}
		}},
		{"stale version", "resourceVersion changed", func(_ *tidev1alpha3.Project, _ []*tidev1alpha3.Stage, p *tidev1alpha3.Stage) {
			p.ResourceVersion = "old"
		}},
		{"reparent proposal", "immutable membership changed", func(_ *tidev1alpha3.Project, _ []*tidev1alpha3.Stage, p *tidev1alpha3.Stage) {
			p.Spec.ParentRef.UID = "other"
		}},
		{"tightened depth", "depth exceeds", func(p *tidev1alpha3.Project, _ []*tidev1alpha3.Stage, _ *tidev1alpha3.Stage) {
			p.Spec.StageLimits = &tidev1alpha3.StageLimits{MaxDepth: new(int32(2))}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			project, stages := ancestryFixture(t, 3)
			proposed := stages[2].DeepCopy()
			tc.mutate(project, stages, proposed)
			got, err := ReadAncestry(context.Background(), ancestryReader(t, project, stages), proposed)
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %+v, %v; want %s", got, err, tc.want)
			}
			// Only a stale version of the same Stage is a race a fresh read resolves.
			requireObservationRace(t, err, tc.name == "stale version")
		})
	}
}

func TestReadAncestryCreateAndHardDepthLimit(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{1, 4, 5} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			t.Parallel()
			project, stages := ancestryFixture(t, depth)
			proposed := stages[depth-1].DeepCopy()
			proposed.UID = ""
			proposed.ResourceVersion = ""
			got, err := ReadAncestry(context.Background(), ancestryReader(t, project, stages[:depth-1]), proposed)
			if depth <= 4 {
				if err != nil || got == nil {
					t.Fatalf("valid create: %v", err)
				}
			} else if got != nil || err == nil || !strings.Contains(err.Error(), "depth exceeds") {
				t.Fatalf("depth overflow: %+v %v", got, err)
			}
		})
	}
}
