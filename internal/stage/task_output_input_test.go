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

package stage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func assertTaskOutputInput(t *testing.T, repo *gogit.Repository, task *tidev1.Task, input *TaskInput, ref tidev1.StageArtifactRef) {
	t.Helper()
	original := task.DeepCopy()
	e, err := NewTaskExecution(original, ref, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	original.Status.StageExecution = e
	if _, err := ReadTaskExecutionInput(context.Background(), repo, original); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"native", "unexpected endpoint", "custom", "endpoint name", "endpoint digest", "cost source", "namespace", "project", "parent", "legacy owner", "attempt", "input digest"} {
		t.Run("output input/"+scenario, func(t *testing.T) {
			raw, err := encodeTaskInput(input)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := DecodeTaskInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			current := original.DeepCopy()
			custom := scenario == "custom" || scenario == "endpoint name" || scenario == "endpoint digest" || scenario == "cost source"
			if custom {
				endpoint := (dispatch.InferenceEndpoint{Name: "fixture", Namespaces: []string{input.Namespace}, Protocol: "openai-chat", BaseURL: "https://inference.example.invalid/v1", Model: "fixture", Revision: "r1", SecretName: "inference-key", SecretKey: "api-key", MaxConcurrent: 1, ReserveCents: 10, UsageMode: "fixed", InputCentsPerMillion: new(int64(20)), OutputCentsPerMillion: new(int64(40))}).WithDigest()
				snapshot.Provider = dispatch.ProviderSpec{Vendor: endpoint.Vendor(), Model: endpoint.Model, EndpointRef: endpoint.Name, Endpoint: &endpoint}
				raw, err = encodeTaskInput(snapshot)
				if err != nil {
					t.Fatal(err)
				}
				modified := ref
				modified.SHA256 = plannerInputDigest(raw)
				current.Status.StageExecution, err = NewTaskExecution(current, modified, 1, e.RequestedAt)
				if err != nil {
					t.Fatal(err)
				}
			}
			out := dispatch.EnvelopeOut{TaskUID: string(current.UID), AttemptID: current.Status.StageExecution.ID}
			if custom {
				out.Usage = dispatch.Usage{EndpointName: snapshot.Provider.Endpoint.Name, EndpointDigest: snapshot.Provider.Endpoint.Digest, CostSource: "provider"}
			}
			switch scenario {
			case "unexpected endpoint", "endpoint name":
				out.Usage.EndpointName = "other"
			case "endpoint digest":
				out.Usage.EndpointDigest = strings.Repeat("f", 64)
			case "cost source":
				out.Usage.CostSource = ""
			case "namespace":
				current.Namespace = "other"
			case "project":
				current.Spec.ProjectRef.UID = "other"
			case "parent":
				current.Spec.StageRef.Revision++
			case "legacy owner":
				current.Spec.PlanRef = "legacy"
			case "attempt":
				out.AttemptID = "other"
			case "input digest":
				current.Status.StageExecution.Input.SHA256 = strings.Repeat("f", 64)
			}
			err = ValidateTaskOutputInput(snapshot, current, out)
			valid := scenario == "native" || scenario == "custom"
			if valid != (err == nil) {
				t.Fatal("input/output binding result", scenario, err)
			}
			mismatch := scenario == "unexpected endpoint" || scenario == "endpoint name" || scenario == "endpoint digest" || scenario == "cost source"
			if mismatch != errors.Is(err, ErrTaskOutputUsageMismatch) {
				t.Fatal("unsafe fallback classification", scenario, err)
			}
		})
	}
}
