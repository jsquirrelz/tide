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
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageRescopeOptions struct {
	stageRevisionOptions
	ToRevision                                           int64
	Mode, Reason, RequestID, Replacement, ReplacementRef string
	Force, DryRun, Prepare, AllowStranded                bool
}

// stageProposalTimeout outlasts the fetch Job's own deadline.
const stageProposalTimeout = 11 * time.Minute

var stageProposalPollInterval = time.Second

func (o *stageRescopeOptions) flags(c *cobra.Command) {
	o.stageRevisionOptions.flags(c)
	flags := c.Flags()
	flags.Int64Var(&o.ToRevision, "to-revision", 0, "New Stage revision")
	flags.StringVar(&o.RequestID, "request-id", "", "Stable rescope request ID")
	flags.StringVar(&o.Mode, "mode", "", "Wait for Jobs (drain) or cancel them (cull)")
	flags.StringVar(&o.Reason, "reason", "", "Reason for replacing this revision")
	flags.StringVar(&o.Replacement, "replacement", "", "JSON StageArtifactRef for the replacement Stage proposal")
	flags.StringVar(&o.ReplacementRef, "replacement-ref", "",
		"refs/heads/ branch on the Project remote holding the replacement commit; "+
			"the manager retains that commit without moving the integration branch")
	flags.BoolVar(&o.Prepare, "prepare", false, "Retain the proposal on the Project without replacing the Stage")
	flags.BoolVar(&o.Force, "force", false, "Confirm replacement of this branch")
	flags.BoolVar(&o.DryRun, "dry-run", false, "Validate and preview affected scopes without writing")
	flags.BoolVar(&o.AllowStranded, "allow-stranded", false,
		"Accept that dependent Stages which wait with a supplied plan stop for good")
	c.MarkFlagsMutuallyExclusive("force", "dry-run", "prepare")
}

// consumerAdvice says what a rescope means for a Stage or Task that depends on
// the replaced work.
var consumerAdvice = map[stage.ConsumerNext]string{
	stage.ConsumerRescope: "requires prerequisite revalidation: " +
		"rescope it too, or the Stage that holds it if it is a Task, with a proposal that names the new revision.",
	stage.ConsumerReplan: "waits with a plan written from this revision. That plan can no longer be approved: " +
		"send it back with tide request-changes, and its planner starts from the new work.",
	stage.ConsumerFollows: "has no plan yet and plans from the new revision.",
	stage.ConsumerStopped: "stopped earlier without a plan. This rescope does not restart it.",
	stage.ConsumerStranded: "stops for good: it waits with a plan that its parent supplied. " +
		"Only a rescope of its parent replaces it.",
}

