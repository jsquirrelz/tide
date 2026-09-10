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

// Plan 53-10 Task 2 — proving tests for the Task verdict-final findings-push
// trigger (maybeTriggerTaskFindingsPush, task_controller.go): a VerifyHalted
// Task's findings reach the run branch through the EXISTING push machinery
// WHILE ConditionVerifyHalt freezes all dispatch project-wide (the plan-check
// BLOCKER this plan closes, THE BLOCKER PROOF below), the carried-entry edge
// gate stops churn once carried, a busy-but-not-yet-carrying push Job signals
// retry until the ProjectReconciler's isStaleArtifactPush supersede path (or
// Job completion) heals it, and a nil-evaluation halt (T-53-25 poison guard)
// never triggers a push at all.
//
// OWN Test* entries, never TestControllers — the internal/controller package's
// sole Ginkgo entry point vacuously "passes" an unfiltered -run filter
// against plain go-tests (Phase 51-03 lesson).
package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// findingsPushTestProject returns a git-configured, run-branch-provisioned
// Project fixture (reuses artifactTestProject's guard-chain shape) carrying
// ConditionVerifyHalt=True — the exact frozen-halt scenario the blocker this
// plan closes describes: dispatch is frozen project-wide, but a findings push
// must still fire.
func findingsPushTestProject() *tideprojectv1alpha3.Project {
	p := artifactTestProject()
	p.Name = "vh-proj"
	p.UID = types.UID("vh-proj-uid")
	meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionVerifyHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonVerifyExhausted,
		LastTransitionTime: metav1.Now(),
	})
	return p
}

// findingsTaskReconciler builds a minimal TaskReconciler sufficient to drive
// maybeTriggerTaskFindingsPush directly (no Reconcile()/dispatch machinery
// needed — this is a focused unit test of the trigger helper itself).
func findingsTaskReconciler(c client.Client, s *runtime.Scheme) *TaskReconciler {
	return &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps:   TaskReconcilerDeps{TidePushImage: "tide-push:latest"},
	}
}

// pushJobFor returns the deterministic push Job's NamespacedName that
// maybeTriggerTaskFindingsPush actually CREATES when neither push-class Job
// exists yet — the artifact class (triggerArtifactPush), per Phase 64.1
// Plan 02's split. Named for this file's pre-Phase-64.1 shared name; every
// call site below is reading back a Job maybeTriggerTaskFindingsPush itself
// dispatched, so it must follow triggerArtifactPush's own name.
func pushJobFor(project *tideprojectv1alpha3.Project) types.NamespacedName {
	return artifactPushJobFor(project)
}

// artifactPushJobFor returns the deterministic ARTIFACT-class push Job's
// NamespacedName for project (Phase 64.1 D-01's dual-name piggyback check).
func artifactPushJobFor(project *tideprojectv1alpha3.Project) types.NamespacedName {
	return types.NamespacedName{Name: artifactPushJobName(project.UID), Namespace: project.Namespace}
}

// boundaryPushJobFor returns the deterministic BOUNDARY-class push Job's
// NamespacedName for project — used only by the two cross-class piggyback
// fixtures (RESEARCH Pitfall 1) that seed an in-flight BOUNDARY push and
// assert maybeTriggerTaskFindingsPush's dual-name check still recognizes it.
func boundaryPushJobFor(project *tideprojectv1alpha3.Project) types.NamespacedName {
	return types.NamespacedName{Name: boundaryPushJobName(project.UID), Namespace: project.Namespace}
}

// ---------- (a) THE BLOCKER PROOF ----------

