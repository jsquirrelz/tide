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

// resume.go — `tide resume` cobra command + testable seam.
//
// A stage/<name> or task/<name> target releases one exact Stage verification
// hold (resume_stage.go) using the flags `tide watch` prints. --billing with
// --project-uid releases the Project's BillingHalt. --system writes
// tideproject.k8s/resume-system=true on the named SystemExperiment. A bare
// project name resumes nothing: Stage recovery is always target-exact.

package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// resumeRun is the testable seam for the project-addressed forms. With
// systemFlag set, dispatches to resumeSystem — an explicit-target write of
// AnnotationSystemResume on the named SystemExperiment (T-55-07: never
// discovered, always named). Otherwise it resolves the Project and points
// the operator at the exact Stage verification target, refusing a Project
// of the removed fixed hierarchy by name.
func resumeRun(
	ctx context.Context, c client.Client, ns, projectName, systemFlag string, out io.Writer,
) error {
	if systemFlag != "" {
		return resumeSystem(ctx, c, ns, projectName, systemFlag, out)
	}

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
	return fmt.Errorf("stage recovery requires the exact verification target shown by tide watch %s", projectName)
}

// resumeSystem validates the named SystemExperiment and writes
// tideproject.k8s/resume-system=true (AnnotationSystemResume), mirroring
// approveSystem's explicit-target shape (approve.go). Explicit-target only
// (T-55-07 precedent, generalized to the 55-08 sticky-halt resume path):
// never inserted into any discovery chain — an operator resuming an
// experiment can never accidentally touch an unrelated Project-wide halt,
// and vice versa.
//
// Refuses when the experiment does not currently carry
// ConditionEvalBudgetHalt=True — resume has nothing to do on a
// never-halted or already-dispatched experiment, and writing the
// annotation anyway would just leave a stray no-op annotation behind.
func resumeSystem(ctx context.Context, c client.Client, ns, projectName, experimentName string, out io.Writer) error {
	var exp tidev1alpha3.SystemExperiment
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: experimentName}, &exp); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: system experiment %q not found in namespace %q", experimentName, ns)
		}
		return fmt.Errorf("get system experiment: %w", err)
	}

	// Spec.ProjectRef is the authoritative project binding (mirrors
	// approveSystem's identical check) — not the tideproject.k8s/project
	// label, which is a discovery convenience elsewhere and not guaranteed
	// present/correct on every write path.
	if exp.Spec.ProjectRef != projectName {
		return fmt.Errorf(
			"tide: system experiment %q belongs to project %q, not %q",
			experimentName, exp.Spec.ProjectRef, projectName,
		)
	}

	if !meta.IsStatusConditionTrue(exp.Status.Conditions, tidev1alpha3.ConditionEvalBudgetHalt) {
		return fmt.Errorf(
			"tide: system experiment %q is not halted on eval budget (phase: %q); resume has nothing to do",
			experimentName, exp.Status.Phase,
		)
	}

	patch := client.MergeFrom(exp.DeepCopy())
	anno := exp.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[tidev1alpha3.AnnotationSystemResume] = "true"
	exp.SetAnnotations(anno)
	if err := c.Patch(ctx, &exp, patch); err != nil {
		return fmt.Errorf("patch system experiment %s: %w", experimentName, err)
	}
	if out != nil {
		fmt.Fprintf(out,
			"tide: resumed system experiment %q on project %q — the controller will "+
				"re-derive the eval-budget gate on its next reconcile\n",
			experimentName, projectName)
	}
	return nil
}

