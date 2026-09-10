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

// RED-first regression for the task-dispatch attempt-count race diagnosed in
// .planning/debug/task-dispatch-attempt-race-57-15-relap.md: a routine
// post-Job-creation status-patch Conflict (createDispatchJob step 12)
// requeues into prepareDispatch, which re-derives the attempt number from a
// fresh Job List and over-counts the Job the SAME dispatch just created —
// tripping maxAttemptsPerTask and permanently stamping a live (here,
// ultimately successful) dispatch Failed/ExceededAttempts.
//
// Tests A-C reproduce the incident and are RED at HEAD (before
// resolveDispatchAttempt exists); Test D pins the genuinely-exhausted
// contract that MUST stay green throughout.
package controller

import (
	"context"
	"errors"
	"fmt"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ---------- fixture helpers ----------

// newRaceTask builds a bare Task fixture. Status.Attempt is seeded separately
// via seedTaskAttempt (mirrors the real commit path: createDispatchJob step
// 10 commits Status.Attempt under an optimistic lock before Job Create).
func newRaceTask(uid types.UID, name string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       uid,
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
		},
	}
}

func newRaceProject(name string, maxAttempts int32) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", MaxAttemptsPerTask: maxAttempts},
	}
}

// newRaceJob builds a Job named per podjob.JobName's deterministic contract,
// carrying the same task-uid/attempt labels BuildJobSpec stamps on a real
// executor Job — the exact labels nextAttempt Lists on. Pass conditions to
// simulate a terminal (Complete/Failed) Job; omit for a live, still-running Job.
func newRaceJob(taskUID types.UID, attempt int, conditions ...batchv1.JobCondition) *batchv1.Job {
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      podjob.JobName(taskUID, attempt),
			Namespace: "default",
			Labels: map[string]string{
				"tideproject.k8s/task-uid": string(taskUID),
				"tideproject.k8s/attempt":  fmt.Sprintf("%d", attempt),
			},
		},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "main", Image: "busybox"}},
				},
			},
		},
	}
	if len(conditions) > 0 {
		job.Status.Conditions = conditions
	}
	return job
}

// newRaceReconcilerDeps returns the standard dep wiring shared by
// TestPrepareDispatch_AttemptIncrement/ExceedMaxAttempts.
func newRaceReconcilerDeps() TaskReconcilerDeps {
	return TaskReconcilerDeps{
		Budget:         budget.NewStore(),
		Defaults:       budget.Limits{RequestsPerMinute: 120, BurstSize: 10},
		SigningKey:     []byte("tide-test-signing-key-32-bytes!!"),
		CredproxyImage: "tide-credproxy:test",
	}
}

// seedTaskAttempt commits Status.Attempt via an explicit Status().Update —
// Status.Attempt is what distinguishes "my own committed in-flight attempt"
// from "a prior attempt" and must be set the same way the real dispatch path
// commits it (a status write, not a spec-time literal). Returns the
// freshly-fetched Task carrying the tracker's live resourceVersion.
func seedTaskAttempt(t *testing.T, c client.Client, task *tideprojectv1alpha3.Task, attempt int) *tideprojectv1alpha3.Task {
	t.Helper()
	fresh := &tideprojectv1alpha3.Task{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(task), fresh); err != nil {
		t.Fatalf("Get task before status seed: %v", err)
	}
	fresh.Status.Attempt = attempt
	if err := c.Status().Update(context.Background(), fresh); err != nil {
		t.Fatalf("seed Status.Attempt via Status().Update: %v", err)
	}
	return fresh
}

// ---------- Test A ----------

// TestPrepareDispatch_InFlightJobNotOvercounted: a Task whose committed
// Status.Attempt already has a LIVE Job (no terminal condition) must not have
// that Job re-counted as a prior attempt. RED at HEAD: nextAttempt lists the
// Job, returns 2 > maxAttempts(1), and prepareDispatch wrongly exhausts it.
func TestPrepareDispatch_InFlightJobNotOvercounted(t *testing.T) {
	ctx := context.Background()
	taskUID := types.UID("uid-race-a")
	task := newRaceTask(taskUID, "task-race-a")
	project := newRaceProject("proj-race-a", 1)
	job := newRaceJob(taskUID, 1) // live: no conditions yet

	s := fakeSchemeWithAll(t)
	fakeClient := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task, project, job).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}).
		Build()

	freshTask := seedTaskAttempt(t, fakeClient, task, 1)
	r := &TaskReconciler{Client: fakeClient, Scheme: s, Deps: newRaceReconcilerDeps()}

	spec, err := r.prepareDispatch(ctx, freshTask, project)
	if err != nil {
		t.Fatalf("prepareDispatch returned error: %v; want nil — a live in-flight Job for the committed attempt must not be re-counted", err)
	}
	if spec.attempt != 1 {
		t.Errorf("attempt = %d; want 1 (the Task's own committed in-flight attempt)", spec.attempt)
	}

	final := &tideprojectv1alpha3.Task{}
	if err := fakeClient.Get(ctx, client.ObjectKeyFromObject(task), final); err != nil {
		t.Fatalf("Get final task: %v", err)
	}
	if final.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("Task Phase = Failed; want unchanged — a live Job must not exhaust the attempt budget")
	}
}

