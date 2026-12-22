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

package v1alpha3

import (
	"context"
	"strings"
	"testing"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestProjectWebhook is the top-level test group for the v1alpha3 ProjectCustomValidator.

// stageAdmittingValidator admits Stage Projects in "default", so create-path
// tests reach the provider-route validation.
func stageAdmittingValidator() *ProjectCustomValidator {
	return &ProjectCustomValidator{StageAdmissionEnabled: true, StageAdmissionNamespace: "default"}
}

func TestProjectWebhook_RejectsLegacyTopologyOnCreate(t *testing.T) {
	for _, mode := range []tideprojectv1alpha3.ProjectTopologyMode{"", tideprojectv1alpha3.TopologyModeLegacy} {
		p := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "default"}, Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: mode}}
		if _, err := stageAdmittingValidator().ValidateCreate(context.Background(), p); err == nil || !strings.Contains(err.Error(), "hierarchy was removed") {
			t.Errorf("topologyMode %q: expected legacy refusal; got %v", mode, err)
		}
	}
}

func TestProjectWebhook_RejectsAdminPath(t *testing.T) {
	v := stageAdmittingValidator()
	p := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			TopologyMode: tideprojectv1alpha3.TopologyModeStages,
			TargetRepo:   "https://github.com/example/repo",
			Providers: []tideprojectv1alpha3.ProviderConfig{
				{Name: "anthropic", AllowedRoutes: []tideprojectv1alpha3.RouteSpec{
					{Method: "POST", PathPrefix: "/v1/admin/users"},
				}},
			},
		},
	}
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil || !strings.Contains(err.Error(), "denylist") {
		t.Errorf("expected denylist rejection; got %v", err)
	}
}

func TestProjectWebhook_RejectsBillingPath(t *testing.T) {
	v := stageAdmittingValidator()
	p := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			TopologyMode: tideprojectv1alpha3.TopologyModeStages,
			TargetRepo:   "https://github.com/example/repo",
			Providers: []tideprojectv1alpha3.ProviderConfig{
				{Name: "anthropic", AllowedRoutes: []tideprojectv1alpha3.RouteSpec{
					{Method: "GET", PathPrefix: "/v1/billing"},
				}},
			},
		},
	}
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil {
		t.Errorf("expected denylist rejection for /v1/billing")
	}
}

func TestProjectWebhook_RejectsBillingSubpath(t *testing.T) {
	v := stageAdmittingValidator()
	p := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			TopologyMode: tideprojectv1alpha3.TopologyModeStages,
			TargetRepo:   "https://github.com/example/repo",
			Providers: []tideprojectv1alpha3.ProviderConfig{
				{Name: "anthropic", AllowedRoutes: []tideprojectv1alpha3.RouteSpec{
					{Method: "POST", PathPrefix: "/v1/billing/invoices"},
				}},
			},
		},
	}
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil {
		t.Errorf("expected denylist rejection for /v1/billing/invoices")
	}
}

func TestProjectWebhook_AcceptsValidRoute(t *testing.T) {
	v := stageAdmittingValidator()
	p := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			TopologyMode: tideprojectv1alpha3.TopologyModeStages,
			TargetRepo:   "https://github.com/example/repo",
			Providers: []tideprojectv1alpha3.ProviderConfig{
				{Name: "anthropic", AllowedRoutes: []tideprojectv1alpha3.RouteSpec{
					{Method: "POST", PathPrefix: "/v1/files"},
				}},
			},
		},
	}
	_, err := v.ValidateCreate(context.Background(), p)
	if err != nil {
		t.Errorf("expected acceptance for /v1/files; got %v", err)
	}
}

func TestProjectWebhook_AcceptsEmptyAllowedRoutes(t *testing.T) {
	v := stageAdmittingValidator()
	p := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			TopologyMode: tideprojectv1alpha3.TopologyModeStages,
			TargetRepo:   "https://github.com/example/repo",
		},
	}
	_, err := v.ValidateCreate(context.Background(), p)
	if err != nil {
		t.Errorf("expected no error on empty Providers; got %v", err)
	}
}

func TestProjectWebhook_ValidateUpdate_RejectsAdminPath(t *testing.T) {
	v := &ProjectCustomValidator{}
	old := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{
			TargetRepo: "https://github.com/example/repo",
		},
	}
	newObj := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{
			TargetRepo: "https://github.com/example/repo",
			Providers: []tideprojectv1alpha3.ProviderConfig{
				{Name: "anthropic", AllowedRoutes: []tideprojectv1alpha3.RouteSpec{
					{Method: "POST", PathPrefix: "/v1/admin"},
				}},
			},
		},
	}
	_, err := v.ValidateUpdate(context.Background(), old, newObj)
	if err == nil || !strings.Contains(err.Error(), "denylist") {
		t.Errorf("expected denylist rejection on update; got %v", err)
	}
}

func TestProjectWebhook_ValidateDelete_IsNoop(t *testing.T) {
	v := &ProjectCustomValidator{}
	p := &tideprojectv1alpha3.Project{}
	_, err := v.ValidateDelete(context.Background(), p)
	if err != nil {
		t.Errorf("expected no error on delete; got %v", err)
	}
}

func TestProjectStageAdmissionBoundary(t *testing.T) {
	stage := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: tideprojectv1alpha3.TopologyModeStages}}
	stage.Namespace = "default"
	disabled := &ProjectCustomValidator{}
	if _, err := disabled.ValidateCreate(context.Background(), stage); err == nil || !strings.Contains(err.Error(), "stage admission is disabled") {
		t.Fatalf("Stage creation was not held: %v", err)
	}
	enabled := &ProjectCustomValidator{StageAdmissionEnabled: true, StageAdmissionNamespace: "default"}
	if _, err := enabled.ValidateCreate(context.Background(), stage); err != nil {
		t.Fatalf("enabled admission rejected Stage topology: %v", err)
	}
	updated := stage.DeepCopy()
	updated.Status.Budget.CostSpentCents = 100
	if _, err := disabled.ValidateUpdate(context.Background(), stage, updated); err != nil {
		t.Fatalf("disabled new admission blocked existing settlement update: %v", err)
	}
	updated.Status.StageRootAdmission = &tideprojectv1alpha3.StageAdmissionRecord{Seal: "new"}
	if _, err := disabled.ValidateUpdate(context.Background(), stage, updated); err == nil {
		t.Fatal("disabled admission allowed a root seal")
	}
	if _, err := enabled.ValidateUpdate(context.Background(), stage, updated); err != nil {
		t.Fatal(err)
	}
	settled := updated.DeepCopy()
	settled.Status.Budget.CostSpentCents++
	if _, err := disabled.ValidateUpdate(context.Background(), updated, settled); err != nil {
		t.Fatal("rollback blocked existing sealed work", err)
	}
	legacy := &tideprojectv1alpha3.Project{}
	if _, err := enabled.ValidateUpdate(context.Background(), legacy, stage); err == nil {
		t.Fatal("legacy Project switched controller families")
	}
	explicit := legacy.DeepCopy()
	explicit.Spec.TopologyMode = tideprojectv1alpha3.TopologyModeLegacy
	if _, err := disabled.ValidateUpdate(context.Background(), legacy, explicit); err != nil {
		t.Fatalf("explicit legacy changed effective mode: %v", err)
	}
}
