/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/prometheus/client_golang/prometheus/testutil"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	tidemetrics "github.com/jsquirrelz/tide/internal/metrics"
	"github.com/jsquirrelz/tide/internal/owner"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// Debug defect #13b — boundary-push observability + bounded controller-driven
// auto-retry. The boundary push lands the already-integrated run branch on the
// remote AFTER the Project reaches Complete. The retry is bounded
// (maxBoundaryPushAttempts) and surfaced via the non-terminal BoundaryPushed
// condition; Complete is NEVER gated on the push outcome.
var _ = Describe("ProjectReconciler — boundary-push bounded auto-retry (debug #13b)", Label("envtest", "debug13b"), func() {
	ctx := context.Background()

	// reconcileN runs the reconcile loop N times so multi-pass state machines
	// (delete-then-recreate) converge.
	reconcileN := func(r *ProjectReconciler, name string, n int) {
		for range n {
			_, _ = r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: "default"}})
		}
	}

	getProject := func(name string) tideprojectv1alpha3.Project {
		var got tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		return got
	}

	pushJobName := func(uid types.UID) string { return fmt.Sprintf("tide-push-%s", uid) }

	// makeComplete creates a Project, sets it to Complete with a run branch, and
	// (when attempts > 0) seeds the BoundaryPush retry tally so the
	// re-derived-from-status cap path is exercised.
	makeComplete := func(name string, attempts int32) *tideprojectv1alpha3.Project {
		proj := &tideprojectv1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				TargetRepo: "https://github.com/example/test.git",
				Git: &tideprojectv1alpha3.GitConfig{
					RepoURL:        "https://github.com/example/test.git",
					CredsSecretRef: "test-creds",
				},
			},
		}
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})

		got := getProject(name)
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = tideprojectv1alpha3.PhaseComplete
		got.Status.Git.BranchName = "tide/run-" + name + "-1747200000"
		got.Status.BoundaryPush.Attempts = attempts
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return &got
	}

	// makePushJob creates a placeholder push Job owned by the Project.
	makePushJob := func(name, projectName string, uid types.UID) {
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
					Kind:               "Project",
					Name:               projectName,
					UID:                uid,
					Controller:         new(true),
					BlockOwnerDeletion: new(true),
				}},
			},
			Spec: batchv1.JobSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers: []corev1.Container{{
							Name:  pushContainerName,
							Image: "ghcr.io/jsquirrelz/tide-push:test",
						}},
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, job)).To(Succeed())
	}

	// makeStampedPushJob creates a placeholder push Job like makePushJob, but
	// stamps the staged-envelope CSV onto the Job's Annotations at create time —
	// modeling the Defect E / DASH-02 shared single-flight winner that snapshotted
	// a (possibly partial) cumulative map. Uses the LITERAL annotation key so this
	// test file stays self-contained and independently compilable against the
	// pre-fix controller (Task 2 introduces the matching stagedEnvelopesAnnotation
	// const in push_helpers.go).
	//
	// Phase 64.1 D-02: integrated stamps the tideproject.k8s/integrated-branches
	// annotation when non-nil (nil means "no stamp" — unknown provenance, the same
	// distinction integratedBranchesAnnotation's own doc comment describes). Every
	// pre-existing call site (Tests 8/9) passes nil, preserving byte-exact behavior.
	makeStampedPushJob := func(name, projectName string, uid types.UID, staged []string, integrated []string) {
		annotations := map[string]string{
			"tideproject.k8s/staged-envelopes": strings.Join(staged, ","),
		}
		if integrated != nil {
			annotations["tideproject.k8s/integrated-branches"] = strings.Join(integrated, ",")
		}
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:        name,
				Namespace:   "default",
				Annotations: annotations,
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
					Kind:               "Project",
					Name:               projectName,
					UID:                uid,
					Controller:         new(true),
					BlockOwnerDeletion: new(true),
				}},
			},
			Spec: batchv1.JobSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers: []corev1.Container{{
							Name:  pushContainerName,
							Image: "ghcr.io/jsquirrelz/tide-push:test",
						}},
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, job)).To(Succeed())
	}

	// makeSucceededTaskForIntegration creates a Task labeled to the given project
	// and patches Status.Phase to Succeeded (no LoopStatus.LastEvaluation, so it
	// never qualifies for collectStageEnvelopes' own "task" entry — Test 10 needs
	// the current cumulative envelope map to stay exactly the project-only set so
	// isStaleArtifactPush cannot fire and the integration check is the sole cause).
	// Returns its UID so the caller can build the expected
	// pkggit.TaskBranchName(string(taskUID)) branch name.
	makeSucceededTaskForIntegration := func(name, projectName string) types.UID {
		tsk := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				Labels:    map[string]string{owner.LabelProject: projectName},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             "bp13b-integration-plan",
				FilesTouched:        []string{"file.go"},
				PromptPath:          "envelopes/x/children/task-01.json",
				DeclaredOutputPaths: []string{"file.go"},
			},
		}
		Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})

		var got tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		Eventually(func() string {
			var g tideprojectv1alpha3.Task
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
				return ""
			}
			return g.Status.Phase
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		return got.UID
	}

	// makeMaterializedMilestone creates a Milestone child of the Project and patches
	// its Status.Phase (AND MilestoneReporterSpawnedUID — plan 63-10's
	// collectStageEnvelopes fix requires both; the reporter-spawned marker
	// is the durable proof a real planner materialization actually happened,
	// distinguishing it from a level that merely reached a
	// materialized-looking phase some other way) so collectStageEnvelopes
	// counts it as planner-materialized — this is what makes the cumulative
	// map grow past what an early artifact push stamped. Returns the
	// created Milestone's UID for building the expected
	// <uid>:milestone/<name> stage-envelope entry.
	makeMaterializedMilestone := func(name, projectName, phase string) types.UID {
		ms := &tideprojectv1alpha3.Milestone{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
		}
		Expect(k8sClient.Create(ctx, ms)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Milestone{})

		var got tideprojectv1alpha3.Milestone
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = phase
		got.Status.MilestoneReporterSpawnedUID = string(got.UID)
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return got.UID
	}

	// deleteMilestone best-effort removes a Milestone the shared cleanup() helper
	// does not touch — collectStageEnvelopes lists the WHOLE "default" namespace, so
	// a leaked Milestone would bleed into unrelated specs.
	deleteMilestone := func(name string) {
		var ms tideprojectv1alpha3.Milestone
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &ms); err == nil {
			_ = k8sClient.Delete(ctx, &ms)
		}
	}

	markJobFailed := func(name string) {
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &job)).To(Succeed())
		now := metav1.Now()
		job.Status.StartTime = &now
		job.Status.Failed = 1
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobFailureTarget, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "BackoffLimitExceeded"},
			{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "BackoffLimitExceeded"},
		}
		Expect(k8sClient.Status().Update(ctx, &job)).To(Succeed())
	}

	markJobSucceeded := func(name string) {
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &job)).To(Succeed())
		now := metav1.Now()
		job.Status.StartTime = &now
		job.Status.Succeeded = 1
		job.Status.CompletionTime = &now
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "CompletionsReached"},
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "CompletionsReached"},
		}
		Expect(k8sClient.Status().Update(ctx, &job)).To(Succeed())
	}

	// fakePushPod attaches a terminationMessage envelope (empty reason = the
	// generic BackoffLimitExceeded #13b class) to the named push Job's pod.
	fakePushPod := func(jobName, reason string, exitCode int) {
		env := pushResultEnvelope{
			APIVersion: "dispatch.tideproject.k8s/v1alpha1",
			Kind:       "PushResult",
			ExitCode:   exitCode,
			Reason:     reason,
		}
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      jobName + "-pod",
				Namespace: "default",
				Labels:    map[string]string{"job-name": jobName},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		sp := client.MergeFrom(pod.DeepCopy())
		pod.Status.Phase = corev1.PodFailed
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name: pushContainerName,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				ExitCode: int32(exitCode), Reason: "Error", Message: string(raw),
			}},
		}}
		Expect(k8sClient.Status().Patch(ctx, pod, sp)).To(Succeed())
	}

	// fakePushPodSuccess attaches a terminationMessage envelope for a SUCCESSFUL
	// push (exit 0, empty reason) carrying the landed run-branch headSHA — the
	// value the success arm reads to advance Status.Git.LastPushedSHA.
	fakePushPodSuccess := func(jobName, headSHA string) {
		env := pushResultEnvelope{
			APIVersion: "dispatch.tideproject.k8s/v1alpha1",
			Kind:       "PushResult",
			HeadSHA:    headSHA,
			ExitCode:   0,
			Reason:     "",
		}
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      jobName + "-pod",
				Namespace: "default",
				Labels:    map[string]string{"job-name": jobName},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		sp := client.MergeFrom(pod.DeepCopy())
		pod.Status.Phase = corev1.PodSucceeded
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name: pushContainerName,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				ExitCode: 0, Reason: "Completed", Message: string(raw),
			}},
		}}
		Expect(k8sClient.Status().Patch(ctx, pod, sp)).To(Succeed())
	}

	// fakePushPodWith attaches a terminationMessage envelope to a NAMED pod of the
	// given push Job, so a single Job can own MULTIPLE attempt pods (the push Job
	// carries BackoffLimit>0). podName lets a test control List ordering; phase +
	// exitCode + headSHA model a specific attempt's outcome.
	fakePushPodWith := func(podName, jobName string, phase corev1.PodPhase, headSHA, reason string, exitCode int) {
		env := pushResultEnvelope{
			APIVersion: "dispatch.tideproject.k8s/v1alpha1",
			Kind:       "PushResult",
			HeadSHA:    headSHA,
			ExitCode:   exitCode,
			Reason:     reason,
		}
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      podName,
				Namespace: "default",
				Labels:    map[string]string{"job-name": jobName},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		sp := client.MergeFrom(pod.DeepCopy())
		pod.Status.Phase = phase
		termReason := "Completed"
		if exitCode != 0 {
			termReason = "Error"
		}
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name: pushContainerName,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				ExitCode: int32(exitCode), Reason: termReason, Message: string(raw),
			}},
		}}
		Expect(k8sClient.Status().Patch(ctx, pod, sp)).To(Succeed())
	}

	cleanup := func(name string) {
		var jobs batchv1.JobList
		_ = k8sClient.List(ctx, &jobs, client.InNamespace("default"))
		for i := range jobs.Items {
			j := jobs.Items[i]
			_ = k8sClient.Delete(ctx, &j)
		}
		var pods corev1.PodList
		_ = k8sClient.List(ctx, &pods, client.InNamespace("default"))
		for i := range pods.Items {
			p := pods.Items[i]
			_ = k8sClient.Delete(ctx, &p)
		}
		var p tideprojectv1alpha3.Project
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &p); err == nil {
			p.Finalizers = nil
			_ = k8sClient.Update(ctx, &p)
			_ = k8sClient.Delete(ctx, &p)
		}
	}

	newReconciler := func(pvc string) *ProjectReconciler {
		r := newTestProjectReconciler()
		r.Deps.TidePushImage = "ghcr.io/jsquirrelz/tide-push:test"
		r.SharedPVCName = pvc
		ensurePVC(ctx, pvc, "default")
		return r
	}

	Describe("Test 1: failed push Job + under cap → delete + new Job, attempts++, BoundaryPushed=False/Pushing", func() {
		const name = "bp13b-retry"
		AfterEach(func() { cleanup(name) })

		It("recreates the push Job and increments attempts", func() {
			proj := makeComplete(name, 0)
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID)
			fakePushPod(jn, "", 1) // generic terminal failure (BackoffLimitExceeded)
			markJobFailed(jn)

			r := newReconciler("tide-projects-bp13b-1")
			// Pass 1: classify failed Job → foreground delete → dispatch fresh.
			// A few passes let the foreground delete + recreate converge.
			reconcileN(r, name, 4)

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.PhaseComplete))
				g.Expect(got.Status.BoundaryPush.Attempts).To(BeNumerically(">=", 1))
				g.Expect(got.Status.BoundaryPush.LastError).NotTo(BeEmpty())
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushing))
				// A push Job exists again (recreated, not left deleted).
				var job batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &job)).To(Succeed())
				// SIGN-01 / D-03: the re-dispatched Job must carry the RESOLVED
				// agent identity like every trigger-path push — empty Env values
				// would make its merge/boundary commits fall back to the in-pod
				// compiled default, diverging from the trigger-path pushes on
				// the same run branch.
				g.Expect(job.Spec.Template.Spec.Containers[0].Env).To(ContainElement(
					corev1.EnvVar{Name: pkggit.EnvAgentName, Value: pkggit.DefaultAgentName}))
				g.Expect(job.Spec.Template.Spec.Containers[0].Env).To(ContainElement(
					corev1.EnvVar{Name: pkggit.EnvAgentEmail, Value: pkggit.DefaultAgentEmail}))
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	Describe("Test 2: push Job Complete → BoundaryPushed=True/Pushed, retry state cleared, NO new Job", func() {
		const name = "bp13b-success"
		AfterEach(func() { cleanup(name) })

		It("marks Pushed, advances LastPushedSHA from the envelope, and does not create another Job", func() {
			const landedSHA = "0123456789abcdef0123456789abcdef01234567"
			proj := makeComplete(name, 1)
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID)
			// Success pod carries the landed headSHA so the success arm can
			// advance the --force-with-lease anchor (Status.Git.LastPushedSHA).
			fakePushPodSuccess(jn, landedSHA)
			markJobSucceeded(jn)

			r := newReconciler("tide-projects-bp13b-2")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushed))
				g.Expect(got.Status.BoundaryPush.LastError).To(BeEmpty(), "retry state cleared on success")
				// Defect B fix: the lease anchor advances to the pushed SHA so the
				// next push carries a real --force-with-lease fence (Pitfall 13).
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal(landedSHA),
					"LastPushedSHA must advance to the push-result envelope headSHA on success")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			// No SECOND push Job was created — the deterministic name is unique,
			// so a success must not be followed by a fresh dispatch.
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace("default"))).To(Succeed())
			count := 0
			for i := range jobs.Items {
				if jobs.Items[i].Name == jn {
					count++
				}
			}
			Expect(count).To(Equal(1), "no new push Job after success")
		})
	})

	Describe("Test 3: attempts at cap → no new Job, BoundaryPushed=False/PushFailed, Event emitted", func() {
		const name = "bp13b-exhausted"
		AfterEach(func() { cleanup(name) })

		It("stops dispatching and surfaces PushFailed", func() {
			proj := makeComplete(name, maxBoundaryPushAttempts)
			jn := pushJobName(proj.UID)
			// No push Job present — at cap the controller must NOT create one.

			r := newReconciler("tide-projects-bp13b-3")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.PhaseComplete),
					"exhausted retry must NOT regress Complete")
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushFailed))
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			// No push Job was created at cap.
			var job batchv1.Job
			err := k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &job)
			Expect(err).To(HaveOccurred(), "no push Job should be created once attempts >= cap")
		})
	})

	// Test 3c (Phase 64.1 WR-04): the attempts cap bounds RE-DISPATCH, never
	// observation. dispatchBoundaryPush increments Attempts at create, so the
	// final (cap-th) attempt's Job is observed with Attempts already == cap —
	// an early cap arm would declare PushFailed ("run branch not on remote")
	// on a push that LANDED, and never capture its headSHA into the lease
	// anchor. Each stale-artifact/stale-integration supersede of a healthy
	// push burns an attempt, so a fast auto-approve cascade makes this shape
	// reachable in practice, not just at the retry-exhaustion edge.
	Describe("Test 3c: a landed FINAL attempt at cap → classified success, not PushFailed", func() {
		const name = "bp13b-cap-landed"
		AfterEach(func() { cleanup(name) })

		It("classifies the final attempt's success and stamps LastPushedSHA instead of declaring exhaustion", func() {
			const landedSHA = "fedcba9876543210fedcba9876543210fedcba98"
			proj := makeComplete(name, maxBoundaryPushAttempts) // final attempt already dispatched
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID)
			fakePushPodSuccess(jn, landedSHA)
			markJobSucceeded(jn)

			r := newReconciler("tide-projects-bp13b-3c")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue),
					"a landed final attempt must be observed as success before the cap arm may declare PushFailed (WR-04)")
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushed))
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal(landedSHA),
					"the lease anchor must capture the landed headSHA even at the attempts cap")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	Describe("Test 4: Complete is never blocked by push state (succession independent of push)", func() {
		const name = "bp13b-complete"
		AfterEach(func() { cleanup(name) })

		It("a Project at cap with a failed push is still Complete", func() {
			proj := makeComplete(name, maxBoundaryPushAttempts)
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID)
			fakePushPod(jn, "", 1)
			markJobFailed(jn)

			r := newReconciler("tide-projects-bp13b-4")
			reconcileN(r, name, 3)

			got := getProject(name)
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.PhaseComplete),
				"Complete must hold regardless of boundary-push outcome")
		})
	})

	Describe("Test 5: no concurrent push Jobs — a Running push Job does NOT trigger a second", func() {
		const name = "bp13b-inflight"
		AfterEach(func() { cleanup(name) })

		It("requeues without creating a second Job while one is in flight", func() {
			proj := makeComplete(name, 1)
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID) // created, NOT marked terminal → Running

			r := newReconciler("tide-projects-bp13b-5")
			reconcileN(r, name, 3)

			// Exactly one push Job with this name still exists.
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace("default"))).To(Succeed())
			count := 0
			for i := range jobs.Items {
				if jobs.Items[i].Name == jn {
					count++
				}
			}
			Expect(count).To(Equal(1), "a running push Job must not trigger a second")

			got := getProject(name)
			Expect(got.Status.BoundaryPush.Attempts).To(Equal(int32(1)),
				"in-flight requeue must not increment attempts")
			c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
			Expect(c).NotTo(BeNil())
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushing))
		})
	})

	// Test 6: DASH-02 — under the intentional D-B5/R-05 single-writer coupling, the
	// shared tide-push-<uid> Job may own MULTIPLE attempt pods (BackoffLimit>0). A
	// transient first-attempt FAILURE (empty headSHA) must not mask the SUCCEEDED
	// attempt's landed headSHA when the boundary success-arm reads the envelope. This
	// pins the readPushEnvelope succeeded-pod preference — without it, pods.Items[0]
	// could surface the failed attempt's empty headSHA and freeze LastPushedSHA empty.
	Describe("Test 6: multi-pod Job — a failed attempt pod must not mask the succeeded pod's headSHA", func() {
		const name = "bp13b-multipod"
		AfterEach(func() { cleanup(name) })

		It("advances LastPushedSHA from the SUCCEEDED pod even when a failed-attempt pod sorts first", func() {
			const landedSHA = "89abcdef0123456789abcdef0123456789abcdef"
			proj := makeComplete(name, 1)
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID)
			markJobSucceeded(jn)
			// Two pods for the same (succeeded) Job. The FAILED attempt sorts FIRST
			// alphabetically (…-a-attempt) so a naive pods.Items[0] read surfaces its
			// empty headSHA; the SUCCEEDED attempt (…-z-attempt) carries the landed SHA.
			fakePushPodWith(jn+"-a-attempt", jn, corev1.PodFailed, "", "artifact-stage-failed", 1)
			fakePushPodWith(jn+"-z-attempt", jn, corev1.PodSucceeded, landedSHA, "", 0)

			r := newReconciler("tide-projects-bp13b-6")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushed))
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal(landedSHA),
					"LastPushedSHA must come from the SUCCEEDED pod, not a failed attempt's empty headSHA")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// Test 7: DASH-02 — a succeeded shared push Job whose headSHA is NOT readable (an
	// earlier artifact/level-boundary push whose Pod was GC'd, or a not-yet-populated
	// terminationMessage) must NOT be accepted as terminal success with an empty lease
	// anchor. Going terminal (BoundaryPushed=True) would freeze Status.Git.LastPushedSHA
	// empty forever (the terminal guard blocks all future capture). The success-arm must
	// instead replace the stale Job with a fresh owned push whose envelope is readable.
	Describe("Test 7: succeeded Job with an unreadable headSHA → re-dispatch, never wedge BoundaryPushed=True", func() {
		const name = "bp13b-nocapture"
		AfterEach(func() { cleanup(name) })

		It("re-dispatches a fresh owned push instead of going terminal without capturing the SHA", func() {
			proj := makeComplete(name, 0)
			jn := pushJobName(proj.UID)
			makePushJob(jn, proj.Name, proj.UID)
			markJobSucceeded(jn) // Job Complete, but NO pod/terminationMessage → headSHA unreadable

			r := newReconciler("tide-projects-bp13b-7")
			reconcileN(r, name, 4) // delete-stale + re-dispatch convergence

			Eventually(func(g Gomega) {
				got := getProject(name)
				// Must NOT have gone terminal-Pushed with an empty lease anchor.
				g.Expect(got.Status.Git.LastPushedSHA).To(BeEmpty())
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse),
					"an uncaptured headSHA must not terminally mark BoundaryPushed=True")
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushing))
				g.Expect(got.Status.BoundaryPush.Attempts).To(BeNumerically(">=", 1),
					"the stale succeeded Job must be replaced by a fresh owned dispatch")
				// A push Job exists again (re-dispatched, not left as the stale one).
				var job batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &job)).To(Succeed())
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// Test 8: DASH-02 Defect E — a succeeded shared push Job stamped (at create time)
	// with a staged map covering ONLY the project entry, while a Milestone has since
	// materialized, must NOT be accepted as the terminal boundary push even though its
	// headSHA is perfectly readable. The D-B5/R-05 single-flight winner from an EARLY
	// artifact push snapshotted a [project]-only cumulative map; the milestone/phase/plan
	// artifacts never reached the run branch. The success arm must delete this stale Job
	// and re-dispatch a fresh OWNED push whose OWN stamped map now carries the milestone
	// entry too (the full cumulative map, not the stale subset).
	Describe("Test 8: succeeded Job stamped with a partial (subset) staged map → supersede, not terminal", func() {
		const name = "bp13b-stalemap"
		const msName = "bp13b-stalemap-ms"
		AfterEach(func() {
			deleteMilestone(msName)
			cleanup(name)
		})

		It("supersedes the stale partial-map push with a fresh owned push carrying the full map", func() {
			const landedSHA = "aaaabbbbccccddddeeeeffff0000111122223333"
			proj := makeComplete(name, 0)
			jn := pushJobName(proj.UID)
			// The early artifact-push winner stamped ONLY the project entry.
			makeStampedPushJob(jn, proj.Name, proj.UID,
				[]string{fmt.Sprintf("%s:project/%s", proj.UID, proj.Name)}, nil)
			// Its headSHA is perfectly readable — the ONLY reason it must not go
			// terminal is the stale (subset) staged map.
			fakePushPodSuccess(jn, landedSHA)
			markJobSucceeded(jn)
			// A milestone child materialized AFTER the stale Job snapshotted its map,
			// so collectStageEnvelopes' current result is now a strict superset.
			makeMaterializedMilestone(msName, proj.Name, "Succeeded")

			r := newReconciler("tide-projects-bp13b-8")
			reconcileN(r, name, 4) // delete-stale + re-dispatch convergence

			Eventually(func(g Gomega) {
				got := getProject(name)
				// The partial-map success must NOT be accepted as terminal.
				g.Expect(got.Status.Git.LastPushedSHA).To(BeEmpty(),
					"a strict-subset staged map must not be accepted as the terminal boundary push")
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushing))
				g.Expect(got.Status.BoundaryPush.Attempts).To(BeNumerically(">=", 1),
					"the stale partial-map Job must be superseded by a fresh owned dispatch")
				// A push Job exists again (re-dispatched, not left as the stale one)...
				var job batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &job)).To(Succeed())
				// ...and — the decisive Defect-E signal — the superseding push carries
				// the FULL cumulative map, including the milestone that the stale subset
				// omitted.
				g.Expect(job.Annotations["tideproject.k8s/staged-envelopes"]).
					To(ContainSubstring("milestone/"+msName),
						"the superseding push must stage the full cumulative map, not just the stale subset")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// Test 9 (regression guard): a succeeded shared push Job whose stamped map ALREADY
	// matches the current full collectStageEnvelopes set (project + a materialized
	// milestone, no further children appear) goes terminal (BoundaryPushed=True/Pushed,
	// LastPushedSHA advances) with NO second Job created — proving the Defect E fix does
	// not introduce needless churn on an already-complete stage.
	Describe("Test 9: succeeded Job already stamped with the FULL cumulative map → terminal success, no re-dispatch", func() {
		const name = "bp13b-fullmap"
		const msName = "bp13b-fullmap-ms"
		AfterEach(func() {
			deleteMilestone(msName)
			cleanup(name)
		})

		It("goes terminal with no extra Job churn when the stamp already covers the current full map", func() {
			const landedSHA = "1111222233334444555566667777888899990000"
			proj := makeComplete(name, 0)
			jn := pushJobName(proj.UID)
			// Materialize the milestone FIRST so the current cumulative map already
			// includes it, then stamp the Job with the SAME full set (kind-then-name
			// order: "milestone" sorts before "project").
			msUID := makeMaterializedMilestone(msName, proj.Name, "Succeeded")
			makeStampedPushJob(jn, proj.Name, proj.UID, []string{
				fmt.Sprintf("%s:milestone/%s", msUID, msName),
				fmt.Sprintf("%s:project/%s", proj.UID, proj.Name),
			}, nil)
			fakePushPodSuccess(jn, landedSHA)
			markJobSucceeded(jn)

			r := newReconciler("tide-projects-bp13b-9")

			Eventually(func(g Gomega) {
				// Keep driving the state machine while API/cache observations
				// converge; polling alone cannot finish a delayed reconcile.
				_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{
					Name: name, Namespace: "default",
				}})
				g.Expect(err).NotTo(HaveOccurred())
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushed))
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal(landedSHA),
					"a full-map succeeded push must go terminal and advance the lease anchor")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			// No SECOND push Job — the stamp already covered the current full map, so
			// there is nothing to supersede.
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace("default"))).To(Succeed())
			count := 0
			for i := range jobs.Items {
				if jobs.Items[i].Name == jn {
					count++
				}
			}
			Expect(count).To(Equal(1), "no new push Job when the stamped map already covers the current full map")
		})
	})

	// Test 10 (Phase 64.1 D-02): the same partial-set supersede that Test 8 proves
	// for the staged-artifact map applies to the integrated-branch set — a
	// succeeded push Job that integrated FEWER branches than are now Succeeded
	// must not latch BoundaryPushed=True.
	Describe("Test 10: succeeded Job that integrated a SUBSET of the currently Succeeded task branches → supersede, not terminal", func() {
		const name = "bp13b-staleintegration"
		const taskName = "bp13b-staleintegration-task"
		AfterEach(func() {
			cleanupTask(taskName)
			cleanup(name)
		})

		It("supersedes the stale partial-integration push with a fresh owned push carrying the missing branch", func() {
			const landedSHA = "2222333344445555666677778888999900001111"
			proj := makeComplete(name, 0)
			jn := pushJobName(proj.UID)
			// The terminal push carries the FULL current envelope map (project-only,
			// since no Milestone/Phase/Plan exists) so isStaleArtifactPush cannot fire
			// — the integration check is the sole cause of the supersede. Its
			// integrated-branches stamp is an EMPTY non-nil slice, distinct from "no
			// stamp at all": this push genuinely integrated zero branches.
			makeStampedPushJob(jn, proj.Name, proj.UID,
				[]string{fmt.Sprintf("%s:project/%s", proj.UID, proj.Name)}, []string{})
			// Its headSHA is perfectly readable — the ONLY reason it must not go
			// terminal is the stale (subset) integrated set.
			fakePushPodSuccess(jn, landedSHA)
			markJobSucceeded(jn)
			// A Task reaches Succeeded AFTER the stale Job snapshotted its (empty)
			// integrated set, so the current cumulative branch set is now strictly
			// larger.
			taskUID := makeSucceededTaskForIntegration(taskName, proj.Name)

			r := newReconciler("tide-projects-bp13b-10")
			reconcileN(r, name, 4) // delete-stale + re-dispatch convergence

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.Git.LastPushedSHA).To(BeEmpty(),
					"a strict-subset integrated set must not be accepted as the terminal boundary push")
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushing))
				g.Expect(got.Status.BoundaryPush.Attempts).To(BeNumerically(">=", 1),
					"the stale partial-integration Job must be superseded by a fresh owned dispatch")
				// A push Job exists again (re-dispatched, not left as the stale one)...
				var job batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &job)).To(Succeed())
				// ...and — the decisive D-02 signal — the superseding push carries the
				// Succeeded Task's branch the stale (empty) integrated set omitted.
				g.Expect(job.Annotations["tideproject.k8s/integrated-branches"]).
					To(ContainSubstring(pkggit.TaskBranchName(string(taskUID))),
						"the superseding push must integrate the Succeeded Task's branch the stale set omitted")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// Test 10 sibling guard (fail-open contract): a succeeded Job carrying NO
	// integrated-branches annotation at all — unknown provenance, the pre-64.1 Job
	// shape — must go terminal exactly as before D-02, even with a Succeeded Task
	// present (a non-empty current branch set). isStaleIntegrationPush must never
	// second-guess a Job it has no stamp to compare against.
	Describe("Test 10b: succeeded Job with NO integrated-branches stamp + a Succeeded task → terminal success (fail-open on unknown provenance)", func() {
		const name = "bp13b-unstampedintegration"
		const taskName = "bp13b-unstampedintegration-task"
		AfterEach(func() {
			cleanupTask(taskName)
			cleanup(name)
		})

		It("goes terminal with no re-dispatch when the integration stamp is absent", func() {
			const landedSHA = "3333444455556666777788889999000011112222"
			proj := makeComplete(name, 0)
			jn := pushJobName(proj.UID)
			// FULL current envelope map (project-only) so isStaleArtifactPush cannot
			// fire either — the ONLY variable under test is the absent integration
			// stamp. integrated=nil means no annotation at all (unknown provenance).
			makeStampedPushJob(jn, proj.Name, proj.UID,
				[]string{fmt.Sprintf("%s:project/%s", proj.UID, proj.Name)}, nil)
			fakePushPodSuccess(jn, landedSHA)
			markJobSucceeded(jn)
			// A Succeeded Task exists (the current branch set is non-empty), but with
			// no stamp to compare against, isStaleIntegrationPush must return false.
			makeSucceededTaskForIntegration(taskName, proj.Name)

			r := newReconciler("tide-projects-bp13b-10b")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPushed))
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal(landedSHA),
					"an unstamped (pre-64.1) push must go terminal and advance the lease anchor, never second-guessed on integration")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			// No SECOND push Job — nothing to supersede when the stamp is simply
			// absent (unknown provenance, never stale).
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace("default"))).To(Succeed())
			count := 0
			for i := range jobs.Items {
				if jobs.Items[i].Name == jn {
					count++
				}
			}
			Expect(count).To(Equal(1), "no new push Job when the integration stamp is simply absent (unknown provenance)")
		})
	})
})

