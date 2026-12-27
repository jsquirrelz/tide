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
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr/testr"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/planreview"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func planFixture(t *testing.T) (*PlanHandler, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	artifacts, project, stage, _ := stageArtifactFixture(t)
	return &PlanHandler{StageWorkspaceRoot: artifacts.StageWorkspaceRoot, Client: artifacts.Client, JobsReader: artifacts.JobsReader, Log: testr.New(t)}, project, stage
}

func getPlan(h *PlanHandler, target string) (int, planreview.Plan, string) {
	router := chi.NewRouter()
	router.Get("/projects/{name}/plan", h.Get)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	var view planreview.Plan
	var failure errorBody
	if w.Code == http.StatusOK {
		_ = json.Unmarshal(w.Body.Bytes(), &view)
	} else {
		_ = json.Unmarshal(w.Body.Bytes(), &failure)
	}
	return w.Code, view, failure.Error
}

func TestPlanServesTheRetainedRevision(t *testing.T) {
	h, project, stage := planFixture(t)
	base := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace
	for _, target := range []string{base, base + "&stage=" + stage.Name, base + "&revision=1"} {
		code, view, failure := getPlan(h, target)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", target, code, failure)
		}
		if view.Stage.UID != string(stage.UID) || view.Project.UID != string(project.UID) || view.Revision != stage.Spec.Plan.Revision || view.Digest != stage.Spec.Plan.Digest || view.Generation != stage.Generation {
			t.Errorf("%s: another identity: %+v", target, view)
		}
		if len(view.Children) == 0 || view.Children[0].Prompt == "" || len(view.Children[0].Outputs) == 0 || len(view.Criteria) == 0 || view.Document == "" || view.State != planreview.StateAdmitted || view.Approve != "" {
			t.Errorf("%s: incomplete: %+v", target, view)
		}
	}
}

func TestPlanRefusesWhatItCannotShow(t *testing.T) {
	h, project, stage := planFixture(t)
	base := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace
	for target, want := range map[string]struct {
		code int
		text string
	}{
		"/projects/" + project.Name + "/plan": {400, "namespace"},
		"/projects/none/plan?namespace=ns":    {404, "not found"},
		base + "&revision=x":                  {400, "positive number"},
		base + "&revision=0":                  {400, "positive number"},
		base + "&revision=9":                  {409, "retains no revision 9; it has 1"},
		base + "&stage=none":                  {404, "not found"},
	} {
		if code, _, failure := getPlan(h, target); code != want.code || !strings.Contains(failure, want.text) {
			t.Errorf("%s: %d %q, want %d %q", target, code, failure, want.code, want.text)
		}
	}
	empty := *h
	empty.StageWorkspaceRoot = t.TempDir()
	if code, _, failure := getPlan(&empty, base); code != 503 || !strings.Contains(failure, "retained work could not be opened") {
		t.Errorf("pruned workspace: %d %q", code, failure)
	}
	ctx := t.Context()
	other := stage.DeepCopy()
	other.Name, other.UID, other.ResourceVersion = "other", "other-uid", ""
	if err := h.Client.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	if code, _, failure := getPlan(h, base); code != 409 || !strings.Contains(failure, "name one: other, "+stage.Name) && !strings.Contains(failure, "name one: "+stage.Name+", other") {
		t.Errorf("two planned Stages: %d %q", code, failure)
	}
	// The one that needs a decision is the one to show.
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(stage), stage); err != nil {
		t.Fatal(err)
	}
	stage.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "ApprovalRequired", ObservedGeneration: stage.Generation, LastTransitionTime: metav1.Now()}}
	if err := h.Client.Status().Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if code, view, failure := getPlan(h, base); code != 200 || view.Stage.Name != stage.Name {
		t.Errorf("waiting Stage: %d %q %q", code, view.Stage.Name, failure)
	}
	foreign := stage.DeepCopy()
	foreign.Name, foreign.UID, foreign.ResourceVersion = "foreign", "foreign-uid", ""
	foreign.Spec.ProjectRef.UID = "another-project"
	if err := h.Client.Create(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	if code, _, failure := getPlan(h, base+"&stage=foreign"); code != 409 || !strings.Contains(failure, "another Project") {
		t.Errorf("Stage of another Project: %d %q", code, failure)
	}
}

