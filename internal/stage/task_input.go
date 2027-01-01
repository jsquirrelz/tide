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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskInputAncestor retains one immutable containment edge for historical attribution.
type TaskInputAncestor struct {
	Stage  tidev1.ScopeRef `json:"stage"`
	Parent tidev1.ScopeRef `json:"parent"`
}

// TaskInput is a credential-free execution snapshot. It retains the complete
// authored Task and the exact admitted prompt bytes, never a mutable PVC read.
// Holds, capability checks, financial admission and durable attempt publication
// remain caller obligations. Dependencies require accepted integration evidence
// before constructing a snapshot.
type TaskInput struct {
	Prerequisites []TaskAcceptedPrerequisite   `json:"prerequisites,omitempty"`
	Ancestry      []TaskInputAncestor          `json:"ancestry,omitempty"`
	Version       int                          `json:"version"`
	Namespace     string                       `json:"namespace"`
	Task          tidev1.ScopeRef              `json:"task"`
	Spec          tidev1.TaskSpec              `json:"spec"`
	ParentPlan    *tidev1.StagePlanBinding     `json:"parentPlan"`
	Admission     *tidev1.StageAdmissionRecord `json:"admission"`
	PromptRef     tidev1.StageArtifactRef      `json:"promptRef"`
	Prompt        string                       `json:"prompt"`
	BaseCommit    string                       `json:"baseCommit"`
	Branch        string                       `json:"branch"`
	Policy        ResolvedPolicy               `json:"policy"`
	Provider      dispatch.ProviderSpec        `json:"provider"`
	Image         string                       `json:"image"`
	Caps          dispatch.Caps                `json:"caps"`
	Draft         *DraftSource                 `json:"draft,omitempty"`
	Repair        *TaskRepair                  `json:"repair,omitempty"`
}

// NewTaskInput verifies current containing admission, approval and executable
// base using an authoritative reader. The snapshot grants no dispatch authority.
func NewTaskInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) (*TaskInput, error) {
	return newTaskInput(ctx, reader, repo, task, provider, image, caps, false, nil, taskInputVersion)
}

// NewTaskExecutorInput also checks holds and every ancestor executor ceiling.
// The caller must hold the Project Lease and separately verify financial
// authority. No observation is shared between calls or across writes.
func NewTaskExecutorInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) (*TaskInput, error) {
	return newTaskInput(ctx, reader, repo, task, provider, image, caps, true, nil, taskInputVersion)
}

// NewTaskRepairInput is NewTaskExecutorInput for the attempt after source.
func NewTaskRepairInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps, source TaskRepairSource) (*TaskInput, error) {
	return newTaskInput(ctx, reader, repo, task, provider, image, caps, true, &source, taskInputVersion)
}

func newTaskInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps, executor bool, source *TaskRepairSource, version int) (*TaskInput, error) {
	return observeNativeRead(ctx, repo, func(observed *gogit.Repository) (*TaskInput, error) {
		return newObservedTaskInput(ctx, reader, observed, task, provider, image, caps, executor, source, version)
	})
}

