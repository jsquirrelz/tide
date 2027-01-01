/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

// Plan 04-07 Task 1 — RED tests for the cobra-based `tide` CLI skeleton.
// Tests cover: help output enumerates all D-C3 verbs, root command exposes the
// kubectl-aligned persistent flags via genericclioptions, --version prints,
// signal cancel propagates to long-running subcommands, and the stub-verb
// surface is wired so `tide --help` lists the post-04-08 verbs today.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// testScheme registers the core and TIDE types for the fake clients.
func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(s))
	utilruntime.Must(tidev1alpha3.AddToScheme(s))
	return s
}

// newTestRoot returns a fresh root command tree for isolated testing — each
// test mutates flags/args independently. The production binary uses the
// package-level rootCmd (see main.go); the test-only constructor calls the
// same init seam.
func newTestRoot(t *testing.T) *cobra.Command {
	t.Helper()
	return buildRootForTest()
}

func TestHelpListsAllVerbs(t *testing.T) {
	root := newTestRoot(t)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("--help returned error: %v", err)
	}

	got := out.String()
	wantVerbs := []string{
		"apply",
		"watch",
		"tail",
		"approve",
		"request-changes",
		"retry-planner",
		"reject",
		"cancel",
		"resume",
		"cull",
		"rescope",
		"artifact-get",
		"describe-budget",
		"completion",
	}
	for _, v := range wantVerbs {
		if !strings.Contains(got, v) {
			t.Errorf("--help missing verb %q\nfull output:\n%s", v, got)
		}
	}
	for _, sub := range root.Commands() {
		switch sub.Name() {
		case "inspect-wave", "export-envelopes", "import-envelopes", "budget":
			t.Errorf("root registers removed verb %q", sub.Name())
		}
	}
}

func TestVersionFlagPrintsStableShape(t *testing.T) {
	root := newTestRoot(t)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"--version"})
	if err := root.Execute(); err != nil {
		t.Fatalf("--version returned error: %v", err)
	}
	got := out.String()
	// Default version is "dev" (ldflag-overridable). Cobra renders it as the
	// program name + space + version + newline.
	if !strings.Contains(got, "dev") {
		t.Errorf("expected --version output to contain default 'dev'; got %q", got)
	}
}

func TestPersistentFlagsAvailable(t *testing.T) {
	root := newTestRoot(t)
	for _, name := range []string{"kubeconfig", "context", "namespace", "output"} {
		f := root.PersistentFlags().Lookup(name)
		if f == nil {
			t.Errorf("expected persistent flag --%s on root command", name)
		}
	}
	// Ensure -o short form maps to --output (kubectl convention).
	if f := root.PersistentFlags().ShorthandLookup("o"); f == nil || f.Name != "output" {
		t.Errorf("expected -o shorthand to map to --output; got %+v", f)
	}
}

func TestSignalCancelPropagatesToContext(t *testing.T) {
	// Build a sentinel subcommand that blocks on the cobra context and
	// records observed cancellation. The production cmd/tide/main.go threads
	// signal.NotifyContext into rootCmd.ExecuteContext; the equivalent here
	// is an explicit ctx-cancel via context.WithCancel.
	root := newTestRoot(t)
	var observed bool
	sentinel := &cobra.Command{
		Use: "blocker",
		RunE: func(cmd *cobra.Command, args []string) error {
			<-cmd.Context().Done()
			observed = true
			return cmd.Context().Err()
		},
	}
	root.AddCommand(sentinel)

	ctx, cancel := context.WithCancel(context.Background())
	root.SetArgs([]string{"blocker"})

	done := make(chan error, 1)
	go func() {
		done <- root.ExecuteContext(ctx)
	}()

	// Give the goroutine a moment to enter the RunE block, then cancel.
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunE did not return within 1s of ctx cancel")
	}
	if !observed {
		t.Fatal("RunE returned without observing ctx.Done()")
	}
}

