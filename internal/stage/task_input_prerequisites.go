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
	"fmt"
	"slices"
)

func validateTaskInputPrerequisites(input *TaskInput) error {
	if input.Version < 3 {
		if len(input.Prerequisites) != 0 {
			return fmt.Errorf("historical Task input cannot assert accepted prerequisites")
		}
		return nil
	}
	if len(input.Prerequisites) > 160 {
		return fmt.Errorf("task input prerequisite bound exceeded")
	}
	local := 0
	for n, snapshot := range input.Prerequisites {
		p, ref := snapshot.Prerequisite, snapshot.Acceptance
		source := p.Target
		if snapshot.Winner != nil {
			source = *snapshot.Winner
			if p.Target.Kind != kindTask || source.Kind != kindTask || !validBoundScope(source) || source.UID == input.Task.UID || source.UID == p.Target.UID || source.Name == p.Target.Name {
				return fmt.Errorf("invalid Tidepool prerequisite winner")
			}
		}
		if p.Evidence != evidenceAccepted || p.Revision < 1 || !validBoundScope(p.Target) || p.Target.UID == input.Task.UID || ref.Path != outcomeChildAcceptancePath(p.Target.Kind) || ref.SourceUID != source.UID || !boundedText(ref.ExecutionID, 253) || !validRootCommit(ref.Commit) || !validDigest(ref.SHA256) || !validRootCommit(snapshot.IntegratedCommit) {
			return fmt.Errorf("invalid Task input accepted prerequisite binding")
		}
		if p.Target.Kind == kindStage && slices.ContainsFunc(input.Ancestry, func(a TaskInputAncestor) bool { return a.Stage.UID == p.Target.UID }) {
			return fmt.Errorf("task input cannot depend on an ancestor's acceptance")
		}
		if n > 0 && compareAcceptedPrerequisites(input.Prerequisites[n-1], snapshot) >= 0 {
			return fmt.Errorf("task input prerequisites must be unique and sorted")
		}
		if snapshot.Scope == input.Task {
			if !slices.Contains(input.Spec.ExecutionDependencies, p) {
				return fmt.Errorf("task input accepted prerequisite differs from Task declaration")
			}
			local++
		} else if !slices.ContainsFunc(input.Ancestry, func(entry TaskInputAncestor) bool { return entry.Stage == snapshot.Scope }) {
			return fmt.Errorf("task input prerequisite declaring scope changed")
		}
	}
	if local != len(input.Spec.ExecutionDependencies) {
		return fmt.Errorf("task input lacks accepted evidence for declared prerequisites")
	}
	return nil
}
