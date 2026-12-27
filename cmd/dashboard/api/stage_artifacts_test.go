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
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// The fake client omits list resourceVersions; native admission requires the
// authoritative list snapshot marker that a real API server always supplies.
type stageArtifactFixtureClient struct{ client.Client }

func TestStageArtifactsRejectForgedProjectAcceptance(t *testing.T) {
	h, project, _, _ := stageArtifactFixture(t)
	ctx := context.Background()
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "StageProjectAccepted", ObservedGeneration: project.Generation})
	if err := h.Client.Status().Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo()
	if files, _, err := readStageScopeArtifacts(ctx, h.JobsReader, repo, project); err == nil || len(files) != 0 {
		t.Fatal("Project condition without original root acceptance supplied accepted artifact state")
	}
}

type stageArtifactObjectReadCounter struct {
	storage.Storer
	fs     billy.Filesystem
	counts map[plumbing.Hash]int
}

func (c *stageArtifactObjectReadCounter) Filesystem() billy.Filesystem { return c.fs }
func (c *stageArtifactObjectReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	c.counts[hash]++
	return c.Storer.EncodedObject(kind, hash)
}

// Count the original storer, excluding the independent uncached final proof.
// Repeated requests must authenticate again, including restored native refs.
func TestStageArtifactBatchBoundsRepeatedNativeReads(t *testing.T) {
	h, p, _, task := stageArtifactFixture(t)
	repo, err := gogit.PlainOpen(filepath.Join(h.StageWorkspaceRoot, string(p.UID), "workspace", "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	base := repo.Storer
	counter := &stageArtifactObjectReadCounter{Storer: base, fs: base.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
	repo.Storer = counter
	ctx := context.Background()
	for range 2 {
		counter.counts = make(map[plumbing.Hash]int)
		files, state, err := readStageScopeArtifacts(ctx, h.JobsReader, repo, task)
		if err != nil || state != scopeStateAccepted || len(files) == 0 || len(counter.counts) == 0 {
			t.Fatal("original accepted artifact read failed", state, len(files), err)
		}
		for hash, count := range counter.counts {
			if count > 1 {
				t.Errorf("artifact batch reread original object %s %d times", hash, count)
			}
		}
	}
	refs, err := base.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	var accepted *plumbing.Reference
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), "refs/tide/task-acceptances/") {
			accepted = ref
		}
		return nil
	}); err != nil || accepted == nil {
		t.Fatal("original acceptance reference missing", err)
	}
	refs.Close()
	if err := base.RemoveReference(accepted.Name()); err != nil {
		t.Fatal(err)
	}
	if files, _, err := readStageScopeArtifacts(ctx, h.JobsReader, repo, task); err == nil || len(files) != 0 {
		t.Fatal("prior artifact batch concealed missing acceptance")
	}
	if err := base.SetReference(accepted); err != nil {
		t.Fatal(err)
	}
	if files, _, err := readStageScopeArtifacts(ctx, h.JobsReader, repo, task); err != nil || len(files) == 0 {
		t.Fatal("exact restored acceptance failed fresh validation", err)
	}
}

func (c stageArtifactFixtureClient) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := c.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	list.SetResourceVersion("fixture-snapshot")
	return nil
}

func TestStageArtifactsRequireNativeStageAcceptance(t *testing.T) {
	h, p, s, _ := stageArtifactFixture(t)
	ctx := context.Background()
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	meta.SetStatusCondition(&s.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionTrue, Reason: "StageAccepted", ObservedGeneration: s.Generation})
	if err := h.Client.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	w := stageArtifactRequest(h, p, "stage", s, nil)
	var result nodeArtifacts
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || result.State != artifactStateError || len(result.Files) != 0 {
		t.Fatal("forged accepted Stage condition released unauthenticated evidence", w.Code, w.Body.String())
	}
}