// ---------- Test B ----------

// TestPrepareDispatch_SucceededInFlightJobHonored: same shape as Test A, but
// the Job has already reached Complete. A real success must never be
// discarded by a re-derived attempt count. RED at HEAD.
func TestPrepareDispatch_SucceededInFlightJobHonored(t *testing.T) {
	ctx := context.Background()
	taskUID := types.UID("uid-race-b")
	task := newRaceTask(taskUID, "task-race-b")
	project := newRaceProject("proj-race-b", 1)
	job := newRaceJob(taskUID, 1, batchv1.JobCondition{
		Type:   batchv1.JobComplete,
		Status: corev1.ConditionTrue,
		Reason: "CompletionsReached",
	})
	job.Status.Succeeded = 1

	s := fakeSchemeWithAll(t)
	fakeClient := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task, project, job).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}).
		Build()

	freshTask := seedTaskAttempt(t, fakeClient, task, 1)
	r := &TaskReconciler{Client: fakeClient, Scheme: s, Deps: newRaceReconcilerDeps()}

	spec, err := r.prepareDispatch(ctx, freshTask, project)
	if err != nil {
		t.Fatalf("prepareDispatch returned error: %v; want nil — a succeeded in-flight Job must be honored, not discarded", err)
	}
	if spec.attempt != 1 {
		t.Errorf("attempt = %d; want 1 (the Task's own committed, now-succeeded attempt)", spec.attempt)
	}

	final := &tideprojectv1alpha3.Task{}
	if err := fakeClient.Get(ctx, client.ObjectKeyFromObject(task), final); err != nil {
		t.Fatalf("Get final task: %v", err)
	}
	if final.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("Task Phase = Failed; want unchanged — a real success must never be discarded")
	}
}

// ---------- Test C ----------

