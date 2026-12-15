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
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerificationLoopMember binds one original execution intent to its loop. The
// charge remains in the role's immutable settlement archive, never this record.
type VerificationLoopMember struct {
	Role        string                  `json:"role"`
	Owner       tidev1.ScopeRef         `json:"owner"`
	ID          string                  `json:"id"`
	Input       tidev1.StageArtifactRef `json:"input"`
	Attempt     int32                   `json:"attempt"`
	RequestedAt metav1.Time             `json:"requestedAt"`
	RepairOf    string                  `json:"repairOf,omitempty"`
	PlannerID   string                  `json:"plannerID,omitempty"`
	ExecutorID  string                  `json:"executorID,omitempty"`
}

// VerificationLoopEvent adds exactly one member to an immutable sequence. The
// first independent evaluator identifies the loop; parent references preserve
// its history without an independently mutable financial or membership tally.
type VerificationLoopEvent struct {
	Version   int                      `json:"version"`
	Namespace string                   `json:"namespace"`
	Project   tidev1.ScopeRef          `json:"project"`
	Stage     tidev1.ScopeRef          `json:"stage"`
	LoopID    string                   `json:"loopID"`
	Sequence  int                      `json:"sequence"`
	Previous  *tidev1.StageArtifactRef `json:"previous,omitempty"`
	Member    VerificationLoopMember   `json:"member"`
}

// VerificationLoopWriter requires current original-Project Lease and source
// intent checks before and after native create-only publication. A record grants
// no reservation, Job, settlement or accepted disposition by itself.
type VerificationLoopWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error
}

// NewVerificationLoopEvent binds the first evaluator's already retained intent.
// Append separately proves that new membership precedes reservation and work.
func NewVerificationLoopEvent(scope *tidev1.Stage) (*VerificationLoopEvent, error) {
	if scope == nil || scope.Status.VerificationExecution == nil {
		return nil, fmt.Errorf("verification loop requires its independent intent")
	}
	e := scope.Status.VerificationExecution
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	event := &VerificationLoopEvent{Version: 1, Namespace: scope.Namespace, Project: scope.Spec.ProjectRef,
		Stage: owner, LoopID: e.ID, Sequence: 1, Member: VerificationLoopMember{Role: "outcome", Owner: owner,
			ID: e.ID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt}}
	return event, validateVerificationLoopEvent(event)
}

// Members returns detached original intents, never inferred descendant history.
func (l *VerificationLoop) Members() []VerificationLoopMember {
	if l == nil {
		return nil
	}
	result := make([]VerificationLoopMember, len(l.events))
	for i := range l.events {
		result[i] = l.events[i].Member
	}
	return result
}

// CheckInitialOutcome authenticates the first live verifier against its retained
// membership. Financial and stopped-work coverage remain caller obligations.
func (l *VerificationLoop) CheckInitialOutcome(scope *tidev1.Stage) error {
	event, err := NewVerificationLoopEvent(scope)
	if err != nil {
		return err
	}
	if l == nil || len(l.events) != 1 || l.events[0].Namespace != event.Namespace ||
		l.events[0].Project != event.Project || l.events[0].Stage != event.Stage || l.events[0].LoopID != event.LoopID ||
		!sameVerificationLoopMember(l.events[0].Member, event.Member) {
		return fmt.Errorf("initial outcome differs from retained loop membership")
	}
	return nil
}

func sameVerificationLoopMember(a, b VerificationLoopMember) bool {
	if !a.RequestedAt.Equal(&b.RequestedAt) {
		return false
	}
	a.RequestedAt = b.RequestedAt
	return a == b
}
