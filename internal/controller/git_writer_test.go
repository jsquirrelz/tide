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
	"maps"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// Phase 34 plan 34-02 Task 2: git-writer shared helpers.
var _ = Describe("git-writer shared helpers (Phase 34 D-02/D-03/D-07)", Label("envtest", "phase34", "gitwriter"), func() {
	ctx := context.Background()

	makeTask := func(name, projectName, phase string) *tideprojectv1alpha3.Task {
		tsk := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				Labels:    map[string]string{"tideproject.k8s/project": projectName},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             "some-plan",
				FilesTouched:        []string{"file.go"},
				PromptPath:          "envelopes/x/children/task-01.json",
				DeclaredOutputPaths: []string{"file.go"},
			},
		}
		Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
		if phase != "" {
			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
			patch := client.MergeFrom(got.DeepCopy())
			got.Status.Phase = phase
			Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
			Eventually(func() string {
				var g tideprojectv1alpha3.Task
				if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
					return ""
				}
				return g.Status.Phase
			}, 5*time.Second, 50*time.Millisecond).Should(Equal(phase))
			return &got
		}
		return tsk
	}

	cleanupTasks := func(names ...string) {
		for _, n := range names {
			tsk := &tideprojectv1alpha3.Task{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, tsk); err == nil {
				tsk.Finalizers = nil
				_ = k8sClient.Update(ctx, tsk)
				_ = k8sClient.Delete(ctx, tsk)
			}
		}
	}

	Describe("succeededTaskBranches", func() {
		const projectName = "gw-proj-1"
		AfterEach(func() {
			cleanupTasks("gw-t1", "gw-t2", "gw-t3")
		})

		It("returns only Succeeded task branches, sorted, ignoring other projects and phases", func() {
			t1 := makeTask("gw-t1", projectName, "Succeeded")
			_ = makeTask("gw-t2", projectName, "Running")
			t3 := makeTask("gw-t3", projectName, "Succeeded")
			// Different project — must not leak in.
			makeTask("gw-t4-other-project", "some-other-project", "Succeeded")
			defer cleanupTasks("gw-t4-other-project")

			branches, err := succeededTaskBranches(ctx, k8sClient, "default", projectName)
			Expect(err).NotTo(HaveOccurred())

			want := []string{pkggit.TaskBranchName(string(t1.UID)), pkggit.TaskBranchName(string(t3.UID))}
			// sort.Strings applied inside the helper — assert deterministic order.
			if want[0] > want[1] {
				want[0], want[1] = want[1], want[0]
			}
			Expect(branches).To(Equal(want))
		})

		It("returns an empty NON-NIL slice when no Task has Succeeded", func() {
			makeTask("gw-t1", projectName, "Running")
			branches, err := succeededTaskBranches(ctx, k8sClient, "default", projectName)
			Expect(err).NotTo(HaveOccurred())
			Expect(branches).To(BeEmpty())
			// Phase 64.1 D-02 load-bearing invariant: BeEmpty matches nil AND
			// empty, so it alone would let `var branches []string` regress the
			// non-nil return — collapsing buildPushJob's empty-vs-absent
			// integrated-branches stamp distinction and reopening the
			// unknown-provenance hole isStaleIntegrationPush exists to close.
			Expect(branches).NotTo(BeNil(),
				"succeededTaskBranches must return a non-nil slice in the zero-Succeeded case")
		})

		It("excludes Succeeded branches of a plan holding at a wave-pause boundary", func() {
			makePlanTask := func(name, planRef, phase string, extraLabels map[string]string) *tideprojectv1alpha3.Task {
				labels := map[string]string{"tideproject.k8s/project": projectName}
				maps.Copy(labels, extraLabels)
				tsk := &tideprojectv1alpha3.Task{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: labels},
					Spec: tideprojectv1alpha3.TaskSpec{
						PlanRef:             planRef,
						FilesTouched:        []string{"file.go"},
						PromptPath:          "envelopes/x/children/task-01.json",
						DeclaredOutputPaths: []string{"file.go"},
					},
				}
				Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
				waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
				if phase != "" {
					var got tideprojectv1alpha3.Task
					Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
					patch := client.MergeFrom(got.DeepCopy())
					got.Status.Phase = phase
					Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
					Eventually(func() string {
						var g tideprojectv1alpha3.Task
						if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
							return ""
						}
						return g.Status.Phase
					}, 5*time.Second, 50*time.Millisecond).Should(Equal(phase))
					return &got
				}
				return tsk
			}
			defer cleanupTasks("gw-paused-done", "gw-paused-pending", "gw-free-done")

			// plan-paused: wave-k task Succeeded, wave-k+1 task carries the
			// wave-paused label — the operator has NOT approved boundary k,
			// so the Succeeded branch is held by the plan's own integration
			// gate and other writers must not scoop it.
			held := makePlanTask("gw-paused-done", "gw-plan-paused", "Succeeded", nil)
			_ = makePlanTask("gw-paused-pending", "gw-plan-paused", "",
				map[string]string{"tideproject.k8s/wave-paused": "2"})
			free := makePlanTask("gw-free-done", "gw-plan-free", "Succeeded", nil)

			branches, err := succeededTaskBranches(ctx, k8sClient, "default", projectName)
			Expect(err).NotTo(HaveOccurred())
			Expect(branches).To(Equal([]string{pkggit.TaskBranchName(string(free.UID))}),
				"a paused plan's Succeeded branches leaked into the cumulative set, bypassing the operator's wave hold")
			Expect(branches).NotTo(ContainElement(pkggit.TaskBranchName(string(held.UID))))
		})

		// Phase 56 FAN-01 D-07: the four-row tidepool winner-only integration
		// matrix — an ordinary Succeeded Task passes through unchanged, a
		// Succeeded sibling WITHOUT the winner stamp is excluded, a Succeeded
		// sibling WITH the winner stamp is included, and the reduce-role
		// Task's own branch is ALWAYS excluded regardless of its own phase.
		It("integrates only the winner-labeled sibling, excludes the reduce CR's own branch, and passes an ordinary Task through unchanged", func() {
			makeLabeledTask := func(name, phase string, extraLabels map[string]string) *tideprojectv1alpha3.Task {
				labels := map[string]string{"tideproject.k8s/project": projectName}
				maps.Copy(labels, extraLabels)
				tsk := &tideprojectv1alpha3.Task{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: labels},
					Spec: tideprojectv1alpha3.TaskSpec{
						PlanRef:             "tp-plan",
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
				got.Status.Phase = phase
				Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
				Eventually(func() string {
					var g tideprojectv1alpha3.Task
					if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
						return ""
					}
					return g.Status.Phase
				}, 5*time.Second, 50*time.Millisecond).Should(Equal(phase))
				return &got
			}
			defer cleanupTasks("gw-tp-plain", "gw-tp-loser", "gw-tp-winner", "gw-tp-reduce")

			plain := makeLabeledTask("gw-tp-plain", "Succeeded", nil)
			loser := makeLabeledTask("gw-tp-loser", "Succeeded", map[string]string{
				"tideproject.k8s/tidepool-group": "gw-tp-reduce",
				"tideproject.k8s/tidepool-role":  "sibling",
			})
			winner := makeLabeledTask("gw-tp-winner", "Succeeded", map[string]string{
				"tideproject.k8s/tidepool-group":  "gw-tp-reduce",
				"tideproject.k8s/tidepool-role":   "sibling",
				"tideproject.k8s/tidepool-winner": "true",
			})
			reduce := makeLabeledTask("gw-tp-reduce", "Succeeded", map[string]string{
				"tideproject.k8s/tidepool-group": "gw-tp-reduce",
				"tideproject.k8s/tidepool-role":  "reduce",
			})

			branches, err := succeededTaskBranches(ctx, k8sClient, "default", projectName)
			Expect(err).NotTo(HaveOccurred())

			want := []string{pkggit.TaskBranchName(string(plain.UID)), pkggit.TaskBranchName(string(winner.UID))}
			if want[0] > want[1] {
				want[0], want[1] = want[1], want[0]
			}
			Expect(branches).To(Equal(want), "expected exactly the plain Task and the winner-labeled sibling")
			Expect(branches).NotTo(ContainElement(pkggit.TaskBranchName(string(loser.UID))),
				"a Succeeded sibling WITHOUT the winner label must be excluded")
			Expect(branches).NotTo(ContainElement(pkggit.TaskBranchName(string(reduce.UID))),
				"the reduce CR's own branch must always be excluded, even when Succeeded")
		})

		// Plan 57-19 winner-integration guardrail: a winner-labeled sibling
		// that is ALSO a write-capable rung planner (Spec.Rung != "") is
		// excluded here too — its product rides the child-CRD materialization
		// leg (ensureRungWinnerCarried, tidepool.go), never its deliberately
		// empty tide/wt-<uid> branch. An executor winner (Rung=="") keeps its
		// branch carrier exactly as before this plan.
		It("excludes a Rung!=\"\" winner-labeled sibling but includes a Rung==\"\" winner-labeled sibling", func() {
			makeRungTask := func(name, rung, phase string, extraLabels map[string]string) *tideprojectv1alpha3.Task {
				labels := map[string]string{"tideproject.k8s/project": projectName}
				maps.Copy(labels, extraLabels)
				tsk := &tideprojectv1alpha3.Task{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: labels},
					Spec: tideprojectv1alpha3.TaskSpec{
						PlanRef:             "tp-rung-plan",
						FilesTouched:        []string{"file.go"},
						PromptPath:          "envelopes/x/children/task-01.json",
						DeclaredOutputPaths: []string{"file.go"},
						Rung:                rung,
					},
				}
				Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
				waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
				var got tideprojectv1alpha3.Task
				Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
				patch := client.MergeFrom(got.DeepCopy())
				got.Status.Phase = phase
				Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
				Eventually(func() string {
					var g tideprojectv1alpha3.Task
					if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
						return ""
					}
					return g.Status.Phase
				}, 5*time.Second, 50*time.Millisecond).Should(Equal(phase))
				return &got
			}
			defer cleanupTasks("gw-tp-rung-winner", "gw-tp-executor-winner")

			rungWinner := makeRungTask("gw-tp-rung-winner", "plan", "Succeeded", map[string]string{
				"tideproject.k8s/tidepool-group":  "gw-tp-reduce-2",
				"tideproject.k8s/tidepool-role":   "sibling",
				"tideproject.k8s/tidepool-winner": "true",
			})
			executorWinner := makeRungTask("gw-tp-executor-winner", "", "Succeeded", map[string]string{
				"tideproject.k8s/tidepool-group":  "gw-tp-reduce-2",
				"tideproject.k8s/tidepool-role":   "sibling",
				"tideproject.k8s/tidepool-winner": "true",
			})

			branches, err := succeededTaskBranches(ctx, k8sClient, "default", projectName)
			Expect(err).NotTo(HaveOccurred())
			Expect(branches).To(ContainElement(pkggit.TaskBranchName(string(executorWinner.UID))),
				"a Rung==\"\" (executor) winner's branch must still integrate")
			Expect(branches).NotTo(ContainElement(pkggit.TaskBranchName(string(rungWinner.UID))),
				"a Rung!=\"\" (write-capable rung planner) winner's empty branch must be excluded — its product carries via child-CRD materialization instead")
		})

		// Phase 61 Plan 61-11 Defect A: the tournament merge/graft Task
		// (createTournamentMergeMember, tournament_merge.go) carries EXACTLY
		// the winner-labeled, Rung!="" shape the test above already excludes
		// — but pre-fix it is created with NO tidepool-role label at all, so
		// git_writer.go's `role != ""` guard (line 114) skips the whole
		// exclusion block and its phantom tide/wt-<uid> branch (never
		// created — the merge dispatch's only real output is child CRDs) is
		// unconditionally appended. This spec calls the REAL
		// createTournamentMergeMember constructor (not a hand-labeled
		// fixture) so it fails against unmodified tournament_merge.go and
		// only passes once the merge member is stamped a sibling-role
		// tidepool member at creation.
		It("excludes the merge member createTournamentMergeMember actually synthesizes, and includes an ordinary Succeeded Task", func() {
			hostPlan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{Name: "gw-tp-merge-host-plan", Namespace: "default"},
				Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "gw-tp-merge-phase"},
			}
			Expect(k8sClient.Create(ctx, hostPlan)).To(Succeed())
			defer func() {
				pl := &tideprojectv1alpha3.Plan{}
				if err := k8sClient.Get(ctx, types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, pl); err == nil {
					_ = k8sClient.Delete(ctx, pl)
				}
			}()

			project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: projectName}}
			reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "gw-tp-merge-reduce", Namespace: "default"}}
			winner := &tideprojectv1alpha3.Task{
				ObjectMeta: metav1.ObjectMeta{Name: "gw-tp-merge-winner", Namespace: "default", UID: types.UID("gw-tp-merge-winner-uid")},
				Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: hostPlan.Name, Rung: "plan"},
			}

			r := &TaskReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			mergeName := tournamentMergeMemberName(reduce)
			mergeMember, cErr := r.createTournamentMergeMember(ctx, reduce, project, winner, nil, nil, mergeName)
			Expect(cErr).NotTo(HaveOccurred())
			defer cleanupTasks(mergeName, "gw-tp-merge-ordinary")

			patch := client.MergeFrom(mergeMember.DeepCopy())
			mergeMember.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
			Expect(k8sClient.Status().Patch(ctx, mergeMember, patch)).To(Succeed())
			Eventually(func() string {
				var g tideprojectv1alpha3.Task
				if err := k8sClient.Get(ctx, types.NamespacedName{Name: mergeName, Namespace: "default"}, &g); err != nil {
					return ""
				}
				return g.Status.Phase
			}, 5*time.Second, 50*time.Millisecond).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

			ordinary := makeTask("gw-tp-merge-ordinary", projectName, "Succeeded")

			branches, err := succeededTaskBranches(ctx, k8sClient, "default", projectName)
			Expect(err).NotTo(HaveOccurred())
			Expect(branches).To(ContainElement(pkggit.TaskBranchName(string(ordinary.UID))),
				"an ordinary Succeeded Task must still integrate")
			Expect(branches).NotTo(ContainElement(pkggit.TaskBranchName(string(mergeMember.UID))),
				"createTournamentMergeMember's synthesized merge member must never be treated as a mergeable branch (Defect A)")
		})
	})

	Describe("gitWriterInFlightCount", func() {
		const projectName = "gw-proj-2"

		makeGitWriterJob := func(name string, terminal bool) {
			job := &batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: "default",
					Labels: map[string]string{
						gitWriterRoleLabelKey:     gitWriterRoleLabelValue,
						"tideproject.k8s/project": projectName,
					},
				},
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							RestartPolicy: corev1.RestartPolicyNever,
							Containers:    []corev1.Container{{Name: "push", Image: "ghcr.io/jsquirrelz/tide-push:test"}},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, job)).To(Succeed())
			if terminal {
				Expect(makeFakeJobTerminal(ctx, k8sClient, name, "default", true)).To(Succeed())
			}
		}

		cleanupJobs := func(names ...string) {
			for _, n := range names {
				j := &batchv1.Job{}
				if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, j); err == nil {
					_ = k8sClient.Delete(ctx, j)
				}
			}
		}

		It("counts non-terminal git-writer Jobs for the project, excluding the named Job and terminal Jobs", func() {
			makeGitWriterJob("gw-job-running", false)
			makeGitWriterJob("gw-job-done", true)
			defer cleanupJobs("gw-job-running", "gw-job-done")

			n, err := gitWriterInFlightCount(ctx, k8sClient, "default", projectName, "")
			Expect(err).NotTo(HaveOccurred())
			Expect(n).To(Equal(1), "only the non-terminal Job should count")

			// Self-exclusion (Pitfall 7): excluding the running Job's own name
			// must not count it as "another" writer.
			nExcluded, err := gitWriterInFlightCount(ctx, k8sClient, "default", projectName, "gw-job-running")
			Expect(err).NotTo(HaveOccurred())
			Expect(nExcluded).To(Equal(0))
		})
	})

	Describe("readJobPushEnvelope", func() {
		const jobName = "gw-envelope-job"

		fakeEnvelopePod := func(name string, envelope pushResultEnvelope) {
			raw, err := json.Marshal(envelope)
			Expect(err).NotTo(HaveOccurred())
			pod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      name,
					Namespace: "default",
					Labels:    map[string]string{"job-name": jobName},
				},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "push", Image: "ghcr.io/jsquirrelz/tide-push:test"}},
				},
			}
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())
			statusPatch := client.MergeFrom(pod.DeepCopy())
			pod.Status.ContainerStatuses = []corev1.ContainerStatus{
				{
					Name: "push",
					State: corev1.ContainerState{
						Terminated: &corev1.ContainerStateTerminated{
							ExitCode: int32(envelope.ExitCode),
							Reason:   "Error",
							Message:  string(raw),
						},
					},
				},
			}
			Expect(k8sClient.Status().Patch(ctx, pod, statusPatch)).To(Succeed())
		}

		AfterEach(func() {
			pod := &corev1.Pod{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: "gw-envelope-pod", Namespace: "default"}, pod); err == nil {
				_ = k8sClient.Delete(ctx, pod)
			}
		})

		It("parses the terminated container's termination message including MissingBranches/ConflictBranch", func() {
			env := pushResultEnvelope{
				APIVersion:      "v1",
				Kind:            "PushResult",
				ProjectUID:      "proj-uid",
				Branch:          "tide/run-x-1",
				HeadSHA:         "abc123",
				ExitCode:        14,
				Reason:          "integration-incomplete",
				MissingBranches: []string{"tide/wt-a", "tide/wt-b"},
				MissingTotal:    2,
				ConflictBranch:  "",
			}
			fakeEnvelopePod("gw-envelope-pod", env)

			got, ok := readJobPushEnvelope(ctx, k8sClient, "default", jobName)
			Expect(ok).To(BeTrue())
			Expect(got.Reason).To(Equal("integration-incomplete"))
			Expect(got.MissingBranches).To(Equal([]string{"tide/wt-a", "tide/wt-b"}))
			Expect(got.MissingTotal).To(Equal(2))
		})

		It("returns (zero, false) when no pod exists for the Job", func() {
			_, ok := readJobPushEnvelope(ctx, k8sClient, "default", "gw-no-such-job")
			Expect(ok).To(BeFalse())
		})

		It("scans past a running pod to the pod that carries a termination message", func() {
			const multiJob = "gw-multi-pod-job"
			// Pod that sorts FIRST by name and has no terminated state — a
			// BackoffLimit retry pod still running while the failed pod's
			// envelope holds the real classification.
			running := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gw-multi-aaa-running",
					Namespace: "default",
					Labels:    map[string]string{"job-name": multiJob},
				},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "push", Image: "ghcr.io/jsquirrelz/tide-push:test"}},
				},
			}
			Expect(k8sClient.Create(ctx, running)).To(Succeed())
			DeferCleanup(func() { _ = k8sClient.Delete(ctx, running) })

			env := pushResultEnvelope{
				APIVersion: "v1", Kind: "PushResult", ProjectUID: "proj-uid",
				Branch: "tide/run-x-1", ExitCode: 15, Reason: "merge-conflict",
				ConflictBranch: "tide/wt-conflict",
			}
			raw, err := json.Marshal(env)
			Expect(err).NotTo(HaveOccurred())
			done := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gw-multi-zzz-done",
					Namespace: "default",
					Labels:    map[string]string{"job-name": multiJob},
				},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "push", Image: "ghcr.io/jsquirrelz/tide-push:test"}},
				},
			}
			Expect(k8sClient.Create(ctx, done)).To(Succeed())
			DeferCleanup(func() { _ = k8sClient.Delete(ctx, done) })
			sp := client.MergeFrom(done.DeepCopy())
			done.Status.ContainerStatuses = []corev1.ContainerStatus{{
				Name: "push",
				State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
					ExitCode: 15, Reason: "Error", Message: string(raw),
				}},
			}}
			Expect(k8sClient.Status().Patch(ctx, done, sp)).To(Succeed())

			got, ok := readJobPushEnvelope(ctx, k8sClient, "default", multiJob)
			Expect(ok).To(BeTrue(), "a running sibling pod must not hide the terminated pod's envelope")
			Expect(got.Reason).To(Equal("merge-conflict"))
			Expect(got.ConflictBranch).To(Equal("tide/wt-conflict"))
		})
	})

	Describe("buildPushJob labels", func() {
		It("stamps both git-writer labels so the D-02 List gate can find it", func() {
			project := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: "gw-label-proj", Namespace: "default", UID: types.UID("uid-label-proj")},
				Spec: tideprojectv1alpha3.ProjectSpec{
					SchemaRevision: "v1alpha3",
					TargetRepo:     "https://example.com/x.git",
					Git:            &tideprojectv1alpha3.GitConfig{RepoURL: "https://example.com/x.git", CredsSecretRef: "c"},
				},
			}
			job := buildPushJob(project, "tide-projects", PushOptions{
				TidePushImage: "ghcr.io/jsquirrelz/tide-push:test",
				Branch:        "tide/run-x-1",
				CommitMessage: "tide: project complete",
			}, k8sClient.Scheme())
			Expect(job.Labels).To(HaveKeyWithValue(gitWriterRoleLabelKey, gitWriterRoleLabelValue))
			Expect(job.Labels).To(HaveKeyWithValue("tideproject.k8s/project", project.Name))
		})
	})
})
