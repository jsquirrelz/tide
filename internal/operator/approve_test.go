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

package operator_test

import (
	"context"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestApproveStagePinsRevisionAndRefusesStaleWrites(t *testing.T) {
	succeeds := map[string]bool{"approve": true, "status moved": true, "write race": true, "ancestry race": true}
	for _, scenario := range []string{"approve", "status moved", "write race", "ancestry race", "generation", "uid", "project",
		"revision", "digest", "pending artifact", "missing pending", "legacy project", "spec race", "pending race",
		"policy race", "never settles"} {
		t.Run(scenario, func(t *testing.T) {
			project, stage, options := stageApprovalFixture()
			switch scenario {
			case "generation":
				options.Generation--
			case "uid":
				options.UID = "old"
			case "project":
				options.ProjectUID = "old"
			case "revision":
				options.Revision++
			case "digest":
				options.Digest = strings.Repeat("f", 64)
			case "pending artifact":
				stage.Status.PendingRevision.Artifact.SHA256 = strings.Repeat("f", 64)
			case "missing pending":
				stage.Status.PendingRevision = nil
			case "legacy project":
				project.Spec.TopologyMode = tidev1.TopologyModeLegacy
			}
			// concurrent rewrites the Stage the way a running controller or
			// another writer does between the command's read and its write.
			concurrent := func(ctx context.Context, cl client.Client) error {
				current := &tidev1.Stage{}
				if err := cl.Get(ctx, client.ObjectKeyFromObject(stage), current); err != nil {
					return err
				}
				switch scenario {
				case "write race":
					current.Annotations = map[string]string{"concurrent": "preserved"}
					return cl.Update(ctx, current)
				case "spec race":
					current.Spec.Title = "Retitled"
					current.Generation++
					return cl.Update(ctx, current)
				case "pending race":
					current.Status.PendingRevision.Key.Revision++
				case "policy race":
					current.Status.PendingRevision.EffectivePolicyDigest = strings.Repeat("9", 64)
				}
				meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Observed",
					Status: metav1.ConditionTrue, Reason: "Churn", Message: current.ResourceVersion})
				return cl.Status().Update(ctx, current)
			}
			writes, gets := 0, 0
			c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithStatusSubresource(&tidev1.Stage{}).WithObjects(project, stage).WithInterceptorFuncs(interceptor.Funcs{
				Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if _, ok := obj.(*tidev1.Stage); ok && key.Name == stage.Name {
						// The second Stage read is the ancestry check's.
						if gets++; scenario == "ancestry race" && gets == 2 {
							if err := concurrent(ctx, cl); err != nil {
								return err
							}
						}
					}
					return cl.Get(ctx, key, obj, opts...)
				},
				SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					writes++
					if scenario == "never settles" || writes == 1 && strings.HasSuffix(scenario, "race") && scenario != "ancestry race" {
						if err := concurrent(ctx, cl); err != nil {
							return err
						}
					}
					return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
				}}).Build()
			if scenario == "status moved" {
				if err := concurrent(context.Background(), c); err != nil {
					t.Fatal(err)
				}
			}
			err := operator.ApproveStage(context.Background(), c, "default", "stage/selected", options)
			if (err == nil) != succeeds[scenario] {
				t.Fatalf("scenario %s: %v", scenario, err)
			}
			var current tidev1.Stage
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(stage), &current); err != nil {
				t.Fatal(err)
			}
			if !succeeds[scenario] {
				if current.Status.Approval != nil {
					t.Fatal("failed approval wrote status")
				}
				if scenario == "never settles" && writes != operator.StageWriteAttempts {
					t.Fatalf("unsettled status retried %d times; want %d", writes, operator.StageWriteAttempts)
				}
				return
			}
			if !stageadmission.ApprovalMatches(&current, current.Status.PendingRevision.EffectivePolicyDigest) ||
				current.Status.Approval.Actor != options.Actor {
				t.Fatalf("approval not bound: %+v", current.Status.Approval)
			}
			switch scenario {
			case "write race":
				if writes != 2 || current.Annotations["concurrent"] != "preserved" {
					t.Fatalf("status race not retried on a fresh read: writes=%d annotations=%v", writes, current.Annotations)
				}
			case "approve":
				stamp := current.Status.Approval.ApprovedAt
				if err := operator.ApproveStage(context.Background(), c, "default", "stage/selected", options); err != nil {
					t.Fatal(err)
				}
				if writes != 1 {
					t.Fatal("repeated approval rewrote status")
				}
				if err := c.Get(context.Background(), client.ObjectKeyFromObject(stage), &current); err != nil {
					t.Fatal(err)
				}
				if !current.Status.Approval.ApprovedAt.Equal(&stamp) {
					t.Fatal("repeated approval changed timestamp")
				}
			}
		})
	}
}
