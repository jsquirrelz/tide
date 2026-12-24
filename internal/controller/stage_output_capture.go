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

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Capture full runtime transport only after the original execution has stopped.
// The retained artifact then uses the same publication/settlement recovery path.
func (r *StageReconciler) captureStagePlannerOutput(ctx context.Context, expected *tidev1.Stage) (bool, error) {
	if r.Deps.Reservations == nil {
		return true, fmt.Errorf("stage output capture requires reservation storage")
	}
	var project tidev1.Project
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: expected.Namespace, Name: expected.Spec.ProjectRef.Name}, &project); err != nil {
		return true, err
	}
	if expected.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return true, fmt.Errorf("stage output capture Project changed")
	}
	// Capture waits for the original work to stop, which the Stage's Owns(Job)
	// watch reports. Rediscovering running work takes no Project Lease; every
	// check repeats under it before anything is written.
	if err := r.checkStageOutputStopped(ctx, expected); errors.Is(err, errStagePlannerExecutionActive) {
		return true, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "planner-output-capture"}).AcquireForCleanup(ctx, &project, string(uuid.NewUUID()))
	if err != nil {
		return true, err
	}
	missingOutput := false
	err = lease.Run(ctx, func(workCtx context.Context) error {
		check := func(ctx context.Context) error {
			if err := lease.Check(ctx); err != nil {
				return err
			}
			if err := (stagePlannerJobStarter{Reader: r.APIReader}).fence(ctx, expected); err != nil {
				return err
			}
			if !slices.Contains(expected.Finalizers, budget.StageAccountingFinalizer) {
				return fmt.Errorf("stage output capture lacks accounting protection")
			}
			return r.checkStageOutputStopped(ctx, expected)
		}
		if err := check(workCtx); err != nil {
			return err
		}
		out, err := r.readStageCompletionOutput(workCtx, expected)
		if err != nil {
			missingOutput = errors.Is(err, errStageOutputJobMissing)
			return err
		}
		repo, err := r.stageRepository(expected)
		if err != nil {
			return err
		}
		rawInput, err := stageadmission.ReadGitManifest(workCtx, repo, expected.Status.PlannerExecution.Input, nil)
		if err != nil {
			return err
		}
		input, err := stageadmission.DecodePlannerInput(rawInput)
		if err != nil {
			return err
		}
		endpoint := input.Provider.Endpoint
		if endpoint != nil && (out.Usage.EndpointName != endpoint.Name || out.Usage.EndpointDigest != endpoint.Digest || out.Usage.CostSource == "") {
			out, err = r.unknownStageTerminalOutput(workCtx, expected)
			if err != nil {
				return err
			}
			if out.Usage.EndpointName != endpoint.Name || out.Usage.EndpointDigest != endpoint.Digest {
				return fmt.Errorf("stage fallback endpoint differs from retained input")
			}
		}
		name, email := resolveAgentIdentity(&project, r.Deps.HelmProviderDefaults)
		ref, err := (stageadmission.PlannerOutputWriter{Repository: repo, Stage: expected, AuthorName: name, AuthorEmail: email, CheckCurrent: check}).Persist(workCtx, out)
		if err != nil {
			return err
		}
		return r.settleStagePlannerOutput(workCtx, expected, &project, ref, out, lease)
	})
	if missingOutput {
		return false, nil
	}
	return true, err
}
