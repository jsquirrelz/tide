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
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This extends the wholly synthetic native nested fixture with a sealed Task
// batch. It exercises the real input/readers, without Jobs or Lease authority.
func stagePrerequisiteTaskFixture(t *testing.T, deeper ...bool) (client.Client, *gogit.Repository, *tidev1.Project, []*tidev1.Stage, *tidev1.Task) {
	t.Helper()
	ctx := context.Background()
	api, repo, project, stages := nestedOutcomeFixture(t, deeper...)
	parent, prerequisite := stages[2], stages[1]
	target := tidev1.ScopeRef{Kind: kindStage, Name: prerequisite.Name, UID: string(prerequisite.UID)}
	manifest := &ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{{ChildKey: "follow", Spec: &TaskProposal{PromptPath: "task-prompts/follow.md", DeclaredOutputPaths: []string{"result.txt"}, FilesTouched: []string{"result.txt"}, ExecutionDependencies: []ProposalPrerequisite{{Target: &target, Revision: 1, Evidence: evidenceAccepted}}}}}}
	parent.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, ChildMode: childModeTasks, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "done", Description: "Check dependent output"}}}
	policy := ResolvePolicy(PolicyLayer{Source: PolicySource{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, Policy: project.Spec.StageDefaults})
	digest, err := ManifestPlanDigest(parent, manifest, policy)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := canonicalJSON(manifest)
	if err != nil {
		t.Fatal(err)
	}
	w := PlannerArtifactWriter{Repository: repo, Project: project, Stage: parent, Revision: 1, ExecutionID: "synthetic-dependent-planner", BaseCommit: project.Status.Git.BaseSHA, Policy: policy, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}
	commit, err := w.commit(ctx, "Synthetic dependent Task plan", raw, map[string][]byte{"follow.md": []byte("Use the independently accepted Stage result")}, digest)
	if err != nil {
		t.Fatal(err)
	}
	parent.Spec.Plan.Digest = digest
	parent.Spec.Plan.Artifact = w.artifactRef("plan.md", commit, []byte("Synthetic dependent Task plan"))
	parent.Spec.Plan.ChildrenManifest = w.artifactRef("manifest.json", commit, raw)
	policyDigest, err := PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}
	parent.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: parent.Spec.Plan.Artifact, Manifest: parent.Spec.Plan.ChildrenManifest, ManifestDigest: parent.Spec.Plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeTasks}
	task, err := BuildPendingTask(project, parent, key, manifest.Children[0])
	if err != nil {
		t.Fatal(err)
	}
	task.UID = "synthetic-dependent-task-uid"
	task.Spec.ExecutionDependencies, err = ResolvePrerequisites(tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, manifest.Children[0].Spec.ExecutionDependencies, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	seal, err := MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}, key, manifest, []ChildBinding{{ChildKey: "follow", Scope: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Revision: 1}})
	if err != nil {
		t.Fatal(err)
	}
	status := parent.Status.DeepCopy()
	status.AdmittedRevision = status.PendingRevision.DeepCopy()
	status.AdmittedRevision.Seal, status.AdmittedRevision.AdmittedAt = seal, &metav1.Time{Time: time.Unix(900, 0)}
	status.VerificationExecution, status.Conditions = nil, nil
	if err := api.Update(ctx, parent); err != nil {
		t.Fatal(err)
	}
	parent.Status = *status
	if err := api.Status().Update(ctx, parent); err != nil {
		t.Fatal(err)
	}
	if err := api.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	return api, repo, project, stages, task
}

