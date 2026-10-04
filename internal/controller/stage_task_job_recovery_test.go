package controller

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestStageTaskJobRecoveryIdentity(t *testing.T) {
	for _, scenario := range []string{"valid", "suspended condition", "owner", "Project", "estimate", "attempt", "active", "activation receipt", "wrong activation receipt", "started", "terminal", "deleting", "stale Task"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			_, c, task, job := stageTaskStartFixture(t)
			task.Status.StageExecution.JobUID = ""
			task.Status.StageExecution.State = stageExecutionRequested
			if err := c.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "suspended condition":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuspended, Status: corev1.ConditionTrue}}
			case "owner":
				job.OwnerReferences[0].UID = "other"
			case "Project":
				job.Labels["tideproject.k8s/project-uid"] = "other"
			case "estimate":
				job.Labels["tideproject.k8s/estimated-cost"] = "1"
			case "attempt":
				job.Labels["tideproject.k8s/attempt"] = "2"
			case "active":
				job.Spec.Suspend = new(false)
			case "activation receipt":
				job.Annotations = map[string]string{stageJobActivatedAnnotation: string(job.UID)}
			case "wrong activation receipt":
				job.Annotations = map[string]string{stageJobActivatedAnnotation: "other"}
			case "started":
				stamp := metav1.Now()
				job.Status.StartTime = &stamp
			case "terminal":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			case "deleting":
				stamp := metav1.Now()
				job.DeletionTimestamp = &stamp
			case "stale Task":
				task.ResourceVersion = "stale"
			}
			r := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: c}}
			err := r.checkStageTaskRecoveryJob(ctx, task, job)
			valid := scenario == "valid" || scenario == "suspended condition" || scenario == "active" || scenario == "activation receipt" || scenario == "started" || scenario == "terminal" || scenario == "deleting"
			if valid != (err == nil) {
				t.Fatal("Job identity recovery", scenario, err)
			}
		})
	}
}
