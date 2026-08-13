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

// push_job_collision_test.go — Phase 64.1 D-01 RED-first regression for the
// tide-push Job-name collision
// (.planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-usage-live-proof.md
// "LEG 3 root cause"): triggerArtifactPush and triggerBoundaryPush both
// computed the identical deterministic name fmt.Sprintf("tide-push-%s",
// project.UID) and each treated "a Job by this name exists" as "my work is
// covered." triggerArtifactPush's Job never carries --integrate-task-branches,
// so when it wins the create race, triggerBoundaryPush's own existence Get
// finds that Job, returns nil, and silently never dispatches its own Job —
// the run branch is pushed missing every Succeeded Task's approved commits
// while BoundaryPushed=True reports success. Observed live on 2026-08-13
// (Phase 64 conformance lap attempt 1): a verifier-APPROVED conform.go was
// absent from the pushed run branch.
//
// TestPushJobCollision_BoundaryPushNotStarvedByInFlightArtifactPush is RED at
// HEAD — it reproduces the starvation deterministically (artifact push called
// first, wins the create race; boundary push called second) and fails because
// triggerBoundaryPush returns nil having created no Job of its own.
// TestPushJobCollision_ArtifactPushDefersToInFlightBoundaryPush is also RED
// at HEAD: triggerArtifactPush has no D-02 busy-gate, so it single-flight
// no-ops (nil, no error) against a pre-existing boundary Job instead of
// returning errGitWriterBusy.
// TestPushJobCollision_DistinctDeterministicNames pins the two naming
// helpers landed by Plan 64.1-01 (push_helpers.go) — already GREEN, since
// nothing in this phase's production code calls artifactPushJobName yet.
// TestPushJobCollision_ArtifactPushStillSingleFlightsWithinItsOwnClass is not
// required to pass at this task (Plan 01) — it references
// artifactPushJobName, which no production code populates until Plan 02
// Task 2 flips triggerArtifactPush onto it.
//
// Fake-client style, no envtest: per RESEARCH Pitfall 4, the fake client is
// sequential, so CALL ORDER is the deterministic force for this race — no
// client-interception machinery is needed or used here.
package controller

import (
	"context"
	"errors"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// TestPushJobCollision_BoundaryPushNotStarvedByInFlightArtifactPush is THE
// regression. An artifact-stage push wins the create race first; the
// boundary push trigger runs second and must never silently report success
// having integrated nothing.
func TestPushJobCollision_BoundaryPushNotStarvedByInFlightArtifactPush(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := artifactTestProject()
	succeeded := taskCR("t-succeeded", "uid-succeeded-task", tideprojectv1alpha3.LevelPhaseSucceeded, true)
	succeeded.Labels = map[string]string{owner.LabelProject: project.Name}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, milestone("m-alpha", "uid-ma", "Succeeded"), succeeded).
		Build()

	// The artifact-stage push wins the create race first.
	if err := triggerArtifactPush(context.Background(), c, s, project, "milestone", "tide-push:latest", defaultSharedPVCName, ProviderDefaults{}); err != nil {
		t.Fatalf("triggerArtifactPush (winning the race): %v", err)
	}

	parent := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "m-parent"}}
	boundaryErr := triggerBoundaryPush(context.Background(), c, s, parent, project, "milestone",
		"tide-push:latest", defaultSharedPVCName, ProviderDefaults{})

	var boundaryJob batchv1.Job
	getBoundaryErr := c.Get(context.Background(),
		types.NamespacedName{Name: boundaryPushJobName(project.UID), Namespace: project.Namespace}, &boundaryJob)
	boundaryJobExists := getBoundaryErr == nil

	// What must NEVER happen: nil error with no boundary Job created — an
	// artifact-only push winning the race must never make the boundary push
	// silently no-op. This is the exact starvation incident
	// (64-usage-live-proof.md "LEG 3 root cause"): BoundaryPushed=True
	// reported success while the run branch never received the approved
	// task's commits.
	if boundaryErr == nil && !boundaryJobExists {
		t.Fatalf("triggerBoundaryPush returned nil error with NO boundary Job created after an artifact-only push won the create race — an artifact-only push must never make the boundary push silently no-op (the live incident this test pins)")
	}
	if boundaryErr != nil && !errors.Is(boundaryErr, errGitWriterBusy) {
		t.Fatalf("triggerBoundaryPush returned an unexpected error: %v (want either nil with a created Job, or errGitWriterBusy)", boundaryErr)
	}

	if boundaryJobExists {
		args := strings.Join(boundaryJob.Spec.Template.Spec.Containers[0].Args, " ")
		wantBranch := pkggit.TaskBranchName("uid-succeeded-task")
		if !strings.Contains(args, "--integrate-task-branches="+wantBranch) {
			t.Errorf("boundary Job args missing the Succeeded Task's branch %q; got: %s", wantBranch, args)
		}
	}

	// The artifact-stage Job must exist under its own name and must never
	// carry --integrate-task-branches — it is a different push class.
	var artifactJob batchv1.Job
	if err := c.Get(context.Background(),
		types.NamespacedName{Name: artifactPushJobName(project.UID), Namespace: project.Namespace}, &artifactJob); err != nil {
		t.Errorf("expected the artifact-class push Job at artifactPushJobName(project.UID) to exist: %v", err)
	} else if len(artifactJob.Spec.Template.Spec.Containers) > 0 {
		artifactArgs := strings.Join(artifactJob.Spec.Template.Spec.Containers[0].Args, " ")
		if strings.Contains(artifactArgs, "--integrate-task-branches") {
			t.Errorf("artifact-class push Job must never carry --integrate-task-branches; got args: %s", artifactArgs)
		}
	}
}

