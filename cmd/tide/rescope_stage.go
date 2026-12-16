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
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageRescopeOptions struct {
	stageRevisionOptions
	ToRevision                           int64
	Mode, Reason, RequestID, Replacement string
	Force, DryRun                        bool
}

func (o *stageRescopeOptions) flags(c *cobra.Command) {
	o.stageRevisionOptions.flags(c)
	flags := c.Flags()
	flags.Int64Var(&o.ToRevision, "to-revision", 0, "New Stage revision")
	flags.StringVar(&o.RequestID, "request-id", "", "Stable rescope request ID")
	flags.StringVar(&o.Mode, "mode", "", "Wait for Jobs (drain) or cancel them (cull)")
	flags.StringVar(&o.Reason, "reason", "", "Reason for replacing this revision")
	flags.StringVar(&o.Replacement, "replacement", "", "JSON StageArtifactRef for the replacement Stage proposal")
	flags.BoolVar(&o.Force, "force", false, "Confirm replacement of this branch")
	flags.BoolVar(&o.DryRun, "dry-run", false, "Validate and preview affected scopes without writing")
	c.MarkFlagsMutuallyExclusive("force", "dry-run")
}

func (o stageRescopeOptions) run(cmd *cobra.Command, target string) error {
	name := strings.TrimPrefix(target, "stage/")
	if len(validation.IsDNS1123Subdomain(name)) != 0 || o.UID == "" || o.ProjectUID == "" ||
		o.Version == "" || o.Revision < 1 || !approvalDigest(o.Digest) || !o.Force && !o.DryRun {
		return fmt.Errorf("tide: Stage rescope requires stage/name, --expected-uid, --project-uid, " +
			"--resource-version, --revision, --digest and either --dry-run or --force")
	}
	req := &tidev1.StageRescope{RequestID: o.RequestID,
		From:       tidev1.StageRevisionKey{Revision: o.Revision, PlanDigest: o.Digest},
		ToRevision: o.ToRevision, Mode: o.Mode, Reason: o.Reason, RequestedAt: metav1.Now()}
	if err := json.Unmarshal([]byte(o.Replacement), &req.Replacement); err != nil {
		return fmt.Errorf("invalid --replacement: %w", err)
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
	ctx := cmd.Context()
	var scope tidev1.Stage
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &scope); err != nil {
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
		fmt.Fprintln(cmd.OutOrStdout(), "Rescope already requested.")
		return nil
	}
	if scope.ResourceVersion != o.Version {
		return fmt.Errorf("tide: Stage snapshot changed, inspect again")
	}
	branch, consumers, err := stage.RescopeTargets(ctx, c, &scope, req)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s revision %d → %d (%s) affects %d Stage(s) and %d Task(s).\n",
		target, o.Revision, o.ToRevision, o.Mode, len(branch.Stages), len(branch.Tasks))
	for _, consumer := range consumers {
		fmt.Fprintf(cmd.OutOrStdout(), "%s requires prerequisite revalidation.\n", consumer)
	}
	patch := func(work context.Context, options ...client.PatchOption) error {
		next := scope.DeepCopy()
		next.Spec.Rescope = req
		return c.Patch(work, next, client.MergeFromWithOptions(&scope, client.MergeFromWithOptimisticLock{}), options...)
	}
	if o.DryRun {
		return patch(ctx, client.DryRunAll)
	}
	store := stage.AdmissionLeaseStore{Reader: c, Writer: c}
	lease, err := store.AcquireForOperator(ctx, branch.Project, string(uuid.NewUUID()))
	if err != nil {
		return err
	}
	return lease.Run(ctx, func(work context.Context) error {
		current, _, err := stage.RescopeTargets(work, c, &scope, req)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(work, current.Project); err != nil {
			return err
		}
		return patch(work)
	})
}
