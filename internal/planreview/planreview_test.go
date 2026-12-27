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

package planreview

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type task struct {
	key, prompt string
	files       []string
	waits       []string
	verify      tidev1.VerificationSpec
	context     string
}

var checks = []string{"make build", "make test"}

// twoTasks are a producer and its consumer, written in the wrong order.
func twoTasks() []task {
	return []task{
		{key: "consumer", prompt: "Read queue items.\nUse queue.Item.\n", files: []string{"consumer.go"}, waits: []string{"producer"}},
		{key: "producer", prompt: "Write queue.go.", files: []string{"queue.go"}},
	}
}

type fixture struct {
	project *tidev1.Project
	scope   *tidev1.Stage
	plans   []tidev1.StagePlanBinding
}

func newFixture() *fixture {
	return &fixture{
		project: &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "queue", Namespace: "team", UID: "project-uid"}},
		scope:   &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage-a", Namespace: "team", UID: "stage-uid", Generation: 7}, Spec: tidev1.StageSpec{Goal: "Deliver a queue", ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: "queue", UID: "project-uid"}}},
	}
}

func requiredApproval() *tidev1.StageApprovalPolicy {
	return &tidev1.StageApprovalPolicy{Mode: new("required")}
}

// revise adds a planner revision to the fixture and returns its view.
func (f *fixture) revise(t *testing.T, document string, criteria []Criterion, tasks []task, questions ...string) *Plan {
	t.Helper()
	revision := int64(len(f.plans) + 1)
	artifact := func(path string) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: strings.Repeat("c", 40), SHA256: strings.Repeat("d", 64), SourceUID: "stage-uid", ExecutionID: "planner"}
	}
	binding := tidev1.StagePlanBinding{Revision: revision, Digest: strings.Repeat(string(rune('0'+revision)), 64), Artifact: artifact("plan.md"), ChildrenManifest: artifact("manifest.json"), ChildMode: "tasks"}
	for _, item := range criteria {
		binding.Acceptance = append(binding.Acceptance, tidev1.StageAcceptanceCriterion{ID: item.ID, Description: item.Description})
	}
	content := &stageadmission.PlanRevision{Binding: binding, Document: document, Prompts: map[string]string{}, Tasks: &stageadmission.ChildManifest[stageadmission.TaskProposal]{ChildMode: "tasks"}}
	for _, item := range tasks {
		spec := &stageadmission.TaskProposal{PromptPath: "prompts/" + item.key, FilesTouched: item.files, DeclaredOutputPaths: item.files, Verification: item.verify, SharedContext: item.context}
		for _, name := range item.waits {
			spec.ExecutionDependencies = append(spec.ExecutionDependencies, stageadmission.ProposalPrerequisite{ChildKey: name, Evidence: "accepted"})
		}
		content.Tasks.Children = append(content.Tasks.Children, stageadmission.ManifestChild[stageadmission.TaskProposal]{ChildKey: item.key, Spec: spec})
		content.Prompts[item.key] = item.prompt
	}
	policy := stageadmission.ResolvedPolicy{Policy: &tidev1.StagePolicy{Approval: requiredApproval(), Verification: &tidev1.StageVerificationPolicy{Commands: &checks}, Integration: &tidev1.StageIntegrationPolicy{GateCommand: new("make smoke")}}}
	input := &stageadmission.PlannerInput{Policy: policy, TargetRevision: revision}
	if revision > 1 {
		input.Changes = &stageadmission.PlannerChanges{Request: tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: revision - 1}, Actor: "reviewer", Feedback: "name the queue", RequestedAt: metav1.NewTime(time.Unix(0, 0))}}
	}
	content.Planner = &stageadmission.PlannerRoundReceipt{Execution: tidev1.StagePlannerExecution{ID: "planner"}, Input: input, Output: &dispatch.EnvelopeOut{PlanQuestions: questions}}
	f.plans = append(f.plans, binding)
	f.scope.Spec.Plan = &binding
	f.scope.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: revision, PlanDigest: binding.Digest}, Artifact: binding.Artifact, Manifest: binding.ChildrenManifest, ManifestDigest: binding.ChildrenManifest.SHA256, EffectivePolicyDigest: strings.Repeat("e", 64), ChildMode: "tasks"}
	view, err := Build(f.project, f.scope, f.plans, content, stageadmission.ResolvedPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestBuildShowsWhatADecisionNeeds(t *testing.T) {
	t.Parallel()
	view := newFixture().revise(t, "# Queue", []Criterion{{"works", "make test passes"}}, twoTasks(), "Task [\"consumer\"] is told to change a file")
	if keys := []string{view.Children[0].Key, view.Children[1].Key}; !slices.Equal(keys, []string{"producer", "consumer"}) {
		t.Errorf("children are not in dependency order: %v", keys)
	}
	consumer := view.Children[1]
	if !consumer.ChecksInherited || !slices.Equal(consumer.Checks, checks) || !slices.Equal(consumer.WaitsFor, []string{"producer"}) || consumer.Settings != nil || !strings.Contains(consumer.Prompt, "queue.Item") {
		t.Errorf("consumer is not complete: %+v", consumer)
	}
	if view.State != StateWaiting || view.IntegrationGate != "make smoke" || len(view.Warnings) != 1 || view.Warnings[0].Kind != WarningQuestion {
		t.Errorf("view: %+v", view)
	}
	want := "tide approve stage/stage-a --namespace team --revision 1 --digest " + strings.Repeat("1", 64) + " --expected-uid stage-uid --project-uid project-uid --generation 7 --actor YOUR_NAME"
	if view.Approve != want {
		t.Errorf("approve command\n got %s\nwant %s", view.Approve, want)
	}
}

func TestBuildStatesWhereThePlanStands(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		lost   bool
		change func(*tidev1.Stage)
		want   string
	}{
		"waiting":              {false, func(*tidev1.Stage) {}, StateWaiting},
		"waiting, run is lost": {true, func(*tidev1.Stage) {}, StateWaiting},
		"sent back": {false, func(s *tidev1.Stage) {
			s.Spec.PlanChanges = &tidev1.StagePlanChanges{Target: s.Status.PendingRevision.Key}
		}, StateSentBack},
		"approved": {false, func(s *tidev1.Stage) {
			p := s.Status.PendingRevision
			s.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: "project-uid", StageUID: "stage-uid", Key: p.Key, ArtifactHash: p.Artifact.SHA256, EffectivePolicyDigest: p.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "someone"}
		}, StateApproved},
		"admitted":    {false, func(s *tidev1.Stage) { s.Status.AdmittedRevision = s.Status.PendingRevision.DeepCopy() }, StateAdmitted},
		"not pending": {false, func(s *tidev1.Stage) { s.Status.PendingRevision = nil }, StatePending},
		"replaced":    {false, func(s *tidev1.Stage) { s.Spec.Plan.Revision++ }, StateReplaced},
	} {
		f := newFixture()
		f.revise(t, "# Queue", nil, twoTasks())
		f.scope.Spec.Plan = f.scope.Spec.Plan.DeepCopy()
		binding := f.plans[0]
		test.change(f.scope)
		policy := stageadmission.ResolvedPolicy{Policy: &tidev1.StagePolicy{Approval: requiredApproval()}}
		view, err := Build(f.project, f.scope, f.plans, &stageadmission.PlanRevision{Binding: binding, PlannerLost: test.lost}, policy)
		if err != nil {
			t.Fatal(err)
		}
		if view.State != test.want || (view.Approve != "") != (test.want == StateWaiting) {
			t.Errorf("%s: state %q, approve %q", name, view.State, view.Approve)
		}
		if test.lost != (len(view.Warnings) == 1 && view.Warnings[0].Kind == WarningPlannerLost) {
			t.Errorf("%s: %+v", name, view.Warnings)
		}
	}
}

