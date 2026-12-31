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
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const rescopeComplete = "Complete"

func completedRescope(s *tidev1.Stage) bool {
	status := s.Status.Rescope
	return RescopeMatches(status, s.Spec.Rescope) && status.State == rescopeComplete && status.CompletedAt != nil && !status.CompletedAt.IsZero() && RetainedRescope(s)
}

// RescopeInProgress holds descendants until the replacement owns admission.
// Planning the replacement uses ordinary prerequisite and approval checks.
func RescopeInProgress(scope *tidev1.Stage) bool {
	req := scope.Spec.Rescope
	if req == nil {
		return false
	}
	status := scope.Status.Rescope
	return !RescopeMatches(status, req) || status.State != "Planning" && status.State != rescopeComplete
}

func RescopeMatches(status *tidev1.StageRescopeStatus, req *tidev1.StageRescope) bool {
	return req != nil && status != nil && status.RequestID == req.RequestID && status.From == req.From && status.ToRevision == req.ToRevision
}

func validateRescopeRequest(scope *tidev1.Stage, req *tidev1.StageRescope) error {
	if scope == nil || req == nil || strings.TrimSpace(req.RequestID) == "" || !boundedText(req.RequestID, 128) || req.ToRevision <= req.From.Revision || req.Mode != "drain" && req.Mode != "cull" ||
		req.Replacement.SourceUID != scope.Spec.ProjectRef.UID || req.Replacement.ExecutionID != "" || !validDigest(req.Replacement.SHA256) {
		return fmt.Errorf("invalid Stage rescope request or replacement identity")
	}
	if prev := scope.Spec.Rescope; prev != nil && !reflect.DeepEqual(prev, req) {
		if prev.RequestID == req.RequestID || !completedRescope(scope) {
			return fmt.Errorf("cannot replace an unfinished Stage rescope or reuse its identity")
		}
	}
	for _, prior := range scope.Status.Superseded {
		if prior.Request.RequestID == req.RequestID {
			return fmt.Errorf("rescope request ID already used")
		}
	}
	if scope.Spec.Cull != nil && (req.Mode != "cull" || scope.Spec.Cull.Target != req.From) {
		return fmt.Errorf("a prior cull must be settled before replacement")
	}
	if req.RequestedAt.IsZero() || strings.TrimSpace(req.Reason) == "" || !boundedText(req.Reason, 4096) {
		return fmt.Errorf("rescope requires a timestamp and a reason")
	}
	return nil
}

// ConsumerNext is what has to happen to a consumer after its producer changes.
type ConsumerNext string

const (
	// ConsumerRescope has admitted work, which only its own rescope replaces.
	ConsumerRescope ConsumerNext = "rescope"
	// ConsumerReplan waits with a plan that was written from the old work.
	ConsumerReplan ConsumerNext = "replan"
	// ConsumerFollows has no plan yet, so it plans from the new work.
	ConsumerFollows ConsumerNext = "follows"
	// ConsumerStopped has a first planner that ended without a plan. It was
	// stuck before, and new work does not restart it.
	ConsumerStopped ConsumerNext = "stopped"
	// ConsumerStranded waits with a plan that its parent supplied. No planner can
	// write it again, and without an admitted revision there is nothing to rescope.
	ConsumerStranded ConsumerNext = "stranded"
)

// RescopeConsumer is a scope outside the branch with a pin into it.
type RescopeConsumer struct {
	Name string
	Next ConsumerNext
}

func consumerNext(scope *tidev1.Stage) ConsumerNext {
	plan := scope.Spec.Plan
	switch {
	case scope.Status.AdmittedRevision != nil:
		return ConsumerRescope
	case plan == nil && scope.Status.PlannerExecution != nil:
		return ConsumerStopped
	case plan == nil:
		return ConsumerFollows
	case plan.Artifact.ExecutionID != "":
		return ConsumerReplan
	}
	return ConsumerStranded
}

