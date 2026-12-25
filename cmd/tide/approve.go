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

// approve.go — `tide approve` cobra command + testable seam. A stage/name
// target records a revision-bound Stage approval (internal/operator). A bare
// project name never approves anything by discovery: it lists the pending
// Stage revisions the operator must name explicitly. --system writes the
// canonical tideproject.k8s/approve-system=true annotation on the named
// SystemExperiment via client.Patch + client.MergeFrom.

package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/operator"
)

// approveRun is the testable seam for the project-addressed forms. With
// systemFlag set it approves the named SystemExperiment; otherwise it
// resolves the Project and reports its pending Stage approval candidates.
func approveRun(
	ctx context.Context, c client.Client, ns, projectName, systemFlag string, out io.Writer,
) error {
	// --system is explicit-target only (T-55-07): never discovered, so an
	// operator approving an experiment can never approve Stage work by
	// accident of ordering (or vice versa).
	if systemFlag != "" {
		return approveSystem(ctx, c, ns, projectName, systemFlag, out)
	}
	return approveProject(ctx, c, ns, projectName)
}

// approveSystem validates the named SystemExperiment and writes
// approve-system=true.
//
// Explicit-target only (T-55-07): system promotion approval is never part
// of a discovery path. Discovery would let an operator intending to approve
// an experiment silently approve other parked work instead (or vice versa)
// — a cross-level authority error.
func approveSystem(ctx context.Context, c client.Client, ns, projectName, experimentName string, out io.Writer) error {
	var exp tidev1alpha3.SystemExperiment
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: experimentName}, &exp); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: system experiment %q not found in namespace %q", experimentName, ns)
		}
		return fmt.Errorf("get system experiment: %w", err)
	}

	// Spec.ProjectRef is the authoritative project binding (T-55-08) — not
	// the tideproject.k8s/project label, which is a discovery convenience
	// elsewhere and not guaranteed present/correct on every write path.
	if exp.Spec.ProjectRef != projectName {
		return fmt.Errorf(
			"tide: system experiment %q belongs to project %q, not %q",
			experimentName, exp.Spec.ProjectRef, projectName,
		)
	}

	if exp.Status.Phase != tidev1alpha3.LevelPhaseAwaitingApproval {
		return fmt.Errorf(
			"tide: system experiment %q is not awaiting approval (phase: %q)",
			experimentName, exp.Status.Phase,
		)
	}

	if err := patchApproveAnnotation(ctx, c, &exp, "system"); err != nil {
		return err
	}
	fmt.Fprintf(out,
		"tide: approved system experiment %q on project %q — promotion decision recorded for the controller to apply\n",
		experimentName, projectName)
	return nil
}

// approveProject resolves the Project and always returns an error: Stage
// approval is revision-bound, so the operator must name the exact stage/name
// and identity flags. The error lists the pending candidates to inspect.
// A Project of the removed fixed hierarchy is refused outright.
func approveProject(ctx context.Context, c client.Client, ns, projectName string) error {
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: project %q not found in namespace %q", projectName, ns)
		}
		return fmt.Errorf("get project: %w", err)
	}
	if err := operator.RequireStageProject(&proj); err != nil {
		return err
	}
	return stageApprovalCandidates(ctx, c, &proj)
}

// patchApproveAnnotation writes approve-<level>=true on obj via
// client.MergeFrom + client.Patch — DeepCopy original, mutate annotations on
// the live obj, Patch with MergeFrom(original).
func patchApproveAnnotation(ctx context.Context, c client.Client, obj client.Object, level string) error {
	original := obj.DeepCopyObject().(client.Object)
	patch := client.MergeFrom(original)

	anno := obj.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[gates.AnnotationApprovePrefix+level] = "true"
	obj.SetAnnotations(anno)

	if err := c.Patch(ctx, obj, patch); err != nil {
		return fmt.Errorf("patch %s/%s: %w", level, obj.GetName(), err)
	}
	return nil
}

// newApproveCmd is the cobra command constructor for `tide approve`.
func newApproveCmd() *cobra.Command {
	var systemFlag, expectedVersion string
	var stageOptions operator.StageApprovalOptions
	c := &cobra.Command{
		Use:   "approve <project|stage/name>",
		Short: "Approve an exact Stage revision or a SystemExperiment promotion",
		Long: "For stage/name, records a revision-bound status approval with --revision, --digest, " +
			"--actor, --expected-uid, --project-uid and --generation. " +
			"Approval does not establish acceptance or bypass dispatch checks. " +
			"A bare project name lists the pending Stage revisions to inspect and approves nothing. " +
			"With --system <experiment-name>, writes tideproject.k8s/approve-system=true " +
			"on the named SystemExperiment — an explicit target, never discovered.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			stageTarget := strings.HasPrefix(args[0], "stage/")
			if stageTarget {
				if systemFlag != "" {
					return fmt.Errorf("tide: Stage approval cannot be combined with --system")
				}
				if _, err := operator.ValidateStageApproval(args[0], stageOptions); err != nil {
					return err
				}
				// Status writes move a running Stage's resourceVersion, so it never
				// fences a Stage approval. The flag stays accepted for existing scripts.
				if expectedVersion != "" {
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Flag --resource-version is ignored for stage/name: "+
						"status writes move it; --generation fences the inspected spec")
				}
			} else if stageOptions != (operator.StageApprovalOptions{}) || expectedVersion != "" {
				return fmt.Errorf("tide: --revision, --digest, --actor, --expected-uid, --project-uid, " +
					"--generation and --resource-version require stage/name")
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
			if stageTarget {
				if err := operator.ApproveStage(cmd.Context(), c, ns, args[0], stageOptions); err != nil {
					return err
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Recorded approval for %s/%s revision %d (%s); "+
					"admission and dispatch checks remain pending.\n", ns, args[0], stageOptions.Revision, stageOptions.Digest)
				return nil
			}
			return approveRun(cmd.Context(), c, ns, args[0], systemFlag, cmd.OutOrStdout())
		},
	}
	c.Flags().StringVar(&systemFlag, "system", "",
		"Approve a parked SystemExperiment promotion by name (explicit target; never discovered)")
	c.Flags().StringVar(&stageOptions.UID, "expected-uid", "", "Exact Stage UID")
	c.Flags().StringVar(&stageOptions.ProjectUID, "project-uid", "", "Owning Project UID")
	c.Flags().StringVar(&expectedVersion, "resource-version", "",
		"Ignored for stage/name: status writes move it; --generation fences the inspected spec")
	c.Flags().Int64Var(&stageOptions.Revision, "revision", 0, "Exact Stage plan revision being reviewed")
	c.Flags().StringVar(&stageOptions.Digest, "digest", "", "Exact Stage behavioral plan digest being reviewed")
	c.Flags().Int64Var(&stageOptions.Generation, "generation", 0, "Inspected Stage metadata.generation")
	c.Flags().StringVar(&stageOptions.Actor, "actor", "",
		"Operator-supplied Stage approval provenance; Kubernetes RBAC authorizes the write")
	return c
}