// Phase 34 plan 34-05 Task 1: LastPushedSHA stamp (D-14), mid-run observation,
// and auto-clear. (The Pitfall-4 stamp-skip tolerance was superseded by the
// DASH-02 re-dispatch-on-unreadable-headSHA design — see Test 7 above.)
var _ = Describe("ProjectReconciler — LastPushedSHA stamp + mid-run observation (Phase 34 D-14)", Label("envtest", "phase34", "lastpushedsha"), func() {
	ctx := context.Background()

	reconcileN := func(r *ProjectReconciler, name string, n int) {
		for range n {
			_, _ = r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: "default"}})
		}
	}
	getProject := func(name string) tideprojectv1alpha3.Project {
		var got tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		return got
	}
	pushJobName := func(uid types.UID) string { return fmt.Sprintf("tide-push-%s", uid) }

	makeProjectAt := func(name string, phase string) *tideprojectv1alpha3.Project {
		proj := &tideprojectv1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				TargetRepo: "https://github.com/example/test.git",
				Git: &tideprojectv1alpha3.GitConfig{
					RepoURL:        "https://github.com/example/test.git",
					CredsSecretRef: "test-creds",
				},
			},
		}
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})
		got := getProject(name)
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = phase
		got.Status.Git.BranchName = "tide/run-" + name + "-1747200000"
		got.Status.Git.CloneComplete = true // skip clone dispatch for mid-run cases
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return &got
	}

	makePushJobFor := func(jobName, projectName string, uid types.UID) {
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      jobName,
				Namespace: "default",
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
					Kind:               "Project",
					Name:               projectName,
					UID:                uid,
					Controller:         new(true),
					BlockOwnerDeletion: new(true),
				}},
			},
			Spec: batchv1.JobSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, job)).To(Succeed())
	}

	markSucceeded := func(jobName string) {
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)).To(Succeed())
		now := metav1.Now()
		job.Status.StartTime = &now
		job.Status.Succeeded = 1
		job.Status.CompletionTime = &now
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "CompletionsReached"},
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "CompletionsReached"},
		}
		Expect(k8sClient.Status().Update(ctx, &job)).To(Succeed())
	}

	attachEnvelopePod := func(jobName, headSHA string) {
		env := pushResultEnvelope{APIVersion: "dispatch.tideproject.k8s/v1alpha1", Kind: "PushResult", HeadSHA: headSHA, ExitCode: 0}
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      jobName + "-pod",
				Namespace: "default",
				Labels:    map[string]string{"job-name": jobName},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		sp := client.MergeFrom(pod.DeepCopy())
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name: pushContainerName,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				ExitCode: 0, Reason: "Completed", Message: string(raw),
			}},
		}}
		Expect(k8sClient.Status().Patch(ctx, pod, sp)).To(Succeed())
	}

	cleanupSHA := func(name string) {
		var jobs batchv1.JobList
		_ = k8sClient.List(ctx, &jobs, client.InNamespace("default"))
		for i := range jobs.Items {
			j := jobs.Items[i]
			_ = k8sClient.Delete(ctx, &j)
		}
		var pods corev1.PodList
		_ = k8sClient.List(ctx, &pods, client.InNamespace("default"))
		for i := range pods.Items {
			p := pods.Items[i]
			_ = k8sClient.Delete(ctx, &p)
		}
		var p tideprojectv1alpha3.Project
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &p); err == nil {
			p.Finalizers = nil
			_ = k8sClient.Update(ctx, &p)
			_ = k8sClient.Delete(ctx, &p)
		}
	}

	newReconcilerSHA := func(pvc string) *ProjectReconciler {
		r := newTestProjectReconciler()
		r.Deps.TidePushImage = "ghcr.io/jsquirrelz/tide-push:test"
		r.SharedPVCName = pvc
		ensurePVC(ctx, pvc, "default")
		return r
	}

	Describe("Test 1: success arm stamps LastPushedSHA in the same pass as BoundaryPushed=True", func() {
		const name = "sha-complete-success"
		AfterEach(func() { cleanupSHA(name) })

		It("stamps Status.Git.LastPushedSHA from the envelope HeadSHA", func() {
			proj := makeProjectAt(name, tideprojectv1alpha3.PhaseComplete)
			jn := pushJobName(proj.UID)
			makePushJobFor(jn, proj.Name, proj.UID)
			markSucceeded(jn)
			attachEnvelopePod(jn, "abc123def456")

			r := newReconcilerSHA("tide-projects-sha-1")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBoundaryPushed)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal("abc123def456"))
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	Describe("Test 3: mid-run (pre-Complete) success also stamps the SHA", func() {
		const name = "sha-midrun-success"
		AfterEach(func() { cleanupSHA(name) })

		It("stamps LastPushedSHA for a terminal push Job observed before Complete", func() {
			proj := makeProjectAt(name, tideprojectv1alpha3.PhaseRunning)
			jn := pushJobName(proj.UID)
			makePushJobFor(jn, proj.Name, proj.UID)
			markSucceeded(jn)
			attachEnvelopePod(jn, "midrun-sha-789")

			r := newReconcilerSHA("tide-projects-sha-3")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.Git.LastPushedSHA).To(Equal("midrun-sha-789"))
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// Test 3b (Phase 64.1 WR-05): the mid-run observation arm superseding a
	// stale (subset-integration) push re-dispatches through
	// dispatchBoundaryPush — the replacement Job must carry the SUPERSEDED
	// Job's own D-B2 boundary message, not the hardcoded project-complete
	// shape: a "tide: project complete" commit landing mid-run violates the
	// four-fixed-shapes contract in run-branch history.
	Describe("Test 3b: mid-run supersede re-dispatch keeps the superseded Job's commit message", func() {
		const name = "sha-supersede"
		const planMsg = "tide: plan sha-supersede-plan authored + executed"
		AfterEach(func() { cleanupSHA(name) })

		It("re-dispatches with the original boundary message, never 'tide: project complete' mid-run", func() {
			proj := makeProjectAt(name, tideprojectv1alpha3.PhaseRunning)
			jn := pushJobName(proj.UID)

			// A Task that reached Succeeded AFTER the boundary Job below was
			// created — its branch makes the Job's (empty) integration stamp
			// a strict subset, arming isStaleIntegrationPush.
			tsk := &tideprojectv1alpha3.Task{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "sha-supersede-task",
					Namespace: "default",
					Labels:    map[string]string{owner.LabelProject: name},
				},
				Spec: tideprojectv1alpha3.TaskSpec{
					PlanRef:             "sha-supersede-plan",
					FilesTouched:        []string{"f.go"},
					PromptPath:          "envelopes/x/children/task-01.json",
					DeclaredOutputPaths: []string{"f.go"},
				},
			}
			Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
			DeferCleanup(func() { cleanupTask("sha-supersede-task") })
			waitForCacheSync("sha-supersede-task", "default", &tideprojectv1alpha3.Task{})
			var gotTask tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "sha-supersede-task", Namespace: "default"}, &gotTask)).To(Succeed())
			tp := client.MergeFrom(gotTask.DeepCopy())
			gotTask.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
			Expect(k8sClient.Status().Patch(ctx, &gotTask, tp)).To(Succeed())

			// The superseded Job: a plan-boundary push that integrated ZERO
			// branches (empty — present — stamp) and carries the plan's D-B2
			// message in its args; its headSHA is perfectly readable, so the
			// integration staleness is the sole supersede cause.
			job := &batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{
					Name:        jn,
					Namespace:   "default",
					Annotations: map[string]string{integratedBranchesAnnotation: ""},
					OwnerReferences: []metav1.OwnerReference{{
						APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
						Kind:               "Project",
						Name:               proj.Name,
						UID:                proj.UID,
						Controller:         new(true),
						BlockOwnerDeletion: new(true),
					}},
				},
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							RestartPolicy: corev1.RestartPolicyNever,
							Containers: []corev1.Container{{
								Name:  pushContainerName,
								Image: "ghcr.io/jsquirrelz/tide-push:test",
								Args:  []string{"--mode=push", "--commit-message=" + planMsg},
							}},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, job)).To(Succeed())
			markSucceeded(jn)
			attachEnvelopePod(jn, "supersede-sha-123")

			r := newReconcilerSHA("tide-projects-sha-supersede")
			reconcileN(r, name, 4)

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.BoundaryPush.Attempts).To(BeNumerically(">=", 1),
					"the stale-integration push must be superseded by a fresh owned dispatch")
				var fresh batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &fresh)).To(Succeed())
				args := fresh.Spec.Template.Spec.Containers[0].Args
				g.Expect(args).To(ContainElement("--commit-message="+planMsg),
					"the supersede re-dispatch must keep the superseded Job's own D-B2 message (WR-05)")
				g.Expect(args).NotTo(ContainElement("--commit-message=tide: project complete"),
					"a pre-Complete supersede must never label its commit 'tide: project complete'")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	Describe("Test 4: a later success auto-clears a sticky IntegrationIncomplete condition", func() {
		const name = "sha-autoclear"
		AfterEach(func() { cleanupSHA(name) })

		It("removes ConditionIntegrationIncomplete once a push succeeds", func() {
			proj := makeProjectAt(name, tideprojectv1alpha3.PhaseComplete)
			// Pre-seed the sticky condition as if a prior cap-exhaustion parked it.
			got := getProject(name)
			patch := client.MergeFrom(got.DeepCopy())
			meta.SetStatusCondition(&got.Status.Conditions, metav1.Condition{
				Type:               tideprojectv1alpha3.ConditionIntegrationIncomplete,
				Status:             metav1.ConditionTrue,
				Reason:             tideprojectv1alpha3.ReasonIntegrationIncomplete,
				Message:            "stale miss from a prior attempt",
				LastTransitionTime: metav1.Now(),
			})
			Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())

			jn := pushJobName(proj.UID)
			makePushJobFor(jn, proj.Name, proj.UID)
			markSucceeded(jn)
			attachEnvelopePod(jn, "cleared-sha")

			r := newReconcilerSHA("tide-projects-sha-4")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				fresh := getProject(name)
				c := meta.FindStatusCondition(fresh.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).To(BeNil(), "ConditionIntegrationIncomplete must auto-clear on a later successful push")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})
})

