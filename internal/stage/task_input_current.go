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
	"bytes"
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyCurrentTaskInput compares the retained attempt snapshot to fresh
// containing admission, approvals, policy, prompt, accepted prerequisites, base
// and runtime inputs.
// Runtime arguments must come from current configuration, not the saved input.
// This read-only check does not establish holds, capacity, financial authority,
// or the caller's Project Lease. Prerequisite receipts are reread in NewTaskInput.
func VerifyCurrentTaskInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) (*TaskInput, error) {
	return verifyCurrentTaskInput(ctx, reader, repo, expected, provider, image, caps, false)
}

// VerifyTaskExecutorInput compares the retained execution to a fresh
// NewTaskExecutorInput. It requires the same external Lease and budget checks.
func VerifyTaskExecutorInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) (*TaskInput, error) {
	return verifyCurrentTaskInput(ctx, reader, repo, expected, provider, image, caps, true)
}

func verifyCurrentTaskInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps, executor bool) (*TaskInput, error) {
	if reader == nil || repo == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Status.StageExecution == nil {
		return nil, fmt.Errorf("current Task input requires observed execution and authoritative storage")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if err := FenceVersion("task execution changed during current input verification", expected, &current, current.DeletionTimestamp.IsZero() && apiequality.Semantic.DeepEqual(current.Status.StageExecution, expected.Status.StageExecution)); err != nil {
		return nil, err
	}
	if err := validateTaskExecution(&current, current.Status.StageExecution); err != nil {
		return nil, err
	}
	owner := tidev1.ScopeRef{Kind: kindTask, Name: current.Name, UID: string(current.UID)}
	stored, err := ReadTaskInputArtifact(ctx, repo, owner, current.Status.StageExecution.Input)
	if err != nil {
		return nil, err
	}
	var source *TaskRepairSource
	if repair := stored.Repair; repair != nil {
		source = &TaskRepairSource{ExecutorID: repair.ExecutorID, CheckID: repair.CheckID, Attempt: current.Status.StageExecution.Attempt - 1, version: stored.Version, retained: repair.Findings}
	}
	fresh, err := newTaskInput(ctx, reader, repo, &current, provider, image, caps, executor, source, stored.Version)
	if err != nil {
		return nil, err
	}
	wanted, err := encodeTaskInput(stored)
	if err != nil {
		return nil, err
	}
	actual, err := encodeTaskInput(fresh)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(actual, wanted) {
		return nil, fmt.Errorf("current Task input differs from retained execution snapshot")
	}
	return stored, nil
}
