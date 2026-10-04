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

// budget.go — `tide budget set|unset|move` cobra command + testable seams
// (Phase 62 OVR-03). Envelopes are Milestone/Phase-only spec fields
// (api/v1alpha3.BudgetEnvelope) — `move` is the one verb in this phase that
// must fail SAFE: D-62-09c locks the ordering as validate, then shrink
// --from, then grow --to, so a crash between the two patches leaves total
// allocation strictly SMALLER, never larger.
package main

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
)

// budgetEnvelopeKinds is the D-09/OVR-03 allow-list: envelopes exist only on
// Milestone and Phase (Plan/Task excluded — BudgetEnvelope is not defined on
// those specs).
var budgetEnvelopeKinds = []string{"milestone", "phase"}

// budgetEnvelopeOf extracts the level-specific Spec.Budget field.
func budgetEnvelopeOf(obj client.Object) (*tidev1alpha3.BudgetEnvelope, error) {
	switch v := obj.(type) {
	case *tidev1alpha3.Milestone:
		return v.Spec.Budget, nil
	case *tidev1alpha3.Phase:
		return v.Spec.Budget, nil
	default:
		return nil, fmt.Errorf("tide: budget envelopes are Milestone/Phase only (got %T)", obj)
	}
}

// setBudgetEnvelope assigns env (nil to unset) to the level-specific
// Spec.Budget field.
func setBudgetEnvelope(obj client.Object, env *tidev1alpha3.BudgetEnvelope) error {
	switch v := obj.(type) {
	case *tidev1alpha3.Milestone:
		v.Spec.Budget = env
	case *tidev1alpha3.Phase:
		v.Spec.Budget = env
	default:
		return fmt.Errorf("tide: cannot set a budget envelope on object of type %T", obj)
	}
	return nil
}

// usdString renders cents as a USD string for display — the wire value stays
// cents everywhere else (BudgetEnvelope.AllocatedCents' own convention).
func usdString(cents int64) string {
	return fmt.Sprintf("$%.2f", float64(cents)/100.0)
}

// budgetSetRun is the testable seam for `tide budget set`.
func budgetSetRun(ctx context.Context, c client.Client, ns, target string, amountCents int64, out io.Writer) error {
	if amountCents < 0 {
		return fmt.Errorf("tide: budget set: --amount must be >= 0; got %d", amountCents)
	}
	kn, err := ParseKindName(target, budgetEnvelopeKinds...)
	if err != nil {
		return err
	}
	obj, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return err
	}
	original := obj.DeepCopyObject().(client.Object) //nolint:forcetypeassert // Milestone/Phase implement client.Object
	if err := setBudgetEnvelope(obj, &tidev1alpha3.BudgetEnvelope{AllocatedCents: amountCents}); err != nil {
		return err
	}
	if err := c.Patch(ctx, obj, client.MergeFrom(original)); err != nil {
		return fmt.Errorf("tide: budget set %s/%s: %w", kn.Kind, kn.Name, err)
	}
	fmt.Fprintf(out, "tide: %s/%s envelope set to %s\n", kn.Kind, kn.Name, usdString(amountCents))
	return nil
}

// budgetUnsetRun is the testable seam for `tide budget unset`.
func budgetUnsetRun(ctx context.Context, c client.Client, ns, target string, out io.Writer) error {
	kn, err := ParseKindName(target, budgetEnvelopeKinds...)
	if err != nil {
		return err
	}
	obj, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return err
	}
	original := obj.DeepCopyObject().(client.Object) //nolint:forcetypeassert // Milestone/Phase implement client.Object
	if err := setBudgetEnvelope(obj, nil); err != nil {
		return err
	}
	if err := c.Patch(ctx, obj, client.MergeFrom(original)); err != nil {
		return fmt.Errorf("tide: budget unset %s/%s: %w", kn.Kind, kn.Name, err)
	}
	fmt.Fprintf(out, "tide: %s/%s envelope removed — draws from the nearest ancestor's residual\n", kn.Kind, kn.Name)
	return nil
}

