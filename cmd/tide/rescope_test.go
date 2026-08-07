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

// Plan 62-09 Task 1 — RED tests for `tide rescope`. The writer-pod seam
// (rescopeWriterPodRunner) allows every behavioral assertion without a live
// apiserver, mirroring artifact_get_run_test.go's fakeRunner idiom.
package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	fakeclientset "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// fakeRescopeWriter is a test-injectable rescopeWriterPodRunner that records
// calls and returns caller-controlled errors, mirroring artifact_get_run_test.go's fakeRunner.
type fakeRescopeWriter struct {
	createCalls     atomic.Int32
	errToReturn     error
	capturedContent []byte
	capturedPath    string
}

func (f *fakeRescopeWriter) run(
	_ context.Context, _ kubernetes.Interface, _, _, artifactRelPath string, content []byte, _ string, _ io.Writer,
) error {
	f.createCalls.Add(1)
	f.capturedContent = content
	f.capturedPath = artifactRelPath
	return f.errToReturn
}

func injectRescopeWriter(f *fakeRescopeWriter) func() {
	orig := rescopeWriterPodRunner
	rescopeWriterPodRunner = f.run
	return func() { rescopeWriterPodRunner = orig }
}

func rescopeFixtureProject(name, ns string) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, UID: types.UID("proj-uid-rescope-1")},
		Spec: tidev1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
			OutcomePrompt:  "original outcome text",
		},
	}
}

func rescopeFixturePhase(name, projectName, ns string) *tidev1alpha3.Phase {
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
	}
}

func rescopeFixtureMilestone(name, projectName, ns string) *tidev1alpha3.Milestone {
	return &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
	}
}

func rescopeFixturePlan(name, projectName, ns string) *tidev1alpha3.Plan {
	return &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
	}
}

func writeGoalFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "goal.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write goal file: %v", err)
	}
	return path
}

func TestRescopeTaskTargetRejected(t *testing.T) {
	fw := &fakeRescopeWriter{}
	restore := injectRescopeWriter(fw)
	defer restore()

	goalFile := writeGoalFile(t, "new goal text")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	cs := fakeclientset.NewSimpleClientset()

	err := rescopeRun(context.Background(), c, cs, "default", "task/t1", goalFile, "", "tide-projects", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected task/<name> target to be rejected")
	}
	if !strings.Contains(err.Error(), "not rescopable") || !strings.Contains(err.Error(), "Plan") {
		t.Errorf("expected message naming Tasks not rescopable + rescope the Plan; got %q", err.Error())
	}
	if n := fw.createCalls.Load(); n != 0 {
		t.Errorf("expected 0 writer-pod invocations for a rejected target; got %d", n)
	}
}

func TestRescopeOversizedGoalFileRejected(t *testing.T) {
	fw := &fakeRescopeWriter{}
	restore := injectRescopeWriter(fw)
	defer restore()

	oversized := strings.Repeat("a", maxGoalFileBytes+1)
	goalFile := writeGoalFile(t, oversized)

	proj := rescopeFixtureProject("my-project", "default")
	phase := rescopeFixturePhase("ph-a", "my-project", "default")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(proj, phase).Build()
	cs := fakeclientset.NewSimpleClientset()

	err := rescopeRun(context.Background(), c, cs, "default", "phase/ph-a", goalFile, "", "tide-projects", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected oversized goal file to be rejected")
	}
	if !strings.Contains(err.Error(), "exceeding") {
		t.Errorf("expected the cap to be named in the error; got %q", err.Error())
	}
	if n := fw.createCalls.Load(); n != 0 {
		t.Errorf("expected 0 writer-pod invocations for an oversized file; got %d", n)
	}
}

func TestRescopeMissingGoalFileRejectedBeforeClusterCall(t *testing.T) {
	fw := &fakeRescopeWriter{}
	restore := injectRescopeWriter(fw)
	defer restore()

	// No objects in the fake client — if rescopeRun tried a cluster call
	// before validating --goal-file, this would fail with a NotFound error
	// instead of the file-read error we assert below.
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	cs := fakeclientset.NewSimpleClientset()

	err := rescopeRun(context.Background(), c, cs, "default", "phase/ph-a", "/nonexistent/goal.md", "", "tide-projects", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected missing --goal-file to be rejected")
	}
	if !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("expected a file-read error; got %q", err.Error())
	}
	if n := fw.createCalls.Load(); n != 0 {
		t.Errorf("expected 0 writer-pod invocations; got %d", n)
	}
}

