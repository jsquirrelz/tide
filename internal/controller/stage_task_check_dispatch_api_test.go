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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Produced Git content and executor termination are fixtures. The independent
// dispatcher uses real retained input/output/settlement, API, Lease and transport;
// envtest runs no worker Pod or inference request.
func stageTaskCheckCandidateFixture(root string, project *tidev1.Project, task *tidev1.Task) string {
	repo, err := openStageRepository(root, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.ReadTaskExecutionInput(context.Background(), repo, task)
	Expect(err).NotTo(HaveOccurred())
	base, err := repo.CommitObject(plumbing.NewHash(input.BaseCommit))
	Expect(err).NotTo(HaveOccurred())
	tree, err := base.Tree()
	Expect(err).NotTo(HaveOccurred())
	blob := &plumbing.MemoryObject{}
	blob.SetType(plumbing.BlobObject)
	w, err := blob.Writer()
	Expect(err).NotTo(HaveOccurred())
	_, err = w.Write([]byte("fixture produced Task output\n"))
	Expect(err).NotTo(HaveOccurred())
	Expect(w.Close()).To(Succeed())
	hash, err := repo.Storer.SetEncodedObject(blob)
	Expect(err).NotTo(HaveOccurred())
	tree.Entries = append(tree.Entries, object.TreeEntry{Name: "out.txt", Mode: filemode.Regular, Hash: hash})
	sort.Sort(object.TreeEntrySorter(tree.Entries))
	encoded := &plumbing.MemoryObject{}
	Expect(tree.Encode(encoded)).To(Succeed())
	treeHash, err := repo.Storer.SetEncodedObject(encoded)
	Expect(err).NotTo(HaveOccurred())
	author := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1000, 0).UTC()}
	commit := &object.Commit{Author: author, Committer: author, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: fmt.Sprintf("fixture candidate %d", task.Status.StageExecution.Attempt)}
	encoded = &plumbing.MemoryObject{}
	Expect(commit.Encode(encoded)).To(Succeed())
	candidate, err := repo.Storer.SetEncodedObject(encoded)
	Expect(err).NotTo(HaveOccurred())
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName("refs/tide/fixture-task-candidates/"+string(task.UID)), candidate))).To(Succeed())
	// This fixture has no Project bootstrap controller. Initialize its original
	// branch explicitly; independent check dispatch must leave it untouched.
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), base.Hash))).To(Succeed())
	return candidate.String()
}

