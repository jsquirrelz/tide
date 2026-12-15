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
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const tournamentCohortAnnotation = "tideproject.k8s/tournament-cohort"
const maxTournamentCohortBytes = 64 * 1024

type tournamentCandidateIdentity struct {
	Name  string `json:"name"`
	UID   string `json:"uid"`
	Phase string `json:"phase"`
}

// One bounded evaluator cohort per reduce dispatch, separate from its eventual
// merge executor. Candidate eligibility cannot change which receipts are paid.
type tournamentCohort struct {
	SourceUID  string                        `json:"sourceUID"`
	ProjectUID string                        `json:"projectUID"`
	Attempt    int                           `json:"attempt"`
	Rung       string                        `json:"rung"`
	Seats      []dispatch.VerifyPanelSeat    `json:"seats"`
	Reduce     dispatch.VerifyPanelReduce    `json:"reduce"`
	Candidates []tournamentCandidateIdentity `json:"candidates"`
}

func (r *TaskReconciler) pinTournamentCohort(ctx context.Context, task *tide.Task, project *tide.Project, candidates []tide.Task) (*tournamentCohort, []tide.Task, error) {
	reader := completionAPIReader(r.Deps.CompletionReader, r.Client)
	fresh := &tide.Task{}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
		return nil, nil, err
	}
	if fresh.UID == "" || fresh.UID != task.UID || project.UID == "" || project.Namespace != fresh.Namespace ||
		fresh.Status.Attempt != task.Status.Attempt || fresh.Status.TournamentPanelLandedUID != task.Status.TournamentPanelLandedUID ||
		fresh.Spec.Tidepool == nil || fresh.Spec.Tidepool.Reduce == nil || fresh.Spec.Tidepool.Reduce.Strategy != reduceStrategyTournament || !reflect.DeepEqual(fresh.Spec.Tidepool, task.Spec.Tidepool) {
		return nil, nil, fmt.Errorf("tournament source identity or dispatch changed")
	}
	current, identities, err := readTournamentCohortCandidates(ctx, reader, fresh, candidates)
	if err != nil {
		return nil, nil, err
	}
	raw := fresh.Annotations[tournamentCohortAnnotation]
	if raw != "" {
		saved, err := decodeTournamentCohort(raw, fresh, project, identities)
		return saved, current, err
	}
	if err := requireUndispatchedTournament(ctx, reader, fresh); err != nil {
		return nil, nil, err
	}
	level := fresh.Spec.Tidepool.Rung
	strategy, minSuccess := tournamentPanelReduceConfig(project, level, r.Deps.TournamentDefaults)
	saved := tournamentCohort{SourceUID: string(fresh.UID), ProjectUID: string(project.UID), Attempt: fresh.Status.Attempt, Rung: level,
		Seats: r.resolveTournamentPanelSeats(project, level), Reduce: dispatch.VerifyPanelReduce{Strategy: strategy, MinSuccess: minSuccess}, Candidates: identities}
	encoded, err := json.Marshal(saved)
	if err != nil {
		return nil, nil, err
	}
	validated, err := decodeTournamentCohort(string(encoded), fresh, project, identities)
	if err != nil {
		return nil, nil, err
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if fresh.Annotations == nil {
		fresh.Annotations = map[string]string{}
	}
	fresh.Annotations[tournamentCohortAnnotation] = string(encoded)
	if err := r.Patch(ctx, fresh, patch); err != nil {
		return nil, nil, err
	}
	task.ObjectMeta = fresh.ObjectMeta
	return validated, current, nil
}

func decodeTournamentCohort(raw string, task *tide.Task, project *tide.Project, candidates []tournamentCandidateIdentity) (*tournamentCohort, error) {
	if len(raw) > maxTournamentCohortBytes {
		return nil, fmt.Errorf("tournament cohort exceeds metadata limit")
	}
	var saved tournamentCohort
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return nil, err
	}
	k := len(saved.Seats)
	if saved.SourceUID != string(task.UID) || saved.ProjectUID != string(project.UID) || saved.Attempt != task.Status.Attempt || saved.Rung != task.Spec.Tidepool.Rung ||
		!slices.Equal(saved.Candidates, candidates) || k < 1 || k > 7 || saved.Reduce.MinSuccess < 1 || saved.Reduce.MinSuccess > k ||
		(saved.Reduce.Strategy != dispatch.ReducePanelStrategyDominance && saved.Reduce.Strategy != dispatch.ReducePanelStrategyQuorum) {
		return nil, fmt.Errorf("original tournament cohort identity or configuration mismatch")
	}
	return &saved, nil
}

func readTournamentCohortCandidates(ctx context.Context, reader client.Reader, task *tide.Task, candidates []tide.Task) ([]tide.Task, []tournamentCandidateIdentity, error) {
	if len(candidates) == 0 || len(candidates) != int(task.Spec.Tidepool.N) {
		return nil, nil, fmt.Errorf("tournament candidate cohort is incomplete")
	}
	current := make([]tide.Task, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for i := range candidates {
		candidate := &candidates[i]
		if candidate.Namespace != task.Namespace || candidate.UID == "" || seen[candidate.Name] {
			return nil, nil, fmt.Errorf("ambiguous tournament candidate identity")
		}
		seen[candidate.Name] = true
		if err := reader.Get(ctx, client.ObjectKeyFromObject(candidate), &current[i]); err != nil {
			return nil, nil, err
		}
		if current[i].UID != candidate.UID || current[i].Labels[owner.LabelTidepoolGroup] != task.Name {
			return nil, nil, fmt.Errorf("tournament candidate identity changed")
		}
		switch current[i].Status.Phase {
		case tide.LevelPhaseSucceeded, tide.LevelPhaseFailed, tide.LevelPhaseCulled:
		default:
			return nil, nil, fmt.Errorf("tournament candidate is not terminal")
		}
	}
	slices.SortFunc(current, func(a, b tide.Task) int { return strings.Compare(a.Name, b.Name) })
	identities := make([]tournamentCandidateIdentity, len(current))
	for i := range current {
		identities[i] = tournamentCandidateIdentity{Name: current[i].Name, UID: string(current[i].UID), Phase: current[i].Status.Phase}
	}
	return current, identities, nil
}

func requireUndispatchedTournament(ctx context.Context, reader client.Reader, task *tide.Task) error {
	var jobs batchv1.JobList
	if err := reader.List(ctx, &jobs, client.InNamespace(task.Namespace)); err != nil {
		return err
	}
	for i := range jobs.Items {
		job := &jobs.Items[i]
		ref := metav1.GetControllerOf(job)
		if ref != nil && ref.UID == task.UID && job.Labels["tideproject.k8s/role"] == "verifier" {
			return fmt.Errorf("existing tournament Jobs have no original cohort checkpoint")
		}
	}
	return nil
}
