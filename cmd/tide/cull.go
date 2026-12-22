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
// (Phase 62 OVR-01). A stage/name target ends one admitted Stage revision and
// its branch (cull_stage.go). A task/name target sets the Task's cull marker,
// a terminal execution hold on that one Stage Task: it never dispatches again,
// and work that depends on its evidence waits. Both paths share the force
// gate and --dry-run preview, mirroring cancel.go's --force/--dry-run
// precedent.
package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// cullableKinds is the allow-list for the marker path. Stage revisions are
// routed to cullStage before ParseKindName sees them; project-level cull
// stays `tide cancel`.
var cullableKinds = []string{"task"}

// cullRun is the testable seam for `tide cull task/<name>`. Resolves the
// target, refuses a Task of the removed fixed hierarchy, short-circuits on an
// already-culled Task, prints the preview, then gates the mutating path
// behind --force unless --dry-run was requested, in which case it never
// mutates regardless of --force.
func cullRun(
	ctx context.Context, c client.Client, ns, target string, force, dryRun bool, reason string, out, errOut io.Writer,
) error {
	kn, err := ParseKindName(target, cullableKinds...)
	if err != nil {
		return err
	}

	obj, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return err
	}
	task, ok := obj.(*tidev1alpha3.Task)
	if !ok {
		return fmt.Errorf("tide: cannot cull object of type %T", obj)
	}
	if task.Spec.StageRef == nil {
		return fmt.Errorf("tide: task %q has no spec.stageRef — it belongs to the removed "+
			"Milestone/Phase/Plan/Wave hierarchy (%s) and is not reconciled",
			task.Name, tidev1alpha3.ReasonLegacyTopologyUnsupported)
	}

	if m := task.Spec.Culled; m != nil {
		fmt.Fprintf(out, "tide: %s/%s is already culled (reason: %q, requested %s) — nothing to do\n",
			kn.Kind, kn.Name, m.Reason, m.RequestedAt.Format("2006-01-02T15:04:05Z"))
		return nil
	}

	fmt.Fprintf(out, "tide cull %s/%s — Stage %s revision %d\n",
		kn.Kind, kn.Name, task.Spec.StageRef.Name, task.Spec.StageRef.Revision)
	fmt.Fprintln(out, "  this Task never dispatches again; work that depends on its evidence waits. "+
		"To end the whole branch, cull the Stage revision instead.")

	if dryRun {
		return nil
	}

	if !force {
		return fmt.Errorf("tide: cull is irreversible — pass --force to confirm: the Task will " +
			"never dispatch again and its dependents will wait on evidence it cannot produce")
	}

	original := task.DeepCopy()
	task.Spec.Culled = &tidev1alpha3.CullMarker{Reason: reason, RequestedAt: metav1.Now()}
	if err := c.Patch(ctx, task, client.MergeFrom(original)); err != nil {
		// Surfaced verbatim, not paraphrased — the CEL admission messages are
		// already written to be operator-readable.
		return fmt.Errorf("tide: cull %s/%s: %w", kn.Kind, kn.Name, err)
	}
	// Informational banner on errOut — mirrors cancel.go's
	// confirmation-banner-on-stderr convention.
	fmt.Fprintf(errOut, "tide: cull marker set on %s/%s\n", kn.Kind, kn.Name)
	return nil
}

// newCullCmd constructs the cobra command for `tide cull`.
func newCullCmd() *cobra.Command {
	var force, dryRun bool
	var selection stageRevisionOptions
	var reason string
	c := &cobra.Command{
		Use:   "cull <stage|task>/<name>",
		Short: "End a Stage revision or hold a Stage Task",
		Long: "For stage/name, end the selected revision and its descendants. " +
			"Dependent branches retain their evidence and require rescope. " +
			"Supply the Stage UID, Project UID, generation, revision, digest and reason.\n\n" +
			"For task/name, set the Task's cull marker: the Task never dispatches again and " +
			"work that depends on its evidence waits. " +
			"Use --dry-run to preview or --force to confirm irreversible termination.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			native := strings.HasPrefix(args[0], "stage/")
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
			return cullRun(cmd.Context(), c, ns, args[0], force, dryRun, reason, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	c.Flags().BoolVar(&force, "force", false, "Required confirmation for the irreversible cull")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "Print the preview without mutating anything")
	c.Flags().StringVar(&reason, "reason", "", "Operator reason, required for Stage revisions")
	selection.flags(c)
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