func TestUseResolvesFromArgv0(t *testing.T) {
	// Pitfall 27 — `Use` is `filepath.Base(os.Args[0])` so Krew-installed
	// `kubectl-tide` and direct `tide` invocations both show the right name
	// in help output. Cobra surfaces the resolved Use in Command.Use.
	root := newTestRoot(t)
	if root.Use == "" {
		t.Fatal("expected non-empty Use on root command")
	}
	// In the test binary the basename is the *.test executable; we only
	// assert non-emptiness here. The production main.go anchors the real
	// behaviour.
	_ = os.Args[0]
}

func TestApplyRequiresFFlag(t *testing.T) {
	root := newTestRoot(t)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"apply"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected `tide apply` (no -f) to error; got nil")
	}
}

// writePromptFile drops content into a t.TempDir() file and returns its path.
func writePromptFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write prompt file: %v", err)
	}
	return path
}

// TestLoadPromptFileTrimsOneTrailingNewline — D-11: content is inlined
// verbatim except exactly one trailing newline (LF or CRLF) is trimmed.
func TestLoadPromptFileTrimsOneTrailingNewline(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"single trailing LF trimmed", "Build the thing.\n", "Build the thing."},
		{"trailing CRLF loses both bytes", "Build the thing.\r\n", "Build the thing."},
		{"only one trailing newline trimmed", "line1\n\n", "line1\n"},
		{"no trailing newline left verbatim", "no newline", "no newline"},
		{"interior newlines preserved", "a\n\nb\n", "a\n\nb"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loadPromptFile(writePromptFile(t, tc.content))
			if err != nil {
				t.Fatalf("loadPromptFile: %v", err)
			}
			if got != tc.want {
				t.Errorf("loadPromptFile = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestLoadPromptFileSizeCap — D-11: files over 256 KiB are rejected before
// any apiserver contact; a file of exactly the cap is accepted.
func TestLoadPromptFileSizeCap(t *testing.T) {
	t.Run("one byte over cap rejected", func(t *testing.T) {
		path := writePromptFile(t, strings.Repeat("a", maxPromptFileBytes+1))
		_, err := loadPromptFile(path)
		if err == nil {
			t.Fatal("expected size-cap error; got nil")
		}
		for _, want := range []string{path, "262145", "262144"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("size-cap error missing %q: %v", want, err)
			}
		}
	})
	t.Run("exactly at cap accepted", func(t *testing.T) {
		got, err := loadPromptFile(writePromptFile(t, strings.Repeat("a", maxPromptFileBytes)))
		if err != nil {
			t.Fatalf("expected 262144-byte file accepted; got %v", err)
		}
		if len(got) != maxPromptFileBytes {
			t.Errorf("content length = %d, want %d", len(got), maxPromptFileBytes)
		}
	})
}

// TestLoadPromptFileRejectsEmptyAndWhitespace — D-11: an empty or
// whitespace-only prompt is a mistake; fail loudly.
func TestLoadPromptFileRejectsEmptyAndWhitespace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"empty file", ""},
		{"whitespace-only file", "  \n\t\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writePromptFile(t, tc.content)
			_, err := loadPromptFile(path)
			if err == nil {
				t.Fatal("expected empty/whitespace error; got nil")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error missing path %q: %v", path, err)
			}
			if !strings.Contains(err.Error(), "empty or whitespace-only") {
				t.Errorf("error missing 'empty or whitespace-only': %v", err)
			}
		})
	}
}

func TestLoadPromptFileNonexistentPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.md")
	_, err := loadPromptFile(path)
	if err == nil {
		t.Fatal("expected read error for nonexistent path; got nil")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error missing path %q: %v", path, err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected error wrapping os.ErrNotExist; got %v", err)
	}
}

const testProjectYAML = `apiVersion: tideproject.k8s/v1alpha3
kind: Project
metadata:
  name: demo
spec:
  targetRepo: https://example.com/repo.git
`

const testConfigMapYAML = `apiVersion: v1
kind: ConfigMap
metadata:
  name: extra
data:
  k: v
`