// TestTaskFindingsPush_BlockerProof_PushesWhileVerifyHaltTrue is the primary
// proof this plan exists to deliver: a contract-bearing Task at VerifyHalted
// with a recorded evaluation, on a Project carrying ConditionVerifyHalt=True,
// gets its findings staged onto the deterministic push Job — asserted WHILE
// the halt condition is True (dispatch frozen project-wide, push still fires).
func TestTaskFindingsPush_BlockerProof_PushesWhileVerifyHaltTrue(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := findingsPushTestProject()
	task := taskCR("t-halted", "uid-halted-task", tideprojectv1alpha3.LevelPhaseVerifyHalted, true)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
	r := findingsTaskReconciler(c, s)

	// Precondition: dispatch is frozen project-wide.
	if !checkVerifyHalt(project) {
		t.Fatal("test fixture must carry ConditionVerifyHalt=True")
	}

	if _, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project); err != nil {
		t.Fatalf("maybeTriggerTaskFindingsPush: %v", err)
	}

	var job batchv1.Job
	if err := c.Get(context.Background(), pushJobFor(project), &job); err != nil {
		t.Fatalf("expected push Job created while ConditionVerifyHalt=True: %v", err)
	}
	staged := job.Annotations[stagedEnvelopesAnnotation]
	wantEntry := "uid-halted-task:task/t-halted"
	if !strings.Contains(staged, wantEntry) {
		t.Errorf("staged-envelopes annotation = %q, want to contain %q", staged, wantEntry)
	}

	// Re-assert the halt is still True at the moment the push Job exists —
	// this IS the blocker: dispatch stays frozen but findings still reached
	// the branch, never waiting for `tide resume`.
	if !checkVerifyHalt(project) {
		t.Fatal("ConditionVerifyHalt must remain True across the assertion")
	}
}

// ---------- (b) Edge-gate: no churn once carried ----------

// TestTaskFindingsPush_EdgeGate_NoChurnOnceCarried drives the trigger twice:
// the first call creates the carrying push Job, the second must report
// carried=true and create no second Job — steady state while halted (T-53-23).
func TestTaskFindingsPush_EdgeGate_NoChurnOnceCarried(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := findingsPushTestProject()
	task := taskCR("t-halted", "uid-halted-task", tideprojectv1alpha3.LevelPhaseVerifyHalted, true)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
	r := findingsTaskReconciler(c, s)

	if _, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project); err != nil {
		t.Fatalf("first trigger: %v", err)
	}
	var firstJob batchv1.Job
	if err := c.Get(context.Background(), pushJobFor(project), &firstJob); err != nil {
		t.Fatalf("get first job: %v", err)
	}

	outcome, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project)
	if err != nil {
		t.Fatalf("second trigger: %v", err)
	}
	if outcome != findingsPushCarried {
		t.Errorf("outcome=%d want findingsPushCarried once the push Job's annotation contains this Task's entry", outcome)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Errorf("expected exactly 1 push Job (no churn while halted); got %d", len(jobs.Items))
	}
}

// ---------- (c) Busy race: retry then carry ----------

// TestTaskFindingsPush_BusyRace_RetriesThenCarries pre-creates a push Job
// whose annotation lacks the task's entry (an in-flight push that snapshotted
// before this Task's status patch landed). The trigger must signal
// carried=false without creating a second Job (single-flight); once that Job
// completes (removed here, simulating Job completion/GC), the next invocation
// creates the carrying Job.
func TestTaskFindingsPush_BusyRace_RetriesThenCarries(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := findingsPushTestProject()
	task := taskCR("t-halted", "uid-halted-task", tideprojectv1alpha3.LevelPhaseVerifyHalted, true)
	busyName := boundaryPushJobFor(project)
	busy := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        busyName.Name,
			Namespace:   busyName.Namespace,
			Annotations: map[string]string{stagedEnvelopesAnnotation: "uid-other:milestone/m-other"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task, busy).Build()
	r := findingsTaskReconciler(c, s)

	outcome, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project)
	if err != nil {
		t.Fatalf("trigger during busy race: %v", err)
	}
	if outcome != findingsPushRetryable {
		t.Errorf("outcome=%d want findingsPushRetryable while the busy Job's annotation lacks this Task's entry (WR-02: the terminal arm keeps its 30s cadence)", outcome)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Fatalf("busy race must not create a second Job (single-flight); got %d", len(jobs.Items))
	}

	// The busy Job completes (removed here — simulates Job GC / the next push
	// cycle); the next invocation creates the carrying Job.
	if err := c.Delete(context.Background(), busy); err != nil {
		t.Fatalf("delete busy job: %v", err)
	}

	if _, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project); err != nil {
		t.Fatalf("trigger after busy job cleared: %v", err)
	}
	var job batchv1.Job
	if err := c.Get(context.Background(), pushJobFor(project), &job); err != nil {
		t.Fatalf("expected carrying Job created after busy Job cleared: %v", err)
	}
	staged := job.Annotations[stagedEnvelopesAnnotation]
	if !strings.Contains(staged, "uid-halted-task:task/t-halted") {
		t.Errorf("staged-envelopes annotation = %q, want to contain the task entry", staged)
	}
}

