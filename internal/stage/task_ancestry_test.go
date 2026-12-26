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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/memory"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func taskAncestryFixture(t *testing.T) (client.Client, *tidev1alpha3.Task) {
	t.Helper()
	project, stages := ancestryFixture(t, 4)
	parent := stages[3]
	parent.Spec.Plan = &tidev1alpha3.StagePlanBinding{Revision: 2, Digest: strings.Repeat("a", 64), ChildMode: "tasks"}
	c := ancestryReader(t, project, stages).(client.Client)
	task := &tidev1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: project.Namespace, UID: "task-uid"}, Spec: tidev1alpha3.TaskSpec{
		ProjectRef: &parent.Spec.ProjectRef,
		StageRef:   &tidev1alpha3.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 2, PlanDigest: parent.Spec.Plan.Digest, ChildKey: "child"},
	}}
	if err := c.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	return c, task
}

func TestReadTaskAncestryAllowsPendingMaterialization(t *testing.T) {
	t.Parallel()
	c, task := taskAncestryFixture(t)
	got, err := ReadTaskAncestry(context.Background(), c, task)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stages) != 4 || got.Project.UID != "project-uid" || got.Stages[3].UID != "stage-3-uid" {
		t.Fatalf("wrong ancestry: %+v", got)
	}
	if got.Stages[3].Status.AdmittedRevision != nil {
		t.Fatal("fixture must remain unsealed: identity checks must not require dispatch authorization")
	}
	create := task.DeepCopy()
	create.Name = "new-child"
	create.UID = ""
	create.ResourceVersion = ""
	if _, err := ReadTaskAncestry(context.Background(), c, create); err != nil {
		t.Fatalf("pending child create rejected: %v", err)
	}
}

func TestReadTaskAncestryRejectsInvalidReferences(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, want string
		change     func(*tidev1alpha3.Task)
	}{
		{"both modes", "exclusive Stage ownership", func(task *tidev1alpha3.Task) { task.Spec.PlanRef = "legacy" }},
		{"missing Project", "exclusive Stage ownership", func(task *tidev1alpha3.Task) { task.Spec.ProjectRef = nil }},
		{"missing Stage", "exclusive Stage ownership", func(task *tidev1alpha3.Task) { task.Spec.StageRef = nil }},
		{"empty UID", "complete parent Stage revision", func(task *tidev1alpha3.Task) { task.Spec.StageRef.UID = "" }},
		{"invalid digest", "complete parent Stage revision", func(task *tidev1alpha3.Task) { task.Spec.StageRef.PlanDigest = "invalid" }},
		{"changed membership", "immutable membership", func(task *tidev1alpha3.Task) { task.Spec.StageRef.ChildKey = "other" }},
		{"stale Task", "resourceVersion changed", func(task *tidev1alpha3.Task) { task.ResourceVersion = "old" }},
		{"replaced Task", "task identity changed", func(task *tidev1alpha3.Task) { task.UID = "replacement" }},
		{"deleting Task", "task is deleting", func(task *tidev1alpha3.Task) { task.DeletionTimestamp = new(metav1.Now()) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, task := taskAncestryFixture(t)
			tc.change(task)
			got, err := ReadTaskAncestry(context.Background(), c, task)
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %+v, %v; want %s", got, err, tc.want)
			}
			requireObservationRace(t, err, tc.name == "stale Task")
		})
	}
}

func TestReadTaskAncestryRejectsChangedParent(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"revision", "digest", "mode", "project", "ancestor"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			c, task := taskAncestryFixture(t)
			var parent tidev1alpha3.Stage
			name := task.Spec.StageRef.Name
			if field == "ancestor" {
				name = "stage-0"
			}
			key := client.ObjectKey{Namespace: task.Namespace, Name: name}
			if err := c.Get(context.Background(), key, &parent); err != nil {
				t.Fatal(err)
			}
			switch field {
			case "revision":
				parent.Spec.Plan.Revision++
			case "digest":
				parent.Spec.Plan.Digest = strings.Repeat("b", 64)
			case "mode":
				parent.Spec.Plan.ChildMode = "stages"
			case "project", "ancestor":
				parent.Spec.ProjectRef.UID = "foreign"
			}
			if err := c.Update(context.Background(), &parent); err != nil {
				t.Fatal(err)
			}
			got, err := ReadTaskAncestry(context.Background(), c, task)
			if got != nil || err == nil {
				t.Fatalf("accepted changed %s: %+v", field, got)
			}
		})
	}
}

type failedAncestryReader struct {
	client.Reader
	cause error
}

func (r failedAncestryReader) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return r.cause
}

func TestReadTaskAncestryPropagatesReadFailure(t *testing.T) {
	t.Parallel()
	c, task := taskAncestryFixture(t)
	cause := errors.New("API unavailable")
	for _, existing := range []bool{true, false} {
		proposed := task.DeepCopy()
		if !existing {
			proposed.UID = ""
		}
		got, err := ReadTaskAncestry(context.Background(), failedAncestryReader{Reader: c, cause: cause}, proposed)
		if got != nil || !errors.Is(err, cause) {
			t.Fatalf("read failure lost or partial ancestry returned: %+v %v", got, err)
		}
	}
}

