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
	"context"
	"errors"
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func materializerFixture(t *testing.T) (PendingBatchMaterializer, *pendingTestWriter, []PendingChildProposal) {
	t.Helper()
	store, writer, first := pendingStoreFixture(t)
	second := first.DeepCopy()
	second.Name += "-second"
	second.Spec.StageRef.ChildKey = "after"
	proposals := []PendingChildProposal{{Pending: first}, {Pending: second, Execution: []ProposalPrerequisite{{ChildKey: "work", Evidence: "accepted"}}}}
	m := PendingBatchMaterializer{Store: store,
		ValidateProposal: func(context.Context, []PendingChildProposal) error { return nil },
		ValidateResolved: func(context.Context, []PendingChildIntent) error { return nil },
	}
	return m, writer, proposals
}

func TestMaterializeRecoversInterruptedCreateBatch(t *testing.T) {
	t.Parallel()
	m, writer, proposals := materializerFixture(t)
	lost := errors.New("lost create response")
	writer.lostResponse = lost
	for i := 1; i <= 2; i++ {
		got, err := m.Materialize(context.Background(), proposals)
		if got != nil || !errors.Is(err, lost) || writer.creates != i {
			t.Fatalf("interrupted create %d: %+v %v creates=%d", i, got, err, writer.creates)
		}
	}
	got, err := m.Materialize(context.Background(), proposals)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || writer.creates != 2 {
		t.Fatalf("retry duplicated children: %+v creates=%d", got, writer.creates)
	}
	var second tidev1alpha3.Task
	if err := writer.Get(context.Background(), client.ObjectKeyFromObject(proposals[1].Pending), &second); err != nil {
		t.Fatal(err)
	}
	refs := second.Spec.ExecutionDependencies
	if len(refs) != 1 || refs[0].Target.UID != got[1].Binding.Scope.UID || refs[0].Target.Name != proposals[0].Pending.GetName() || refs[0].Revision != 7 {
		t.Fatalf("symbolic references not resolved: %+v", refs)
	}
	again, err := m.Materialize(context.Background(), proposals)
	if err != nil || len(again) != 2 || again[0] != got[0] || again[1] != got[1] {
		t.Fatalf("completed retry changed identities or versions: %+v %v", again, err)
	}
}

func TestMaterializeRecoversInterruptedDependencyBatch(t *testing.T) {
	t.Parallel()
	m, creator, proposals := materializerFixture(t)
	// Pre-create through the same protocol so the fault affects only updates.
	for _, proposal := range proposals {
		if _, err := m.Store.Ensure(context.Background(), proposal.Pending); err != nil {
			t.Fatal(err)
		}
	}
	lost := errors.New("lost finalization response")
	writer := &dependencyTestWriter{Client: creator.Client, lostResponse: lost}
	m.Store.Writer = writer
	if got, err := m.Materialize(context.Background(), proposals); got != nil || !errors.Is(err, lost) {
		t.Fatalf("lost update: %+v %v", got, err)
	}
	got, err := m.Materialize(context.Background(), proposals)
	if err != nil || len(got) != 2 || writer.updates != 1 || creator.creates != 2 {
		t.Fatalf("retry repeated writes: %+v %v updates=%d", got, err, writer.updates)
	}
}

func TestMaterializeRejectsBeforeCreates(t *testing.T) {
	t.Parallel()
	// A manifest names its refusal, as the API does for the same graph.
	for failure, want := range map[string]string{"missing validator": "", "proposal rejected": "Project limit exceeded", "unresolved key": "unresolved manifest child key", "cycle": "project dependency barrier cycle", "self edge": "child cannot depend on itself", "duplicate key": ""} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			m, writer, proposals := materializerFixture(t)
			switch failure {
			case "missing validator":
				m.ValidateResolved = nil
			case "proposal rejected":
				m.ValidateProposal = func(context.Context, []PendingChildProposal) error { return errors.New("Project limit exceeded") }
			case "unresolved key":
				proposals[1].Execution[0].ChildKey = "missing"
			case "cycle":
				proposals[0].Execution = []ProposalPrerequisite{{ChildKey: "after", Evidence: "accepted"}}
			case "self edge":
				proposals[1].Execution[0].ChildKey = "after"
			case "duplicate key":
				proposals[1].Pending.(*tidev1alpha3.Task).Spec.StageRef.ChildKey = "work"
			}
			got, err := m.Materialize(context.Background(), proposals)
			if got != nil || err == nil || writer.creates != 0 {
				t.Fatalf("invalid proposal wrote children: %+v %v creates=%d", got, err, writer.creates)
			}
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("refusal %q does not name %q", err, want)
			}
		})
	}
}

func TestMaterializeValidatesResolvedBatchBeforeFinalization(t *testing.T) {
	t.Parallel()
	m, writer, proposals := materializerFixture(t)
	rejected := errors.New("expanded Project graph cycle")
	m.ValidateResolved = func(ctx context.Context, intents []PendingChildIntent) error {
		if len(intents) != 2 || intents[0].UID == "" || intents[1].UID == "" || intents[1].Execution[0].Target.UID != string(intents[0].UID) {
			t.Fatal("validation did not receive complete resolved identities")
		}
		var children tidev1alpha3.TaskList
		if err := writer.List(ctx, &children); err != nil {
			t.Fatal(err)
		}
		if len(children.Items) != 2 {
			t.Fatal("not all children existed at resolved validation")
		}
		return rejected
	}
	if got, err := m.Materialize(context.Background(), proposals); got != nil || !errors.Is(err, rejected) {
		t.Fatalf("resolved rejection ignored: %+v %v", got, err)
	}
	var second tidev1alpha3.Task
	if err := writer.Get(context.Background(), client.ObjectKeyFromObject(proposals[1].Pending), &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Spec.ExecutionDependencies) != 0 {
		t.Fatal("dependencies published before complete validation")
	}
}