func TestRescopeWriterPodFailureLeavesMarkerUnset(t *testing.T) {
	fw := &fakeRescopeWriter{errToReturn: errors.New("injected writer pod failure")}
	restore := injectRescopeWriter(fw)
	defer restore()

	goalFile := writeGoalFile(t, "edited phase brief")
	proj := rescopeFixtureProject("my-project", "default")
	phase := rescopeFixturePhase("ph-a", "my-project", "default")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(proj, phase).Build()
	cs := fakeclientset.NewSimpleClientset()

	err := rescopeRun(context.Background(), c, cs, "default", "phase/ph-a", goalFile, "", "tide-projects", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected the writer-pod failure to surface")
	}
	if !strings.Contains(err.Error(), "injected writer pod failure") {
		t.Errorf("expected the underlying writer error to propagate; got %q", err.Error())
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Rescope != nil {
		t.Errorf("T-62-09-04: marker must stay unset when the writer pod fails; got %+v", got.Spec.Rescope)
	}
}

func TestRescopeProjectBranchSpawnsNoPod(t *testing.T) {
	fw := &fakeRescopeWriter{}
	restore := injectRescopeWriter(fw)
	defer restore()

	goalFile := writeGoalFile(t, "revised project outcome")
	proj := rescopeFixtureProject("my-project", "default")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(proj).Build()
	cs := fakeclientset.NewSimpleClientset()

	var out bytes.Buffer
	err := rescopeRun(context.Background(), c, cs, "default", "project/my-project", goalFile, "widen scope", "tide-projects", &out, io.Discard)
	if err != nil {
		t.Fatalf("rescopeRun project branch: %v", err)
	}
	if n := fw.createCalls.Load(); n != 0 {
		t.Errorf("D-62-09b: project rescope must spawn no writer pod; got %d invocations", n)
	}

	var got tidev1alpha3.Project
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-project"}, &got); gerr != nil {
		t.Fatalf("get project: %v", gerr)
	}
	if got.Spec.OutcomePrompt != "revised project outcome" {
		t.Errorf("OutcomePrompt = %q, want the edited content", got.Spec.OutcomePrompt)
	}
	if got.Spec.Rescope == nil {
		t.Fatal("expected Spec.Rescope to be set")
	}
	if got.Spec.Rescope.Revision != 1 {
		t.Errorf("Revision = %d, want 1 for a first rescope", got.Spec.Rescope.Revision)
	}
	if got.Spec.Rescope.Note != "widen scope" {
		t.Errorf("Note = %q, want the --note value", got.Spec.Rescope.Note)
	}
	if !strings.Contains(out.String(), "project/my-project") {
		t.Errorf("expected success output to name the node; got %q", out.String())
	}
}

func TestRescopeCELRejectionSurfacedVerbatim(t *testing.T) {
	fw := &fakeRescopeWriter{}
	restore := injectRescopeWriter(fw)
	defer restore()

	goalFile := writeGoalFile(t, "edited phase brief")
	proj := rescopeFixtureProject("my-project", "default")
	phase := rescopeFixturePhase("ph-a", "my-project", "default")
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(proj, phase).Build()
	const admissionMsg = "admission webhook \"vphase.kb.io\" denied the request: rescope revision must not move backwards"
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(_ context.Context, _ client.WithWatch, _ client.Object, _ client.Patch, _ ...client.PatchOption) error {
			return errors.New(admissionMsg)
		},
	})
	cs := fakeclientset.NewSimpleClientset()

	err := rescopeRun(context.Background(), c, cs, "default", "phase/ph-a", goalFile, "", "tide-projects", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected the injected admission error to surface")
	}
	if !strings.Contains(err.Error(), admissionMsg) {
		t.Errorf("expected the admission message verbatim, not paraphrased; got %q", err.Error())
	}
	// The writer pod DID succeed in this scenario (stub returns nil) — the
	// CEL rejection happens at the marker-patch step, after the write.
	if n := fw.createCalls.Load(); n != 1 {
		t.Errorf("expected exactly 1 writer-pod invocation before the CEL rejection; got %d", n)
	}
}

func TestRescopeRevisionIncrementsFromExisting(t *testing.T) {
	fw := &fakeRescopeWriter{}
	restore := injectRescopeWriter(fw)
	defer restore()

	goalFile := writeGoalFile(t, "second edit")
	proj := rescopeFixtureProject("my-project", "default")
	plan := rescopeFixturePlan("pl-a", "my-project", "default")
	plan.Spec.Rescope = &tidev1alpha3.RescopeMarker{Revision: 3, RequestedAt: metav1.Now()}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(proj, plan).Build()
	cs := fakeclientset.NewSimpleClientset()

	if err := rescopeRun(context.Background(), c, cs, "default", "plan/pl-a", goalFile, "", "tide-projects", io.Discard, io.Discard); err != nil {
		t.Fatalf("rescopeRun: %v", err)
	}

	var got tidev1alpha3.Plan
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "pl-a"}, &got); gerr != nil {
		t.Fatalf("get plan: %v", gerr)
	}
	if got.Spec.Rescope.Revision != 4 {
		t.Errorf("Revision = %d, want 4 (max(existing,0)+1)", got.Spec.Rescope.Revision)
	}
}

func TestRescopeArtifactFilenamePerKind(t *testing.T) {
	cases := []struct {
		target       string
		wantFilename string
	}{
		{"milestone/ms-a", "MILESTONE.md"},
		{"phase/ph-a", "PHASE-BRIEF.md"},
		{"plan/pl-a", "PLAN.md"},
	}
	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			fw := &fakeRescopeWriter{}
			restore := injectRescopeWriter(fw)
			defer restore()

			goalFile := writeGoalFile(t, "content for "+tc.target)
			proj := rescopeFixtureProject("my-project", "default")
			ms := rescopeFixtureMilestone("ms-a", "my-project", "default")
			ph := rescopeFixturePhase("ph-a", "my-project", "default")
			pl := rescopeFixturePlan("pl-a", "my-project", "default")
			c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(proj, ms, ph, pl).Build()
			cs := fakeclientset.NewSimpleClientset()

			if err := rescopeRun(context.Background(), c, cs, "default", tc.target, goalFile, "", "tide-projects", io.Discard, io.Discard); err != nil {
				t.Fatalf("rescopeRun: %v", err)
			}
			if !strings.HasSuffix(fw.capturedPath, "/"+tc.wantFilename) {
				t.Errorf("writer pod path = %q, want suffix %q", fw.capturedPath, tc.wantFilename)
			}
			if string(fw.capturedContent) != "content for "+tc.target {
				t.Errorf("writer pod content = %q, want the goal-file bytes verbatim", fw.capturedContent)
			}
		})
	}
}
