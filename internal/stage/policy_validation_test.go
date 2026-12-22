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
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestProposalPolicyValidation(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"inherit", "explicit disables", "strategy", "candidates", "prompt", "approval", "gate", "commands", "empty command", "artifacts", "empty artifact", "repairs negative", "repairs high", "duration zero", "duration high", "budget", "exhaustion", "integration gate", "integration attempts", "failure", "concurrency low", "concurrency high"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			policy := ResolvePolicy().Policy
			child := &StageProposal{Title: "Child", Goal: "Deliver", Policy: policy}
			switch scenario {
			case "inherit":
				child.Policy = nil
			case "explicit disables":
				policy.Planning.Enabled = new(false)
				policy.Planning.Prompt = new("")
				policy.Verification.Enabled = new(false)
				policy.Verification.BudgetCents = new(int64(0))
				policy.Integration.Enabled = new(false)
			case "strategy":
				policy.Planning.Strategy = new("unknown")
			case "candidates":
				policy.Planning.Candidates = new(int32(1))
			case "prompt":
				policy.Planning.Prompt = new(strings.Repeat("x", 16385))
			case "approval":
				policy.Approval.Mode = new("never")
			case "gate":
				policy.Verification.GateCommand = new("")
			case "commands":
				policy.Verification.Commands = new(make([]string, 17))
			case "empty command":
				policy.Verification.Commands = new([]string{""})
			case "artifacts":
				policy.Verification.RequiredArtifacts = new(make([]string, 33))
			case "empty artifact":
				policy.Verification.RequiredArtifacts = new([]string{""})
			case "repairs negative":
				policy.Verification.MaxRepairAttempts = new(int32(-1))
			case "repairs high":
				policy.Verification.MaxRepairAttempts = new(int32(6))
			case "duration zero":
				policy.Verification.MaxDuration = &metav1.Duration{}
			case "duration high":
				policy.Verification.MaxDuration = &metav1.Duration{Duration: 25 * time.Hour}
			case "budget":
				policy.Verification.BudgetCents = new(int64(-1))
			case "exhaustion":
				policy.Verification.OnExhaustion = new("ignore")
			case "integration gate":
				policy.Integration.GateCommand = new("")
			case "integration attempts":
				policy.Integration.MaxInfrastructureAttempts = new(int32(4))
			case "failure":
				policy.Failure.Profile = new("ignore")
			case "concurrency low":
				child.Concurrency = &tidev1.StageConcurrency{Planner: new(int32(0))}
			case "concurrency high":
				child.Concurrency = &tidev1.StageConcurrency{Executor: new(int32(33))}
			}
			raw, err := json.Marshal(&ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []ManifestChild[StageProposal]{{ChildKey: "child", Spec: child}}})
			if err != nil {
				t.Fatal(err)
			}
			before := child.Policy.DeepCopy()
			calls := 0
			got, err := DecodeStageProposals(raw, func(*StageProposal) error { calls++; return nil })
			valid := scenario == "inherit" || scenario == "explicit disables"
			if valid != (err == nil) {
				t.Fatalf("policy validation: %v", err)
			}
			if !valid && (got != nil || calls != 0) {
				t.Fatal("invalid policy reached semantic admission")
			}
			if !reflect.DeepEqual(before, child.Policy) {
				t.Fatal("validation changed overrides")
			}
			if valid && !reflect.DeepEqual(got.Children[0].Spec.Policy, child.Policy) {
				t.Fatal("decoding lost authored overrides")
			}
		})
	}
}
