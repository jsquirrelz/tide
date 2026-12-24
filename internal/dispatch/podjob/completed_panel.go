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
	"errors"
	"fmt"
	"math"
	"strconv"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ReadCompletedVerifierPanelOut reads one verified, terminal Job cohort. The
// caller supplies freshly read Jobs for one Task attempt. Receipts are selected
// by their controlling Job UID, never by the highest available attempt label.
// Every seat contributes usage, even when its missing/malformed verdict blocks
// the panel. API or ownership ambiguity remains retryable without settlement.
func (r *PodStatusEnvelopeReader) ReadCompletedVerifierPanelOut(ctx context.Context, jobs []*batchv1.Job) ([]PanelSeatResult, error) {
	if r.Client == nil || len(jobs) == 0 {
		return nil, errors.New("completed panel requires a reader and Job cohort")
	}
	byUID := make(map[types.UID]int, len(jobs))
	results := make([]PanelSeatResult, len(jobs))
	for i, job := range jobs {
		if job == nil || job.UID == "" || job.Name == "" || !isJobTerminal(job) {
			return nil, errors.New("completed panel requires identified terminal Jobs")
		}
		if job.Namespace == "" || job.Namespace != jobs[0].Namespace {
			return nil, errors.New("completed panel crosses namespaces")
		}
		if !completedPanelMetadataMatches(job, jobs[0]) {
			return nil, errors.New("completed panel has incomplete or inconsistent dispatch metadata")
		}
		if _, exists := byUID[job.UID]; exists {
			return nil, errors.New("completed panel repeats a Job UID")
		}
		byUID[job.UID] = i
		usage, err := completionUsageForSeat(job, len(jobs))
		if err != nil {
			return nil, err
		}
		results[i] = blockedPanelReceipt(usage)
	}
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.InNamespace(jobs[0].Namespace)); err != nil {
		return nil, fmt.Errorf("%w: list completed panel Pods: %w", ErrPanelSeatsUnreadable, err)
	}
	seen := make(map[types.UID]bool, len(jobs))
	for _, pod := range pods.Items {
		owner := metav1.GetControllerOf(&pod)
		if owner == nil {
			continue
		}
		i, belongs := byUID[owner.UID]
		if !belongs {
			continue
		}
		if owner.APIVersion != "batch/v1" || owner.Kind != "Job" || owner.Name != jobs[i].Name || seen[owner.UID] {
			return nil, errors.New("completed panel has ambiguous Pod ownership")
		}
		seen[owner.UID] = true
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
				continue
			}
			// The Job holds the dispatch-time profile/estimate. Pod annotations
			// cannot replace that authority while reconstructing missing usage.
			bound := &corev1.Pod{ObjectMeta: jobs[i].ObjectMeta}
			message, err := terminationMessageWithUsage(bound, status.State.Terminated, len(jobs))
			if err == nil && message != "" {
				results[i] = decodeCompletedPanelReceipt(message, results[i].Usage)
			}
		}
	}
	if err := ValidateCompletedPanelUsage(results); err != nil {
		return nil, err
	}
	return results, nil
}

// Labels describe the original Jobs; Pod label changes cannot hide ownership.
func completedPanelMetadataMatches(job, first *batchv1.Job) bool {
	attempt, err := strconv.Atoi(job.Labels["tideproject.k8s/attempt"])
	return err == nil && attempt > 0 && strconv.Itoa(attempt) == job.Labels["tideproject.k8s/attempt"] &&
		job.Labels["tideproject.k8s/attempt"] == first.Labels["tideproject.k8s/attempt"] &&
		job.Labels["tideproject.k8s/task-uid"] != "" && job.Labels["tideproject.k8s/task-uid"] == first.Labels["tideproject.k8s/task-uid"] &&
		job.Labels["tideproject.k8s/project-uid"] != "" && job.Labels["tideproject.k8s/project-uid"] == first.Labels["tideproject.k8s/project-uid"] &&
		job.Labels["tideproject.k8s/estimated-cost"] != "" && job.Labels["tideproject.k8s/role"] == string(JobKindVerifier)
}

func blockedPanelReceipt(usage dispatch.Usage) PanelSeatResult {
	return PanelSeatResult{Usage: usage, ReceiptUnavailable: true, Decision: dispatch.GateDecision{
		Verdict: dispatch.VerdictBlocked,
		Summary: "completed verifier seat has no valid outcome receipt",
	}}
}

func decodeCompletedPanelReceipt(message string, fallback dispatch.Usage) PanelSeatResult {
	// Decode usage independently: a malformed outcome must not erase a valid
	// usage receipt. normalization already validated or replaced the usage.
	var receipt struct {
		Usage dispatch.Usage `json:"usage"`
	}
	if err := json.Unmarshal([]byte(message), &receipt); err != nil {
		return blockedPanelReceipt(fallback)
	}
	result := blockedPanelReceipt(receipt.Usage)
	var exit struct {
		Code *int `json:"exitCode"`
	}
	if json.Unmarshal([]byte(message), &exit) != nil || exit.Code == nil || *exit.Code != 0 {
		return result
	}
	var out dispatch.EnvelopeOut
	if err := json.Unmarshal([]byte(message), &out); err != nil || out.ExitCode != 0 {
		return result
	}
	if out.Verdict == nil {
		var stub dispatch.TerminationStub
		if err := json.Unmarshal([]byte(message), &stub); err == nil && stub.GateDecision != "" {
			out.Verdict = &dispatch.GateDecision{Verdict: dispatch.Verdict(stub.GateDecision), Summary: "verdict relayed via completed Job receipt"}
		}
	}
	if out.Verdict != nil {
		raw, err := json.Marshal(out.Verdict)
		if err == nil {
			result.Decision = *out.Verdict
			result.Decision.Verdict = dispatch.ClassifyVerdict(raw)
			switch out.Verdict.Verdict {
			case dispatch.VerdictApproved, dispatch.VerdictRepairable, dispatch.VerdictBlocked:
				result.ReceiptUnavailable = false
			}
		}
	}
	return result
}

// ValidateCompletedPanelUsage rejects invalid or overflowing usage before aggregation.
func ValidateCompletedPanelUsage(results []PanelSeatResult) error {
	var totals [4]int64
	for _, result := range results {
		u := result.Usage
		for i, value := range []int64{u.InputTokens, u.OutputTokens, u.EstimatedCostCents, u.CacheSavingsCents} {
			if value < 0 || value > math.MaxInt64-totals[i] {
				return errors.New("completed panel usage is invalid or exceeds accounting range")
			}
			totals[i] += value
		}
	}
	if totals[0] > math.MaxInt64-totals[1] {
		return errors.New("completed panel token total exceeds accounting range")
	}
	return nil
}
