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

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	"github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestRetainStageProposalWaitsForTheConditionNamingTheCommit(t *testing.T) {
	stageProposalPollInterval = time.Millisecond
	t.Cleanup(func() { stageProposalPollInterval = time.Second })
	commit := strings.Repeat("a", 40)
	req := stage.RescopeProposalRequest{RemoteRef: "refs/heads/operator/replacement", Commit: commit}
	condition := func(status metav1.ConditionStatus, reason, named string) []metav1.Condition {
		return []metav1.Condition{{Type: tidev1.ConditionStageProposalRetained, Status: status, Reason: reason, Message: "Rescope proposal " + named + ": detail"}}
	}
	for _, c := range []struct {
		name       string
		conditions []metav1.Condition
		want       string
	}{
		{name: "retained", conditions: condition(metav1.ConditionTrue, "ProposalRetained", commit)},
		{name: "failed", conditions: condition(metav1.ConditionFalse, "HistoryTooWide", commit), want: "HistoryTooWide"},
		{name: "still fetching", conditions: condition(metav1.ConditionFalse, "Fetching", commit), want: "deadline"},
		{name: "earlier commit", conditions: condition(metav1.ConditionTrue, "ProposalRetained", strings.Repeat("b", 40)), want: "deadline"},
	} {
		t.Run(c.name, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", Namespace: "fixture", UID: "project-uid"}}
			project.Status.Conditions = c.conditions
			api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).WithStatusSubresource(project).Build()
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			err := retainStageProposal(ctx, api, client.ObjectKeyFromObject(project), "project-uid", req)
			timedOut := errors.Is(err, context.DeadlineExceeded)
			switch {
			case c.want == "" && err != nil,
				c.want == "deadline" && !timedOut,
				c.want != "" && c.want != "deadline" && (err == nil || timedOut || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("retainStageProposal = %v; want %q", err, c.want)
			}
			if err := api.Get(t.Context(), client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			var got stage.RescopeProposalRequest
			if err := json.Unmarshal([]byte(project.Annotations[tidev1.AnnotationStageRescopeProposal]), &got); err != nil || got != req {
				t.Fatalf("annotation = %q: %v", project.Annotations[tidev1.AnnotationStageRescopeProposal], err)
			}
		})
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", Namespace: "fixture", UID: "replacement-uid"}}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
	if err := retainStageProposal(t.Context(), api, client.ObjectKeyFromObject(project), "project-uid", req); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatalf("recreated Project accepted: %v", err)
	}
}

// admittedStageAPI serves one admitted root Stage whose status a running
// controller keeps rewriting. churn performs one such status-only write.
type admittedStageAPI struct {
	client.Client
	project *tidev1.Project
	scope   *tidev1.Stage
	churns  int
	// armed starts interception after the operator's inspection.
	armed bool
	// afterList runs after each list the fixture serves.
	afterList func(context.Context, client.Client, client.ObjectList) error
}

func fenceDigest(c byte) string { return strings.Repeat(string(c), 64) }

