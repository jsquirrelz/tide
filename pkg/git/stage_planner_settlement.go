package git

import (
	"context"
	"fmt"
	"regexp"
)

var stagePlannerName = regexp.MustCompile(`^tide-stage-plan-[a-f0-9]{40}$`)

// RetainStagePlannerSettlement uses the same create-only native Git fence as
// outcome archives, in a separate role namespace. The producer authenticates
// exact charge, retained ancestry and the original Project Lease.
func RetainStagePlannerSettlement(ctx context.Context, repoPath, ownerUID, id, commit string) error {
	if ownerUID == "" || len(ownerUID) > 128 || !stagePlannerName.MatchString(id) ||
		!taskAttemptCommit.MatchString(commit) {
		return fmt.Errorf("stage planner settlement requires bounded owner, native identity and exact commit")
	}
	return retainStageSettlement(ctx, repoPath, ownerUID, id, commit, "refs/tide/stage-planner-settlements/")
}
