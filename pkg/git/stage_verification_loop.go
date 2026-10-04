package git

import (
	"context"
	"fmt"
	"strconv"
)

// RetainStageVerificationLoopEvent seals one sequence slot with native Git's
// create-only CAS. The caller owns execution, predecessor and Lease checks.
func RetainStageVerificationLoopEvent(
	ctx context.Context, repoPath, stageUID, loopID string, sequence int, commit string,
) error {
	if stageUID == "" || len(stageUID) > 128 || !stageOutcomeName.MatchString(loopID) ||
		sequence < 1 || sequence > 4096 || !taskAttemptCommit.MatchString(commit) {
		return fmt.Errorf("verification loop requires bounded identity, sequence and exact commit")
	}
	return retainStageSettlement(ctx, repoPath, stageUID+"\x00"+loopID, strconv.Itoa(sequence), commit,
		"refs/tide/stage-verification-loops/")
}