func newAdmittedStageAPI(t *testing.T, funcs func(api *admittedStageAPI) interceptor.Funcs) *admittedStageAPI {
	t.Helper()
	now := metav1.Now()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", Namespace: "fixture", UID: "project-uid"}}
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	project.Status.StageRootAdmission = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: fenceDigest('1')},
		ChildMode: "stages", Seal: fenceDigest('2'), AdmittedAt: &now}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	controller := true
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "left", Namespace: "fixture", UID: "stage-uid", Generation: 2,
		OwnerReferences: []metav1.OwnerReference{{APIVersion: tidev1.GroupVersion.String(), Kind: "Project", Name: project.Name, UID: project.UID, Controller: &controller}}}}
	scope.Spec.ProjectRef, scope.Spec.ParentRef = projectRef, projectRef
	scope.Spec.ParentAdmission = tidev1.StageParentAdmission{Revision: 1, PlanDigest: fenceDigest('1'), ChildKey: "left"}
	scope.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, Digest: fenceDigest('3'), ChildMode: "tasks",
		Artifact:         tidev1.StageArtifactRef{Path: "plan.json", Commit: strings.Repeat("c", 40), SHA256: fenceDigest('4'), SourceUID: string(project.UID)},
		ChildrenManifest: tidev1.StageArtifactRef{Path: "children.json", Commit: strings.Repeat("c", 40), SHA256: fenceDigest('5'), SourceUID: string(project.UID)}}
	chain := stage.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
	policy, err := stage.PolicyDigest(stage.ResolvePolicy(chain.PolicyLayers()...))
	if err != nil {
		t.Fatal(err)
	}
	pending := tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: fenceDigest('3')}, Artifact: scope.Spec.Plan.Artifact,
		Manifest: scope.Spec.Plan.ChildrenManifest, ManifestDigest: fenceDigest('5'), EffectivePolicyDigest: policy, ChildMode: "tasks"}
	admitted := pending
	admitted.Seal, admitted.AdmittedAt = fenceDigest('6'), &now
	scope.Status.PendingRevision, scope.Status.AdmittedRevision = &pending, &admitted
	api := &admittedStageAPI{project: project, scope: scope}
	builder := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, scope).WithStatusSubresource(project, scope)
	if funcs == nil {
		funcs = func(*admittedStageAPI) interceptor.Funcs { return interceptor.Funcs{} }
	}
	intercept := funcs(api)
	// The fake leaves created UIDs and list resourceVersions empty; the API server never does.
	intercept.Create = func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
		if obj.GetUID() == "" {
			obj.SetUID(types.UID("created-" + obj.GetName()))
		}
		return c.Create(ctx, obj, opts...)
	}
	intercept.List = func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if err := c.List(ctx, list, opts...); err != nil {
			return err
		}
		if list.GetResourceVersion() == "" {
			list.SetResourceVersion("1")
		}
		if api.afterList != nil {
			return api.afterList(ctx, c, list)
		}
		return nil
	}
	builder = builder.WithInterceptorFuncs(intercept)
	api.Client = builder.Build()
	if err := api.Get(t.Context(), client.ObjectKeyFromObject(scope), scope); err != nil || scope.Generation != 2 {
		t.Fatalf("fixture Stage generation %d: %v", scope.Generation, err)
	}
	return api
}

// respec is another writer's spec change; the API server moves the generation.
func (a *admittedStageAPI) respec(ctx context.Context, c client.Client) error {
	var current tidev1.Stage
	if err := c.Get(ctx, client.ObjectKeyFromObject(a.scope), &current); err != nil {
		return err
	}
	a.churns++
	current.Spec.Title = fmt.Sprintf("edit %d", a.churns)
	current.Generation++
	return c.Update(ctx, &current)
}

// churn is the controller's status-only write: it moves the resourceVersion
// and nothing an operator approved.
func (a *admittedStageAPI) churn(ctx context.Context, c client.Client) error {
	var current tidev1.Stage
	if err := c.Get(ctx, client.ObjectKeyFromObject(a.scope), &current); err != nil {
		return err
	}
	a.churns++
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Progress", Status: metav1.ConditionTrue,
		Reason: "Running", Message: fmt.Sprintf("observation %d", a.churns)})
	return c.Status().Update(ctx, &current)
}

// projectChurn is the Project controller's status-only write. It moves the
// Project's resourceVersion and nothing an operator approved.
func (a *admittedStageAPI) projectChurn(ctx context.Context, c client.Client) error {
	var current tidev1.Project
	if err := c.Get(ctx, client.ObjectKeyFromObject(a.project), &current); err != nil {
		return err
	}
	a.churns++
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Progress", Status: metav1.ConditionTrue,
		Reason: "Running", Message: fmt.Sprintf("observation %d", a.churns)})
	return c.Status().Update(ctx, &current)
}

// replaceProject deletes the Project and creates a new incarnation under its name.
func (a *admittedStageAPI) replaceProject(ctx context.Context, c client.Client) error {
	var current tidev1.Project
	if err := c.Get(ctx, client.ObjectKeyFromObject(a.project), &current); err != nil {
		return err
	}
	a.churns++
	if err := c.Delete(ctx, &current); err != nil {
		return err
	}
	replacement := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: current.Name, Namespace: current.Namespace,
		UID: "replacement-project-uid"}, Spec: current.Spec, Status: current.Status}
	return c.Create(ctx, replacement)
}

// inspection is what an operator copies from the Stage before writing.
func (a *admittedStageAPI) inspection() stageRevisionOptions {
	return stageRevisionOptions{UID: string(a.scope.UID), ProjectUID: string(a.project.UID),
		Generation: a.scope.Generation, Revision: 1, Digest: fenceDigest('3')}
}

