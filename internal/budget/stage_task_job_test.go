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

package budget

import (
	"context"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStageTaskProspectiveJobCountsReservationBeforeCreationIntent(t *testing.T) {
	ctx := context.Background()
	c, project, task, job := newStageTaskJobFixture(t)
	project.Finalizers = []string{ProjectAccountingFinalizer}
	if err := c.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	task.Status.StageExecution.State = stageRequestedState
	task.Status.StageExecution.JobUID = ""
	task.Status.StageExecution.DispatchStartedAt = nil
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	job.UID, job.ResourceVersion = "", ""
	job.Spec.Suspend = new(true)
	for _, fault := range []string{"UID", "version", "unsuspended", "activation", "started", "completed", "estimate", "owner"} {
		t.Run(fault, func(t *testing.T) {
			candidate := job.DeepCopy()
			switch fault {
			case "UID":
				candidate.UID = "retained"
			case "version":
				candidate.ResourceVersion = "1"
			case "unsuspended":
				candidate.Spec.Suspend = new(false)
			case "activation":
				candidate.Annotations = map[string]string{"tideproject.k8s/stage-activated-job": "retained"}
			case "started":
				candidate.Status.StartTime = new(metav1.Now())
			case "completed":
				candidate.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
			case "estimate":
				candidate.Labels[reservedCostLabel] = "1"
			case "owner":
				candidate.OwnerReferences[0].UID = "replacement"
			}
			if _, err := ProjectedObligations(ctx, c, nil, candidate); err == nil {
				t.Fatal("unsafe prospective Job was accepted")
			}
		})
	}
	obligations, err := ProjectedObligations(ctx, c, nil, job)
	if err != nil || len(obligations) != 1 || obligations[0].Cents != 250 || obligations[0].ProjectUID != string(project.UID) {
		t.Fatalf("prospective native Job lost its protected reservation: obligations=%v err=%v", obligations, err)
	}
	// The exception applies only to a prospective unstarted suspended Job.
	// Retained Jobs still need original creation intent for recovery.
	job.UID, job.ResourceVersion = "forged-retained-job", "1"
	if _, err := OutstandingObligations(ctx, c, []batchv1.Job{*job}); err == nil {
		t.Fatal("retained Job without creation intent was accepted")
	}
}

func newStageTaskJobFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Task, *batchv1.Job) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	parent := tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}
	id := "tide-stage-task-" + strings.Repeat("b", 40)
	stamp := metav1.NewTime(time.Unix(1000, 0))
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: project.Namespace, UID: "task-uid", Finalizers: []string{StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &parent}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{ID: id, JobName: id, JobUID: "job-uid", OwnerUID: "task-uid", Parent: parent, Attempt: 1, State: "Running", RequestedAt: stamp, DispatchStartedAt: &stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: stamp}}}}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: task.Namespace, UID: "job-uid", Labels: map[string]string{projectUIDLabel: string(project.UID), taskUIDLabel: string(task.UID), reservedCostLabel: "250", "tideproject.k8s/attempt": "1", "tideproject.k8s/role": "executor"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(task, project).WithObjects(project, task, job).Build()
	return c, project, task, job
}

func TestStageTaskJobReceiptRecovery(t *testing.T) {
	ctx := context.Background()
	c, project, task, job := newStageTaskJobFixture(t)
	store := NewRecoveringReservationStore()
	for range 2 {
		if err := RederiveReservations(ctx, c, store); err != nil {
			t.Fatal(err)
		}
		if store.TotalReservedForProject(project) != 250 || store.nonExecutor[job.Name] {
			t.Fatal("Task Job and receipt not counted exactly once in executor lane")
		}
	}
	if err := c.Delete(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := RederiveReservations(ctx, c, store); err != nil || store.TotalReserved() != 250 {
		t.Fatal("Job cleanup erased Task obligation", err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	task.Status.StageExecution.State = "Unknown"
	task.Status.StageExecution.Settled = true
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := RederiveReservations(ctx, c, store); err != nil || store.TotalReserved() != 0 {
		t.Fatal("settled receipt remained reserved", err)
	}
}

func TestStageTaskJobRejectsAmbiguousReceipts(t *testing.T) {
	for _, fault := range []string{"estimate", "attempt", "role", "job UID", "dispatch not started", "parent", "Project", "legacy owner", "missing protection", "active settled", "source UID", "forged acknowledgement", "missing reservation"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			c, _, task, job := newStageTaskJobFixture(t)
			switch fault {
			case "estimate":
				job.Labels[reservedCostLabel] = "249"
			case "attempt":
				job.Labels["tideproject.k8s/attempt"] = "2"
			case "role":
				job.Labels["tideproject.k8s/role"] = "verifier"
			case "job UID":
				task.Status.StageExecution.JobUID = "replacement"
			case "dispatch not started":
				task.Status.StageExecution.DispatchStartedAt = nil
			case "parent":
				task.Status.StageExecution.Parent.Revision++
			case "Project":
				task.Spec.ProjectRef.UID = "replacement"
			case "legacy owner":
				task.Spec.PlanRef = "legacy"
			case "missing protection":
				task.Finalizers = nil
			case "active settled":
				task.Status.StageExecution.Settled = true
			case "source UID":
				job.Labels[taskUIDLabel] = "replacement"
			case "forged acknowledgement":
				job.Annotations = map[string]string{usageAcknowledgementAnnotation: "forged"}
			case "missing reservation":
				task.Status.StageExecution.Reservation = nil
			}
			if err := c.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			status := task.Status.DeepCopy()
			if err := c.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			task.Status = *status
			if err := c.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			store.Reserve("prior", 7)
			if err := RederiveReservations(ctx, c, store); err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
				t.Fatalf("ambiguous Job opened recovery: %v", err)
			}
		})
	}
}

func TestStageTaskJobRecoveryBeforeBindingAndAfterAcknowledgement(t *testing.T) {
	ctx := context.Background()
	c, project, task, job := newStageTaskJobFixture(t)
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	task.Status.StageExecution.State = stageRequestedState
	task.Status.StageExecution.JobUID = ""
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(ctx, c, store); err != nil || store.TotalReservedForProject(project) != 250 {
		t.Fatal("lost binding response lost obligation", err)
	}
	// Fixture supplies completed settlement receipts. This qualifies accounting
	// reads; normal Task settlement must produce these acknowledgements later.
	task.Status.StageExecution.State = "Unknown"
	task.Status.StageExecution.JobUID = string(job.UID)
	task.Status.StageExecution.Settled = true
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: "True"}}
	if err := c.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := RederiveReservations(ctx, c, store); err != nil || store.TotalReserved() != 0 {
		t.Fatal("settled Job/receipt reserved again", err)
	}
	job.Annotations = map[string]string{usageAcknowledgementAnnotation: jobAcknowledgement(job, job.Name)}
	if err := c.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	task.Finalizers = nil
	if err := c.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := RederiveReservations(ctx, c, store); err != nil || store.TotalReserved() != 0 {
		t.Fatal("retained acknowledgement lost after source removal", err)
	}
}