// RescopeTargets returns the sealed ownership subtree and the consumers with
// pins into that subtree. The latter retain their original contracts. It refuses
// while a consumer's planner works: its plan was asked for with the old pins, so
// it could be neither published nor written again.
func RescopeTargets(ctx context.Context, reader client.Reader, scope *tidev1.Stage, req *tidev1.StageRescope) (*ProjectInventory, []RescopeConsumer, error) {
	if err := validateRescopeRequest(scope, req); err != nil {
		return nil, nil, err
	}
	inv, graph, err := revisionTargets(ctx, reader, scope, req.From)
	if err != nil {
		return nil, nil, err
	}
	branch := map[string]bool{}
	for i := range inv.Stages {
		branch[string(inv.Stages[i].UID)] = true
	}
	for i := range inv.Tasks {
		branch[string(inv.Tasks[i].UID)] = true
	}
	into := func(ref tidev1.StagePrerequisite) bool { return branch[ref.Target.UID] }
	var consumers []RescopeConsumer
	for _, member := range graph.Scopes {
		if branch[member.Scope.UID] || !slices.ContainsFunc(slices.Concat(member.Planning, member.Execution), into) {
			continue
		}
		consumer := RescopeConsumer{Name: member.Scope.Kind + "/" + member.Scope.Name, Next: ConsumerRescope}
		if member.Scope.Kind == kindStage {
			var stage tidev1.Stage
			if err := reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: member.Scope.Name}, &stage); err != nil {
				return nil, nil, err
			}
			if stage.Status.AdmittedRevision == nil && planPending(&stage) {
				return nil, nil, fmt.Errorf("%w: %s. Wait until its plan is there, then rescope", errConsumerPlanning, consumer.Name)
			}
			consumer.Next = consumerNext(&stage)
		}
		consumers = append(consumers, consumer)
	}
	slices.SortFunc(consumers, func(a, b RescopeConsumer) int { return strings.Compare(a.Name, b.Name) })
	return inv, consumers, nil
}

type reviewedReplacement struct {
	spec     *tidev1.StageSpec
	proposal *PlannerProposal
	manifest []byte
}

// RescopeSpec authenticates a complete Project-authored Stage proposal and
// both of its plan files. No goal, dependency or policy is inherited from
// the withdrawn proposal. Only immutable membership is retained.
func RescopeSpec(ctx context.Context, repo *gogit.Repository, chain *Ancestry, req *tidev1.StageRescope) (*tidev1.StageSpec, error) {
	review, err := readReplacement(ctx, repo, chain, req)
	if err != nil {
		return nil, err
	}
	return review.spec, nil
}

func readReplacementProposal(ctx context.Context, repo *gogit.Repository, ref tidev1.StageArtifactRef, overrides *tidev1.StageLimits) (*StageProposal, error) {
	raw, err := ReadGitManifest(ctx, repo, ref, overrides)
	if err != nil {
		return nil, err
	}
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("replacement is not valid UTF-8")
	}
	fields, syntax := inspectManifestJSON(raw, reflect.TypeFor[StageProposal]())
	if syntax != nil {
		return nil, syntax
	}
	if fields != nil {
		return nil, fields
	}
	var p StageProposal
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if err := validateStageProposal(&p, limits); err != nil {
		return nil, err
	}
	return &p, nil
}

// readReviewedReplacement reads the proposal that a rescope names. The Project
// must have written it, with a plan of the requested revision whose files belong
// to its history.
func readReviewedReplacement(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, req *tidev1.StageRescope) (*StageProposal, error) {
	if req == nil || project == nil || req.Replacement.SourceUID != string(project.UID) || req.Replacement.ExecutionID != "" {
		return nil, fmt.Errorf("replacement must be authored by the current Project")
	}
	p, err := readReplacementProposal(ctx, repo, req.Replacement, project.Spec.StageLimits)
	if err != nil {
		return nil, err
	}
	if p.Plan == nil || p.Plan.Revision != req.ToRevision || req.ToRevision <= req.From.Revision {
		return nil, fmt.Errorf("replacement must supply the requested new plan revision")
	}
	return p, verifyReplacementLineage(ctx, repo, project, req.Replacement.Commit, p.Plan)
}

