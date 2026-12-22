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
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

func TestStageTaskRuntimeCompletionOutput(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"valid", "missing", "malformed", "symlink", "active Job", "missing Job valid output", "missing Job missing output"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			_, c, task, job := stageTaskStartFixture(t)
			if scenario != "active Job" {
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				if err := c.Status().Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing Job valid output" || scenario == "missing Job missing output" {
				if err := c.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			r := &TaskReconciler{StageWorkspaceRoot: t.TempDir(), Deps: TaskReconcilerDeps{CompletionReader: c}}
			e := task.Status.StageExecution
			path := filepath.Join(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID, "workspace", "envelopes", e.ID, "out.json")
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "malformed" {
				raw = []byte(`{"usage":null}`)
			}
			if scenario != "missing" && scenario != "missing Job missing output" {
				if err := os.WriteFile(path, raw, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "symlink" {
				if err := os.Rename(path, path+".other"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path+".other", path); err != nil {
					t.Fatal(err)
				}
			}
			actual, err := r.readStageTaskCompletionOutput(ctx, task)
			switch scenario {
			case "symlink", "active Job":
				if err == nil {
					t.Fatal("unsafe completion evidence accepted")
				}
			case "missing Job missing output":
				if !errors.Is(err, errStageTaskOutputJobMissing) {
					t.Fatal("missing original Job was not classified separately", err)
				}
			case "missing", "malformed":
				if err != nil || !actual.Usage.CostUnknown || actual.Usage.EstimatedCostCents < e.Reservation.Cents || actual.ExitCode == 0 || actual.AttemptID != e.ID {
					t.Fatal("missing evidence did not retain conservative failure usage", err)
				}
			default:
				if err != nil || actual.Usage.EstimatedCostCents != 37 || actual.Usage.CostUnknown || actual.ExitCode != 0 {
					t.Fatal("valid runtime output changed", err)
				}
			}
		})
	}
}

func assertStageTaskRuntimeOutputAPI(ctx context.Context, task *tidev1.Task) {
	r := &TaskReconciler{StageWorkspaceRoot: GinkgoT().TempDir(), Deps: TaskReconcilerDeps{CompletionReader: k8sClient}}
	e := task.Status.StageExecution
	path := filepath.Join(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID, "workspace", "envelopes", e.ID, "out.json")
	Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
	raw, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(path, raw, 0644)).To(Succeed())
	actual, err := r.readStageTaskCompletionOutput(ctx, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(actual.Usage).To(Equal(out.Usage))
	Expect(actual.AttemptID).To(Equal(e.ID))
	Expect(os.Remove(path)).To(Succeed())
	actual, err = r.readStageTaskCompletionOutput(ctx, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(actual.Usage.CostUnknown).To(BeTrue())
	Expect(actual.Usage.EstimatedCostCents).To(BeNumerically(">=", e.Reservation.Cents))
	Expect(actual.ExitCode).NotTo(BeZero())
}