// A plan can be overtaken while it waits. The reviewer has to see that before
// anything else, and must not be offered an approval that cannot work.
func TestPlanIsComparedWithTheWorkItDependsOn(t *testing.T) {
	t.Parallel()
	read, accepted := strings.Repeat("a", 40), strings.Repeat("b", 40)
	view := func() *Plan {
		plan := newFixture().revise(t, "# Queue, Revision 2", nil, twoTasks())
		plan.ReadCommit = read
		return plan
	}
	current, old, unknown, replaced := view(), view(), view(), view()
	current.CompareCommit(read, nil)
	old.CompareCommit(accepted, nil)
	unknown.CompareCommit("", errors.New("the producer has no accepted work"))
	replaced.Outdate("Stage producer revision 1 was replaced by revision 2", "Send it back with tide request-changes")
	for name, test := range map[string]struct {
		plan  *Plan
		kind  string
		says  string
		state string
	}{
		"read the accepted work": {current, WarningRevisionLabel, "", StateWaiting},
		"read an older commit":   {old, WarningOldCommit, "That work is in bbbbbbbbbbbb", StateWaiting},
		"unknown":                {unknown, WarningOldCommit, "the producer has no accepted work", StateWaiting},
		"replaced":               {replaced, WarningOutdated, "tide request-changes", StateOutdated},
	} {
		first := test.plan.Warnings[0]
		if first.Kind != test.kind || !strings.Contains(first.Message, test.says) || test.plan.State != test.state || (test.plan.Approve != "") != (test.state == StateWaiting) {
			t.Errorf("%s: state %q, approve %q, first warning %+v", name, test.plan.State, test.plan.Approve, first)
		}
		if !strings.Contains(test.plan.Text(false), read+", which the planner read") {
			t.Errorf("%s: the text does not name the commit", name)
		}
	}
	supplied := newFixture().revise(t, "# Queue", nil, twoTasks())
	supplied.CompareCommit(accepted, nil)
	if len(supplied.Warnings) != 0 {
		t.Errorf("a plan without a planner run was compared: %+v", supplied.Warnings)
	}
}