// One read-only construction shares bounded native proofs across recursive
// prerequisites. Fresh API fences remain inside; native objects and references
// are authenticated before success and retained only for this observation.
func newObservedTaskInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps, executor bool, source *TaskRepairSource, version int) (*TaskInput, error) {
	ctx, _ = withAcceptanceReads(ctx)
	ancestry, inventory, err := readTaskAdmission(ctx, reader, repo, task)
	if err != nil {
		return nil, err
	}
	if err := CheckRequiredApprovals(ancestry); err != nil {
		return nil, err
	}
	base, prerequisites, err := taskExecutionBase(ctx, reader, repo, task, ancestry)
	if err != nil {
		return nil, err
	}
	parent := ancestry.Stages[len(ancestry.Stages)-1]
	prompt, err := readPinnedTaskPrompt(ctx, repo, parent.Spec.Plan.ChildrenManifest.Commit, task.Spec.PromptPath)
	if err != nil {
		return nil, err
	}
	input := &TaskInput{Version: version, Prerequisites: prerequisites, Namespace: task.Namespace, Task: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Spec: *task.Spec.DeepCopy(), ParentPlan: parent.Spec.Plan.DeepCopy(), Admission: parent.Status.AdmittedRevision.DeepCopy(), PromptRef: tidev1.StageArtifactRef{Path: task.Spec.PromptPath, Commit: parent.Spec.Plan.ChildrenManifest.Commit, SHA256: plannerInputDigest(prompt), SourceUID: string(parent.UID)}, Prompt: string(prompt), BaseCommit: base, Branch: ancestry.Project.Status.Git.BranchName, Policy: ResolvePolicy(ancestry.PolicyLayers()...), Provider: provider, Image: image, Caps: caps}
	for _, ancestor := range ancestry.Stages {
		input.Ancestry = append(input.Ancestry, TaskInputAncestor{Stage: tidev1.ScopeRef{Kind: kindStage, Name: ancestor.Name, UID: string(ancestor.UID)}, Parent: ancestor.Spec.ParentRef})
	}
	if err := ValidateTaskAcceptanceContract(input.Spec, input.Policy); err != nil {
		return nil, err
	}
	if version >= taskInputVersion {
		if err = bindDraft(ctx, repo, parent, ancestry.Project.Spec.StageLimits, input); err != nil {
			return nil, err
		}
	}
	if source != nil {
		if input.Repair, err = ReadTaskRepair(ctx, repo, task, *source); err != nil {
			return nil, err
		}
		if err := requireCommitContains(ctx, repo, input.Repair.StartCommit, base); err != nil {
			return nil, fmt.Errorf("task repair start does not contain the Task base: %w", err)
		}
	}
	raw, err := encodeTaskInput(input)
	if err != nil {
		return nil, err
	}
	if executor {
		if err := verifyExecutorSnapshot(ctx, reader, task, ancestry, inventory); err != nil {
			return nil, err
		}
	} else if err := fenceTaskApprovalAncestry(ctx, reader, task, ancestry); err != nil {
		return nil, err
	}
	if err := fenceAcceptedObjects(ctx, reader); err != nil {
		return nil, err
	}
	return DecodeTaskInput(raw)
}

// Use the API member's status even when the caller presents the current UID
// and version. Recheck the entire inventory, including retired executions
// whose settlement may still occupy an ancestor slot.
func verifyExecutorSnapshot(ctx context.Context, reader client.Reader, task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory) error {
	for i := range inventory.Tasks {
		current := &inventory.Tasks[i]
		if current.UID != task.UID {
			continue
		}
		if err := checkTaskExecutionHolds(current, ancestry); err != nil {
			return err
		}
		if err := checkTaskExecutorCapacity(current, ancestry, inventory); err != nil {
			return err
		}
		// Admission already matched Task, Project and ancestor versions
		// against this inventory. Its final fence includes all of them.
		return fenceCapacityInventory(ctx, reader, inventory)
	}
	return fmt.Errorf("executor capacity requires current Task membership")
}

func encodeTaskInput(input *TaskInput) ([]byte, error) {
	if err := validateTaskInput(input); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(input)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("task input exceeds byte limit")
	}
	return raw, nil
}

