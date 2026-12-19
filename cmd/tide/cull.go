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

// cull.go — `tide cull <kind>/<name>` cobra command + testable seam
// (Phase 62 OVR-01). The most destructive verb TIDE ships: it kills
// in-flight pods and marks a subtree irreversibly terminal (D-06), so its
// guard rails — the force gate and the pre-mutation blast-radius preview —
// are this file's real content, mirroring cancel.go's --force/--dry-run
// precedent.
//
// D-62-06b: the preview computed here is a CONSERVATIVE approximation. It
// unions the target's ownership subtree (MilestoneRef/PhaseRef/PlanRef) with
// every node whose declared spec.dependsOn transitively reaches the target
// (the pkg/dag forward-reachability walk over literal CR names). The controller's real
// cascade additionally resolves coarse-scope dependsOn refs through
// buildGlobalEdges' Task-level closure (internal/controller, unexported) —
// reproducing that client-side would be a second implementation of a walk
// the codebase already defensively documents against duplicating. So the
// preview says plainly where it may undercount; the post-patch echo (Task 3)
// reports the controller's authoritative result instead.
package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/dag"
)

// cullableKinds is the D-07 allow-list: all four child levels are cullable.
// Project is deliberately excluded — project-level cull stays `tide cancel`.
var cullableKinds = []string{"milestone", "phase", "plan", "task"}

// cullRun is the testable seam for `tide cull`. Resolves the target,
// short-circuits on an already-culled node, computes and prints the
// conservative blast-radius preview, then gates the mutating path behind
// --force (refusing with an error that names the cull's consequences) unless
// --dry-run was requested, in which case it never mutates regardless of
// --force.
func cullRun(
	ctx context.Context, c client.Client, ns, target string, force, dryRun bool, reason string, wait time.Duration,
	out, errOut io.Writer,
) error {
	kn, err := ParseKindName(target, cullableKinds...)
	if err != nil {
		return err
	}

	obj, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return err
	}

	if m := cullMarkerOf(obj); m != nil {
		fmt.Fprintf(out, "tide: %s/%s is already culled (reason: %q, requested %s) — nothing to do\n",
			kn.Kind, kn.Name, m.Reason, m.RequestedAt.Format("2006-01-02T15:04:05Z"))
		return nil
	}

	scope, err := computeCullPreview(ctx, c, ns, obj, kn)
	if err != nil {
		return err
	}
	printCullPreview(out, kn, scope)

	if dryRun {
		return nil
	}

	if !force {
		return fmt.Errorf(
			"tide: cull is irreversible — pass --force to confirm: transitive dependents will be " +
				"marked terminal, in-flight pods under this subtree will be killed, and unspent " +
				"budget will be refunded to the parent envelope",
		)
	}

	return applyCull(ctx, c, ns, obj, kn, reason, wait, out, errOut)
}

// cullMarkerOf extracts the level-specific Spec.Culled field, or nil when
// unset. Task has no Rescope/Budget fields but does carry Culled (D-07).
func cullMarkerOf(obj client.Object) *tidev1alpha3.CullMarker {
	switch v := obj.(type) {
	case *tidev1alpha3.Milestone:
		return v.Spec.Culled
	case *tidev1alpha3.Phase:
		return v.Spec.Culled
	case *tidev1alpha3.Plan:
		return v.Spec.Culled
	case *tidev1alpha3.Task:
		return v.Spec.Culled
	}
	return nil
}

// cullPreviewScope groups the conservative blast-radius preview's matched CR
// names by kind, de-duplicating a name that is both an owned child and a
// declared-dependsOn dependent.
type cullPreviewScope struct {
	milestones map[string]struct{}
	phases     map[string]struct{}
	plans      map[string]struct{}
	tasks      map[string]struct{}
}

func newCullPreviewScope() *cullPreviewScope {
	return &cullPreviewScope{
		milestones: map[string]struct{}{},
		phases:     map[string]struct{}{},
		plans:      map[string]struct{}{},
		tasks:      map[string]struct{}{},
	}
}

func (s *cullPreviewScope) add(kind, name string) {
	switch kind {
	case "milestone":
		s.milestones[name] = struct{}{}
	case "phase":
		s.phases[name] = struct{}{}
	case "plan":
		s.plans[name] = struct{}{}
	case "task":
		s.tasks[name] = struct{}{}
	}
}