// TestDispatch_PostJobCreationConflictDoesNotExhaust reproduces the full
// relap2 incident: a Conflict on createDispatchJob's SECOND status patch
// (step 12, patching Phase=Running) triggers the automatic requeue that
// re-enters prepareDispatch. RED at HEAD: the requeue's prepareDispatch
// stamps ExceededAttempts against the Job this same dispatch just created.
func TestDispatch_PostJobCreationConflictDoesNotExhaust(t *testing.T) {
	ctx := context.Background()
	taskUID := types.UID("uid-race-c")
	task := newRaceTask(taskUID, "task-race-c")
	project := newRaceProject("proj-race-c", 1)

	s := fakeSchemeWithAll(t)

	// Fires a Conflict on the SECOND SubResourcePatch of the sequence — step
	// 10 (Attempt commit) passes through untouched; step 12 (Running patch)
	// is preceded by an unrelated concurrent status write that bumps
	// resourceVersion, defeating step 12's MergeFromWithOptimisticLock
	// precondition exactly as the relap2 manager log shows.
	patchCount := 0
	fakeClient := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task, project).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				patchCount++
				if patchCount == 2 {
					other := &tideprojectv1alpha3.Task{}
					if err := cl.Get(ctx, client.ObjectKeyFromObject(task), other); err != nil {
						t.Errorf("interceptor Get: %v", err)
						return err
					}
					base := client.MergeFrom(other.DeepCopy())
					meta.SetStatusCondition(&other.Status.Conditions, metav1.Condition{
						Type:               "ConcurrentWriter",
						Status:             metav1.ConditionTrue,
						Reason:             "SimulatedConcurrentWrite",
						Message:            "unrelated concurrent status write bumping resourceVersion",
						LastTransitionTime: metav1.Now(),
					})
					if err := cl.Status().Patch(ctx, other, base); err != nil {
						t.Errorf("interceptor concurrent patch: %v", err)
						return err
					}
				}
				return cl.SubResource(subResourceName).Patch(ctx, obj, patch, opts...)
			},
		}).
		Build()

	r := &TaskReconciler{Client: fakeClient, Scheme: s, Deps: newRaceReconcilerDeps()}

	spec, err := r.prepareDispatch(ctx, task, project)
	if err != nil {
		t.Fatalf("first prepareDispatch: %v", err)
	}
	if spec.attempt != 1 {
		t.Fatalf("first prepareDispatch attempt = %d; want 1", spec.attempt)
	}

	if _, err := r.createDispatchJob(ctx, task, spec); err == nil {
		t.Fatal("createDispatchJob err = nil; want the injected step-12 Conflict")
	}

	var jobs batchv1.JobList
	if err := fakeClient.List(ctx, &jobs, client.InNamespace("default"), client.MatchingLabels{"tideproject.k8s/task-uid": string(taskUID)}); err != nil {
		t.Fatalf("List jobs: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Fatalf("Job count = %d; want exactly 1 after the conflicted dispatch", len(jobs.Items))
	}
	if jobs.Items[0].Name != podjob.JobName(taskUID, 1) {
		t.Errorf("job name = %q; want %q", jobs.Items[0].Name, podjob.JobName(taskUID, 1))
	}

	// Simulate the automatic requeue: re-Get the Task fresh and re-enter
	// prepareDispatch exactly as reconcileDispatch would on retry.
	requeued := &tideprojectv1alpha3.Task{}
	if err := fakeClient.Get(ctx, client.ObjectKeyFromObject(task), requeued); err != nil {
		t.Fatalf("re-Get requeued task: %v", err)
	}
	if requeued.Status.Attempt != 1 {
		t.Fatalf("requeued Status.Attempt = %d; want 1 (committed by step 10 before the step-12 conflict)", requeued.Status.Attempt)
	}

	requeuedProject := &tideprojectv1alpha3.Project{}
	if err := fakeClient.Get(ctx, client.ObjectKeyFromObject(project), requeuedProject); err != nil {
		t.Fatalf("re-Get project: %v", err)
	}

	spec2, err := r.prepareDispatch(ctx, requeued, requeuedProject)
	if err != nil {
		t.Fatalf("requeued prepareDispatch returned error: %v; want nil — a live in-flight Job must not be re-counted", err)
	}
	if spec2.attempt != 1 {
		t.Errorf("requeued attempt = %d; want 1 (idempotent about this dispatch's own Job)", spec2.attempt)
	}

	final := &tideprojectv1alpha3.Task{}
	if err := fakeClient.Get(ctx, client.ObjectKeyFromObject(task), final); err != nil {
		t.Fatalf("Get final task: %v", err)
	}
	if final.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("final Task Phase = Failed; want NOT Failed — requeue must not exhaust a live in-flight attempt")
	}
	if cond := meta.FindStatusCondition(final.Status.Conditions, tideprojectv1alpha3.ConditionFailed); cond != nil && cond.Status == metav1.ConditionTrue {
		t.Errorf("final Task carries ConditionFailed=True (reason %s); want no ExceededAttempts stamp", cond.Reason)
	}

	if err := fakeClient.List(ctx, &jobs, client.InNamespace("default"), client.MatchingLabels{"tideproject.k8s/task-uid": string(taskUID)}); err != nil {
		t.Fatalf("List jobs after requeue: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Errorf("Job count after requeue = %d; want still exactly 1 (prepareDispatch does not create Jobs)", len(jobs.Items))
	}
}

// ---------- Test D (constraint — must stay GREEN before AND after the fix) ----------

