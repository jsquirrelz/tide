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
	"fmt"
	"io"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func stageApprovalFixture() (*tidev1.Project, *tidev1.Stage, stageApprovalOptions) {
	project := makeProject("root")
	project.UID = "project-uid"
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	key := tidev1.StageRevisionKey{Revision: 2, PlanDigest: strings.Repeat("a", 64)}
	artifact := tidev1.StageArtifactRef{Path: "plan.md", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: "stage-uid"}
	manifest := artifact
	manifest.Path = "children.json"
	manifest.SHA256 = strings.Repeat("d", 64)
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "selected", Namespace: "default", UID: "stage-uid", ResourceVersion: "4", Generation: 3}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref, ParentAdmission: tidev1.StageParentAdmission{Revision: 1, PlanDigest: strings.Repeat("f", 64), ChildKey: "root"}, Title: "Review", Goal: "Deliver", Plan: &tidev1.StagePlanBinding{Revision: key.Revision, Digest: key.PlanDigest, Artifact: artifact, ChildrenManifest: manifest, ChildMode: "tasks"}}}
	stage.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: artifact, Manifest: manifest, ManifestDigest: manifest.SHA256, EffectivePolicyDigest: strings.Repeat("e", 64), ChildMode: "tasks"}
	return project, stage, stageApprovalOptions{Revision: 2, Digest: key.PlanDigest, Actor: "operator@example.invalid", UID: string(stage.UID), ProjectUID: string(project.UID), Generation: stage.Generation}
}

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
			err := approveStage(context.Background(), c, "default", "stage/selected", options, io.Discard)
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
				if scenario == "never settles" && writes != stageWriteAttempts {
					t.Fatalf("unsettled status retried %d times; want %d", writes, stageWriteAttempts)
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
				if err := approveStage(context.Background(), c, "default", "stage/selected", options, io.Discard); err != nil {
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

func TestApproveStageRejectsInvalidCommandFlagsBeforeClient(t *testing.T) {
	for _, args := range [][]string{{"stage/selected"}, {"root", "--revision", "2"}, {"stage/selected", "--target", "stage/other"}, {"stage/selected", "--wave", "plan/1"}, {"stage/selected", "--system", "experiment"}} {
		cmd := newApproveCmd()
		cmd.SetArgs(args)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("invalid command accepted: %v", args)
		}
	}
}

func TestApproveStageFlagsFenceGeneration(t *testing.T) {
	identity := []string{"--revision", "2", "--digest", strings.Repeat("a", 64), "--actor", "operator",
		"--expected-uid", "stage-uid", "--project-uid", "project-uid"}
	for _, c := range []struct {
		name, want string
		args       []string
	}{
		{name: "resource version alone no longer fences", want: "--generation",
			args: append([]string{"stage/selected", "--resource-version", "42"}, identity...)},
		{name: "generation needs a Stage", want: "require stage/name", args: []string{"root", "--generation", "3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := newApproveCmd()
			cmd.SetArgs(c.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("approve %v = %v; want %q", c.args, err, c.want)
			}
		})
	}
}

func TestStageApprovalCandidatesSurviveProjectStatusChurn(t *testing.T) {
	project, stage, _ := stageApprovalFixture()
	project.Generation = 1
	churned := false
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithStatusSubresource(&tidev1.Project{}).WithObjects(project, stage).
		WithInterceptorFuncs(interceptor.Funcs{List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if !churned {
				churned = true
				current := &tidev1.Project{}
				if err := cl.Get(ctx, client.ObjectKeyFromObject(project), current); err != nil {
					return err
				}
				current.Status.Phase = tidev1.LevelPhaseRunning
				if err := cl.Status().Update(ctx, current); err != nil {
					return err
				}
			}
			return cl.List(ctx, list, opts...)
		}}).Build()
	err := approveProject(context.Background(), c, "default", project.Name)
	if err == nil || !strings.Contains(err.Error(), "stage/selected revision 2") {
		t.Fatalf("Project status write hid the pending candidates: %v", err)
	}
}

func TestApproveStageProjectRequiresExplicitRevisionTarget(t *testing.T) {
	project, stage, _ := stageApprovalFixture()
	project.Status.Phase = tidev1.LevelPhaseAwaitingApproval
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(project, stage).Build()
	if err := approveProject(context.Background(), c, "default", project.Name); err == nil {
		t.Fatal("Stage Project fell through to legacy approval discovery")
	} else if !strings.Contains(err.Error(), "stage/selected") || !strings.Contains(err.Error(), "revision 2") {
		t.Fatalf("missing explicit revision candidate: %v", err)
	}
	var current tidev1.Project
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(project), &current); err != nil {
		t.Fatal(err)
	}
	if len(current.Annotations) != 0 {
		t.Fatal("Stage Project received legacy approval annotation")
	}
}

func TestStageApprovalCandidatesFilterAndBound(t *testing.T) {
	for _, many := range []bool{false, true} {
		t.Run(fmt.Sprint(many), func(t *testing.T) {
			project, selected, options := stageApprovalFixture()
			foreign := selected.DeepCopy()
			foreign.Name = "foreign"
			foreign.UID = "foreign"
			foreign.Spec.ProjectRef.UID = "another-project"
			stale := selected.DeepCopy()
			stale.Name = "stale"
			stale.UID = "stale"
			stale.Status.PendingRevision.Key.Revision++
			approved := selected.DeepCopy()
			approved.Name = "approved"
			approved.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: options.ProjectUID, StageUID: options.UID,
				Key: approved.Status.PendingRevision.Key, ArtifactHash: approved.Spec.Plan.Artifact.SHA256,
				EffectivePolicyDigest: approved.Status.PendingRevision.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: options.Actor}
			objects := []client.Object{project, selected, foreign, stale, approved}
			if many {
				for n := range 17 {
					extra := selected.DeepCopy()
					extra.Name = fmt.Sprintf("candidate-%02d", n)
					extra.UID = types.UID(extra.Name)
					objects = append(objects, extra)
				}
			}
			c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(objects...).Build()
			err := approveProject(context.Background(), c, "default", project.Name)
			if err == nil {
				t.Fatal("discovery approved a candidate")
			}
			message := err.Error()
			for _, excluded := range []string{"stage/foreign", "stage/stale", "stage/approved"} {
				if strings.Contains(message, excluded) {
					t.Fatalf("invalid candidate displayed: %s", message)
				}
			}
			if many {
				if strings.Count(message, "generation") != 16 || !strings.Contains(message, "More candidates exist") {
					t.Fatalf("unbounded or silent truncation: %s", message)
				}
			} else if !strings.Contains(message, "stage/selected revision 2") {
				t.Fatalf("candidate omitted: %s", message)
			}
		})
	}
}

func TestStageApprovalCandidatesBoundPaginationFailures(t *testing.T) {
	for _, repeated := range []bool{false, true} {
		t.Run(fmt.Sprint(repeated), func(t *testing.T) {
			project, _, _ := stageApprovalFixture()
			reads := 0
			c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(project).
				WithInterceptorFuncs(interceptor.Funcs{List: func(_ context.Context, _ client.WithWatch, list client.ObjectList, _ ...client.ListOption) error {
					reads++
					if repeated {
						list.SetContinue("same")
					} else {
						list.SetContinue(fmt.Sprint(reads))
					}
					return nil
				}}).Build()
			err := approveProject(context.Background(), c, "default", project.Name)
			expected := 32
			if repeated {
				expected = 2
			}
			if err == nil || reads != expected {
				t.Fatalf("pagination not bounded: reads=%d error=%v", reads, err)
			}
		})
	}
}
