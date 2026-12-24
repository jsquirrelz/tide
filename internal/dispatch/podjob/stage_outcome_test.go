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
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func stageOutcomeTransportFixture(t *testing.T) BuildOptions {
	t.Helper()
	raw, err := os.ReadFile("../../../pkg/dispatch/testdata/stage_outcome_check_wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var in dispatch.EnvelopeIn
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	var subject struct {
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
	if err := json.Unmarshal(in.StageOutcomeCheck.Subject, &subject); err != nil {
		t.Fatal(err)
	}
	opts := buildTestOptions()
	opts.Task = nil
	opts.Kind, opts.Level, opts.ReadOnly = JobKindVerifier, "stage", true
	opts.Project.Namespace, opts.Project.Name, opts.Project.UID = subject.Namespace, subject.Scope.ProjectRef.Name, types.UID(subject.Scope.ProjectRef.UID)
	opts.ProjectUID = subject.Scope.ProjectRef.UID
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: subject.Namespace, Name: subject.Stage.Name, UID: types.UID(subject.Stage.UID), ResourceVersion: "1"}, Spec: tidev1.StageSpec{ProjectRef: subject.Scope.ProjectRef}}
	scope.Status.VerificationExecution = &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: in.AttemptID, JobName: in.AttemptID, OwnerUID: in.TaskUID, Input: tidev1.StageArtifactRef{Path: "stage-outcome-input.json", SourceUID: in.TaskUID, SHA256: in.StageOutcomeCheck.InputDigest}, Attempt: 1, State: "Requested", RequestedAt: metav1.NewTime(time.Unix(1000, 0)), Reservation: &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: metav1.NewTime(time.Unix(1000, 0))}}, Revision: subject.Admission.Key}
	scope.Status.VerificationExecution.TargetRevision = subject.Admission.Key.Revision
	scope.Status.VerificationExecution.Input.Commit = strings.Repeat("b", 40)
	opts.ParentObj = scope
	opts.StageOutcomeCheck = in.StageOutcomeCheck
	opts.EstimatedCostCents = 10
	opts.WorktreeCheckoutImage = "checkout:test"
	opts.WorktreeBranch = subject.BaseCommit
	opts.SubagentImage = "registry.invalid/outcome@sha256:" + strings.Repeat("a", 64)
	opts.GateCommand = in.Verify.GateCommand
	opts.Caps = &tidev1.Caps{WallClockSeconds: int32(in.Caps.WallClockSeconds), Iterations: int32(in.Caps.Iterations), InputTokens: in.Caps.InputTokens, OutputTokens: in.Caps.OutputTokens}
	in.SignedToken = opts.SignedToken
	opts.EnvelopeInJSON, err = json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return opts
}

func TestStageOutcomeTransportUsesOriginalStageAndSeparateAttempt(t *testing.T) {
	opts := stageOutcomeTransportFixture(t)
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	id := opts.StageOutcomeCheck.ID
	uid := string(opts.ParentObj.GetUID())
	if job.Name != id || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Labels["tideproject.k8s/role"] != "verifier" || job.Labels["tideproject.k8s/level"] != "stage" || job.Labels["tideproject.k8s/stage-uid"] != uid || job.Labels["tideproject.k8s/estimated-cost"] != "10" {
		t.Fatal("outcome Job lost separate native identity, suspension or reservation")
	}
	checkout := false
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == worktreeCheckoutMode {
			checkout = containsArg(c.Args, "--mode=stage-outcome-checkout") && containsArg(c.Args, "--uid="+id) && containsArg(c.Args, "--branch="+opts.WorktreeBranch)
		}
	}
	if !checkout {
		t.Fatal("outcome initializer does not bind exact integrated checkpoint")
	}
	for _, c := range job.Spec.Template.Spec.Containers {
		if c.Name != ContainerNameSubagent {
			continue
		}
		values := map[string]string{}
		jobUID := false
		for _, e := range c.Env {
			values[e.Name] = e.Value
			if e.Name == "TIDE_CHECK_JOB_UID" {
				jobUID = e.ValueFrom != nil && e.ValueFrom.FieldRef != nil && e.ValueFrom.FieldRef.FieldPath == "metadata.labels['batch.kubernetes.io/controller-uid']"
			}
		}
		if !jobUID || values["TIDE_WORKTREE_DIR"] != "/workspace/worktrees/"+id || values["TIDE_ENVELOPE_PATH"] != "/workspace/envelopes/"+id+"/in.json" || values["TIDE_TASK_UID"] != uid {
			t.Fatal("outcome runtime paths or Job incarnation changed")
		}
		readonly, writable := false, false
		for _, m := range c.VolumeMounts {
			if m.MountPath == "/workspace" {
				readonly = m.ReadOnly
			}
			if m.MountPath == "/workspace/envelopes/"+id {
				writable = !m.ReadOnly
			}
		}
		if !readonly || !writable {
			t.Fatal("outcome mount lost read-only checkpoint or separate output")
		}
	}
}

func TestStageOutcomeTransportRejectsChangedIdentity(t *testing.T) {
	for _, mode := range []string{"placeholder Task", "missing receipt", "owner", "attempt", "input digest", "input commit", "target revision", "missing native options", "reservation", "unreserved", "Project", "moving commit", "writable", "seat suffix", "image tag", "caps", "role", "commands", "context", "token"} {
		t.Run(mode, func(t *testing.T) {
			opts := stageOutcomeTransportFixture(t)
			scope := opts.ParentObj.(*tidev1.Stage)
			var in dispatch.EnvelopeIn
			if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "placeholder Task":
				opts.Task = &tidev1.Task{}
			case "missing receipt":
				scope.Status.VerificationExecution = nil
			case "owner":
				scope.Status.VerificationExecution.OwnerUID = "foreign"
			case "attempt":
				opts.Attempt++
			case "input digest":
				scope.Status.VerificationExecution.Input.SHA256 = strings.Repeat("f", 64)
			case "input commit":
				scope.Status.VerificationExecution.Input.Commit = "main"
			case "target revision":
				scope.Status.VerificationExecution.TargetRevision++
			case "missing native options":
				opts.StageOutcomeCheck = nil
			case "reservation":
				scope.Status.VerificationExecution.Reservation.Cents++
			case "unreserved":
				scope.Status.VerificationExecution.Reservation = nil
			case "Project":
				opts.ProjectUID = "foreign"
			case "moving commit":
				opts.WorktreeBranch = "main"
			case "writable":
				opts.ReadOnly = false
			case "seat suffix":
				opts.EnvelopeSeatSuffix = "-another"
			case "image tag":
				opts.SubagentImage = "worker:tag"
			case "caps":
				opts.Caps.Iterations++
			case "role":
				in.Role = "planner"
			case "commands":
				in.Verify.Commands = nil
			case "context":
				in.StageOutcomeCheck.Subject = json.RawMessage(`{}`)
			case "token":
				in.SignedToken = "foreign"
			}
			var err error
			opts.EnvelopeInJSON, err = json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := BuildJobSpecChecked(opts); err == nil {
				t.Fatal("changed outcome transport produced Job")
			}
		})
	}
}
