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
