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
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// retainJobAcknowledgements copies an existing durable source acknowledgement
// onto its original Jobs before the source marker can be replaced. A failed or
// uncertain write keeps settlement pending; retrying never increments spend.
// Each Job retains one bounded proof, fenced by its resourceVersion and UID.
func retainJobAcknowledgements(ctx context.Context, c client.Client, reader client.Reader, project *tidev1.Project, source client.Object, lane, dispatchID string) error {
	if dispatchID == "" {
		return nil
	}
	kind, marker, _, err := settlementSource(source, lane)
	if err != nil {
		return err
	}
	if *marker != dispatchID {
		return fmt.Errorf("budget: cannot retain unacknowledged source dispatch")
	}
	var jobs batchv1.JobList
	if err := reader.List(ctx, &jobs, client.InNamespace(project.Namespace)); err != nil {
		return err
	}
	for i := range jobs.Items {
		job := &jobs.Items[i]
		ref := metav1.GetControllerOf(job)
		if ref == nil || ref.UID != source.GetUID() || ref.Name != source.GetName() || ref.Kind != kind || job.Labels[projectUIDLabel] != string(project.UID) {
			continue
		}
		role := job.Labels["tideproject.k8s/role"]
		if role != "planner" && role != "executor" && role != "verifier" {
			continue
		}
		o, jobLane, err := obligationIdentity(job)
		if err != nil {
			return err
		}
		if jobLane != lane {
			continue
		}
		filter := jobLane == reduceLane
		id := o.DispatchID
		if filter && id == "" {
			task, ok := source.(*tidev1.Task)
			if !ok || task.Status.Attempt != 0 {
				return fmt.Errorf("budget: historical reduce dispatch is not pinned")
			}
			id = ReduceDispatchID(task)
		}
		if id != dispatchID {
			continue
		}
		if err := validateReceiptJobAcknowledgement(ctx, reader, job, source, project, o); err != nil {
			return err
		}
		if !terminalObligationJob(job) {
			return fmt.Errorf("budget: cannot acknowledge nonterminal Job %s", job.Name)
		}

		ack := jobAcknowledgement(job, id)
		if ack == "" {
			return fmt.Errorf("budget: cannot acknowledge Job without identity")
		}
		if retained := job.Annotations[usageAcknowledgementAnnotation]; retained != "" {
			if retained != ack {
				return fmt.Errorf("budget: invalid retained Job acknowledgement")
			}
			continue
		}
		patch := client.MergeFromWithOptions(job.DeepCopy(), client.MergeFromWithOptimisticLock{})
		if job.Annotations == nil {
			job.Annotations = make(map[string]string)
		}
		job.Annotations[usageAcknowledgementAnnotation] = ack
		if filter {
			job.Annotations[ReduceDispatchAnnotation] = id
		}
		if err := c.Patch(ctx, job, patch); err != nil {
			return err
		}
	}
	return nil
}

func validateReceiptJobAcknowledgement(ctx context.Context, reader client.Reader, job *batchv1.Job, source client.Object, project *tidev1.Project, o Obligation) error {
	if scope, ok := source.(*tidev1.Stage); ok {
		if _, _, err := classifyStageJob(job, scope, project, o, false); err != nil {
			return err
		}
	}
	if task, ok := source.(*tidev1.Task); ok && isStageTaskSettlement(task) {
		if _, _, err := classifyStageTaskJob(ctx, reader, job, task, project, o, false); err != nil {
			return err
		}
	}
	return nil
}