// Initial intent publication repeats the same executor proof before writing.
// Only that proof can be shared. Every guard still reconstructs a fresh input
// and a change to the authenticated catalog must stop publication.
func assertTaskCheckPreparationReads(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project) {
	GinkgoHelper()
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	lease, err := testAdmissionLeaseStore(r.Deps.CompletionReader, r.Client).Acquire(ctx, project, "check-preparation-reads")
	Expect(err).NotTo(HaveOccurred())
	Expect(lease.Run(ctx, func(ctx context.Context) error {
		proofs, reused := 0, 0
		read := stageadmission.WithAdmissionTiming(ctx, func(event stageadmission.AdmissionTiming) {
			switch event.Operation {
			case "preparation-input":
				proofs++
			case "verify-reuse":
				reused++
			}
		})
		requested := r.stageTaskCheckNow().UTC().Truncate(time.Second)
		prepare := func() (*stageadmission.TaskCheckInput, error) {
			in, _, err := r.stageTaskCheckPreparationInputForBase(read, repo, task, lease, false, requested)
			return in, err
		}
		first, err := prepare()
		if err != nil {
			return err
		}
		second, err := prepare()
		if err != nil {
			return err
		}
		Expect(second).To(Equal(first))
		Expect(second.Subject).NotTo(BeIdenticalTo(first.Subject))
		Expect(proofs).To(Equal(1), "unchanged intent guard repeated executor verification")
		Expect(reused).To(Equal(1))
		read = stageadmission.WithReadSession(read)
		_, err = prepare()
		Expect(err).NotTo(HaveOccurred())
		Expect(proofs).To(Equal(2), "new session inherited a previous verification")
		branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
		original, err := repo.Reference(branch, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(repo.Storer.RemoveReference(branch)).To(Succeed())
		_, err = prepare()
		Expect(repo.Storer.SetReference(original)).To(Succeed())
		Expect(err).To(HaveOccurred(), "a changed integration branch escaped preparation")
		return nil
	})).To(Succeed())
}

func assertStageTaskCheckNormalDispatch(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, ready *bool, accept bool) {
	r.Deps.VerifierImage = "example.invalid/verifier@sha256:" + strings.Repeat("b", 64)
	r.Deps.VerifyDefaults = VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}
	executor := task.Status.StageExecution.DeepCopy()
	_, _, err := stageTaskCheckReconcileFixture(ctx, r, task)
	Expect(err).NotTo(HaveOccurred(), "production dispatch gate must retain observation without check intent")
	Expect(task.Status.StageCheckExecution).To(BeNil())
	r.StageTaskDispatchEnabled = true
	_, _, err = stageTaskCheckReconcileFixture(ctx, r, task)
	Expect(err).To(HaveOccurred(), "recovery readiness and billing halt must prevent check intent")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(task.Status.StageCheckExecution).To(BeNil())
	*ready = true
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	meta.RemoveStatusCondition(&project.Status.Conditions, tidev1.ConditionBillingHalt)
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	assertStageTaskWorkHeld(ctx, project, func() {
		result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred(), "a Project hold must stop independent check admission without an error retry")
		Expect(result.RequeueAfter).To(Equal(30 * time.Second))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(task.Status.StageCheckExecution).To(BeNil())
		Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
	})
	// Equality is insufficient for a Project cap. A prepared independent intent
	// may wait without a reservation or Job, and cannot inherit consumed bypass.
	project.Spec.Budget.AbsoluteCapCents = project.Status.Budget.CostSpentCents + r.Deps.ReserveEstimateCents
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	if !accept {
		assertTaskCheckPreparationReads(ctx, r, task, project)
	}
	fault := &stageTaskDispatchFault{Client: k8sClient, lane: "verifier", boundary: "intent", failure: errors.New("lost independent check dispatch response")}
	r.Client = fault
	_, _, err = stageTaskCheckReconcileFixture(ctx, r, task)
	Expect(errors.Is(err, fault.failure)).To(BeTrue(), "intent: %v", err)
	Expect(fault.boundary).To(BeEmpty())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	interruptions := make([]map[string]any, 1, 5)
	interruptions[0] = map[string]any{"boundary": "intent", "taskResourceVersion": task.ResourceVersion, "checkExecution": task.Status.StageCheckExecution.DeepCopy(), "jobCreates": fault.creates}
	_, _, err = stageTaskCheckReconcileFixture(ctx, r, task)
	Expect(err).To(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(task.Status.StageCheckExecution).NotTo(BeNil())
	Expect(task.Status.StageCheckExecution.Reservation).To(BeNil())
	Expect(task.Status.StageCheckExecution.DispatchStartedAt).To(BeNil())
	project.Spec.Budget.AbsoluteCapCents++
	if project.Annotations["test.tideproject.k8s/integration-recheck"] == "true" {
		// This separate fixture budgets its first check and rechecks. The
		// equality refusal above still executes before the declared headroom.
		project.Spec.Budget.AbsoluteCapCents = 10000
	}
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	// A sibling can integrate after this independent check input was retained.
	// Preserve its original base and attempt; a branch rewrite still blocks it.
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	retained, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	originalCheck := task.Status.StageCheckExecution.DeepCopy()
	branchName := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	diverged := stageTaskCheckBranchFixture(repo, retained.BaseCommit, false)
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branchName, diverged))).To(Succeed())
	_, _, err = stageTaskCheckReconcileFixture(ctx, r, task)
	Expect(err).To(HaveOccurred(), "a branch rewrite must prevent admission")
	Expect(task.Status.StageCheckExecution.Reservation).To(BeNil())
	Expect(task.Status.StageCheckExecution.DispatchStartedAt).To(BeNil())
	Expect(fault.creates).To(BeZero())
	advanced := plumbing.NewHash(retained.BaseCommit)
	if !accept {
		advanced = stageTaskCheckBranchFixture(repo, retained.BaseCommit, true)
	}
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branchName, advanced))).To(Succeed())
	// Every mutation boundary validates this input. Its synchronous read may
	// share native evidence, with uncached final object/reference fences; an
	// identical guard before the next write reuses that validation behind a
	// fresh API fence and receives its own copy.
	lease, err := testAdmissionLeaseStore(r.Deps.CompletionReader, r.Client).Acquire(ctx, project, "task-check-read-work")
	Expect(err).NotTo(HaveOccurred())
	Expect(lease.Run(ctx, func(ctx context.Context) error {
		original := repo.Storer
		counter := &outcomeDispatchObservationCounter{Storer: original, fs: original.(interface{ Filesystem() billy.Filesystem }).Filesystem(), reads: make(map[plumbing.Hash]int)}
		counted := *repo
		counted.Storer = counter
		for n := range 2 {
			counter.reads = make(map[plumbing.Hash]int)
			read, err := r.verifyStageTaskCheckDispatchInput(ctx, &counted, task, project, lease, 250)
			if err != nil {
				return err
			}
			Expect(read).To(Equal(retained))
			Expect(counter.reads[plumbing.NewHash(task.Status.StageCheckExecution.Input.Commit)]).To(Equal(1-n), "one Task check input validation repeated native input traversal")
			read.Subject.Prompt = "caller mutation"
		}
		// Mutation between retained-input authentication and current Project
		// checks must fail the final native catalog fence before financial use.
		// A new read session holds no earlier verification to reuse.
		ctx = stageadmission.WithReadSession(ctx)
		reader := r.Deps.CompletionReader
		changed := false
		injected := &outcomeDispatchAPI{Client: k8sClient, afterGet: func(_ context.Context, object client.Object) error {
			if _, ok := object.(*tidev1.Project); !ok || changed {
				return nil
			}
			changed = true
			return repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/test-task-check-read-drift", plumbing.NewHash(task.Status.StageCheckExecution.Input.Commit)))
		}}
		r.Deps.CompletionReader = injected
		_, err := r.verifyStageTaskCheckDispatchInput(ctx, &counted, task, project, lease, 250)
		r.Deps.CompletionReader = reader
		Expect(changed).To(BeTrue())
		Expect(errors.Is(err, stageadmission.ErrNativeReferencesChanged)).To(BeTrue(), "changed native catalog escaped Task check input observation: %v", err)
		Expect(repo.Storer.RemoveReference("refs/tide/test-task-check-read-drift")).To(Succeed())

		// Every call in the same Lease/context must read current API versions.
		for _, kind := range []string{"Task", "Project"} {
			fired := false
			r.Deps.CompletionReader = &outcomeDispatchAPI{Client: k8sClient, afterGet: func(_ context.Context, object client.Object) error {
				if kind == "Task" {
					if _, ok := object.(*tidev1.Task); !ok {
						return nil
					}
				} else if _, ok := object.(*tidev1.Project); !ok {
					return nil
				}
				fired = true
				object.SetResourceVersion("changed")
				return nil
			}}
			_, err := r.verifyStageTaskCheckDispatchInput(ctx, &counted, task, project, lease, 250)
			r.Deps.CompletionReader = reader
			Expect(fired).To(BeTrue(), kind)
			Expect(err).To(HaveOccurred(), kind)
		}
		// An earlier verification error retains priority over a final catalog
		// drift. A failed verification must never return a reusable input.
		verificationFailure := errors.New("owned Task check verification failure")
		r.Deps.CompletionReader = &outcomeDispatchAPI{Client: k8sClient, afterGet: func(_ context.Context, object client.Object) error {
			if _, ok := object.(*tidev1.Project); !ok {
				return nil
			}
			if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/test-task-check-error-priority", plumbing.NewHash(task.Status.StageCheckExecution.Input.Commit))); err != nil {
				return err
			}
			return verificationFailure
		}}
		read, err := r.verifyStageTaskCheckDispatchInput(ctx, &counted, task, project, lease, 250)
		r.Deps.CompletionReader = reader
		Expect(read).To(BeNil())
		Expect(errors.Is(err, verificationFailure)).To(BeTrue())
		Expect(repo.Storer.RemoveReference("refs/tide/test-task-check-error-priority")).To(Succeed())
		// Even the original filesystem storer's object cache cannot authorize
		// a new validation after its authentic loose object disappears. Within
		// one read session an identical guard reuses the immutable evidence it
		// already authenticated; a new session authenticates it again.
		ctx = stageadmission.WithReadSession(ctx)
		hash := task.Status.StageCheckExecution.Input.Commit
		objectPath := "objects/" + hash[:2] + "/" + hash[2:]
		Expect(counter.fs.Rename(objectPath, objectPath+".owned-read-test")).To(Succeed())
		_, err = r.verifyStageTaskCheckDispatchInput(ctx, &counted, task, project, lease, 250)
		Expect(counter.fs.Rename(objectPath+".owned-read-test", objectPath)).To(Succeed())
		Expect(err).To(HaveOccurred())
		// A new validation cannot inherit the previous call's branch proof.
		Expect(repo.Storer.RemoveReference(branchName)).To(Succeed())
		_, err = r.verifyStageTaskCheckDispatchInput(ctx, &counted, task, project, lease, 250)
		Expect(err).To(HaveOccurred())
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(branchName, advanced))).To(Succeed())
		return nil
	})).To(Succeed())
	for _, boundary := range []string{"reservation", "create", "binding", "activation"} {
		fault.boundary = boundary
		_, _, err := stageTaskCheckReconcileFixture(ctx, r, task)
		Expect(errors.Is(err, fault.failure)).To(BeTrue(), "%s: %v", boundary, err)
		Expect(fault.boundary).To(BeEmpty(), boundary)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
		interruptions = append(interruptions, map[string]any{"boundary": boundary, "taskResourceVersion": task.ResourceVersion, "checkExecution": task.Status.StageCheckExecution.DeepCopy(), "jobCreates": fault.creates})
		if boundary == "reservation" {
			Expect(task.Status.StageCheckExecution.Reservation.Cents).To(Equal(int64(250)))
			Expect(task.Status.StageCheckExecution.DispatchStartedAt).To(BeNil())
			r.Deps.Reservations = budget.NewReservationStore()
		}
	}
	Expect(fault.creates).To(Equal(1))
	bound, job, err := stageTaskCheckReconcileFixture(ctx, r, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(*job.Spec.Suspend).To(BeFalse())
	Expect(job.Annotations[stageJobActivatedAnnotation]).To(Equal(string(job.UID)))
	Expect(bound.Status.StageCheckExecution.JobUID).To(Equal(string(job.UID)))
	Expect(job.Labels["tideproject.k8s/role"]).To(Equal("verifier"))
	Expect(reflect.DeepEqual(bound.Status.StageExecution, executor)).To(BeTrue())
	Expect(fault.creates).To(Equal(1))
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(Equal(int64(250)))
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, bound)
	Expect(err).NotTo(HaveOccurred())
	branch, err := repo.Reference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), false)
	Expect(err).NotTo(HaveOccurred())
	Expect(branch.Hash()).To(Equal(advanced))
	Expect(input).To(Equal(retained))
	Expect(bound.Status.StageCheckExecution.Input).To(Equal(originalCheck.Input))
	Expect(bound.Status.StageCheckExecution.ID).To(Equal(originalCheck.ID))
	Expect(bound.Status.StageCheckExecution.RequestedAt).To(Equal(originalCheck.RequestedAt))
	Expect(input.CandidateCommit).NotTo(Equal(input.BaseCommit))
	retainStageTaskCheckDispatchEvidence(project, bound, job, input, interruptions)
	assertStageTaskCheckCompletionAPI(ctx, r, bound, project, job, ready, accept)
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	})
}

