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

// Package planreview lays a Stage plan out for the person who decides about it,
// and compares two of its revisions. It only reads: it holds no Kubernetes write
// and no approval authority. The dashboard serves the view and the CLI prints it.
package planreview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// Where a plan stands. Only a waiting one can be approved.
const (
	StateWaiting  = "waiting for approval"
	StateSentBack = "sent back for changes"
	StateApproved = "approved"
	StateAdmitted = "admitted"
	StatePending  = "not ready for a decision"
	StateReplaced = "replaced by a later revision"
	StateOutdated = "outdated"
)

// Kinds of a Warning.
const (
	WarningQuestion       = "openQuestion"
	WarningPlannerLost    = "plannerRunMissing"
	WarningDroppedCheck   = "droppedCheck"
	WarningSharedFile     = "sharedFile"
	WarningRevisionLabel  = "revisionLabel"
	WarningLostDependency = "lostDependency"
	WarningOutdated       = "outdated"
	WarningOldCommit      = "oldCommit"
)

const (
	maxQuestions      = 32
	maxQuestionLength = 2048
)

// Plan is one revision of a Stage's plan with everything a decision needs.
type Plan struct {
	Namespace string    `json:"namespace"`
	Project   Reference `json:"project"`
	Stage     Reference `json:"stage"`
	// Generation is the Stage's metadata.generation, which an approval names.
	Generation int64   `json:"generation"`
	Revision   int64   `json:"revision"`
	Digest     string  `json:"digest"`
	Revisions  []int64 `json:"revisions"`
	State      string  `json:"state"`
	// Approve is the exact command for a waiting plan, with the actor left open.
	Approve string `json:"approve,omitempty"`
	Author  string `json:"author"`
	// ReadCommit is the commit that the planner had checked out.
	ReadCommit string    `json:"readCommit,omitempty"`
	Request    *Request  `json:"request,omitempty"`
	Goal       string    `json:"goal"`
	Warnings   []Warning `json:"warnings"`
	// ChildMode is tasks or stages.
	ChildMode       string      `json:"childMode"`
	Children        []Child     `json:"children"`
	ProjectChecks   []string    `json:"projectChecks"`
	IntegrationGate string      `json:"integrationGate,omitempty"`
	Criteria        []Criterion `json:"criteria"`
	Document        string      `json:"document"`
}

// Reference names one object by name and UID.
type Reference struct {
	Name string `json:"name"`
	UID  string `json:"uid"`
}

// Request is the feedback that a revision answers.
type Request struct {
	Revision    int64     `json:"revision"`
	Actor       string    `json:"actor"`
	RequestedAt time.Time `json:"requestedAt"`
	Feedback    string    `json:"feedback"`
}

// Warning is something to look at before deciding. None refuses a plan.
type Warning struct {
	Kind    string `json:"kind"`
	Child   string `json:"child,omitempty"`
	Message string `json:"message"`
}

// Criterion is one acceptance criterion of the Stage.
type Criterion struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// Child is one Task or nested Stage of the plan.
type Child struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
	Goal  string `json:"goal,omitempty"`
	// WaitsFor lists what must be accepted before the child runs, PlansAfter
	// what must exist before a nested Stage is planned.
	WaitsFor     []string `json:"waitsFor"`
	PlansAfter   []string `json:"plansAfter,omitempty"`
	FilesTouched []string `json:"filesTouched,omitempty"`
	Outputs      []string `json:"outputs,omitempty"`
	// Checks decide about a Task. A Task that sets its own replaces the
	// Project's, and DroppedChecks are the Project's that it then leaves out.
	Checks          []string `json:"checks,omitempty"`
	ChecksInherited bool     `json:"checksInherited"`
	DroppedChecks   []string `json:"droppedChecks,omitempty"`
	// Settings holds every other field the author set, as written.
	Settings map[string]json.RawMessage `json:"settings,omitempty"`
	Prompt   string                     `json:"prompt,omitempty"`
}