func readReplacement(ctx context.Context, repo *gogit.Repository, chain *Ancestry, req *tidev1.StageRescope) (*reviewedReplacement, error) {
	if chain == nil || len(chain.Stages) == 0 {
		return nil, fmt.Errorf("replacement requires a current Stage")
	}
	project := chain.Project
	current := chain.Stages[len(chain.Stages)-1]
	p, err := readReviewedReplacement(ctx, repo, project, req)
	if err != nil {
		return nil, err
	}
	owner := tidev1.ScopeRef{Kind: kindStage, Name: current.Name, UID: string(current.UID)}
	if err := preserveChecks(current.Spec.Plan, p.Plan, req.Reason); err != nil {
		return nil, err
	}
	planning, err := ResolvePrerequisites(owner, p.PlanningPrerequisites, nil, false)
	if err != nil {
		return nil, err
	}
	execution, err := ResolvePrerequisites(owner, p.ExecutionDependencies, nil, true)
	if err != nil {
		return nil, err
	}
	next := current.DeepCopy()
	next.Spec = tidev1.StageSpec{ProjectRef: current.Spec.ProjectRef, ParentRef: current.Spec.ParentRef, ParentAdmission: current.Spec.ParentAdmission,
		Rescope: req, Title: p.Title, Goal: p.Goal, ContextRefs: p.ContextRefs, Policy: p.Policy, Plan: p.Plan, Budget: p.Budget, Concurrency: p.Concurrency}
	if len(planning) > 0 {
		next.Spec.PlanningPrerequisites = planning
	}
	if len(execution) > 0 {
		next.Spec.ExecutionDependencies = execution
	}
	layers := chain.PolicyLayers()
	layers[len(layers)-1].Policy = p.Policy
	proposal, manifest, err := readPlanContent(ctx, repo, project, next, ResolvePolicy(layers...))
	if err != nil {
		return nil, err
	}
	return &reviewedReplacement{spec: &next.Spec, proposal: proposal, manifest: manifest}, nil
}

// A reviewed replacement may pin sibling UIDs assigned after bootstrap.
// The reviewed commit is anchored by the Project branch when that branch
// contains it, otherwise by the Project's retained proposal reference.
// A retained proposal must itself contain the initialized base. Neither
// anchor moves the branch. Initial supplied plans still require the base.
func verifyReplacementLineage(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, commit string, plan *tidev1.StagePlanBinding) error {
	branch, err := projectIntegrationBranch(ctx, repo, project)
	if err != nil {
		return err
	}
	anchor, err := replacementAnchor(ctx, repo, string(project.UID), branch.Hash().String(), commit)
	if err != nil {
		return err
	}
	if anchor == commit {
		if err := requireCommitContains(ctx, repo, commit, project.Status.Git.BaseSHA); err != nil {
			return err
		}
	}
	return verifySuppliedLineage(ctx, repo, string(project.UID), anchor, commit, plan)
}

