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

// Package stage implements depth-independent Stage policy and admission rules.
package stage

import (
	"time"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

// PolicySource identifies an authored scope or the installation/builtin fallback.
// Scope sources carry immutable UID identity; names are display provenance only.
type PolicySource struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	UID  string `json:"uid,omitempty"`
}

// PolicyLayer is supplied in precedence order after authoritative ancestry validation.
// Installation fallbacks precede Project defaults, outer Stages, then the local Stage.
type PolicyLayer struct {
	Source PolicySource
	Policy *tidev1alpha3.StagePolicy
}

// ResolvedPolicy owns its values and their leaf-level provenance. No returned slices
// or pointers alias authored input. Missing optional values have no Sources entry.
type ResolvedPolicy struct {
	Policy  *tidev1alpha3.StagePolicy `json:"policy"`
	Sources map[string]PolicySource   `json:"sources"`
}

// VerificationAttempts includes the initial evaluation plus additional quality repairs.
// Disabling verification does not turn required acceptance evidence into success.
func (r ResolvedPolicy) VerificationAttempts() int32 {
	if r.Policy == nil || r.Policy.Verification == nil {
		return 1
	}
	return 1 + ptr.Deref(r.Policy.Verification.MaxRepairAttempts, 0)
}

// ResolvePolicy merges authored leaves without inferring behavior from Stage depth.
// Arrays replace as a whole. Explicit false/zero/empty values override their parents.
// It resolves behavior only: ancestor budgets/holds/concurrency remain independent
// constraints, and callers must validate capabilities and acceptance before admission.
func ResolvePolicy(layers ...PolicyLayer) ResolvedPolicy {
	out := ResolvedPolicy{Policy: &tidev1alpha3.StagePolicy{
		Planning: &tidev1alpha3.StagePlanningPolicy{}, Approval: &tidev1alpha3.StageApprovalPolicy{},
		Verification: &tidev1alpha3.StageVerificationPolicy{}, Integration: &tidev1alpha3.StageIntegrationPolicy{},
		Failure: &tidev1alpha3.StageFailurePolicy{},
	}, Sources: map[string]PolicySource{}}
	defaults := &tidev1alpha3.StagePolicy{
		Planning:     &tidev1alpha3.StagePlanningPolicy{Enabled: new(true), Strategy: new("single")},
		Approval:     &tidev1alpha3.StageApprovalPolicy{Mode: new("automatic")},
		Verification: &tidev1alpha3.StageVerificationPolicy{Enabled: new(true), Commands: new([]string{}), RequiredArtifacts: new([]string{}), MaxRepairAttempts: new(int32(0)), MaxDuration: &metav1.Duration{Duration: time.Hour}, OnExhaustion: new("escalate")},
		Integration:  &tidev1alpha3.StageIntegrationPolicy{Enabled: new(true), MaxInfrastructureAttempts: new(int32(3))},
		Failure:      &tidev1alpha3.StageFailurePolicy{Profile: new("strict")},
	}
	applyPolicy(&out, PolicyLayer{Source: PolicySource{Kind: "builtin"}, Policy: defaults})
	for _, layer := range layers {
		applyPolicy(&out, layer)
	}
	out.Policy = out.Policy.DeepCopy()
	return out
}

func override[T any](out *ResolvedPolicy, target **T, value *T, path string, source PolicySource) {
	if value != nil {
		*target = value
		out.Sources[path] = source
	}
}

func applyPolicy(out *ResolvedPolicy, layer PolicyLayer) {
	if layer.Policy == nil {
		return
	}
	if p := layer.Policy.Planning; p != nil {
		applyPlanning(out, p, layer.Source)
	}
	if p := layer.Policy.Approval; p != nil {
		override(out, &out.Policy.Approval.Mode, p.Mode, "approval.mode", layer.Source)
	}
	if p := layer.Policy.Verification; p != nil {
		applyVerification(out, p, layer.Source)
	}
	if p := layer.Policy.Integration; p != nil {
		applyIntegration(out, p, layer.Source)
	}
	if p := layer.Policy.Failure; p != nil {
		override(out, &out.Policy.Failure.Profile, p.Profile, "failure.profile", layer.Source)
	}
}

func applyPlanning(out *ResolvedPolicy, p *tidev1alpha3.StagePlanningPolicy, source PolicySource) {
	target := out.Policy.Planning
	override(out, &target.Enabled, p.Enabled, "planning.enabled", source)
	override(out, &target.Strategy, p.Strategy, "planning.strategy", source)
	override(out, &target.Candidates, p.Candidates, "planning.candidates", source)
	override(out, &target.Prompt, p.Prompt, "planning.prompt", source)
}

func applyVerification(out *ResolvedPolicy, p *tidev1alpha3.StageVerificationPolicy, source PolicySource) {
	target := out.Policy.Verification
	override(out, &target.Enabled, p.Enabled, "verification.enabled", source)
	override(out, &target.GateCommand, p.GateCommand, "verification.gateCommand", source)
	override(out, &target.Commands, p.Commands, "verification.commands", source)
	override(out, &target.RequiredArtifacts, p.RequiredArtifacts, "verification.requiredArtifacts", source)
	override(out, &target.MaxRepairAttempts, p.MaxRepairAttempts, "verification.maxRepairAttempts", source)
	override(out, &target.MaxDuration, p.MaxDuration, "verification.maxDuration", source)
	override(out, &target.BudgetCents, p.BudgetCents, "verification.budgetCents", source)
	override(out, &target.OnExhaustion, p.OnExhaustion, "verification.onExhaustion", source)
}

func applyIntegration(out *ResolvedPolicy, p *tidev1alpha3.StageIntegrationPolicy, source PolicySource) {
	target := out.Policy.Integration
	override(out, &target.Enabled, p.Enabled, "integration.enabled", source)
	override(out, &target.GateCommand, p.GateCommand, "integration.gateCommand", source)
	override(out, &target.MaxInfrastructureAttempts, p.MaxInfrastructureAttempts, "integration.maxInfrastructureAttempts", source)
}

// UsesPlanningRound reports whether publication must prove candidate selection.
func (p ResolvedPolicy) UsesPlanningRound() bool {
	if p.Policy == nil || p.Policy.Planning == nil || p.Policy.Planning.Strategy == nil {
		return false
	}
	strategy := *p.Policy.Planning.Strategy
	return strategy == "generateAndFilter" || strategy == "tournament"
}