func TestTaskInputAcceptsNativeStagePrerequisite(t *testing.T) {
	t.Parallel()
	api, repo, _, stages, task := stagePrerequisiteTaskFixture(t)
	ctx := context.Background()
	runtime := syntheticNestedRuntime()
	if err := VerifyTaskContainingAdmission(ctx, api, repo, task); err != nil {
		t.Fatal("fixture Task lacks sealed authored membership", err)
	}
	ref, acceptance, err := VerifyAcceptedStage(ctx, api, repo, stages[1])
	if err != nil {
		t.Fatal("fixture prerequisite is not independently accepted", err)
	}
	input, err := NewTaskInput(ctx, api, repo, task, runtime.Provider, runtime.Image, runtime.Caps)
	if err != nil {
		t.Fatal("native accepted Stage did not release dependent Task preparation", err)
	}
	if input.BaseCommit != acceptance.CheckedCommit || len(input.Prerequisites) != 1 || input.Prerequisites[0].Acceptance != *ref || input.Prerequisites[0].IntegratedCommit != acceptance.CheckedCommit || input.Prerequisites[0].Prerequisite != task.Spec.ExecutionDependencies[0] {
		t.Fatal("dependent input did not retain its exact Stage acceptance and checkpoint")
	}
	encoded, err := encodeTaskInput(input)
	if err != nil {
		t.Fatal(err)
	}
	again, err := DecodeTaskInput(encoded)
	if err != nil || !reflect.DeepEqual(input, again) {
		t.Fatal("retained Stage prerequisite did not round-trip", err)
	}
	if _, err := verificationLoopTaskPrerequisiteBindings(ctx, repo, input); err != nil {
		t.Fatal("historical prerequisite proof was not authenticated", err)
	}
	current := stages[1].DeepCopy()
	current.Spec.Plan.Revision++
	if err := api.Update(ctx, current); err != nil {
		t.Fatal(err)
	}
	if _, err := NewTaskInput(ctx, api, repo, task, runtime.Provider, runtime.Image, runtime.Caps); err == nil {
		t.Fatal("changed Stage revision released dependent Task")
	}
	if _, err := verificationLoopTaskPrerequisiteBindings(ctx, repo, input); err != nil {
		t.Fatal("current rescope erased original historical prerequisite evidence", err)
	}
}

type prerequisiteLateChangeReader struct {
	client.Client
	changed         *tidev1.Stage
	owner           client.ObjectKey
	observed, fired bool
}

func (r *prerequisiteLateChangeReader) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	if reads, ok := ctx.Value(acceptanceReadsKey{}).(*acceptanceReads); ok && reads.objects[string(r.changed.UID)] != nil {
		r.observed = true
	}
	if !r.fired && r.observed && key == r.owner {
		r.fired = true
		r.changed.Spec.Title += " concurrent change"
		if err := r.Update(ctx, r.changed); err != nil {
			return err
		}
	}
	return r.Client.Get(ctx, key, out, opts...)
}

func TestTaskInputFencesStagePrerequisiteAfterBaseSelection(t *testing.T) {
	t.Parallel()
	api, repo, _, stages, task := stagePrerequisiteTaskFixture(t)
	runtime := syntheticNestedRuntime()
	r := &prerequisiteLateChangeReader{Client: api, changed: stages[1].DeepCopy(), owner: client.ObjectKeyFromObject(task)}
	input, err := NewTaskInput(context.Background(), r, repo, task, runtime.Provider, runtime.Image, runtime.Caps)
	if !r.fired || err == nil || input != nil {
		t.Fatal("prerequisite changed after base selection but stale Task input escaped", err, r.fired)
	}
}

