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
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func stageTaskTransportFixture() BuildOptions {
	opts := buildTestOptions()
	opts.Task.Spec.PlanRef = ""
	opts.Task.Spec.StageRef = &tidev1.TaskStageRef{Name: "parent", UID: "stage-uid", Revision: 1, PlanDigest: strings.Repeat("b", 64), ChildKey: "work"}
	id := "tide-stage-task-" + strings.Repeat("a", 40)
	opts.Task.Status.StageExecution = &tidev1.StageTaskExecution{ID: id, JobName: id, OwnerUID: string(opts.Task.UID), Parent: *opts.Task.Spec.StageRef, Attempt: 1}
	opts.WorktreeCheckoutImage = "checkout:test"
	opts.WorktreeBranch = strings.Repeat("c", 40)
	opts.EnvelopeInJSON, _ = json.Marshal(dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn, TaskUID: string(opts.Task.UID), Role: "executor", Level: "task", AttemptID: id, LoopRunID: string(opts.Task.UID), Prompt: "retained prompt", SignedToken: opts.SignedToken})
	return opts
}

func TestStageTaskAttemptTransport(t *testing.T) {
	opts := stageTaskTransportFixture()
	job, err := BuildJobSpecChecked(opts)
	if err != nil {
		t.Fatal(err)
	}
	id := opts.Task.Status.StageExecution.ID
	if job.Spec.Suspend == nil || !*job.Spec.Suspend {
		t.Fatal("Task transport is not suspended before binding")
	}
	if job.Name != id {
		t.Fatal("Job does not use execution identity", job.Name)
	}
	if job.Labels["tideproject.k8s/task-uid"] != string(opts.Task.UID) {
		t.Fatal("lost Task credential identity")
	}
	checkout := false
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == "worktree-checkout" {
			checkout = containsArg(c.Args, "--mode=task-attempt-checkout") && containsArg(c.Args, "--uid="+id) && containsArg(c.Args, "--branch="+opts.WorktreeBranch)
		}
	}
	if !checkout {
		t.Fatal("checkout lacks execution and pinned commit")
	}
	for _, c := range job.Spec.Template.Spec.Containers {
		if c.Name != ContainerNameSubagent {
			continue
		}
		values := map[string]string{}
		for _, e := range c.Env {
			values[e.Name] = e.Value
		}
		if values["TIDE_WORKTREE_DIR"] != "/workspace/worktrees/"+id || values["TIDE_ENVELOPE_PATH"] != "/workspace/envelopes/"+id+"/in.json" || values["TIDE_TASK_UID"] != string(opts.Task.UID) {
			t.Fatal("runtime paths or identity changed", values["TIDE_WORKTREE_DIR"], values["TIDE_ENVELOPE_PATH"])
		}
	}
}

func TestStageTaskAttemptTransportRejectsMismatch(t *testing.T) {
	for _, scenario := range []string{"missing receipt", "owner", "parent", "attempt", "unsafe ID", "Job name", "moving base", "missing checkout", "seat suffix", "read only", "mutable prompt", "envelope identity", "token", "kind"} {
		t.Run(scenario, func(t *testing.T) {
			opts := stageTaskTransportFixture()
			var in dispatch.EnvelopeIn
			if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing receipt":
				opts.Task.Status.StageExecution = nil
			case "owner":
				opts.Task.Status.StageExecution.OwnerUID = "other"
			case "parent":
				opts.Task.Status.StageExecution.Parent.Revision++
			case "attempt":
				opts.Attempt++
			case "unsafe ID":
				opts.Task.Status.StageExecution.ID = "../escape"
			case "Job name":
				opts.Task.Status.StageExecution.JobName = "other"
			case "moving base":
				opts.WorktreeBranch = "main"
			case "missing checkout":
				opts.WorktreeCheckoutImage = ""
			case "seat suffix":
				opts.EnvelopeSeatSuffix = "-seat"
			case "read only":
				opts.ReadOnly = true
			case "mutable prompt":
				in.PromptPath = "prompts/changed.json"
			case "envelope identity":
				in.AttemptID = "other"
			case "token":
				in.SignedToken = "other"
			case "kind":
				opts.Kind = JobKindPlanner
			}
			opts.EnvelopeInJSON, _ = json.Marshal(in)
			if _, err := BuildJobSpecChecked(opts); err == nil {
				t.Fatal("accepted inconsistent Task transport")
			}
		})
	}
}

