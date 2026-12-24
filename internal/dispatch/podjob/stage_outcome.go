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

package podjob

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

var stageOutcomeTransportName = regexp.MustCompile(`^tide-stage-outcome-[a-f0-9]{40}$`)

// Transport validation grants no Lease, financial or current child authority.
// The caller must authenticate exact retained input and current admission again
// before Job creation, binding and activation. No placeholder Task is permitted.
func validateStageOutcomeTransport(opts BuildOptions) error {
	scope, ok := opts.ParentObj.(*tidev1.Stage)
	check := opts.StageOutcomeCheck
	if !ok || scope == nil || opts.Task != nil || opts.StageTaskCheck != nil || opts.Kind != JobKindVerifier || opts.Level != stageTransportLevel || check == nil || opts.Project == nil {
		return fmt.Errorf("stage outcome transport requires an independent Stage verifier")
	}
	if scope.Status.VerificationExecution == nil || scope.UID == "" || scope.Namespace != opts.Project.Namespace || scope.Spec.ProjectRef.Kind != "Project" || scope.Spec.ProjectRef.Name != opts.Project.Name || scope.Spec.ProjectRef.UID != string(opts.Project.UID) || opts.ProjectUID != string(opts.Project.UID) || !scope.DeletionTimestamp.IsZero() {
		return fmt.Errorf("stage outcome transport original ownership changed")
	}
	if err := validateStageOutcomeTransportReceipt(opts, scope); err != nil {
		return err
	}
	if !opts.ReadOnly || opts.EnvelopeSeatSuffix != "" || opts.WorktreeCheckoutImage == "" || !stageTaskTransportCommit.MatchString(opts.WorktreeBranch) {
		return fmt.Errorf("stage outcome transport requires a pinned read-only checkout")
	}
	image, digest, ok := strings.Cut(opts.SubagentImage, "@sha256:")
	if !ok || image == "" || !stageTaskCheckTransportDigest.MatchString(digest) {
		return fmt.Errorf("stage outcome transport requires digest-pinned worker image")
	}
	return validateStageOutcomeEnvelope(opts, scope)
}

func validateStageOutcomeTransportReceipt(opts BuildOptions, scope *tidev1.Stage) error {
	e, check := scope.Status.VerificationExecution, opts.StageOutcomeCheck
	if check.Version != 1 || !stageOutcomeTransportName.MatchString(check.ID) || !stageTaskCheckTransportDigest.MatchString(check.InputDigest) || e.ID != check.ID || e.JobName != check.ID || e.OwnerUID != string(scope.UID) || e.Input.SourceUID != string(scope.UID) || e.Input.SHA256 != check.InputDigest || !stageTaskTransportCommit.MatchString(e.Input.Commit) || e.Input.Path != "stage-outcome-input.json" || e.Input.ExecutionID != "" || e.Attempt < 1 || int(e.Attempt) != opts.Attempt || e.TargetRevision != e.Revision.Revision || e.TargetRevision < 1 || !stageTaskCheckTransportDigest.MatchString(e.Revision.PlanDigest) {
		return fmt.Errorf("stage outcome transport retained input or revision changed")
	}
	if e.Reservation == nil || e.Reservation.Cents != opts.EstimatedCostCents || opts.EstimatedCostCents <= 0 || e.Settled || e.SettledCostCents != nil || e.Output != nil || e.State != stageAttemptRequested && e.State != "Running" {
		return fmt.Errorf("stage outcome transport requires exact independent reserved input")
	}
	return nil
}

func validateStageOutcomeEnvelope(opts BuildOptions, scope *tidev1.Stage) error {
	var in dispatch.EnvelopeIn
	if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
		return err
	}
	if in.APIVersion != dispatch.APIVersionV1Alpha1 || in.Kind != dispatch.KindTaskEnvelopeIn || in.TaskUID != string(scope.UID) || in.LoopRunID != string(scope.UID) || in.AttemptID != opts.StageOutcomeCheck.ID || in.Role != "verifier" || in.Level != stageTransportLevel || in.Rung != "" || in.Prompt == "" || in.PromptPath != "" || in.SignedToken != opts.SignedToken || in.StageTaskCheck != nil || in.StageOutcomeCheck == nil || in.Verify == nil || len(in.Verify.Commands) == 0 || len(in.Verify.Commands) > 17 || len(in.Verify.RequiredArtifacts) > 64 || in.Verify.GateCommand != opts.GateCommand {
		return fmt.Errorf("stage outcome envelope changed independent transport")
	}
	if !stageOutcomeContextEqual(in.StageOutcomeCheck, opts.StageOutcomeCheck) {
		return fmt.Errorf("stage outcome envelope subject changed")
	}
	if !stageOutcomeCapsMatch(opts, in.Caps) {
		return fmt.Errorf("stage outcome transport caps changed")
	}
	return validateStageOutcomeTransportSubject(opts, scope, in.StageOutcomeCheck.Subject)
}

func stageOutcomeCapsMatch(opts BuildOptions, caps dispatch.Caps) bool {
	return opts.Caps != nil && caps.WallClockSeconds > 0 && caps.Iterations > 0 && caps.InputTokens > 0 && caps.OutputTokens > 0 && int(opts.Caps.WallClockSeconds) == caps.WallClockSeconds && int(opts.Caps.Iterations) == caps.Iterations && opts.Caps.InputTokens == caps.InputTokens && opts.Caps.OutputTokens == caps.OutputTokens
}

func validateStageOutcomeTransportSubject(opts BuildOptions, scope *tidev1.Stage, raw json.RawMessage) error {
	var subject struct {
		Version    int             `json:"version"`
		Namespace  string          `json:"namespace"`
		Stage      tidev1.ScopeRef `json:"stage"`
		BaseCommit string          `json:"baseCommit"`
		Scope      struct {
			ProjectRef tidev1.ScopeRef `json:"projectRef"`
		} `json:"scope"`
		Admission struct {
			Key tidev1.StageRevisionKey `json:"key"`
		} `json:"admission"`
	}
	if err := json.Unmarshal(raw, &subject); err != nil {
		return err
	}
	if subject.Version != 1 || subject.Namespace != scope.Namespace || subject.Stage != (tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}) || subject.BaseCommit != opts.WorktreeBranch || subject.Scope.ProjectRef != scope.Spec.ProjectRef || subject.Admission.Key != scope.Status.VerificationExecution.Revision {
		return fmt.Errorf("stage outcome transport checkpoint or original revision changed")
	}
	return nil
}

func stageOutcomeContextEqual(a, b *dispatch.StageOutcomeCheckContext) bool {
	if a == nil || b == nil {
		return a == b
	}
	decode := func(c *dispatch.StageOutcomeCheckContext) (any, error) {
		raw, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		err = decoder.Decode(&value)
		return value, err
	}
	x, err := decode(a)
	if err != nil {
		return false
	}
	y, err := decode(b)
	return err == nil && reflect.DeepEqual(x, y)
}