// TestApplyPromptFileInjectsIntoSingleProject — happy path: a single-Project
// manifest without spec.outcomePrompt gets the loaded content injected.
func TestApplyPromptFileInjectsIntoSingleProject(t *testing.T) {
	promptPath := writePromptFile(t, "Build the thing.\n")
	obj, err := prepareApplyObject([]byte(testProjectYAML), "m.yaml", promptPath)
	if err != nil {
		t.Fatalf("prepareApplyObject: %v", err)
	}
	got, found, err := unstructured.NestedString(obj.Object, "spec", "outcomePrompt")
	if err != nil || !found {
		t.Fatalf("spec.outcomePrompt not set (found=%v, err=%v)", found, err)
	}
	if got != "Build the thing." {
		t.Errorf("spec.outcomePrompt = %q, want %q", got, "Build the thing.")
	}
	// Pre-existing spec fields survive the injection.
	repo, _, _ := unstructured.NestedString(obj.Object, "spec", "targetRepo")
	if repo != "https://example.com/repo.git" {
		t.Errorf("spec.targetRepo clobbered: %q", repo)
	}
}

// TestApplyPromptFileConflictErrors — D-09: a manifest that already sets
// spec.outcomePrompt errors loudly; no silent override.
func TestApplyPromptFileConflictErrors(t *testing.T) {
	manifest := testProjectYAML + "  outcomePrompt: already here\n"
	promptPath := writePromptFile(t, "Build the thing.\n")
	_, err := prepareApplyObject([]byte(manifest), "m.yaml", promptPath)
	if err == nil {
		t.Fatal("expected D-09 conflict error; got nil")
	}
	for _, want := range []string{"spec.outcomePrompt", "--prompt-file"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("conflict error missing %q: %v", want, err)
		}
	}
}

// TestApplyPromptFileDocumentCounting — D-10: exactly one Project document
// required; zero, multiple, or extra non-Project docs all fail loudly.
func TestApplyPromptFileDocumentCounting(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		wantErr  string
	}{
		{
			name:     "zero Project documents",
			manifest: testConfigMapYAML,
			wantErr:  "0 Project documents",
		},
		{
			name:     "two Project documents",
			manifest: testProjectYAML + "---\n" + testProjectYAML,
			wantErr:  "2 Project documents",
		},
		{
			name:     "one Project plus one non-Project document",
			manifest: testProjectYAML + "---\n" + testConfigMapYAML,
			wantErr:  "single-document manifest",
		},
	}
	promptContent := "Build the thing.\n"
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			promptPath := writePromptFile(t, promptContent)
			_, err := prepareApplyObject([]byte(tc.manifest), "m.yaml", promptPath)
			if err == nil {
				t.Fatal("expected document-count error; got nil")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error missing %q: %v", tc.wantErr, err)
			}
		})
	}
	// The mixed-doc error also names the total document count.
	t.Run("mixed-doc error names the count", func(t *testing.T) {
		promptPath := writePromptFile(t, promptContent)
		_, err := prepareApplyObject([]byte(testProjectYAML+"---\n"+testConfigMapYAML), "m.yaml", promptPath)
		if err == nil || !strings.Contains(err.Error(), "2 documents") {
			t.Errorf("expected error naming '2 documents'; got %v", err)
		}
	})
}

// TestApplyPromptFileStillRequiresFFlag — the missing -f error fires
// regardless of --prompt-file (flag order-independent).
func TestApplyPromptFileStillRequiresFFlag(t *testing.T) {
	promptPath := writePromptFile(t, "Build the thing.\n")
	root := newTestRoot(t)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"apply", "--prompt-file", promptPath})
	err := root.Execute()
	if err == nil {
		t.Fatal("expected `tide apply --prompt-file` (no -f) to error; got nil")
	}
	if !strings.Contains(err.Error(), "-f") {
		t.Errorf("expected missing -f error; got %v", err)
	}
}

// TestApplyPromptFileFlagRegistered — `tide apply --help` lists --prompt-file.
func TestApplyPromptFileFlagRegistered(t *testing.T) {
	root := newTestRoot(t)
	apply, _, err := root.Find([]string{"apply"})
	if err != nil {
		t.Fatalf("find apply command: %v", err)
	}
	if apply.Flags().Lookup("prompt-file") == nil {
		t.Error("expected --prompt-file flag on `tide apply`")
	}
}

