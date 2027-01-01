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

package controller

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/credproxy"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Two unrelated installations: other services, protocols, models and budgets.
func TestNamedEndpointStagePlannerDeadline(t *testing.T) {
	data, err := os.ReadFile("../../pkg/dispatch/testdata/inference_configurations.json")
	if err != nil {
		t.Fatal(err)
	}
	var configurations map[string]plannerConfiguration
	if err := json.Unmarshal(data, &configurations); err != nil || len(configurations) != 2 {
		t.Fatal("expected two configurations", err)
	}
	for name, own := range configurations {
		t.Run(name, func(t *testing.T) { checkStagePlannerDeadline(t, own) })
	}
}

type plannerConfiguration struct {
	Planner, Worker string
	PlannerSeconds  map[string]int32
	Endpoints       json.RawMessage
}

func checkStagePlannerDeadline(t *testing.T, own plannerConfiguration) {
	t.Helper()
	ctx := t.Context()
	api, repo, project, scope, _, _ := stageOutcomePreparationFixture(t)
	old, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := pkgdispatch.ParseInferenceEndpoints(string(own.Endpoints))
	if err != nil {
		t.Fatal(err)
	}
	for alias, endpoint := range profiles {
		endpoint.Namespaces = []string{project.Namespace}
		profiles[alias] = endpoint.WithDigest()
	}
	planner, wall := profiles[own.Planner], int64(own.PlannerSeconds[own.Planner])
	sub := &project.Spec.Subagent
	sub.Levels.Stage = &tidev1.LevelConfig{Endpoint: own.Planner}
	sub.Levels.Task = &tidev1.LevelConfig{Endpoint: own.Worker}
	sub.VerifierEndpoint = own.Worker
	defaults := ProviderDefaults{Endpoints: profiles, Image: old.Image}
	r := StageReconciler{Scheme: api.Scheme(), Deps: PlannerReconcilerDeps{
		HelmProviderDefaults: defaults, VerifierImage: old.Image, CredproxyImage: "proxy:fixture",
		TidePushImage: "checkout:fixture", SigningKey: []byte(strings.Repeat("a", 32)),
	}}
	p := ResolveProvider(project, stagePlannerLevel, defaults)
	if initial := r.stagePlannerCaps(project, p); p.EndpointRef != own.Planner || initial.WallClockSeconds != 1800 || initial.Iterations != 50 {
		t.Fatal("planner must keep its original default without the operator setting")
	}
	r.Deps.StagePlannerWallSeconds = own.PlannerSeconds
	if r.stagePlannerCaps(project, ResolveProvider(project, "task", defaults)).WallClockSeconds != 1800 {
		t.Fatal("unrelated planner default changed")
	}
	limited := project.DeepCopy()
	limited.Spec.Subagent.Levels.Stage.Limits = &tidev1.RunLimits{WallClockSeconds: 4000, Iterations: 80}
	limited.Spec.Subagent.Levels.Task.Limits = &tidev1.RunLimits{WallClockSeconds: 100, Iterations: 1}
	if own := r.stagePlannerCaps(limited, p); own.WallClockSeconds != 4000 || own.Iterations != 80 {
		t.Fatal("the Project's planner limits do not win", own)
	}
	caps := old.Caps
	caps.WallClockSeconds = int(r.stagePlannerCaps(project, p).WallClockSeconds)
	project.Finalizers = append(project.Finalizers, budget.ProjectAccountingFinalizer)
	scope.Finalizers = append(scope.Finalizers, budget.StageAccountingFinalizer)
	scope.Spec.Plan = nil
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	scope.Status = tidev1.StageStatus{}
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.NewPlannerInput(scope, project, old.Policy, p, old.Image, old.BaseCommit, 1, caps)
	if err != nil {
		t.Fatal(err)
	}
	author, email := resolveAgentIdentity(project, defaults)
	writer := stageadmission.PlannerIntentWriter{Reader: api, Status: api.Status(), Repository: repo,
		AuthorName: author, AuthorEmail: email,
		Check: func(context.Context, *tidev1.Stage, *stageadmission.PlannerInput) error { return nil }}
	scope, err = writer.Ensure(ctx, scope, input, 1, metav1.Now())
	if err != nil {
		t.Fatal(err)
	}
	e := scope.Status.PlannerExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
	guarded := planner.Protocol == pkgdispatch.ProtocolOpenAIChat
	if guarded {
		r.Deps.StagePlannerRequestBytes = map[string]int{own.Planner: 200000}
	}
	job, err := r.buildStagePlannerJob(scope, project, input, "fixture-uid", "pvc")
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, container := range job.Spec.Template.Spec.InitContainers {
		for _, v := range container.Env {
			if v.Name == credproxy.PlannerRequestBytesEnv {
				if seen || v.Value != "200000" || container.Name != "tide-credproxy" {
					t.Fatal("incorrect budget transport")
				}
				seen = true
			}
		}
	}
	if seen != guarded {
		t.Fatal("planner request budget selection changed")
	}
	env, err := stageJobEnvelope(job)
	if err != nil || job.Spec.ActiveDeadlineSeconds == nil || int64(env.Caps.WallClockSeconds) != wall ||
		*job.Spec.ActiveDeadlineSeconds != wall+60 || credproxy.VerifyFor(r.Deps.SigningKey, env.SignedToken, string(scope.UID), time.Duration(wall+350)*time.Second) != nil {
		t.Fatalf("planner deadline or token mismatch: %v", err)
	}
	if env.Provider.Endpoint == nil || !reflect.DeepEqual(*env.Provider.Endpoint, planner) || env.Provider.Model != planner.Model || env.Provider.Vendor != planner.Vendor() {
		t.Fatal("the planner Job does not carry its configured service, model and request timeout")
	}
	changed := *input
	changed.Caps.WallClockSeconds = 1800
	if stageadmission.CheckPlannerInputCurrent(&changed, input) == nil || r.checkStagePlannerJobToken(scope, &changed, job) == nil {
		t.Fatal("retained execution accepted a different deadline")
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: project.Namespace}}
	exec, _, execCaps, err := resolveStageTaskRuntime(project, task, defaults)
	if err != nil || exec.EndpointRef != own.Worker || exec.Model != profiles[own.Worker].Model || execCaps.WallClockSeconds != 7200 {
		t.Fatalf("Task runtime changed: %v", err)
	}
	for _, level := range []string{"stage", "task"} {
		check, _, checkCaps, err := resolveStageVerifierRuntime(project, project.Namespace, level, old.Image, VerifyDefaults{}, defaults)
		if err != nil || check.EndpointRef != exec.EndpointRef || checkCaps.WallClockSeconds != 3600 {
			t.Fatalf("%s check changed: %v", level, err)
		}
	}
}
