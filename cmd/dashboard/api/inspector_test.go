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
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestInspectorApprovalHandoffEligibility(t *testing.T) {
	for _, scenario := range []string{"ready", "already requested", "failed", "missing anchor", "foreign", "missing version"} {
		t.Run(scenario, func(t *testing.T) {
			project := newProject("root", "ns", "Running")
			project.UID = "project-uid"
			scope := newMilestone("m", "ns", "root", "AwaitingApproval")
			scope.UID, scope.ResourceVersion = "scope-uid", "42"
			scope.Labels = map[string]string{owner.LabelProject: "root", owner.LabelProjectUID: "project-uid"}
			switch scenario {
			case "already requested":
				scope.Annotations = map[string]string{gates.AnnotationApprovePrefix + "milestone": "true"}
			case "failed":
				scope.Status.Phase = "Failed"
			case "missing anchor":
				delete(scope.Labels, owner.LabelProjectUID)
			case "foreign":
				scope.Labels[owner.LabelProjectUID] = "other"
			case "missing version":
				scope.ResourceVersion = ""
			}
			result := inspectNativeScope(project, scope, dispatchOwner{Kind: "Milestone", Name: "m", UID: "scope-uid"})
			if scenario != "ready" {
				if result.ApprovalHandoff.Command != "" || result.ApprovalHandoff.UnavailableReason == "" {
					t.Fatalf("offered invalid approval: %+v", result.ApprovalHandoff)
				}
				return
			}
			want := "'tide' 'approve' 'root' '--namespace' 'ns' '--target' 'milestone/m' '--expected-uid' 'scope-uid' '--project-uid' 'project-uid' '--resource-version' '42'"
			if result.ApprovalHandoff.Command != want || result.ApprovalHandoff.UnavailableReason != "" {
				t.Fatalf("incorrect target command: %+v", result.ApprovalHandoff)
			}
		})
	}
	if got := shellQuote("a'$(not-a-command)`data`"); got != "'a'\"'\"'$(not-a-command)`data`'" {
		t.Fatalf("unsafe shell quoting: %s", got)
	}
}

func TestInspectorRejectsReplacedAndForeignScopes(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	project := newProject("root", "ns", "Running")
	project.UID = "root-uid"
	member := newMilestone("member", "ns", "root", "AwaitingApproval")
	member.UID = "current-member"
	foreign := newMilestone("foreign", "ns", "other", "Running")
	foreign.UID = "foreign-uid"
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, member, foreign).Build()
	h := DispatchesHandler{Client: c, JobsReader: c}
	router := chi.NewRouter()
	router.Get("/projects/{name}/inspector", h.GetInspector)
	for _, tc := range []struct {
		name, query string
		status      int
	}{
		{"current", "namespace=ns&projectUid=root-uid&scopeUid=current-member", 200},
		{"replaced scope", "namespace=ns&projectUid=root-uid&scopeUid=old-member", 409},
		{"foreign scope", "namespace=ns&projectUid=root-uid&scopeUid=foreign-uid", 409},
		{"replaced project", "namespace=ns&projectUid=old-root&scopeUid=current-member", 409},
		{"missing identity", "namespace=ns&projectUid=root-uid", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/inspector?"+tc.query, nil))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if tc.status != 200 {
				return
			}
			var result scopeInspection
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Scope.UID != "current-member" || result.ProjectUID != "root-uid" || result.State != "AwaitingApproval" {
				t.Fatalf("wrong inspection identity: %+v", result)
			}
		})
	}
}

