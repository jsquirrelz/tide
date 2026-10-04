package git

import (
	"context"
	"fmt"
)

// RetainStageAcceptance publishes an immutable acceptance reference with native
// create-only CAS. The caller authenticates evidence and original Lease authority.
func RetainStageAcceptance(ctx context.Context, repoPath, ownerUID, id, commit string) error {
	if ownerUID == "" || len(ownerUID) > 128 || !stageOutcomeName.MatchString(id) ||
		!taskAttemptCommit.MatchString(commit) {
		return fmt.Errorf("stage acceptance requires bounded owner, native outcome identity and exact commit")
	}
	return retainStageSettlement(ctx, repoPath, ownerUID, id, commit, "refs/tide/stage-acceptances/")
}