func (a *admittedStageAPI) replacement() *tidev1.StageRescope {
	return &tidev1.StageRescope{RequestID: "replace-left", From: tidev1.StageRevisionKey{Revision: 1, PlanDigest: fenceDigest('3')},
		ToRevision: 2, Mode: "cull", Reason: "replace left", RequestedAt: metav1.Now(),
		Replacement: tidev1.StageArtifactRef{Path: "replacement.json", Commit: strings.Repeat("d", 40), SHA256: fenceDigest('7'), SourceUID: string(a.project.UID)}}
}

func (a *admittedStageAPI) rescope(t *testing.T, o stageRescopeOptions) error {
	t.Helper()
	req := a.replacement()
	req.From = tidev1.StageRevisionKey{Revision: o.Revision, PlanDigest: o.Digest}
	return o.rescopeStage(t.Context(), a, "fixture", "stage/left", req, nil, io.Discard)
}

func (a *admittedStageAPI) current(t *testing.T) *tidev1.Stage {
	t.Helper()
	var current tidev1.Stage
	if err := a.Get(t.Context(), client.ObjectKeyFromObject(a.scope), &current); err != nil {
		t.Fatal(err)
	}
	return &current
}

// stageChurnFuncs rewrites the Stage's status during the named call, the way a
// running controller does between an operator's reads and its spec patch.
// "project" rewrites the Project's status, and "project-replaced" replaces the
// Project, after each Stage list, inside the Project inventory read.
func stageChurnFuncs(during string, times int) func(api *admittedStageAPI) interceptor.Funcs {
	return func(api *admittedStageAPI) interceptor.Funcs {
		if write := map[string]func(context.Context, client.Client) error{"project": api.projectChurn,
			"project-replaced": api.replaceProject}[during]; write != nil {
			api.afterList = func(ctx context.Context, c client.Client, list client.ObjectList) error {
				if _, ok := list.(*tidev1.StageList); ok && api.armed && api.churns < times {
					return write(ctx, c)
				}
				return nil
			}
		}
		gets := 0
		return interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				err := c.Get(ctx, key, obj, opts...)
				if _, ok := obj.(*tidev1.Stage); ok && err == nil && api.armed && during == "get" && api.churns < times {
					// Every other Stage read lands after a status write.
					if gets++; gets%2 == 0 {
						return api.churn(ctx, c)
					}
				}
				return err
			},
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*tidev1.Stage); ok && api.armed && api.churns < times {
					write := map[string]func(context.Context, client.Client) error{"patch": api.churn, "spec": api.respec}[during]
					if write != nil {
						if err := write(ctx, c); err != nil {
							return err
						}
					}
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		}
	}
}

func TestStageOperatorWritesSurviveStatusOnlyChurn(t *testing.T) {
	for _, c := range []struct {
		name   string
		during string
		times  int
		dryRun bool
	}{
		{name: "status moved after inspection"},
		{name: "status moved after inspection, preview", dryRun: true},
		{name: "status write races the spec patch", during: "patch", times: 2},
		{name: "status write races the target reads", during: "get", times: 2},
		{name: "Project status write races the inventory read", during: "project", times: 3},
		{name: "Project status write races the inventory read, preview", during: "project", times: 3, dryRun: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := newAdmittedStageAPI(t, stageChurnFuncs(c.during, c.times))
			inspected := api.inspection()
			if err := api.churn(t.Context(), api.Client); err != nil {
				t.Fatal(err)
			}
			api.armed = true
			if err := api.rescope(t, stageRescopeOptions{stageRevisionOptions: inspected, Force: !c.dryRun, DryRun: c.dryRun}); err != nil {
				t.Fatalf("rescope after status-only churn = %v", err)
			}
			if got := api.current(t).Spec.Rescope; (got != nil) == c.dryRun || got != nil && got.RequestID != "replace-left" {
				t.Fatalf("spec.rescope = %+v (dry run %v)", got, c.dryRun)
			}
		})
	}
}

