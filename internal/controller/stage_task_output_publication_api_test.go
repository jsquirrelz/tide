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
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitobject "github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The input is synthetic; real Git objects qualify output lineage and retention,
// not Task input admission. There is no executor process in this API fixture.
func stageTaskPublicationRepository(task *tidev1.Task) (*gogit.Repository, tidev1.StageArtifactRef) {
	dir := GinkgoT().TempDir()
	repo, err := gogit.PlainInit(dir, false)
	Expect(err).NotTo(HaveOccurred())
	raw := []byte(`{"fixture":"task publication input"}`)
	Expect(os.WriteFile(filepath.Join(dir, "task-input.json"), raw, 0600)).To(Succeed())
	wt, err := repo.Worktree()
	Expect(err).NotTo(HaveOccurred())
	_, err = wt.Add("task-input.json")
	Expect(err).NotTo(HaveOccurred())
	commit, err := wt.Commit("task publication fixture", &gogit.CommitOptions{Author: &gitobject.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1, 0)}})
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(raw)
	return repo, tidev1.StageArtifactRef{Path: "task-input.json", Commit: commit.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(task.UID)}
}

func assertStageTaskOutputPublicationAPI(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) {
	r := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: k8sClient}}
	check := func(ctx context.Context, current *tidev1.Task, _ dispatch.EnvelopeOut) error {
		if err := lease.CheckProject(ctx, project); err != nil {
			return err
		}
		return r.checkStageTaskOutputStopped(ctx, current)
	}
	// Job and Pods were removed by the stopped-output fixture. Retain exact known
	// output, lose its status response, and recover using only durable evidence.
	e := task.Status.StageExecution
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
	ref, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(ctx context.Context) error { return check(ctx, task, out) }}).Persist(ctx, out)
	Expect(err).NotTo(HaveOccurred())
	fault := &stageTaskExecutionFault{SubResourceWriter: k8sClient.Status(), lost: errors.New("lost terminal Task output response")}
	publisher := stageadmission.TaskOutputPublisher{Reader: k8sClient, Status: fault, Repository: repo, Check: check}
	_, _, err = publisher.Ensure(ctx, task)
	Expect(errors.Is(err, fault.lost)).To(BeTrue(), "publication must reach committed API write: %v", err)
	fault.lost = nil
	terminal, actual, err := publisher.Ensure(ctx, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(fault.writes).To(Equal(1))
	Expect(terminal.Status.StageExecution.Output).To(Equal(ref))
	Expect(terminal.Status.StageExecution.State).To(Equal(stageExecutionCompleted))
	Expect(terminal.Status.StageExecution.Settled).To(BeFalse())
	Expect(terminal.Status.Phase).To(Equal(task.Status.Phase))
	Expect(terminal.Status.LoopStatus).To(Equal(task.Status.LoopStatus))
	Expect(actual.Usage).To(Equal(out.Usage))
	again, _, err := publisher.Ensure(ctx, terminal)
	Expect(err).NotTo(HaveOccurred())
	Expect(again.ResourceVersion).To(Equal(terminal.ResourceVersion))
	Expect(fault.writes).To(Equal(1))

	for _, mutation := range []string{"output", "finished", "state", "unacknowledged cost"} {
		invalid := terminal.DeepCopy()
		switch mutation {
		case "output":
			invalid.Status.StageExecution.Output.SHA256 = strings.Repeat("f", 64)
		case "finished":
			invalid.Status.StageExecution.FinishedAt.Time = invalid.Status.StageExecution.FinishedAt.Add(time.Second)
		case "unacknowledged cost":
			invalid.Status.StageExecution.SettledCostCents = new(int64(37))
		case "state":
			invalid.Status.StageExecution.State = stageExecutionFailed
		}
		Expect(k8sClient.Status().Update(ctx, invalid)).NotTo(Succeed(), mutation)
	}

	// Interrupt the atomic Project charge, then recover its Task acknowledgement.
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	before := project.Status.Budget.CostSpentCents
	lost := errors.New("lost output Project charge response")
	writer := &stageTaskCleanupFaultClient{Client: k8sClient, lost: lost}
	Expect(check(ctx, terminal, actual)).To(Succeed())
	err = budget.RollUpExecutorUsage(ctx, writer, project, terminal, actual.Usage, e.ID)
	Expect(errors.Is(err, lost)).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(before + 37))
	Expect(lease.CheckProject(ctx, project)).To(Succeed())
	Expect(budget.FinishPendingUsage(ctx, k8sClient, k8sClient, project)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(terminal), terminal)).To(Succeed())
	Expect(terminal.Status.StageExecution.Settled).To(BeTrue())
	Expect(terminal.Status.StageExecution.SettledCostCents).To(Equal(new(int64(37))))
	for _, value := range []*int64{nil, new(int64(38)), new(int64(-1))} {
		invalid := terminal.DeepCopy()
		invalid.Status.StageExecution.SettledCostCents = value
		Expect(k8sClient.Status().Update(ctx, invalid)).NotTo(Succeed(), "charged receipt must be immutable")
	}

	Expect(terminal.Status.LoopStatus.CostCents).To(Equal(int64(37)))
	Expect(budget.RollUpExecutorUsage(ctx, writer, project, terminal, actual.Usage, e.ID)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(before + 37))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(writer.charges).To(Equal(1))
}
