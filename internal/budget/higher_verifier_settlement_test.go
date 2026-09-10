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

package budget

import (
	"context"
	"fmt"
	"testing"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestHigherVerifierEveryWriteBoundary(t *testing.T) {
	for _, level := range []string{"plan", "phase", "milestone", "project"} {
		boundaries := 6
		if level == "project" {
			boundaries = 1
		}
		for boundary := 1; boundary <= boundaries; boundary++ {
			for _, persisted := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/write=%d/persisted=%v", level, boundary, persisted), func(t *testing.T) {
					ctx := context.Background()
					p := makeProject("project")
					p.UID = "project-uid"
					meta := metav1.ObjectMeta{Name: "source", Namespace: p.Namespace, UID: "source-uid"}
					var source client.Object
					switch level {
					case "plan":
						source = &tide.Plan{ObjectMeta: meta}
					case "phase":
						source = &tide.Phase{ObjectMeta: meta}
					case "milestone":
						source = &tide.Milestone{ObjectMeta: meta}
					case "project":
						source = p
					}
					objects := []client.Object{p}
					if level != "project" {
						objects = append(objects, source)
					}
					base := newTallyFakeClient(t, objects...)
					writes := 0
					c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						writes++
						if writes == boundary {
							if persisted {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("fixture interrupted write %d", writes)
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					}})
					id := fmt.Sprintf("tide-verifier-%s-%s-1", level, source.GetUID())
					usage := dispatch.Usage{EstimatedCostCents: 10, InputTokens: 8, OutputTokens: 2, CostUnknown: true}
					if err := RollUpVerifierUsage(ctx, c, p, source, usage, id); err == nil || writes != boundary {
						t.Fatalf("write not exercised: writes=%d err=%v", writes, err)
					}
					if err := FinishPendingUsage(ctx, base, base, p); err != nil {
						t.Fatal(err)
					}
					for range 3 {
						if err := RollUpVerifierUsage(ctx, base, p, source, usage, id); err != nil {
							t.Fatal(err)
						}
					}
					if b := p.Status.Budget; b.PendingUsage != nil || b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 {
						t.Fatalf("lost or duplicated usage: %+v", b)
					}
				})
			}
		}
	}
}
