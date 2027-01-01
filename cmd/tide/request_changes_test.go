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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequestChangesReadsFeedbackAndRequiresTheReviewedPlan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.md")
	if err := os.WriteFile(path, []byte("the importer depends on the schema\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(t.TempDir(), "large.md")
	if err := os.WriteFile(large, bytes.Repeat([]byte("x"), planFeedbackMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, path, stdin, want, failure string }{
		{name: "file", path: path, want: "the importer depends on the schema\n"},
		{name: "standard input", path: "-", stdin: "from a pipe", want: "from a pipe"},
		{name: "missing file", path: path + ".absent", failure: "read --feedback-file"},
		{name: "too large", path: large, failure: "larger than"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := readPlanFeedback(test.path, strings.NewReader(test.stdin))
			if got != test.want || (err == nil) != (test.failure == "") || err != nil && !strings.Contains(err.Error(), test.failure) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	reviewed := []string{"request-changes", "stage/plan", "--revision", "1", "--digest", strings.Repeat("a", 64), "--expected-uid", "s", "--project-uid", "p", "--generation", "1", "--actor", "me"}
	for _, args := range [][]string{
		reviewed,
		{"request-changes", "stage/plan", "--feedback", "change it"},
		{"request-changes", "a-project", "--feedback", "change it"},
	} {
		root := newTestRoot(t)
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "requires stage/name") {
			t.Errorf("%v: got %v, want a complete reviewed plan and feedback", args, err)
		}
	}
}

func TestRetryPlannerNeedsExactTarget(t *testing.T) {
	for _, args := range [][]string{
		{"retry-planner", "stage/plan", "--project-uid", "p", "--expected-uid", "s"},
		{"retry-planner", "task/plan", "--project-uid", "p", "--expected-uid", "s", "--execution-id", "e"},
		{"retry-planner", "stage/plan", "--dry-run", "--execution-id", "e"},
	} {
		root := newTestRoot(t)
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "requires stage/name") {
			t.Fatalf("%v: %v", args, err)
		}
	}
}
