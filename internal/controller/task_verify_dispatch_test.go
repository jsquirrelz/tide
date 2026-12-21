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

// task_verify_dispatch_test.go — Plan 51-06 Task 1 (verifierInFlightCount,
// plain-Go, non-vacuous under `-run 'VerifierInFlight'`) + Task 2 (the
// FORWARD half of the verifier sub-state-machine: executor exit-0 ->
// Verifying -> dispatch an independent verifier Job, envtest, genuinely
// executed under `--ginkgo.focus 'VerifierDispatch'` per the systemic
// vacuous -run finding documented in 51-01-SUMMARY.md / 51-03-SUMMARY.md —
// go test's plain `-run` flag only matches the package's sole top-level
// Ginkgo entry point (TestControllers), never the Describe/It text below).
package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// ---------- verifierInFlightCount tests (ESC-04 concurrency cap — plain Go, fake client) ----------

// makeVerifierJob creates a batchv1.Job with the tideproject.k8s/role=verifier
// + tideproject.k8s/project labels. terminal=true sets a Complete condition
// so isJobTerminal returns true. Mirrors dispatch_helpers_test.go's
// makePlannerJob shape for the verifier tier (D-10: a distinct, never
// overloaded pool). Carries a minimal valid PodSpec so it also admits
// against a REAL API server (envtest), not just the fake client the unit
// test below uses — TestVerifierInFlightCount's fake client skips this
// validation, but the Ginkgo cap-hit spec creates these via k8sClient.
func makeVerifierJob(name, ns, projectName string, terminal bool) *batchv1.Job {
	j := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels: map[string]string{
				"tideproject.k8s/role":    "verifier",
				"tideproject.k8s/project": projectName,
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
	if terminal {
		j.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
		}
	}
	return j
}

// TestVerifierInFlightCount exercises the key behaviors of verifierInFlightCount:
// non-terminal counting, terminal exclusion, project-scoping, and the
// excludeJobName self-exclusion guard (Pitfall 7). Uses the fake client (like
// dispatch_helpers_test.go's TestPlannerInFlightCount) — no shared Ginkgo
// suite entry point, so `-run VerifierInFlight` genuinely executes this test.
func TestVerifierInFlightCount(t *testing.T) {
	cases := []struct {
		name        string
		jobs        []*batchv1.Job
		projectName string
		excludeName string
		wantCount   int
	}{
		{
			name: "two non-terminal jobs returns 2",
			jobs: []*batchv1.Job{
				makeVerifierJob("v1", "default", "proj-a", false),
				makeVerifierJob("v2", "default", "proj-a", false),
			},
			projectName: "proj-a",
			wantCount:   2,
		},
		{
			name: "one non-terminal and one terminal returns 1",
			jobs: []*batchv1.Job{
				makeVerifierJob("v1", "default", "proj-a", false),
				makeVerifierJob("v2", "default", "proj-a", true),
			},
			projectName: "proj-a",
			wantCount:   1,
		},
		{
			name:        "zero jobs returns 0",
			jobs:        nil,
			projectName: "proj-a",
			wantCount:   0,
		},
		{
			name: "project-scoped: only counts jobs for the given project",
			jobs: []*batchv1.Job{
				makeVerifierJob("v-a1", "default", "proj-a", false),
				makeVerifierJob("v-b1", "default", "proj-b", false),
			},
			projectName: "proj-a",
			wantCount:   1,
		},
		{
			name: "excludeJobName self-exclusion: the named Job is never counted",
			jobs: []*batchv1.Job{
				makeVerifierJob("v1", "default", "proj-a", false),
				makeVerifierJob("v2-self", "default", "proj-a", false),
			},
			projectName: "proj-a",
			excludeName: "v2-self",
			wantCount:   1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var objs []client.Object
			for _, j := range tc.jobs {
				objs = append(objs, j)
			}
			c := newFakeClientForController(t, objs...)
			count, err := verifierInFlightCount(context.Background(), c, "default", tc.projectName, tc.excludeName)
			if err != nil {
				t.Fatalf("verifierInFlightCount: %v", err)
			}
			if count != tc.wantCount {
				t.Errorf("verifierInFlightCount = %d, want %d", count, tc.wantCount)
			}
		})
	}
}

// ---------- resolveVerifyPanelSeats + panelAdmissionInFlight (Phase 58 FAN-03 plan 58-03 Task 1) ----------

// TestResolveVerifyPanelSeats_Degenerate_OneSeatNoOverride pins Assumption
// A3: no chart panel configured (nil) or an explicit k=1 panel both resolve
// to exactly one seat with NO overrides — the caller's len(seats)<=1 check
// is then "today's single-verifier path," not a special case duplicated
// inside the resolver.
func TestResolveVerifyPanelSeats_Degenerate_OneSeatNoOverride(t *testing.T) {
	cases := []struct {
		name  string
		panel *pkgdispatch.VerifyPanel
	}{
		{name: "nil panel (no chart config)", panel: nil},
		{name: "explicit k=1 panel", panel: &pkgdispatch.VerifyPanel{
			K:      1,
			Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chartDefaults := VerifyDefaults{
				Vendor: "anthropic",
				Model:  "claude-sonnet-5",
				Levels: map[string]pkgdispatch.LevelVerifyDefault{
					"task": {Enabled: true, Panel: tc.panel},
				},
			}
			seats := resolveVerifyPanelSeats(nil, chartDefaults, ProviderDefaults{})
			if len(seats) != 1 {
				t.Fatalf("resolveVerifyPanelSeats returned %d seats, want 1 (degenerate)", len(seats))
			}
			if seats[0] != (pkgdispatch.VerifyPanelSeat{}) {
				t.Errorf("degenerate seat = %+v, want the zero value (no overrides — caller never reads it on the k<=1 path)", seats[0])
			}
		})
	}
}

// TestResolveVerifyPanelSeats_K3_FillsVendorModelFromResolver_CarriesLens
// pins the K>1 two-tier precedence: a seat's empty Vendor/Model falls
// through to resolveVerifierVendor/resolveVerifierModel's existing
// chart-then-borrow resolution, a fully-overridden seat wins outright, and
// Lens always carries through verbatim regardless of vendor/model source.
func TestResolveVerifyPanelSeats_K3_FillsVendorModelFromResolver_CarriesLens(t *testing.T) {
	panel := &pkgdispatch.VerifyPanel{
		K: 3,
		Seats: []pkgdispatch.VerifyPanelSeat{
			{Lens: "security-focused"},
			{Vendor: "openai", Model: "gpt-5", Lens: "adversarial"},
			{Lens: "spec-fidelity"},
		},
		Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1},
	}
	chartDefaults := VerifyDefaults{
		Vendor: "anthropic",
		Model:  "claude-sonnet-5",
		Levels: map[string]pkgdispatch.LevelVerifyDefault{
			"task": {Enabled: true, Panel: panel},
		},
	}
	seats := resolveVerifyPanelSeats(nil, chartDefaults, ProviderDefaults{})
	if len(seats) != 3 {
		t.Fatalf("resolveVerifyPanelSeats returned %d seats, want 3", len(seats))
	}
	want := []pkgdispatch.VerifyPanelSeat{
		{Vendor: "anthropic", Model: "claude-sonnet-5", Lens: "security-focused"},
		{Vendor: "openai", Model: "gpt-5", Lens: "adversarial"},
		{Vendor: "anthropic", Model: "claude-sonnet-5", Lens: "spec-fidelity"},
	}
	for i, w := range want {
		if seats[i] != w {
			t.Errorf("seat[%d] = %+v, want %+v", i, seats[i], w)
		}
	}
}

