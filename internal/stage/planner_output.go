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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrPlannerOutputMissing means the direct retained-reference lookup found no receipt.
var ErrPlannerOutputMissing = errors.New("planner output receipt absent")

// PlannerOutputWriter retains terminal transport, not an accepted plan.
// CheckCurrent owns original stopped Job, execution and Project Lease authority.
type PlannerOutputWriter struct {
	Repository              *gogit.Repository
	Stage                   *tidev1.Stage
	AuthorName, AuthorEmail string
	CheckCurrent            func(context.Context) error
}

func plannerOutputScope(scope *tidev1.Stage) *retainedOutputScope {
	if scope == nil {
		return nil
	}
	return &retainedOutputScope{ObjectMeta: scope.ObjectMeta, Execution: scope.Status.PlannerExecution, Kind: "Stage", ReferenceNamespace: "stage-outputs"}
}

func (w PlannerOutputWriter) Persist(ctx context.Context, out dispatch.EnvelopeOut) (*tidev1.StageArtifactRef, error) {
	return (retainedOutputWriter{Repository: w.Repository, Scope: plannerOutputScope(w.Stage), AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: w.CheckCurrent}).Persist(ctx, out)
}

// ReadPlannerOutput verifies retained identity, lineage and exact receipt bytes.
func ReadPlannerOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, ref tidev1.StageArtifactRef) (dispatch.EnvelopeOut, error) {
	return readRetainedOutput(ctx, repo, plannerOutputScope(scope), ref)
}

func decodePlannerOutput(raw []byte, scope *tidev1.Stage) (dispatch.EnvelopeOut, error) {
	return decodeRetainedOutput(raw, plannerOutputScope(scope))
}

// RecoverPlannerOutput finds output retained before its status publication.
func RecoverPlannerOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*tidev1.StageArtifactRef, dispatch.EnvelopeOut, error) {
	ref, out, err := recoverRetainedOutput(ctx, repo, plannerOutputScope(scope))
	if errors.Is(err, errRetainedOutputMissing) {
		err = ErrPlannerOutputMissing
	}
	return ref, out, err
}
