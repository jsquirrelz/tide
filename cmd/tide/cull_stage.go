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
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageRevisionOptions struct {
	UID, ProjectUID, Digest string
	Revision, Generation    int64
}

// stageWriteAttempts bounds the rereads one operator write makes while a
// running Stage's controller keeps writing its status. A reconcile writes
// status in bursts, so each reread waits a little longer.
const stageWriteAttempts = 5

var stageWriteBackoff = 200 * time.Millisecond

// fence checks what an operator approved at inspection: the Stage incarnation,
// its Project, its spec generation and its admitted revision key. Status
// writes move a running Stage's resourceVersion every few seconds, so the
// resourceVersion is deliberately not part of it.
func (o stageRevisionOptions) fence(scope *tidev1.Stage) error {
	if string(scope.UID) != o.UID || scope.Spec.ProjectRef.UID != o.ProjectUID || !scope.DeletionTimestamp.IsZero() {
		return fmt.Errorf("tide: Stage or Project identity changed")
	}
	if scope.Generation != o.Generation {
		return fmt.Errorf("tide: Stage spec changed since inspection (generation %d, inspected %d), inspect again",
			scope.Generation, o.Generation)
	}
	if admitted := scope.Status.AdmittedRevision; admitted == nil ||
		admitted.Key != (tidev1.StageRevisionKey{Revision: o.Revision, PlanDigest: o.Digest}) {
		return fmt.Errorf("tide: Stage admitted revision changed since inspection, inspect again")
	}
	return nil
}

// writeFencedStage runs write against a fresh read of the Stage that passes
// the admitted-revision fence.
func (o stageRevisionOptions) writeFencedStage(ctx context.Context, c client.Client, key client.ObjectKey,
	write func(*tidev1.Stage) error,
) error {
	return writeFenced(ctx, c, key, o.fence, write)
}

// writeFenced runs write against a fresh read of the Stage that passes fence.
// When write fails and a reread shows the Stage moved while the fence still
// holds, a status write raced this attempt, through the write's optimistic
// lock or a snapshot check inside write: read again, up to stageWriteAttempts.
// An observation race inside write (stage.ErrObservationChanged), such as a
// Project inventory read that saw the Project's status move, is the same race
// on another object, and also reads again. A changed fence ends the write instead.
func writeFenced(ctx context.Context, c client.Client, key client.ObjectKey,
	fence, write func(*tidev1.Stage) error,
) error {
	var failed error
	for attempt := range stageWriteAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return errors.Join(failed, ctx.Err())
			case <-time.After(time.Duration(attempt) * stageWriteBackoff):
			}
		}
		var scope tidev1.Stage
		if err := c.Get(ctx, key, &scope); err != nil {
			return err
		}
		if err := fence(&scope); err != nil {
			return err
		}
		if failed = write(&scope); failed == nil {
			return nil
		}
		if errors.Is(failed, stage.ErrObservationChanged) {
			continue
		}
		var moved tidev1.Stage
		if err := c.Get(ctx, key, &moved); err != nil || moved.ResourceVersion == scope.ResourceVersion {
			return failed
		}
		if err := fence(&moved); err != nil {
			return err
		}
	}
	return failed
}

func cullStage(ctx context.Context, c client.Client, ns, target string, o stageRevisionOptions,
	force, dryRun bool, reason string, out io.Writer,
) error {
	name, ok := strings.CutPrefix(target, "stage/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 || o.UID == "" || o.ProjectUID == "" ||
		o.Generation < 1 || o.Revision < 1 || !approvalDigest(o.Digest) || strings.TrimSpace(reason) == "" {
		return fmt.Errorf("tide: Stage cull requires stage/name, --reason, --revision, --digest, " +
			"--expected-uid, --project-uid and --generation")
	}
	key := client.ObjectKey{Namespace: ns, Name: name}
	request := &tidev1.StageCull{
		Target: tidev1.StageRevisionKey{Revision: o.Revision, PlanDigest: o.Digest},
		Reason: reason, RequestedAt: metav1.Now(),
	}
	var scope tidev1.Stage
	var targets *stage.ProjectInventory
	err := o.writeFencedStage(ctx, c, key, func(current *tidev1.Stage) (err error) {
		scope = *current
		targets, err = stage.CullTargets(ctx, c, current, request)
		return err
	})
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
	store := stage.AdmissionLeaseStore{Reader: c, Writer: c, Site: "operator-cull"}
	lease, err := store.AcquireForOperator(ctx, targets.Project, string(uuid.NewUUID()))
	if err != nil {
		return err
	}
	err = lease.Run(ctx, func(work context.Context) error {
		return o.writeFencedStage(work, c, key, func(current *tidev1.Stage) error {
			latest, err := stage.CullTargets(work, c, current, request)
			if err != nil {
				return err
			}
			if err := lease.CheckProject(work, latest.Project); err != nil {
				return err
			}
			patch := client.MergeFromWithOptions(current.DeepCopy(), client.MergeFromWithOptimisticLock{})
			current.Spec.Cull = request
			return c.Patch(work, current, patch)
		})
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Cull requested. Check the Stage for termination and settlement.")
	return nil
}
