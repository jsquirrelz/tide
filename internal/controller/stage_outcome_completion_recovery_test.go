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
	"os"
	"path/filepath"
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeCompletionMissingAndUnbound(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"invalid transport", "missing transport", "missing Job", "unbound terminal", "unbound absent"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, p, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			r.OutcomeDispatchEnabled = false
			path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")
			if mode == "invalid transport" {
				if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if mode != "unbound terminal" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "missing Job" || mode == "unbound absent" {
				if err := r.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "unbound terminal" || mode == "unbound absent" {
				s.Status.VerificationExecution.JobUID = ""
				s.Status.VerificationExecution.State = stageExecutionRequested
				if err := r.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			spent := p.Status.Budget.CostSpentCents
			for range 3 {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			e := s.Status.VerificationExecution
			cost := int64(10)
			if mode == "unbound terminal" {
				cost = 13
			}
			if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != cost || p.Status.Budget.CostSpentCents != spent+cost || p.Status.Budget.PendingUsage != nil {
				t.Fatal("recovery lacked one exact conservative debit")
			}
			if mode == "missing Job" || mode == "unbound absent" {
				if e.State != stageExecutionUnknown || e.Output != nil {
					t.Fatal("absence fabricated transport or success")
				}
			} else if e.State != stageExecutionFailed || e.Output == nil {
				t.Fatal("terminal recovery lacked failed output")
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStageOutcomeCompletionWaitsForStoppedWork(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"active count", "live Pod", "ambiguous Pod", "conflicting Pod labels", "nonterminal Job"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, p, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			before := s.Status.VerificationExecution.DeepCopy()
			if mode == "active count" || mode == "nonterminal Job" {
				if mode == "active count" {
					job.Status.Active = 1
				} else {
					job.Status.Conditions = nil
				}
				if err := r.Status().Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			} else {
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "synthetic-outcome-pod", UID: types.UID("synthetic-pod"), OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if mode == "ambiguous Pod" {
					pod.OwnerReferences[0].UID = "another-job"
				}
				if mode == "conflicting Pod labels" {
					pod.Labels = map[string]string{"controller-uid": "another-job"}
					pod.Status.Phase = corev1.PodSucceeded
				}
				if err := r.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)})
			if (mode == "ambiguous Pod" || mode == "conflicting Pod labels") && err == nil {
				t.Fatal("ambiguous ownership was not held")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, s.Status.VerificationExecution) || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
				t.Fatal("active or ambiguous work changed output or accounting")
			}
			if p.Annotations[budget.StageBypassClaimAnnotation] != "" {
				t.Fatal("completion consumed an admission grant")
			}
		})
	}
}

// earlierRunPod is the finished Pod of another run of the same Stage or Task. The
// Job controller marks a Pod with its Job's name and UID; TIDE's own labels name the
// owner and an attempt number, and a new revision counts attempts from 1 again.
func earlierRunPod(namespace, jobName, ownerUID, role string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "earlier-run-pod", UID: "earlier-pod", ResourceVersion: "1",
		OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: jobName, UID: "earlier-job", Controller: new(true)}},
		Labels: map[string]string{"batch.kubernetes.io/job-name": jobName, "job-name": jobName, "batch.kubernetes.io/controller-uid": "earlier-job", "controller-uid": "earlier-job",
			"tideproject.k8s/stage-uid": ownerUID, "tideproject.k8s/task-uid": ownerUID, "tideproject.k8s/role": role, "tideproject.k8s/attempt": "1"}},
		Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
}

// Incident: a rescoped Stage never finished its new check. The Pod of the check of
// its replaced revision was still there and also carried attempt 1.
func TestStageOutcomeCompletesBesideTheCheckOfAnEarlierRevision(t *testing.T) {
	t.Parallel()
	for _, output := range []string{"retained", "missing"} {
		t.Run(output, func(t *testing.T) {
			t.Parallel()
			r, p, s, _ := terminalSyntheticOutcome(t)
			ctx := t.Context()
			pod := earlierRunPod(s.Namespace, "tide-stage-outcome-0000000000000000000000000000000000000000", string(s.UID), "verifier")
			pod.ResourceVersion = ""
			if err := r.Create(ctx, pod); err != nil {
				t.Fatal(err)
			}
			if output == "missing" {
				if err := os.Remove(filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")); err != nil {
					t.Fatal(err)
				}
			}
			for range 3 {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
			}
			if e := s.Status.VerificationExecution; !e.Settled || e.Output == nil {
				t.Fatalf("the check did not settle: %+v", e)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(pod), pod); err != nil {
				t.Fatal("the earlier check's Pod was removed:", err)
			}
		})
	}
}