// Build lays out one revision. plans is the Stage's whole history, oldest first.
// policy is what applies now; a planner's plan shows the policy it was written under.
func Build(project *tidev1.Project, scope *tidev1.Stage, plans []tidev1.StagePlanBinding, revision *stageadmission.PlanRevision, policy stageadmission.ResolvedPolicy) (*Plan, error) {
	if project == nil || scope == nil || scope.Spec.Plan == nil || revision == nil {
		return nil, fmt.Errorf("a plan review requires a Project, a Stage with a plan and the revision")
	}
	binding := revision.Binding
	view := &Plan{
		Namespace: scope.Namespace, Project: Reference{project.Name, string(project.UID)}, Stage: Reference{scope.Name, string(scope.UID)},
		Generation: scope.Generation, Revision: binding.Revision, Digest: binding.Digest, Goal: scope.Spec.Goal, ChildMode: binding.ChildMode,
		Author: "supplied", Document: revision.Document, Warnings: []Warning{}, Children: []Child{}, ProjectChecks: []string{},
	}
	for _, plan := range plans {
		view.Revisions = append(view.Revisions, plan.Revision)
	}
	for _, item := range binding.Acceptance {
		view.Criteria = append(view.Criteria, Criterion{item.ID, item.Description})
	}
	if author := revision.Planner; author != nil {
		view.Author, policy = "planner "+author.Execution.ID, author.Input.Policy
		view.ReadCommit = author.Input.BaseCommit
		if changes := author.Input.Changes; changes != nil {
			view.Request = &Request{changes.Request.Target.Revision, changes.Request.Actor, changes.Request.RequestedAt.Time, changes.Request.Feedback}
		}
		view.addQuestions(author.Output.PlanQuestions)
	}
	if revision.PlannerLost {
		view.Author = "planner " + binding.Artifact.ExecutionID
		view.Warnings = append(view.Warnings, Warning{Kind: WarningPlannerLost, Message: "the planner run that wrote this plan is not retained. Its open questions, the request it answers and earlier revisions are unknown, and the Project checks shown are those that apply now"})
	}
	var verification *tidev1.StageVerificationPolicy
	if policy.Policy != nil {
		verification = policy.Policy.Verification
		if integration := policy.Policy.Integration; integration != nil && integration.GateCommand != nil {
			view.IntegrationGate = *integration.GateCommand
		}
	}
	view.ProjectChecks, _ = stageadmission.EffectiveChecks(verification, tidev1.VerificationSpec{})
	if err := view.addChildren(revision, verification); err != nil {
		return nil, err
	}
	view.addState(scope, binding, policy)
	view.warnAboutChildren()
	view.warnAboutLabel()
	return view, nil
}

// Undecided reports a plan that an approval can still admit.
func (p *Plan) Undecided() bool { return p.State == StateWaiting || p.State == StateApproved }

// Outdate marks an undecided plan whose prerequisite was replaced. No approval
// can admit it, so none is offered.
func (p *Plan) Outdate(reason, remedy string) {
	p.State, p.Approve = StateOutdated, ""
	p.warnFirst(Warning{Kind: WarningOutdated, Message: reason + ". This plan cannot be approved. " + remedy})
}

// CompareCommit warns when the planner did not read the accepted work that its
// Stage waited for. current is the commit a planner would read now, and err says
// why that is unknown.
func (p *Plan) CompareCommit(current string, err error) {
	switch {
	case p.ReadCommit == "":
	case err != nil:
		p.warnFirst(Warning{Kind: WarningOldCommit, Message: fmt.Sprintf("the planner read commit %.12s. Whether that holds the accepted work this Stage builds on is unknown: %v", p.ReadCommit, err)})
	case p.ReadCommit != current:
		p.warnFirst(Warning{Kind: WarningOldCommit, Message: fmt.Sprintf("the planner read commit %.12s, which lacks accepted work that this Stage builds on. That work is in %.12s", p.ReadCommit, current)})
	}
}

func (p *Plan) warnFirst(warning Warning) { p.Warnings = append([]Warning{warning}, p.Warnings...) }

func (p *Plan) addQuestions(questions []string) {
	for _, question := range questions[:min(len(questions), maxQuestions)] {
		if text := []rune(question); len(text) > maxQuestionLength {
			question = string(text[:maxQuestionLength]) + "…"
		}
		p.Warnings = append(p.Warnings, Warning{Kind: WarningQuestion, Message: question})
	}
}

