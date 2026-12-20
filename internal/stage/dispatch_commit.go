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

package stage

import (
	"context"
	"errors"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DispatchCommitGrace bounds each request of a dispatch commit unit after its
// caller is cancelled. The unit is the execution update that records the
// dispatch start and the Job Create that completes it, so after a cancellation
// it spends at most twice this grace. That sum must stay inside the manager's
// graceful shutdown timeout, so a draining manager finishes the unit before it
// exits, and inside the time a Project admission Lease outlives its holder's
// last renewal attempt (a third of its 30-second default duration), so no
// replacement can acquire the Lease and settle the attempt while it runs.
const DispatchCommitGrace = 3 * time.Second

var errDispatchCommitGraceExpired = errors.New("dispatch commit grace expired after cancellation")

// DispatchCommitContext returns the context for one request of a dispatch
// commit unit. It keeps ctx's values and, while ctx is live, adds no deadline.
// Once ctx is done it allows the request DispatchCommitGrace more: a manager
// shutdown cancels every reconcile, and a dispatch start whose update response
// or Job Create is cut off by it settles as a lost, fully charged attempt. A
// request still running when the grace expires fails as an uncertain response.
func DispatchCommitContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return dispatchCommitContext(ctx, DispatchCommitGrace)
}

func dispatchCommitContext(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	commit, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-commit.Done():
		case <-timer.C:
			cancel(errDispatchCommitGraceExpired)
		}
	})
	return commit, func() {
		stop()
		cancel(context.Canceled)
	}
}

// updateExecution writes an execution record. A commit-point update opens the
// dispatch commit unit: a cancellation that arrived before it leaves the
// attempt unstarted, and one that arrives while it is in flight cannot make
// its outcome uncertain.
func updateExecution(ctx context.Context, status client.SubResourceWriter, obj client.Object, commit bool) error {
	if !commit {
		return status.Update(ctx, obj)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	commitCtx, cancel := DispatchCommitContext(ctx)
	defer cancel()
	return status.Update(commitCtx, obj)
}
