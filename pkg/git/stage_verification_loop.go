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