func TestBuildWarns(t *testing.T) {
	t.Parallel()
	own := func(commands ...string) tidev1.VerificationSpec { return tidev1.VerificationSpec{Commands: commands} }
	for name, test := range map[string]struct {
		document string
		tasks    []task
		want     []string
	}{
		"nothing":                     {"# Queue (revision 1)\n\nThis replaces revision 7.", twoTasks(), nil},
		"heading of another revision": {"# Queue, Revision 2", twoTasks(), []string{WarningRevisionLabel}},
		"checks replaced":             {"# Queue", []task{{key: "a", files: []string{"a"}, verify: own("make build")}}, []string{WarningDroppedCheck}},
		"checks replaced, all kept":   {"# Queue", []task{{key: "a", files: []string{"a"}, verify: own("make test", "make build")}}, nil},
		"one file, no order":          {"# Queue", []task{{key: "a", files: []string{"x", "a"}}, {key: "b", files: []string{"x"}}}, []string{WarningSharedFile}},
		"one file, ordered through b": {"# Queue", []task{{key: "a", files: []string{"x"}}, {key: "b", files: []string{"b"}, waits: []string{"a"}}, {key: "c", files: []string{"x"}, waits: []string{"b"}}}, nil},
	} {
		view := newFixture().revise(t, test.document, nil, test.tasks)
		var got []string
		for _, warning := range view.Warnings {
			got = append(got, warning.Kind)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: %+v, want %v", name, view.Warnings, test.want)
		}
	}
}

func TestBuildShowsEverySetting(t *testing.T) {
	t.Parallel()
	view := newFixture().revise(t, "# Queue", nil, []task{{key: "a", files: []string{"a"}, context: "shared words", verify: tidev1.VerificationSpec{Commands: []string{"make test"}, MaxIterations: 4}}})
	settings := settingLines(view.Children[0].Settings)
	if len(settings) != 2 || settings[0] != `sharedContext="shared words"` || !strings.Contains(settings[1], `"maxIterations":4`) || strings.Contains(settings[1], "make test") {
		t.Errorf("settings: %q", settings)
	}
}