// Phase 34 plan 34-05 Task 2: failure arms — miss retry-then-stick (D-08)
// and conflict park (D-09/D-11/D-12).
var _ = Describe("ProjectReconciler — integration-miss + merge-conflict failure arms (Phase 34)", Label("envtest", "phase34", "integrationincomplete"), func() {
	ctx := context.Background()

	reconcileN := func(r *ProjectReconciler, name string, n int) {
		for range n {
			_, _ = r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: "default"}})
		}
	}
	getProject := func(name string) tideprojectv1alpha3.Project {
		var got tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		return got
	}
	pushJobName := func(uid types.UID) string { return fmt.Sprintf("tide-push-%s", uid) }

	makeCompleteIM := func(name string, attempts int32) *tideprojectv1alpha3.Project {
		proj := &tideprojectv1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				TargetRepo: "https://github.com/example/test.git",
				Git: &tideprojectv1alpha3.GitConfig{
					RepoURL:        "https://github.com/example/test.git",
					CredsSecretRef: "test-creds",
				},
			},
		}
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})
		got := getProject(name)
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = tideprojectv1alpha3.PhaseComplete
		got.Status.Git.BranchName = "tide/run-" + name + "-1747200000"
		got.Status.BoundaryPush.Attempts = attempts
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return &got
	}

	makePushJobIM := func(jobName, projectName string, uid types.UID) {
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      jobName,
				Namespace: "default",
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
					Kind:               "Project",
					Name:               projectName,
					UID:                uid,
					Controller:         new(true),
					BlockOwnerDeletion: new(true),
				}},
			},
			Spec: batchv1.JobSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, job)).To(Succeed())
	}

	markFailedIM := func(jobName string) {
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)).To(Succeed())
		now := metav1.Now()
		job.Status.StartTime = &now
		job.Status.Failed = 1
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobFailureTarget, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "BackoffLimitExceeded"},
			{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "BackoffLimitExceeded"},
		}
		Expect(k8sClient.Status().Update(ctx, &job)).To(Succeed())
	}

	attachMissEnvelope := func(jobName string, missing []string, total int) {
		env := pushResultEnvelope{
			APIVersion: "dispatch.tideproject.k8s/v1alpha1", Kind: "PushResult",
			ExitCode: 14, Reason: "integration-incomplete",
			MissingBranches: missing, MissingTotal: total,
		}
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: jobName + "-pod", Namespace: "default",
				Labels: map[string]string{"job-name": jobName},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		sp := client.MergeFrom(pod.DeepCopy())
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name: pushContainerName,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				ExitCode: 14, Reason: "Error", Message: string(raw),
			}},
		}}
		Expect(k8sClient.Status().Patch(ctx, pod, sp)).To(Succeed())
	}

	attachConflictEnvelope := func(jobName, conflictBranch string) {
		env := pushResultEnvelope{
			APIVersion: "dispatch.tideproject.k8s/v1alpha1", Kind: "PushResult",
			ExitCode: 15, Reason: "merge-conflict", ConflictBranch: conflictBranch,
		}
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: jobName + "-pod", Namespace: "default",
				Labels: map[string]string{"job-name": jobName},
			},
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: pushContainerName, Image: "ghcr.io/jsquirrelz/tide-push:test"}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		sp := client.MergeFrom(pod.DeepCopy())
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name: pushContainerName,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				ExitCode: 15, Reason: "Error", Message: string(raw),
			}},
		}}
		Expect(k8sClient.Status().Patch(ctx, pod, sp)).To(Succeed())
	}

	cleanupIM := func(name string) {
		var jobs batchv1.JobList
		_ = k8sClient.List(ctx, &jobs, client.InNamespace("default"))
		for i := range jobs.Items {
			j := jobs.Items[i]
			_ = k8sClient.Delete(ctx, &j)
		}
		var pods corev1.PodList
		_ = k8sClient.List(ctx, &pods, client.InNamespace("default"))
		for i := range pods.Items {
			p := pods.Items[i]
			_ = k8sClient.Delete(ctx, &p)
		}
		var p tideprojectv1alpha3.Project
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &p); err == nil {
			p.Finalizers = nil
			_ = k8sClient.Update(ctx, &p)
			_ = k8sClient.Delete(ctx, &p)
		}
	}

	newReconcilerIM := func(pvc string) *ProjectReconciler {
		r := newTestProjectReconciler()
		r.Deps.TidePushImage = "ghcr.io/jsquirrelz/tide-push:test"
		r.SharedPVCName = pvc
		ensurePVC(ctx, pvc, "default")
		return r
	}

	Describe("Test 1 (D-08 retry): integration-incomplete rides bounded retry, no sticky condition yet", func() {
		const name = "im-retry"
		AfterEach(func() { cleanupIM(name) })

		It("increments Attempts and does not park sticky", func() {
			proj := makeCompleteIM(name, 0)
			jn := pushJobName(proj.UID)
			makePushJobIM(jn, proj.Name, proj.UID)
			markFailedIM(jn)
			attachMissEnvelope(jn, []string{"tide/wt-uid-a"}, 1)

			before := testutil.ToFloat64(tidemetrics.IntegrationOutcomesTotal.WithLabelValues(name, "miss"))

			r := newReconcilerIM("tide-projects-im-1")
			reconcileN(r, name, 4)

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.BoundaryPush.Attempts).To(BeNumerically(">=", 1))
				g.Expect(got.Status.BoundaryPush.LastError).To(HavePrefix(integrationIncompleteLastErrorPrefix))
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).To(BeNil(), "sticky condition must not appear before the retry cap")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			after := testutil.ToFloat64(tidemetrics.IntegrationOutcomesTotal.WithLabelValues(name, "miss"))
			Expect(after).To(BeNumerically(">", before))
		})
	})

	Describe("Test 2 (D-08 stick at cap): sticky condition names missing task+branch after cap", func() {
		const name = "im-stick"
		AfterEach(func() { cleanupIM(name) })

		It("parks with ConditionIntegrationIncomplete naming the missing branch", func() {
			proj := makeCompleteIM(name, maxBoundaryPushAttempts-1)
			jn := pushJobName(proj.UID)
			makePushJobIM(jn, proj.Name, proj.UID)
			markFailedIM(jn)
			attachMissEnvelope(jn, []string{"tide/wt-uid-missing"}, 1)

			r := newReconcilerIM("tide-projects-im-2")
			// Classification pass: delete the failed Job, re-dispatch the FINAL
			// attempt (Attempts → cap).
			reconcileN(r, name, 4)

			// WR-04: exhaustion is declared only once the FINAL attempt's
			// outcome is observed — a still-running final Job holds at
			// Pushing. Fail it; the prior attempt's miss-envelope pod still
			// carries the classification (same job-name label).
			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.BoundaryPush.Attempts).To(Equal(int32(maxBoundaryPushAttempts)))
				var j batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &j)).To(Succeed())
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
			markFailedIM(jn)
			reconcileN(r, name, 4)

			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.BoundaryPush.Attempts).To(Equal(int32(maxBoundaryPushAttempts)))
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonIntegrationIncomplete))
				g.Expect(c.Message).To(ContainSubstring("tide/wt-uid-missing"))
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			// Parked: no further push Job dispatch attempts (Attempts stays at cap).
			got := getProject(name)
			Expect(got.Status.BoundaryPush.Attempts).To(Equal(int32(maxBoundaryPushAttempts)))
		})
	})

	Describe("Test 3 (D-09 conflict park): merge-conflict parks immediately, zero retries burned", func() {
		const name = "im-conflict"
		AfterEach(func() { cleanupIM(name) })

		It("parks with ConditionIntegrationIncomplete/MergeConflict and does not increment Attempts", func() {
			proj := makeCompleteIM(name, 0)
			jn := pushJobName(proj.UID)
			makePushJobIM(jn, proj.Name, proj.UID)
			markFailedIM(jn)
			attachConflictEnvelope(jn, "tide/wt-uid-conflicter")

			before := testutil.ToFloat64(tidemetrics.IntegrationOutcomesTotal.WithLabelValues(name, "conflict"))

			r := newReconcilerIM("tide-projects-im-3")
			reconcileN(r, name, 4)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonMergeConflict))
				g.Expect(c.Message).To(ContainSubstring("tide/wt-uid-conflicter"))
				g.Expect(got.Status.BoundaryPush.Attempts).To(Equal(int32(0)), "a conflict must not burn the retry budget")
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			after := testutil.ToFloat64(tidemetrics.IntegrationOutcomesTotal.WithLabelValues(name, "conflict"))
			Expect(after).To(BeNumerically(">", before))
		})
	})

	Describe("Test 3b (D-09 park is sticky): TTL-deleting the failed Job must not re-dispatch a doomed push", func() {
		const name = "im-conflict-ttl"
		AfterEach(func() { cleanupIM(name) })

		It("does not create a new push Job after the parked conflict Job is GC'd", Label("heavy"), func() {
			proj := makeCompleteIM(name, 0)
			jn := pushJobName(proj.UID)
			makePushJobIM(jn, proj.Name, proj.UID)
			markFailedIM(jn)
			attachConflictEnvelope(jn, "tide/wt-uid-ttl-conflicter")

			r := newReconcilerIM("tide-projects-im-3b")
			reconcileN(r, name, 3)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonMergeConflict))
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

			// TTLSecondsAfterFinished GC's the failed Job (and its pod).
			var job batchv1.Job
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &job)).To(Succeed())
			policy := metav1.DeletePropagationBackground
			Expect(k8sClient.Delete(ctx, &job, &client.DeleteOptions{PropagationPolicy: &policy})).To(Succeed())
			Eventually(func() bool {
				var j batchv1.Job
				return apierrors.IsNotFound(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &j))
			}, 5*time.Second, 100*time.Millisecond).Should(BeTrue())

			// A deterministic content conflict cannot be fixed by retrying:
			// the Complete fast-path must NOT re-create the push Job while
			// the MergeConflict park stands.
			reconcileN(r, name, 3)
			Consistently(func() bool {
				var j batchv1.Job
				return apierrors.IsNotFound(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &j))
			}, 2*time.Second, 200*time.Millisecond).Should(BeTrue(),
				"parked merge-conflict re-dispatched a doomed push Job after TTL GC")
		})
	})

	Describe("Test 4b (D-08 cap event): the exhaustion Warning fires once, not per reconcile", func() {
		const name = "im-cap-event"
		AfterEach(func() { cleanupIM(name) })

		It("emits a single IntegrationIncomplete event at the cap", func() {
			proj := makeCompleteIM(name, maxBoundaryPushAttempts-1)
			jn := pushJobName(proj.UID)
			makePushJobIM(jn, proj.Name, proj.UID)
			markFailedIM(jn)
			attachMissEnvelope(jn, []string{"tide/wt-uid-cap-missing"}, 1)

			r := newReconcilerIM("tide-projects-im-4b")
			rec := record.NewFakeRecorder(20)
			r.Recorder = rec

			// Classification pass takes Attempts to the cap (re-dispatching
			// the FINAL attempt), then — per WR-04 — the exhaustion Warning
			// fires only once that final attempt is observed terminal-failed,
			// and must not repeat across the subsequent parked passes.
			reconcileN(r, name, 6)
			Eventually(func(g Gomega) {
				got := getProject(name)
				g.Expect(got.Status.BoundaryPush.Attempts).To(Equal(int32(maxBoundaryPushAttempts)))
				var j batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jn, Namespace: "default"}, &j)).To(Succeed())
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
			markFailedIM(jn)
			reconcileN(r, name, 6)

			Eventually(func(g Gomega) {
				got := getProject(name)
				c := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).NotTo(BeNil())
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
			reconcileN(r, name, 3)

			count := 0
			for {
				select {
				case e := <-rec.Events:
					if strings.Contains(e, tideprojectv1alpha3.ReasonIntegrationIncomplete) {
						count++
					}
				default:
					Expect(count).To(Equal(1), "cap-exhaustion Warning must fire exactly once, not per reconcile")
					return
				}
			}
		})
	})
})