// replacementAnchor selects the integration tip when it contains the
// replacement, else the replacement itself when the Project retained it under
// a direct reference. The caller decides what that retained commit must contain.
func replacementAnchor(ctx context.Context, repo *gogit.Repository, projectUID, tip, commit string) (string, error) {
	contains, err := commitContains(ctx, repo, tip, commit)
	if err == nil && contains {
		return tip, nil
	}
	if retained, refErr := repo.Storer.Reference(pkggit.RescopeProposalReference(projectUID, commit)); refErr == nil &&
		retained.Type() == plumbing.HashReference && retained.Hash().String() == commit {
		return commit, nil
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("commit %s does not contain required commit %s and no retained rescope proposal names it", tip, commit)
}

// ValidateRescopeUpdate permits either an immutable request or the exact
// replacement after the controller has recorded the settled predecessor.
func ValidateRescopeUpdate(ctx context.Context, reader client.Reader, repo *gogit.Repository, old, next *tidev1.Stage) error {
	// Collapse duplicate ancestry and inventory reads during one webhook
	// admission. A fresh identity fence precedes success, including dry runs.
	_, err := observeCurrentRead(ctx, reader, func(snapshot client.Reader) (bool, error) {
		return true, validateRescopeSnapshot(ctx, snapshot, repo, old, next)
	})
	return err
}

func validateRescopeSnapshot(ctx context.Context, reader client.Reader, repo *gogit.Repository, old, next *tidev1.Stage) error {
	req := next.Spec.Rescope
	if req == nil {
		return fmt.Errorf("cannot withdraw a Stage rescope")
	}
	if !reflect.DeepEqual(old.Spec.Rescope, req) {
		expected := old.Spec.DeepCopy()
		expected.Rescope = req
		if !reflect.DeepEqual(expected, &next.Spec) {
			return fmt.Errorf("rescope cannot also edit the current proposal")
		}
		if _, _, err := RescopeTargets(ctx, reader, old, req); err != nil {
			return err
		}
	} else if !RescopeMatches(old.Status.Rescope, req) || old.Status.Rescope.State != "Superseding" || !RetainedRescope(old) {
		return fmt.Errorf("replacement requires settled rescope evidence")
	}
	if err := VerifyContainingAdmission(ctx, reader, repo, old); err != nil {
		return err
	}
	chain, err := ReadAncestry(ctx, reader, old)
	if err != nil {
		return err
	}
	review, err := readReplacement(ctx, repo, chain, req)
	if err != nil {
		return err
	}
	if reflect.DeepEqual(old.Spec.Rescope, req) && !reflect.DeepEqual(review.spec, &next.Spec) {
		return fmt.Errorf("replacement differs from reviewed proposal")
	}
	return validateReplacementGraph(ctx, reader, chain.Project, old, review)
}

func RetainedRescope(s *tidev1.Stage) bool {
	history := s.Status.Superseded
	if len(history) == 0 || s.Spec.Rescope == nil {
		return false
	}
	prior := history[len(history)-1]
	return reflect.DeepEqual(&prior.Request, s.Spec.Rescope) && prior.Request.From == prior.Admission.Key && prior.Admission.Seal != "" && prior.Admission.AdmittedAt != nil
}

func validateReplacementGraph(ctx context.Context, reader client.Reader, project *tidev1.Project, old *tidev1.Stage, review *reviewedReplacement) error {
	spec := review.spec
	inv, err := ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return err
	}
	var selected *tidev1.Stage
	for i := range inv.Stages {
		member := &inv.Stages[i]
		if member.UID != old.UID {
			continue
		}
		if member.ResourceVersion != old.ResourceVersion || member.Status.AdmittedRevision == nil || member.Status.AdmittedRevision.Key != spec.Rescope.From {
			return fmt.Errorf("rescope lost original admission")
		}
		if !RetainedRescope(member) || !reflect.DeepEqual(spec.Rescope, member.Spec.Rescope) {
			member.Status.Superseded = append(member.Status.Superseded, tidev1.SupersededStageRevision{Request: *spec.Rescope, Admission: *member.Status.AdmittedRevision, Cull: member.Spec.Cull})
		}
		member.Spec = *spec
		selected = member
		// Project a pending revision in memory only. The live revision stays
		// sealed until the controller has settled every outgoing attempt.
		member.Status.AdmittedRevision = nil
		member.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: spec.Plan.Revision, PlanDigest: spec.Plan.Digest}, ChildMode: spec.Plan.ChildMode}
	}
	if selected == nil {
		return fmt.Errorf("rescope Stage disappeared")
	}
	graph, err := inv.CurrentGraph()
	if err != nil {
		return err
	}
	if err := graph.CheckCurrentPins(string(old.UID)); err != nil {
		return err
	}
	children, err := plannerGraphChildren(project, selected, review.proposal, review.manifest)
	if err != nil {
		return err
	}
	if err := inv.checkPlannerGraphBatch(selected, children); err != nil {
		return err
	}
	if len(children) == 0 {
		return inv.validateActiveCapacity(graph)
	}
	return inv.ValidateProposedGraph(children)
}

// CheckCurrentPins distinguishes an observed, withdrawn prerequisite from
// a usable one when checking a new proposal or authorizing work.
func (g *CurrentProjectGraph) CheckCurrentPins(uids ...string) error {
	byUID := make(map[string]*ProjectGraphScope, len(g.Scopes))
	for i := range g.Scopes {
		member := &g.Scopes[i]
		byUID[member.Scope.UID] = member
	}
	for _, uid := range uids {
		owner := byUID[uid]
		if owner == nil {
			return fmt.Errorf("member is outside current topology")
		}
		for _, refs := range [][]tidev1.StagePrerequisite{owner.Planning, owner.Execution} {
			for _, ref := range refs {
				target := byUID[ref.Target.UID]
				if target == nil || target.Scope != ref.Target || !target.answersPin(ref.Revision) {
					return fmt.Errorf("%w: %s requires %s revision %d", ErrPrerequisiteRevisionChanged, owner.Scope.Name, ref.Target.Name, ref.Revision)
				}
			}
		}
	}
	return nil
}

// RescopeTermination selects the outgoing revision for the same membership
// and settlement checks as a cull. The requested mode controls Job deletion.
func RescopeTermination(req *tidev1.StageRescope) *tidev1.StageCull {
	return &tidev1.StageCull{Target: req.From, Reason: req.Reason, RequestedAt: req.RequestedAt}
}
