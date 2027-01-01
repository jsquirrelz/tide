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
	"strings"
	"testing"
)

func TestRepairTaskFlags(t *testing.T) {
	cmd := newRepairTaskCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	for _, name := range []string{"project-uid", "expected-uid", "stage-uid", "digest", "revision", "execution-id", "output-sha256", "path", "reason", "dry-run"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Fatal(name)
		}
	}
	for _, args := range [][]string{{"stage/scope"}, {"task/owner", "--dry-run"}, {"task/owner", "--path", "file", "--reason", "missing check"}} {
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "requires task/name") && !strings.Contains(err.Error(), "identifiers") {
			t.Fatal("incomplete request", args, err)
		}
	}
}