// computeCullPreview lists the four child kinds in the target's own project
// scope (owner.LabelProject, read off the target's own label since `tide
// cull` addresses a node directly with no separate project argument),
// unions the target's ownership subtree with every node whose declared
// dependsOn transitively reaches the target via the shared forward-reachability primitive, and
// returns the result grouped by kind.
//
// WR-06 lesson applied with extra force: any List error is returned, never
// warned-and-continued — a destructive verb's preview must never render a
// silently-short list.
func computeCullPreview(
	ctx context.Context, c client.Client, ns string, target client.Object, targetKind KindName,
) (*cullPreviewScope, error) {
	projectName := target.GetLabels()[owner.LabelProject]

	inv, err := listCullInventory(ctx, c, ns, projectName)
	if err != nil {
		return nil, err
	}

	scope := newCullPreviewScope()
	scope.add(targetKind.Kind, targetKind.Name)
	inv.addOwnershipSubtree(scope, targetKind)

	// Every node whose declared dependsOn transitively reaches the target.
	edges := inv.dependsOnEdges()
	kindOf := inv.kindIndex()
	for _, name := range dag.ForwardReachable(edges, []dag.NodeID{targetKind.Name}) {
		if k, ok := kindOf[name]; ok {
			scope.add(k, name)
		}
	}

	return scope, nil
}

// cullInventory holds the target's project-scoped CRs, pre-filtered by
// owner.LabelProject, for the preview's ownership-walk and dependsOn-edge
// computations.
type cullInventory struct {
	milestones []tidev1alpha3.Milestone
	phases     []tidev1alpha3.Phase
	plans      []tidev1alpha3.Plan
	tasks      []tidev1alpha3.Task
}

