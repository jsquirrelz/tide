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
	"io"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestInspectionPod(t *testing.T) {
	p := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "ready"}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "dashboard", VolumeMounts: []corev1.VolumeMount{{MountPath: "/workspaces", ReadOnly: true}}}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}}
	if name, err := inspectionPod([]corev1.Pod{p}); err != nil || name != "ready" {
		t.Fatal(name, err)
	}
	if _, err := inspectionPod([]corev1.Pod{p, p}); err == nil {
		t.Fatal("ambiguous dashboard")
	}
	p.Spec.Containers[0].VolumeMounts[0].ReadOnly = false
	if _, err := inspectionPod([]corev1.Pod{p}); err == nil {
		t.Fatal("writable dashboard")
	}
}

func TestInspectionFlags(t *testing.T) {
	if loc, err := parseLocation("src/a:b.go:5-7"); err != nil || loc.Path != "src/a:b.go" || loc.Start != 5 || loc.End != 7 {
		t.Fatal(loc, err)
	}
	for _, raw := range []string{"a", "a:1", "a:0-1", "a:2-1", "a:1-201", "a:1-2-3"} {
		if _, err := parseLocation(raw); err == nil {
			t.Fatal(raw)
		}
	}
	for _, args := range [][]string{{"task/t", "--command", "1"}, {"task/t", "--checkpoint", "abcd", "--dry-run"}, {"stage/s"}, {"task/t", "--reason", "pass"}} {
		cmd := newTaskInspectionCmd(true)
		cmd.SetArgs(args)
		cmd.SetErr(io.Discard)
		cmd.SetOut(io.Discard)
		if cmd.Execute() == nil {
			t.Fatal(args)
		}
	}
}
