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

// Plan 62-04 Task 2 — RED-first regression coverage for killSubtreeJobs: the
// two ways an over-broad Job-delete filter silently destroys unrelated work
// (sibling-Job-survives, completed-Job-survives), plus NotFound tolerance,
// List-error surfacing, idempotency, and the full runCullCascade pipeline
// killing a planner Job owned by a culled Phase (not only Task Jobs).
package controller

import (
	"context"
	"errors"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// newCullJob builds a Job carrying a controller OwnerReference to
// (ownerKind, ownerUID) and the owner.LabelProject label killSubtreeJobs
// filters on. active sets Status.Active (0 = completed, >0 = in-flight).
func newCullJob(name string, ownerUID types.UID, ownerKind string, active int32) *batchv1.Job {
	trueVal := true
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: "proj"},
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "tideproject.k8s/v1alpha3",
					Kind:       ownerKind,
					Name:       "owner-of-" + name,
					UID:        ownerUID,
					Controller: &trueVal,
				},
			},
		},
		Status: batchv1.JobStatus{Active: active},
	}
}

// TestCullCascade_KillSubtreeJobs_SiblingJobSurvives: a Job belonging to a
// sibling Task outside the culled set is NOT deleted — an over-broad filter
// (e.g. matching on namespace/project label alone) would destroy it.
func TestCullCascade_KillSubtreeJobs_SiblingJobSurvives(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledTaskUID := types.UID("uid-culled-task")
	siblingTaskUID := types.UID("uid-sibling-task")

	culledJob := newCullJob("job-culled", culledTaskUID, "Task", 1)
	siblingJob := newCullJob("job-sibling", siblingTaskUID, "Task", 1)

	c := newCullFakeClient(t, project, culledJob, siblingJob)

	killed, err := killSubtreeJobs(ctx, c, project, map[types.UID]struct{}{culledTaskUID: {}})
	if err != nil {
		t.Fatalf("killSubtreeJobs: %v", err)
	}
	if len(killed) != 1 || killed[0] != "job-culled" {
		t.Errorf("killed = %v; want exactly [job-culled]", killed)
	}

	var gotSibling batchv1.Job
	if err := c.Get(ctx, client.ObjectKeyFromObject(siblingJob), &gotSibling); err != nil {
		t.Fatalf("sibling Job was deleted; want survives: %v", err)
	}

	var gotCulled batchv1.Job
	if err := c.Get(ctx, client.ObjectKeyFromObject(culledJob), &gotCulled); !apierrors.IsNotFound(err) {
		t.Errorf("culled Job still exists (err=%v); want deleted", err)
	}
}

// withJobCondition stamps a True Job condition (batchv1.JobComplete or
// batchv1.JobFailed) — what a genuinely terminal Job carries, and what
// killSubtreeJobs's filter reads since WR-01. Status.Active == 0 alone is
// NOT terminal: a just-created Job has Active == 0 too.
func withJobCondition(job *batchv1.Job, condType batchv1.JobConditionType) *batchv1.Job {
	job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{
		Type:   condType,
		Status: corev1.ConditionTrue,
	})
	return job
}

// TestCullCascade_KillSubtreeJobs_CompletedJobSurvives: a Job already
// completed (a True JobComplete condition) is left alone even though its
// owner is in the culled set — deleting it would destroy completion evidence
// the roll-up still needs.
func TestCullCascade_KillSubtreeJobs_CompletedJobSurvives(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledTaskUID := types.UID("uid-culled-task")

	completedJob := withJobCondition(newCullJob("job-completed", culledTaskUID, "Task", 0), batchv1.JobComplete)

	c := newCullFakeClient(t, project, completedJob)

	killed, err := killSubtreeJobs(ctx, c, project, map[types.UID]struct{}{culledTaskUID: {}})
	if err != nil {
		t.Fatalf("killSubtreeJobs: %v", err)
	}
	if len(killed) != 0 {
		t.Errorf("killed = %v; want empty — a completed Job must survive", killed)
	}

	var got batchv1.Job
	if err := c.Get(ctx, client.ObjectKeyFromObject(completedJob), &got); err != nil {
		t.Fatalf("completed Job was deleted; want survives: %v", err)
	}
}

