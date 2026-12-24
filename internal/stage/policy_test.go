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
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestResolvePolicyPreservesLeafPrecedence(t *testing.T) {
	t.Parallel()
	installation := PolicySource{Kind: "installation", Name: "manager"}
	project := PolicySource{Kind: "Project", Name: "run", UID: "project-uid"}
	outer := PolicySource{Kind: "Stage", Name: "outer", UID: "outer-uid"}
	inner := PolicySource{Kind: "Stage", Name: "inner", UID: "inner-uid"}
	result := ResolvePolicy(
		PolicyLayer{Source: installation, Policy: &tidev1alpha3.StagePolicy{Integration: &tidev1alpha3.StageIntegrationPolicy{GateCommand: new("make integration")}, Verification: &tidev1alpha3.StageVerificationPolicy{BudgetCents: new(int64(900))}}},
		PolicyLayer{Source: project, Policy: &tidev1alpha3.StagePolicy{Planning: &tidev1alpha3.StagePlanningPolicy{Strategy: new("tournament"), Candidates: new(int32(3))}, Approval: &tidev1alpha3.StageApprovalPolicy{Mode: new(approvalModeRequired)}, Verification: &tidev1alpha3.StageVerificationPolicy{Commands: new([]string{"make test", "make lint"}), MaxRepairAttempts: new(int32(4)), MaxDuration: &metav1.Duration{Duration: 2 * time.Hour}}}},
		PolicyLayer{Source: outer, Policy: &tidev1alpha3.StagePolicy{Planning: &tidev1alpha3.StagePlanningPolicy{Enabled: new(false)}, Verification: &tidev1alpha3.StageVerificationPolicy{Commands: new([]string{}), BudgetCents: new(int64(0))}}},
		PolicyLayer{Source: inner, Policy: &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{Enabled: new(false), MaxRepairAttempts: new(int32(0))}}},
	)
	p := result.Policy
	if *p.Planning.Enabled || *p.Planning.Strategy != "tournament" || *p.Planning.Candidates != 3 {
		t.Fatalf("planning inheritance changed: %+v", p.Planning)
	}
	if *p.Verification.Enabled || *p.Verification.BudgetCents != 0 || len(*p.Verification.Commands) != 0 || result.VerificationAttempts() != 1 {
		t.Fatalf("explicit disable/zero/empty lost: %+v", p.Verification)
	}
	if *p.Approval.Mode != approvalModeRequired || p.Verification.MaxDuration.Duration != 2*time.Hour || *p.Integration.GateCommand != "make integration" {
		t.Fatal("unoverridden fields failed to inherit")
	}
	expected := map[string]PolicySource{"planning.enabled": outer, "planning.strategy": project, "verification.commands": outer, "verification.budgetCents": outer, "verification.enabled": inner, "verification.maxRepairAttempts": inner, "integration.gateCommand": installation, "integration.enabled": {Kind: "builtin"}}
	for path, source := range expected {
		if result.Sources[path] != source {
			t.Errorf("%s source=%+v want %+v", path, result.Sources[path], source)
		}
	}
}

func TestResolvePolicyOwnsValuesAndReplacesArrays(t *testing.T) {
	t.Parallel()
	input := &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{Commands: new([]string{"parent"}), RequiredArtifacts: new([]string{"result.txt"})}}
	local := &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{Commands: new([]string{"child"})}}
	result := ResolvePolicy(PolicyLayer{Policy: input}, PolicyLayer{Policy: local})
	if !reflect.DeepEqual(*result.Policy.Verification.Commands, []string{"child"}) {
		t.Fatal("arrays must replace, not concatenate")
	}
	(*local.Verification.Commands)[0] = "changed input"
	(*result.Policy.Verification.RequiredArtifacts)[0] = "changed result"
	if (*result.Policy.Verification.Commands)[0] != "child" || (*input.Verification.RequiredArtifacts)[0] != "result.txt" {
		t.Fatal("resolved policy aliases authored slices")
	}
	*result.Policy.Verification.Enabled = false
	if !*ResolvePolicy().Policy.Verification.Enabled {
		t.Fatal("one resolution changed later defaults")
	}
}

func TestResolvePolicyDefaultsAndReenable(t *testing.T) {
	t.Parallel()
	defaults := ResolvePolicy()
	if defaults.VerificationAttempts() != 1 || *defaults.Policy.Verification.MaxRepairAttempts != 0 || defaults.Policy.Verification.MaxDuration.Duration != time.Hour {
		t.Fatal("initial evaluation and repair defaults changed")
	}
	if defaults.Policy.Verification.BudgetCents != nil || defaults.Policy.Verification.GateCommand != nil || defaults.Policy.Planning.Candidates != nil {
		t.Fatal("invented an optional cap, gate or strategy count")
	}
	if _, ok := defaults.Sources["verification.budgetCents"]; ok {
		t.Fatal("missing budget has invented provenance")
	}
	raw, err := json.Marshal(defaults.Policy)
	if err != nil {
		t.Fatal(err)
	}
	var policy map[string]json.RawMessage
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(policy)), []string{"approval", "integration", "planning", "verification"}; !slices.Equal(got, want) {
		t.Fatalf("effective policy covers %v, want %v", got, want)
	}
	result := ResolvePolicy(
		PolicyLayer{Policy: &tidev1alpha3.StagePolicy{Planning: &tidev1alpha3.StagePlanningPolicy{Enabled: new(false)}}},
		PolicyLayer{Policy: nil},
		PolicyLayer{Policy: &tidev1alpha3.StagePolicy{Planning: &tidev1alpha3.StagePlanningPolicy{Enabled: new(true)}, Verification: &tidev1alpha3.StageVerificationPolicy{MaxRepairAttempts: new(int32(5))}}},
	)
	if !*result.Policy.Planning.Enabled || result.VerificationAttempts() != 6 {
		t.Fatal("local explicit reenable or bounded repair conversion was lost")
	}
}