func TestCompareFindsWhatARevisionChangedAndLost(t *testing.T) {
	t.Parallel()
	f := newFixture()
	first := f.revise(t, "# Queue\n\nTwo Tasks.\n", []Criterion{{"works", "make test passes"}, {"old", "goes away"}}, twoTasks())
	next := twoTasks()
	next[0].waits, next[0].prompt = nil, "Read queue items.\nUse queue.Entry.\n"
	next = append(next, task{key: "docs", files: []string{"README.md"}})
	second := f.revise(t, "# Queue\n\nThree Tasks.\n", []Criterion{{"works", "make test and make build pass"}, {"new", "arrives"}}, next)
	got, err := Compare(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Kind != WarningLostDependency || got.Warnings[0].Child != "consumer" || !strings.Contains(got.Warnings[0].Message, "producer") {
		t.Errorf("the lost dependency is not named: %+v", got.Warnings)
	}
	kinds := map[string]string{}
	for _, child := range got.Children {
		kinds[child.Key] = child.Kind
		if child.Key == "consumer" && (len(child.Fields) != 1 || !slices.Equal(child.Fields[0].Removed, []string{"producer"}) || child.Prompt != "  Read queue items.\n- Use queue.Item.\n+ Use queue.Entry.\n") {
			t.Errorf("consumer: %+v", child)
		}
	}
	if len(kinds) != 2 || kinds["consumer"] != Changed || kinds["docs"] != Added {
		t.Errorf("children: %v", kinds)
	}
	criteria := map[string]string{}
	for _, item := range got.Criteria {
		criteria[item.ID] = item.Kind
	}
	if len(criteria) != 3 || criteria["works"] != Changed || criteria["new"] != Added || criteria["old"] != Removed {
		t.Errorf("criteria: %v", criteria)
	}
	if got.Request == nil || got.Request.Feedback != "name the queue" || got.Request.Revision != 1 || !strings.Contains(got.Document, "- Two Tasks.\n+ Three Tasks.") || got.Approve == "" {
		t.Errorf("diff: %+v", got)
	}
}

// A dependency that a child still has through another one is not lost, and one
// on a removed child cannot be kept.
func TestCompareReportsOnlyRealLosses(t *testing.T) {
	t.Parallel()
	f := newFixture()
	first := f.revise(t, "# Queue", nil, []task{{key: "a", files: []string{"a"}}, {key: "b", files: []string{"b"}}, {key: "gone", files: []string{"g"}}, {key: "c", files: []string{"c"}, waits: []string{"a", "gone"}}})
	second := f.revise(t, "# Queue", nil, []task{{key: "a", files: []string{"a"}}, {key: "b", files: []string{"b"}, waits: []string{"a"}}, {key: "c", files: []string{"c"}, waits: []string{"b"}}})
	got, err := Compare(first, second)
	if err != nil || len(got.Warnings) != 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := Compare(second, first); err == nil {
		t.Error("a comparison backwards would report gains as losses")
	}
	other := *first
	other.Stage.UID = "another"
	if _, err := Compare(&other, second); err == nil {
		t.Error("compared plans of two Stages")
	}
}

// The goal of a nested Stage is as long as a Task prompt, and read the same way.
func TestNestedStageGoalsAreComparedByLine(t *testing.T) {
	t.Parallel()
	f := newFixture()
	view := func(revision int64, goal string) *Plan {
		binding := tidev1.StagePlanBinding{Revision: revision, Digest: strings.Repeat("a", 64), ChildMode: "stages"}
		f.scope.Spec.Plan = &binding
		plan := []stageadmission.ManifestChild[stageadmission.StageProposal]{
			{ChildKey: "feed", Spec: &stageadmission.StageProposal{Title: "Read the feed", Goal: goal,
				PlanningPrerequisites: []stageadmission.ProposalPrerequisite{{ChildKey: "store", Evidence: "accepted"}},
				ExecutionDependencies: []stageadmission.ProposalPrerequisite{{ChildKey: "store", Evidence: "accepted"}}}},
			{ChildKey: "store", Spec: &stageadmission.StageProposal{Title: "Keep records", Goal: "Store."}},
		}
		built, err := Build(f.project, f.scope, nil, &stageadmission.PlanRevision{Binding: binding, Stages: &stageadmission.ChildManifest[stageadmission.StageProposal]{Children: plan}}, stageadmission.ResolvedPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		return built
	}
	first, second := view(1, "Scope.\n\nOwn feed.go.\n"), view(2, "Scope.\n\nOwn feed.go and retry.go.\n")
	if child := first.Children[1]; child.Key != "feed" || !slices.Equal(child.WaitsFor, []string{"store"}) || !slices.Equal(child.PlansAfter, []string{"store"}) || child.Settings != nil {
		t.Errorf("nested Stage: %+v", child)
	}
	diff, err := Compare(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Children) != 1 || len(diff.Children[0].Fields) != 0 || diff.Children[0].Goal != "  Scope.\n\n- Own feed.go.\n+ Own feed.go and retry.go.\n" {
		t.Errorf("goal: %+v", diff.Children)
	}
	if text := diff.Text(); !strings.Contains(text, "    goal\n        Scope.\n\n      - Own feed.go.\n") {
		t.Errorf("diff text:\n%s", text)
	}
	short, full := second.Text(false), second.Text(true)
	if strings.Contains(short, "retry.go") || !strings.Contains(short, "feed  Read the feed") || !strings.Contains(short, "goals of the nested Stages") || !strings.Contains(full, "      Own feed.go and retry.go.") {
		t.Errorf("short text:\n%s\nfull text:\n%s", short, full)
	}
	if strings.Contains(full+diff.Text(), " \n") {
		t.Error("a line ends in spaces")
	}
}

func TestTextDiffKeepsContextShort(t *testing.T) {
	t.Parallel()
	before := strings.Repeat("same\n", 9) + "old\n" + strings.Repeat("same\n", 9) + "tail\n"
	after := strings.Repeat("same\n", 9) + "new\n" + strings.Repeat("same\n", 9) + "end\n"
	want := "  same\n  same\n- old\n+ new\n  same\n  same\n  …\n  same\n  same\n- tail\n+ end\n"
	if got := textDiff(before, after); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if textDiff("a\n", "a\n") != "" || textDiff("a\n", "a") == "" {
		t.Error("equal text differs, or a changed final newline is lost")
	}
}

func TestTextIsCompleteAndSafeToPrint(t *testing.T) {
	t.Parallel()
	f := newFixture()
	first := f.revise(t, "# Queue\n\nThe written plan.", []Criterion{{"works", "make test passes"}}, twoTasks(), "look \x1b[2Jhere")
	short, full := first.Text(false), first.Text(true)
	for _, want := range []string{"waiting for approval", "! look " + string(utf8.RuneError) + "[2Jhere", "waits for     producer", "the Project's 2", "make smoke", "works", "--full", first.Approve} {
		if !strings.Contains(short, want) {
			t.Errorf("short text lacks %q:\n%s", want, short)
		}
	}
	if strings.Contains(short, "The written plan.") || !strings.Contains(full, "The written plan.") || !strings.Contains(full, "      Use queue.Item.") || strings.Contains(full, "\x1b") {
		t.Errorf("full text:\n%s", full)
	}
	next := twoTasks()
	next[0].waits = nil
	diff, err := Compare(first, f.revise(t, "# Queue", []Criterion{{"works", "make test passes"}}, next))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"From      revision 1", "! consumer: it waited for producer in revision 1 and no longer does", "- producer", "name the queue", "- The written plan.", "Changed criteria\n  none\n", diff.Approve} {
		if !strings.Contains(diff.Text(), want) {
			t.Errorf("diff text lacks %q:\n%s", want, diff.Text())
		}
	}
	if raw, err := json.Marshal(diff); err != nil || !strings.Contains(string(raw), `"kind":"lostDependency"`) {
		t.Errorf("JSON: %s %v", raw, err)
	}
}