func TestAcceptedStagePrerequisiteRejectsChangedEvidence(t *testing.T) {
	t.Parallel()
	api, repo, project, stages, task := stagePrerequisiteTaskFixture(t)
	ctx := context.Background()
	for _, fault := range []string{"valid", "UID", "Project", "namespace", "revision", "evidence kind", "target kind", "missing acceptance", "forged Ready", "missing charge", "missing output", "missing loop", "authored goal", "culled"} {
		t.Run(fault, func(t *testing.T) {
			p := task.Spec.ExecutionDependencies[0]
			namespace, owner := task.Namespace, projectScope(project)
			var current tidev1.Stage
			if err := api.Get(ctx, client.ObjectKeyFromObject(stages[1]), &current); err != nil {
				t.Fatal(err)
			}
			original := current.DeepCopy()
			t.Cleanup(func() {
				if err := api.Get(ctx, client.ObjectKeyFromObject(original), &current); err != nil {
					t.Fatal(err)
				}
				current.Spec = *original.Spec.DeepCopy()
				if err := api.Update(ctx, &current); err != nil {
					t.Fatal(err)
				}
				current.Status = *original.Status.DeepCopy()
				if err := api.Status().Update(ctx, &current); err != nil {
					t.Fatal(err)
				}
			})
			var remove plumbing.ReferenceName
			e := current.Status.VerificationExecution
			switch fault {
			case "UID":
				p.Target.UID = "replacement"
			case "Project":
				owner.UID = "foreign-project"
			case "namespace":
				namespace = "foreign"
			case "revision":
				p.Revision++
			case "evidence kind":
				p.Evidence = "plan"
			case "target kind":
				p.Target.Kind = "Task"
			case "missing acceptance", "forged Ready":
				remove = stageAcceptanceReference(string(current.UID), e.ID)
				if fault == "forged Ready" {
					current.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue, Reason: "StageAccepted"}}
					if err := api.Status().Update(ctx, &current); err != nil {
						t.Fatal(err)
					}
				}
			case "missing charge":
				remove = outcomeSettlementReference(string(current.UID), e.ID)
			case "missing output":
				identity, err := outcomeOutputScope(&current)
				if err != nil {
					t.Fatal(err)
				}
				remove = retainedOutputReference(identity)
			case "missing loop":
				remove = verificationLoopReference(string(current.UID), e.ID, 1)
			case "culled":
				current.Spec.Cull = &tidev1.StageCull{Target: current.Status.AdmittedRevision.Key, Reason: "withdrawn", RequestedAt: metav1.Now()}
				if err := api.Update(ctx, &current); err != nil {
					t.Fatal(err)
				}
			case "authored goal":
				current.Spec.Goal += " changed"
				if err := api.Update(ctx, &current); err != nil {
					t.Fatal(err)
				}
			}
			if remove != "" {
				ref, err := repo.Reference(remove, false)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.RemoveReference(remove); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := repo.Storer.SetReference(ref); err != nil {
						t.Fatal(err)
					}
				})
			}
			ref, base, err := ReadAcceptedPrerequisite(ctx, api, repo, namespace, owner, p)
			if fault == "culled" && (err == nil || !strings.Contains(err.Error(), "BlockedByCulledScope")) {
				t.Fatal("accepted prerequisite must report the cull", err)
			}
			if fault == "valid" {
				if err != nil || ref == nil || base == "" {
					t.Fatal("valid native Stage prerequisite rejected", err)
				}
			} else if err == nil || ref != nil || base != "" {
				t.Fatal("invalid Stage prerequisite exposed executable authority", fault, err)
			}
		})
	}
}

func TestTaskInputStagePrerequisiteSnapshots(t *testing.T) {
	t.Parallel()
	api, repo, _, _, task := stagePrerequisiteTaskFixture(t)
	runtime := syntheticNestedRuntime()
	input, err := NewTaskInput(context.Background(), api, repo, task, runtime.Provider, runtime.Image, runtime.Caps)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := encodeTaskInput(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"valid", "Task path", "source UID", "digest", "declaring scope", "missing", "ancestor", "self", "kind", "historical revision", "historical digest", "historical checkpoint"} {
		t.Run(fault, func(t *testing.T) {
			copy, err := DecodeTaskInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			s := &copy.Prerequisites[0]
			switch fault {
			case "Task path":
				s.Acceptance.Path = taskAcceptancePath
			case "source UID":
				s.Acceptance.SourceUID = "foreign-source"
			case "digest":
				s.Acceptance.SHA256 = "invalid"
			case "declaring scope":
				s.Scope.UID = "foreign-declaration"
			case "missing":
				copy.Prerequisites = nil
			case "ancestor", "self", "kind":
				if fault == "ancestor" {
					s.Prerequisite.Target = copy.Ancestry[0].Stage
				}
				if fault == "self" {
					s.Prerequisite.Target = copy.Task
				}
				if fault == "kind" {
					s.Prerequisite.Target.Kind = kindProject
				}
				copy.Spec.ExecutionDependencies[0] = s.Prerequisite
				s.Acceptance.SourceUID, s.Acceptance.Path = s.Prerequisite.Target.UID, outcomeChildAcceptancePath(s.Prerequisite.Target.Kind)
			case "historical revision":
				s.Prerequisite.Revision++
				copy.Spec.ExecutionDependencies[0] = s.Prerequisite
			case "historical digest":
				s.Acceptance.SHA256 = strings.Repeat("f", 64)
			case "historical checkpoint":
				s.IntegratedCommit = strings.Repeat("f", 40)
			}
			if strings.HasPrefix(fault, "historical ") {
				if _, err := verificationLoopTaskPrerequisiteBindings(context.Background(), repo, copy); err == nil {
					t.Fatal("historical prerequisite proof accepted changed binding", fault)
				}
				return
			}
			encoded, err := canonicalJSON(copy)
			if err != nil {
				t.Fatal(err)
			}
			_, err = DecodeTaskInput(encoded)
			if (fault == "valid") != (err == nil) {
				t.Fatal("Stage prerequisite snapshot validity", fault, err)
			}
		})
	}
}