// TestPrepareDispatch_FailedPriorAttemptStillExhausts pins the genuinely-
// exhausted contract: a Job that truly FAILED at the Task's committed
// attempt must still count toward maxAttemptsPerTask. This is GREEN at HEAD
// and MUST remain GREEN after resolveDispatchAttempt lands — the fix must
// exclude FAILED Jobs from its idempotency short-circuit.
func TestPrepareDispatch_FailedPriorAttemptStillExhausts(t *testing.T) {
	ctx := context.Background()
	taskUID := types.UID("uid-race-d")
	task := newRaceTask(taskUID, "task-race-d")
	project := newRaceProject("proj-race-d", 1)
	job := newRaceJob(taskUID, 1, batchv1.JobCondition{
		Type:   batchv1.JobFailed,
		Status: corev1.ConditionTrue,
		Reason: "BackoffLimitExceeded",
	})

	s := fakeSchemeWithAll(t)
	fakeClient := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task, project, job).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}).
		Build()

	freshTask := seedTaskAttempt(t, fakeClient, task, 1)
	r := &TaskReconciler{Client: fakeClient, Scheme: s, Deps: newRaceReconcilerDeps()}

	_, err := r.prepareDispatch(ctx, freshTask, project)
	if err == nil {
		t.Fatal("prepareDispatch err = nil; want *maxAttemptsError for a genuinely-FAILED prior attempt")
	}
	var maErr *maxAttemptsError
	if !errors.As(err, &maErr) {
		t.Errorf("err type = %T; want *maxAttemptsError", err)
	}
}

// Capacity denial is a normal retryable Create failure for named endpoints.
// It must not persist Running for a Job that was never admitted.
func TestRepairDispatchCreateFailureRetainsVerifyingAttempt(t *testing.T) {
	ctx := context.Background()
	s := fakeSchemeWithAll(t)
	task := newRaceTask("repair-capacity", "repair-capacity")
	task.Status.Attempt = 1
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseVerifying
	project := newRaceProject("repair-project", 3)
	old := newRaceJob(task.UID, 1, batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue})
	deny := true
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(task, project, old).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Project{}).
		WithInterceptorFuncs(interceptor.Funcs{Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if _, ok := obj.(*batchv1.Job); ok && deny {
				return errors.New("capacity exhausted")
			}
			return c.Create(ctx, obj, opts...)
		}}).Build()
	deps := newRaceReconcilerDeps()
	deps.Reservations = budget.NewReservationStore()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: deps}
	out := pkgdispatch.EnvelopeOut{Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable}}
	if _, err := r.dispatchRepairAttempt(ctx, task, project, out); err == nil {
		t.Fatal("Create denial lost")
	}
	fresh := &tideprojectv1alpha3.Task{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
		t.Fatal(err)
	}
	if fresh.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifying || fresh.Status.Attempt != 1 {
		t.Fatalf("blocked Create stranded task at %s attempt %d", fresh.Status.Phase, fresh.Status.Attempt)
	}
	deny = false
	if _, err := r.dispatchRepairAttempt(ctx, fresh, project, out); err != nil {
		t.Fatal(err)
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 2 {
		t.Fatalf("wanted original and one repair Job, got %d", len(jobs.Items))
	}
}

// A successful Create followed by a status conflict must reuse the same N+1 Job.
func TestRepairDispatchStatusConflictReusesCreatedJob(t *testing.T) {
	ctx := context.Background()
	s := fakeSchemeWithAll(t)
	task := newRaceTask("repair-conflict", "repair-conflict")
	task.Status.Attempt = 1
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseVerifying
	project := newRaceProject("repair-project", 3)
	old := newRaceJob(task.UID, 1, batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue})
	conflict := true
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(task, project, old).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Project{}).
		WithInterceptorFuncs(interceptor.Funcs{SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if _, ok := obj.(*tideprojectv1alpha3.Task); ok && conflict {
				conflict = false
				return apierrors.NewConflict(tideprojectv1alpha3.GroupVersion.WithResource("tasks").GroupResource(), obj.GetName(), errors.New("fixture concurrent status writer"))
			}
			return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
		}}).Build()
	deps := newRaceReconcilerDeps()
	deps.Reservations = budget.NewReservationStore()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: deps}
	out := pkgdispatch.EnvelopeOut{Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable}}
	if _, err := r.dispatchRepairAttempt(ctx, task, project, out); !apierrors.IsConflict(err) {
		t.Fatalf("wanted injected status conflict, got %v", err)
	}
	fresh := &tideprojectv1alpha3.Task{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
		t.Fatal(err)
	}
	if fresh.Status.Attempt != 1 {
		t.Fatal("conflict persisted attempted status")
	}
	if _, err := r.dispatchRepairAttempt(ctx, fresh, project, out); err != nil {
		t.Fatal(err)
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 2 || fresh.Status.Attempt != 2 || fresh.Status.Phase != tideprojectv1alpha3.LevelPhaseRunning {
		t.Fatalf("repair retry minted another attempt: jobs=%d attempt=%d phase=%s", len(jobs.Items), fresh.Status.Attempt, fresh.Status.Phase)
	}
}
