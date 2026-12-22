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
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type proposalFixture struct {
	r       *ProjectReconciler
	api     client.Client
	project *tidev1.Project
	repo    *gogit.Repository
	req     stageadmission.RescopeProposalRequest
}

func newProposalFixture(t *testing.T, mutate func(*tidev1.Project), objects ...client.Object) *proposalFixture {
	t.Helper()
	root := t.TempDir()
	const uid = "proposal-project"
	repo, err := gogit.PlainInit(filepath.Join(root, uid, "workspace", "repo.git"), true)
	if err != nil {
		t.Fatal(err)
	}
	store := func(c *object.Commit) plumbing.Hash {
		encoded := repo.Storer.NewEncodedObject()
		if err := c.Encode(encoded); err != nil {
			t.Fatal(err)
		}
		hash, err := repo.Storer.SetEncodedObject(encoded)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	tree := repo.Storer.NewEncodedObject()
	if err := (&object.Tree{}).Encode(tree); err != nil {
		t.Fatal(err)
	}
	treeHash, err := repo.Storer.SetEncodedObject(tree)
	if err != nil {
		t.Fatal(err)
	}
	sig := object.Signature{Name: "Operator", Email: "operator@example.invalid", When: time.Unix(1, 0)}
	base := store(&object.Commit{Author: sig, Committer: sig, TreeHash: treeHash, Message: "base\n"})
	proposal := store(&object.Commit{Author: sig, Committer: sig, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base}, Message: "replacement\n"})
	req := stageadmission.RescopeProposalRequest{RemoteRef: "refs/heads/operator/replacement", Commit: proposal.String()}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", Namespace: "fixture", UID: uid, Generation: 1,
		Annotations: map[string]string{tidev1.AnnotationStageRescopeProposal: string(raw)}},
		Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages, Git: &tidev1.GitConfig{RepoURL: "https://example.invalid/code.git", CredsSecretRef: "git-creds"}}}
	project.Status.Git = tidev1.GitStatus{CloneComplete: true, BranchName: "tide/run-delivery", BaseSHA: base.String()}
	if mutate != nil {
		mutate(project)
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}).WithObjects(append(objects, project)...).Build()
	if err := api.Get(t.Context(), client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	r := &ProjectReconciler{Client: api, Scheme: scheme, StageWorkspaceRoot: root, StageAdmissionEnabled: true,
		SharedPVCName: "tide-projects", Deps: PlannerReconcilerDeps{TidePushImage: "example.invalid/tide-push:test"}}
	return &proposalFixture{r: r, api: api, project: project, repo: repo, req: req}
}

func (f *proposalFixture) reconcile(t *testing.T) *metav1.Condition {
	t.Helper()
	if err := f.r.reconcileStageRescopeProposal(t.Context(), f.project); err != nil {
		t.Fatal(err)
	}
	if err := f.api.Get(t.Context(), client.ObjectKeyFromObject(f.project), f.project); err != nil {
		t.Fatal(err)
	}
	c := meta.FindStatusCondition(f.project.Status.Conditions, tidev1.ConditionStageProposalRetained)
	if c == nil {
		t.Fatal("no StageProposalRetained condition")
	}
	return c
}

func (f *proposalFixture) job(t *testing.T) (*batchv1.Job, error) {
	t.Helper()
	var job batchv1.Job
	err := f.api.Get(t.Context(), client.ObjectKey{Namespace: f.project.Namespace, Name: rescopeProposalJobName(f.project.UID, f.req)}, &job)
	return &job, err
}

func expectProposalCondition(t *testing.T, c *metav1.Condition, status metav1.ConditionStatus, reason, commit string) {
	t.Helper()
	if c.Status != status || c.Reason != reason || !strings.Contains(c.Message, commit) {
		t.Fatalf("condition = %s/%s %q; want %s/%s naming %s", c.Status, c.Reason, c.Message, status, reason, commit)
	}
}

func TestStageRescopeProposalDispatchesOneFetchJob(t *testing.T) {
	t.Parallel()
	f := newProposalFixture(t, nil)
	expectProposalCondition(t, f.reconcile(t), metav1.ConditionFalse, "Fetching", f.req.Commit)
	job, err := f.job(t)
	if err != nil {
		t.Fatal(err)
	}
	spec := job.Spec.Template.Spec
	args := spec.Containers[0].Args
	for _, want := range []string{"--mode=fetch-proposal", "--workspace=/workspace", "--project-uid=" + string(f.project.UID),
		"--proposal-ref=" + f.req.RemoteRef, "--proposal-commit=" + f.req.Commit, "--base-sha=" + f.project.Status.Git.BaseSHA} {
		if !slices.Contains(args, want) {
			t.Fatalf("fetch Job args %v lack %s", args, want)
		}
	}
	if !metav1.IsControlledBy(job, f.project) || spec.ServiceAccountName != pushSAName || spec.Containers[0].EnvFrom[0].SecretRef.Name != "git-creds" ||
		spec.Containers[0].VolumeMounts[0].SubPath != string(f.project.UID)+"/workspace" || job.Spec.ActiveDeadlineSeconds == nil || job.Spec.TTLSecondsAfterFinished != nil {
		t.Fatalf("fetch Job does not reuse the tide-push credential and workspace boundary: %+v", job.Spec)
	}
	f.reconcile(t)
	var jobs batchv1.JobList
	if err := f.api.List(t.Context(), &jobs); err != nil || len(jobs.Items) != 1 {
		t.Fatalf("replay created %d Jobs: %v", len(jobs.Items), err)
	}
}

