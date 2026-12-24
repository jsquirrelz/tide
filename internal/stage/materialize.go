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
	"fmt"

	"github.com/jsquirrelz/tide/pkg/dag"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PendingChildProposal joins a built dependency-free object with authored
// references. The complete immutable manifest, not a live child list, supplies it.
type PendingChildProposal struct {
	Pending             client.Object
	Planning, Execution []ProposalPrerequisite
}

// PendingBatchMaterializer executes the recoverable child-write protocol.
// Both validators are mandatory read-only admission checks under the same
// Project serialization used by Store.CheckPending. ValidateProposal checks the
// entire manifest, policy, capabilities, limits and Project graphs before any
// write. ValidateResolved repeats graph/reference checks with actual child UIDs.
// Neither callback may publish a seal. The caller owns final fenced admission.
type PendingBatchMaterializer struct {
	Store            PendingChildStore
	ValidateProposal func(context.Context, []PendingChildProposal) error
	ValidateResolved func(context.Context, []PendingChildIntent) error
}

// Materialize creates all children, resolves all references, validates the full
// resolved batch, finalizes dependencies, and verifies every child. Any error
// returns no read set. Committed writes remain pending and are recovered by an
// explicit retry from the same manifest; they cannot authorize dispatch.
func (m PendingBatchMaterializer) Materialize(ctx context.Context, proposals []PendingChildProposal) ([]VerifiedPendingChild, error) {
	if m.ValidateProposal == nil || m.ValidateResolved == nil {
		return nil, fmt.Errorf("complete proposal and resolved admission validators are required")
	}
	if err := preflightPendingProposals(proposals); err != nil {
		return nil, err
	}
	if err := m.ValidateProposal(ctx, proposals); err != nil {
		return nil, fmt.Errorf("validate proposed admission: %w", err)
	}
	intents := make([]PendingChildIntent, len(proposals))
	bindings := make([]ChildBinding, len(proposals))
	for i, proposal := range proposals {
		observed, err := m.Store.Ensure(ctx, proposal.Pending)
		if err != nil {
			return nil, err
		}
		intents[i] = PendingChildIntent{Pending: proposal.Pending, UID: observed.GetUID()}
		_, bindings[i] = pendingIntentIdentity(intents[i])
	}
	for i, proposal := range proposals {
		var err error
		intents[i].Planning, err = ResolvePrerequisites(bindings[i].Scope, proposal.Planning, bindings, false)
		if err != nil {
			return nil, err
		}
		intents[i].Execution, err = ResolvePrerequisites(bindings[i].Scope, proposal.Execution, bindings, true)
		if err != nil {
			return nil, err
		}
	}
	if _, err := preparePendingBatch(intents); err != nil {
		return nil, err
	}
	if err := m.ValidateResolved(ctx, intents); err != nil {
		return nil, fmt.Errorf("validate resolved admission: %w", err)
	}
	for _, intent := range intents {
		if _, err := m.Store.FinalizeDependencies(ctx, intent.Pending, intent.UID, intent.Planning, intent.Execution); err != nil {
			return nil, err
		}
	}
	return m.Store.VerifyPendingBatch(ctx, intents)
}

// Every preflight fault lies in the authored batch itself.
func preflightPendingProposals(proposals []PendingChildProposal) error {
	return manifestInvalid(preflightProposalBatch(proposals))
}

func preflightProposalBatch(proposals []PendingChildProposal) error {
	if len(proposals) == 0 || len(proposals) > 16 {
		return fmt.Errorf("materialization requires 1 through 16 children; empty outcomes require no-work admission")
	}
	keys := make([]string, 0, len(proposals))
	seenKeys := make(map[string]bool, len(proposals))
	seenNames := make(map[string]bool, len(proposals))
	var identity pendingBatchIdentity
	for i, proposal := range proposals {
		if err := validatePendingChild(proposal.Pending); err != nil {
			return err
		}
		current, binding := pendingIntentIdentity(PendingChildIntent{Pending: proposal.Pending})
		if i == 0 {
			identity = current
		} else if current != identity {
			return fmt.Errorf("proposals do not belong to one parent revision and child mode")
		}
		if !boundedText(binding.ChildKey, 64) || seenKeys[binding.ChildKey] || seenNames[binding.Scope.Name] {
			return fmt.Errorf("invalid or duplicate proposal child identity")
		}
		if current.Kind == kindTask && len(proposal.Planning) != 0 {
			return fmt.Errorf("task cannot declare Stage planning prerequisites")
		}
		seenKeys[binding.ChildKey], seenNames[binding.Scope.Name] = true, true
		keys = append(keys, binding.ChildKey)
	}
	for _, execution := range []bool{false, true} {
		edges := make([]dag.Edge, 0)
		for i, proposal := range proposals {
			refs := proposal.Planning
			if execution {
				refs = proposal.Execution
			}
			if err := validateProposalPrerequisites(refs, execution); err != nil {
				return err
			}
			for _, ref := range refs {
				if ref.ChildKey == "" {
					continue
				}
				if !seenKeys[ref.ChildKey] {
					return fmt.Errorf("unresolved manifest child key %q", ref.ChildKey)
				}
				// Name the refusals the resolved graph names, before a self
				// edge collapses into a generic cycle.
				if ref.ChildKey == keys[i] {
					return fmt.Errorf("child cannot depend on itself")
				}
				edges = append(edges, dag.Edge{From: ref.ChildKey, To: keys[i]})
			}
		}
		if _, err := dag.ComputeWaves(keys, edges); err != nil {
			return fmt.Errorf("project dependency barrier cycle: %w", err)
		}
	}
	return nil
}
