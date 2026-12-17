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

// Command plandigest prints the plan digest that Stage rescope recomputes for
// a reviewed replacement. It reads one JSON request on stdin, never contacts a
// cluster and grants nothing: admission still verifies every artifact.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
)

// request carries the replaced Stage's ancestry, ending with the replaced
// Stage itself, and the reviewed proposal and children manifest bytes.
type request struct {
	Project   tidev1.Project      `json:"project"`
	Ancestors []tidev1.Stage      `json:"ancestors"`
	Proposal  stage.StageProposal `json:"proposal"`
	Manifest  json.RawMessage     `json:"manifest"`
}

func main() {
	digest, err := run(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "plandigest:", err)
		os.Exit(1)
	}
	fmt.Println(digest)
}

func run(in io.Reader) (string, error) {
	decoder := json.NewDecoder(io.LimitReader(in, 4<<20))
	decoder.DisallowUnknownFields()
	var req request
	if err := decoder.Decode(&req); err != nil {
		return "", err
	}
	return digest(&req)
}

// digest follows readReplacement in internal/stage/rescope.go: the replaced
// Stage's own policy layer becomes the proposal's, and prerequisites resolve
// against the replaced Stage without child bindings.
func digest(req *request) (string, error) {
	if len(req.Ancestors) == 0 || req.Proposal.Plan == nil {
		return "", fmt.Errorf("ancestry and a proposal plan are required")
	}
	chain := stage.Ancestry{Project: &req.Project}
	for i := range req.Ancestors {
		chain.Stages = append(chain.Stages, &req.Ancestors[i])
	}
	current := chain.Stages[len(chain.Stages)-1]
	owner := tidev1.ScopeRef{Kind: "Stage", Name: current.Name, UID: string(current.UID)}
	p := req.Proposal
	planning, err := stage.ResolvePrerequisites(owner, p.PlanningPrerequisites, nil, false)
	if err != nil {
		return "", err
	}
	execution, err := stage.ResolvePrerequisites(owner, p.ExecutionDependencies, nil, true)
	if err != nil {
		return "", err
	}
	next := current.DeepCopy()
	next.Spec = tidev1.StageSpec{
		ProjectRef: current.Spec.ProjectRef, ParentRef: current.Spec.ParentRef, ParentAdmission: current.Spec.ParentAdmission,
		Title: p.Title, Goal: p.Goal, ContextRefs: p.ContextRefs, Policy: p.Policy, Plan: p.Plan,
		Budget: p.Budget, Concurrency: p.Concurrency}
	if len(planning) > 0 {
		next.Spec.PlanningPrerequisites = planning
	}
	if len(execution) > 0 {
		next.Spec.ExecutionDependencies = execution
	}
	layers := chain.PolicyLayers()
	layers[len(layers)-1].Policy = p.Policy
	policy := stage.ResolvePolicy(layers...)
	limits := req.Project.Spec.StageLimits
	switch p.Plan.ChildMode {
	case "tasks":
		accept := func(*stage.TaskProposal) error { return nil }
		manifest, err := stage.DecodeTaskProposalsWithLimits(req.Manifest, limits, accept)
		if err != nil {
			return "", err
		}
		return stage.ManifestPlanDigest(next, manifest, policy)
	case "stages":
		accept := func(*stage.StageProposal) error { return nil }
		manifest, err := stage.DecodeStageProposalsWithLimits(req.Manifest, limits, accept)
		if err != nil {
			return "", err
		}
		return stage.ManifestPlanDigest(next, manifest, policy)
	default:
		return "", fmt.Errorf("unknown child mode %q", p.Plan.ChildMode)
	}
}