// TestPanelAdmission_LonePanelAlwaysAdmitted pins Pitfall 1's baseline: a
// panel with no other verifier Jobs in flight is ALWAYS admitted, since
// 0 + k <= max(cap, k) == k for any k.
func TestPanelAdmission_LonePanelAlwaysAdmitted(t *testing.T) {
	c := newFakeClientForController(t)
	sharedPrefix := "tide-verifier-task-lone-uid-1"

	inFlight, err := panelAdmissionInFlight(context.Background(), c, "default", "proj-a", sharedPrefix)
	if err != nil {
		t.Fatalf("panelAdmissionInFlight: %v", err)
	}
	if inFlight != 0 {
		t.Fatalf("panelAdmissionInFlight = %d, want 0 (no other verifier jobs)", inFlight)
	}

	k := 3
	admissionCap := effectiveVerifierConcurrencyCap(k)
	if otherInFlight := inFlight; otherInFlight+k > admissionCap {
		t.Errorf("lone k=%d panel not admitted: otherInFlight=%d cap=%d", k, otherInFlight, admissionCap)
	}
}

// TestPanelAdmission_SecondPanelHeldUnderCap pins Pitfall 1's hold case: a
// second task's panel is HELD (not partially dispatched) while another
// panel's own seats already occupy the whole-panel cap — panelAdmissionInFlight
// excludes the CALLING panel's own (sharedPrefix-matching) seats but counts
// every other panel's seats as ordinary in-flight verifier Jobs.
func TestPanelAdmission_SecondPanelHeldUnderCap(t *testing.T) {
	objs := []client.Object{
		// Panel A's own seats — must be excluded from panel A's own count.
		makeVerifierJob("tide-verifier-task-panel-a-1-seat0", "default", "proj-a", false),
		makeVerifierJob("tide-verifier-task-panel-a-1-seat1", "default", "proj-a", false),
		makeVerifierJob("tide-verifier-task-panel-a-1-seat2", "default", "proj-a", false),
		// Panel B's seats — a DIFFERENT panel's in-flight Jobs, must count
		// against panel A's admission.
		makeVerifierJob("tide-verifier-task-panel-b-1-seat0", "default", "proj-a", false),
		makeVerifierJob("tide-verifier-task-panel-b-1-seat1", "default", "proj-a", false),
	}
	c := newFakeClientForController(t, objs...)
	sharedPrefix := "tide-verifier-task-panel-a-1"

	inFlight, err := panelAdmissionInFlight(context.Background(), c, "default", "proj-a", sharedPrefix)
	if err != nil {
		t.Fatalf("panelAdmissionInFlight: %v", err)
	}
	if inFlight != 2 {
		t.Fatalf("panelAdmissionInFlight = %d, want 2 (panel B's 2 seats only; panel A's own 3 seats excluded)", inFlight)
	}

	k := 3
	admissionCap := effectiveVerifierConcurrencyCap(k) // max(2, 3) = 3
	if inFlight+k <= admissionCap {
		t.Errorf("expected panel A to be HELD (otherInFlight=%d + k=%d > cap=%d), but admission math allowed dispatch", inFlight, k, admissionCap)
	}
}

// ---------- verifier dispatch envtest (Plan 06 Task 2, FORWARD half) ----------

// A manager cache can omit every newly-created Job until its watch catches up.
// Admission must use the authoritative reader even across sequential dispatches.
func TestVerifierAdmissionCacheLag(t *testing.T) {
	ctx := context.Background()
	p := newRaceProject("project", 3)
	p.UID = "project-uid"
	base := fake.NewClientBuilder().WithScheme(newFakeClientForController(t).Scheme()).WithObjects(p).Build()
	cached := interceptor.NewClient(base, interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if jobs, ok := list.(*batchv1.JobList); ok {
				jobs.Items = nil
				return nil
			}
			return c.List(ctx, list, opts...)
		},
	})
	deps := newRaceReconcilerDeps()
	deps.VerifierImage = "verifier:test"
	deps.CompletionReader = base
	r := &TaskReconciler{Client: cached, Scheme: base.Scheme(), Deps: deps}
	for i := range 3 {
		task := newRaceTask(types.UID(fmt.Sprintf("task-%d", i)), fmt.Sprintf("task-%d", i))
		task.Status.Attempt = 1
		result, _, err := r.dispatchVerifier(ctx, task, p)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 && result.RequeueAfter == 0 {
			t.Error("third verifier was not deferred under cache lag")
		}
	}
	var jobs batchv1.JobList
	if err := base.List(ctx, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 2 {
		t.Fatalf("admitted %d verifier Jobs, want 2", len(jobs.Items))
	}
}

// Delaying Create opens the List/Create race even with an uncached reader.
func TestVerifierAdmissionConcurrent(t *testing.T) {
	ctx := context.Background()
	p := newRaceProject("project", 3)
	p.UID = "project-uid"
	base := fake.NewClientBuilder().WithScheme(newFakeClientForController(t).Scheme()).WithObjects(p).Build()
	c := interceptor.NewClient(base, interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if _, ok := obj.(*batchv1.Job); ok {
				time.Sleep(50 * time.Millisecond)
			}
			return c.Create(ctx, obj, opts...)
		},
	})
	deps := newRaceReconcilerDeps()
	deps.VerifierImage = "verifier:test"
	deps.CompletionReader = base
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Go(func() {
			<-start
			r := &TaskReconciler{Client: c, Scheme: base.Scheme(), Deps: deps}
			task := newRaceTask(types.UID(fmt.Sprintf("task-%d", i)), fmt.Sprintf("task-%d", i))
			task.Status.Attempt = 1
			if _, _, err := r.dispatchVerifier(ctx, task, p); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	var jobs batchv1.JobList
	if err := base.List(ctx, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 2 {
		t.Fatalf("admitted %d concurrent verifier Jobs, want 2", len(jobs.Items))
	}
}

func TestVerifierAdmissionOtherTiersCacheLag(t *testing.T) {
	for _, tier := range []string{"plan", "level", "panel", "filter", "tournament"} {
		t.Run(tier, func(t *testing.T) {
			ctx := context.Background()
			p := newTournamentTestProject("project")
			reduce := newTournamentReduceFixture("reduce", 2)
			candidates := []tideprojectv1alpha3.Task{
				*newTournamentCandidateFixture("candidate-0", 0),
				*newTournamentCandidateFixture("candidate-1", 1),
			}
			base := fake.NewClientBuilder().WithScheme(fakeSchemeWithAll(t)).WithObjects(
				p, reduce, &candidates[0], &candidates[1],
				makeVerifierJob("busy-0", "default", p.Name, false),
				makeVerifierJob("busy-1", "default", p.Name, false),
			).WithStatusSubresource(reduce).Build()
			cached := interceptor.NewClient(base, interceptor.Funcs{
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if jobs, ok := list.(*batchv1.JobList); ok {
						jobs.Items = nil
						return nil
					}
					return c.List(ctx, list, opts...)
				},
			})
			r := newTournamentTestReconciler(cached, base.Scheme(), nil)
			r.Deps.CompletionReader = base
			r.Deps.ReserveEstimateCents = 25
			plannerDeps := PlannerReconcilerDeps{
				VerifierImage: "verifier:test", CompletionReader: base, SigningKey: r.Deps.SigningKey,
				ReserveEstimateCents: 25, Reservations: r.Deps.Reservations,
			}
			seats := []pkgdispatch.VerifyPanelSeat{{Vendor: "anthropic"}, {Vendor: "anthropic"}}
			var err error
			var reserved bool
			switch tier {
			case "plan":
				plan := &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "default", UID: "plan-uid"}}
				pr := &PlanReconciler{Client: cached, Scheme: base.Scheme(), Deps: plannerDeps}
				_, reserved, err = pr.dispatchPlanVerifier(ctx, plan, p)
			case "level":
				phase := &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "default", UID: "phase-uid"}}
				_, err = dispatchLevelVerifier(ctx, cached, base.Scheme(), plannerDeps, p,
					levelVerifyTarget{Obj: phase, Level: "phase", Conditions: &phase.Status.Conditions,
						PhasePtr: &phase.Status.Phase, LoopStatus: &phase.Status.LoopStatus}, lockedVerificationSpec())
			case "panel":
				_, reserved, err = r.dispatchVerifyPanel(ctx, reduce, p, 1, "panel", seats)
			case "filter":
				_, err = r.dispatchTidepoolFilter(ctx, reduce, p, candidates)
			case "tournament":
				_, err = r.dispatchTournamentPanel(ctx, reduce, p, candidates, seats)
			}
			if err != nil {
				t.Fatal(err)
			}
			if reserved || r.Deps.Reservations.TotalReserved() != 0 {
				t.Fatal("cap-hit dispatch reserved budget")
			}
			var jobs batchv1.JobList
			if err := base.List(ctx, &jobs); err != nil {
				t.Fatal(err)
			}
			if len(jobs.Items) != 2 {
				t.Fatalf("%s admitted new verifier Jobs through a saturated cap: got %d total", tier, len(jobs.Items))
			}
		})
	}
}