func TestStageRescopeProposalReportsFetchOutcome(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, envelope, jobReason, want string
		succeeded                       bool
	}{
		{name: "history", envelope: pkggit.RescopeProposalHistoryTooWide, want: "HistoryTooWide"},
		{name: "missing ref", envelope: pkggit.RescopeProposalRefNotFound, want: "RefNotFound"},
		{name: "not descended", envelope: pkggit.RescopeProposalNotDescended, want: "NotDescendedFromBase"},
		{name: "deadline", jobReason: jobReasonDeadlineExceeded, want: "TimedOut"},
		{name: "no envelope", want: "FetchFailed"},
		{name: "unverified success", envelope: pkggit.RescopeProposalRetained, succeeded: true, want: "RetentionUnverified"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newProposalFixture(t, nil)
			name := rescopeProposalJobName(f.project.UID, f.req)
			condition := batchv1.JobCondition{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: c.jobReason}
			if c.succeeded {
				condition = batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}
			}
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: f.project.Namespace}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{condition}}}
			if err := f.r.ownProposalJob(job, f.project); err != nil {
				t.Fatal(err)
			}
			if err := f.api.Create(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			if c.envelope != "" {
				message, _ := json.Marshal(pushResultEnvelope{Kind: "RescopeProposalResult", Reason: c.envelope, HeadSHA: f.req.Commit})
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name + "-pod", Namespace: f.project.Namespace, Labels: map[string]string{"job-name": name}},
					Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: string(message)}}}}}}
				if err := f.api.Create(t.Context(), pod); err != nil {
					t.Fatal(err)
				}
			}
			expectProposalCondition(t, f.reconcile(t), metav1.ConditionFalse, c.want, f.req.Commit)
			if _, err := f.job(t); err != nil {
				t.Fatalf("failed fetch Job was not retained as evidence: %v", err)
			}
		})
	}
}

func TestStageRescopeProposalTrustsGitNotTheJob(t *testing.T) {
	t.Parallel()
	f := newProposalFixture(t, nil)
	expectProposalCondition(t, f.reconcile(t), metav1.ConditionFalse, "Fetching", f.req.Commit)
	if err := f.repo.Storer.SetReference(plumbing.NewHashReference(pkggit.RescopeProposalReference(string(f.project.UID), f.req.Commit), plumbing.NewHash(f.req.Commit))); err != nil {
		t.Fatal(err)
	}
	expectProposalCondition(t, f.reconcile(t), metav1.ConditionTrue, "ProposalRetained", f.req.Commit)
	if _, err := f.job(t); !apierrors.IsNotFound(err) {
		t.Fatalf("verified fetch Job was not removed: %v", err)
	}
	expectProposalCondition(t, f.reconcile(t), metav1.ConditionTrue, "ProposalRetained", f.req.Commit)
}

func TestStageRescopeProposalRefusesWithoutAdmissionOrWorkspace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		mutate     func(*tidev1.Project)
		disabled   bool
	}{
		{name: "admission disabled", want: "StageAdmissionDisabled", disabled: true},
		{name: "clone pending", want: "WorkspaceNotReady", mutate: func(p *tidev1.Project) { p.Status.Git.CloneComplete = false }},
		{name: "legacy Project", want: "InvalidRequest", mutate: func(p *tidev1.Project) { p.Spec.TopologyMode = "" }},
		{name: "tag reference", want: "InvalidRequest", mutate: func(p *tidev1.Project) {
			p.Annotations[tidev1.AnnotationStageRescopeProposal] = `{"remoteRef":"refs/tags/v1","commit":"` + strings.Repeat("a", 40) + `"}`
		}},
		{name: "unknown field", want: "InvalidRequest", mutate: func(p *tidev1.Project) {
			p.Annotations[tidev1.AnnotationStageRescopeProposal] = `{"remoteRef":"refs/heads/x","commit":"` + strings.Repeat("a", 40) + `","force":true}`
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newProposalFixture(t, c.mutate)
			f.r.StageAdmissionEnabled = !c.disabled
			if got := f.reconcile(t); got.Status != metav1.ConditionFalse || got.Reason != c.want {
				t.Fatalf("condition = %s/%s; want False/%s", got.Status, got.Reason, c.want)
			}
			var jobs batchv1.JobList
			if err := f.api.List(t.Context(), &jobs); err != nil || len(jobs.Items) != 0 {
				t.Fatalf("refused request created %d Jobs: %v", len(jobs.Items), err)
			}
		})
	}
}
