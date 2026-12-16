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

// OutcomeIntentWriter retains the exact native input before its independent
// Requested receipt. Check owns the original Project Lease, current sealed
// children, runtime configuration and every non-financial admission gate.
// This creates no reservation, Job, charge or accepted Stage disposition.
type OutcomeIntentWriter struct {
	Reader                  client.Reader
	Status                  client.SubResourceWriter
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   OutcomeInputCheck
	// Replacement also requires the exact immutable predecessor charge archive
	// and fresh original-Lease/stopped-work authority through this callback.
	CheckReplacement func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error
}

func (w OutcomeIntentWriter) Ensure(ctx context.Context, expected *tidev1.Stage, input *OutcomeCheckInput, attempt int32, requestedAt metav1.Time) (*tidev1.Stage, error) {
	if w.Reader == nil || w.Status == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("outcome intent requires observed identity and authoritative checks")
	}
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		return nil, err
	}
	input, err = DecodeOutcomeCheckInput(raw)
	if err != nil {
		return nil, err
	}
	artifacts := OutcomeCheckInputWriter{Reader: w.Reader, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: w.Check}
	store := OutcomeExecutionStore{verificationAttempts: input.Subject.Policy.VerificationAttempts(), Reader: w.Reader, Status: w.Status,
		Check: func(ctx context.Context, current *tidev1.Stage, next *tidev1.StageOutcomeExecution) error {
			if _, err := input.Envelope(next); err != nil {
				return err
			}
			return artifacts.check(ctx, current, input)
		},
		CheckReplacement: func(ctx context.Context, current *tidev1.Stage, next *tidev1.StageOutcomeExecution) error {
			if w.CheckReplacement == nil {
				return fmt.Errorf("outcome intent replacement requires original stopped-work authority")
			}
			if _, _, err := ReadOutcomeExecutionSettlement(ctx, w.Repository, current); err != nil {
				return err
			}
			return w.CheckReplacement(ctx, current.DeepCopy(), next.DeepCopy())
		},
	}
	current, err := store.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := artifacts.check(ctx, current, input); err != nil {
		return nil, err
	}
	if previous := current.Status.VerificationExecution; previous != nil {
		if previous.Attempt == attempt {
			stored, err := ReadOutcomeExecutionInput(ctx, w.Repository, current)
			if err != nil {
				return nil, err
			}
			actual, err := encodeOutcomeCheckInput(stored)
			if err != nil || !bytes.Equal(actual, raw) {
				return nil, fmt.Errorf("outcome intent differs from retained attempt input")
			}
			if err := artifacts.check(ctx, current, input); err != nil {
				return nil, err
			}
			return current, nil
		}
		if attempt != previous.Attempt+1 || !previous.Settled || current.ResourceVersion != expected.ResourceVersion {
			return nil, fmt.Errorf("outcome replacement requires current settled predecessor and next counter")
		}
		if w.CheckReplacement == nil {
			return nil, fmt.Errorf("outcome replacement requires original stopped-work authority")
		}
		if _, _, err := ReadOutcomeExecutionSettlement(ctx, w.Repository, current); err != nil {
			return nil, err
		}
	} else if attempt != 1 || current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("initial outcome intent requires current observation and first counter")
	}
	ref, err := artifacts.Persist(ctx, current, input)
	if err != nil {
		return nil, err
	}
	next, err := NewOutcomeExecution(current, ref, input.Subject.Admission.Key, attempt, requestedAt)
	if err != nil {
		return nil, err
	}
	return store.Write(ctx, current, next)
}