// ---------- (c2) Dual-name piggyback: Phase 64.1 D-01 ----------

// TestTaskFindingsPush_DualName_CarriedFromArtifactClassJob seeds a Job at
// the ARTIFACT-class name (never the boundary name) whose
// stagedEnvelopesAnnotation already carries the task's entry — the trigger
// must report findingsPushCarried without creating a second Job, proving
// the dual-name check reads the artifact-class identity, not just the
// boundary one.
func TestTaskFindingsPush_DualName_CarriedFromArtifactClassJob(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := findingsPushTestProject()
	task := taskCR("t-halted", "uid-halted-task", tideprojectv1alpha3.LevelPhaseVerifyHalted, true)
	artifactJobName := artifactPushJobFor(project)
	artifactJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        artifactJobName.Name,
			Namespace:   artifactJobName.Namespace,
			Annotations: map[string]string{stagedEnvelopesAnnotation: "uid-halted-task:task/t-halted"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task, artifactJob).Build()
	r := findingsTaskReconciler(c, s)

	outcome, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project)
	if err != nil {
		t.Fatalf("maybeTriggerTaskFindingsPush: %v", err)
	}
	if outcome != findingsPushCarried {
		t.Errorf("outcome=%d want findingsPushCarried when the artifact-class Job already carries the entry", outcome)
	}

	var confirmJob batchv1.Job
	if err := c.Get(context.Background(), artifactJobName, &confirmJob); err != nil {
		t.Fatalf("expected the pre-seeded artifact-class Job to still exist at artifactPushJobFor: %v", err)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Errorf("expected exactly 1 Job (the pre-seeded artifact-class one, no redundant dispatch); got %d", len(jobs.Items))
	}
}

// TestTaskFindingsPush_DualName_BusyArtifactClassJobRetriesWithoutSecondDispatch
// seeds a Job at the ARTIFACT-class name whose annotation LACKS the task's
// entry — the trigger must report findingsPushRetryable and must NOT
// dispatch a second (redundant) artifact push while that Job is in flight.
func TestTaskFindingsPush_DualName_BusyArtifactClassJobRetriesWithoutSecondDispatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := findingsPushTestProject()
	task := taskCR("t-halted", "uid-halted-task", tideprojectv1alpha3.LevelPhaseVerifyHalted, true)
	artifactJobName := artifactPushJobFor(project)
	artifactJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        artifactJobName.Name,
			Namespace:   artifactJobName.Namespace,
			Annotations: map[string]string{stagedEnvelopesAnnotation: "uid-other:milestone/m-other"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task, artifactJob).Build()
	r := findingsTaskReconciler(c, s)

	outcome, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project)
	if err != nil {
		t.Fatalf("maybeTriggerTaskFindingsPush: %v", err)
	}
	if outcome != findingsPushRetryable {
		t.Errorf("outcome=%d want findingsPushRetryable while the busy artifact-class Job's annotation lacks this Task's entry", outcome)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Errorf("busy artifact-class Job must not trigger a second (redundant) dispatch; got %d Jobs", len(jobs.Items))
	}
}

