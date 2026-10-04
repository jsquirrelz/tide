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
		if p.Evidence != evidenceAccepted || p.Revision < 1 || !validBoundScope(p.Target) || p.Target.UID == input.Task.UID || ref.Path != outcomeChildAcceptancePath(p.Target.Kind) || ref.SourceUID != p.Target.UID || !boundedText(ref.ExecutionID, 253) || !validRootCommit(ref.Commit) || !validDigest(ref.SHA256) || !validRootCommit(snapshot.IntegratedCommit) {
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
