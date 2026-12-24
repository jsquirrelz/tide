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
	"encoding/json"
	"strings"
	"testing"

	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/dispatch"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestTaskContainingAdmission(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"missing acceptance contract", "missing sibling", "replaced sibling", "changed sibling", "dependencies", "unsealed", "seal", "stale Task", "changed observation", "ancestor race", "parent moved before list", "Task moved before list", "pool valid", "pool missing sibling", "pool altered override", "pool altered reducer", "pool spoofed label", "pool forged observation"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			testTaskContainingAdmission(t, scenario)
		})
	}
}

// The valid scenario carries the whole acceptance pipeline. As its own test it
// is scheduled beside the fault scenarios and selected alone with -run.
func TestTaskContainingAdmissionValidPipeline(t *testing.T) {
	t.Parallel()
	testTaskContainingAdmission(t, "valid")
}

func testTaskContainingAdmission(t *testing.T, scenario string) {
	ctx := context.Background()
	repo, project, stages := containingAdmissionFixture(t)
	project.Status.Git.BranchName = "tide/run-fixture"
	parent := stages[1]
	w, _ := plannerArtifactFixture(t)
	w.Repository, w.Project, w.Stage, w.BaseCommit = repo, project, parent, project.Status.Git.BaseSHA
	out := plannerEnvelopeFixture(t)
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(out.StageProposal, &wire); err != nil {
		t.Fatal(err)
	}
	var manifest ChildManifest[TaskProposal]
	if err := json.Unmarshal(wire["manifest"], &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Children[0].Spec.Verification.GateCommand = "test -f out.txt"
	if scenario == "missing acceptance contract" {
		manifest.Children[0].Spec.Verification.GateCommand = ""
	}
	spec := *manifest.Children[0].Spec
	spec.PromptPath = "prompts/second.md"
	var prompts map[string]string
	if err := json.Unmarshal(wire["taskPrompts"], &prompts); err != nil {
		t.Fatal(err)
	}
	prompts[spec.PromptPath] = "Check the output"
	promptBytes, err := json.Marshal(prompts)
	if err != nil {
		t.Fatal(err)
	}
	wire["taskPrompts"] = promptBytes
	spec.ExecutionDependencies = []ProposalPrerequisite{{ChildKey: manifest.Children[0].ChildKey, Evidence: "accepted"}}
	manifest.Children = append(manifest.Children, ManifestChild[TaskProposal]{ChildKey: "second", Spec: &spec})
	if strings.HasPrefix(scenario, "pool ") {
		manifest.Children[0].Spec.Tidepool = &tidev1.TidepoolSpec{N: 2, Reduce: &tidev1.ReduceSpec{Strategy: "quorum", MinSuccess: 1}, SiblingOverrides: []tidev1.DispatchOverride{{Model: "fixture"}, {Model: "other"}}}
	}
	wire["manifest"], err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	out.StageProposal, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := w.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	parent.Spec.Plan = plan
	digest, err := PolicyDigest(w.Policy)
	if err != nil {
		t.Fatal(err)
	}
	key := tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}
	parent.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: digest, ChildMode: childModeTasks}
	proposals, err := ReadPendingPlanChildren(ctx, repo, project, parent, w.Policy)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ReadGitManifest(ctx, repo, plan.ChildrenManifest, project.Spec.StageLimits)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	tasks := make([]*tidev1.Task, len(proposals))
	bindings := make([]ChildBinding, len(proposals))
	for n, p := range proposals {
		task := p.Pending.(*tidev1.Task)
		task.UID, task.ResourceVersion = types.UID("task-"+task.Spec.StageRef.ChildKey), "8"
		tasks[n] = task
		bindings[n] = ChildBinding{ChildKey: task.Spec.StageRef.ChildKey, Scope: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Revision: key.Revision}
	}
	for n, p := range proposals {
		tasks[n].Spec.ExecutionDependencies, err = ResolvePrerequisites(bindings[n].Scope, p.Execution, bindings, true)
		if err != nil {
			t.Fatal(err)
		}
	}
	seal, err := MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}, key, &manifest, bindings)
	if err != nil {
		t.Fatal(err)
	}
	parent.Status.AdmittedRevision = parent.Status.PendingRevision.DeepCopy()
	parent.Status.AdmittedRevision.Seal = seal
	now := metav1.Now()
	parent.Status.AdmittedRevision.AdmittedAt = &now
	expected := tasks[0].DeepCopy()
	switch scenario {
	case "pool missing sibling":
		tasks = append(tasks[:1], tasks[2:]...)
	case "pool altered override":
		tasks[1].Spec.DispatchOverride.Model = "changed"
	case "pool altered reducer":
		tasks[2].Spec.ExecutionDependencies = tasks[2].Spec.ExecutionDependencies[:1]
	case "pool spoofed label":
		tasks[1].Labels[owner.LabelTidepoolRole] = "reduce"
	case "pool forged observation":
		delete(expected.Labels, owner.LabelTidepoolGroup)
	case "missing sibling":
		tasks = tasks[:1]
	case "replaced sibling":
		tasks[1].UID = "replacement"
	case "changed sibling":
		tasks[1].Spec.SharedContext = "changed"
	case "dependencies":
		tasks[1].Spec.ExecutionDependencies = nil
	case "unsealed":
		parent.Status.AdmittedRevision = nil
	case "seal":
		parent.Status.AdmittedRevision.Seal = plan.Digest
	case "changed observation":
		expected.Spec.SharedContext = "forged"
	case "stale Task":
		expected.ResourceVersion = "old"
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	objects := make([]client.Object, 0, 1+len(stages)+len(tasks))
	objects = append(objects, project)
	for _, stage := range stages {
		objects = append(objects, stage)
	}
	for _, task := range tasks {
		objects = append(objects, task)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(objects...).Build()
	reader := &containingFixtureReader{Client: c, changeAfterList: scenario == "ancestor race"}
	switch scenario {
	case "parent moved before list":
		reader.moveBeforeList = kindStage
	case "Task moved before list":
		reader.moveBeforeList = kindTask
	}
	err = VerifyTaskContainingAdmission(ctx, reader, repo, expected)
	if (scenario == "valid" || scenario == "pool valid" || scenario == "missing acceptance contract") != (err == nil) {
		t.Fatalf("task admission %s: %v", scenario, err)
	}
	if err != nil {
		requireObservationRace(t, err, scenario == "ancestor race" || scenario == "stale Task" || strings.HasSuffix(scenario, " moved before list"))
	}
	if strings.HasSuffix(scenario, " moved before list") {
		requireObservationRace(t, VerifyTaskExecutorCapacity(ctx, reader, expected), true)
	}
	reader.lists = 0
	provider := dispatch.ProviderSpec{Vendor: "openai", Model: "fixture", Params: map[string]string{"temperature": "0"}}
	input, inputErr := NewTaskInput(ctx, reader, repo, expected, provider, "example.invalid/executor@sha256:"+strings.Repeat("a", 64), dispatch.Caps{WallClockSeconds: 300, Iterations: 10, InputTokens: 1000, OutputTokens: 1000})
	if scenario == "pool valid" {
		if inputErr != nil || input.Spec.DispatchOverride.Model != "fixture" || len(tasks) != 4 {
			t.Fatalf("candidate input differs: %v", inputErr)
		}
		t.Run("publish elected candidate", func(t *testing.T) { assertTidepoolPublication(t, c, repo, tasks, input) })
		for _, member := range tasks {
			if err := VerifyTaskContainingAdmission(ctx, reader, repo, member); err != nil {
				t.Fatal(err)
			}
		}
	}
	if (scenario == "valid" || scenario == "pool valid") != (inputErr == nil) {
		t.Fatalf("Task input %s: %v", scenario, inputErr)
	}
	if inputErr == nil && scenario == "valid" {
		assertTaskAdmissionReadBoundaries(t, reader, repo, expected, stages, tasks, provider, input.Image, input.Caps)
		assertTaskAcceptancePipeline(t, c, repo, tasks[0], tasks[1], input)
		t.Run("dependent input held before prerequisite acceptance", func(t *testing.T) {
			_, err := NewTaskInput(ctx, reader, repo, tasks[1], provider, "example.invalid/executor@sha256:"+strings.Repeat("a", 64), dispatch.Caps{WallClockSeconds: 300, Iterations: 10, InputTokens: 1000, OutputTokens: 1000})
			if err == nil {
				t.Fatal("dependent Task prepared input before its prerequisite had accepted evidence")
			}
		})
		provider.Params["temperature"] = "changed"
		if input.Provider.Params["temperature"] != "0" || input.Prompt == "" || input.PromptRef.Commit != parent.Spec.Plan.ChildrenManifest.Commit {
			t.Fatal("Task input did not retain owned pinned data")
		}
		assertTaskInputDecoding(t, input)
		assertTaskEnvelope(t, input)
		assertTaskInputArtifactRecovery(t, reader, repo, expected, input)
	}
	reader.lists = 0
	actual, children, err := VerifyStageMaterialization(ctx, reader, repo, parent)
	// A forged caller snapshot must fail Task admission while the
	// independently re-read parent batch stays intact.
	validBatch := scenario == "pool valid" || scenario == "pool forged observation" || scenario == "valid" || scenario == "missing acceptance contract" || scenario == "unsealed" || scenario == "stale Task" || scenario == "changed observation"
	if validBatch != (err == nil) {
		t.Fatalf("materialized Task batch %s: %v", scenario, err)
	}
	want := 2
	if strings.HasPrefix(scenario, "pool ") {
		want = 4
	}
	if validBatch && (actual != seal || len(children) != want) {
		t.Fatal("materialized Task batch returned incomplete seal or read set")
	}
}