// Phase 34 plan 34-05 Task 3: controller-side consumption of the
// reset-boundary-push annotation (D-13).
var _ = Describe("ProjectReconciler — reset-boundary-push annotation consumption (Phase 34 D-13)", Label("envtest", "phase34", "resetboundarypush"), func() {
	ctx := context.Background()

	Describe("consuming the annotation resets Attempts, clears the condition, and re-dispatches", func() {
		const name = "reset-bp-consume"

		AfterEach(func() {
			var jobs batchv1.JobList
			_ = k8sClient.List(ctx, &jobs, client.InNamespace("default"))
			for i := range jobs.Items {
				j := jobs.Items[i]
				_ = k8sClient.Delete(ctx, &j)
			}
			var p tideprojectv1alpha3.Project
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &p); err == nil {
				p.Finalizers = nil
				_ = k8sClient.Update(ctx, &p)
				_ = k8sClient.Delete(ctx, &p)
			}
		})

		It("resets BoundaryPush state, removes the condition, consumes the annotation once, and re-dispatches", func() {
			proj := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					TargetRepo: "https://github.com/example/test.git",
					Git: &tideprojectv1alpha3.GitConfig{
						RepoURL:        "https://github.com/example/test.git",
						CredsSecretRef: "test-creds",
					},
				},
			}
			Expect(k8sClient.Create(ctx, proj)).To(Succeed())
			waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})

			var got tideprojectv1alpha3.Project
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
			patch := client.MergeFrom(got.DeepCopy())
			got.Status.Phase = tideprojectv1alpha3.PhaseComplete
			got.Status.Git.BranchName = "tide/run-" + name + "-1747200000"
			got.Status.BoundaryPush.Attempts = maxBoundaryPushAttempts
			got.Status.BoundaryPush.LastError = integrationIncompleteLastErrorPrefix + "stale detail"
			meta.SetStatusCondition(&got.Status.Conditions, metav1.Condition{
				Type:               tideprojectv1alpha3.ConditionIntegrationIncomplete,
				Status:             metav1.ConditionTrue,
				Reason:             tideprojectv1alpha3.ReasonIntegrationIncomplete,
				Message:            "stale detail",
				LastTransitionTime: metav1.Now(),
			})
			Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())

			// Apply the reset annotation (the CLI's write-back surface).
			var toAnnotate tideprojectv1alpha3.Project
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &toAnnotate)).To(Succeed())
			annPatch := client.MergeFrom(toAnnotate.DeepCopy())
			if toAnnotate.Annotations == nil {
				toAnnotate.Annotations = map[string]string{}
			}
			toAnnotate.Annotations["tideproject.k8s/reset-boundary-push"] = "true"
			Expect(k8sClient.Patch(ctx, &toAnnotate, annPatch)).To(Succeed())

			r := newTestProjectReconciler()
			r.Deps.TidePushImage = "ghcr.io/jsquirrelz/tide-push:test"
			r.SharedPVCName = "tide-projects-reset-bp"
			ensurePVC(ctx, "tide-projects-reset-bp", "default")

			for range 4 {
				_, _ = r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: name, Namespace: "default"}})
			}

			Eventually(func(g Gomega) {
				fresh := getProjectResetBP(ctx, name)
				g.Expect(fresh.Annotations).NotTo(HaveKey("tideproject.k8s/reset-boundary-push"), "annotation must be consumed (removed)")
				// The reset zeroes Attempts, but this same test loop lets the
				// state machine re-dispatch immediately afterward (Complete +
				// no Job yet), which increments Attempts back to 1 — so the
				// observable post-loop value is <=1, not necessarily ==0.
				// The reset itself is proven by: condition gone + a fresh Job
				// dispatched + LastError cleared (not the stale pre-reset value).
				g.Expect(fresh.Status.BoundaryPush.Attempts).To(BeNumerically("<=", 1))
				g.Expect(fresh.Status.BoundaryPush.LastError).NotTo(ContainSubstring("stale detail"))
				c := meta.FindStatusCondition(fresh.Status.Conditions, tideprojectv1alpha3.ConditionIntegrationIncomplete)
				g.Expect(c).To(BeNil())
				// Re-dispatch occurred: a fresh push Job exists.
				var job batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("tide-push-%s", fresh.UID), Namespace: "default"}, &job)).To(Succeed())
			}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})
})

func getProjectResetBP(ctx context.Context, name string) tideprojectv1alpha3.Project {
	var got tideprojectv1alpha3.Project
	Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
	return got
}
