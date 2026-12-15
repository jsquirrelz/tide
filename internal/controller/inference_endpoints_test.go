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
	"encoding/json"
	"os"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestNamedEndpointResolutionAcrossLevelsAndVerifiers(t *testing.T) {
	data, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(data, &provider); err != nil {
		t.Fatal(err)
	}
	e := *provider.Endpoint
	verify := e
	verify.Name = "verify"
	verify.Model = "verify-model"
	verify = verify.WithDigest()
	defaults := ProviderDefaults{Endpoints: map[string]dispatch.InferenceEndpoint{e.Name: e, verify.Name: verify}, Models: map[string]string{"task": "legacy-model"}}
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test"}}
	p.Spec.Subagent.Endpoint = e.Name
	p.Spec.Subagent.VerifierEndpoint = verify.Name
	for _, level := range []string{"project", "milestone", "phase", "plan", "task", "system"} {
		resolved := ResolveProvider(p, level, defaults)
		if err := resolved.ValidateEndpoint(p.Namespace); err != nil {
			t.Fatal(err)
		}
		if resolved.Model != e.Model || resolved.Endpoint.Digest != e.Digest {
			t.Fatalf("level %s lost profile", level)
		}
		if ok, msg := checkVendorOverrideRequiresModel(p, level, defaults); !ok {
			t.Fatal(msg)
		}
		verified := resolveVerifierProvider(p, level, "anthropic", "old", defaults)
		if verified.Model != verify.Model || verified.Endpoint.Digest != verify.Digest {
			t.Fatalf("verifier level %s lost identity", level)
		}
		if ok, msg := checkVerifierVendorOverrideRequiresModel(p, level, VerifyDefaults{}, defaults); !ok {
			t.Fatal(msg)
		}
	}
	p.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Model: "conflicting-model"}
	if err := ResolveProvider(p, "task", defaults).ValidateEndpoint("test"); err == nil {
		t.Fatal("level model override silently ignored for global endpoint")
	}
	p.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Endpoint: verify.Name}
	if ResolveProvider(p, "task", defaults).EndpointRef != verify.Name {
		t.Fatal("level precedence lost")
	}
	p.Spec.Subagent.Endpoint = "missing"
	if _, _, err := BuildPlannerEnvelope("project", p, p, 1, "token", "prompt", dispatch.Caps{}, "", defaults, ""); err != nil {
		t.Fatal(err)
	}
	if err := ResolveProvider(p, "project", defaults).ValidateEndpoint("test"); err == nil {
		t.Fatal("unknown profile fell back")
	}
	p.Spec.Subagent.Endpoint = e.Name
	p.Namespace = "other"
	if ok, _ := checkVendorOverrideRequiresModel(p, "project", defaults); ok {
		t.Fatal("namespace grant bypass")
	}
}

func TestNamedPanelUsageProvenanceSurvivesPersistence(t *testing.T) {
	u := dispatch.Usage{EndpointName: "fixture", EndpointDigest: "digest", CostSource: "reservation-unsettled", CostUnknown: true, EstimatedCostCents: 10}
	sum := sumPanelUsage([]podjob.PanelSeatResult{{Usage: u}, {Usage: u}})
	restored := usageFromPersisted(usageToPersisted(sum))
	if restored.EndpointDigest != "digest" || !restored.CostUnknown || restored.EstimatedCostCents != 20 {
		t.Fatalf("panel lost inference provenance: %+v", restored)
	}
}
