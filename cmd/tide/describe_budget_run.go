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
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
)

// budgetPayload is the -o json shape for `tide describe-budget`. Becomes a
// public CLI contract — script-friendly keys, lowerCamelCase per JSON norms.
type budgetPayload struct {
	Project           string  `json:"project"`
	CapCents          int64   `json:"capCents"`
	CurrentSpendCents int64   `json:"currentSpendCents"`
	TokensSpent       int64   `json:"tokensSpent"`
	WindowStart       string  `json:"windowStart,omitempty"`
	WithinBudget      bool    `json:"withinBudget"`
	UtilizationPct    float64 `json:"utilizationPct"`
}

// describeBudgetRun is the testable seam — fetches Project + renders.
//
// Output formats follow D-C4: "human" (default) is a 6-line block matching
// the dashboard's left-pane budget-row grammar; "json" emits budgetPayload.
//
// T-04-C3 mitigation: this renderer reads ONLY Status.Budget + Spec.Budget
// fields. It never touches Spec.SecretRefs, ProviderSecretRef, or any
// kubeconfig-derived token; the threat-model assertion is by-construction.
func describeBudgetRun(ctx context.Context, c client.Client, ns, name, format string, out io.Writer) error {
	var p tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, &p); err != nil {
		return fmt.Errorf("get project %s/%s: %w", ns, name, err)
	}

	cap := p.Spec.Budget.AbsoluteCapCents
	spend := p.Status.Budget.CostSpentCents
	tokens := p.Status.Budget.TokensSpent

	// "Within budget" = spend <= cap. Zero cap means "uncapped" — always
	// within budget; render util as 0% to avoid divide-by-zero.
	within := true
	if cap > 0 {
		within = spend <= cap
	}
	util := 0.0
	if cap > 0 {
		util = (float64(spend) / float64(cap)) * 100.0
	}

	windowStart := ""
	if p.Status.Budget.WindowStart != nil {
		windowStart = p.Status.Budget.WindowStart.UTC().Format("2006-01-02T15:04:05Z")
	}

	if format == "json" {
		payload := budgetPayload{
			Project:           name,
			CapCents:          cap,
			CurrentSpendCents: spend,
			TokensSpent:       tokens,
			WindowStart:       windowStart,
			WithinBudget:      within,
			UtilizationPct:    util,
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	// Human form — six readable lines plus a status marker. Uses USD-cents
	// rendering since BudgetConfig.AbsoluteCapCents is the canonical unit
	// per api/v1alpha3/project_types.go.
	status := "within budget"
	if !within {
		status = "OVER BUDGET"
	}

	fmt.Fprintf(out, "Project: %s\n", name)
	fmt.Fprintf(out, "Absolute cap:    $%.2f (%d cents)\n", float64(cap)/100.0, cap)
	fmt.Fprintf(out, "Current spend:   $%.2f (%d cents)\n", float64(spend)/100.0, spend)
	fmt.Fprintf(out, "Tokens spent:    %d\n", tokens)
	if windowStart != "" {
		fmt.Fprintf(out, "Window start:    %s\n", windowStart)
	}
	fmt.Fprintf(out, "Utilization:     %.1f%%\n", util)
	fmt.Fprintf(out, "Status:          %s\n", status)

	// Phase 62 OVR-03: per-node envelope section, additive only — the project
	// block above is byte-identical to the pre-Phase-62 output.
	return renderEnvelopeSection(ctx, c, ns, name, out)
}

// renderEnvelopeSection prints every Milestone/Phase carrying a set
// spec.budget envelope (allocated/settled/reserved in USD), and a
// "drawing from ancestor" line for nodes without one — the ancestor-residual
// view the dashboard gauge deliberately omits (62-UI-SPEC auto-resolution 7).
// A project with zero per-node envelopes prints one explanatory line instead.
func renderEnvelopeSection(ctx context.Context, c client.Client, ns, projectName string, out io.Writer) error {
	var msList tidev1alpha3.MilestoneList
	if err := c.List(ctx, &msList, client.InNamespace(ns)); err != nil {
		return fmt.Errorf("list milestones: %w", err)
	}
	var phList tidev1alpha3.PhaseList
	if err := c.List(ctx, &phList, client.InNamespace(ns)); err != nil {
		return fmt.Errorf("list phases: %w", err)
	}

	var milestones []tidev1alpha3.Milestone
	for i := range msList.Items {
		m := &msList.Items[i]
		if m.Labels[owner.LabelProject] == projectName {
			milestones = append(milestones, *m)
		}
	}
	var phases []tidev1alpha3.Phase
	for i := range phList.Items {
		p := &phList.Items[i]
		if p.Labels[owner.LabelProject] == projectName {
			phases = append(phases, *p)
		}
	}

	anyEnvelope := false
	for _, m := range milestones {
		if m.Spec.Budget != nil {
			anyEnvelope = true
			break
		}
	}
	if !anyEnvelope {
		for _, p := range phases {
			if p.Spec.Budget != nil {
				anyEnvelope = true
				break
			}
		}
	}
	if !anyEnvelope {
		fmt.Fprintln(out, "\nNo per-node (Milestone/Phase) budget envelopes are set.")
		return nil
	}

	sort.Slice(milestones, func(i, j int) bool { return milestones[i].Name < milestones[j].Name })
	sort.Slice(phases, func(i, j int) bool { return phases[i].Name < phases[j].Name })

	milestoneByName := make(map[string]*tidev1alpha3.Milestone, len(milestones))
	for i := range milestones {
		milestoneByName[milestones[i].Name] = &milestones[i]
	}

	fmt.Fprintln(out, "\nPer-node envelopes:")
	for _, m := range milestones {
		err := renderEnvelopeRow(ctx, c, ns, "milestone", m.Name, m.Spec.Budget, m.Status.Conditions, "the project cap", out)
		if err != nil {
			return err
		}
	}
	for _, p := range phases {
		ancestorLabel := "the project cap"
		if ms, ok := milestoneByName[p.Spec.MilestoneRef]; ok && ms.Spec.Budget != nil {
			ancestorLabel = fmt.Sprintf("milestone/%s", ms.Name)
		}
		err := renderEnvelopeRow(ctx, c, ns, "phase", p.Name, p.Spec.Budget, p.Status.Conditions, ancestorLabel, out)
		if err != nil {
			return err
		}
	}
	return nil
}

// renderEnvelopeRow prints one node's envelope line, or a "drawing from
// ancestor" line when the node has no envelope of its own. Settled/reserved
// are derived at read time via the out-of-process budget package functions
// (D-62-07e) — never cached.
func renderEnvelopeRow(
	ctx context.Context, c client.Client, ns, kind, name string, env *tidev1alpha3.BudgetEnvelope,
	conditions []metav1.Condition, ancestorLabel string, out io.Writer,
) error {
	if env == nil {
		fmt.Fprintf(out, "  %s/%s: no envelope — drawing from %s\n", kind, name, ancestorLabel)
		return nil
	}

	settled, err := budget.ExecutorSubtreeSettledCents(ctx, c, ns, kind, name)
	if err != nil {
		return fmt.Errorf("compute settled spend for %s/%s: %w", kind, name, err)
	}
	uids, err := budget.ExecutorTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return fmt.Errorf("compute descendant tasks for %s/%s: %w", kind, name, err)
	}
	reserved, err := budget.ExecutorSubtreeReservedFromJobs(ctx, c, ns, uids)
	if err != nil {
		return fmt.Errorf("compute reserved spend for %s/%s: %w", kind, name, err)
	}

	fmt.Fprintf(out, "  %s/%s: allocated %s, settled %s, reserved %s\n",
		kind, name, usdString(env.AllocatedCents), usdString(settled), usdString(reserved))

	cond := meta.FindStatusCondition(conditions, tidev1alpha3.ConditionBudgetExhausted)
	if cond != nil && cond.Status == metav1.ConditionTrue {
		fmt.Fprintf(out, "    BUDGET EXHAUSTED — resume with: tide resume %s/%s\n", kind, name)
	}
	return nil
}