// newVerifyDispatchTaskReconciler mirrors task_controller_test.go's
// newTaskReconciler but adds the Phase 51 fields dispatchVerifier needs
// (VerifierImage, a fresh ReservationStore + a positive ReserveEstimateCents
// so the D-05/Pitfall-6 no-leak assertions are meaningful).
//
// Phase 53 D-04: VerifyDefaults carries a task-level chart Enabled:true
// default, mirroring the real fresh-install posture (53-CONTEXT D-03: task
// ON by default) — this whole test suite's fixtures author task.Spec.
// Verification directly (a Task-level authored contract), never
// Project.Spec.Verification.Task (the Project-scope entry
// verificationEnabledForLevel's OWN authored tier checks), so without a
// chart default here every Locked contract would silently fall through to
// the no-contract Succeeded path pre-existing behavioral assertions rely on
// NOT happening (D-04's own instruction: give existing fixtures a chart
// default so behavior keeps passing on its original terms).
func newVerifyDispatchTaskReconciler(envReader podjob.EnvelopeReader) *TaskReconciler {
	return &TaskReconciler{
		Client: mgrClient,
		Scheme: k8sClient.Scheme(),
		Deps: TaskReconcilerDeps{
			Dispatcher:     &stubDispatcher{},
			Budget:         testBudgetStore,
			Defaults:       testBudgetDefaults,
			SigningKey:     testSigningKey,
			CredproxyImage: testCredproxyImage,
			EnvReader:      envReader,
			HelmProviderDefaults: ProviderDefaults{
				Image: testSubagentImage,
			},
			VerifierImage:        "tide-langgraph-verifier:test",
			Reservations:         budget.NewReservationStore(),
			ReserveEstimateCents: 500,
			VerifyDefaults: VerifyDefaults{Levels: map[string]pkgdispatch.LevelVerifyDefault{
				"task": {Enabled: true},
			}},
		},
	}
}

// makeVerifyTask creates a Task carrying the given VerificationSpec (in
// addition to every other required TaskSpec field) and the
// tideproject.k8s/project label makeTask stamps for the resolveProject
// fast-path. Waits for cache sync before returning.
func makeVerifyTask(name, planRef, projectName string, v tideprojectv1alpha3.VerificationSpec) *tideprojectv1alpha3.Task {
	t := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{"tideproject.k8s/project": projectName},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/test/children/" + name + ".json",
			Verification:        v,
		},
	}
	Expect(k8sClient.Create(context.Background(), t)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
	return t
}

// completeExecutorJob patches task to Running and marks the deterministic
// executor Job (JobComplete=True) so the next Reconcile call reaches
// handleJobCompletion via checkRunningState. reconcileWithRetry's own
// dispatch pass already created the real executor Job (via BuildJobSpec, the
// SAME path production dispatch uses) — this only Gets it and completes it,
// mirroring task_controller_test.go's own completion-simulation pattern but
// idempotent against the Job dispatch already having happened. Returns the
// attempt number the Job was dispatched under.
func completeExecutorJob(ctx context.Context, task *tideprojectv1alpha3.Task) int {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseRunning
	now := metav1.Now()
	task.Status.StartedAt = &now
	ExpectWithOffset(1, k8sClient.Status().Patch(ctx, task, patch)).To(Succeed())

	attempt := task.Status.Attempt
	if attempt == 0 {
		attempt = 1
	}
	jobName := podjob.JobName(task.UID, attempt)
	var job batchv1.Job
	if err := k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job); apierrors.IsNotFound(err) {
		job = batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      jobName,
				Namespace: "default",
				Labels: map[string]string{
					"tideproject.k8s/task-uid": string(task.UID),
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
		ExpectWithOffset(1, k8sClient.Create(ctx, &job)).To(Succeed())
	} else {
		ExpectWithOffset(1, err).NotTo(HaveOccurred())
	}
	jobPatch := client.MergeFrom(job.DeepCopy())
	completeJobStatus(&job)
	ExpectWithOffset(1, k8sClient.Status().Patch(ctx, &job, jobPatch)).To(Succeed())
	// The reconciler reads through the manager cache. API-server writes above
	// do not guarantee that its next read sees either status update yet.
	EventuallyWithOffset(1, func(g Gomega) {
		var cachedTask tideprojectv1alpha3.Task
		g.Expect(mgrClient.Get(ctx, client.ObjectKeyFromObject(task), &cachedTask)).To(Succeed())
		g.Expect(cachedTask.ResourceVersion).To(Equal(task.ResourceVersion))
		var cachedJob batchv1.Job
		g.Expect(mgrClient.Get(ctx, client.ObjectKeyFromObject(&job), &cachedJob)).To(Succeed())
		g.Expect(cachedJob.ResourceVersion).To(Equal(job.ResourceVersion))
	}, 5*time.Second, 50*time.Millisecond).Should(Succeed())
	return attempt
}