// Stage worker pods start the credential sidecar before the init chain and
// without a kubelet startup gate: the worker waits for the bound listener
// itself (TIDE_CREDPROXY_ADDR), so sidecar start overlaps the checkout instead
// of adding a serial probe step. The worker writes its own envelope, so the
// checkout is the only serial init step. Legacy pods keep the gate and the
// envelope-writer.
func TestStageTransportStartsCredproxyFirstWithoutStartupGate(t *testing.T) {
	planner := buildPlannerTestOptions()
	planner.Level, planner.ReadOnly, planner.EnvelopeSeatSuffix = "stage", true, "-attempt-one"
	planner.WorktreeCheckoutImage, planner.WorktreeBranch = "checkout:test", strings.Repeat("a", 40)
	for name, build := range map[string]func() (*batchv1.Job, error){
		"executor": func() (*batchv1.Job, error) { return BuildJobSpecChecked(stageTaskTransportFixture()) },
		"check":    func() (*batchv1.Job, error) { return BuildJobSpecChecked(stageTaskCheckTransportFixture()) },
		"outcome":  func() (*batchv1.Job, error) { return BuildJobSpecChecked(stageOutcomeTransportFixture(t)) },
		"planner":  func() (*batchv1.Job, error) { return BuildJobSpec(planner), nil },
	} {
		t.Run(name, func(t *testing.T) {
			job, err := build()
			if err != nil {
				t.Fatal(err)
			}
			spec := job.Spec.Template.Spec
			if names := initContainerNames(spec.InitContainers); !reflect.DeepEqual(names, []string{ContainerNameCredproxy, worktreeCheckoutMode}) {
				t.Fatalf("init containers = %v, want the credproxy sidecar then the checkout", names)
			}
			carrier, err := EnvelopeCarrier(&spec)
			if err != nil || carrier.Name != ContainerNameSubagent {
				t.Fatalf("envelope carrier = %v, %v; want the worker", carrier, err)
			}
			raw, err := base64.StdEncoding.DecodeString(subagentEnvValue(spec, envelopeInBase64Env))
			if err != nil || !json.Valid(raw) || !strings.HasSuffix(subagentEnvValue(spec, "TIDE_ENVELOPE_PATH"), "/in.json") {
				t.Fatal("worker lacks its transported envelope or its write path")
			}
			credproxy := spec.InitContainers[0]
			if credproxy.StartupProbe != nil || credproxy.RestartPolicy == nil || *credproxy.RestartPolicy != corev1.ContainerRestartPolicyAlways || credproxy.ReadinessProbe == nil {
				t.Fatal("credproxy must be a native sidecar with readiness but no startup gate")
			}
			if addr := subagentEnvValue(spec, credproxyReadyAddrEnv); addr != "127.0.0.1:8443" {
				t.Fatalf("worker readiness address = %q", addr)
			}
		})
	}
	legacy := BuildJobSpec(buildTestOptions()).Spec.Template.Spec
	if legacy.InitContainers[len(legacy.InitContainers)-1].Name != ContainerNameCredproxy || legacy.InitContainers[len(legacy.InitContainers)-1].StartupProbe == nil || subagentEnvValue(legacy, credproxyReadyAddrEnv) != "" {
		t.Fatal("legacy pods must keep the kubelet startup gate")
	}
	if carrier, err := EnvelopeCarrier(&legacy); err != nil || carrier.Name != ContainerNameEnvelopeWriter || subagentEnvValue(legacy, envelopeInBase64Env) != "" {
		t.Fatalf("legacy envelope carrier = %v, %v; want only the envelope-writer", carrier, err)
	}
	both := legacy.DeepCopy()
	both.Containers[0].Env = append(both.Containers[0].Env, corev1.EnvVar{Name: envelopeInBase64Env, Value: "e30="})
	none := legacy.DeepCopy()
	none.InitContainers = none.InitContainers[1:]
	for name, spec := range map[string]*corev1.PodSpec{"several": both, "absent": none} {
		if _, err := EnvelopeCarrier(spec); err == nil {
			t.Fatalf("%s envelope carriers accepted", name)
		}
	}
}

func initContainerNames(containers []corev1.Container) []string {
	names := make([]string, 0, len(containers))
	for _, c := range containers {
		names = append(names, c.Name)
	}
	return names
}

