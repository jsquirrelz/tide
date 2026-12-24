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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestTaskApprovalObservation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, task := taskAncestryFixture(t)
	if err := VerifyTaskRequiredApprovals(ctx, c, task); err != nil {
		t.Fatal(err)
	}
	var parent tidev1.Stage
	if err := c.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
		t.Fatal(err)
	}
	parent.Spec.Policy = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
	parent.Spec.Plan.Artifact.SHA256 = strings.Repeat("b", 64)
	if err := c.Update(ctx, &parent); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTaskRequiredApprovals(ctx, c, task); !errors.Is(err, ErrApprovalRequired) {
		t.Fatal("missing parent approval was not rejected", err)
	}
	ancestry, err := ReadTaskAncestry(ctx, c, task)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := PolicyDigest(ResolvePolicy(ancestry.PolicyLayers()...))
	if err != nil {
		t.Fatal(err)
	}
	parent.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: parent.Spec.ProjectRef.UID, StageUID: string(parent.UID), Key: tidev1.StageRevisionKey{Revision: parent.Spec.Plan.Revision, PlanDigest: parent.Spec.Plan.Digest}, ArtifactHash: parent.Spec.Plan.Artifact.SHA256, EffectivePolicyDigest: digest, Actor: "operator", ApprovedAt: metav1.Now()}
	if err := c.Update(ctx, &parent); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTaskRequiredApprovals(ctx, c, task); err != nil {
		t.Fatal("current approval rejected", err)
	}
	for _, race := range []struct {
		name  string
		reads int
	}{{task.Name, 2}, {parent.Name, 3}, {ancestry.Project.Name, 2}} {
		t.Run(race.name, func(t *testing.T) {
			reader := &approvalRaceReader{Reader: c, name: race.name, at: race.reads}
			if err := VerifyTaskRequiredApprovals(ctx, reader, task); err == nil || !strings.Contains(err.Error(), "changed during verification") {
				t.Fatal("approval race not rejected", err)
			}
		})
	}
}

type approvalRaceReader struct {
	client.Reader
	name      string
	at, reads int
}

func (r *approvalRaceReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if err := r.Reader.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if key.Name == r.name {
		r.reads++
		if r.reads == r.at {
			obj.SetResourceVersion("changed")
		}
	}
	return nil
}

func TestAncestryApprovalUsesEachStagesPolicy(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"approved", "missing ancestor", "stale ancestor", "changed policy", "automatic", "local required"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", UID: "project-uid"}}
			project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
			parent, _ := boundStage()
			child, _ := boundStage()
			child.Name, child.UID = "child", "child-uid"
			child.Spec.Policy = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("automatic")}}
			child.Status.Approval = nil
			ancestry := &Ancestry{Project: project, Stages: []*tidev1.Stage{parent, child}}
			digest, err := PolicyDigest(ResolvePolicy(ancestry.PolicyLayers()[:2]...))
			if err != nil {
				t.Fatal(err)
			}
			parent.Status.Approval.EffectivePolicyDigest = digest
			wantHeld := true
			switch scenario {
			case "approved":
				wantHeld = false
			case "missing ancestor":
				parent.Status.Approval = nil
			case "stale ancestor":
				parent.Status.Approval.Key.Revision++
			case "changed policy":
				project.Spec.StageDefaults.Planning = &tidev1.StagePlanningPolicy{Enabled: new(false)}
			case "automatic":
				project.Spec.StageDefaults.Approval.Mode = new("automatic")
				parent.Status.Approval = nil
				wantHeld = false
			case "local required":
				child.Spec.Policy.Approval.Mode = new("required")
			}
			beforeParent, beforeChild := parent.DeepCopy(), child.DeepCopy()
			err = CheckRequiredApprovals(ancestry)
			if errors.Is(err, ErrApprovalRequired) != wantHeld || (!wantHeld && err != nil) {
				t.Fatalf("approval error = %v, want held %v", err, wantHeld)
			}
			if !reflect.DeepEqual(parent, beforeParent) || !reflect.DeepEqual(child, beforeChild) {
				t.Fatal("approval observation mutated evidence")
			}
		})
	}
}
