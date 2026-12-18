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

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestRetainStageProposalWaitsForTheConditionNamingTheCommit(t *testing.T) {
	stageProposalPollInterval = time.Millisecond
	t.Cleanup(func() { stageProposalPollInterval = time.Second })
	commit := strings.Repeat("a", 40)
	req := stage.RescopeProposalRequest{RemoteRef: "refs/heads/operator/replacement", Commit: commit}
	condition := func(status metav1.ConditionStatus, reason, named string) []metav1.Condition {
		return []metav1.Condition{{Type: tidev1.ConditionStageProposalRetained, Status: status, Reason: reason, Message: "Rescope proposal " + named + ": detail"}}
	}
	for _, c := range []struct {
		name       string
		conditions []metav1.Condition
		want       string
	}{
		{name: "retained", conditions: condition(metav1.ConditionTrue, "ProposalRetained", commit)},
		{name: "failed", conditions: condition(metav1.ConditionFalse, "HistoryTooWide", commit), want: "HistoryTooWide"},
		{name: "still fetching", conditions: condition(metav1.ConditionFalse, "Fetching", commit), want: "deadline"},
		{name: "earlier commit", conditions: condition(metav1.ConditionTrue, "ProposalRetained", strings.Repeat("b", 40)), want: "deadline"},
	} {
		t.Run(c.name, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", Namespace: "fixture", UID: "project-uid"}}
			project.Status.Conditions = c.conditions
			api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).WithStatusSubresource(project).Build()
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			err := retainStageProposal(ctx, api, client.ObjectKeyFromObject(project), "project-uid", req)
			timedOut := errors.Is(err, context.DeadlineExceeded)
			switch {
			case c.want == "" && err != nil,
				c.want == "deadline" && !timedOut,
				c.want != "" && c.want != "deadline" && (err == nil || timedOut || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("retainStageProposal = %v; want %q", err, c.want)
			}
			if err := api.Get(t.Context(), client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			var got stage.RescopeProposalRequest
			if err := json.Unmarshal([]byte(project.Annotations[tidev1.AnnotationStageRescopeProposal]), &got); err != nil || got != req {
				t.Fatalf("annotation = %q: %v", project.Annotations[tidev1.AnnotationStageRescopeProposal], err)
			}
		})
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", Namespace: "fixture", UID: "replacement-uid"}}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
	if err := retainStageProposal(t.Context(), api, client.ObjectKeyFromObject(project), "project-uid", req); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatalf("recreated Project accepted: %v", err)
	}
}