// Original accepted Task evidence is retained; the own outcome identity,
// failed transport and charge below are synthetic read-service test inputs.
func TestStageArtifactsExposeOwnOutcomeEvidenceWithoutAcceptance(t *testing.T) {
	h, p, s, task := stageArtifactFixture(t)
	ctx := context.Background()
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	s.Finalizers = append(s.Finalizers, budget.StageAccountingFinalizer)
	if err := h.Client.Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(filepath.Join(h.StageWorkspaceRoot, string(p.UID), "workspace", "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	workerRuntime, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.NewOutcomeCheckInput(ctx, h.Client, repo, s, workerRuntime.Provider, workerRuntime.Image, workerRuntime.Caps)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := (stageadmission.OutcomeCheckInputWriter{Reader: h.Client, Repository: repo, AuthorName: "Outcome read test", AuthorEmail: "read@example.invalid", Check: func(context.Context, *gogit.Repository, *tidev1.Stage, *stageadmission.OutcomeCheckInput) error {
		return nil
	}}).Persist(ctx, s, input)
	if err != nil {
		t.Fatal(err)
	}
	e, err := stageadmission.NewOutcomeExecution(s, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Now().UTC().Truncate(time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.JobUID = "Running", "synthetic-outcome-job"
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: e.RequestedAt}
	e.DispatchStartedAt = &e.RequestedAt
	s.Status.VerificationExecution = e
	check, err := stageadmission.ReadTaskCheckOutput(ctx, repo, task, *task.Status.StageCheckExecution.Output)
	if err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(s.UID), LoopRunID: string(s.UID), AttemptID: e.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: e.RequestedAt.Add(time.Second), Usage: check.Usage, Reason: "synthetic failed outcome"}
	output, err := (stageadmission.OutcomeOutputWriter{Repository: repo, Stage: s, AuthorName: "Outcome read test", AuthorEmail: "read@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = "Failed", output, new(metav1.NewTime(out.CompletedAt)), true, new(out.Usage.EstimatedCostCents)
	if err := h.Client.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, err := (stageadmission.OutcomeSettlementWriter{Reader: h.Client, Repository: repo, AuthorName: "Outcome read test", AuthorEmail: "read@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, s); err != nil {
		t.Fatal(err)
	}
	w := stageArtifactRequest(h, p, "stage", s, nil)
	var result nodeArtifacts
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	evidence := map[string]bool{}
	for _, file := range result.Files {
		evidence[file.Evidence] = true
	}
	if w.Code != 200 || result.State != "available" || result.ScopeState == scopeStateAccepted || !evidence["Independent outcome input"] || !evidence["Independent outcome output"] || !evidence["Outcome charge archive"] {
		t.Fatal("own outcome evidence missing or promoted to accepted Stage", w.Code, w.Body.String())
	}
	s.Status.VerificationExecution.Output.SHA256 = strings.Repeat("f", 64)
	if err := h.Client.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	w = stageArtifactRequest(h, p, "stage", s, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.State != artifactStateError || len(result.Files) != 0 {
		t.Fatal("corrupt own outcome released a partial artifact batch", w.Body.String())
	}
}

// This fixture is the first real CLI/manager/native-Job accepted Project.
// Its immutable Git store and three allowlisted CRs contain no signed Job
// transports or credentials; provenance is recorded in the adoption record.
func stageArtifactFixture(t *testing.T) (*ArtifactsHandler, *tidev1.Project, *tidev1.Stage, *tidev1.Task) {
	t.Helper()
	raw, err := os.ReadFile("testdata/stage-artifacts/scopes.json")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	var project tidev1.Project
	var stage tidev1.Stage
	var task tidev1.Task
	for _, item := range list.Items {
		var header struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal(item, &header); err != nil {
			t.Fatal(err)
		}
		var obj any
		switch header.Kind {
		case "Project":
			obj = &project
		case "Stage":
			obj = &stage
		case "Task":
			obj = &task
		default:
			t.Fatal(header.Kind)
		}
		if err := json.Unmarshal(item, obj); err != nil {
			t.Fatal(err)
		}
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := stageArtifactFixtureClient{fake.NewClientBuilder().WithScheme(scheme).WithObjects(&project, &stage, &task).WithStatusSubresource(&project, &stage, &task).Build()}
	workspace := t.TempDir()
	dir := filepath.Join(workspace, string(project.UID), "workspace")
	file, err := os.Open("testdata/stage-artifacts/repo.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	z, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = z.Close() }()
	archive := tar.NewReader(z)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsLocal(header.Name) || (header.Name != "repo.git/" && header.Name != "repo.git" && !strings.HasPrefix(header.Name, "repo.git/")) {
			t.Fatal("invalid fixture path")
		}
		name := filepath.Join(dir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(name, 0755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if header.Size > 2*1024*1024 {
				t.Fatal("invalid fixture blob bound")
			}
			if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(archive)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, data, 0644); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("invalid fixture file type")
		}
	}
	return &ArtifactsHandler{Client: c, JobsReader: c, StageWorkspaceRoot: workspace}, &project, &stage, &task
}

func stageArtifactRequest(h *ArtifactsHandler, project *tidev1.Project, kind string, scope client.Object, edit func(url.Values)) *httptest.ResponseRecorder {
	q := url.Values{"project": {project.Name}, "namespace": {project.Namespace}, "projectUid": {string(project.UID)}, "scopeUid": {string(scope.GetUID())}}
	if edit != nil {
		edit(q)
	}
	router := chi.NewRouter()
	router.Get("/nodes/{kind}/{name}/artifacts", h.Get)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nodes/"+kind+"/"+scope.GetName()+"/artifacts?"+q.Encode(), nil))
	return w
}

func TestStageArtifactsReadOriginalNativeEvidenceWithoutRemoteOrSecrets(t *testing.T) {
	h, project, stage, task := stageArtifactFixture(t)
	for _, tc := range []struct {
		kind  string
		scope client.Object
		count int
	}{{"project", project, 1}, {"stage", stage, 3}, {"task", task, 4}} {
		t.Run(tc.kind, func(t *testing.T) {
			w := stageArtifactRequest(h, project, tc.kind, tc.scope, nil)
			var out nodeArtifacts
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || out.State != "available" || out.Source != "retained-workspace" || len(out.Files) != tc.count {
				t.Fatalf("native read: %d %s", w.Code, w.Body.String())
			}
			for _, f := range out.Files {
				if f.Reference == nil || f.Reference.SourceUID != string(tc.scope.GetUID()) || f.Reference.SHA256 == "" {
					t.Fatalf("lost provenance: %+v", f)
				}
			}
			if tc.kind == "task" && (out.ScopeState != "Accepted" || out.Files[0].Content != "fixture result" || out.Files[0].Evidence != "Accepted artifact" || out.Files[0].SizeBytes != 14) {
				t.Fatalf("lost exact accepted bytes: %+v", out)
			}
		})
	}
}

// The files of a supplied plan belong to the Project. They are the Stage's evidence
// only while the reviewed proposal names them.
func TestStageArtifactsShowASuppliedPlan(t *testing.T) {
	h, project, stage, _ := stageArtifactFixture(t)
	supplyReplacement(t, &PlanHandler{StageWorkspaceRoot: h.StageWorkspaceRoot, Client: h.Client}, project, stage, nil)
	read := func() nodeArtifacts {
		t.Helper()
		w := stageArtifactRequest(h, project, "stage", stage, nil)
		var out nodeArtifacts
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%d %v %s", w.Code, err, w.Body.String())
		}
		return out
	}
	out := read()
	owners := map[string]string{}
	for _, file := range out.Files {
		owners[file.Evidence] = file.Reference.SourceUID
	}
	want := map[string]string{"Plan proposal": string(project.UID), "Children manifest": string(project.UID), "Planner output": string(stage.UID)}
	if out.State != "available" || !maps.Equal(owners, want) {
		t.Fatalf("%s %s: %v, want %v", out.State, out.Error, owners, want)
	}
	reviewed := stage.Spec.Plan.DeepCopy()
	for name, change := range map[string]func(*tidev1.StagePlanBinding){
		"file of another Project":   func(p *tidev1.StagePlanBinding) { p.Artifact.SourceUID = "another-project" },
		"plan that nobody reviewed": func(p *tidev1.StagePlanBinding) { p.Acceptance[0].Description = "Anything goes" },
	} {
		stage.Spec.Plan = reviewed.DeepCopy()
		change(stage.Spec.Plan)
		if err := h.Client.Update(t.Context(), stage); err != nil {
			t.Fatal(err)
		}
		if out := read(); out.State != "error" || len(out.Files) != 0 {
			t.Errorf("%s was shown: %s %+v", name, out.State, out.Files)
		}
	}
}

func TestStageArtifactsRefuseIncompleteOrReplacedSelections(t *testing.T) {
	h, p, _, task := stageArtifactFixture(t)
	for _, field := range []string{"namespace", "projectUid", "scopeUid"} {
		t.Run("missing/"+field, func(t *testing.T) {
			w := stageArtifactRequest(h, p, "task", task, func(q url.Values) { q.Del(field) })
			if w.Code != 400 {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	for _, field := range []string{"projectUid", "scopeUid"} {
		t.Run("changed/"+field, func(t *testing.T) {
			w := stageArtifactRequest(h, p, "task", task, func(q url.Values) { q.Set(field, "replaced") })
			if w.Code != 409 {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

// A failed final authoritative read cannot establish a version change. Both
// failures and genuine changes still withhold the entire artifact batch.
func TestStageArtifactsDistinguishFailedFinalReadsFromChangedSnapshots(t *testing.T) {
	for _, scenario := range []string{"Project deadline", "Project unavailable", "membership deadline", "membership unavailable", "Project changed", "membership changed"} {
		t.Run(scenario, func(t *testing.T) {
			h, p, _, _ := stageArtifactFixture(t)
			h.JobsReader = &stageArtifactFinalReadClient{Reader: h.Client, scenario: scenario}
			w := stageArtifactRequest(h, p, "project", p, nil)
			want := http.StatusServiceUnavailable
			if strings.HasSuffix(scenario, "changed") {
				want = http.StatusConflict
			}
			if w.Code != want || strings.Contains(w.Body.String(), "\"files\"") {
				t.Fatal("final read failure misclassified or released bytes", w.Code, w.Body.String())
			}
		})
	}
}

func TestStageArtifactsRebuildAfterConfirmedVersionChange(t *testing.T) {
	for _, scenario := range []string{"Project advanced", "membership advanced"} {
		t.Run(scenario, func(t *testing.T) {
			h, p, _, task := stageArtifactFixture(t)
			c := &stageArtifactFinalReadClient{Reader: h.Client, scenario: scenario}
			h.JobsReader = c
			w := stageArtifactRequest(h, p, "task", task, nil)
			if w.Code != 200 || c.stageLists < 3 || !strings.Contains(w.Body.String(), `"files"`) {
				t.Fatalf("did not rebuild artifact snapshot: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

type stageArtifactFinalReadClient struct {
	client.Reader
	scenario     string
	projectReads int
	stageLists   int
}

func (c *stageArtifactFinalReadClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, ok := obj.(*tidev1.Project); ok {
		c.projectReads++
		if c.projectReads == 2 {
			switch c.scenario {
			case "Project deadline":
				return context.DeadlineExceeded
			case "Project unavailable":
				return errors.New("authoritative reader unavailable")
			case "Project changed":
				if err := c.Reader.Get(ctx, key, obj, opts...); err != nil {
					return err
				}
				obj.SetResourceVersion("changed")
				return nil
			}
		}
	}
	err := c.Reader.Get(ctx, key, obj, opts...)
	switch obj.(type) {
	case *tidev1.Project:
		if c.scenario == "Project advanced" && c.projectReads >= 2 {
			obj.SetResourceVersion("advanced")
		}
	case *tidev1.Stage:
		if c.scenario == "membership advanced" && c.stageLists >= 2 {
			obj.SetResourceVersion("advanced")
		}
	}
	return err
}

func (c *stageArtifactFinalReadClient) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if stages, ok := list.(*tidev1.StageList); ok {
		c.stageLists++
		if c.stageLists == 2 {
			switch c.scenario {
			case "membership deadline":
				return context.DeadlineExceeded
			case "membership unavailable":
				return errors.New("authoritative inventory unavailable")
			case "membership changed":
				if err := c.Reader.List(ctx, list, opts...); err != nil {
					return err
				}
				stages.Items[0].ResourceVersion = "changed"
				return nil
			}
		}
	}
	err := c.Reader.List(ctx, list, opts...)
	if stages, ok := list.(*tidev1.StageList); ok && c.scenario == "membership advanced" && c.stageLists >= 2 {
		stages.Items[0].ResourceVersion = "advanced"
	}
	return err
}

func TestStageArtifactAvailabilityDoesNotEstablishTaskAcceptance(t *testing.T) {
	h, p, _, task := stageArtifactFixture(t)
	if err := h.Client.Get(context.Background(), client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	for n := range task.Status.Conditions {
		if task.Status.Conditions[n].Type == "StageReady" {
			task.Status.Conditions[n].Status = "False"
			task.Status.Conditions[n].Reason = "TaskAcceptancePending"
		}
	}
	if err := h.Client.Status().Update(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	w := stageArtifactRequest(h, p, "task", task, nil)
	var out nodeArtifacts
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || out.State != "available" || out.ScopeState != "TaskAcceptancePending" || len(out.Files) != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, file := range out.Files {
		if file.Evidence == "Accepted artifact" || file.Evidence == "Task acceptance record" {
			t.Fatal("unaccepted output promoted")
		}
	}
}

func TestStageArtifactsRejectChangedAcceptanceWithoutPartialBytes(t *testing.T) {
	for _, scenario := range []string{"policy", "plan", "branch", "output", "missing acceptance", "workspace symlink"} {
		t.Run(scenario, func(t *testing.T) {
			h, p, stage, task := stageArtifactFixture(t)
			ctx := context.Background()
			switch scenario {
			case "policy":
				if err := h.Client.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				p.Spec.StageDefaults.Integration.GateCommand = new("false")
				if err := h.Client.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "plan":
				if err := h.Client.Get(ctx, client.ObjectKeyFromObject(stage), stage); err != nil {
					t.Fatal(err)
				}
				stage.Spec.Plan.Digest = strings.Repeat("0", 64)
				if err := h.Client.Update(ctx, stage); err != nil {
					t.Fatal(err)
				}
			case "output":
				if err := h.Client.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
					t.Fatal(err)
				}
				task.Status.StageExecution.Output.SHA256 = strings.Repeat("0", 64)
				if err := h.Client.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "branch":
				path := filepath.Join(h.StageWorkspaceRoot, string(p.UID), "workspace", "repo.git", "refs", "heads", p.Status.Git.BranchName)
				if err := os.WriteFile(path, []byte(p.Status.Git.BaseSHA+"\n"), 0644); err != nil {
					t.Fatal(err)
				}
			case "missing acceptance":
				path := filepath.Join(h.StageWorkspaceRoot, string(p.UID), "workspace", "repo.git", "refs", "tide", "task-acceptances")
				if err := os.Rename(path, path+"-hidden"); err != nil {
					t.Fatal(err)
				}
			case "workspace symlink":
				path := filepath.Join(h.StageWorkspaceRoot, string(p.UID))
				if err := os.Rename(path, path+"-other"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path+"-other", path); err != nil {
					t.Fatal(err)
				}
			}
			w := stageArtifactRequest(h, p, "task", task, nil)
			var out nodeArtifacts
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || out.State != "error" || len(out.Files) != 0 || strings.Contains(w.Body.String(), "fixture result") {
				t.Fatal("conflicting evidence exposed:", w.Code, w.Body.String())
			}
		})
	}
}

func TestStageArtifactRepositoryDeniesWritesAndOutsideFiles(t *testing.T) {
	h, p, _, _ := stageArtifactFixture(t)
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(p.UID))
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo()
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/forbidden", plumbing.NewHash(p.Status.Git.BaseSHA))); !errors.Is(err, billy.ErrReadOnly) {
		t.Fatal("repository permitted write:", err)
	}
	fs := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(h.StageWorkspaceRoot, string(p.UID), "workspace", "repo.git", "outside-link")
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"outside-link", "../../../../outside"} {
		if file, err := fs.Open(name); err == nil {
			_ = file.Close()
			t.Fatalf("filesystem escaped: %s", name)
		}
	}
}

// sizedText is readable text of exactly size bytes, different for every name.
func sizedText(name string, size int) []byte {
	var b strings.Builder
	for n := 0; b.Len() < size; n++ {
		fmt.Fprintf(&b, "%s line %06d: if a < b && c > d { keep(\"%d\") }\n", name, n, n*7919)
	}
	return []byte(b.String()[:size])
}

// packRepository moves every reachable object of the bare repository into one
// pack, as Git does after a fetch or its own maintenance, and proves that it did.
func packRepository(t *testing.T, dir string, reachable ...plumbing.Hash) {
	t.Helper()
	for _, args := range [][]string{{"repack", "-a", "-d", "-q"}, {"prune-packed", "-q"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // fixed arguments and a test directory
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	packs, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "*.pack"))
	if err != nil || len(packs) != 1 {
		t.Fatal("repository is not packed", packs, err)
	}
	for _, hash := range reachable {
		if _, err := os.Lstat(filepath.Join(dir, "objects", hash.String()[:2], hash.String()[2:])); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("object is still loose", hash, err)
		}
	}
}

// Incident: the review of a plan failed because one of its prompts had 43 KB and
// was packed. go-git opens the pack of an object above 16384 bytes again, by the
// name of the open file.
func TestStageArtifactRepositoryReadsPackedFilesOfEverySize(t *testing.T) {
	workspace := t.TempDir()
	dir := filepath.Join(workspace, "project-uid", "workspace", "repo.git")
	origin, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, size := range []int{1, 16383, 16384, 16385, 43314, 65536, 300000} {
		files[fmt.Sprintf("%d.md", size)] = sizedText("alone", size)
		// Git stores the second of two similar files as a delta of the first.
		files[fmt.Sprintf("%d-revised.md", size)] = append(sizedText("alone", size), "one more line\n"...)
	}
	commit := commitFiles(t, origin, "", files)
	if err := origin.Storer.SetReference(plumbing.NewHashReference("refs/heads/main", plumbing.NewHash(commit))); err != nil {
		t.Fatal(err)
	}
	read := func(state string) {
		t.Helper()
		repo, closeRepo, err := openStageArtifactRepository(workspace, "project-uid")
		if err != nil {
			t.Fatal(state, err)
		}
		defer closeRepo()
		object, err := repo.CommitObject(plumbing.NewHash(commit))
		if err != nil {
			t.Fatal(state, err)
		}
		for name, want := range files {
			file, err := object.File(name)
			if err != nil {
				t.Errorf("%s %s: %v", state, name, err)
				continue
			}
			if got, err := file.Contents(); err != nil || got != string(want) {
				t.Errorf("%s %s: %d of %d bytes, %v", state, name, len(got), len(want), err)
			}
		}
	}
	read("loose")
	hashes := make([]plumbing.Hash, 0, len(files))
	for _, content := range files {
		hashes = append(hashes, plumbing.ComputeHash(plumbing.BlobObject, content))
	}
	packRepository(t, dir, hashes...)
	read("packed")
}

// An open file is named as it was opened, so that the name opens it again. A
// host path never does, whether or not it lies inside the repository.
func TestStageArtifactFilesKeepTheNameTheyWereOpenedWith(t *testing.T) {
	h, p, _, _ := stageArtifactFixture(t)
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(p.UID))
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo()
	root := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
	refs, err := root.Chroot("refs")
	if err != nil {
		t.Fatal(err)
	}
	for name, fs := range map[string]billy.Filesystem{"HEAD": root, "refs/heads/main": root, "heads/main": refs} {
		first, err := fs.Open(name)
		if err != nil {
			t.Fatal(name, err)
		}
		again, err := fs.Open(first.Name())
		if err != nil || first.Name() != name || again.Name() != name {
			t.Fatalf("%s is named %q and does not open again: %v", name, first.Name(), err)
		}
		if _, err := first.Write([]byte("x")); !errors.Is(err, billy.ErrReadOnly) {
			t.Error("an artifact file accepted a write:", err)
		}
		_, _ = first.Close(), again.Close()
	}
	host := filepath.Join(h.StageWorkspaceRoot, string(p.UID), "workspace", "repo.git", "HEAD")
	if _, err := os.Stat(host); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{host, "/etc/hosts", "refs/../../../HEAD"} {
		if file, err := root.Open(name); err == nil {
			_ = file.Close()
			t.Errorf("filesystem opened %s", name)
		}
	}
}
