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

// TaskCheckIntentWriter retains exact independent input before Requested status.
// Check owns current configuration/contract, all admission gates and the original
// Project Lease. It creates no reservation or Job and never changes the executor.
type TaskCheckIntentWriter struct {
	Reader                  client.Reader
	Status                  client.SubResourceWriter
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Task, *TaskCheckInput) error
}

func (w TaskCheckIntentWriter) Ensure(ctx context.Context, expected *tidev1.Task, input *TaskCheckInput, attempt int32, requestedAt metav1.Time) (*tidev1.Task, error) {
	if w.Reader == nil || w.Status == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("task check intent requires observed identity and authoritative checks")
	}
	raw, err := encodeTaskCheckInput(input)
	if err != nil {
		return nil, err
	}
	input, err = DecodeTaskCheckInput(raw)
	if err != nil {
		return nil, err
	}
	artifacts := TaskCheckInputWriter{Reader: w.Reader, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: w.Check}
	store := TaskCheckExecutionStore{Reader: w.Reader, Status: w.Status, Repository: w.Repository, Check: func(ctx context.Context, current *tidev1.Task, next *tidev1.StageTaskCheckExecution) error {
		if _, err := input.Envelope(next); err != nil {
			return err
		}
		return artifacts.check(ctx, current, input)
	}}
	current, err := store.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := artifacts.check(ctx, current, input); err != nil {
		return nil, err
	}
	if previous := current.Status.StageCheckExecution; previous != nil {
		if previous.Attempt != attempt {
			if attempt != previous.Attempt+1 || !previous.Settled || current.ResourceVersion != expected.ResourceVersion {
				return nil, fmt.Errorf("task check replacement requires current settled predecessor and next counter")
			}
			ref, err := artifacts.Persist(ctx, current, input)
			if err != nil {
				return nil, err
			}
			next, err := NewTaskCheckExecution(current, ref, attempt, requestedAt)
			if err != nil {
				return nil, err
			}
			return store.Write(ctx, current, next)
		}
		stored, err := ReadTaskCheckExecutionInput(ctx, w.Repository, current)
		if err != nil {
			return nil, err
		}
		actual, err := encodeTaskCheckInput(stored)
		if err != nil || !bytes.Equal(actual, raw) {
			return nil, fmt.Errorf("task check intent differs from retained attempt input")
		}
		if err := artifacts.check(ctx, current, input); err != nil {
			return nil, err
		}
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion || attempt != 1 {
		return nil, fmt.Errorf("initial Task check requires current observation and first counter")
	}
	ref, err := artifacts.Persist(ctx, current, input)
	if err != nil {
		return nil, err
	}
	next, err := NewTaskCheckExecution(current, ref, attempt, requestedAt)
	if err != nil {
		return nil, err
	}
	return store.Write(ctx, current, next)
}
