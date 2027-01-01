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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestRepeatedRepairStop(t *testing.T) {
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	a := progressCommit(t, repo, map[string]string{"src": "one"}, "")
	b := progressCommit(t, repo, map[string]string{"src": "one"}, "", a)
	c := progressCommit(t, repo, map[string]string{"src": "two"}, "", b)
	makeRepair := func(check, commit string) *TaskRepair {
		return &TaskRepair{StartCommit: commit, CheckID: check, Findings: []dispatch.RepairFinding{
			{Summary: "bad value", Cause: &dispatch.RepairCause{CheckedCommit: commit, Evidence: check + "/commands/1", Owner: "owner", Expected: "exit 0", Observed: "exit 1"}}}}
	}
	first := makeRepair("first", a.String())
	for range 2 {
		if !errors.Is(requireRepairProgress(repo, first, makeRepair("second", b.String())), ErrRepairStalled) {
			t.Fatal("allowed unchanged retry")
		}
	}
	if first.Findings[0].Cause.CheckedCommit != a.String() {
		t.Fatal("mutated historical finding")
	}
	previous, repeated := makeRepair("old", a.String()), makeRepair("new", b.String())
	previous.Findings[0].Cause.Evidence = "old/requirements/1/observations/1/operator/old-digest"
	repeated.Findings[0].Cause.Evidence = "new/requirements/1/observations/1/operator/new-digest"
	if !errors.Is(requireRepairProgress(repo, previous, repeated), ErrRepairStalled) {
		t.Fatal("changing the dispute receipt granted another attempt")
	}
	for name, change := range map[string]func(*TaskRepair){
		"sibling":           func(r *TaskRepair) { r.Findings[0].Cause.CheckedCommit = c.String() },
		"candidate":         func(r *TaskRepair) { r.StartCommit = c.String() },
		"different failure": func(r *TaskRepair) { r.Findings[0].Cause.Observed = "exit 2" },
		"legacy":            func(r *TaskRepair) { r.Findings[0].Cause = nil },
	} {
		next := makeRepair("second", b.String())
		change(next)
		if err := requireRepairProgress(repo, first, next); err != nil {
			t.Fatal(name, err)
		}
	}
}