// TestCullCascade_KillSubtreeJobs_FailedJobSurvives: the other terminal
// condition. A Failed Job's evidence is just as load-bearing as a Complete
// one's, and it holds no running Pod to kill.
func TestCullCascade_KillSubtreeJobs_FailedJobSurvives(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledTaskUID := types.UID("uid-culled-task")

	failedJob := withJobCondition(newCullJob("job-failed", culledTaskUID, "Task", 0), batchv1.JobFailed)

	c := newCullFakeClient(t, project, failedJob)

	killed, err := killSubtreeJobs(ctx, c, project, map[types.UID]struct{}{culledTaskUID: {}})
	if err != nil {
		t.Fatalf("killSubtreeJobs: %v", err)
	}
	if len(killed) != 0 {
		t.Errorf("killed = %v; want empty — a Failed Job must survive", killed)
	}
}

// TestCullCascade_KillSubtreeJobs_NotYetScheduledJobIsKilled is WR-01's
// regression lock. The old filter was `job.Status.Active > 0`, which
// conflates "completed" with "not yet started": a dispatch Job created
// moments before the cascade (the Job controller has not created its Pod
// yet) — or a suspended Job — carries Active == 0 with no terminal
// condition, so it survived the cull AND then ran to completion. A culled
// or rescoped subtree could still burn one full executor/planner session
// exactly when the operator had just declared the work dead.
func TestCullCascade_KillSubtreeJobs_NotYetScheduledJobIsKilled(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledTaskUID := types.UID("uid-culled-task")

	// Created moments ago: no Pod yet, no terminal condition.
	freshJob := newCullJob("job-just-created", culledTaskUID, "Task", 0)
	// Suspended: also Active == 0, also not terminal, also will run later.
	suspended := newCullJob("job-suspended", culledTaskUID, "Task", 0)
	suspendTrue := true
	suspended.Spec.Suspend = &suspendTrue

	c := newCullFakeClient(t, project, freshJob, suspended)

	killed, err := killSubtreeJobs(ctx, c, project, map[types.UID]struct{}{culledTaskUID: {}})
	if err != nil {
		t.Fatalf("killSubtreeJobs: %v", err)
	}
	if len(killed) != 2 {
		t.Errorf("killed = %v; want both the just-created and the suspended Job — Active==0 is not evidence of completion", killed)
	}
	for _, job := range []*batchv1.Job{freshJob, suspended} {
		var got batchv1.Job
		if gErr := c.Get(ctx, client.ObjectKeyFromObject(job), &got); !apierrors.IsNotFound(gErr) {
			t.Errorf("%s still exists (err=%v); want deleted before it can start spending", job.Name, gErr)
		}
	}
}

// TestCullCascade_KillSubtreeJobs_PlannerJobOwnedByCulledPhase: a planner
// Job (owned by the level CR, not a Task) under a culled Phase is killed
// too — the culled node UID set spans Tasks AND Milestone/Phase/Plan CRs.
func TestCullCascade_KillSubtreeJobs_PlannerJobOwnedByCulledPhase(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledPhaseUID := types.UID("uid-culled-phase")

	plannerJob := newCullJob("tide-phase-culled-1", culledPhaseUID, "Phase", 1)

	c := newCullFakeClient(t, project, plannerJob)

	killed, err := killSubtreeJobs(ctx, c, project, map[types.UID]struct{}{culledPhaseUID: {}})
	if err != nil {
		t.Fatalf("killSubtreeJobs: %v", err)
	}
	if len(killed) != 1 || killed[0] != "tide-phase-culled-1" {
		t.Errorf("killed = %v; want exactly [tide-phase-culled-1]", killed)
	}
}

// TestCullCascade_KillSubtreeJobs_NotFoundTolerated: a Job that vanishes
// between List and Delete (NotFound) does not fail the cascade.
func TestCullCascade_KillSubtreeJobs_NotFoundTolerated(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledTaskUID := types.UID("uid-culled-task")
	job := newCullJob("job-vanishing", culledTaskUID, "Task", 1)

	s := fakeSchemeWithAll(t)
	fakeC := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, job).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(_ context.Context, _ client.WithWatch, obj client.Object, _ ...client.DeleteOption) error {
				return apierrors.NewNotFound(batchv1.Resource("jobs"), obj.GetName())
			},
		}).
		Build()

	killed, err := killSubtreeJobs(ctx, fakeC, project, map[types.UID]struct{}{culledTaskUID: {}})
	if err != nil {
		t.Fatalf("killSubtreeJobs: %v; want nil — NotFound must not fail the cascade", err)
	}
	if len(killed) != 1 {
		t.Errorf("killed = %v; want [job-vanishing] recorded even though Delete raced to NotFound", killed)
	}
}

