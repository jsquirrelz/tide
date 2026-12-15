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
	"strconv"
	"strings"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// readCompletedReceipt binds production reads to a freshly fetched original
// Job. In-process readers keep their existing explicit test/filesystem seam.
func readCompletedReceipt(ctx context.Context, reader client.Reader, env podjob.EnvelopeReader, projectUID string, source client.Object, job *batchv1.Job) (dispatch.EnvelopeOut, error) {
	return readBoundReceipt(ctx, reader, env, projectUID, source, job, false)
}

func readCompletedVerifierReceipt(ctx context.Context, reader client.Reader, env podjob.EnvelopeReader, projectUID string, source client.Object, job *batchv1.Job) (dispatch.EnvelopeOut, error) {
	return readBoundReceipt(ctx, reader, env, projectUID, source, job, true)
}

func readBoundReceipt(ctx context.Context, reader client.Reader, env podjob.EnvelopeReader, projectUID string, source client.Object, job *batchv1.Job, verifier bool) (dispatch.EnvelopeOut, error) {
	bound, ok := env.(podjob.CompletedEnvelopeReader)
	if !ok {
		if verifier {
			return readVerifierEnvelope(ctx, env, projectUID, string(source.GetUID()))
		}
		return env.ReadOut(ctx, projectUID, string(source.GetUID()))
	}
	fail := func(err error) (dispatch.EnvelopeOut, error) {
		return dispatch.EnvelopeOut{}, fmt.Errorf("%w: original completion Job: %w", podjob.ErrEnvelopeReadUnavailable, err)
	}
	// Authoritative absence is terminal, not retryable: a nil Job means the
	// caller is on its designed no-Job completion path (planner Job TTL-GC'd
	// before completion handling, stub hierarchy, adopted/imported level), and
	// a NotFound from the uncached completion reader means the Job is deleted.
	// No retry can ever re-bind the receipt — the caller's no-receipt fallback
	// (children-based succession / synthesized missing-usage settlement) must
	// fire instead of wedging the level behind exponential backoff.
	gone := func(err error) (dispatch.EnvelopeOut, error) {
		return dispatch.EnvelopeOut{}, fmt.Errorf("%w: %w", podjob.ErrCompletionJobGone, err)
	}
	if reader == nil || source.GetUID() == "" || projectUID == "" {
		return fail(fmt.Errorf("missing dispatch identity"))
	}
	if job == nil || job.UID == "" {
		return gone(fmt.Errorf("no original completion Job was observed"))
	}
	kind, attempt, err := completionSourceIdentity(source)
	if err != nil {
		return fail(err)
	}
	current := &batchv1.Job{}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(job), current); err != nil {
		if apierrors.IsNotFound(err) {
			return gone(err)
		}
		return fail(err)
	}
	role := "planner"
	name := podjob.PlannerJobName(strings.ToLower(kind), string(source.GetUID()), attempt)
	if kind == "Task" {
		role = "executor"
		name = podjob.JobName(source.GetUID(), attempt)
	}
	if verifier {
		role = "verifier"
		name = podjob.VerifierJobName(strings.ToLower(kind), string(source.GetUID()), attempt)
	}
	ref := metav1.GetControllerOf(current)
	if current.UID != job.UID || current.Name != name || current.Namespace != source.GetNamespace() ||
		current.Labels["tideproject.k8s/task-uid"] != string(source.GetUID()) || current.Labels["tideproject.k8s/project-uid"] != projectUID ||
		current.Labels["tideproject.k8s/attempt"] != strconv.Itoa(attempt) || current.Labels["tideproject.k8s/role"] != role ||
		ref == nil || ref.APIVersion != tide.GroupVersion.String() || ref.Kind != kind || ref.UID != source.GetUID() || ref.Name != source.GetName() {
		return fail(fmt.Errorf("source, Project, attempt or ownership mismatch"))
	}
	return bound.ReadCompletedOut(ctx, current)
}

func completionSourceIdentity(source client.Object) (string, int, error) {
	switch v := source.(type) {
	case *tide.Project:
		return "Project", 1, nil
	case *tide.Milestone:
		return "Milestone", 1, nil
	case *tide.Phase:
		return "Phase", 1, nil
	case *tide.Plan:
		return "Plan", int(v.Status.LoopStatus.Iteration) + 1, nil
	case *tide.Task:
		return "Task", v.Status.Attempt, nil
	default:
		return "", 0, fmt.Errorf("unsupported completion source %T", source)
	}
}

func completionAPIReader(reader client.Reader, fallback client.Reader) client.Reader {
	if reader != nil {
		return reader
	}
	return fallback
}