// DecodeTaskInput strictly decodes a saved snapshot and checks its internal
// bindings. Only fresh API/Git admission checks can establish current validity.
func DecodeTaskInput(raw []byte) (*TaskInput, error) {
	if len(raw) > plannerInputMaxBytes || !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid Task input encoding or byte size")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[TaskInput]())
	if err := manifestJSONErr; err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var input TaskInput
	if err := decoder.Decode(&input); err != nil {
		return nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	if err := validateTaskInput(&input); err != nil {
		return nil, err
	}
	return &input, nil
}

func validateTaskInput(input *TaskInput) error {
	if !validTaskInputIdentity(input) {
		return fmt.Errorf("invalid Task input identity")
	}
	spec := &input.Spec
	if spec.StageRef == nil || spec.ProjectRef == nil || spec.ProjectRef.Kind != kindProject || !boundedText(spec.ProjectRef.Name, 253) || !boundedText(spec.ProjectRef.UID, 128) || spec.PlanRef != "" || input.ParentPlan == nil || input.Admission == nil {
		return fmt.Errorf("task input requires Stage ownership and admission")
	}
	if err := validateTaskInputPrerequisites(input); err != nil {
		return err
	}
	if err := validateTaskInputAncestry(input); err != nil {
		return err
	}
	if input.Policy.Policy == nil {
		return fmt.Errorf("task input requires resolved policy")
	}
	if err := ValidatePolicy(input.Policy.Policy); err != nil {
		return err
	}
	if err := validateTaskInputRuntime(input); err != nil {
		return err
	}
	if input.Draft != nil {
		if input.Version < taskInputVersion || input.ParentPlan.Artifact.ExecutionID != "" || spec.Tidepool != nil {
			return fmt.Errorf("draft requires a supplied replacement plan")
		}
		if err := input.Draft.matches(input); err != nil {
			return err
		}
	}
	if err := validateTaskInputRepair(input); err != nil {
		return err
	}
	return validateTaskInputBindings(input)
}

func validTaskInputIdentity(input *TaskInput) bool {
	return input != nil && input.Version >= 1 && input.Version <= taskInputVersion && input.Task.Kind == kindTask && boundedText(input.Task.Name, 253) && boundedText(input.Task.UID, 128) && boundedText(input.Namespace, 63) && validRootCommit(input.BaseCommit) && boundedText(input.Branch, 253)
}

func validateTaskInputRuntime(input *TaskInput) error {
	if input.Caps.WallClockSeconds < 1 || input.Caps.Iterations < 1 || input.Caps.InputTokens < 1 || input.Caps.OutputTokens < 1 || input.Caps.CostCents != 0 {
		return fmt.Errorf("task input requires finite positive execution caps and no spending limit, which belongs to an attempt")
	}
	parts := strings.Split(input.Image, "@sha256:")
	if len(parts) != 2 || !boundedText(parts[0], 512) || strings.ContainsAny(parts[0], " \t\r\n") || !validDigest(parts[1]) {
		return fmt.Errorf("task input requires a digest-pinned image")
	}
	if err := ValidateProvider(input.Namespace, input.Provider); err != nil {
		return err
	}
	return nil
}

func validateTaskInputBindings(input *TaskInput) error {
	ref := input.Spec.StageRef
	plan := input.ParentPlan
	if !boundedText(ref.Name, 253) || !boundedText(ref.UID, 128) || !boundedText(ref.ChildKey, 64) || plan.ChildMode != childModeTasks || ref.Revision != plan.Revision || ref.PlanDigest != plan.Digest {
		return fmt.Errorf("task input parent revision changed")
	}
	parent := &tidev1.Stage{}
	parent.UID = types.UID(ref.UID)
	parent.Spec.ProjectRef = *input.Spec.ProjectRef
	parent.Spec.Plan = plan
	parent.Status.AdmittedRevision = input.Admission
	digest, err := PolicyDigest(input.Policy)
	if err != nil {
		return err
	}
	if !AdmissionMatches(parent, digest) {
		return fmt.Errorf("task input admission binding changed")
	}
	prompt := input.PromptRef
	if prompt.Path != input.Spec.PromptPath || !validProposalPath(prompt.Path) || prompt.Commit != plan.ChildrenManifest.Commit || !validRootCommit(prompt.Commit) || prompt.SourceUID != ref.UID || prompt.ExecutionID != "" || !boundedText(input.Prompt, plannerTextMaxBytes) || len(input.Prompt) > plannerTextMaxBytes || prompt.SHA256 != plannerInputDigest([]byte(input.Prompt)) {
		return fmt.Errorf("task input prompt binding changed")
	}
	return nil
}

// validateTaskInputAncestry checks retained ownership, not current authorization.
// Version 1 has no historical ancestry proof and must remain readable for accounting.
func validateTaskInputAncestry(input *TaskInput) error {
	if input.Version == 1 {
		if len(input.Ancestry) != 0 {
			return fmt.Errorf("version 1 Task input cannot assert ancestry")
		}
		return nil
	}
	if len(input.Ancestry) < 1 || len(input.Ancestry) > 4 {
		return fmt.Errorf("invalid Task input ancestry depth")
	}
	parent := *input.Spec.ProjectRef
	seenUIDs := map[string]bool{parent.UID: true, input.Task.UID: true}
	seenNames := map[string]bool{}
	for _, entry := range input.Ancestry {
		scope := entry.Stage
		if scope.Kind != kindStage || !boundedText(scope.Name, 253) || !boundedText(scope.UID, 128) || entry.Parent != parent || seenUIDs[scope.UID] || seenNames[scope.Name] {
			return fmt.Errorf("invalid Task input ancestry ownership")
		}
		seenUIDs[scope.UID], seenNames[scope.Name] = true, true
		parent = scope
	}
	if parent.Name != input.Spec.StageRef.Name || parent.UID != input.Spec.StageRef.UID {
		return fmt.Errorf("task input ancestry does not end at containing Stage")
	}
	return nil
}
