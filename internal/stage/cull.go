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
	"fmt"
	"strings"
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// CullTargets is a read-only preview. The controller re-reads it under the
// Project Lease and independently checks native membership before stopping work.
func CullTargets(ctx context.Context, reader client.Reader, scope *tidev1.Stage, request *tidev1.StageCull) (*ProjectInventory, error) {
	if request == nil || request.RequestedAt.IsZero() || strings.TrimSpace(request.Reason) == "" || !utf8.ValidString(request.Reason) || utf8.RuneCountInString(request.Reason) > 4096 {
		return nil, fmt.Errorf("stage cull requires a timestamp and a reason of 1 to 4096 characters")
	}
	selected, _, err := revisionTargets(ctx, reader, scope, request.Target)
	return selected, err
}

func revisionTargets(ctx context.Context, reader client.Reader, scope *tidev1.Stage, key tidev1.StageRevisionKey) (*ProjectInventory, *CurrentProjectGraph, error) {
	ancestry, err := ReadAncestry(ctx, reader, scope)
	if err != nil {
		return nil, nil, err
	}
	digest, err := PolicyDigest(ResolvePolicy(ancestry.PolicyLayers()...))
	if err != nil {
		return nil, nil, err
	}
	admitted := scope.Status.AdmittedRevision
	if !AdmissionMatches(scope, digest) || admitted.Key != key || !samePublishedAdmission(admitted, scope.Status.PendingRevision, admitted.Seal) {
		return nil, nil, fmt.Errorf("operation must target the current admitted revision and digest")
	}
	inventory, err := ReadProjectInventory(ctx, reader, ancestry.Project)
	if err != nil {
		return nil, nil, err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return nil, nil, err
	}
	if err := graph.currentMember(string(scope.UID), scope.ResourceVersion, "selected Stage is outside the current graph"); err != nil {
		if errors.Is(err, ErrObservationChanged) {
			return nil, nil, ObservationChanged("selected Stage changed while its branch was read; retry")
		}
		return nil, nil, err
	}
	// Follow ownership only. A prerequisite edge never makes its consumer
	// a member of the selected branch.
	children := make(map[string][]string)
	for _, member := range graph.Scopes {
		children[member.Parent.UID] = append(children[member.Parent.UID], member.Scope.UID)
	}
	selected := map[string]bool{}
	queue := []string{string(scope.UID)}
	for len(queue) > 0 {
		uid := queue[0]
		queue = queue[1:]
		if selected[uid] {
			return nil, nil, fmt.Errorf("repeated ownership in Stage selection")
		}
		selected[uid] = true
		queue = append(queue, children[uid]...)
	}
	result := &ProjectInventory{Project: inventory.Project}
	for _, s := range inventory.Stages {
		if selected[string(s.UID)] {
			result.Stages = append(result.Stages, s)
		}
	}
	for _, t := range inventory.Tasks {
		if selected[string(t.UID)] {
			result.Tasks = append(result.Tasks, t)
		}
	}
	return result, graph, nil
}
