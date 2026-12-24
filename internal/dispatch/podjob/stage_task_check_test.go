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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func stageTaskCheckTransportFixture() BuildOptions {
	opts := stageTaskTransportFixture()
	opts.Kind, opts.ReadOnly = JobKindVerifier, true
	opts.EstimatedCostCents = 250
	opts.AgentName, opts.AgentEmail = "Fixture", "fixture@example.invalid"
	e := opts.Task.Status.StageExecution
	e.State, e.Settled, e.JobUID = "Completed", true, "executor-job-uid"
	cost := int64(37)
	e.SettledCostCents = &cost
	now := metav1.Now()
	e.DispatchStartedAt = &now
	e.Input.SHA256 = strings.Repeat("d", 64)
	e.Output = &tidev1.StageArtifactRef{Path: "task-output.json", Commit: strings.Repeat("e", 40), SHA256: strings.Repeat("f", 64), SourceUID: string(opts.Task.UID), ExecutionID: e.ID}
	opts.StageTaskCheck = &dispatch.StageTaskCheckContext{
		Version: 1, ID: "tide-stage-check-" + strings.Repeat("b", 40),
		ExecutorID: e.ID, ExecutorJobUID: e.JobUID, InputDigest: e.Input.SHA256,
		BaseCommit: opts.WorktreeBranch, CandidateCommit: strings.Repeat("a", 40),
	}
	opts.EnvelopeInJSON, _ = json.Marshal(dispatch.EnvelopeIn{
		APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn,
		TaskUID: string(opts.Task.UID), LoopRunID: string(opts.Task.UID),
		AttemptID: opts.StageTaskCheck.ID, Role: "verifier", Level: "task",
		Prompt: "Verify the retained Task output", SignedToken: opts.SignedToken,
		StageTaskCheck: opts.StageTaskCheck, Verify: &dispatch.VerifyContext{Commands: []string{"test -f out.txt"}, RequiredArtifacts: []string{"out.txt"}},
	})
	return opts
}

func TestStageTaskCheckTransport(t *testing.T) {
	opts := stageTaskCheckTransportFixture()
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	id := opts.StageTaskCheck.ID
	if job.Name != id || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Labels["tideproject.k8s/role"] != "verifier" || job.Labels["tideproject.k8s/task-uid"] != string(opts.Task.UID) || job.Labels["tideproject.k8s/estimated-cost"] != "250" {
		t.Fatal("check Job lost distinct identity, suspension or reservation")
	}
	found := false
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == worktreeCheckoutMode {
			found = containsArg(c.Args, "--mode=task-check-checkout") && containsArg(c.Args, "--uid="+id) && containsArg(c.Args, "--branch="+opts.StageTaskCheck.BaseCommit) && containsArg(c.Args, "--candidate-commit="+opts.StageTaskCheck.CandidateCommit)
			values := map[string]string{}
			for _, env := range c.Env {
				values[env.Name] = env.Value
			}
			if values["TIDE_AGENT_NAME"] != opts.AgentName || values["TIDE_AGENT_EMAIL"] != opts.AgentEmail {
				t.Fatal("checkpoint commit lost configured agent identity")
			}
		}
	}
	if !found {
		t.Fatal("check initializer does not bind exact integration parents")
	}
	for _, c := range job.Spec.Template.Spec.Containers {
		if c.Name != ContainerNameSubagent {
			continue
		}
		values := map[string]string{}
		jobUID := false
		for _, env := range c.Env {
			values[env.Name] = env.Value
			if env.Name == "TIDE_CHECK_JOB_UID" {
				jobUID = env.ValueFrom != nil && env.ValueFrom.FieldRef != nil && env.ValueFrom.FieldRef.FieldPath == "metadata.labels['batch.kubernetes.io/controller-uid']"
			}
		}
		if !jobUID || values["TIDE_WORKTREE_DIR"] != "/workspace/worktrees/"+id || values["TIDE_ENVELOPE_PATH"] != "/workspace/envelopes/"+id+"/in.json" || values["TIDE_TASK_UID"] != string(opts.Task.UID) {
			t.Fatal("check runtime paths or Job incarnation changed")
		}
		readonly, writable := false, false
		for _, mount := range c.VolumeMounts {
			if mount.MountPath == "/workspace" {
				readonly = mount.ReadOnly
			}
			if mount.MountPath == "/workspace/envelopes/"+id {
				writable = !mount.ReadOnly
			}
		}
		if !readonly || !writable {
			t.Fatal("check mount does not preserve read-only checkpoint and separate output")
		}
	}
}

func TestStageTaskCheckTransportRejectsMismatch(t *testing.T) {
	for _, scenario := range []string{"running", "unsettled", "unknown cost", "no output", "not started", "executor Job", "input", "identity", "base", "candidate", "writable", "unreserved", "kind", "parent", "envelope subject", "commands", "token"} {
		t.Run(scenario, func(t *testing.T) {
			opts := stageTaskCheckTransportFixture()
			var in dispatch.EnvelopeIn
			if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "running":
				opts.Task.Status.StageExecution.State = "Running"
			case "unsettled":
				opts.Task.Status.StageExecution.Settled = false
			case "unknown cost":
				opts.Task.Status.StageExecution.SettledCostCents = nil
			case "no output":
				opts.Task.Status.StageExecution.Output = nil
			case "not started":
				opts.Task.Status.StageExecution.DispatchStartedAt = nil
			case "executor Job":
				opts.StageTaskCheck.ExecutorJobUID = "other"
			case "input":
				opts.StageTaskCheck.InputDigest = "wrong"
			case "identity":
				opts.StageTaskCheck.ID = opts.StageTaskCheck.ExecutorID
			case "base":
				opts.WorktreeBranch = "moving-branch"
			case "candidate":
				opts.StageTaskCheck.CandidateCommit = "moving-candidate"
			case "writable":
				opts.ReadOnly = false
			case "unreserved":
				opts.EstimatedCostCents = 0
			case "kind":
				opts.Kind = JobKindExecutor
			case "parent":
				opts.ParentObj = opts.Project
			case "envelope subject":
				in.StageTaskCheck.ExecutorID = "other"
			case "commands":
				in.Verify.Commands = nil
			case "token":
				in.SignedToken = "other"
			}
			opts.EnvelopeInJSON, _ = json.Marshal(in)
			if _, err := BuildJobSpecChecked(opts); err == nil {
				t.Fatal("accepted inconsistent check transport")
			}
		})
	}
}