// budgetMoveRun is the testable seam for `tide budget move`. D-62-09c: two
// ordered patches, never a client-side transaction. Rejects a same-target
// move, validates from.allocatedCents - committed >= amount FIRST (zero
// patches on failure), then shrinks --from, then — only on that patch's
// success — re-reads and grows --to. A crash between the two patches leaves
// total allocation strictly SMALLER; the CLI reports exactly which patch
// landed and the command to finish by hand.
//
// WR-07 hardening, all three in service of the same "can only
// under-allocate" contract: the same-target guard (a move to itself minted
// allocation from a stale snapshot), the re-Get before the grow (the
// validation-time snapshot predates the shrink), and optimistic-locked
// patches on both writes (absolute-value writes from pre-read snapshots
// otherwise clobber a concurrent envelope write — a lost update on money).
func budgetMoveRun(
	ctx context.Context, c client.Client, ns, fromTarget, toTarget string, amountCents int64, out io.Writer,
) error {
	if amountCents <= 0 {
		return fmt.Errorf("tide: budget move: --amount must be > 0; got %d", amountCents)
	}
	fromKN, err := ParseKindName(fromTarget, budgetEnvelopeKinds...)
	if err != nil {
		return fmt.Errorf("tide: budget move: --from: %w", err)
	}
	toKN, err := ParseKindName(toTarget, budgetEnvelopeKinds...)
	if err != nil {
		return fmt.Errorf("tide: budget move: --to: %w", err)
	}
	// WR-07: a same-target move MINTS allocation. Without this guard it
	// passed validation, shrank the envelope to alloc-N, then grew from the
	// STALE pre-shrink snapshot to alloc+N — the operator's envelope netted
	// +N with zero validation, the exact opposite of this command's
	// "can only under-allocate" fail-safe contract.
	if fromKN.Kind == toKN.Kind && fromKN.Name == toKN.Name {
		return fmt.Errorf(
			"tide: budget move: --from and --to name the same envelope (%s/%s); moving allocation "+
				"to itself would mint %s out of thin air — use `tide budget set %s/%s --amount <cents>` instead",
			fromKN.Kind, fromKN.Name, usdString(amountCents), fromKN.Kind, fromKN.Name)
	}

	fromObj, err := GetNode(ctx, c, ns, fromKN)
	if err != nil {
		return err
	}
	// --to is resolved HERE only to prove it exists before any patch (the
	// zero-patches-on-failed-validation contract). Its VALUE is deliberately
	// discarded: the grow below re-Gets it after the shrink lands, since this
	// snapshot predates the shrink and any other write since (WR-07).
	if _, err := GetNode(ctx, c, ns, toKN); err != nil {
		return err
	}

	fromEnv, err := budgetEnvelopeOf(fromObj)
	if err != nil {
		return err
	}
	if fromEnv == nil {
		return fmt.Errorf("tide: budget move: %s/%s has no envelope to move allocation from", fromKN.Kind, fromKN.Name)
	}

	// Validation FIRST — D-12b: envelopes are independent ceilings, so this
	// checks ONLY the source's own remaining headroom (settled + reserved
	// against the source's own allocation), never a cross-object sum. The
	// out-of-process read (D-62-09/D-62-07e): SubtreeSettledCents +
	// SubtreeReservedFromJobs, not the manager's in-process ReservationStore.
	uids, err := budget.ExecutorTaskUIDs(ctx, c, ns, fromKN.Kind, fromKN.Name)
	if err != nil {
		return fmt.Errorf("tide: budget move: compute committed spend: %w", err)
	}
	settled, err := budget.ExecutorSubtreeSettledCents(ctx, c, ns, fromKN.Kind, fromKN.Name)
	if err != nil {
		return fmt.Errorf("tide: budget move: compute committed spend: %w", err)
	}
	reserved, err := budget.ExecutorSubtreeReservedFromJobs(ctx, c, ns, uids)
	if err != nil {
		return fmt.Errorf("tide: budget move: compute committed spend: %w", err)
	}
	committed := settled + reserved
	remaining := fromEnv.AllocatedCents - committed
	if remaining < amountCents {
		return fmt.Errorf(
			"tide: budget move: %s/%s has only %s remaining (%s allocated - %s committed), cannot move %s",
			fromKN.Kind, fromKN.Name, usdString(remaining),
			usdString(fromEnv.AllocatedCents), usdString(committed), usdString(amountCents),
		)
	}

	// Shrink --from FIRST. Optimistic-locked (WR-07): both patches are
	// absolute-value writes computed from a pre-read snapshot, so a
	// concurrent envelope write (another `move`, a cull refund's ancestor
	// credit) landing in the read-to-patch window would otherwise be silently
	// overwritten — a lost update on money. A Conflict surfaces to the
	// operator instead, and the grow never runs on a shrink that did not land.
	//nolint:forcetypeassert // Milestone/Phase implement client.Object
	fromOriginal := fromObj.DeepCopyObject().(client.Object)
	newFromAmount := fromEnv.AllocatedCents - amountCents
	if err := setBudgetEnvelope(fromObj, &tidev1alpha3.BudgetEnvelope{AllocatedCents: newFromAmount}); err != nil {
		return err
	}
	fromPatch := client.MergeFromWithOptions(fromOriginal, client.MergeFromWithOptimisticLock{})
	if err := c.Patch(ctx, fromObj, fromPatch); err != nil {
		return fmt.Errorf("tide: budget move: shrink %s/%s: %w — nothing moved", fromKN.Kind, fromKN.Name, err)
	}

	// Grow --to ONLY after the shrink lands, and re-Get it first (WR-07): the
	// snapshot taken during validation predates the shrink, and any other
	// write that landed since would be clobbered by an absolute-value patch
	// computed from it.
	toObj, err := GetNode(ctx, c, ns, toKN)
	if err != nil {
		return fmt.Errorf(
			"tide: budget move: %s/%s was shrunk by %s (now %s) but re-reading %s/%s failed: %w — "+
				"total allocation is now SMALLER; finish by hand with: tide budget set %s/%s --amount <current + %d>",
			fromKN.Kind, fromKN.Name, usdString(amountCents), usdString(newFromAmount), toKN.Kind, toKN.Name, err,
			toKN.Kind, toKN.Name, amountCents,
		)
	}
	toEnv, err := budgetEnvelopeOf(toObj)
	if err != nil {
		return err
	}
	toBase := int64(0)
	if toEnv != nil {
		toBase = toEnv.AllocatedCents
	}
	//nolint:forcetypeassert // Milestone/Phase implement client.Object
	toOriginal := toObj.DeepCopyObject().(client.Object)
	newToAmount := toBase + amountCents
	if err := setBudgetEnvelope(toObj, &tidev1alpha3.BudgetEnvelope{AllocatedCents: newToAmount}); err != nil {
		return err
	}
	toPatch := client.MergeFromWithOptions(toOriginal, client.MergeFromWithOptimisticLock{})
	if err := c.Patch(ctx, toObj, toPatch); err != nil {
		return fmt.Errorf(
			"tide: budget move: %s/%s was shrunk by %s (now %s) but growing %s/%s failed: %v — "+
				"total allocation is now SMALLER; finish by hand with: tide budget set %s/%s --amount %d",
			fromKN.Kind, fromKN.Name, usdString(amountCents), usdString(newFromAmount), toKN.Kind, toKN.Name, err,
			toKN.Kind, toKN.Name, newToAmount,
		)
	}

	fmt.Fprintf(out, "tide: moved %s from %s/%s (now %s) to %s/%s (now %s)\n",
		usdString(amountCents), fromKN.Kind, fromKN.Name, usdString(newFromAmount),
		toKN.Kind, toKN.Name, usdString(newToAmount))
	return nil
}