func stageTaskCheckReconcileFixture(ctx context.Context, r *TaskReconciler, task *tidev1.Task) (*tidev1.Task, *batchv1.Job, error) {
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	if e := task.Status.StageCheckExecution; e != nil && e.JobUID != "" {
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)).To(Succeed())
		return task, &job, err
	}
	return task, nil, err
}

func retainStageTaskCheckDispatchEvidence(project *tidev1.Project, task *tidev1.Task, job *batchv1.Job, input *stageadmission.TaskCheckInput, interruptions []map[string]any) {
	path := os.Getenv("TIDE_STAGE_TASK_CHECK_DISPATCH_EVIDENCE")
	if path == "" {
		return
	}
	rawSpec, err := json.Marshal(job.Spec)
	Expect(err).NotTo(HaveOccurred())
	result := map[string]any{
		"qualification": "envtest independent check dispatch; fixture executor Git/output/status; no verifier Pod, inference, debit or acceptance",
		"project":       map[string]any{"name": project.Name, "namespace": project.Namespace, "uid": project.UID, "resourceVersion": project.ResourceVersion, "budget": project.Status.Budget},
		"task":          map[string]any{"name": task.Name, "uid": task.UID, "resourceVersion": task.ResourceVersion, "executor": task.Status.StageExecution, "checkExecution": task.Status.StageCheckExecution},
		"job":           map[string]any{"name": job.Name, "uid": job.UID, "resourceVersion": job.ResourceVersion, "labels": job.Labels, "suspend": job.Spec.Suspend, "activatedUID": job.Annotations[stageJobActivatedAnnotation], "specSHA256": fmt.Sprintf("%x", sha256.Sum256(rawSpec))},
		"input":         input, "interruptions": interruptions,
	}
	raw, err := json.MarshalIndent(result, "", "  ")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(path, append(raw, '\n'), 0600)).To(Succeed())
}

// Same-tree commits isolate branch ancestry from verifier content and runtime.
func stageTaskCheckBranchFixture(repo *gogit.Repository, base string, descendant bool) plumbing.Hash {
	parent, err := repo.CommitObject(plumbing.NewHash(base))
	Expect(err).NotTo(HaveOccurred())
	signature := object.Signature{Name: "Sibling", Email: "sibling@example.invalid", When: time.Unix(1001, 0).UTC()}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: parent.TreeHash, Message: "sibling integration"}
	if descendant {
		commit.ParentHashes = []plumbing.Hash{parent.Hash}
	}
	encoded := &plumbing.MemoryObject{}
	Expect(commit.Encode(encoded)).To(Succeed())
	hash, err := repo.Storer.SetEncodedObject(encoded)
	Expect(err).NotTo(HaveOccurred())
	return hash
}
