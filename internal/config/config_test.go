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

// Package config unit tests verifying YAML parsing, defaults, and
// validation. CTRL-04 specifies a Config struct with PlannerConcurrency,
// ExecutorConcurrency, and per-Kind MaxConcurrentReconciles.
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig writes content to a temp file and returns its path.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return p
}

func TestConfigLoad_DefaultsApplied(t *testing.T) {
	// Empty YAML — every field should fall back to the documented default.
	p := writeConfig(t, "")
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load empty config: %v", err)
	}
	if cfg.ExecutorConcurrency != 4 {
		t.Errorf("ExecutorConcurrency = %d, want 4", cfg.ExecutorConcurrency)
	}
	want := MaxConcurrentReconciles{Project: 1, Task: 16, Stage: 8}
	if cfg.MaxConcurrentReconciles != want {
		t.Errorf("MaxConcurrentReconciles = %+v, want %+v",
			cfg.MaxConcurrentReconciles, want)
	}
}

func TestConfigLoad_AllFieldsExplicit(t *testing.T) {
	yaml := `executorConcurrency: 8
maxConcurrentReconciles:
  project: 3
  task: 17
  stage: 19
`
	p := writeConfig(t, yaml)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ExecutorConcurrency != 8 {
		t.Errorf("ExecutorConcurrency = %d, want 8", cfg.ExecutorConcurrency)
	}
	want := MaxConcurrentReconciles{Project: 3, Task: 17, Stage: 19}
	if cfg.MaxConcurrentReconciles != want {
		t.Errorf("MaxConcurrentReconciles = %+v, want %+v",
			cfg.MaxConcurrentReconciles, want)
	}
}

// TestConfigLoad_IgnoresRemovedHierarchyKeys keeps a ConfigMap rendered for
// the removed Milestone/Phase/Plan/Wave reconcilers loadable: those keys,
// even zero, neither fail validation nor change the surviving values.
func TestConfigLoad_IgnoresRemovedHierarchyKeys(t *testing.T) {
	yaml := `plannerConcurrency: 0
executorConcurrency: 6
maxConcurrentReconciles:
  project: 2
  milestone: 0
  phase: 0
  plan: 0
  wave: 0
  task: 9
  stage: 5
`
	cfg, err := Load(writeConfig(t, yaml))
	if err != nil {
		t.Fatalf("Load with removed-hierarchy keys: %v", err)
	}
	want := MaxConcurrentReconciles{Project: 2, Task: 9, Stage: 5}
	if cfg.ExecutorConcurrency != 6 || cfg.MaxConcurrentReconciles != want {
		t.Errorf("got executor=%d reconciles=%+v, want executor=6 reconciles=%+v",
			cfg.ExecutorConcurrency, cfg.MaxConcurrentReconciles, want)
	}
}

func TestConfigLoad_FileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/path/to/config.yaml")
	if err == nil {
		t.Fatalf("expected error for missing file, got nil")
	}
}

func TestConfigLoad_InvalidYAML(t *testing.T) {
	p := writeConfig(t, "this: : is :: not :: yaml ::: at all\n  - mixed\n -indent")
	_, err := Load(p)
	if err == nil {
		t.Fatalf("expected error for malformed YAML, got nil")
	}
}

func TestConfigLoad_RejectsZeroValues(t *testing.T) {
	// Explicitly zero — defaults must NOT silently overwrite a user's explicit
	// (invalid) choice. Validation rejects.
	p := writeConfig(t, "maxConcurrentReconciles:\n  stage: 0\n")
	_, err := Load(p)
	if err == nil {
		t.Fatalf("expected error for maxConcurrentReconciles.stage=0, got nil")
	}
	if !strings.Contains(err.Error(), "maxConcurrentReconciles.stage") {
		t.Errorf("error %q should mention maxConcurrentReconciles.stage", err.Error())
	}
}

func TestConfigLoad_RejectsNegativeValues(t *testing.T) {
	p := writeConfig(t, "executorConcurrency: -1\n")
	_, err := Load(p)
	if err == nil {
		t.Fatalf("expected error for executorConcurrency=-1, got nil")
	}
	if !strings.Contains(err.Error(), "executorConcurrency") {
		t.Errorf("error %q should mention executorConcurrency", err.Error())
	}
}
