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
	"testing"
	"time"
)

type dispatchCommitKey struct{}

// Serial: its 20 ms window fails under parallel load.
func TestDispatchCommitContextOutlivesCancellationForGrace(t *testing.T) {
	parent, cancel := context.WithCancel(context.WithValue(context.Background(), dispatchCommitKey{}, "kept"))
	commit, done := dispatchCommitContext(parent, 50*time.Millisecond)
	defer done()
	if _, ok := commit.Deadline(); ok || commit.Value(dispatchCommitKey{}) != "kept" {
		t.Fatal("live caller's commit context gained a deadline or lost its values")
	}
	cancel()
	select {
	case <-commit.Done():
		t.Fatal("caller cancellation cut off a committed request")
	case <-time.After(20 * time.Millisecond):
	}
	select {
	case <-commit.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("commit grace did not expire")
	}
	if !errors.Is(context.Cause(commit), errDispatchCommitGraceExpired) {
		t.Fatalf("got cause %v", context.Cause(commit))
	}
}

func TestDispatchCommitContextReleasesWithItsRequest(t *testing.T) {
	t.Parallel()
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	commit, done := dispatchCommitContext(parent, time.Hour)
	done()
	if !errors.Is(commit.Err(), context.Canceled) {
		t.Fatal("finished request left its commit context live")
	}
	cancel()
}

// The commit unit is two requests (the dispatch start update and the Job
// Create). After a cancellation it must finish while the Project admission
// Lease, which renews every third of its duration, cannot yet be taken over.
func TestDispatchCommitUnitFitsInsideAdmissionLeaseRemainder(t *testing.T) {
	t.Parallel()
	if remainder := defaultAdmissionLeaseDuration / 3; 2*DispatchCommitGrace >= remainder {
		t.Fatalf("commit unit %s outlasts the admission Lease remainder %s", 2*DispatchCommitGrace, remainder)
	}
}