// TestCullCascade_KillSubtreeJobs_ListErrorSurfaced: a List error is
// surfaced, never silently swallowed (the WR-06 lesson).
func TestCullCascade_KillSubtreeJobs_ListErrorSurfaced(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")

	s := fakeSchemeWithAll(t)
	wantErr := errors.New("simulated list failure")
	fakeC := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*batchv1.JobList); ok {
					return wantErr
				}
				return cl.List(ctx, list, opts...)
			},
		}).
		Build()

	_, err := killSubtreeJobs(ctx, fakeC, project, map[types.UID]struct{}{types.UID("uid-x"): {}})
	if err == nil {
		t.Fatal("expected the List error to be surfaced; got nil")
	}
	if !strings.Contains(err.Error(), "list jobs") {
		t.Errorf("expected a wrapped 'list jobs' error; got %v", err)
	}
}

// TestCullCascade_KillSubtreeJobs_IdempotentSecondPass: a second pass over
// an already-killed subtree deletes nothing and reports zero.
func TestCullCascade_KillSubtreeJobs_IdempotentSecondPass(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	culledTaskUID := types.UID("uid-culled-task")
	job := newCullJob("job-culled", culledTaskUID, "Task", 1)

	c := newCullFakeClient(t, project, job)
	culledUIDs := map[types.UID]struct{}{culledTaskUID: {}}

	first, err := killSubtreeJobs(ctx, c, project, culledUIDs)
	if err != nil {
		t.Fatalf("first killSubtreeJobs: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first pass killed = %v; want exactly 1", first)
	}

	second, err := killSubtreeJobs(ctx, c, project, culledUIDs)
	if err != nil {
		t.Fatalf("second killSubtreeJobs: %v", err)
	}
	if len(second) != 0 {
		t.Errorf("second pass over an already-killed subtree killed %v; want zero (idempotent)", second)
	}
}

// TestCullCascade_KillsInFlightJobsAcrossFullCascade proves the full
// runCullCascade pipeline (not just the killSubtreeJobs unit) kills a
// dependent Task's Job AND a planner Job owned by the seed Phase itself,
// while a sibling Task's Job survives untouched.
func TestCullCascade_KillsInFlightJobsAcrossFullCascade(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	otherPhase := newCullPhase("other-phase", "ms")
	otherPlan := newCullPlan("other-plan", "other-phase")
	dependentTask := newCullTask("task-dependent", "other-plan", "task-seed")
	siblingTask := newCullTask("task-sibling", "other-plan")

	taskJob := newCullJob("job-task-dependent", dependentTask.UID, "Task", 1)
	siblingJob := newCullJob("job-task-sibling", siblingTask.UID, "Task", 1)
	plannerJob := newCullJob("job-planner-seed-phase", seedPhase.UID, "Phase", 1)

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, otherPhase, otherPlan,
		dependentTask, siblingTask, taskJob, siblingJob, plannerJob)

	result, err := runCullCascade(ctx, c, project, cullCascadeOpts{})
	if err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	wantKilled := map[string]bool{"job-task-dependent": true, "job-planner-seed-phase": true}
	if len(result.KilledJobs) != len(wantKilled) {
		t.Errorf("KilledJobs = %v; want exactly %v", result.KilledJobs, wantKilled)
	}
	for _, name := range result.KilledJobs {
		if !wantKilled[name] {
			t.Errorf("unexpected Job killed: %s", name)
		}
	}

	var gotSiblingJob batchv1.Job
	if err := c.Get(ctx, client.ObjectKeyFromObject(siblingJob), &gotSiblingJob); err != nil {
		t.Fatalf("sibling Job was deleted; want survives: %v", err)
	}
}
