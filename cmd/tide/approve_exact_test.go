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
	"io"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestApproveExactSnapshot(t *testing.T) {
	for _, scenario := range []string{"selected only", "stale version", "replaced scope", "replaced project", "foreign", "missing anchor", "failed", "write race"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			p := makeProject("root")
			p.UID = "project-uid"
			selected := makeMilestoneAwaiting("selected", "root")
			selected.UID, selected.ResourceVersion = "selected-uid", "4"
			selected.Labels[owner.LabelProjectUID] = "project-uid"
			sibling := makeMilestoneAwaiting("first-sibling", "root")
			sibling.UID = "sibling-uid"
			uid, projectUID, version := "selected-uid", "project-uid", "4"
			switch scenario {
			case "stale version":
				version = "3"
			case "replaced scope":
				uid = "old-uid"
			case "replaced project":
				projectUID = "old-project"
			case "foreign":
				selected.Labels[owner.LabelProjectUID] = "foreign-project"
			case "missing anchor":
				delete(selected.Labels, owner.LabelProjectUID)
			case "failed":
				selected.Status.Phase = "Failed"
			}
			writes := 0
			c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, selected, sibling).WithInterceptorFuncs(interceptor.Funcs{
				Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					writes++
					if scenario == "write race" {
						var changed tidev1.Milestone
						if err := c.Get(ctx, client.ObjectKeyFromObject(obj), &changed); err != nil {
							return err
						}
						changed.Labels["concurrent-change"] = "true"
						if err := c.Update(ctx, &changed); err != nil {
							return err
						}
					}
					return c.Patch(ctx, obj, patch, opts...)
				},
			}).Build()
			err := approveExact(ctx, c, "default", "root", "milestone/selected", uid, projectUID, version, io.Discard)
			wantSuccess := scenario == "selected only"
			if (err == nil) != wantSuccess {
				t.Fatalf("success=%v, error=%v", wantSuccess, err)
			}
			if scenario == "write race" && writes != 1 {
				t.Fatalf("must attempt exactly one patch: %d", writes)
			}
			for _, name := range []string{"selected", "first-sibling"} {
				var got tidev1.Milestone
				if err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: name}, &got); err != nil {
					t.Fatal(err)
				}
				approved := gates.CheckApprove(&got, "milestone")
				if approved != (wantSuccess && name == "selected") {
					t.Fatalf("unexpected approval on %s: %v", name, approved)
				}
			}
		})
	}
}

func TestApproveExactFlagsRejectPartialIdentityBeforeClient(t *testing.T) {
	for _, args := range [][]string{
		{"root", "--target", "milestone/m"},
		{"root", "--expected-uid", "u"},
		{"root", "--target", "milestone/m", "--expected-uid", "u", "--project-uid", "p", "--resource-version", "1", "--wave", "p/0"},
	} {
		cmd := newApproveCmd()
		cmd.SetArgs(args)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("accepted incomplete/conflicting identity: %v", args)
		}
	}
}