// ---------- (d) Poison guard: nil evaluation never triggers ----------

// TestTaskFindingsPush_PoisonGuard_NilEvaluationNeverTriggers pins T-53-25: a
// VerifyHalted Task whose verifier crashed before producing a verdict (nil
// LoopStatus.LastEvaluation — the VerifierEnvelopeUnreadable shape) must never
// trigger a push, because a task-kind entry without findings.json hard-fails
// the ENTIRE cumulative push in tide-push.
func TestTaskFindingsPush_PoisonGuard_NilEvaluationNeverTriggers(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := findingsPushTestProject()
	task := taskCR("t-halted-noeval", "uid-noeval-task", tideprojectv1alpha3.LevelPhaseVerifyHalted, false)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
	r := findingsTaskReconciler(c, s)

	outcome, err := r.maybeTriggerTaskFindingsPush(context.Background(), task, project)
	if err != nil {
		t.Fatalf("maybeTriggerTaskFindingsPush: %v", err)
	}
	if outcome != findingsPushIneligible {
		t.Errorf("outcome=%d want findingsPushIneligible — a nil-evaluation halt can never be carried, so the terminal arm must not requeue for it (WR-02)", outcome)
	}

	var job batchv1.Job
	if err := c.Get(context.Background(), pushJobFor(project), &job); err == nil {
		t.Error("a VerifyHalted Task with nil LoopStatus.LastEvaluation must never trigger a push Job (T-53-25 poison guard)")
	}
}

// ---------- (e) WR-02: bounded terminal-arm requeue ----------

// labeledTaskCR is taskCR plus the tideproject.k8s/project label so
// handleVerifyHaltedTerminal's resolveProject label fast-path finds project.
func labeledTaskCR(name, uid, phase string, withEvaluation bool, project *tideprojectv1alpha3.Project) *tideprojectv1alpha3.Task {
	task := taskCR(name, uid, phase, withEvaluation)
	task.Labels = map[string]string{owner.LabelProject: project.Name}
	return task
}

