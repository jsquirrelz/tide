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
	"encoding/json"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestUnknownCompletionUsage(t *testing.T) {
	opts := namedOptions(t, JobKindVerifier)
	opts.EstimatedCostCents = 75
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("pinned identity and shared panel estimate", func(t *testing.T) {
		u, err := UnknownCompletionUsage([]*batchv1.Job{job, job.DeepCopy(), job.DeepCopy()})
		if err != nil || !u.CostUnknown || u.CostSource != "reservation-unsettled" || u.EstimatedCostCents != 75 || u.EndpointName != "fixture" || u.EndpointDigest != "2728a80b066d2f2761fad6986f13dbd3e37d7f2c1aea6e48e2cd60285ee34f8d" || u.InputTokens != 0 || u.OutputTokens != 0 {
			t.Fatalf("wrong fallback: usage=%+v err=%v", u, err)
		}
	})
	t.Run("sum individual endpoint reserve floors", func(t *testing.T) {
		j := job.DeepCopy()
		j.Labels["tideproject.k8s/estimated-cost"] = "5"
		u, err := UnknownCompletionUsage([]*batchv1.Job{j, j.DeepCopy(), j.DeepCopy()})
		if err != nil || u.EstimatedCostCents != 30 || !u.CostUnknown {
			t.Fatalf("endpoint floors lost: usage=%+v err=%v", u, err)
		}
	})
	for _, corrupt := range []string{"negative estimate", "malformed estimate", "missing profile", "malformed profile", "wrong alias", "wrong namespace"} {
		t.Run(corrupt, func(t *testing.T) {
			j := job.DeepCopy()
			switch corrupt {
			case "negative estimate":
				j.Labels["tideproject.k8s/estimated-cost"] = "-1"
			case "malformed estimate":
				j.Labels["tideproject.k8s/estimated-cost"] = "not-cents"
			case "missing profile":
				delete(j.Annotations, EndpointAnnotation)
			case "malformed profile":
				j.Annotations[EndpointAnnotation] = "{}"
			case "wrong alias":
				j.Labels[EndpointLabel] = "other"
			case "wrong namespace":
				j.Namespace = "other"
			}
			if _, err := UnknownCompletionUsage([]*batchv1.Job{j}); err == nil {
				t.Fatal("invalid persisted reservation silently accepted")
			}
		})
	}
	t.Run("legacy estimate absent is unknown", func(t *testing.T) {
		u, err := UnknownCompletionUsage([]*batchv1.Job{{ObjectMeta: metav1.ObjectMeta{Name: "legacy"}}})
		if err != nil || !u.CostUnknown || u.EstimatedCostCents != 0 || u.CostSource != "reservation-unavailable" {
			t.Fatalf("missing estimate presented as known free: usage=%+v err=%v", u, err)
		}
	})
}

func TestTerminationUsageDistinguishesFreeFromMissing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message string
		unknown bool
		cost    int64
	}{
		{"known free", `{"exitCode":0,"usage":{"estimatedCostCents":0}}`, false, 0},
		{"missing usage", `{"exitCode":0}`, true, 25},
		{"empty usage", `{"exitCode":0,"usage":{}}`, true, 25},
		{"null cost", `{"exitCode":0,"usage":{"estimatedCostCents":null}}`, true, 25},
		{"negative cost", `{"exitCode":0,"usage":{"estimatedCostCents":-1}}`, true, 25},
		{"unreconciled cost retains original estimate", `{"exitCode":0,"usage":{"estimatedCostCents":10,"costUnknown":true}}`, true, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"tideproject.k8s/estimated-cost": "75"}}}
			message, err := terminationMessageWithUsage(pod, &corev1.ContainerStateTerminated{Message: tc.message}, 3)
			if err != nil {
				t.Fatal(err)
			}
			var out dispatch.EnvelopeOut
			if err := json.Unmarshal([]byte(message), &out); err != nil {
				t.Fatal(err)
			}
			if out.Usage.CostUnknown != tc.unknown || out.Usage.EstimatedCostCents != tc.cost || out.ExitCode != 0 {
				t.Fatalf("receipt cost or outcome changed incorrectly: %+v", out)
			}
			if pod.Labels["tideproject.k8s/estimated-cost"] != "75" {
				t.Fatal("normalization mutated cached Pod reservation")
			}
		})
	}
}

func TestUnknownCompletionUsageWithFixedZeroRates(t *testing.T) {
	opts := namedOptions(t, JobKindVerifier)
	opts.EstimatedCostCents = 75
	paid, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	free := paid.DeepCopy()
	var endpoint dispatch.InferenceEndpoint
	if err = json.Unmarshal([]byte(free.Annotations[EndpointAnnotation]), &endpoint); err != nil {
		t.Fatal(err)
	}
	endpoint.InputCentsPerMillion, endpoint.OutputCentsPerMillion = new(int64(0)), new(int64(0))
	endpoint = endpoint.WithDigest()
	raw, err := json.Marshal(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	free.Annotations[EndpointAnnotation] = string(raw)
	for _, cohort := range [][]*batchv1.Job{{free}, {free, free}, {free, paid}, {paid, free}} {
		u, err := UnknownCompletionUsage(cohort)
		allFree := cohort[0] == free && cohort[len(cohort)-1] == free
		if err != nil || u.CostUnknown == allFree || (u.EstimatedCostCents == 0) != allFree {
			t.Fatalf("free=%v: %+v, %v", allFree, u, err)
		}
	}
}