// What a rescope means for a dependent Stage depends on how far that Stage is.
// The operator has to hear it before a plan is lost, and the two cases that
// nothing can repair afterwards are refused.
func TestRescopeSaysWhatItMeansForEachConsumer(t *testing.T) {
	planner := func(state string, settled bool, target int64) *tidev1.StagePlannerExecution {
		return &tidev1.StagePlannerExecution{ID: "planner", State: state, Settled: settled, TargetRevision: target}
	}
	unplanned := func(s *tidev1.Stage) { s.Spec.Plan, s.Status = nil, tidev1.StageStatus{} }
	waiting := func(s *tidev1.Stage) {
		s.Spec.Plan.Artifact.ExecutionID, s.Status.AdmittedRevision = "planner", nil
		s.Status.PlannerExecution = planner("Completed", true, 1)
	}
	for _, c := range []struct {
		name         string
		change       func(*tidev1.Stage)
		executesOnly bool
		says         string
		refuses      string
	}{
		{name: "approved", change: func(*tidev1.Stage) {}, says: "requires prerequisite revalidation"},
		{name: "waits with a planner's plan", change: waiting, says: "tide request-changes"},
		{name: "waits, and only runs after it", change: waiting, executesOnly: true, says: "tide request-changes"},
		{name: "has no plan yet", change: unplanned, says: "plans from the new revision"},
		{name: "its planner failed", change: func(s *tidev1.Stage) {
			unplanned(s)
			s.Status.PlannerExecution = planner("Failed", true, 1)
		}, says: "stopped earlier"},
		{name: "is planning", change: func(s *tidev1.Stage) {
			unplanned(s)
			s.Status.PlannerExecution = planner("Running", false, 1)
		}, refuses: "Stage/right"},
		{name: "publishes its plan", change: func(s *tidev1.Stage) {
			unplanned(s)
			s.Status.PlannerExecution = planner("Completed", true, 1)
		}, refuses: "Stage/right"},
		{name: "is planning, and only runs after it", change: func(s *tidev1.Stage) {
			unplanned(s)
			s.Status.PlannerExecution = planner("Running", false, 1)
		}, executesOnly: true, refuses: "Stage/right"},
		{name: "waits with a supplied plan", change: func(s *tidev1.Stage) { s.Status.AdmittedRevision = nil }, says: "stops for good", refuses: "--allow-stranded"},
		{name: "supplied plan that only runs after it", change: func(s *tidev1.Stage) { s.Status.AdmittedRevision = nil }, executesOnly: true, says: "stops for good", refuses: "--allow-stranded"},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := newAdmittedStageAPI(t, nil)
			consumer := api.scope.DeepCopy()
			consumer.ObjectMeta = metav1.ObjectMeta{Name: "right", Namespace: "fixture", UID: "consumer-uid", OwnerReferences: api.scope.OwnerReferences}
			consumer.Spec.ParentAdmission.ChildKey = "right"
			pins := []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: "left", UID: string(api.scope.UID)}, Revision: 1, Evidence: "accepted"}}
			consumer.Spec.ExecutionDependencies = pins
			if !c.executesOnly {
				consumer.Spec.PlanningPrerequisites = pins
			}
			c.change(consumer)
			status := consumer.Status.DeepCopy()
			if err := api.Create(t.Context(), consumer); err != nil {
				t.Fatal(err)
			}
			consumer.Status = *status
			if err := api.Status().Update(t.Context(), consumer); err != nil {
				t.Fatal(err)
			}
			run := func(o stageRescopeOptions) (string, error) {
				var out strings.Builder
				o.stageRevisionOptions = api.inspection()
				err := o.rescopeStage(t.Context(), api, "fixture", "stage/left", api.replacement(), nil, &out)
				return out.String(), err
			}
			preview, err := run(stageRescopeOptions{DryRun: true})
			if c.says == "" != (err != nil) || !strings.Contains(preview, c.says) {
				t.Fatalf("preview %q: %v", preview, err)
			}
			_, err = run(stageRescopeOptions{Force: true})
			if c.refuses == "" != (err == nil) || err != nil && !strings.Contains(err.Error(), c.refuses) {
				t.Fatalf("rescope: %v, want a refusal naming %q", err, c.refuses)
			}
			if got := api.current(t).Spec.Rescope; (got == nil) != (c.refuses != "") {
				t.Fatalf("spec.rescope = %+v", got)
			}
			if c.refuses == "--allow-stranded" {
				if _, err := run(stageRescopeOptions{Force: true, AllowStranded: true}); err != nil || api.current(t).Spec.Rescope == nil {
					t.Fatalf("a confirmed rescope was refused: %v", err)
				}
			}
		})
	}
}

