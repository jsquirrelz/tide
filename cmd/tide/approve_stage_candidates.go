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

package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Stage Project discovery only presents snapshots. It never selects or approves
// a candidate. Scan at most 4096 namespace records and display at most 16 entries.
func stageApprovalCandidates(ctx context.Context, c client.Client, project *tidev1.Project) error {
	candidates := make([]string, 0, 16)
	cursor := ""
	seen := make(map[string]bool)
	truncated := false
	for range 32 {
		var list tidev1.StageList
		err := c.List(ctx, &list, client.InNamespace(project.Namespace), client.Limit(128), client.Continue(cursor))
		if err != nil {
			return fmt.Errorf("tide: could not list Stage approval candidates: %w", err)
		}
		if len(list.Items) > 128 {
			return fmt.Errorf("tide: Stage candidate page exceeded the read bound")
		}
		for n := range list.Items {
			stage := &list.Items[n]
			if !isStageApprovalCandidate(stage, project) {
				continue
			}
			if len(candidates) == 16 {
				truncated = true
				break
			}
			candidates = append(candidates, fmt.Sprintf("stage/%s revision %d digest %s UID %s generation %d",
				stage.Name, stage.Spec.Plan.Revision, stage.Spec.Plan.Digest, stage.UID, stage.Generation))
		}
		if truncated || list.Continue == "" {
			cursor = ""
			break
		}
		cursor = list.Continue
		if seen[cursor] {
			return fmt.Errorf("tide: Stage candidate pagination repeated; inspect the Project again")
		}
		seen[cursor] = true
	}
	if cursor != "" {
		return fmt.Errorf("tide: Stage candidate scan reached its page bound; inspect explicit Stage targets")
	}
	var current tidev1.Project
	if err := c.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		return err
	}
	// Project status writes move its resourceVersion while it runs; the listing
	// fences the Project incarnation and spec instead.
	if current.UID != project.UID || current.Generation != project.Generation ||
		!current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("tide: Project changed while listing Stage candidates; inspect again")
	}
	sort.Strings(candidates)
	detail := "No matching unapproved pending Stage revisions were observed."
	if len(candidates) > 0 {
		detail = "Pending Stage snapshots (inspect before approving):\n  " + strings.Join(candidates, "\n  ") +
			fmt.Sprintf("\n  Read one with: tide plan show %s --namespace %s --stage NAME", project.Name, project.Namespace)
	}
	if truncated {
		detail += "\n  More candidates exist; inspect explicit Stage targets."
	}
	return fmt.Errorf("tide: Stage approval requires an explicit stage/name and revision/identity flags. %s", detail)
}

func isStageApprovalCandidate(stage *tidev1.Stage, project *tidev1.Project) bool {
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	if stage.Spec.ProjectRef != ref || stage.Namespace != project.Namespace || stage.UID == "" ||
		stage.ResourceVersion == "" || !stage.DeletionTimestamp.IsZero() || stage.Spec.Plan == nil {
		return false
	}
	options := operator.StageApprovalOptions{Revision: stage.Spec.Plan.Revision, Digest: stage.Spec.Plan.Digest}
	if options.Revision < 1 || !operator.ApprovalDigest(options.Digest) || stageadmission.PlanChangesPending(stage) ||
		operator.ValidateStageApprovalBinding(stage, options) != nil {
		return false
	}
	return !stageadmission.ApprovalMatches(stage, stage.Status.PendingRevision.EffectivePolicyDigest)
}
