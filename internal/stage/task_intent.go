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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskIntentWriter retains exact input before publishing a Requested executor.
// Check owns fresh inputs, prerequisite evidence, all dispatch gates and the
// Project Lease. This writer creates neither a reservation nor a Job.
type TaskIntentWriter struct {
	Reader                  client.Reader
	Status                  client.SubResourceWriter
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Task, *TaskInput) error
}

func (w TaskIntentWriter) Ensure(ctx context.Context, expected *tidev1.Task, input *TaskInput, attempt int32, requestedAt metav1.Time) (*tidev1.Task, error) {
	if w.Reader == nil || w.Status == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("task intent requires observed identity and authoritative checks")
	}
	raw, err := encodeTaskInput(input)
	if err != nil {
		return nil, err
	}
	input, err = DecodeTaskInput(raw)
	if err != nil {
		return nil, err
	}
	artifacts := TaskInputWriter{Reader: w.Reader, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: w.Check}
	store := TaskExecutionStore{Repository: w.Repository, Reader: w.Reader, Status: w.Status, Check: func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskExecution) error {
		return artifacts.check(ctx, current, input)
	}}
	current, err := store.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := artifacts.check(ctx, current, input); err != nil {
		return nil, err
	}
	if previous := current.Status.StageExecution; previous != nil && previous.Attempt == attempt {
		if err := w.recover(ctx, current, input, raw); err != nil {
			return nil, err
		}
		if err := artifacts.check(ctx, current, input); err != nil {
			return nil, err
		}
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("task changed before execution intent")
	}
	if err := validatePlannerAttemptNumber(taskExecutionReceipt(current.Status.StageExecution), attempt); err != nil {
		return nil, err
	}
	ref, err := artifacts.Persist(ctx, current, input)
	if err != nil {
		return nil, err
	}
	execution, err := NewTaskExecution(current, ref, attempt, requestedAt)
	if err != nil {
		return nil, err
	}
	return store.Write(ctx, current, execution)
}

func (w TaskIntentWriter) recover(ctx context.Context, current *tidev1.Task, input *TaskInput, raw []byte) error {
	record := current.Status.StageExecution
	if err := validateTaskExecution(current, record); err != nil {
		return err
	}
	stored, err := ReadTaskInputArtifact(ctx, w.Repository, input.Task, record.Input)
	if err != nil {
		return err
	}
	actual, err := encodeTaskInput(stored)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, raw) {
		return fmt.Errorf("task attempt input differs from retained snapshot")
	}
	return nil
}