// TestPushJobCollision_ArtifactPushDefersToInFlightBoundaryPush seeds a
// non-terminal boundary-purpose Job first; triggerArtifactPush must defer
// with errGitWriterBusy and create nothing of its own, rather than racing a
// second writer onto the run branch.
func TestPushJobCollision_ArtifactPushDefersToInFlightBoundaryPush(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := artifactTestProject()
	boundaryJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      boundaryPushJobName(project.UID),
			Namespace: project.Namespace,
			Labels: map[string]string{
				gitWriterRoleLabelKey: gitWriterRoleLabelValue,
				owner.LabelProject:    project.Name,
			},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, milestone("m-alpha", "uid-ma", "Succeeded"), boundaryJob).
		Build()

	err := triggerArtifactPush(context.Background(), c, s, project, "milestone", "tide-push:latest", defaultSharedPVCName, ProviderDefaults{})
	if !errors.Is(err, errGitWriterBusy) {
		t.Fatalf("triggerArtifactPush while a boundary push is in flight = %v, want errGitWriterBusy", err)
	}

	var artifactJob batchv1.Job
	getErr := c.Get(context.Background(),
		types.NamespacedName{Name: artifactPushJobName(project.UID), Namespace: project.Namespace}, &artifactJob)
	if getErr == nil {
		t.Errorf("artifact push must not create its own Job while a boundary push is in flight; found: %+v", artifactJob.Name)
	}
}

// TestPushJobCollision_DistinctDeterministicNames pins the name-namespace
// split (Plan 64.1-01's push_helpers.go helpers) so a future edit cannot
// quietly re-merge the two push classes onto one name.
func TestPushJobCollision_DistinctDeterministicNames(t *testing.T) {
	uid := types.UID("proj-uid")

	gotArtifact := artifactPushJobName(uid)
	wantArtifact := "tide-push-artifact-proj-uid"
	if gotArtifact != wantArtifact {
		t.Errorf("artifactPushJobName(%q) = %q, want %q", uid, gotArtifact, wantArtifact)
	}

	gotBoundary := boundaryPushJobName(uid)
	wantBoundary := "tide-push-proj-uid"
	if gotBoundary != wantBoundary {
		t.Errorf("boundaryPushJobName(%q) = %q, want %q", uid, gotBoundary, wantBoundary)
	}

	if gotArtifact == gotBoundary {
		t.Fatalf("artifactPushJobName and boundaryPushJobName must never collide; both resolved to %q", gotArtifact)
	}
}

// TestPushJobCollision_ArtifactPushStillSingleFlightsWithinItsOwnClass proves
// the name split does not cost the within-class single-flight: a pre-existing
// artifact-class Job (no git-writer labels, so the D-02 gate never fires)
// must be left untouched by a second triggerArtifactPush call.
func TestPushJobCollision_ArtifactPushStillSingleFlightsWithinItsOwnClass(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := artifactTestProject()
	existing := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: artifactPushJobName(project.UID), Namespace: project.Namespace},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, milestone("m-alpha", "uid-ma", "Succeeded"), existing).
		Build()

	if err := triggerArtifactPush(context.Background(), c, s, project, "milestone", "tide-push:latest", defaultSharedPVCName, ProviderDefaults{}); err != nil {
		t.Fatalf("triggerArtifactPush (single-flight within artifact class): %v", err)
	}

	var job batchv1.Job
	if err := c.Get(context.Background(),
		types.NamespacedName{Name: artifactPushJobName(project.UID), Namespace: project.Namespace}, &job); err != nil {
		t.Fatalf("get pre-existing artifact-class job: %v", err)
	}
	if len(job.Spec.Template.Spec.Containers) != 0 {
		t.Errorf("single-flight within the artifact class must not overwrite the in-flight Job; containers=%d", len(job.Spec.Template.Spec.Containers))
	}
}