// The view compares an undecided plan with the accepted work it depends on now.
func TestPlanSaysWhenItWasOvertaken(t *testing.T) {
	h, project, stage := planFixture(t)
	ctx := t.Context()
	target := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace + "&stage=" + stage.Name
	_, admitted, _ := getPlan(h, target)
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(stage), stage); err != nil {
		t.Fatal(err)
	}
	sealed := stage.Status.AdmittedRevision.DeepCopy()
	pending := sealed.DeepCopy()
	pending.Seal, pending.AdmittedAt = "", nil
	stage.Status.PendingRevision, stage.Status.AdmittedRevision = pending, nil
	stage.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: string(project.UID), StageUID: string(stage.UID), Key: pending.Key, ArtifactHash: pending.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "reviewer"}
	if err := h.Client.Status().Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	code, view, failure := getPlan(h, target)
	if code != 200 || view.State != planreview.StateApproved || len(view.Warnings) != len(admitted.Warnings) {
		t.Fatalf("current plan: %d %s %q %+v", code, failure, view.State, view.Warnings)
	}
	// The fixture retains no planner run, so this comparison is asked directly.
	ancestry, err := stageadmission.ReadAncestry(ctx, h.Client, stage)
	if err != nil {
		t.Fatal(err)
	}
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo()
	for read, warnings := range map[string]int{project.Status.Git.BaseSHA: 0, stage.Spec.Plan.Artifact.Commit: 1, "": 0} {
		planned := planreview.Plan{ReadCommit: read}
		if err := checkPlannedWork(ctx, h.Client, repo, ancestry, &planned); err != nil || len(planned.Warnings) != warnings {
			t.Errorf("planner that read %q: %v %+v", read, err, planned.Warnings)
		}
	}
	producer := stage.DeepCopy()
	producer.Name, producer.UID, producer.ResourceVersion = "producer", "producer-uid", ""
	producer.Spec.Plan.Revision = 2
	producer.Status.Superseded = []tidev1.SupersededStageRevision{{Request: tidev1.StageRescope{From: sealed.Key, ToRevision: 2}, Admission: *sealed}}
	status := producer.Status.DeepCopy()
	if err := h.Client.Create(ctx, producer); err != nil {
		t.Fatal(err)
	}
	producer.Status = *status
	if err := h.Client.Status().Update(ctx, producer); err != nil {
		t.Fatal(err)
	}
	stage.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: "producer", UID: "producer-uid"}, Revision: 1, Evidence: "accepted"}}
	if err := h.Client.Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if code, view, failure = getPlan(h, target); code != 200 || view.State != planreview.StateOutdated || view.Warnings[0].Kind != planreview.WarningOutdated || view.Approve != "" {
		t.Fatalf("outdated: %d %s %q %+v", code, failure, view.State, view.Warnings)
	}
}

// A reviewer must not see the text of one revision with the identity of the next.
func TestPlanRefusesAStageThatMoved(t *testing.T) {
	h, project, stage := planFixture(t)
	reads := 0
	watching := h.Client.(stageArtifactFixtureClient).Client.(client.WithWatch)
	h.JobsReader = interceptor.NewClient(watching, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		err := c.Get(ctx, key, obj, opts...)
		if scope, ok := obj.(*tidev1.Stage); ok && key.Name == stage.Name && err == nil {
			if reads++; reads > 2 {
				scope.Generation++
			}
		}
		return err
	}})
	target := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace + "&stage=" + stage.Name
	if code, _, failure := getPlan(h, target); code != 409 || !strings.Contains(failure, "changed") {
		t.Errorf("after %d reads: %d %q", reads, code, failure)
	}
	h.JobsReader = interceptor.NewClient(watching, interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
		return errors.New("API down")
	}})
	if code, _, failure := getPlan(h, "/projects/"+project.Name+"/plan?namespace="+project.Namespace); code != 503 || strings.Contains(failure, "API down") {
		t.Errorf("failed list: %d %q", code, failure)
	}
}
