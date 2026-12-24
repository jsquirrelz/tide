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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStageRevisionIntent(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"record", "lost response", "race", "rejected", "unfinished intent", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			artifacts, _ := plannerArtifactFixture(t)
			plan, err := artifacts.Persist(ctx, plannerEnvelopeFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			scope := artifacts.Stage
			scope.Spec.Plan = plan
			if scenario == "unfinished intent" {
				scope.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 2}}
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(scope).WithObjects(scope).Build()
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			writer := &publicationTestWriter{SubResourceWriter: c.Status(), client: c, race: scenario == "race"}
			if scenario == "lost response" {
				writer.lost = errors.New("lost intent response")
			}
			store := RevisionIntentStore{Reader: c, Status: writer, Validate: func(ctx context.Context, _ *tidev1.Stage, record *tidev1.StageAdmissionRecord) error {
				if scenario == "rejected" {
					return errors.New("admission held")
				}
				for _, ref := range []tidev1.StageArtifactRef{record.Artifact, record.Manifest} {
					if _, err := ReadGitManifest(ctx, artifacts.Repository, ref, nil); err != nil {
						return err
					}
				}
				return nil
			}}
			if scenario == "stale" {
				scope.ResourceVersion = "stale"
			}
			got, err := store.Record(ctx, scope, artifacts.Policy)
			if scenario == "lost response" {
				if !errors.Is(err, writer.lost) {
					t.Fatal("lost response hidden", err)
				}
				got, err = store.Record(ctx, scope, artifacts.Policy)
			}
			success := scenario == "record" || scenario == "lost response"
			if success != (err == nil) {
				t.Fatalf("revision intent: %v", err)
			}
			if !success {
				return
			}
			record := got.Status.PendingRevision
			if record == nil || record.Artifact != plan.Artifact || record.Manifest != plan.ChildrenManifest || record.Seal != "" || record.AdmittedAt != nil || got.Status.AdmittedRevision != nil {
				t.Fatal("incomplete or prematurely admitted intent")
			}
			again, err := store.Record(ctx, scope, artifacts.Policy)
			if err != nil || writer.updates != 1 || again.ResourceVersion != got.ResourceVersion || !reflect.DeepEqual(again.Spec, scope.Spec) {
				t.Fatal("intent retry changed state", err)
			}
		})
	}
}
