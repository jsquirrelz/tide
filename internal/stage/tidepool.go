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
	"crypto/sha256"
	"fmt"
	"strconv"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

const (
	tidepoolSiblingRole = "sibling"
	tidepoolReducerRole = "reduce"
)

// Only the reserved grouping labels describe a member. Unrelated labels
// remain mutable. Require presence as well as value, including on solo Tasks.
func sameTidepoolLabels(a, b *tidev1.Task) bool {
	for _, key := range []string{owner.LabelTidepoolGroup, owner.LabelTidepoolRole, owner.LabelTidepoolIndex} {
		av, ap := a.Labels[key]
		bv, bp := b.Labels[key]
		if ap != bp || av != bv {
			return false
		}
	}
	return true
}

// The authored key remains the reducer. A sibling key is deterministic,
// bounded even for a 64-character logical key and private to the expansion.
func tidepoolSiblingKey(key string, index int) string {
	digest := sha256.Sum256([]byte(key))
	return fmt.Sprintf("tidepool-%x-%d", digest[:24], index)
}

// taskMemberKeys checks physical fanout before allocating candidates. It is
// shared by graph preview, admission, recovery and historical seal reads.
func taskMemberKeys(manifest *ChildManifest[TaskProposal], overrides *tidev1.StageLimits) ([]string, error) {
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return nil, err
	}
	if len(manifest.Children) > limits.MaxChildren {
		return nil, fmt.Errorf("task batch exceeds Stage child limit")
	}
	keys := make([]string, 0, len(manifest.Children))
	logical := make(map[string]bool, len(manifest.Children))
	for _, child := range manifest.Children {
		if child.Spec == nil || !boundedText(child.ChildKey, 64) || logical[child.ChildKey] {
			return nil, fmt.Errorf("invalid or duplicate Task child")
		}
		logical[child.ChildKey] = true
		keys = append(keys, child.ChildKey)
	}
	for _, child := range manifest.Children {
		pool := child.Spec.Tidepool
		if pool == nil {
			continue
		}
		if err := validateTaskProposalTidepool(pool); err != nil {
			return nil, err
		}
		if pool.Reduce == nil {
			return nil, fmt.Errorf("task Tidepool proposal requires a reducer")
		}
		if int(pool.N) > limits.MaxChildren-len(keys) || int(pool.N) > limits.MaxDependencies {
			return nil, fmt.Errorf("expanded Tidepool exceeds Stage limits")
		}
		for i := range int(pool.N) {
			key := tidepoolSiblingKey(child.ChildKey, i)
			if logical[key] {
				return nil, fmt.Errorf("generated Tidepool sibling key collision")
			}
			keys = append(keys, key)
		}
	}
	if len(keys) > len(logical) {
		for _, child := range manifest.Children {
			for _, ref := range child.Spec.ExecutionDependencies {
				if ref.ChildKey != "" && !logical[ref.ChildKey] {
					return nil, fmt.Errorf("unknown logical Task prerequisite %q", ref.ChildKey)
				}
			}
		}
	}
	return keys, nil
}

func pendingTaskBatch(project *tidev1.Project, parent *tidev1.Stage, key tidev1.StageRevisionKey, manifest *ChildManifest[TaskProposal]) ([]PendingChildProposal, error) {
	keys, err := taskMemberKeys(manifest, project.Spec.StageLimits)
	if err != nil {
		return nil, err
	}
	out := make([]PendingChildProposal, 0, len(keys))
	for _, child := range manifest.Children {
		task, err := BuildPendingTask(project, parent, key, child)
		if err != nil {
			return nil, err
		}
		deps := child.Spec.ExecutionDependencies
		if pool := task.Spec.Tidepool; pool != nil {
			inputs := make([]ProposalPrerequisite, 0, pool.N)
			for i := range int(pool.N) {
				member := ManifestChild[TaskProposal]{ChildKey: tidepoolSiblingKey(child.ChildKey, i), Spec: child.Spec}
				sibling, err := BuildPendingTask(project, parent, key, member)
				if err != nil {
					return nil, err
				}
				sibling.Spec.Tidepool = nil
				sibling.Spec.Rung = pool.Rung
				if len(pool.SiblingOverrides) > 0 {
					override := pool.SiblingOverrides[i]
					sibling.Spec.DispatchOverride = &override
				}
				sibling.Labels = map[string]string{owner.LabelTidepoolGroup: task.Name, owner.LabelTidepoolRole: tidepoolSiblingRole, owner.LabelTidepoolIndex: strconv.Itoa(i)}
				out = append(out, PendingChildProposal{Pending: sibling, Execution: deps})
				inputs = append(inputs, ProposalPrerequisite{ChildKey: member.ChildKey, Evidence: evidenceAccepted})
			}
			task.Spec.DispatchOverride = nil
			task.Labels = map[string]string{owner.LabelTidepoolGroup: task.Name, owner.LabelTidepoolRole: tidepoolReducerRole}
			deps = inputs
		}
		out = append(out, PendingChildProposal{Pending: task, Execution: deps})
	}
	return out, nil
}