// completeJobStatus stamps a VALID terminal (Complete) status onto job. k8s
// >=1.34 Job validation rejects a Complete=True condition unless the Job also
// carries a SuccessCriteriaMet=True condition and both startTime and
// completionTime — so patching only {Complete=True} (the pre-1.34 shortcut)
// now fails apiserver validation with "cannot set Complete=True condition
// without the SuccessCriteriaMet=true condition". isJobTerminal still reads
// this as terminal (it keys on JobComplete=True).
func completeJobStatus(job *batchv1.Job) {
	now := metav1.Now()
	job.Status.StartTime = &now
	job.Status.CompletionTime = &now
	job.Status.Conditions = []batchv1.JobCondition{
		{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue},
		{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
	}
}

// decodeEnvelopeIn extracts and decodes the EnvelopeIn a Job's envelope
// carrier (the envelope-writer, or a Stage worker) was built to write (the
// base64-encoded ENVELOPE_IN_B64 env var — BuildJobSpec's own wire format).
func decodeEnvelopeIn(job *batchv1.Job) pkgdispatch.EnvelopeIn {
	var envInB64 string
	carrier, err := podjob.EnvelopeCarrier(&job.Spec.Template.Spec)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	for _, e := range carrier.Env {
		if e.Name == "ENVELOPE_IN_B64" {
			envInB64 = e.Value
		}
	}
	ExpectWithOffset(1, envInB64).NotTo(BeEmpty(), "the envelope carrier must carry ENVELOPE_IN_B64")
	raw, err := base64.StdEncoding.DecodeString(envInB64)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	var envIn pkgdispatch.EnvelopeIn
	ExpectWithOffset(1, json.Unmarshal(raw, &envIn)).To(Succeed())
	return envIn
}

var _ = Describe("Task loop: verifier dispatch (Phase 51 Plan 06, VerifierDispatch)", Label("envtest", "phase51", "verifier-dispatch"), func() {
	ctx := context.Background()

	It("dispatches an independent verifier Job with the locked contract, resolved vendor, and lockedSHA stamped", func() {
		const projName = "vd-proj-contract"
		const planRef = "vd-plan-contract"
		const taskName = "vd-task-contract"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		// Stamp a fake LastPushedSHA so TASK-01's LockedSHA propagation is
		// observable, and wait for the reconciler's cached client to see it.
		var proj tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &proj)).To(Succeed())
		gp := client.MergeFrom(proj.DeepCopy())
		const wantLockedSHA = "deadbeefcafefeed00000000000000000000000"
		proj.Status.Git.LastPushedSHA = wantLockedSHA
		Expect(k8sClient.Status().Patch(ctx, &proj, gp)).To(Succeed())
		Eventually(func() string {
			var p tideprojectv1alpha3.Project
			if err := mgrClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &p); err != nil {
				return ""
			}
			return p.Status.Git.LastPushedSHA
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(wantLockedSHA))

		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase:             "Locked",
			Version:           1,
			GateCommand:       "make test-verify",
			Commands:          []string{"make lint"},
			RequiredArtifacts: []string{"pkg/foo/foo.go"},
			MaxIterations:     3,
			OnExhaustion:      "requireApproval",
		})
		defer cleanupTask(taskName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID:     string(task.UID),
			ExitCode:    0,
			Result:      "success",
			CompletedAt: time.Now(),
			Usage:       pkgdispatch.Usage{InputTokens: 100, OutputTokens: 50, EstimatedCostCents: 10},
		})

		attempt := completeExecutorJob(ctx, task)

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying),
			"a contract-bearing Task must transition to Verifying, never Succeeded, on executor exit-0 (EXEC-04)")
		Expect(task.Status.LockedSHA).To(Equal(wantLockedSHA))
		Expect(task.Status.LoopStatus.EffectiveMaxIterations).To(Equal(int32(3)),
			"WR-01: the Verifying entry must stamp ResolveLoopPolicy's resolved MaxIterations into LoopStatus so read-only consumers surface the effective bound")

		verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var verifierJob batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName, Namespace: "default"}, &verifierJob)).To(Succeed())
		Expect(verifierJob.Labels["tideproject.k8s/role"]).To(Equal("verifier"))
		Expect(verifierJob.Labels["tideproject.k8s/project"]).To(Equal(projName))
		Expect(verifierJob.Labels["tideproject.k8s/task-uid"]).To(Equal(string(task.UID)))

		envIn := decodeEnvelopeIn(&verifierJob)
		Expect(envIn.Role).To(Equal("verifier"))
		// Phase 54 D-01/D-07: the verifier envelope now carries the REAL
		// resolved provider entity (resolveVerifierVendor), never the
		// "langgraph" framework literal — the Project here has no
		// Subagent.Vendor configured, so resolution falls through to the
		// compiled "anthropic" default (resolveVendor's D-02 fallback).
		Expect(envIn.Provider.Vendor).To(Equal("anthropic"))
		Expect(envIn.Verify).NotTo(BeNil())
		Expect(envIn.Verify.GateCommand).To(Equal("make test-verify"))
		Expect(envIn.Verify.Commands).To(Equal([]string{"make test-verify", "make lint"}),
			"Commands must be the resolved ordered union [gateCommand]++spec.Commands")
		Expect(envIn.Verify.RequiredArtifacts).To(Equal([]string{"pkg/foo/foo.go"}))
		Expect(envIn.Prompt).To(ContainSubstring("make test-verify"),
			"the prompt must be rendered controller-side via task_verifier.tmpl")
		// ME-02/EVAL-04: the "Original task instruction" section must carry the
		// executor's task-intent path (not the empty self-referential envIn.Prompt),
		// so the verifier judges the candidate against the task intent.
		Expect(task.Spec.PromptPath).NotTo(BeEmpty())
		Expect(envIn.Prompt).To(ContainSubstring(task.Spec.PromptPath),
			"the rendered verifier prompt must carry the executor's original task-instruction path")
	})

	// 54-05 SC3 live-proof regression (see task_dispatch_traceparent_test.go
	// for the executor-dispatch analog this mirrors): the live proof found
	// dispatchVerifier's BuildOptions never stamped TraceParent, so a
	// self-instrumenting verifier's native OpenInference spans exported as
	// orphan trace roots instead of parenting under Plan's persisted span —
	// the same parent emitEvaluatorSpanForVerifier already uses for the
	// coarse evaluator span, which is what makes native spans and the coarse
	// span land as siblings rather than nested or double-parented.
	It("stamps the verifier Job's TRACEPARENT from the parent Plan's persisted span ID (54-05 fix)", func() {
		const projName = "vd-proj-traceparent"
		const planName = "vd-plan-traceparent"
		const taskName = "vd-task-traceparent"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		makePlan(planName, "nonexistent-phase", "Validated")
		defer func() {
			plan := &tideprojectv1alpha3.Plan{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, plan); err == nil {
				plan.Finalizers = nil
				_ = k8sClient.Update(ctx, plan)
				_ = k8sClient.Delete(ctx, plan)
			}
		}()

		// Seed the Plan's own persisted span ID — the parent value
		// dispatchVerifier must read via traceparentForLevel (mirrors
		// task_dispatch_traceparent_test.go's identical setup for the
		// executor-dispatch hop).
		var plan tideprojectv1alpha3.Plan
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &plan)).To(Succeed())
		planPatch := client.MergeFrom(plan.DeepCopy())
		plan.Status.PlanTraceSpanID = seededParentSpanIDHex
		Expect(k8sClient.Status().Patch(ctx, &plan, planPatch)).To(Succeed())
		Eventually(func(g Gomega) {
			var synced tideprojectv1alpha3.Plan
			g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &synced)).To(Succeed())
			g.Expect(synced.Status.PlanTraceSpanID).To(Equal(seededParentSpanIDHex))
		}, 5*time.Second, 50*time.Millisecond).Should(Succeed())

		task := makeVerifyTask(taskName, planName, projName, tideprojectv1alpha3.VerificationSpec{
			Phase:         "Locked",
			Version:       1,
			GateCommand:   "make test-verify",
			MaxIterations: 1,
			OnExhaustion:  "requireApproval",
		})
		defer cleanupTask(taskName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID:     string(task.UID),
			ExitCode:    0,
			Result:      "success",
			CompletedAt: time.Now(),
			Usage:       pkgdispatch.Usage{InputTokens: 100, OutputTokens: 50, EstimatedCostCents: 10},
		})

		attempt := completeExecutorJob(ctx, task)
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying),
			"a contract-bearing Task must transition to Verifying before the verifier Job dispatches")

		var proj tideprojectv1alpha3.Project
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &proj)).To(Succeed())
		expectedTID, tErr := otelai.TraceIDFromUID(string(proj.UID))
		Expect(tErr).NotTo(HaveOccurred())
		expectedTraceParent := fmt.Sprintf("00-%s-%s-01", expectedTID.String(), seededParentSpanIDHex)

		verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var verifierJob batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName, Namespace: "default"}, &verifierJob)).To(Succeed())
		Expect(verifierJob.Spec.Template.Spec.Containers).NotTo(BeEmpty())
		subagent := verifierJob.Spec.Template.Spec.Containers[0]
		var gotVal string
		var found bool
		for _, e := range subagent.Env {
			if e.Name == "TRACEPARENT" {
				found = true
				gotVal = e.Value
			}
		}
		Expect(found).To(BeTrue(), "verifier subagent container missing TRACEPARENT env var")
		Expect(gotVal).To(Equal(expectedTraceParent),
			"the verifier Job's TRACEPARENT must derive from the SAME parent Plan span emitEvaluatorSpanForVerifier uses for the coarse evaluator span, so native and coarse spans land as siblings, not orphan roots")
	})

	It("preserves the legacy exit-0 -> Succeeded path for a Task with no verification contract (OQ2)", func() {
		const projName = "vd-proj-nocontract"
		const planRef = "vd-plan-nocontract"
		const taskName = "vd-task-nocontract"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{})
		defer cleanupTask(taskName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID:     string(task.UID),
			ExitCode:    0,
			Result:      "success",
			CompletedAt: time.Now(),
		})

		attempt := completeExecutorJob(ctx, task)

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"a contract-less Task must keep the pre-Phase-51 exit-0 -> Succeeded path")

		verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var verifierJob batchv1.Job
		err = k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName, Namespace: "default"}, &verifierJob)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "no verifier Job may be created for a contract-less Task")
	})

	It("leaves a contract-bearing Task parked in Verifying (no unschedulable Job) when VerifierImage is empty (LO-01)", func() {
		const projName = "vd-proj-noimage"
		const planRef = "vd-plan-noimage"
		const taskName = "vd-task-noimage"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify",
		})
		defer cleanupTask(taskName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchTaskReconciler(envReader)
		r.Deps.VerifierImage = "" // TIDE_VERIFIER_IMAGE unset (dev cluster / no chart)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "success", CompletedAt: time.Now(),
		})
		attempt := completeExecutorJob(ctx, task)
		waitForJobTerminalInCache(ctx, podjob.JobName(task.UID, attempt))

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying),
			"an empty VerifierImage must leave the Task benignly parked in Verifying, not Failed")

		verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var verifierJob batchv1.Job
		err = k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName, Namespace: "default"}, &verifierJob)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "an empty VerifierImage must NOT create an unschedulable verifier Job")
	})

	It("defers verifier dispatch at the ESC-04 concurrency cap without leaking a reservation (Pitfall 6)", func() {
		const projName = "vd-proj-caphit"
		const planRef = "vd-plan-caphit"
		const taskName = "vd-task-caphit"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase:       "Locked",
			Version:     1,
			GateCommand: "make test-verify",
		})
		defer cleanupTask(taskName)

		// Saturate the ESC-04 cap with defaultVerifierConcurrencyCap dummy
		// non-terminal verifier Jobs for this project — unrelated to
		// taskName, so verifierInFlightCount's self-exclusion never applies
		// to them.
		fillerJobs := make([]*batchv1.Job, 0, defaultVerifierConcurrencyCap)
		for i := range defaultVerifierConcurrencyCap {
			filler := makeVerifierJob(fmt.Sprintf("vd-verifier-filler-%d", i), "default", projName, false)
			Expect(k8sClient.Create(ctx, filler)).To(Succeed())
			fillerJobs = append(fillerJobs, filler)
		}
		defer func() {
			for _, j := range fillerJobs {
				_ = k8sClient.Delete(ctx, j)
			}
		}()
		// dispatchVerifier's cap check reads via r.Client (mgrClient, the
		// CACHED client) — wait for the informer cache to observe every
		// filler Job before triggering dispatch, or the cap check races the
		// cache and under-counts (flaky false-negative on the deferral).
		Eventually(func() int {
			var jobs batchv1.JobList
			if err := mgrClient.List(ctx, &jobs, client.InNamespace("default"),
				client.MatchingLabels{"tideproject.k8s/role": "verifier", "tideproject.k8s/project": projName}); err != nil {
				return -1
			}
			return len(jobs.Items)
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(defaultVerifierConcurrencyCap))

		envReader := newMapEnvReader()
		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID:     string(task.UID),
			ExitCode:    0,
			Result:      "success",
			CompletedAt: time.Now(),
		})

		attempt := completeExecutorJob(ctx, task)

		// Same cache-race class as the filler-Job Eventually above (and the
		// level_verify_dispatch_test.go:682 advisory): the suite manager's own
		// TaskReconciler can interleave with this direct Reconcile call around
		// the executor-Job completion edge, yielding a transient zero-requeue
		// pass. Re-reconcile until the cap deferral is observed — a REAL cap
		// leak still fails below on the Job-existence assertion, which
		// tolerates no verifier Job at any point.
		Eventually(func(g Gomega) {
			result, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(result.RequeueAfter).To(Equal(10*time.Second),
				"a cap-hit verifier dispatch must defer via requeue, never error or block")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying))

		verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var verifierJob batchv1.Job
		err := k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName, Namespace: "default"}, &verifierJob)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "no verifier Job may be created while the ESC-04 cap is saturated")

		Expect(r.Deps.Reservations.TotalReserved()).To(Equal(int64(0)),
			"the executor's own reservation must settle (not leak) when the verifier dispatch defers on the cap, per Pitfall 6")
	})
})

