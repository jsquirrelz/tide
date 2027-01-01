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
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const challengeAnnotation = "tideproject.k8s/task-check-challenge"

// SourceRange is a one-based inclusive range in a tracked file.
type SourceRange struct {
	Path  string `json:"path"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// TaskChallenge contains only exact identities and selectors. Its durable
// record is the next check's immutable input. The annotation is intent only.
type TaskChallenge struct {
	Target       VerificationTarget `json:"target"`
	OutputSHA256 string             `json:"outputSHA256"`
	Checkpoint   string             `json:"checkpoint"`
	Locations    []SourceRange      `json:"locations,omitempty"`
	Commands     []int              `json:"commands,omitempty"`
}

func (s SourceRange) validate() error {
	if !validProposalPath(s.Path) || !utf8.ValidString(s.Path) || strings.Contains(s.Path, "\\") ||
		strings.IndexFunc(s.Path, unicode.IsControl) >= 0 || len(s.Path) > 512 {
		return fmt.Errorf("expected a relative tracked file path")
	}
	for part := range strings.SplitSeq(s.Path, "/") {
		if strings.EqualFold(part, ".git") {
			return fmt.Errorf("cannot inspect Git metadata")
		}
	}
	if s.Start < 1 || s.End < s.Start || s.End-s.Start >= 200 {
		return fmt.Errorf("select 1 to 200 consecutive lines")
	}
	return nil
}

func (c TaskChallenge) Validate() error {
	t := c.Target
	if t.ProjectUID == "" || t.UID == "" || t.StageUID == "" || t.Revision < 1 || !validDigest(t.Digest) || t.ExecutionID == "" || !validDigest(c.OutputSHA256) || !validRootCommit(c.Checkpoint) {
		return fmt.Errorf("require exact Task, revision, check, output and checkpoint identities")
	}
	if n := len(c.Locations) + len(c.Commands); n < 1 || n > 8 {
		return fmt.Errorf("select 1 to 8 distinct source ranges or command ordinals")
	}
	for i, s := range c.Locations {
		if err := s.validate(); err != nil {
			return err
		}
		if slices.Contains(c.Locations[:i], s) {
			return fmt.Errorf("duplicate source selection")
		}
	}
	for i, n := range c.Commands {
		if n < 1 || n > 18 || slices.Contains(c.Commands[:i], n) {
			return fmt.Errorf("expected distinct one-based command ordinals")
		}
	}
	return nil
}

// PinTaskCheck derives all identifiers from one API read. Both the repository
// reader and the writer separately fence the exact target.
func PinTaskCheck(task *tidev1.Task) (VerificationTarget, error) {
	t, err := verificationTarget(task)
	check := CurrentTaskCheck(task)
	if err != nil || check == nil || !check.Settled || !task.DeletionTimestamp.IsZero() || task.Spec.Culled != nil || task.Spec.Tidepool != nil {
		return VerificationTarget{}, fmt.Errorf("require a current settled Task check")
	}
	return t, nil
}

func checkSelection(ctx context.Context, r client.Reader, task *tidev1.Task, target VerificationTarget, digest string) error {
	t, err := PinTaskCheck(task)
	if err != nil || t != target || task.Status.StageCheckExecution.Output.SHA256 != digest || !validDigest(digest) {
		return fmt.Errorf("selected Task or check output changed")
	}
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: task.Spec.ProjectRef.Name, Namespace: task.Namespace, UID: types.UID(t.ProjectUID)}}
	inv, err := ReadProjectInventory(ctx, r, p)
	if err != nil {
		return err
	}
	return inv.checkVerificationResume(task, t)
}

func (c TaskChallenge) checkTask(task *tidev1.Task, resolved bool) error {
	t, err := PinTaskCheck(task)
	if err != nil || c.Target != t || task.Status.StageCheckExecution.Output.SHA256 != c.OutputSHA256 || TaskAcceptancePublished(task) {
		return fmt.Errorf("require the current unaccepted check")
	}
	h := meta.FindStatusCondition(task.Status.Conditions, tidev1.ConditionVerifyHalt)
	if h == nil || h.ObservedGeneration != task.Generation || ((h.Status != metav1.ConditionFalse || h.Reason != VerificationResolved) &&
		(resolved || h.Status != metav1.ConditionTrue || h.Reason != VerificationBlocked)) {
		return fmt.Errorf("require a verification hold or its exact resolution")
	}
	if raw := task.Annotations[disputeAnnotation]; raw != "" {
		var d TaskDispute
		if json.Unmarshal([]byte(raw), &d) != nil || d.Target.ExecutionID == t.ExecutionID {
			return fmt.Errorf("conflicting repair selection")
		}
	}
	encoded, err := json.Marshal(c)
	if prev, ok := task.Annotations[challengeAnnotation]; err != nil || ok && prev != string(encoded) {
		return fmt.Errorf("another challenge already exists on this Task")
	}
	return c.Validate()
}

func selectedChallenge(task *tidev1.Task) *TaskChallenge {
	var c TaskChallenge
	if raw := task.Annotations[challengeAnnotation]; raw != "" && json.Unmarshal([]byte(raw), &c) == nil &&
		task.Status.StageCheckExecution != nil && task.Status.StageCheckExecution.ID == c.Target.ExecutionID {
		return &c
	}
	return nil
}

// ChallengeRequested only routes resolved disputes. Preparation still needs
// the original settlement, Git objects and an available paid check slot.
func ChallengeRequested(task *tidev1.Task) bool {
	c := selectedChallenge(task)
	return c != nil && c.checkTask(task, true) == nil
}

// RequestTaskChallenge records intent without touching the verification hold.
func RequestTaskChallenge(ctx context.Context, clientAPI client.Client, key client.ObjectKey, c TaskChallenge, dry bool) error {
	if err := c.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return retry.OnError(retry.DefaultBackoff, resumeRaced, func() error {
		var task tidev1.Task
		if err := clientAPI.Get(ctx, key, &task); err != nil {
			return err
		}
		if err := checkSelection(ctx, clientAPI, &task, c.Target, c.OutputSHA256); err != nil {
			return err
		}
		if err := c.checkTask(&task, false); err != nil {
			return err
		}
		if dry || task.Annotations[challengeAnnotation] == string(raw) {
			return nil
		}
		before := task.DeepCopy()
		if task.Annotations == nil {
			task.Annotations = map[string]string{}
		}
		task.Annotations[challengeAnnotation] = string(raw)
		return clientAPI.Patch(ctx, &task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
	})
}
