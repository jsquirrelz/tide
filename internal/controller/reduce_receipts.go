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
	"errors"
	"fmt"
	"strconv"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// readReduceCandidateReceipts binds production receipts to the candidate's
// original terminal Jobs and their current controlling reduce Task. Each reduce
// seat carries an individual estimate, unlike Task panels' shared estimate.
func (r *TaskReconciler) readReduceCandidateReceipts(ctx context.Context, project *tide.Project, candidate *tide.Task, seats int, tournament bool) ([]podjob.PanelSeatResult, error) {
	reader, bound := r.Deps.EnvReader.(interface {
		ReadCompletedVerifierPanelOut(context.Context, []*batchv1.Job) ([]podjob.PanelSeatResult, error)
	})
	if !bound {
		if tournament {
			return readVerifierPanelEnvelopes(ctx, r.Deps.EnvReader, string(project.UID), string(candidate.UID), seats)
		}
		out, err := readFilterVerifierEnvelope(ctx, r.Deps.EnvReader, string(project.UID), string(candidate.UID))
		if err != nil {
			return nil, err
		}
		result := podjob.PanelSeatResult{Usage: out.Usage, ReceiptUnavailable: true, Decision: dispatch.GateDecision{Verdict: dispatch.VerdictBlocked}}
		if out.Verdict != nil && out.ExitCode == 0 {
			result.Decision = *out.Verdict
			result.ReceiptUnavailable = false
		}
		return []podjob.PanelSeatResult{result}, nil
	}
	apiReader := r.Deps.CompletionReader
	if apiReader == nil {
		apiReader = r.Client
	}
	fail := func(err error) ([]podjob.PanelSeatResult, error) {
		return nil, fmt.Errorf("%w: reduce candidate %s: %w", podjob.ErrPanelSeatsUnreadable, candidate.Name, err)
	}
	if seats < 1 || candidate.Labels[owner.LabelTidepoolGroup] == "" {
		return fail(errors.New("missing reduce cohort identity"))
	}
	reduce := &tide.Task{}
	if err := apiReader.Get(ctx, client.ObjectKey{Namespace: candidate.Namespace, Name: candidate.Labels[owner.LabelTidepoolGroup]}, reduce); err != nil {
		return fail(err)
	}
	results := make([]podjob.PanelSeatResult, 0, seats)
	for i := range seats {
		name := podjob.VerifierJobName(filterVerifierJobLevel, string(candidate.UID), 1)
		if tournament {
			name = tournamentPanelSeatJobName(string(candidate.UID), i)
		}
		job := &batchv1.Job{}
		if err := apiReader.Get(ctx, client.ObjectKey{Namespace: candidate.Namespace, Name: name}, job); err != nil {
			return fail(err)
		}
		ref := metav1.GetControllerOf(job)
		if job.UID == "" || ref == nil || ref.APIVersion != tide.GroupVersion.String() || ref.Kind != "Task" || ref.Name != reduce.Name || ref.UID != reduce.UID ||
			job.Labels["tideproject.k8s/task-uid"] != string(candidate.UID) || job.Labels["tideproject.k8s/project-uid"] != string(project.UID) ||
			job.Labels["tideproject.k8s/role"] != "verifier" || job.Labels[owner.LabelFilterVerifier] != "true" || job.Labels[owner.LabelAttempt] != "1" ||
			(tournament && job.Labels[owner.LabelVerifySeat] != strconv.Itoa(i)) {
			return fail(errors.New("job does not match reduce candidate dispatch"))
		}
		if !isJobTerminal(job) {
			return nil, podjob.ErrPanelSeatsIncomplete
		}
		seat, err := reader.ReadCompletedVerifierPanelOut(ctx, []*batchv1.Job{job})
		if err != nil {
			return fail(err)
		}
		if len(seat) != 1 {
			return fail(errors.New("completed reader omitted reduce seat"))
		}
		results = append(results, seat[0])
	}
	return results, nil
}
