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
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const disputeAnnotation = "tideproject.k8s/task-dispute-repair"

// TaskDispute selects observations from a single independently checked draft.
// The explanation is operator evidence, never a change to the approved Task.
type TaskDispute struct {
	Target       VerificationTarget `json:"target"`
	OutputSHA256 string             `json:"outputSHA256"`
	Paths        []string           `json:"paths"`
	Reason       string             `json:"reason"`
}

func (d TaskDispute) Validate() error {
	t := d.Target
	if t.UID == "" || t.ProjectUID == "" || t.StageUID == "" || t.Revision < 1 || t.ExecutionID == "" || !validDigest(t.Digest) || !validDigest(d.OutputSHA256) {
		return fmt.Errorf("supply the exact verification resume identifiers and check output SHA-256")
	}
	if len(d.Paths) == 0 || len(d.Paths) > taskRepairFindingsMaxCount || strings.TrimSpace(d.Reason) == "" || !boundedText(d.Reason, 1200) || len(d.Reason) > 1200 || strings.IndexFunc(d.Reason, unicode.IsControl) >= 0 {
		return fmt.Errorf("provide 1 to 32 disputed paths and a single-line reason up to 1200 bytes")
	}
	for i, path := range d.Paths {
		if !validProposalPath(path) || slices.Contains(d.Paths[:i], path) {
			return fmt.Errorf("disputed paths must be distinct relative file names")
		}
	}
	return nil
}

func (d TaskDispute) checkTask(task *tidev1.Task) error {
	if err := d.Validate(); err != nil {
		return err
	}
	target, err := verificationTarget(task)
	if err != nil || target != d.Target || !task.DeletionTimestamp.IsZero() || task.Spec.Culled != nil || task.Spec.Tidepool != nil || TaskAcceptancePublished(task) {
		return fmt.Errorf("expected the current unaccepted Task and exact check")
	}
	check := CurrentTaskCheck(task)
	halt := meta.FindStatusCondition(task.Status.Conditions, tidev1.ConditionVerifyHalt)
	if check == nil || !check.Settled || check.Output.SHA256 != d.OutputSHA256 || halt == nil || halt.ObservedGeneration != task.Generation || halt.Status != metav1.ConditionFalse || halt.Reason != VerificationResolved {
		return fmt.Errorf("requires the settled check hash and an exact tide resume of its verification hold")
	}
	for _, path := range d.Paths {
		if !slices.Contains(task.Spec.DeclaredOutputPaths, path) {
			return fmt.Errorf("each disputed path must be a declared Task output")
		}
	}
	return nil
}

// RequestTaskRepair records intent only. Even a successful dry run cannot
// authenticate Git receipts. The controller does that under the Project lease.
func RequestTaskRepair(ctx context.Context, c client.Client, key client.ObjectKey, d TaskDispute, dry bool) error {
	if err := d.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return retry.OnError(retry.DefaultBackoff, resumeRaced, func() error {
		var task tidev1.Task
		if err := c.Get(ctx, key, &task); err != nil {
			return err
		}
		if string(task.UID) != d.Target.UID || task.Spec.ProjectRef == nil || task.Spec.ProjectRef.UID != d.Target.ProjectUID || !task.DeletionTimestamp.IsZero() {
			return fmt.Errorf("the Task or Project identity changed")
		}
		previous := task.Annotations[disputeAnnotation]
		if previous == string(raw) && !dry {
			return nil
		}
		if task.Annotations[challengeAnnotation] != "" {
			return fmt.Errorf("conflicting independent challenge")
		}
		if err := d.checkTask(&task); err != nil {
			return err
		}
		if previous != "" && previous != string(raw) {
			var old TaskDispute
			if json.Unmarshal([]byte(previous), &old) != nil || old.Target.ExecutionID == d.Target.ExecutionID {
				return fmt.Errorf("another repair request already exists for this check")
			}
		}
		p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: task.Spec.ProjectRef.Name, Namespace: task.Namespace, UID: types.UID(d.Target.ProjectUID)}}
		inv, err := ReadProjectInventory(ctx, c, p)
		if err != nil {
			return err
		}
		if err := inv.checkVerificationResume(&task, d.Target); err != nil {
			return err
		}
		if task.Status.StageExecution.Attempt >= TaskAttemptLimit(inv.Project) {
			return fmt.Errorf("the Task attempt limit is exhausted")
		}
		if dry {
			return nil
		}
		before := task.DeepCopy()
		if task.Annotations == nil {
			task.Annotations = map[string]string{}
		}
		task.Annotations[disputeAnnotation] = string(raw)
		return c.Patch(ctx, &task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
	})
}