// Every mark must name the other Job. A Pod with one that names this run, or with
// none, stays ambiguous and holds the run.
func TestRunsRecognizeThePodsOfAnotherRun(t *testing.T) {
	t.Parallel()
	const uid = "scope-uid"
	run := tidev1.StagePlannerExecution{JobName: "tide-stage-outcome-this", Attempt: 1}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", UID: uid}, Status: tidev1.StageStatus{VerificationExecution: &tidev1.StageOutcomeExecution{StagePlannerExecution: run}}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", UID: uid}, Status: tidev1.TaskStatus{
		StageExecution:      &tidev1.StageTaskExecution{JobName: run.JobName, Attempt: 1},
		StageCheckExecution: &tidev1.StageTaskCheckExecution{JobName: run.JobName, Attempt: 1}}}
	for kind, identify := range map[string]func(*corev1.Pod) (string, bool, error){
		"Stage check": func(pod *corev1.Pod) (string, bool, error) { return stageOutcomeAccountingPod(scope, pod, "this-job") },
		"executor":    func(pod *corev1.Pod) (string, bool, error) { return stageTaskUnknownPodIdentity(task, pod, "this-job") },
		"Task check": func(pod *corev1.Pod) (string, bool, error) {
			return stageTaskCheckUnknownPodIdentity(task, pod, "this-job")
		},
	} {
		for change, test := range map[string]struct {
			edit func(*corev1.Pod)
			own  bool
			held bool
		}{
			"another run": {edit: func(*corev1.Pod) {}},
			"this run": {own: true, edit: func(pod *corev1.Pod) {
				*pod = *earlierRunPod("ns", run.JobName, uid, "verifier")
				claimJob(pod, "this-job")
			}},
			"no owner":               {held: true, edit: func(pod *corev1.Pod) { pod.OwnerReferences = nil }},
			"owner is no Job":        {held: true, edit: func(pod *corev1.Pod) { pod.OwnerReferences[0].Kind = "ReplicaSet" }},
			"owner without UID":      {held: true, edit: func(pod *corev1.Pod) { pod.OwnerReferences[0].UID = "" }},
			"Job of another program": {held: true, edit: func(pod *corev1.Pod) { *pod = *earlierRunPod("ns", "nightly-report", uid, "verifier") }},
			"unmarked":               {held: true, edit: func(pod *corev1.Pod) { delete(pod.Labels, "batch.kubernetes.io/job-name") }},
			"names this Job":         {held: true, edit: func(pod *corev1.Pod) { pod.Labels["job-name"] = run.JobName }},
			"carries this Job's UID": {held: true, edit: func(pod *corev1.Pod) { pod.Labels["controller-uid"] = "this-job" }},
			"owner has this UID":     {held: true, edit: func(pod *corev1.Pod) { claimJob(pod, "this-job") }},
		} {
			t.Run(kind+"/"+change, func(t *testing.T) {
				pod := earlierRunPod("ns", "tide-stage-outcome-earlier", uid, "verifier")
				test.edit(pod)
				_, own, err := identify(pod)
				if test.held {
					if err == nil {
						t.Fatal("ambiguous Pod was not held")
					}
					return
				}
				if err != nil || own != test.own {
					t.Fatalf("own %v, want %v: %v", own, test.own, err)
				}
			})
		}
	}
}

// claimJob gives the Pod's owner and labels the UID of one Job.
func claimJob(pod *corev1.Pod, uid types.UID) {
	pod.OwnerReferences[0].UID = uid
	pod.Labels["controller-uid"], pod.Labels["batch.kubernetes.io/controller-uid"] = string(uid), string(uid)
}
