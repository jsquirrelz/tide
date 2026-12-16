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
	"fmt"
	"io"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageRevisionOptions struct {
	UID, ProjectUID, Version, Digest string
	Revision                         int64
}

func cullStage(ctx context.Context, c client.Client, ns, target string, o stageRevisionOptions,
	force, dryRun bool, reason string, out io.Writer,
) error {
	name, ok := strings.CutPrefix(target, "stage/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 || o.UID == "" || o.ProjectUID == "" ||
		o.Version == "" || o.Revision < 1 || !approvalDigest(o.Digest) || strings.TrimSpace(reason) == "" {
		return fmt.Errorf("tide: Stage cull requires stage/name, --reason, --revision, --digest, " +
			"--expected-uid, --project-uid and --resource-version")
	}
	var scope tidev1.Stage
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &scope); err != nil {
		return err
	}
	if string(scope.UID) != o.UID || scope.Spec.ProjectRef.UID != o.ProjectUID || scope.ResourceVersion != o.Version ||
		!scope.DeletionTimestamp.IsZero() {
		return fmt.Errorf("tide: Stage snapshot or Project identity changed, inspect again")
	}
	request := &tidev1.StageCull{
		Target: tidev1.StageRevisionKey{Revision: o.Revision, PlanDigest: o.Digest},
		Reason: reason, RequestedAt: metav1.Now(),
	}
	targets, err := stage.CullTargets(ctx, c, &scope, request)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Stage %s revision %d includes %d Stage(s) and %d Task(s). "+
		"Dependents outside this branch keep their evidence and require rescope.\n",
		target, o.Revision, len(targets.Stages), len(targets.Tasks))
	if prior := scope.Spec.Cull; prior != nil {
		if prior.Target != request.Target || prior.Reason != request.Reason {
			return fmt.Errorf("tide: a different cull is already recorded")
		}
		fmt.Fprintln(out, "Cull already requested for this revision.")
		return nil
	}
	if dryRun {
		return nil
	}
	if !force {
		return fmt.Errorf("tide: ending this Stage revision is irreversible, use --force to confirm")
	}
	store := stage.AdmissionLeaseStore{Reader: c, Writer: c}
	lease, err := store.AcquireForOperator(ctx, targets.Project, string(uuid.NewUUID()))
	if err != nil {
		return err
	}
	err = lease.Run(ctx, func(work context.Context) error {
		current, err := stage.CullTargets(work, c, &scope, request)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(work, current.Project); err != nil {
			return err
		}
		patch := client.MergeFromWithOptions(scope.DeepCopy(), client.MergeFromWithOptimisticLock{})
		scope.Spec.Cull = request
		return c.Patch(work, &scope, patch)
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Cull requested. Check the Stage for termination and settlement.")
	return nil
}
