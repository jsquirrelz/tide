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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type inspectionOptions struct {
	challenge, dry                     bool
	home, tree, id, digest, checkpoint string
	sources                            []string
	commands                           []int
}

func newTaskInspectionCmd(challenge bool) *cobra.Command {
	o := inspectionOptions{challenge: challenge, tree: "checked"}
	cmd := &cobra.Command{Use: "inspect-task task/name",
		Short: "Read retained check identities and an optional source range as JSON without creating a Pod",
		Args:  cobra.ExactArgs(1)}
	cmd.RunE = func(cmd *cobra.Command, args []string) error { return o.run(cmd, args[0]) }
	f := cmd.Flags()
	if challenge {
		cmd.Use = "challenge-task task/name"
		cmd.Short = "Request one independent review of a disputed checkpoint using retained evidence"
		f.BoolVar(&o.dry, "dry-run", false, "Resolve evidence and preview the exact request without recording it")
		f.StringVar(&o.checkpoint, "checkpoint", "", "Exact integrated commit from inspect-task")
		f.IntSliceVar(&o.commands, "command", nil, "One-based command ordinal, counting integration last (repeatable)")
	} else {
		f.StringVar(&o.tree, "tree", "checked", "Retained tree to read (base, candidate or checked)")
	}
	f.StringVar(&o.id, "execution-id", "", "Exact settled check ID (required to challenge)")
	f.StringVar(&o.digest, "output-sha256", "", "Exact check output digest (required to challenge)")
	f.StringArrayVar(&o.sources, "source", nil, "File range, e.g. src/lib.rs:12-25 (max 200, repeatable for challenge)")
	f.StringVar(&o.home, "dashboard-namespace", "tide-system", "Namespace of the read-only dashboard")
	return cmd
}

func parseLocation(raw string) (stage.SourceRange, error) {
	i := strings.LastIndexByte(raw, ':')
	if i < 1 {
		return stage.SourceRange{}, fmt.Errorf("expected path:start-end")
	}
	lo, hi, ok := strings.Cut(raw[i+1:], "-")
	a, errA := strconv.Atoi(lo)
	b, errB := strconv.Atoi(hi)
	if !ok || errA != nil || errB != nil || a < 1 || b < a || b-a >= 200 {
		return stage.SourceRange{}, fmt.Errorf("expected 1 to 200 lines as path:start-end")
	}
	return stage.SourceRange{Path: raw[:i], Start: a, End: b}, nil
}

func (o inspectionOptions) selection(resource string) (string, []stage.SourceRange, error) {
	name, ok := strings.CutPrefix(resource, "task/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 || len(validation.IsDNS1123Label(o.home)) != 0 {
		return "", nil, fmt.Errorf("require task/name and a valid dashboard namespace")
	}
	if o.challenge && (o.id == "" || o.digest == "" || o.checkpoint == "") {
		return "", nil, fmt.Errorf("require --execution-id, --output-sha256 and --checkpoint from inspect-task")
	}
	if !o.challenge && (len(o.sources) > 1 || o.tree != "base" && o.tree != "candidate" && o.tree != "checked") {
		return "", nil, fmt.Errorf("choose one retained tree and at most one source range")
	}
	var locations []stage.SourceRange
	for _, raw := range o.sources {
		s, err := parseLocation(raw)
		if err != nil {
			return "", nil, err
		}
		locations = append(locations, s)
	}
	return name, locations, nil
}