// A completed rescope moves the parent past the Task's revision and keeps the
// sealed predecessor in history. A Stage repair keeps no such record, but it
// replaces a revision only once every Task in it is accepted, so a newer sealed
// revision proves the same. The Task is retained history: its reads park
// instead of failing, so error backoff never silences the reconciler. A moved
// revision without that sealed record still fails closed.
func TestReadTaskAncestryParksSupersededRevision(t *testing.T) {
	t.Parallel()
	for _, record := range []string{"superseded", "repaired", "unsealed", "other digest", "absent", "repair not sealed", "admitted revision unchanged"} {
		t.Run(record, func(t *testing.T) {
			t.Parallel()
			c, task := taskAncestryFixture(t)
			var parent tidev1alpha3.Stage
			if err := c.Get(context.Background(), client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
				t.Fatal(err)
			}
			from := tidev1alpha3.StageRevisionKey{Revision: task.Spec.StageRef.Revision, PlanDigest: task.Spec.StageRef.PlanDigest}
			prior := tidev1alpha3.SupersededStageRevision{
				Request:   tidev1alpha3.StageRescope{RequestID: "drain", From: from, ToRevision: from.Revision + 1, Mode: "drain"},
				Admission: tidev1alpha3.StageAdmissionRecord{Key: from, Seal: strings.Repeat("c", 64), AdmittedAt: new(metav1.Now())},
			}
			switch record {
			case "unsealed":
				prior.Admission.Seal = ""
			case "other digest":
				prior.Admission.Key.PlanDigest = strings.Repeat("d", 64)
				prior.Request.From = prior.Admission.Key
			}
			if record == "superseded" || record == "unsealed" || record == "other digest" {
				parent.Status.Superseded = []tidev1alpha3.SupersededStageRevision{prior}
			}
			parent.Spec.Plan.Revision, parent.Spec.Plan.Digest = from.Revision+1, strings.Repeat("b", 64)
			admitted := &tidev1alpha3.StageAdmissionRecord{Key: tidev1alpha3.StageRevisionKey{Revision: from.Revision + 1, PlanDigest: parent.Spec.Plan.Digest}, Seal: strings.Repeat("e", 64), AdmittedAt: new(metav1.Now())}
			switch record {
			case "repaired":
				parent.Status.AdmittedRevision = admitted
			case "repair not sealed":
				admitted.Seal = ""
				parent.Status.AdmittedRevision = admitted
			case "admitted revision unchanged":
				admitted.Key = from
				parent.Status.AdmittedRevision = admitted
			}
			if err := c.Update(context.Background(), &parent); err != nil {
				t.Fatal(err)
			}
			got, err := ReadTaskAncestry(context.Background(), c, task)
			if got != nil || err == nil {
				t.Fatalf("superseded Task read current ancestry: %+v", got)
			}
			o, parked := OutcomeOf(err)
			if record != "superseded" && record != "repaired" {
				if parked || errors.Is(err, ErrTaskRevisionSuperseded) {
					t.Fatalf("unproven supersession became a hold: %v", err)
				}
				return
			}
			if !parked || o.After != 0 || o.Reason != "TaskRevisionSuperseded" || !errors.Is(err, ErrTaskRevisionSuperseded) {
				t.Fatalf("superseded Task must park, got %v (%+v)", err, o)
			}
		})
	}
}

// A dependent pinned to a retired Task sees a revision mismatch, the same
// hold as a pin to a superseded Stage, never the Task's own parked outcome.
func TestAcceptedTaskPrerequisiteReportsSupersededRevision(t *testing.T) {
	t.Parallel()
	c, task := taskAncestryFixture(t)
	var parent tidev1alpha3.Stage
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
		t.Fatal(err)
	}
	from := tidev1alpha3.StageRevisionKey{Revision: task.Spec.StageRef.Revision, PlanDigest: task.Spec.StageRef.PlanDigest}
	parent.Status.Superseded = []tidev1alpha3.SupersededStageRevision{{
		Request:   tidev1alpha3.StageRescope{RequestID: "cull", From: from, ToRevision: from.Revision + 1, Mode: "cull"},
		Admission: tidev1alpha3.StageAdmissionRecord{Key: from, Seal: strings.Repeat("c", 64), AdmittedAt: new(metav1.Now())},
	}}
	parent.Spec.Plan.Revision, parent.Spec.Plan.Digest = from.Revision+1, strings.Repeat("b", 64)
	if err := c.Update(context.Background(), &parent); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	pin := tidev1alpha3.StagePrerequisite{Target: tidev1alpha3.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Revision: from.Revision, Evidence: evidenceAccepted}
	_, _, err = ReadAcceptedPrerequisite(context.Background(), c, repo, task.Namespace, *task.Spec.ProjectRef, pin)
	if o, ok := OutcomeOf(err); !ok || o.Reason != "PrerequisiteRevisionChanged" || errors.Is(err, ErrTaskRevisionSuperseded) {
		t.Fatalf("dependent of a superseded Task got %v", err)
	}
}