func TestInspectorContractAndGateSources(t *testing.T) {
	project := newProject("root", "ns", "Running")
	project.UID = "root-uid"
	project.Spec.Gates.Task = gates.PolicyApprove
	project.Spec.Verification.Task = &tidev1.VerificationSpec{GateCommand: "project-task-check", Phase: "Locked", Version: 2}
	plan := newPlan("plan", "ns", "ph", "AwaitingApproval")
	plan.UID = "plan-uid"
	plan.Spec.Verification = tidev1.VerificationSpec{GateCommand: "plan-check", Version: 3}
	task := newTaskCRD("task", "ns", "plan", "AwaitingApproval", nil, 1)
	task.UID = "task-uid"
	task.Generation = 4
	task.ResourceVersion = "8"
	task.Spec.Gates.Task = gates.PolicyPause
	task.Annotations = map[string]string{gates.AnnotationApprovePrefix + "task": "true", "private": "never-expose-this"}
	result := inspectNativeScope(project, task, dispatchOwner{Kind: "Task", Name: task.Name, UID: string(task.UID)})
	if result.Verification.GateCommand != "project-task-check" || result.VerificationSource != "Project.spec.verification.task" || result.BoundaryPolicy != "pause" || result.BoundaryPolicySource != "Task.spec.gates.task" || !result.ApprovalRequested || result.Generation != 4 {
		t.Fatalf("incorrect inspector: %+v", result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "never-expose-this") {
		t.Fatal("arbitrary annotation leaked")
	}
	result = inspectNativeScope(project, plan, dispatchOwner{Kind: "Plan", Name: plan.Name, UID: string(plan.UID)})
	if result.Verification.GateCommand != "plan-check" || result.VerificationSource != "Plan.spec.verification" || result.BoundaryPolicy != "auto" || result.BoundaryPolicySource != "built-in default" {
		t.Fatalf("Plan contract/default lost: %+v", result)
	}
}

func TestInspectorNativeStageRevisionAndTaskReceipts(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	project := newProject("root", "ns", "Running")
	project.UID = "project-uid"
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	digest := strings.Repeat("a", 64)
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "ns", UID: "stage-uid", Generation: 2, ResourceVersion: "42", OwnerReferences: []metav1.OwnerReference{{Kind: "Project", Name: project.Name, UID: project.UID, Controller: new(true)}}}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref, Title: "Outcome", Plan: &tidev1.StagePlanBinding{Revision: 3, Digest: digest, ChildMode: "tasks", Artifact: tidev1.StageArtifactRef{SHA256: digest}, ChildrenManifest: tidev1.StageArtifactRef{SHA256: digest}, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "result", Description: "Required outcome"}}}}, Status: tidev1.StageStatus{Conditions: []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, ObservedGeneration: 2, Reason: "ApprovalRequired"}}}}
	policy := stageadmission.ResolvePolicy(stageadmission.PolicyLayer{Source: stageadmission.PolicySource{Kind: "Project", Name: project.Name, UID: string(project.UID)}, Policy: project.Spec.StageDefaults})
	pd, err := stageadmission.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	stage.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 3, PlanDigest: digest}, Artifact: stage.Spec.Plan.Artifact, Manifest: stage.Spec.Plan.ChildrenManifest, ManifestDigest: digest, EffectivePolicyDigest: pd, ChildMode: "tasks"}
	stage.Status.VerificationExecution = &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "own-outcome", Attempt: 1, State: "Completed", JobUID: "outcome-job", Settled: true, SettledCostCents: new(int64(1))}, Revision: tidev1.StageRevisionKey{Revision: 3, PlanDigest: digest}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "ns", UID: "task-uid", Generation: 1, OwnerReferences: []metav1.OwnerReference{{Kind: "Stage", Name: stage.Name, UID: stage.UID, Controller: new(true)}}}, Spec: tidev1.TaskSpec{ProjectRef: &ref, StageRef: &tidev1.TaskStageRef{Name: stage.Name, UID: string(stage.UID), Revision: 3, PlanDigest: digest, ChildKey: "result"}, Verification: tidev1.VerificationSpec{GateCommand: "test -f result.txt"}, DeclaredOutputPaths: []string{"result.txt"}}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{ID: "executor-attempt", State: "Failed", JobUID: "executor-job", Settled: true, SettledCostCents: new(int64(10))}, Conditions: []metav1.Condition{{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskAcceptancePending", ObservedGeneration: 1}}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, stage, task).Build()
	h := DispatchesHandler{Client: c, JobsReader: c}
	router := chi.NewRouter()
	router.Get("/projects/{name}/inspector", h.GetInspector)
	for _, tc := range []struct{ uid, state string }{{"stage-uid", "ApprovalRequired"}, {"task-uid", "TaskAcceptancePending"}} {
		t.Run(tc.uid, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/inspector?namespace=ns&projectUid=project-uid&scopeUid="+tc.uid, nil))
			if w.Code != 200 {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			var result map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result["topologyMode"] != "stages" || result["state"] != tc.state || len(result["conditions"].([]any)) != 1 {
				t.Fatalf("native evidence missing: %s", w.Body.String())
			}
			native, ok := result["stage"].(map[string]any)
			if !ok {
				t.Fatalf("revision missing: %s", w.Body.String())
			}
			if native["plan"].(map[string]any)["revision"] != float64(3) {
				t.Fatalf("wrong revision: %+v", native)
			}
			if tc.uid == "task-uid" {
				if native["executor"].(map[string]any)["state"] != "Failed" || native["check"] != nil {
					t.Fatalf("attempts confused: %+v", native)
				}
			} else {
				outcome, ok := native["outcome"].(map[string]any)
				if !ok || outcome["id"] != "own-outcome" || outcome["jobUID"] != "outcome-job" || outcome["settledCostCents"] != float64(1) {
					t.Fatal("inspector omitted independent Stage outcome receipt", native)
				}
				handoff := result["approvalHandoff"].(map[string]any)
				if !strings.Contains(handoff["command"].(string), "'--revision' '3'") || handoff["actorRequired"] != true {
					t.Fatalf("approval not exact: %+v", handoff)
				}
			}
		})
	}
}

func TestStageInspectionApprovalRefusesStaleAndAdmittedBindings(t *testing.T) {
	project := newProject("root", "ns", "Running")
	project.UID = "project-uid"
	digest := strings.Repeat("a", 64)
	original := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "ns", UID: "stage-uid", Generation: 7, ResourceVersion: "42"}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, Plan: &tidev1.StagePlanBinding{Revision: 1, Digest: digest, ChildMode: "tasks", Artifact: tidev1.StageArtifactRef{SHA256: digest}, ChildrenManifest: tidev1.StageArtifactRef{SHA256: digest}}}, Status: tidev1.StageStatus{PendingRevision: &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}, Artifact: tidev1.StageArtifactRef{SHA256: digest}, Manifest: tidev1.StageArtifactRef{SHA256: digest}, ManifestDigest: digest, EffectivePolicyDigest: digest, ChildMode: "tasks"}}}
	for _, scenario := range []string{"eligible", "matching approval", "revision changed", "policy changed", "manifest changed", "admitted", "retained admitted", "invalid digest", "missing identity", "terminating"} {
		t.Run(scenario, func(t *testing.T) {
			scope := original.DeepCopy()
			matches := false
			switch scenario {
			case "matching approval":
				matches = true
			case "revision changed":
				scope.Spec.Plan.Revision++
			case "policy changed":
				scope.Status.PendingRevision.EffectivePolicyDigest = strings.Repeat("b", 64)
			case "manifest changed":
				scope.Status.PendingRevision.Manifest.Commit = "changed"
			case "retained admitted":
				scope.Status.AdmittedRevision = scope.Status.PendingRevision.DeepCopy()
				scope.Status.AdmittedRevision.Seal = digest
				now := metav1.Now()
				scope.Status.AdmittedRevision.AdmittedAt = &now
			case "admitted":
				scope.Status.PendingRevision.Seal = digest
				now := metav1.Now()
				scope.Status.PendingRevision.AdmittedAt = &now
			case "invalid digest":
				scope.Spec.Plan.Digest = "not-a-digest"
				scope.Status.PendingRevision.Key.PlanDigest = "not-a-digest"
			case "missing identity":
				scope.Generation = 0
			case "terminating":
				now := metav1.Now()
				scope.DeletionTimestamp = &now
			}
			result := stageApprovalHandoff(project, scope, digest, matches)
			if scenario == "eligible" {
				// Status writes move a running Stage's resourceVersion; the CLI
				// fences the inspected generation instead.
				if !strings.HasSuffix(result.Command, "'--generation' '7'") || strings.Contains(result.Command, "--resource-version") ||
					!result.ActorRequired {
					t.Fatalf("no exact supported command: %+v", result)
				}
			} else if result.Command != "" || result.UnavailableReason == "" {
				t.Fatalf("offered stale approval: %+v", result)
			}
		})
	}
}

