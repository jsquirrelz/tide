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
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestManifestProjectByteLimitCountsRawUTF8AndWhitespace(t *testing.T) {
	t.Parallel()
	raw := []byte(` {"manifestVersion":1,"childMode":"stages","children":[{"childKey":"work","spec":{"title":"Livré","goal":"Ship"}}]} `)
	for _, limit := range []int32{int32(len(raw) - 1), int32(len(raw))} {
		calls := 0
		got, err := DecodeStageProposalsWithLimits(raw, &tidev1alpha3.StageLimits{MaxManifestBytes: &limit}, func(*StageProposal) error { calls++; return nil })
		if limit < int32(len(raw)) {
			if err == nil || got != nil || calls != 0 {
				t.Fatalf("oversized raw payload reached semantics: %+v %v calls=%d", got, err, calls)
			}
		} else if err != nil || got == nil || calls != 1 {
			t.Fatalf("exact raw byte boundary rejected: %+v %v calls=%d", got, err, calls)
		}
	}
}

func TestManifestProjectChildLimitPrecedesCallbacks(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"a","spec":{"title":"A","goal":"Ship"}},{"childKey":"b","spec":{"title":"B","goal":"Check"}}]}`)
	calls := 0
	got, err := DecodeStageProposalsWithLimits(raw, &tidev1alpha3.StageLimits{MaxChildren: new(int32(1))}, func(*StageProposal) error { calls++; return nil })
	if err == nil || got != nil || calls != 0 {
		t.Fatalf("excess children reached callbacks: %+v %v calls=%d", got, err, calls)
	}
	if _, err := DecodeStageProposals(raw, func(*StageProposal) error { return nil }); err != nil {
		t.Fatalf("qualified default changed: %v", err)
	}
}

func TestProposalProjectDependencyLimitsPrecedeSemantics(t *testing.T) {
	t.Parallel()
	stage := []byte(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"a","spec":{"title":"A","goal":"Ship","planningPrerequisites":[{"childKey":"b","evidence":"plan"},{"childKey":"c","evidence":"plan"}]}}]}`)
	task := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"a","spec":{"promptPath":"work.json","filesTouched":["src/main.go"],"declaredOutputPaths":["out/result.txt"],"executionDependencies":[{"childKey":"b","evidence":"accepted"},{"childKey":"c","evidence":"accepted"}]}}]}`)
	limits := &tidev1alpha3.StageLimits{MaxDependencies: new(int32(1))}
	calls := 0
	if got, err := DecodeStageProposalsWithLimits(stage, limits, func(*StageProposal) error { calls++; return nil }); got != nil || err == nil {
		t.Fatalf("Stage declarations exceeded Project limit: %+v %v", got, err)
	}
	if got, err := DecodeTaskProposalsWithLimits(task, limits, func(*TaskProposal) error { calls++; return nil }); got != nil || err == nil {
		t.Fatalf("Task declarations exceeded Project limit: %+v %v", got, err)
	}
	if calls != 0 {
		t.Fatal("invalid declarations reached semantics")
	}
	limits.MaxDependencies = new(int32(2))
	if _, err := DecodeStageProposalsWithLimits(stage, limits, func(*StageProposal) error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeTaskProposalsWithLimits(task, limits, func(*TaskProposal) error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("valid declarations skipped semantics")
	}
}

func TestManifestLimitsDoNotBypassValidation(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[]}`)
	for _, limits := range []*tidev1alpha3.StageLimits{nil, {MaxManifestBytes: new(int32(262145))}} {
		if got, err := DecodeTaskProposalsWithLimits(raw, limits, nil); got != nil || err == nil {
			t.Fatalf("invalid validator or ceiling accepted: %+v %v", got, err)
		}
	}
	if got, err := DecodeTaskProposalsWithLimits(raw, &tidev1alpha3.StageLimits{MaxManifestBytes: new(int32(0))}, func(*TaskProposal) error { return nil }); got != nil || err == nil {
		t.Fatalf("zero byte limit replaced with default: %+v %v", got, err)
	}
}
