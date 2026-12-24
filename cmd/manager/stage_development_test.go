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
	"flag"
	"strings"
	"testing"
)

func TestDevelopmentStageRuntimeRequiresIsolatedNamespace(t *testing.T) {
	for _, namespace := range []string{"", "qualification", "INVALID"} {
		got, err := developmentStageNamespace(false, namespace)
		if err != nil || got != "" {
			t.Fatalf("disabled development runtime enabled admission: %q, %v", got, err)
		}
	}
	for _, namespace := range []string{"", " ", "qualification/other", "INVALID", strings.Repeat("a", 64)} {
		if got, err := developmentStageNamespace(true, namespace); err == nil || got != "" {
			t.Fatalf("unsafe development namespace was accepted: %q, %v", got, err)
		}
	}
	if got, err := developmentStageNamespace(true, "stage-qualification"); err != nil || got != "stage-qualification" {
		t.Fatalf("explicit development namespace was rejected: %q, %v", got, err)
	}
}

func TestStageRuntimeGates(t *testing.T) {
	for _, tc := range []struct {
		args                    []string
		legacy, admit, dispatch bool
	}{
		{nil, false, false, false},
		{nil, true, true, true},
		{[]string{"--stage-admission-enabled"}, false, true, false},
		{[]string{"--stage-dispatch-enabled"}, false, false, true},
		{[]string{"--stage-dispatch-enabled=false"}, true, true, false},
		{[]string{"--stage-admission-enabled=false"}, true, false, true},
		{[]string{"--stage-admission-enabled=false", "--stage-dispatch-enabled=false"}, true, false, false},
	} {
		flags := flag.NewFlagSet("test", flag.ContinueOnError)
		a := flags.Bool("stage-admission-enabled", false, "")
		d := flags.Bool("stage-dispatch-enabled", false, "")
		if err := flags.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		admit, dispatch, ns, err := stageRuntimeGates(flags, tc.legacy, *a, *d, "isolated")
		if err != nil || admit != tc.admit || dispatch != tc.dispatch || (ns == "isolated") != admit {
			t.Fatalf("gates for %+v returned %v %v %q %v", tc, admit, dispatch, ns, err)
		}
		if _, _, _, err := stageRuntimeGates(flags, tc.legacy, *a, *d, ""); (err != nil) != (tc.admit || tc.dispatch) {
			t.Fatalf("wrong namespace guard for %+v", tc)
		}
	}
}