// TestApplyWithoutPromptFileKeepsFirstDocBehavior — without --prompt-file a
// multi-doc manifest decodes the FIRST document exactly as before this change.
func TestApplyWithoutPromptFileKeepsFirstDocBehavior(t *testing.T) {
	manifest := testProjectYAML + "---\n" + testConfigMapYAML
	obj, err := prepareApplyObject([]byte(manifest), "m.yaml", "")
	if err != nil {
		t.Fatalf("prepareApplyObject without --prompt-file: %v", err)
	}
	if obj.GetKind() != "Project" || obj.GetName() != "demo" {
		t.Errorf("expected first doc (Project/demo); got %s/%s", obj.GetKind(), obj.GetName())
	}
	if _, found, _ := unstructured.NestedString(obj.Object, "spec", "outcomePrompt"); found {
		t.Error("no --prompt-file given, but spec.outcomePrompt was set")
	}
}

// TestStubVerbsRequireArgs replaces the plan 04-07-era stub assertion. The
// plan-04-08 write-back verbs (approve / reject / cancel / resume / tail) are
// now real subcommands — they no longer return "not yet implemented" errors.
// Instead, each rejects an invocation without the required <project> / <task>
// arg via cobra's Args: ExactArgs(1) guard.
func TestStubVerbsRequireArgs(t *testing.T) {
	for _, verb := range []string{"tail", "approve", "request-changes", "reject", "cancel", "resume"} {
		root := newTestRoot(t)
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{verb})
		err := root.Execute()
		if err == nil {
			t.Errorf("expected %q (no args) to return error; got nil", verb)
		}
	}
}

func TestUnpinnedImageWarnings(t *testing.T) {
	const tag, repo = "example.com/worker:v1", "example.com/worker@sha256:"
	pinned := repo + strings.Repeat("a", 64)
	line := func(field, image, consequence string) string {
		return fmt.Sprintf("warning: %s is %q, not name@sha256:<64 lowercase hex digits>; %s will not start", field, image, consequence)
	}
	shared := func(image string) []string {
		return []string{line("spec.subagent.image", image, "planning and Tasks")}
	}
	for _, tc := range []struct {
		name, kind, image, stage, task string
		want                           []string
	}{
		{name: "no image"},
		{name: "pinned", image: pinned},
		{name: "another kind", kind: "ConfigMap", image: tag},
		{name: "tag", image: tag, want: shared(tag)},
		{name: "63 digits", image: pinned[:len(pinned)-1], want: shared(pinned[:len(pinned)-1])},
		{name: "65 digits", image: pinned + "a", want: shared(pinned + "a")},
		{name: "uppercase digest", image: repo + strings.Repeat("A", 64), want: shared(repo + strings.Repeat("A", 64))},
		{name: "stage tag", stage: tag, want: []string{line("spec.subagent.levels.stage.image", tag, "planning")}},
		{name: "task tag", task: tag, want: []string{line("spec.subagent.levels.task.image", tag, "Tasks")}},
		{name: "both levels pinned over a tag", image: tag, stage: pinned, task: pinned},
		{name: "stage pinned over a tag", image: tag, stage: pinned, want: []string{line("spec.subagent.image", tag, "Tasks")}},
		{name: "stage tag over a pinned default", image: pinned, stage: tag, want: []string{line("spec.subagent.levels.stage.image", tag, "planning")}},
		{name: "a tag at each level", image: pinned, stage: tag, task: tag + "-task", want: []string{
			line("spec.subagent.levels.stage.image", tag, "planning"), line("spec.subagent.levels.task.image", tag+"-task", "Tasks")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := tc.kind
			if kind == "" {
				kind = "Project"
			}
			// An empty image is as good as none.
			obj := &unstructured.Unstructured{Object: map[string]any{"kind": kind, "spec": map[string]any{"subagent": map[string]any{
				"image":  tc.image,
				"levels": map[string]any{"stage": map[string]any{"image": tc.stage}, "task": map[string]any{"image": tc.task}},
			}}}}
			if got := unpinnedImageWarnings(obj); !slices.Equal(got, tc.want) {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
	if got := unpinnedImageWarnings(&unstructured.Unstructured{Object: map[string]any{"kind": "Project"}}); got != nil {
		t.Fatalf("a Project without spec.subagent warns: %q", got)
	}
}