func TestInspectorRejectsCrossObjectVersionChanges(t *testing.T) {
	for _, scenario := range []string{"Stage changed before final read", "Project changed before final read", "Project advanced"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1.AddToScheme(scheme)
			project := newProject("root", "ns", "Running")
			project.UID = "project-uid"
			project.Spec.TopologyMode = tidev1.TopologyModeStages
			ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
			scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "ns", UID: "stage-uid", ResourceVersion: "42", OwnerReferences: []metav1.OwnerReference{{Kind: "Project", Name: project.Name, UID: project.UID, Controller: new(true)}}}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref}}
			reads := map[string]int{}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, scope).WithInterceptorFuncs(interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				err := c.Get(ctx, key, obj, opts...)
				if err != nil {
					return err
				}
				reads[key.Name]++
				if scenario == "Project advanced" && key.Name == "root" && reads[key.Name] >= 3 {
					obj.SetResourceVersion("advanced")
				}
				if scenario == "Stage changed before final read" && key.Name == "stage" && reads[key.Name] == 2 || scenario == "Project changed before final read" && key.Name == "root" && reads[key.Name] == 3 {
					obj.SetResourceVersion("changed")
				}
				return nil
			}}).Build()
			h := DispatchesHandler{Client: c, JobsReader: c}
			router := chi.NewRouter()
			router.Get("/projects/{name}/inspector", h.GetInspector)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/inspector?namespace=ns&projectUid=project-uid&scopeUid=stage-uid", nil))
			if scenario == "Project advanced" {
				if w.Code != 200 || reads["stage"] < 3 {
					t.Fatalf("no fresh inspection: %d %s", w.Code, w.Body.String())
				}
			} else if w.Code != 409 {
				t.Fatalf("published mixed versions: status %d body %s reads %+v", w.Code, w.Body.String(), reads)
			}
		})
	}
}