// panelK3TestConfig is a K=3 panel with distinct lenses; two seats leave
// vendor/model empty (must fall through to the chart-then-borrow
// resolver) and one seat overrides Model — proves the override tier
// dispatches correctly, not just the chart-fallback tier.
//
// Phase 58 code review WR-03: every panel seat vendor must pass the SAME
// D-06 enabled-vendor gate as every other dispatch chokepoint
// (pkg/dispatch.enabledVendors — "anthropic" only today); an unsupported
// override now parks the WHOLE panel before any seat Job is created
// (dispatchVerifyPanel), so this shared fixture — consumed by every live
// K3 dispatch spec in this file and task_verify_loop_test.go — can no
// longer carry an unsupported "openai" seat without every consuming spec
// parking instead of dispatching. Cross-vendor two-tier resolution
// correctness is independently pinned at the pure-function level by
// TestResolveVerifyPanelSeats_K3_FillsVendorModelFromResolver_CarriesLens
// (never reaches the dispatch-time gate); WR-03's own gate-park behavior
// is proven by TestVerifyPanelDispatch_UnsupportedSeatVendor_ParksBeforeAnySeatDispatches.
func panelK3TestConfig() *pkgdispatch.VerifyPanel {
	return &pkgdispatch.VerifyPanel{
		K: 3,
		Seats: []pkgdispatch.VerifyPanelSeat{
			{Lens: "security-focused"},
			{Model: "claude-opus-5", Lens: "adversarial"},
			{Lens: "spec-fidelity"},
		},
		Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1},
	}
}

// newVerifyPanelDispatchTaskReconciler mirrors newVerifyDispatchTaskReconciler
// but configures the Task-level chart Panel (Phase 58 FAN-03 plan 58-03).
func newVerifyPanelDispatchTaskReconciler(envReader podjob.EnvelopeReader, panel *pkgdispatch.VerifyPanel) *TaskReconciler {
	r := newVerifyDispatchTaskReconciler(envReader)
	r.Deps.VerifyDefaults.Levels["task"] = pkgdispatch.LevelVerifyDefault{
		Enabled: true,
		Panel:   panel,
	}
	return r
}

