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
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestTaskProposalSettingsValidation(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"defaults", "valid group", "wall clock", "iterations", "input tokens", "output tokens", "dev mode", "verification phase", "verification version", "verification attempts", "exhaustion", "provider", "width", "overrides", "sibling provider", "reduce strategy", "reduce zero", "reduce high"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			p := &TaskProposal{PromptPath: "work.md", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"out.txt"}, Caps: &tidev1.Caps{}, Verification: tidev1.VerificationSpec{}}
			pool := &tidev1.TidepoolSpec{N: 2, Rung: "task", Reduce: &tidev1.ReduceSpec{Strategy: "quorum", MinSuccess: 1}}
			switch scenario {
			case "valid group":
				p.Tidepool = pool
				pool.SiblingOverrides = []tidev1.DispatchOverride{{Vendor: "openai"}, {Vendor: "anthropic"}}
			case "wall clock":
				p.Caps.WallClockSeconds = -1
			case "iterations":
				p.Caps.Iterations = -1
			case "input tokens":
				p.Caps.InputTokens = -1
			case "output tokens":
				p.Caps.OutputTokens = -1
			case "dev mode":
				p.Dev = tidev1.TaskDev{TestMode: "unknown"}
			case "verification phase":
				p.Verification.Phase = "unknown"
			case "verification version":
				p.Verification.Version = -1
			case "verification attempts":
				p.Verification.MaxIterations = -1
			case "exhaustion":
				p.Verification.OnExhaustion = "ignore"
			case "provider":
				p.DispatchOverride = &tidev1.DispatchOverride{Vendor: "langgraph"}
			default:
				p.Tidepool = pool
				switch scenario {
				case "width":
					pool.N = 1
				case "overrides":
					pool.SiblingOverrides = []tidev1.DispatchOverride{{Vendor: "openai"}}
				case "sibling provider":
					pool.SiblingOverrides = []tidev1.DispatchOverride{{Vendor: "unknown"}, {}}
				case "reduce strategy":
					pool.Reduce.Strategy = "ignore"
				case "reduce zero":
					pool.Reduce.MinSuccess = 0
				case "reduce high":
					pool.Reduce.MinSuccess = 3
				}
			}
			raw, err := json.Marshal(&ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []ManifestChild[TaskProposal]{{ChildKey: "work", Spec: p}}})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			got, err := DecodeTaskProposals(raw, func(*TaskProposal) error { calls++; return nil })
			valid := scenario == "defaults" || scenario == "valid group"
			if valid != (err == nil) {
				t.Fatalf("settings validation: %v", err)
			}
			if !valid && (got != nil || calls != 0) {
				t.Fatal("invalid settings reached semantic admission")
			}
			if valid {
				encoded, err := json.Marshal(got)
				if err != nil || string(encoded) != string(raw) {
					t.Fatal("valid settings changed during decoding", err)
				}
			}
		})
	}
}
