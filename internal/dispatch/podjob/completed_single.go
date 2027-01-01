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

package podjob

import (
	"context"
	"encoding/json"
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jsquirrelz/tide/internal/podreceipt"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// CompletedEnvelopeReader consumes a caller-validated original terminal Job.
type CompletedEnvelopeReader interface {
	ReadCompletedOut(context.Context, *batchv1.Job) (dispatch.EnvelopeOut, error)
}

// ReadCompletedOut reads one original terminal executor/planner/verifier Job. The caller
// must freshly validate the Job against its source and current dispatch. Missing
// outcome data yields a failed outcome with retained usage; ambiguous ownership
// or unavailable API data yields no consumable result.
func (r *PodStatusEnvelopeReader) ReadCompletedOut(ctx context.Context, job *batchv1.Job) (dispatch.EnvelopeOut, error) {
	invalid := func(message string) (dispatch.EnvelopeOut, error) {
		return dispatch.EnvelopeOut{}, fmt.Errorf("%w: %s", ErrEnvelopeReadUnavailable, message)
	}
	if r.Client == nil || job == nil || job.UID == "" || job.Name == "" || job.Namespace == "" || !isJobTerminal(job) {
		return invalid("completed receipt requires an identified terminal Job and reader")
	}
	role := job.Labels["tideproject.k8s/role"]
	// Identity only. The estimated-cost label is deliberately NOT required:
	// jobspec.go omits it whenever the reservation is 0 ("absence treated as
	// 0 reserved — Pitfall 5"), which the documented and validated
	// --budget-reserve-per-dispatch-cents=0 ("disables pre-charge") produces
	// on every dispatch Job. Requiring it turned that supported configuration
	// into a total liveness failure — an unsatisfiable retryable read at all
	// five completion sites. UnknownCompletionUsage, the helper this gate
	// guards, already treats the absence as 0.
	if (role != "executor" && role != "planner" && role != "verifier") || job.Labels["tideproject.k8s/task-uid"] == "" || job.Labels["tideproject.k8s/project-uid"] == "" {
		return invalid("completed receipt has incomplete original dispatch metadata")
	}
	fallback, err := UnknownCompletionUsage([]*batchv1.Job{job})
	if err != nil {
		return invalid(err.Error())
	}
	var pods corev1.PodList
	// Ownership is authoritative, so missing or changed Pod labels cannot hide a
	// second Pod belonging to this Job or replace the original dispatch profile.
	if err := r.Client.List(ctx, &pods, client.InNamespace(job.Namespace)); err != nil {
		return dispatch.EnvelopeOut{}, fmt.Errorf("%w: list original Job Pods: %w", ErrEnvelopeReadUnavailable, err)
	}
	selected, err := completedWorker(job, &pods)
	if err != nil {
		return invalid(err.Error())
	}
	out := missingCompletedOut(job, fallback)
	if selected == nil {
		return out, nil
	}
	for _, status := range selected.Status.ContainerStatuses {
		if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
			continue
		}
		bound := &corev1.Pod{ObjectMeta: job.ObjectMeta}
		message, err := terminationMessageWithUsage(bound, status.State.Terminated, 1)
		if err != nil || message == "" {
			return out, nil
		}
		decoded, err := decodeCompletedSingleReceipt(message, out)
		if role == "verifier" && err == nil {
			bindVerifierOutcome(message, &decoded)
		}
		return decoded, err
	}
	return out, nil
}

// bindVerifierOutcome preserves full verdict evidence and relays compact stubs
// only when the outcome contains an explicit successful exit code.
func bindVerifierOutcome(message string, out *dispatch.EnvelopeOut) {
	if out.ExitCode != 0 {
		out.Verdict = nil
		return
	}
	if out.Verdict == nil {
		var stub dispatch.TerminationStub
		if json.Unmarshal([]byte(message), &stub) == nil && stub.GateDecision != "" {
			out.Verdict = &dispatch.GateDecision{Verdict: dispatch.Verdict(stub.GateDecision), Summary: "verdict relayed via original Job receipt"}
		}
	}
}

func decodeCompletedSingleReceipt(message string, fallback dispatch.EnvelopeOut) (dispatch.EnvelopeOut, error) {
	var receipt struct {
		Usage dispatch.Usage `json:"usage"`
	}
	if err := json.Unmarshal([]byte(message), &receipt); err != nil {
		return fallback, nil
	}
	if err := ValidateCompletedPanelUsage([]PanelSeatResult{{Usage: receipt.Usage}}); err != nil {
		return dispatch.EnvelopeOut{}, fmt.Errorf("%w: %w", ErrEnvelopeReadUnavailable, err)
	}
	fallback.Usage = receipt.Usage
	var fields map[string]json.RawMessage
	var out dispatch.EnvelopeOut
	if err := json.Unmarshal([]byte(message), &out); err != nil {
		return fallback, nil
	}
	_ = json.Unmarshal([]byte(message), &fields)
	if len(fields["exitCode"]) == 0 || string(fields["exitCode"]) == "null" {
		return fallback, nil
	}
	if out.CompletedAt.IsZero() {
		out.CompletedAt = fallback.CompletedAt
	}
	if out.Reduce == nil {
		var stub dispatch.TerminationStub
		if err := json.Unmarshal([]byte(message), &stub); err == nil && stub.ReduceWinner != "" {
			out.Reduce = &dispatch.ReduceOutcome{Winner: stub.ReduceWinner}
		}
	}
	return out, nil
}

func missingCompletedOut(job *batchv1.Job, usage dispatch.Usage) dispatch.EnvelopeOut {
	out := dispatch.EnvelopeOut{ExitCode: 1, Reason: "original Job has no readable outcome receipt", Usage: usage}
	if job.Status.CompletionTime != nil {
		out.CompletedAt = job.Status.CompletionTime.Time
	}
	for _, condition := range job.Status.Conditions {
		if condition.Status != corev1.ConditionTrue || (condition.Type != batchv1.JobComplete && condition.Type != batchv1.JobFailed) {
			continue
		}
		if !condition.LastTransitionTime.IsZero() {
			out.CompletedAt = condition.LastTransitionTime.Time
		}
		if condition.Type == batchv1.JobFailed && condition.Reason == "DeadlineExceeded" {
			out.TerminalReason = dispatch.TerminalReasonCapExceeded
			out.Reason = "wall-clock cap exceeded (ActiveDeadlineSeconds): pod was SIGKILLed before it could write out.json"
		}
	}
	return out
}

func completedWorker(job *batchv1.Job, pods *corev1.PodList) (*corev1.Pod, error) {
	var selected *corev1.Pod
	for i := range pods.Items {
		pod := &pods.Items[i]
		ref := metav1.GetControllerOf(pod)
		if ref == nil || ref.UID != job.UID {
			continue
		}
		if ref.APIVersion != "batch/v1" || ref.Kind != "Job" || ref.Name != job.Name || selected != nil {
			return nil, fmt.Errorf("completed receipt has ambiguous Pod ownership")
		}
		selected = pod
	}
	archived, err := podreceipt.Read(job)
	if err != nil {
		return nil, err
	}
	if archived != nil {
		if selected != nil && selected.UID != archived.UID {
			return nil, fmt.Errorf("archived worker identity differs from live Pod")
		}
		if selected == nil {
			selected = archived
		}
	}
	return selected, nil
}