var _ = Describe("Task loop: verify panel dispatch (Phase 58 FAN-03 plan 58-03, VerifyPanelDispatch)", Label("envtest", "phase58", "verify-panel-dispatch"), func() {
	ctx := context.Background()

	// dispatchK3Panel creates a fresh project+task, drives the reconciler
	// through executor-success -> Verifying -> panel dispatch, and returns
	// the task, dispatch attempt, the three seat Jobs (index-aligned with
	// panelK3TestConfig's own Seats order), the reconciler (so a caller can
	// drive a second Reconcile against the SAME Reservations store), and a
	// cleanup func.
	dispatchK3Panel := func(projName, planRef, taskName string) (*tideprojectv1alpha3.Task, int, [3]batchv1.Job, *TaskReconciler, func()) {
		makeProjectForTask(projName)
		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase:       "Locked",
			Version:     1,
			GateCommand: "make test-verify",
		})
		cleanup := func() {
			cleanupTask(taskName)
			cleanupProject(projName)
		}

		envReader := newMapEnvReader()
		r := newVerifyPanelDispatchTaskReconciler(envReader, panelK3TestConfig())
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		ExpectWithOffset(1, reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		ExpectWithOffset(1, k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "success", CompletedAt: time.Now(),
		})
		attempt := completeExecutorJob(ctx, task)

		// Same documented cache-race class as the k<=1 concurrency-cap spec
		// above (Pitfall 6) and level_verify_dispatch_test.go:682 — the
		// suite manager's own background TaskReconciler can interleave
		// around the executor-Job completion edge, yielding a transient
		// pass that hasn't yet observed completion. Re-reconcile until the
		// panel dispatch is observed; a REAL dispatch failure still fails
		// below on the seat-Job-existence assertion.
		EventuallyWithOffset(1, func(g Gomega) {
			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
			g.Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying),
				"a K>1 panel Task must transition to Verifying exactly like the k<=1 path")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		baseName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var seatJobs [3]batchv1.Job
		for i := range 3 {
			seatName := fmt.Sprintf("%s-seat%d", baseName, i)
			ExpectWithOffset(1, k8sClient.Get(ctx, types.NamespacedName{Name: seatName, Namespace: "default"}, &seatJobs[i])).To(Succeed(),
				"seat %d Job %q must exist", i, seatName)
		}
		return task, attempt, seatJobs, r, cleanup
	}

	It("K3 creates three distinct seat Jobs: distinct verify-seat labels, distinct rendered prompts, distinct provider", func() {
		task, attempt, seatJobs, _, cleanup := dispatchK3Panel("vpd-proj-k3", "vpd-plan-k3", "vpd-task-k3")
		defer cleanup()

		for i := range 3 {
			Expect(seatJobs[i].Labels[owner.LabelVerifySeat]).To(Equal(strconv.Itoa(i)))
			Expect(seatJobs[i].Labels["tideproject.k8s/role"]).To(Equal("verifier"))
			Expect(seatJobs[i].Labels[owner.LabelProject]).To(Equal("vpd-proj-k3"))
		}

		// A K>1 panel must never ALSO create the plain (non-seat) Job name.
		baseName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var plain batchv1.Job
		err := k8sClient.Get(ctx, types.NamespacedName{Name: baseName, Namespace: "default"}, &plain)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "a K>1 panel must never ALSO create the plain (non-seat) Job name")

		wantLens := []string{"security-focused", "adversarial", "spec-fidelity"}
		// WR-03 (Phase 58 code review): every seat's resolved vendor must be
		// D-06-enabled, so this fixture's every seat resolves to "anthropic"
		// today (see panelK3TestConfig's doc comment) — the distinct-provider
		// two-tier resolution proof lives at the pure-function level in
		// TestResolveVerifyPanelSeats_K3_FillsVendorModelFromResolver_CarriesLens.
		wantVendor := []string{"anthropic", "anthropic", "anthropic"}
		var prompts [3]string
		for i := range 3 {
			envIn := decodeEnvelopeIn(&seatJobs[i])
			Expect(envIn.Verify).NotTo(BeNil())
			Expect(envIn.Verify.Lens).To(Equal(wantLens[i]), "seat %d Lens", i)
			Expect(envIn.Provider.Vendor).To(Equal(wantVendor[i]), "seat %d Vendor", i)
			Expect(envIn.Prompt).To(ContainSubstring(wantLens[i]), "seat %d rendered prompt must carry its own Lens text", i)
			prompts[i] = envIn.Prompt
		}
		Expect(prompts[1]).NotTo(Equal(prompts[0]), "distinct seats must render distinct prompts")
		Expect(prompts[1]).NotTo(Equal(prompts[2]), "distinct seats must render distinct prompts")
		Expect(decodeEnvelopeIn(&seatJobs[1]).Provider.Model).To(Equal("claude-opus-5"), "seat 1's Model override must dispatch even when Vendor is not overridden")
	})

	It("all seats are ReadOnly: root filesystem read-only and the primary workspace mount read-only, identical to seat 0", func() {
		_, _, seatJobs, _, cleanup := dispatchK3Panel("vpd-proj-readonly", "vpd-plan-readonly", "vpd-task-readonly")
		defer cleanup()

		for i := range 3 {
			subagent := seatJobs[i].Spec.Template.Spec.Containers[0]
			Expect(subagent.SecurityContext).NotTo(BeNil(), "seat %d", i)
			Expect(subagent.SecurityContext.ReadOnlyRootFilesystem).NotTo(BeNil(), "seat %d", i)
			Expect(*subagent.SecurityContext.ReadOnlyRootFilesystem).To(BeTrue(), "seat %d must have ReadOnlyRootFilesystem", i)

			var primaryMount *corev1.VolumeMount
			for j := range subagent.VolumeMounts {
				if subagent.VolumeMounts[j].MountPath == "/workspace" {
					primaryMount = &subagent.VolumeMounts[j]
				}
			}
			Expect(primaryMount).NotTo(BeNil(), "seat %d missing primary /workspace mount", i)
			Expect(primaryMount.ReadOnly).To(BeTrue(), "seat %d primary /workspace mount must be ReadOnly", i)
		}
	})

	It("atomic admission: a second panel is held (no partial dispatch) while another panel's seats occupy the whole-panel cap", func() {
		const projName = "vpd-proj-atomic"
		makeProjectForTask(projName)
		defer cleanupProject(projName)

		// Saturate the whole-panel cap (max(defaultVerifierConcurrencyCap, 3) == 3)
		// with 3 filler verifier Jobs unrelated to the panel's own name prefix.
		fillerJobs := make([]*batchv1.Job, 0, 3)
		for i := range 3 {
			filler := makeVerifierJob(fmt.Sprintf("vpd-verifier-filler-%d", i), "default", projName, false)
			Expect(k8sClient.Create(ctx, filler)).To(Succeed())
			fillerJobs = append(fillerJobs, filler)
		}
		defer func() {
			for _, j := range fillerJobs {
				_ = k8sClient.Delete(ctx, j)
			}
		}()
		Eventually(func() int {
			var jobs batchv1.JobList
			if err := mgrClient.List(ctx, &jobs, client.InNamespace("default"),
				client.MatchingLabels{"tideproject.k8s/role": "verifier", "tideproject.k8s/project": projName}); err != nil {
				return -1
			}
			return len(jobs.Items)
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(3))

		const planRef = "vpd-plan-atomic"
		const taskName = "vpd-task-atomic"
		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify",
		})
		defer cleanupTask(taskName)

		envReader := newMapEnvReader()
		r := newVerifyPanelDispatchTaskReconciler(envReader, panelK3TestConfig())
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "success", CompletedAt: time.Now(),
		})
		attempt := completeExecutorJob(ctx, task)

		Eventually(func(g Gomega) {
			result, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(result.RequeueAfter).To(Equal(10*time.Second),
				"a cap-hit panel dispatch must defer via requeue, never error, never a partial dispatch")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		baseName := podjob.VerifierJobName("task", string(task.UID), attempt)
		for i := range 3 {
			var seatJob batchv1.Job
			err := k8sClient.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("%s-seat%d", baseName, i), Namespace: "default"}, &seatJob)
			Expect(apierrors.IsNotFound(err)).To(BeTrue(), "no seat Job (including seat %d) may exist while the whole-panel cap is saturated — no partial dispatch", i)
		}
	})

	It("reservation is incremental: a second reconcile does not grow ReservedFor(task.UID) beyond k*estimate", func() {
		task, _, _, r, cleanup := dispatchK3Panel("vpd-proj-reserve", "vpd-plan-reserve", "vpd-task-reserve")
		defer cleanup()

		wantTotal := int64(3) * r.Deps.ReserveEstimateCents
		Expect(r.Deps.Reservations.ReservedFor(string(task.UID))).To(Equal(wantTotal),
			"first dispatch must reserve exactly k*estimate")

		name := types.NamespacedName{Name: task.Name, Namespace: "default"}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(r.Deps.Reservations.ReservedFor(string(task.UID))).To(Equal(wantTotal),
			"a re-reconcile of an already-dispatched panel must not grow the reservation past k*estimate (D-13 incremental idempotent pattern)")
	})

	It("no panel: k<=1 dispatch is byte-identical — single Job name has no -seat suffix and no verify-seat label", func() {
		const projName = "vpd-proj-nopanel"
		const planRef = "vpd-plan-nopanel"
		const taskName = "vpd-task-nopanel"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify",
		})
		defer cleanupTask(taskName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchTaskReconciler(envReader) // no panel config — the plain reconciler
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "success", CompletedAt: time.Now(),
		})
		attempt := completeExecutorJob(ctx, task)

		verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)
		var verifierJob batchv1.Job
		// Same documented cache-race class as the K3 setup helper above
		// (Pitfall 6 / level_verify_dispatch_test.go:682) — re-reconcile
		// until the verifier Job is observed.
		Eventually(func(g Gomega) {
			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName, Namespace: "default"}, &verifierJob)).To(Succeed())
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		Expect(verifierJob.Labels).NotTo(HaveKey(owner.LabelVerifySeat),
			"a k<=1 dispatch must carry NO verify-seat label — byte-identical to pre-Phase-58 behavior")

		var seat0 batchv1.Job
		err := k8sClient.Get(ctx, types.NamespacedName{Name: verifierJobName + "-seat0", Namespace: "default"}, &seat0)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "k<=1 must never create a -seat0 suffixed Job")
	})

	// Phase 58 code review WR-03: dispatchVerifyPanel gated only the panel's
	// BASE resolved vendor — a seat's own Vendor override (the diversity
	// axis the chart schema, D-08, and this phase's own tests advertise)
	// was never checked against the D-06 enabled-vendor set, so an
	// unsupported seat vendor dispatched every time and crashed inside the
	// Python verifier's own SUPPORTED_VENDORS gate — a permanent BLOCKED
	// vote burning real, billable dispatch attempts instead of the benign,
	// operator-visible UnsupportedVendor park every other chokepoint gets.
	It("unsupported per-seat vendor override parks the whole panel before any seat dispatches", func() {
		const projName, planRef, taskName = "vpd-proj-vendor-gate", "vpd-plan-vendor-gate", "vpd-task-vendor-gate"
		makeProjectForTask(projName)
		defer cleanupProject(projName)

		task := makeVerifyTask(taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify",
		})
		defer cleanupTask(taskName)

		// amazon is recognized but NOT enabled (pkg/dispatch.enabledVendors)
		// — the same D-06 gate every other dispatch chokepoint enforces.
		// (Phase 63 PROV-03 enabled "openai" too — this test's own subject is
		// the unsupported-vendor park, so it moved to a vendor that remains
		// unsupported rather than proving nothing.)
		unsupportedPanel := &pkgdispatch.VerifyPanel{
			K: 2,
			Seats: []pkgdispatch.VerifyPanelSeat{
				{}, // falls through to the base (anthropic) vendor
				{Vendor: "amazon", Model: "claude-3-via-bedrock"},
			},
			Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1},
		}
		envReader := newMapEnvReader()
		r := newVerifyPanelDispatchTaskReconciler(envReader, unsupportedPanel)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}

		Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())
		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "success", CompletedAt: time.Now(),
		})
		completeExecutorJob(ctx, task)

		Eventually(func(g Gomega) {
			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
			cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
			g.Expect(cond).NotTo(BeNil(), "an unsupported seat vendor must set ConditionUnsupportedVendor")
			g.Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		baseName := podjob.VerifierJobName("task", string(task.UID), task.Status.Attempt)
		var seat0 batchv1.Job
		err := k8sClient.Get(ctx, types.NamespacedName{Name: baseName + "-seat0", Namespace: "default"}, &seat0)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(),
			"an unsupported per-seat vendor must park BEFORE any seat Job is created — never a partial dispatch that burns real spend on the healthy seats")
	})
})