// TestVerifyHaltedTerminal_RequeueBounded pins WR-02 (Phase 53 code review):
// handleVerifyHaltedTerminal's retry arm requeues ONLY for genuinely
// retryable outcomes (busy push Job not yet carrying the entry, run branch
// not provisioned) — on the 30s parked-arm cadence, never 5s — and returns
// NO requeue for both terminal outcomes: carried (T-53-23 steady state) and
// never-eligible (nil-evaluation poison guard, git-less project, empty
// TidePushImage), which previously hot-looped every 5s until `tide resume`.
func TestVerifyHaltedTerminal_RequeueBounded(t *testing.T) {
	s := fakeSchemeWithAll(t)

	t.Run("poison guard (nil evaluation): no requeue", func(t *testing.T) {
		project := findingsPushTestProject()
		task := labeledTaskCR("t-noeval", "uid-noeval", tideprojectv1alpha3.LevelPhaseVerifyHalted, false, project)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
		r := findingsTaskReconciler(c, s)

		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 0 {
			t.Errorf("RequeueAfter=%v want 0 — a never-stageable Task must not requeue forever (WR-02)", res.result.RequeueAfter)
		}
	})

	t.Run("findings.json observably missing (image skew / write failure): no requeue, no push Job", func(t *testing.T) {
		root := withWorkspacesRoot(t)
		project := findingsPushTestProject()
		task := labeledTaskCR("t-skew-halt", "uid-skew-halt", tideprojectv1alpha3.LevelPhaseVerifyHalted, true, project)
		// The envelope dir exists (the executor/verifier ran) but findings.json
		// was never written — WR-05's poison shape. Staging it would hard-fail
		// every cumulative push, so the trigger must report ineligible.
		mkEnvelopeDir(t, root, string(project.UID), "uid-skew-halt", false)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
		r := findingsTaskReconciler(c, s)

		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 0 {
			t.Errorf("RequeueAfter=%v want 0 — the file will never appear, retrying cannot help (WR-05)", res.result.RequeueAfter)
		}
		var job batchv1.Job
		if err := c.Get(context.Background(), pushJobFor(project), &job); err == nil {
			t.Error("a proven-missing-findings task must never trigger a push Job (WR-05)")
		}
	})

	t.Run("git-less project: no requeue", func(t *testing.T) {
		project := findingsPushTestProject()
		project.Spec.Git = nil
		task := labeledTaskCR("t-gitless", "uid-gitless", tideprojectv1alpha3.LevelPhaseVerifyHalted, true, project)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
		r := findingsTaskReconciler(c, s)

		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 0 {
			t.Errorf("RequeueAfter=%v want 0 — a git-less project can never carry the entry (WR-02)", res.result.RequeueAfter)
		}
	})

	t.Run("empty TidePushImage: no requeue", func(t *testing.T) {
		project := findingsPushTestProject()
		task := labeledTaskCR("t-noimg", "uid-noimg", tideprojectv1alpha3.LevelPhaseVerifyHalted, true, project)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
		r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{TidePushImage: ""}}

		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 0 {
			t.Errorf("RequeueAfter=%v want 0 — an image-less install can never create the push Job (WR-02)", res.result.RequeueAfter)
		}
	})

	t.Run("run branch not yet provisioned: 30s cadence", func(t *testing.T) {
		project := findingsPushTestProject()
		project.Status.Git.BranchName = ""
		task := labeledTaskCR("t-nobranch", "uid-nobranch", tideprojectv1alpha3.LevelPhaseVerifyHalted, true, project)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
		r := findingsTaskReconciler(c, s)

		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 30*time.Second {
			t.Errorf("RequeueAfter=%v want 30s — EnsureRunBranch will stamp the branch, retry until it lands", res.result.RequeueAfter)
		}
	})

	t.Run("busy push Job not carrying the entry: 30s cadence", func(t *testing.T) {
		project := findingsPushTestProject()
		task := labeledTaskCR("t-busy", "uid-busy", tideprojectv1alpha3.LevelPhaseVerifyHalted, true, project)
		busyName := boundaryPushJobFor(project)
		busy := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:        busyName.Name,
				Namespace:   busyName.Namespace,
				Annotations: map[string]string{stagedEnvelopesAnnotation: "uid-other:milestone/m-other"},
			},
		}
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task, busy).Build()
		r := findingsTaskReconciler(c, s)

		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 30*time.Second {
			t.Errorf("RequeueAfter=%v want 30s (transient busy race — never the old hot 5s)", res.result.RequeueAfter)
		}
	})

	t.Run("carried: no requeue (frozen-halt push guarantee holds, then steady state)", func(t *testing.T) {
		project := findingsPushTestProject()
		task := labeledTaskCR("t-carried", "uid-carried", tideprojectv1alpha3.LevelPhaseVerifyHalted, true, project)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).Build()
		r := findingsTaskReconciler(c, s)

		// First terminal reconcile creates the carrying push Job (the
		// frozen-halt push guarantee) and retries on the cadence until the
		// annotation is observed.
		res := r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 30*time.Second {
			t.Fatalf("first pass RequeueAfter=%v want 30s (Job just created, entry not yet observed carried)", res.result.RequeueAfter)
		}
		var job batchv1.Job
		if err := c.Get(context.Background(), pushJobFor(project), &job); err != nil {
			t.Fatalf("expected the carrying push Job created while halted: %v", err)
		}

		// Second pass observes the carried entry: steady state, no requeue.
		res = r.handleVerifyHaltedTerminal(context.Background(), task)
		if res.result.RequeueAfter != 0 {
			t.Errorf("RequeueAfter=%v want 0 once carried (T-53-23 no-churn steady state)", res.result.RequeueAfter)
		}
	})
}