// resumeBilling releases BillingHalt on the exact Project incarnation the halt
// message names, after the operator refilled the provider account. It first
// stamps AnnotationBillingResumedAt so the controller ignores billing evidence
// from dispatches that started earlier, then sets the condition False. A
// failure between the two writes leaves the hold in place; rerunning completes
// it. Nothing is probed: the next exhausted dispatch halts the Project again.
func resumeBilling(
	ctx context.Context, c client.Client, ns, projectName, projectUID string, now time.Time, out io.Writer,
) error {
	if projectUID == "" {
		return fmt.Errorf("billing resume requires --project-uid from the BillingHalt message")
	}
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
	if string(proj.UID) != projectUID {
		return fmt.Errorf("tide: project %q is %s, which is not incarnation %s", projectName, proj.UID, projectUID)
	}
	halt := meta.FindStatusCondition(proj.Status.Conditions, tidev1alpha3.ConditionBillingHalt)
	if halt == nil || halt.Status == metav1.ConditionFalse {
		return fmt.Errorf("tide: project %q is not halted on billing; resume has nothing to do", projectName)
	}
	stamp := now.UTC().Format(time.RFC3339)
	patch := client.MergeFromWithOptions(proj.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if proj.Annotations == nil {
		proj.Annotations = map[string]string{}
	}
	proj.Annotations[tidev1alpha3.AnnotationBillingResumedAt] = stamp
	if err := c.Patch(ctx, &proj, patch); err != nil {
		return fmt.Errorf("stamp billing resume on project %s: %w", projectName, err)
	}
	status := client.MergeFromWithOptions(proj.DeepCopy(), client.MergeFromWithOptimisticLock{})
	meta.SetStatusCondition(&proj.Status.Conditions, metav1.Condition{
		Type: tidev1alpha3.ConditionBillingHalt, Status: metav1.ConditionFalse, Reason: tidev1alpha3.ReasonBillingResumed,
		ObservedGeneration: proj.Generation,
		Message: "Billing resumed by the operator at " + stamp +
			"; evidence from dispatches started earlier is ignored",
	})
	if err := c.Status().Patch(ctx, &proj, status); err != nil {
		return fmt.Errorf("release billing hold on project %s: %w", projectName, err)
	}
	if out != nil {
		fmt.Fprintf(out, "tide: released the billing hold on project %q (%s); new dispatch may resume\n",
			projectName, projectUID)
	}
	return nil
}

// newResumeCmd constructs the cobra command for `tide resume`.
func newResumeCmd() *cobra.Command {
	var systemFlag string
	var billing bool
	var target stageadmission.VerificationTarget
	c := &cobra.Command{
		Use:   "resume <stage|task>/<name> | <project> --billing --project-uid <uid> | <project> --system <experiment>",
		Short: "Release an exact Stage verification hold, a Project billing hold, or a halted SystemExperiment",
		Long: "For stage/<name> or task/<name>, review the retained verdict and use the exact flags " +
			"from tide watch. Releasing the hold leaves independent acceptance pending.\n\n" +
			"With --billing and the --project-uid from the BillingHalt message, release the Project's " +
			"billing hold after refilling the provider account.\n\n" +
			"With --system <experiment-name>, writes tideproject.k8s/resume-system=true " +
			"on the named SystemExperiment — an explicit target, never discovered " +
			"(55-08 hazard-fix). ConditionEvalBudgetHalt is STICKY: once a SystemExperiment " +
			"has halted on the eval budget, headroom reappearing on its own is never " +
			"sufficient to resume it — only this explicit, one-shot annotation does, " +
			"which the controller re-derives the gate against fresh (clearing the halt " +
			"if headroom now exists, or re-halting if it still doesn't).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := K8sClient()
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
			if billing {
				if systemFlag != "" || strings.Contains(args[0], "/") {
					return fmt.Errorf("--billing takes a bare project name and cannot be combined with --system")
				}
				return resumeBilling(cmd.Context(), cl, ns, args[0], target.ProjectUID, time.Now(), cmd.OutOrStdout())
			}
			if strings.HasPrefix(args[0], "stage/") || strings.HasPrefix(args[0], "task/") ||
				target != (stageadmission.VerificationTarget{}) {
				if systemFlag != "" {
					return fmt.Errorf("stage resume cannot be combined with --system")
				}
				return resumeStage(cmd.Context(), cl, ns, args[0], target, cmd.OutOrStdout())
			}
			return resumeRun(cmd.Context(), cl, ns, args[0], systemFlag, cmd.OutOrStdout())
		},
	}
	c.Flags().StringVar(&systemFlag, "system", "",
		"Explicitly resume a halted SystemExperiment promotion by name (explicit target; never discovered)")
	c.Flags().BoolVar(&billing, "billing", false,
		"Release the named Project's BillingHalt after refilling the provider account (requires --project-uid)")
	c.Flags().StringVar(&target.ProjectUID, "project-uid", "", "Original Stage Project UID")
	c.Flags().StringVar(&target.UID, "expected-uid", "", "Blocked verification owner UID")
	c.Flags().StringVar(&target.StageUID, "stage-uid", "", "Stage UID for the admitted revision")
	c.Flags().Int64Var(&target.Revision, "revision", 0, "Admitted Stage revision")
	c.Flags().StringVar(&target.Digest, "digest", "", "Admitted Stage plan digest")
	c.Flags().StringVar(&target.ExecutionID, "execution-id", "", "Blocked verifier execution ID")
	return c
}