// countTaskJobs lists every Job (executor + verifier) carrying the given
// Task's UID label, so a spec can assert the Job count is unchanged across
// an approve-driven reconcile (T-52-15: no resurrect-the-executor Job).
func countTaskJobs(ctx context.Context, taskUID string) int {
	var jobs batchv1.JobList
	ExpectWithOffset(1, k8sClient.List(ctx, &jobs, client.InNamespace("default"),
		client.MatchingLabels{"tideproject.k8s/task-uid": taskUID})).To(Succeed())
	return len(jobs.Items)
}

var _ = Describe("Task loop: onExhaustion differentiation at MaxIterations exhaustion (Phase 52 D-08, RequireApproval)", Label("envtest", "phase52", "esc01", "requireapproval"), func() {
	ctx := context.Background()

	It("requireApproval parks at AwaitingApproval (no project halt), then Succeeds on tide approve with no executor re-dispatch", func() {
		const projName, planRef, taskName = "ra-proj-park", "ra-plan-park", "ra-task-park"
		makeProjectForTask(projName)
		defer cleanupProject(projName)

		envReader := newMapEnvReader()
		_, task, attempt := driveToVerifying(ctx, envReader, taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify", MaxIterations: 1, OnExhaustion: "requireApproval",
		})
		defer cleanupTask(taskName)

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "verified", CompletedAt: time.Now(),
			Verdict: &pkgdispatch.GateDecision{
				Verdict:  pkgdispatch.VerdictRepairable,
				Findings: []pkgdispatch.Finding{{Dimension: "correctness", Severity: "advisory"}},
			},
		})
		completeVerifierJob(ctx, task, attempt)

		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval),
			"onExhaustion: requireApproval must park the Task, not freeze the project (D-08)")
		Expect(task.Status.LoopStatus.ExitReason).NotTo(BeEmpty())
		Expect(task.Status.Attempt).To(Equal(attempt), "an exhausted loop must never mint a further attempt")

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &project)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)).To(BeFalse(),
			"a requireApproval park must NOT freeze the project via ConditionVerifyHalt — that is the escalate leg's job")

		jobCountBeforeApprove := countTaskJobs(ctx, string(task.UID))

		// tide approve: write the canonical approve-task annotation (same
		// gates package idiom cmd/tide/approve.go's patchApproveLevel uses).
		var current tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, name, &current)).To(Succeed())
		patch := client.MergeFrom(current.DeepCopy())
		if current.Annotations == nil {
			current.Annotations = map[string]string{}
		}
		current.Annotations[gates.AnnotationApprovePrefix+"task"] = "true"
		Expect(k8sClient.Patch(ctx, &current, patch)).To(Succeed())

		// gateChecks' Step 1b reads via r.Client (mgrClient, the CACHED
		// client) — wait for the informer cache to observe the annotation
		// before reconciling, or the check races the cache (51-06-SUMMARY.md's
		// own documented cap-hit-test fix applies here identically).
		Eventually(func() bool {
			var t tideprojectv1alpha3.Task
			if err := mgrClient.Get(ctx, name, &t); err != nil {
				return false
			}
			return gates.CheckApprove(&t, "task")
		}, 5*time.Second, 50*time.Millisecond).Should(BeTrue())

		// Two logical steps: the first reconcile consumes the annotation and
		// resumes to Running (consumeApproveAndResume); the second hits the
		// post-approval sentinel and closes the loop via
		// markVerifiedSucceeded. Both read/write through r.Client (mgrClient,
		// the CACHED client) — repeatedly reconciling under Eventually (not a
		// fixed-count reconcileWithRetry) absorbs the informer-cache
		// propagation lag between the two steps' own Patch calls, mirroring
		// this file's waitForJobTerminalInCache idiom.
		Eventually(func(g Gomega) {
			_, rErr := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(rErr).NotTo(HaveOccurred())
			g.Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
			g.Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		}, 5*time.Second, 50*time.Millisecond).Should(Succeed(),
			"an approved verify-exhausted Task must proceed to Succeeded — accept-the-findings semantics")
		Expect(task.Status.LoopStatus.ExitReason).To(Equal(tideprojectv1alpha3.ExitApproved))

		_, hasApprove := task.Annotations[gates.AnnotationApprovePrefix+"task"]
		Expect(hasApprove).To(BeFalse(), "the one-shot approve annotation must be consumed")

		Expect(countTaskJobs(ctx, string(task.UID))).To(Equal(jobCountBeforeApprove),
			"the executor must NEVER be re-dispatched after an operator approve-resume (T-52-15)")
	})

	It("explicit onExhaustion: escalate halts VerifyHalted and stamps project-wide ConditionVerifyHalt", func() {
		const projName, planRef, taskName = "ra-proj-escalate", "ra-plan-escalate", "ra-task-escalate"
		makeProjectForTask(projName)
		defer cleanupProject(projName)

		envReader := newMapEnvReader()
		_, task, attempt := driveToVerifying(ctx, envReader, taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify", MaxIterations: 1, OnExhaustion: "escalate",
		})
		defer cleanupTask(taskName)

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "verified", CompletedAt: time.Now(),
			Verdict: &pkgdispatch.GateDecision{
				Verdict:  pkgdispatch.VerdictRepairable,
				Findings: []pkgdispatch.Finding{{Dimension: "correctness", Severity: "advisory"}},
			},
		})
		completeVerifierJob(ctx, task, attempt)

		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted))
		Expect(task.Status.LoopStatus.ExitReason).To(Equal(tideprojectv1alpha3.ExitIterationsExhausted))

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &project)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)).To(BeTrue(),
			"onExhaustion: escalate must freeze the project — the Phase 51 shape, now via the explicit value")
	})

	It("unset onExhaustion defaults to escalate (default-escalate regression pin, D-02)", func() {
		const projName, planRef, taskName = "ra-proj-default", "ra-plan-default", "ra-task-default"
		makeProjectForTask(projName)
		defer cleanupProject(projName)

		envReader := newMapEnvReader()
		_, task, attempt := driveToVerifying(ctx, envReader, taskName, planRef, projName, tideprojectv1alpha3.VerificationSpec{
			Phase: "Locked", Version: 1, GateCommand: "make test-verify", MaxIterations: 1,
		})
		defer cleanupTask(taskName)

		envReader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{
			TaskUID: string(task.UID), ExitCode: 0, Result: "verified", CompletedAt: time.Now(),
			Verdict: &pkgdispatch.GateDecision{
				Verdict:  pkgdispatch.VerdictRepairable,
				Findings: []pkgdispatch.Finding{{Dimension: "correctness", Severity: "advisory"}},
			},
		})
		completeVerifierJob(ctx, task, attempt)

		r := newVerifyDispatchTaskReconciler(envReader)
		name := types.NamespacedName{Name: taskName, Namespace: "default"}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, task)).To(Succeed())
		Expect(task.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted),
			"D-02: unset onExhaustion must remain identical to Phase 51's escalate-only behavior")

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &project)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)).To(BeTrue())
	})
})