// newBudgetCmd constructs the parent cobra command for `tide budget`,
// carrying the set/unset/move subcommands as one registered verb.
func newBudgetCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "budget",
		Short: "Manage Milestone/Phase spend envelopes",
		Long: "tide budget sets/unsets a per-Milestone/Phase spend ceiling, or moves\n" +
			"allocation between two envelopes. Envelopes are independent ceilings\n" +
			"(D-12b) — overcommit against a parent/project cap is allowed; every\n" +
			"dispatch checks the full ancestor chain and the tightest cap binds.",
	}
	c.AddCommand(newBudgetSetCmd())
	c.AddCommand(newBudgetUnsetCmd())
	c.AddCommand(newBudgetMoveCmd())
	return c
}

func newBudgetSetCmd() *cobra.Command {
	var amount int64
	c := &cobra.Command{
		Use:   "set <kind>/<name>",
		Short: "Set a Milestone/Phase's spend ceiling (in cents)",
		Long: "tide budget set <kind>/<name> --amount <cents> sets spec.budget.allocatedCents,\n" +
			"creating the envelope when absent. --amount 0 is accepted and means a zero\n" +
			"ceiling (parks the subtree), not \"unset\" — use `tide budget unset` for that.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := K8sClient()
			if err != nil {
				return err
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			if ns == "" {
				ns = "default"
			}
			return budgetSetRun(cmd.Context(), c, ns, args[0], amount, cmd.OutOrStdout())
		},
	}
	c.Flags().Int64Var(&amount, "amount", 0, "New allocated ceiling in USD cents (required; 0 is a valid zero ceiling)")
	if err := c.MarkFlagRequired("amount"); err != nil {
		panic(err)
	}
	return c
}

func newBudgetUnsetCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "unset <kind>/<name>",
		Short: "Remove a Milestone/Phase's spend ceiling",
		Long:  "tide budget unset <kind>/<name> removes spec.budget entirely, restoring draw-from-ancestor behavior.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := K8sClient()
			if err != nil {
				return err
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			if ns == "" {
				ns = "default"
			}
			return budgetUnsetRun(cmd.Context(), c, ns, args[0], cmd.OutOrStdout())
		},
	}
	return c
}

func newBudgetMoveCmd() *cobra.Command {
	var from, to string
	var amount int64
	c := &cobra.Command{
		Use:   "move",
		Short: "Move allocation from one envelope to another (fail-safe: can only under-allocate)",
		Long: "tide budget move --from <kind>/<name> --to <kind>/<name> --amount <cents>\n" +
			"validates that --from has enough remaining headroom, then shrinks --from,\n" +
			"then grows --to. A crash between the two patches leaves total allocation\n" +
			"SMALLER, never larger — the command reports exactly what landed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := K8sClient()
			if err != nil {
				return err
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			if ns == "" {
				ns = "default"
			}
			return budgetMoveRun(cmd.Context(), c, ns, from, to, amount, cmd.OutOrStdout())
		},
	}
	c.Flags().StringVar(&from, "from", "", "Source <kind>/<name> (required)")
	c.Flags().StringVar(&to, "to", "", "Destination <kind>/<name> (required)")
	c.Flags().Int64Var(&amount, "amount", 0, "Cents to move (required, > 0)")
	for _, name := range []string{"from", "to", "amount"} {
		if err := c.MarkFlagRequired(name); err != nil {
			panic(err)
		}
	}
	return c
}
