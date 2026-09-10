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

// Plan 55-02 Task 1 — table-driven tests for ProtectedPaths and
// ComputeManifestIntersection (SYS-03).
package systemloop

import (
	"reflect"
	"testing"
)

func TestProtectedPaths(t *testing.T) {
	base := []string{
		"internal/systemloop/",
		"internal/eval/",
		"internal/gates/",
		"internal/subagent/common/templates/",
	}

	tests := []struct {
		name string
		kind string
		want []string
	}{
		{
			name: "config kind returns 4-entry base set",
			kind: "config",
			want: base,
		},
		{
			name: "runtime kind returns 4-entry base set",
			kind: "runtime",
			want: base,
		},
		{
			name: "template kind returns 5-entry set including evals docs",
			kind: "template",
			want: append(append([]string{}, base...), "docs/templates/minimal-loop-project/evals/"),
		},
		{
			name: "prompt kind returns 5-entry set including evals docs",
			kind: "prompt",
			want: append(append([]string{}, base...), "docs/templates/minimal-loop-project/evals/"),
		},
		{
			name: "unrecognized kind falls back to 4-entry base set",
			kind: "bogus",
			want: base,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ProtectedPaths(tt.kind)
			if len(got) != len(tt.want) {
				t.Fatalf("ProtectedPaths(%q) = %d entries, want %d: got=%v want=%v", tt.kind, len(got), len(tt.want), got, tt.want)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ProtectedPaths(%q) = %v, want %v", tt.kind, got, tt.want)
			}
		})
	}
}

func TestProtectedPaths_MutationSafety(t *testing.T) {
	// Mutating a returned slice must not corrupt the compiled-in base set —
	// each call must return an independent copy.
	got := ProtectedPaths("config")
	got[0] = "corrupted/"

	fresh := ProtectedPaths("config")
	if fresh[0] == "corrupted/" {
		t.Fatal("ProtectedPaths returned a shared slice — mutation leaked across calls")
	}
}

func TestManifestIntersection(t *testing.T) {
	tests := []struct {
		name         string
		changedPaths []string
		protected    []string
		want         []string
	}{
		{
			name:         "prefix hit under internal/eval/",
			changedPaths: []string{"internal/eval/render_test.go"},
			protected:    ProtectedPaths("template"),
			want:         []string{"internal/eval/render_test.go"},
		},
		{
			name:         "boundary-safe: internal/evalx/ does NOT match protected internal/eval/",
			changedPaths: []string{"internal/evalx/foo.go"},
			protected:    []string{"internal/eval/"},
			want:         nil,
		},
		{
			name:         "unprotected path under config kind produces no hit",
			changedPaths: []string{"cmd/tide/approve.go"},
			protected:    ProtectedPaths("config"),
			want:         nil,
		},
		{
			name:         "unclean path is path.Clean-normalized before matching",
			changedPaths: []string{"./internal/eval/foo.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"internal/eval/foo.go"},
		},
		{
			name:         "exact directory path (no trailing file) matches its own protected prefix",
			changedPaths: []string{"internal/eval"},
			protected:    []string{"internal/eval/"},
			want:         []string{"internal/eval"},
		},
		{
			name:         "non-directory protected entry matches only by exact equality",
			changedPaths: []string{"go.mod", "go.mod.bak"},
			protected:    []string{"go.mod"},
			want:         []string{"go.mod"},
		},
		{
			name:         "template/prompt-only evals docs protected path hits",
			changedPaths: []string{"docs/templates/minimal-loop-project/evals/README.md"},
			protected:    ProtectedPaths("prompt"),
			want:         []string{"docs/templates/minimal-loop-project/evals/README.md"},
		},
		{
			name:         "template/prompt-only evals docs protected path does NOT hit for config kind",
			changedPaths: []string{"docs/templates/minimal-loop-project/evals/README.md"},
			protected:    ProtectedPaths("config"),
			want:         nil,
		},
		{
			name:         "duplicate changed paths de-duplicate in the result",
			changedPaths: []string{"internal/gates/annotation.go", "./internal/gates/annotation.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"internal/gates/annotation.go"},
		},
		{
			name:         "result is sorted",
			changedPaths: []string{"internal/subagent/common/templates/z.tmpl", "internal/eval/a.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"internal/eval/a.go", "internal/subagent/common/templates/z.tmpl"},
		},
		{
			name:         "absolute path form fails closed as a hit (cannot dodge the relative-prefix match)",
			changedPaths: []string{"/internal/eval/x.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"/internal/eval/x.go"},
		},
		{
			name:         "parent-relative path form fails closed as a hit",
			changedPaths: []string{"../tide/internal/eval/x.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"../tide/internal/eval/x.go"},
		},
		{
			name:         "bare .. fails closed as a hit",
			changedPaths: []string{".."},
			protected:    ProtectedPaths("runtime"),
			want:         []string{".."},
		},
		{
			name:         "path Cleaning to a parent-relative form fails closed as a hit",
			changedPaths: []string{"a/../../internal/eval/x.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"../internal/eval/x.go"},
		},
		{
			name:         "absolute path fails closed even when it names nothing protected",
			changedPaths: []string{"/etc/passwd"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"/etc/passwd"},
		},
		{
			name:         "interior .. that still Cleans repo-relative matches normally",
			changedPaths: []string{"internal/../internal/eval/foo.go"},
			protected:    ProtectedPaths("runtime"),
			want:         []string{"internal/eval/foo.go"},
		},
		{
			name:         "nil changedPaths returns nil",
			changedPaths: nil,
			protected:    ProtectedPaths("runtime"),
			want:         nil,
		},
		{
			name:         "nil protected returns nil",
			changedPaths: []string{"internal/eval/foo.go"},
			protected:    nil,
			want:         nil,
		},
		{
			name:         "both nil returns nil",
			changedPaths: nil,
			protected:    nil,
			want:         nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ComputeManifestIntersection(tt.changedPaths, tt.protected)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ComputeManifestIntersection(%v, %v) = %v, want %v", tt.changedPaths, tt.protected, got, tt.want)
			}
		})
	}
}