func TestVerifierCohortCheckpoint(t *testing.T) {
	for _, fault := range []string{"none", "write_failed", "response_lost", "read_failed", "replaced", "attempt_changed", "legacy_jobs", "invalid_pin", "wrong_project"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			project := newRaceProject("project", 3)
			project.Namespace, project.UID = "test", "project-uid"
			task := newRaceTask("task-uid", "task")
			task.Namespace, task.Status.Attempt = "test", 1
			task.Status.Phase = tideprojectv1alpha3.LevelPhaseVerifying
			original := task.DeepCopy()
			scheme := fakeSchemeWithAll(t)
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).WithStatusSubresource(task).Build()
			if fault == "replaced" {
				task.UID = "replacement"
				if err := base.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if fault == "attempt_changed" {
				task.Status.Attempt = 2
				if err := base.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if fault == "legacy_jobs" {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "legacy", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tideprojectv1alpha3.GroupVersion.WithKind("Task"))}, Labels: map[string]string{"tideproject.k8s/role": "verifier", "tideproject.k8s/attempt": "1"}}}
				if err := base.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if fault == "invalid_pin" || fault == "wrong_project" {
				raw := "broken"
				if fault == "wrong_project" {
					b, err := json.Marshal(verifierCohort{SourceUID: string(task.UID), ProjectUID: "other", Attempt: 1, Panel: pkgdispatch.VerifyPanel{K: 1, Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1}}})
					if err != nil {
						t.Fatal(err)
					}
					raw = string(b)
				}
				task.Annotations = map[string]string{verifierCohortAnnotation: raw}
				if err := base.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			injected := false
			c := interceptor.NewClient(base, interceptor.Funcs{
				Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if fault == "read_failed" {
						return fmt.Errorf("fixture read unavailable")
					}
					return cl.Get(ctx, key, obj, opts...)
				},
				Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					if !injected && (fault == "write_failed" || fault == "response_lost") {
						injected = true
						if fault == "response_lost" {
							if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
								return err
							}
						}
						return fmt.Errorf("fixture interrupted checkpoint")
					}
					return cl.Patch(ctx, obj, patch, opts...)
				},
			})
			deps := newRaceReconcilerDeps()
			deps.EnvReader = &podjob.PodStatusEnvelopeReader{Client: c}
			deps.CompletionReader = c
			deps.VerifyDefaults.Levels = map[string]pkgdispatch.LevelVerifyDefault{"task": {Panel: &pkgdispatch.VerifyPanel{K: 3, Seats: []pkgdispatch.VerifyPanelSeat{{Lens: "correctness"}, {Lens: "security"}, {Lens: "tests"}}, Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 3}}}}
			r := &TaskReconciler{Client: c, Scheme: scheme, Deps: deps}
			panel, err := r.pinVerifierCohort(ctx, original, project)
			if fault != "none" && err == nil {
				t.Fatalf("unproven checkpoint accepted: %+v", panel)
			}
			if fault != "none" && fault != "write_failed" && fault != "response_lost" {
				return
			}
			if fault == "write_failed" || fault == "response_lost" {
				if fault == "response_lost" {
					r.Deps.VerifyDefaults.Levels = nil
				}
				panel, err = r.pinVerifierCohort(ctx, original, project)
			}
			if err != nil || panel.K != 3 {
				t.Fatalf("checkpoint recovery failed: %+v %v", panel, err)
			}
			first, err := json.Marshal(panel)
			if err != nil {
				t.Fatal(err)
			}
			r.Deps.VerifyDefaults.Levels = nil
			panel, err = r.pinVerifierCohort(ctx, original, project)
			if err != nil {
				t.Fatal(err)
			}
			second, err := json.Marshal(panel)
			if err != nil {
				t.Fatal(err)
			}
			if string(first) != string(second) {
				t.Fatalf("configuration changed after checkpoint: %s => %s", first, second)
			}
			panel, err = r.taskVerifierCohort(ctx, original, string(project.UID), true)
			if err != nil || panel.K != 3 || panel.Reduce.MinSuccess != 3 {
				t.Fatalf("completion lost checkpoint: %+v %v", panel, err)
			}
		})
	}
}
