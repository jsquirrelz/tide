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

package operator

import (
	"context"
	"errors"
	"fmt"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageWriteAttempts bounds the rereads one operator write makes while a
// running Stage's controller keeps writing its status. A reconcile writes
// status in bursts, so each reread waits a little longer.
const StageWriteAttempts = 5

var stageWriteBackoff = 200 * time.Millisecond

// WriteFenced runs write against a fresh read of the Stage that passes fence.
// When write fails and a reread shows the Stage moved while the fence still
// holds, a status write raced this attempt, through the write's optimistic
// lock or a snapshot check inside write: read again, up to StageWriteAttempts.
// An observation race inside write (stage.ErrObservationChanged), such as a
// Project inventory read that saw the Project's status move, is the same race
// on another object, and also reads again. A changed fence ends the write instead.
func WriteFenced(ctx context.Context, c client.Client, key client.ObjectKey,
	fence, write func(*tidev1.Stage) error,
) error {
	var failed error
	for attempt := range StageWriteAttempts {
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

// RequireStageProject refuses a Project of the removed fixed hierarchy. The
// controller never reconciles one (LegacyTopologyUnsupported), so a mutating
// verb acting on it would record intent nothing will ever read. Deletion via
// `tide cancel` stays available.
func RequireStageProject(p *tidev1.Project) error {
	if p.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
		return nil
	}
	return fmt.Errorf("tide: project %q uses the removed Milestone/Phase/Plan/Wave hierarchy (%s); "+
		"recreate it with spec.topologyMode: stages, or delete it with tide cancel",
		p.Name, tidev1.ReasonLegacyTopologyUnsupported)
}