// listCullInventory Lists the four child kinds in ns and filters each to
// projectName. Any List error is returned immediately (WR-06 applied with
// extra force for a destructive verb's preview).
func listCullInventory(ctx context.Context, c client.Client, ns, projectName string) (*cullInventory, error) {
	var msList tidev1alpha3.MilestoneList
	if err := c.List(ctx, &msList, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("list milestones: %w", err)
	}
	var phList tidev1alpha3.PhaseList
	if err := c.List(ctx, &phList, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("list phases: %w", err)
	}
	var plList tidev1alpha3.PlanList
	if err := c.List(ctx, &plList, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	var tkList tidev1alpha3.TaskList
	if err := c.List(ctx, &tkList, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	inv := &cullInventory{}
	for _, m := range msList.Items {
		if m.Labels[owner.LabelProject] == projectName {
			inv.milestones = append(inv.milestones, m)
		}
	}
	for _, p := range phList.Items {
		if p.Labels[owner.LabelProject] == projectName {
			inv.phases = append(inv.phases, p)
		}
	}
	for _, p := range plList.Items {
		if p.Labels[owner.LabelProject] == projectName {
			inv.plans = append(inv.plans, p)
		}
	}
	for _, tk := range tkList.Items {
		if tk.Labels[owner.LabelProject] == projectName {
			inv.tasks = append(inv.tasks, tk)
		}
	}
	return inv, nil
}

// dependsOnEdges builds the declared-dependsOn edge graph across all four
// kinds, literal name to literal name — no coarse-scope expansion (D-62-06b:
// that is the piece the CLI deliberately does not reproduce).
func (inv *cullInventory) dependsOnEdges() []dag.Edge {
	var edges []dag.Edge
	addDeps := func(name string, deps []string) {
		for _, d := range deps {
			edges = append(edges, dag.Edge{From: d, To: name})
		}
	}
	for _, m := range inv.milestones {
		addDeps(m.Name, m.Spec.DependsOn)
	}
	for _, p := range inv.phases {
		addDeps(p.Name, p.Spec.DependsOn)
	}
	for _, p := range inv.plans {
		addDeps(p.Name, p.Spec.DependsOn)
	}
	for _, tk := range inv.tasks {
		addDeps(tk.Name, tk.Spec.DependsOn)
	}
	return edges
}

// kindIndex maps every known CR name to its kind, for classifying the
// ForwardReachable result.
func (inv *cullInventory) kindIndex() map[string]string {
	kindOf := map[string]string{}
	for _, m := range inv.milestones {
		kindOf[m.Name] = "milestone"
	}
	for _, p := range inv.phases {
		kindOf[p.Name] = "phase"
	}
	for _, p := range inv.plans {
		kindOf[p.Name] = "plan"
	}
	for _, tk := range inv.tasks {
		kindOf[tk.Name] = "task"
	}
	return kindOf
}

// addOwnershipSubtree walks the Ref chain down from target
// (MilestoneRef/PhaseRef/PlanRef) and adds every owned descendant to scope.
func (inv *cullInventory) addOwnershipSubtree(scope *cullPreviewScope, target KindName) {
	switch target.Kind {
	case "milestone":
		for _, p := range inv.phases {
			if p.Spec.MilestoneRef == target.Name {
				scope.add("phase", p.Name)
				inv.addOwnershipSubtree(scope, KindName{Kind: "phase", Name: p.Name})
			}
		}
	case "phase":
		for _, pl := range inv.plans {
			if pl.Spec.PhaseRef == target.Name {
				scope.add("plan", pl.Name)
				inv.addOwnershipSubtree(scope, KindName{Kind: "plan", Name: pl.Name})
			}
		}
	case "plan":
		for _, tk := range inv.tasks {
			if tk.Spec.PlanRef == target.Name {
				scope.add("task", tk.Name)
			}
		}
	case "task":
		// A Task owns no children — leaf of the hierarchy.
	}
}

// printCullPreview renders the conservative blast-radius preview grouped by
// kind, ending with the D-62-06b caveat naming exactly what the preview
// omits.
func printCullPreview(out io.Writer, target KindName, scope *cullPreviewScope) {
	fmt.Fprintf(out, "tide cull %s/%s — blast radius preview (conservative)\n", target.Kind, target.Name)
	printCullGroup(out, "Milestone", scope.milestones)
	printCullGroup(out, "Phase", scope.phases)
	printCullGroup(out, "Plan", scope.plans)
	printCullGroup(out, "Task", scope.tasks)
	fmt.Fprintln(out, "  caveat: this preview follows declared dependsOn + ownership only — the "+
		"controller's cascade also follows Task-level dependsOn and may be wider.")
}

func printCullGroup(out io.Writer, label string, set map[string]struct{}) {
	if len(set) == 0 {
		return
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Fprintf(out, "  %s (%d):\n", label, len(names))
	for _, n := range names {
		fmt.Fprintf(out, "    %s/%s\n", label, n)
	}
}

// cullPollInterval is the post-patch echo's poll cadence, matching watch.go's
// pollInterval. A var (not const) so tests can shrink it for a fast,
// deterministic converged-echo assertion.
var cullPollInterval = 1 * time.Second

// applyCull performs the mutating, force-confirmed cull: patches the
// CullMarker via client.MergeFrom on a DeepCopy (so no other spec field is
// disturbed) and, unless --wait=0, polls for the controller's authoritative
// post-patch cascade (D-62-06b).
func applyCull(
	ctx context.Context, c client.Client, ns string, obj client.Object, kn KindName, reason string, wait time.Duration,
	out, errOut io.Writer,
) error {
	original := obj.DeepCopyObject().(client.Object)
	marker := &tidev1alpha3.CullMarker{Reason: reason, RequestedAt: metav1.Now()}
	if err := setCullMarker(obj, marker); err != nil {
		return err
	}

	patch := client.MergeFrom(original)
	if err := c.Patch(ctx, obj, patch); err != nil {
		// Surfaced verbatim, not paraphrased — the CEL admission messages
		// landed in 62-01 are already written to be operator-readable.
		return fmt.Errorf("tide: cull %s/%s: %w", kn.Kind, kn.Name, err)
	}
	// Informational banner on errOut, structured cascade data on out —
	// mirrors cancel.go's confirmation-banner-on-stderr convention.
	fmt.Fprintf(errOut, "tide: cull marker set on %s/%s\n", kn.Kind, kn.Name)

	if wait <= 0 {
		fmt.Fprintln(errOut, "  --wait=0: skipping the post-patch echo; re-check with `tide inspect-wave` "+
			"or `kubectl get` to see the cascade converge.")
		return nil
	}

	projectName := obj.GetLabels()[owner.LabelProject]
	return pollAndEchoCulledSet(ctx, c, ns, projectName, wait, out)
}

// setCullMarker assigns marker to the level-specific Spec.Culled field.
func setCullMarker(obj client.Object, marker *tidev1alpha3.CullMarker) error {
	switch v := obj.(type) {
	case *tidev1alpha3.Milestone:
		v.Spec.Culled = marker
	case *tidev1alpha3.Phase:
		v.Spec.Culled = marker
	case *tidev1alpha3.Plan:
		v.Spec.Culled = marker
	case *tidev1alpha3.Task:
		v.Spec.Culled = marker
	default:
		return fmt.Errorf("tide: cannot cull object of type %T", obj)
	}
	return nil
}

// total is the sum of every kind's matched-name count.
func (s *cullPreviewScope) total() int {
	return len(s.milestones) + len(s.phases) + len(s.plans) + len(s.tasks)
}

// pollAndEchoCulledSet polls the four child kinds (project-scoped, same
// listing helper the pre-mutation preview uses) every cullPollInterval,
// printing the set of nodes whose Status.Phase is LevelPhaseCulled once the
// count stops growing between two consecutive polls, or the wait window
// elapses — whichever comes first. This is the AUTHORITATIVE blast radius:
// server state, not the CLI's own conservative guess.
func pollAndEchoCulledSet(
	ctx context.Context, c client.Client, ns, projectName string, wait time.Duration, out io.Writer,
) error {
	deadline := time.Now().Add(wait)
	prevTotal := -1
	converged := false
	var scope *cullPreviewScope
	for {
		var err error
		scope, err = listCulledSet(ctx, c, ns, projectName)
		if err != nil {
			return err
		}
		if scope.total() == prevTotal {
			converged = true
			break
		}
		prevTotal = scope.total()
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(cullPollInterval)
	}
	printCulledEcho(out, scope, converged)
	return nil
}

// listCulledSet lists the target's project scope and returns every node
// whose Status.Phase is LevelPhaseCulled, grouped by kind.
func listCulledSet(ctx context.Context, c client.Client, ns, projectName string) (*cullPreviewScope, error) {
	inv, err := listCullInventory(ctx, c, ns, projectName)
	if err != nil {
		return nil, err
	}
	scope := newCullPreviewScope()
	for _, m := range inv.milestones {
		if m.Status.Phase == tidev1alpha3.LevelPhaseCulled {
			scope.add("milestone", m.Name)
		}
	}
	for _, p := range inv.phases {
		if p.Status.Phase == tidev1alpha3.LevelPhaseCulled {
			scope.add("phase", p.Name)
		}
	}
	for _, p := range inv.plans {
		if p.Status.Phase == tidev1alpha3.LevelPhaseCulled {
			scope.add("plan", p.Name)
		}
	}
	for _, tk := range inv.tasks {
		if tk.Status.Phase == tidev1alpha3.LevelPhaseCulled {
			scope.add("task", tk.Name)
		}
	}
	return scope, nil
}

// printCulledEcho renders the authoritative post-patch cascade, labelled
// distinctly from the pre-patch preview (D-62-06b), plus a still-running
// note when the wait window elapsed before the set stopped growing.
func printCulledEcho(out io.Writer, scope *cullPreviewScope, converged bool) {
	fmt.Fprintln(out, "tide cull — authoritative post-patch cascade (server state):")
	printCullGroup(out, "Milestone", scope.milestones)
	printCullGroup(out, "Phase", scope.phases)
	printCullGroup(out, "Plan", scope.plans)
	printCullGroup(out, "Task", scope.tasks)
	if !converged {
		fmt.Fprintln(out, "  cascade still running — re-check with `tide inspect-wave` or `kubectl get` to see it finish.")
	}
}

// newCullCmd constructs the cobra command for `tide cull`.
func newCullCmd() *cobra.Command {
	var force, dryRun bool
	var selection stageRevisionOptions
	var reason string
	var wait time.Duration
	c := &cobra.Command{
		Use:   "cull <kind>/<name>",
		Short: "End a Stage revision or legacy subtree",
		Long: "For stage/name, end the selected revision and its descendants. " +
			"Dependent branches retain their evidence and require rescope. " +
			"Supply the Stage UID, Project UID, generation, revision, digest and reason.\n\n" +
			"Legacy Milestone, Phase, Plan and Task targets cascade to transitive dependents. " +
			"Use --dry-run to preview or --force to confirm irreversible termination.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			native := strings.HasPrefix(args[0], "stage/")
			if native && cmd.Flags().Changed("wait") {
				return fmt.Errorf("tide: --wait applies to legacy cull cascades")
			}
			if !native && (selection != (stageRevisionOptions{}) || cmd.Flags().Changed("resource-version")) {
				return fmt.Errorf("tide: Stage revision and identity flags require stage/name")
			}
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
			if native {
				return cullStage(cmd.Context(), c, ns, args[0], selection, force, dryRun, reason, cmd.OutOrStdout())
			}
			return cullRun(cmd.Context(), c, ns, args[0], force, dryRun, reason, wait, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	c.Flags().BoolVar(&force, "force", false, "Required confirmation for the irreversible cull")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "Print the conservative blast-radius preview without mutating anything")
	c.Flags().StringVar(&reason, "reason", "", "Operator reason, required for Stage revisions")
	selection.flags(c)
	c.Flags().DurationVar(&wait, "wait", 15*time.Second,
		"How long to poll for the controller's authoritative post-patch cascade (0 to skip)")
	return c
}

func (selection *stageRevisionOptions) flags(c *cobra.Command) {
	c.Flags().StringVar(&selection.UID, "expected-uid", "", "Exact Stage UID")
	c.Flags().StringVar(&selection.ProjectUID, "project-uid", "", "Owning Project UID")
	c.Flags().Int64Var(&selection.Generation, "generation", 0, "Inspected Stage metadata.generation")
	// Status writes move a running Stage's resourceVersion, so it never fences
	// an operator write. The flag stays accepted for existing scripts.
	var resourceVersion string
	c.Flags().StringVar(&resourceVersion, "resource-version", "", "Ignored; use --generation")
	_ = c.Flags().MarkDeprecated("resource-version", "status writes move it; --generation fences the inspected spec")
	c.Flags().Int64Var(&selection.Revision, "revision", 0, "Admitted Stage revision")
	c.Flags().StringVar(&selection.Digest, "digest", "", "Admitted Stage plan digest")
}