func (o inspectionOptions) run(cmd *cobra.Command, resource string) error {
	name, locations, err := o.selection(resource)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
	defer cancel()
	ns, err := resolveNamespace()
	if err != nil {
		return err
	}
	if ns == "" {
		ns = "default"
	}
	c, err := K8sClient()
	if err != nil {
		return err
	}
	key := client.ObjectKey{Namespace: ns, Name: name}
	var task tidev1.Task
	if err := c.Get(ctx, key, &task); err != nil {
		return err
	}
	t, err := stage.PinTaskCheck(&task)
	if err != nil {
		return err
	}
	hash := task.Status.StageCheckExecution.Output.SHA256
	if o.id != "" && o.id != t.ExecutionID || o.digest != "" && o.digest != hash {
		return fmt.Errorf("current check identity differs from selection")
	}
	q := stage.TaskInspection{Namespace: ns, Task: name, Tree: o.tree, Target: t, OutputSHA256: hash}
	if o.challenge {
		q.Challenge = &stage.TaskChallenge{Target: t, OutputSHA256: hash, Checkpoint: o.checkpoint,
			Locations: locations, Commands: o.commands}
		if err := q.Challenge.Validate(); err != nil {
			return err
		}
	} else if len(locations) == 1 {
		q.Source = &locations[0]
	}
	result, err := readDashboardInspection(ctx, o.home, q, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	if o.challenge {
		if err := stage.RequestTaskChallenge(ctx, c, key, *q.Challenge, o.dry); err != nil {
			return err
		}
		action := "Challenge recorded. An unresolved verification hold still requires exact tide resume."
		if o.dry {
			action = "Preview only. No write."
		}
		fmt.Fprintln(cmd.ErrOrStderr(), action,
			"The controller rechecks authority, remaining time, reservation and budget before dispatch.")
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
}

func readDashboardInspection(ctx context.Context, home string,
	q stage.TaskInspection, log io.Writer) (*stage.TaskEvidence, error) {
	cfg, err := RESTConfig()
	if err != nil {
		return nil, err
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	pods, err := cs.CoreV1().Pods(home).List(ctx, metav1.ListOptions{LabelSelector: "control-plane=dashboard"})
	if err != nil {
		return nil, err
	}
	name, err := inspectionPod(pods.Items)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	request := cs.CoreV1().RESTClient().Post().Namespace(home).Resource("pods").Name(name).
		SubResource("exec").VersionedParams(&corev1.PodExecOptions{
		Container: "dashboard", Command: []string{"/dashboard", "inspect-task", q.Target.UID, q.OutputSHA256},
		Stdin: true, Stdout: true, Stderr: true,
	}, clientgoscheme.ParameterCodec)
	stream, err := remotecommand.NewSPDYExecutor(cfg, "POST", request.URL())
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	options := remotecommand.StreamOptions{Stdin: bytes.NewReader(data), Stdout: &buf, Stderr: log}
	if err := stream.StreamWithContext(ctx, options); err != nil {
		return nil, fmt.Errorf("dashboard inspection: %w", err)
	}
	var result stage.TaskEvidence
	if json.Unmarshal(buf.Bytes(), &result) != nil || !reflect.DeepEqual(result.Request, q) ||
		q.Challenge != nil && (result.Checked != q.Challenge.Checkpoint || len(result.Proof) == 0) {
		return nil, fmt.Errorf("invalid dashboard inspection response")
	}
	return &result, nil
}

func inspectionPod(pods []corev1.Pod) (string, error) {
	var found string
	for i := range pods {
		p := &pods[i]
		if p.DeletionTimestamp != nil || p.Status.Phase != corev1.PodRunning {
			continue
		}
		for _, condition := range p.Status.Conditions {
			if condition.Type != corev1.PodReady || condition.Status != corev1.ConditionTrue {
				continue
			}
			for _, c := range p.Spec.Containers {
				if c.Name != "dashboard" {
					continue
				}
				for _, mount := range c.VolumeMounts {
					if mount.ReadOnly && mount.MountPath == "/workspaces" {
						if found != "" {
							return "", fmt.Errorf("multiple ready dashboards, wait for rollout")
						}
						found = p.Name
					}
				}
			}
		}
	}
	if found == "" {
		return "", fmt.Errorf("require a ready dashboard with /workspaces mounted read-only")
	}
	return found, nil
}
