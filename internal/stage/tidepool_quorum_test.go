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
	"errors"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestStageQuorumDecision(t *testing.T) {
	t.Parallel()
	first := tidev1.ScopeRef{Kind: kindTask, Name: "z", UID: "first"}
	second := tidev1.ScopeRef{Kind: kindTask, Name: "a", UID: "second"}
	spec := &tidev1.TidepoolSpec{N: 2, Reduce: &tidev1.ReduceSpec{Strategy: "quorum", MinSuccess: 1}}
	members := []tidev1.StagePrerequisite{{Target: first, Revision: 1, Evidence: evidenceAccepted}, {Target: second, Revision: 1, Evidence: evidenceAccepted}}
	ballot := func(ref tidev1.ScopeRef) TidepoolVote {
		return TidepoolVote{Task: ref, Settlement: tidev1.StageArtifactRef{SourceUID: ref.UID, ExecutionID: "check-" + ref.UID}, ExecutorJobUID: "exec-" + ref.UID, CheckJobUID: "verify-" + ref.UID, Verdict: dispatch.VerdictApproved}
	}
	votes := []TidepoolVote{ballot(first), ballot(second)}
	if _, err := quorumWinner(spec, members, votes[:1]); !errors.Is(err, ErrTaskAcceptancePending) {
		t.Fatalf("early quorum must wait for every settlement: %v", err)
	}
	winner, err := quorumWinner(spec, members, votes)
	if err != nil || winner != second {
		t.Fatal("tie must use Task name", winner, err)
	}
	votes[1].Verdict = dispatch.VerdictBlocked
	if winner, err = quorumWinner(spec, members, votes); err != nil || winner != first {
		t.Fatal("blocked candidate won", winner, err)
	}
	spec.Reduce.MinSuccess = 2
	if _, err = quorumWinner(spec, members, votes); err == nil {
		t.Fatal("ignored threshold")
	}
	spec.Reduce.MinSuccess = 1
	for _, tc := range []struct {
		name   string
		change func(*TidepoolVote)
	}{
		{"unknown", func(v *TidepoolVote) { v.Verdict = "" }},
		{"wrong task", func(v *TidepoolVote) { v.Task = first }},
		{"reused check", func(v *TidepoolVote) { v.Settlement.ExecutionID = votes[0].Settlement.ExecutionID }},
		{"foreign settlement", func(v *TidepoolVote) { v.Settlement.SourceUID = first.UID }},
		{"reused job", func(v *TidepoolVote) { v.CheckJobUID = votes[0].ExecutorJobUID }},
		{"self check", func(v *TidepoolVote) { v.CheckJobUID = v.ExecutorJobUID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			copy := ballot(second)
			tc.change(&copy)
			if _, err := quorumWinner(spec, members, []TidepoolVote{votes[0], copy}); err == nil {
				t.Fatal("invalid evidence counted")
			}
		})
	}
	spec.Reduce.Strategy = "judge"
	if _, err := quorumWinner(spec, members, votes); err == nil {
		t.Fatal("silently ran quorum for a judge request")
	}
}