func subagentEnvValue(spec corev1.PodSpec, name string) string {
	for _, c := range spec.Containers {
		if c.Name != ContainerNameSubagent {
			continue
		}
		for _, e := range c.Env {
			if e.Name == name {
				return e.Value
			}
		}
	}
	return ""
}

// Linux refuses to start a program when one variable, with its name and its final
// zero byte, is longer than 128 KiB. A valid prompt of 64 KiB can exceed that alone.
func TestStageWorkersReceiveAnEnvelopeOfAnySize(t *testing.T) {
	const kernelLimit = 128 << 10
	for name, prompt := range map[string]string{
		"small":              "Do the work.",
		"largest plan text":  strings.Repeat("if a < b && c > d { keep() }\n", 65536/29+1)[:65536],
		"longest escapes":    strings.Repeat("<", 65536),
		"one full variable":  strings.Repeat("a", envelopeVariableBytes/4*3-1000),
		"just over one":      strings.Repeat("a", envelopeVariableBytes/4*3),
		"several prior ones": strings.Repeat("a", 5*envelopeVariableBytes),
	} {
		t.Run(name, func(t *testing.T) {
			opts := stageTaskTransportFixture()
			var in dispatch.EnvelopeIn
			if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
				t.Fatal(err)
			}
			in.Prompt = prompt
			raw, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			opts.EnvelopeInJSON = raw
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			spec := &job.Spec.Template.Spec
			carrier, err := EnvelopeCarrier(spec)
			if err != nil {
				t.Fatal(err)
			}
			variables := 0
			for _, env := range carrier.Env {
				if len(env.Name)+len("=")+len(env.Value)+1 > kernelLimit {
					t.Errorf("%s has %d bytes", env.Name, len(env.Value))
				}
				if strings.HasPrefix(env.Name, envelopeInBase64Env) {
					variables++
				}
			}
			// A worker image that knows one variable keeps every envelope it could read.
			encoded := base64.StdEncoding.EncodeToString(raw)
			if want := (len(encoded) + envelopeVariableBytes - 1) / envelopeVariableBytes; variables != want {
				t.Errorf("%d variables for %d bytes, want %d", variables, len(encoded), want)
			}
			if variables == 1 && subagentEnvValue(*spec, envelopeInBase64Env) != encoded {
				t.Error("an envelope that fits one variable travels differently")
			}
			if got, err := EnvelopeValue(carrier); err != nil || got != encoded {
				t.Errorf("the variables hold another envelope: %d of %d bytes, %v", len(got), len(encoded), err)
			}
		})
	}
}

func TestEnvelopeValueRefusesAnIncompleteOrAmbiguousTransport(t *testing.T) {
	part := func(name string) corev1.EnvVar { return corev1.EnvVar{Name: name, Value: "e30="} }
	first, second, third := part(envelopeInBase64Env), part(envelopeInBase64Env+"_2"), part(envelopeInBase64Env+"_3")
	indirect := corev1.EnvVar{Name: envelopeInBase64Env + "_2", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"}}}
	for name, env := range map[string][]corev1.EnvVar{
		"absent": nil, "no first": {second}, "gap": {first, third}, "repeated first": {first, first}, "repeated second": {first, second, second},
		"another number": {first, part(envelopeInBase64Env + "_02")}, "no number": {first, part(envelopeInBase64Env + "_X")}, "indirect": {first, indirect},
	} {
		if value, err := EnvelopeValue(&corev1.Container{Env: env}); err == nil {
			t.Errorf("%s: read %q", name, value)
		}
	}
	if value, err := EnvelopeValue(&corev1.Container{Env: []corev1.EnvVar{second, {Name: "OTHER", Value: "x"}, first}}); err != nil || value != "e30=e30=" {
		t.Errorf("order in the Pod decided the envelope: %q %v", value, err)
	}
}

// The worker reads the same names from this file.
func TestEnvelopeVariableNamesMatchTheWorker(t *testing.T) {
	raw, err := os.ReadFile("../../../pkg/dispatch/testdata/envelope_variables_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(want))
	for _, env := range envelopeVariables(strings.Repeat("a", 2*envelopeVariableBytes+1)) {
		got = append(got, env.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("variables %v, want %v", got, want)
	}
}