func TestStageOperatorWritesRefuseApprovedFactChanges(t *testing.T) {
	keep := func(*admittedStageAPI, *stageRevisionOptions) error { return nil }
	for _, c := range []struct {
		name, want, during string
		times              int
		change             func(*admittedStageAPI, *stageRevisionOptions) error
	}{
		{name: "spec generation moved", want: "spec changed since inspection", change: func(a *admittedStageAPI, o *stageRevisionOptions) error {
			o.Generation--
			return nil
		}},
		{name: "admitted revision moved", want: "admitted revision", change: func(a *admittedStageAPI, o *stageRevisionOptions) error {
			o.Digest = fenceDigest('8')
			return nil
		}},
		{name: "Stage replaced", want: "identity", change: func(a *admittedStageAPI, o *stageRevisionOptions) error {
			o.UID = "earlier-stage-uid"
			return nil
		}},
		{name: "spec write races the spec patch", want: "spec changed since inspection", during: "spec", times: 1, change: keep},
		{name: "status never settles", want: "modified", during: "patch", times: 2 * operator.StageWriteAttempts, change: keep},
		{name: "spec generation moved while Project status churns", want: "spec changed since inspection", during: "project", times: 3,
			change: func(a *admittedStageAPI, o *stageRevisionOptions) error {
				o.Generation--
				return nil
			}},
		{name: "Project replaced during the inventory read", want: "project changed during inventory read", during: "project-replaced", times: 1, change: keep},
		{name: "Project status never settles", want: stage.ErrInventoryVersionChanged.Error(), during: "project", times: 100, change: keep},
	} {
		t.Run(c.name, func(t *testing.T) {
			during, times := c.during, c.times
			if during == "" {
				during, times = "patch", 1
			}
			api := newAdmittedStageAPI(t, stageChurnFuncs(during, times))
			inspected := api.inspection()
			if err := c.change(api, &inspected); err != nil {
				t.Fatal(err)
			}
			api.armed = true
			err := api.rescope(t, stageRescopeOptions{stageRevisionOptions: inspected, Force: true})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("rescope = %v; want refusal naming %q", err, c.want)
			}
			if got := api.current(t).Spec.Rescope; got != nil {
				t.Fatalf("refused rescope was written: %+v", got)
			}
		})
	}
}

func TestStageRescopeFlagsFenceGeneration(t *testing.T) {
	identity := []string{"--expected-uid", "stage-uid", "--project-uid", "project-uid", "--revision", "1",
		"--digest", fenceDigest('3'), "--dry-run", "--replacement", "{}"}
	for _, c := range []struct {
		name, want string
		args       []string
	}{
		{name: "resource version alone no longer fences", want: "--generation",
			args: append([]string{"stage/left", "--resource-version", "42"}, identity...)},
		{name: "deprecated resource version needs a Stage", want: "stage/<name>",
			args: []string{"plan/p", "--resource-version", "42"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := newRescopeCmd()
			cmd.SetArgs(c.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("rescope %v = %v; want %q", c.args, err, c.want)
			}
		})
	}
}

func TestRescopeRefusesNonStageTargetsBeforeClient(t *testing.T) {
	for _, target := range []string{"phase/ph-a", "plan/pl-a", "project/p", "task/t"} {
		cmd := newRescopeCmd()
		cmd.SetArgs([]string{target, "--dry-run"})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "stage/<name>") {
			t.Errorf("rescope %s: expected the stage-only refusal; got %v", target, err)
		}
	}
}

func TestRescopeDryRunNeverRetainsProposal(t *testing.T) {
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns", UID: "u"}}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p).WithInterceptorFuncs(interceptor.Funcs{
		Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
			t.Fatal("preview tried to persist a proposal")
			return nil
		},
	}).Build()
	opts := stageRescopeOptions{DryRun: true, stageRevisionOptions: stageRevisionOptions{ProjectUID: "u"}}
	req := &stage.RescopeProposalRequest{RemoteRef: "refs/heads/replace", Commit: strings.Repeat("a", 40)}
	if err := opts.retainReplacement(t.Context(), api, client.ObjectKeyFromObject(p), req, io.Discard); err != nil {
		t.Fatal(err)
	}
}