func (p *Plan) addChildren(revision *stageadmission.PlanRevision, verification *tidev1.StageVerificationPolicy) error {
	if revision.Stages != nil {
		for _, child := range revision.Stages.Children {
			settings, err := otherSettings(child.Spec, "title", "goal", "planningPrerequisites", "executionDependencies")
			if err != nil {
				return err
			}
			p.Children = append(p.Children, Child{Key: child.ChildKey, Title: child.Spec.Title, Goal: child.Spec.Goal,
				WaitsFor: prerequisites(child.Spec.ExecutionDependencies), PlansAfter: prerequisites(child.Spec.PlanningPrerequisites), Settings: settings})
		}
	}
	if revision.Tasks != nil {
		for _, child := range revision.Tasks.Children {
			spec := *child.Spec
			checks, inherited := stageadmission.EffectiveChecks(verification, spec.Verification)
			// The commands are shown as checks; the rest of the contract is not.
			spec.Verification.GateCommand, spec.Verification.Commands = "", nil
			settings, err := otherSettings(&spec, "promptPath", "filesTouched", "declaredOutputPaths", "executionDependencies")
			if err != nil {
				return err
			}
			var dropped []string
			if !inherited {
				dropped = without(p.ProjectChecks, checks)
			}
			p.Children = append(p.Children, Child{Key: child.ChildKey, WaitsFor: prerequisites(spec.ExecutionDependencies), FilesTouched: spec.FilesTouched, Outputs: spec.DeclaredOutputPaths,
				Checks: checks, ChecksInherited: inherited, DroppedChecks: dropped, Settings: settings, Prompt: revision.Prompts[child.ChildKey]})
		}
	}
	p.Children = inDependencyOrder(p.Children)
	return nil
}

func (p *Plan) addState(scope *tidev1.Stage, binding tidev1.StagePlanBinding, policy stageadmission.ResolvedPolicy) {
	key := tidev1.StageRevisionKey{Revision: binding.Revision, PlanDigest: binding.Digest}
	options := operator.StageApprovalOptions{Revision: binding.Revision, Digest: binding.Digest}
	pending := scope.Status.PendingRevision
	switch {
	case scope.Spec.Plan.Revision != binding.Revision || scope.Spec.Plan.Digest != binding.Digest:
		p.State = StateReplaced
	case scope.Status.AdmittedRevision != nil && scope.Status.AdmittedRevision.Key == key:
		p.State = StateAdmitted
	case stageadmission.PlanChangesPending(scope):
		p.State = StateSentBack
	case operator.ValidateStageApprovalBinding(scope, options) != nil:
		p.State = StatePending
	case stageadmission.ApprovalMatches(scope, pending.EffectivePolicyDigest):
		p.State = StateApproved
	case policy.Policy != nil && policy.Policy.Approval != nil && policy.Policy.Approval.Mode != nil && *policy.Policy.Approval.Mode == "required":
		p.State = StateWaiting
		p.Approve = fmt.Sprintf("tide approve stage/%s --namespace %s --revision %d --digest %s --expected-uid %s --project-uid %s --generation %d --actor YOUR_NAME",
			p.Stage.Name, p.Namespace, p.Revision, p.Digest, p.Stage.UID, p.Project.UID, p.Generation)
	default:
		p.State = StatePending
	}
}

func (p *Plan) warnAboutChildren() {
	waits := p.reach()
	for n, child := range p.Children {
		if len(child.DroppedChecks) != 0 {
			p.Warnings = append(p.Warnings, Warning{WarningDroppedCheck, child.Key, fmt.Sprintf("its own checks replace the Project's and leave out %s", quoted(child.DroppedChecks))})
		}
		for _, other := range p.Children[n+1:] {
			shared := slices.DeleteFunc(writes(child), func(path string) bool { return !slices.Contains(writes(other), path) })
			if len(shared) != 0 && !waits[child.Key][other.Key] && !waits[other.Key][child.Key] {
				p.Warnings = append(p.Warnings, Warning{WarningSharedFile, child.Key, fmt.Sprintf("it changes %s, and so does %s, and neither waits for the other", quoted(shared), other.Key)})
			}
		}
	}
}