// retainStageProposal asks the manager to fetch one branch and retain the
// replacement commit, then waits for the condition naming that commit. A
// replayed request with an identical annotation only observes the outcome.
func retainStageProposal(ctx context.Context, c client.Client, key client.ObjectKey, projectUID string,
	req stage.RescopeProposalRequest) error {
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	for {
		var project tidev1.Project
		if err := c.Get(ctx, key, &project); err != nil {
			return err
		}
		if string(project.UID) != projectUID || !project.DeletionTimestamp.IsZero() {
			return fmt.Errorf("tide: Stage or Project identity changed")
		}
		if project.Annotations[tidev1.AnnotationStageRescopeProposal] != string(raw) {
			next := project.DeepCopy()
			if next.Annotations == nil {
				next.Annotations = map[string]string{}
			}
			next.Annotations[tidev1.AnnotationStageRescopeProposal] = string(raw)
			patch := client.MergeFromWithOptions(&project, client.MergeFromWithOptimisticLock{})
			if err := c.Patch(ctx, next, patch); err != nil && !apierrors.IsConflict(err) {
				return err
			}
		} else if cond := meta.FindStatusCondition(project.Status.Conditions,
			tidev1.ConditionStageProposalRetained); cond != nil && strings.Contains(cond.Message, req.Commit) {
			switch {
			case cond.Status == metav1.ConditionTrue:
				return nil
			case cond.Reason != "Fetching":
				return fmt.Errorf("tide: replacement %s was not retained (%s): %s", req.Commit, cond.Reason, cond.Message)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("tide: waiting for replacement %s to be retained: %w", req.Commit, ctx.Err())
		case <-time.After(stageProposalPollInterval):
		}
	}
}

// replacementProposal validates --replacement-ref before any cluster call.
func (o stageRescopeOptions) replacementProposal(commit string) (*stage.RescopeProposalRequest, error) {
	if o.ReplacementRef == "" {
		return nil, nil
	}
	proposal := &stage.RescopeProposalRequest{RemoteRef: o.ReplacementRef, Commit: commit}
	if err := proposal.Validate(); err != nil {
		return nil, fmt.Errorf("invalid --replacement-ref: %w", err)
	}
	return proposal, nil
}

func (o stageRescopeOptions) retainReplacement(ctx context.Context, c client.Client, project client.ObjectKey,
	proposal *stage.RescopeProposalRequest, out io.Writer) error {
	if proposal == nil || o.DryRun {
		return nil
	}
	wait, cancel := context.WithTimeout(ctx, stageProposalTimeout)
	defer cancel()
	if err := retainStageProposal(wait, c, project, o.ProjectUID, *proposal); err != nil {
		return err
	}
	fmt.Fprintf(out, "Replacement %s retained from %s.\n", proposal.Commit, proposal.RemoteRef)
	return nil
}

func (o stageRescopeOptions) run(cmd *cobra.Command, target string) error {
	name := strings.TrimPrefix(target, "stage/")
	if len(validation.IsDNS1123Subdomain(name)) != 0 || o.UID == "" || o.ProjectUID == "" ||
		o.Generation < 1 || o.Revision < 1 || !operator.ApprovalDigest(o.Digest) || !o.Force && !o.DryRun && !o.Prepare {
		return fmt.Errorf("tide: Stage rescope requires stage/name, --expected-uid, --project-uid, " +
			"--generation, --revision, --digest and one of --prepare, --dry-run or --force")
	}
	req := &tidev1.StageRescope{RequestID: o.RequestID,
		From:       tidev1.StageRevisionKey{Revision: o.Revision, PlanDigest: o.Digest},
		ToRevision: o.ToRevision, Mode: o.Mode, Reason: o.Reason, RequestedAt: metav1.Now()}
	if err := json.Unmarshal([]byte(o.Replacement), &req.Replacement); err != nil {
		return fmt.Errorf("invalid --replacement: %w", err)
	}
	proposal, err := o.replacementProposal(req.Replacement.Commit)
	if err != nil {
		return err
	}
	if o.Prepare && (proposal == nil || req.Replacement.SourceUID != o.ProjectUID || !operator.ApprovalDigest(req.Replacement.SHA256)) {
		return fmt.Errorf("--prepare requires --replacement-ref and a pinned replacement owned by this Project")
	}
	ns, err := resolveNamespace()
	if err != nil {
		return err
	}
	if ns == "" {
		ns = "default"
	}
	c, err := K8sClient()
	if err != nil {
		return err
	}
	return o.rescopeStage(cmd.Context(), c, ns, target, req, proposal, cmd.OutOrStdout())
}

func (o stageRescopeOptions) rescopeStage(ctx context.Context, c client.Client, ns, target string,
	req *tidev1.StageRescope, proposal *stage.RescopeProposalRequest, out io.Writer) error {
	key := client.ObjectKey{Namespace: ns, Name: strings.TrimPrefix(target, "stage/")}
	var scope tidev1.Stage
	if err := c.Get(ctx, key, &scope); err != nil {
		return err
	}
	if string(scope.UID) != o.UID || scope.Spec.ProjectRef.UID != o.ProjectUID || !scope.DeletionTimestamp.IsZero() {
		return fmt.Errorf("tide: Stage or Project identity changed")
	}
	if prior := scope.Spec.Rescope; prior != nil && prior.RequestID == req.RequestID {
		req.RequestedAt = prior.RequestedAt
		if *prior != *req {
			return fmt.Errorf("request ID already identifies a different replacement")
		}
		fmt.Fprintln(out, "Rescope already requested.")
		return nil
	}
	if err := o.fence(&scope); err != nil {
		return err
	}
	projectKey := client.ObjectKey{Namespace: ns, Name: scope.Spec.ProjectRef.Name}
	if err := o.retainReplacement(ctx, c, projectKey, proposal, out); err != nil {
		return err
	}
	if o.Prepare {
		return nil
	}
	if o.DryRun && proposal != nil {
		fmt.Fprintln(out, "Preview does not fetch remote proposals. Use --prepare first if the commit is not already retained.")
	}
	var preview *tidev1.Stage
	var branch *stage.ProjectInventory
	var consumers []stage.RescopeConsumer
	if err := o.writeFencedStage(ctx, c, key, func(current *tidev1.Stage) (err error) {
		preview = current.DeepCopy()
		branch, consumers, err = stage.RescopeTargets(ctx, c, current, req)
		return err
	}); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s revision %d → %d (%s) affects %d Stage(s) and %d Task(s).\n",
		target, o.Revision, o.ToRevision, o.Mode, len(branch.Stages), len(branch.Tasks))
	var stranded []string
	for _, consumer := range consumers {
		if consumer.Next == stage.ConsumerStranded {
			stranded = append(stranded, consumer.Name)
		}
		fmt.Fprintf(out, "%s %s\n", consumer.Name, consumerAdvice[consumer.Next])
	}
	if o.Force && len(stranded) > 0 && !o.AllowStranded {
		return fmt.Errorf("tide: this rescope would stop %s for good, and nothing was changed. "+
			"Repeat with --allow-stranded if you accept that", strings.Join(stranded, ", "))
	}
	patch := func(work context.Context, lease *stage.AdmissionLease, options ...client.PatchOption) error {
		return o.writeFencedStage(work, c, key, func(current *tidev1.Stage) error {
			targets, _, err := stage.RescopeTargets(work, c, current, req)
			if err != nil {
				return err
			}
			if lease != nil {
				if err := lease.CheckProject(work, targets.Project); err != nil {
					return err
				}
			}
			next := current.DeepCopy()
			next.Spec.Rescope = req
			return c.Patch(work, next, client.MergeFromWithOptions(current, client.MergeFromWithOptimisticLock{}), options...)
		})
	}
	if o.DryRun {
		// The webhook revalidates the exact preview against the current
		// Project. An optimistic conflict requires another preview.
		next := preview.DeepCopy()
		next.Spec.Rescope = req
		patch := client.MergeFromWithOptions(preview, client.MergeFromWithOptimisticLock{})
		return c.Patch(ctx, next, patch, client.DryRunAll)
	}
	store := stage.AdmissionLeaseStore{Reader: c, Writer: c, Site: "operator-rescope"}
	lease, err := store.AcquireForOperator(ctx, branch.Project, string(uuid.NewUUID()))
	if err != nil {
		return err
	}
	return lease.Run(ctx, func(work context.Context) error { return patch(work, lease) })
}
