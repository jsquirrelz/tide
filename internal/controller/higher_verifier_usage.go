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

package controller

import (
	"context"
	"fmt"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A transport failure cannot establish missing usage. For a confirmed absent
// receipt, preserve an unknown debit from the original completed Job. A second
// error return distinguishes unavailable evidence from an unavailable API.
func readHigherVerifierCompletion(ctx context.Context, c client.Client, deps PlannerReconcilerDeps, project *tide.Project, source client.Object, job *batchv1.Job) (dispatch.EnvelopeOut, error, error) {
	if _, bound := deps.EnvReader.(podjob.CompletedEnvelopeReader); bound {
		out, err := readCompletedVerifierReceipt(ctx, completionAPIReader(deps.CompletionReader, c), deps.EnvReader, string(project.UID), source, job)
		if err == nil || retryableReceiptRead(err) {
			return out, err, err
		}
		// Authoritative absence of the original Job (nil after TTL-GC, or
		// NotFound from the uncached reader): degrade like the unbound path —
		// synthesized envelope, unknown debit — so the caller settles and
		// exhausts fail-closed instead of retrying a read that can never
		// succeed again. The stale cached Job must not supply the debit
		// (the same fence TestHigherVerifierMissingReceiptIdentity pins for
		// the unbound arm), so the synthesis runs job-less.
		usage, uErr := podjob.UnknownCompletionUsage(nil)
		if uErr != nil {
			return out, err, uErr
		}
		if plan, ok := source.(*tide.Plan); ok {
			out = synthesizeNoPlanEnvelopeOut(plan, nil)
		} else {
			out = synthesizeNoLevelVerifyEnvelopeOut(source, nil)
		}
		out.Usage = usage
		return out, err, nil
	}
	out, receiptErr := readVerifierEnvelope(ctx, deps.EnvReader, string(project.UID), string(source.GetUID()))
	if receiptErr == nil {
		return out, nil, nil
	}
	if retryableReceiptRead(receiptErr) {
		return out, receiptErr, receiptErr
	}
	var jobs []*batchv1.Job
	if job != nil {
		reader := deps.CompletionReader
		if reader == nil {
			reader = c
		}
		current := &batchv1.Job{}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(job), current); err != nil {
			return out, receiptErr, err
		}
		if current.UID != job.UID || current.Namespace != source.GetNamespace() || !isJobTerminal(current) ||
			(current.Labels["tideproject.k8s/task-uid"] != "" && current.Labels["tideproject.k8s/task-uid"] != string(source.GetUID())) ||
			(current.Labels["tideproject.k8s/project-uid"] != "" && current.Labels["tideproject.k8s/project-uid"] != string(project.UID)) {
			return out, receiptErr, fmt.Errorf("completed verifier Job identity changed; retry current completion")
		}
		job = current
		jobs = []*batchv1.Job{current}
	}
	usage, err := podjob.UnknownCompletionUsage(jobs)
	if err != nil {
		return out, receiptErr, err
	}
	if plan, ok := source.(*tide.Plan); ok {
		out = synthesizeNoPlanEnvelopeOut(plan, job)
	} else {
		out = synthesizeNoLevelVerifyEnvelopeOut(source, job)
	}
	if job != nil {
		if job.Status.CompletionTime != nil {
			out.CompletedAt = job.Status.CompletionTime.Time
		} else {
			for _, condition := range job.Status.Conditions {
				if (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) && condition.Status == "True" && !condition.LastTransitionTime.IsZero() {
					out.CompletedAt = condition.LastTransitionTime.Time
					break
				}
			}
		}
	}
	out.Usage = usage
	return out, receiptErr, nil
}