var (
	headingLine   = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.*)$`)
	revisionLabel = regexp.MustCompile(`(?i)\brevision[ \t]+(\d{1,9})\b`)
)

// warnAboutLabel finds a heading that calls the plan by another revision. The
// controller numbers revisions; a planner that copies its old text does not.
func (p *Plan) warnAboutLabel() {
	for _, heading := range headingLine.FindAllStringSubmatch(p.Document, -1) {
		for _, label := range revisionLabel.FindAllStringSubmatch(heading[1], -1) {
			if named, err := strconv.ParseInt(label[1], 10, 64); err == nil && named != p.Revision {
				p.Warnings = append(p.Warnings, Warning{Kind: WarningRevisionLabel, Message: fmt.Sprintf("a heading of the written plan says revision %d; this is revision %d", named, p.Revision)})
				return
			}
		}
	}
}

// reach maps each child to everything it waits for, directly or not.
func (p *Plan) reach() map[string]map[string]bool {
	all := make(map[string]map[string]bool, len(p.Children))
	for _, child := range p.Children {
		all[child.Key] = make(map[string]bool)
		for _, name := range child.WaitsFor {
			all[child.Key][name] = true
		}
	}
	for range p.Children {
		for _, waits := range all {
			for name := range waits {
				for next := range all[name] {
					waits[next] = true
				}
			}
		}
	}
	return all
}

// inDependencyOrder puts each child after what it waits for, and otherwise
// keeps the author's order. A plan was admitted without a cycle; one that has
// a cycle keeps its remaining children as written.
func inDependencyOrder(children []Child) []Child {
	keys := make(map[string]bool, len(children))
	for _, child := range children {
		keys[child.Key] = true
	}
	ordered, placed := make([]Child, 0, len(children)), make(map[string]bool, len(children))
	for len(ordered) < len(children) {
		before := len(ordered)
		for _, child := range children {
			ready := !slices.ContainsFunc(child.WaitsFor, func(name string) bool { return keys[name] && !placed[name] })
			if !placed[child.Key] && ready {
				ordered, placed[child.Key] = append(ordered, child), true
			}
		}
		if len(ordered) == before {
			for _, child := range children {
				if !placed[child.Key] {
					ordered = append(ordered, child)
				}
			}
			break
		}
	}
	return ordered
}

func prerequisites(refs []stageadmission.ProposalPrerequisite) []string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		name := ref.ChildKey
		if ref.Target != nil {
			name = fmt.Sprintf("%s %s revision %d", ref.Target.Kind, ref.Target.Name, ref.Revision)
		}
		if ref.Evidence == "plan" {
			name += " (its plan)"
		}
		names = append(names, name)
	}
	return names
}

// otherSettings returns the authored fields that the view has no place for, so
// that a reviewer sees them too.
func otherSettings[T any](spec *T, shown ...string) (map[string]json.RawMessage, error) {
	fields, err := rawFields(spec)
	if err != nil {
		return nil, err
	}
	unset, err := rawFields(new(T))
	if err != nil {
		return nil, err
	}
	for name, value := range fields {
		if slices.Contains(shown, name) || bytes.Equal(value, unset[name]) {
			delete(fields, name)
		}
	}
	if len(fields) == 0 {
		return nil, nil
	}
	return fields, nil
}

func rawFields(value any) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	return fields, json.Unmarshal(raw, &fields)
}

// writes is every path a Task may change.
func writes(child Child) []string {
	return append(slices.Clone(child.Outputs), without(child.FilesTouched, child.Outputs)...)
}

// without returns the values that are not in other.
func without(values, other []string) []string {
	var rest []string
	for _, value := range values {
		if !slices.Contains(other, value) {
			rest = append(rest, value)
		}
	}
	return rest
}

func quoted(values []string) string {
	shown := make([]string, len(values))
	for n, value := range values {
		shown[n] = strconv.Quote(value)
	}
	return strings.Join(shown, ", ")
}
