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

// Package kind_integration — Phase 56 FAN-02 helm-template render contract
// test. TestFanoutEnvDefaultsRender/TestFanoutEnvLevelOverride pin the
// chart-first contract: the manager Deployment must render
// TIDE_FANOUT_MAXSHAPE_TASK and TIDE_FANOUT_AGGREGATE_CAP sourced from
// .Values.fanout.*, mirroring TestConfigMapPlannerConcurrencyDefaultIsFour's
// exact `helm template` + assert shape.
package kind_integration

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestFanoutEnvDefaultsRender renders the Helm chart with default values and
// asserts the rendered manager Deployment carries TIDE_FANOUT_MAXSHAPE_TASK=5
// and TIDE_FANOUT_AGGREGATE_CAP=10 (Phase 56 FAN-02 compiled defaults).
func TestFanoutEnvDefaultsRender(t *testing.T) {
	chartDir := filepath.Join("..", "..", "..", "charts", "tide")
	cmd := exec.Command("helm", "template", "tide", chartDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, out)
	}
	outStr := string(out)

	if !strings.Contains(outStr, "TIDE_FANOUT_MAXSHAPE_TASK\n          value: \"5\"") {
		t.Errorf("helm template default render must contain TIDE_FANOUT_MAXSHAPE_TASK=5 (FAN-02); got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "TIDE_FANOUT_AGGREGATE_CAP\n          value: \"10\"") {
		t.Errorf("helm template default render must contain TIDE_FANOUT_AGGREGATE_CAP=10 (FAN-02); got:\n%s", outStr)
	}
}

// TestFanoutEnvLevelOverride pins the D-C4-style per-level override contract
// via a real `helm template` invocation: `--set
// fanout.levels.task.maxShape=3` must render 3 on TIDE_FANOUT_MAXSHAPE_TASK
// while leaving the aggregate cap at its chart default.
func TestFanoutEnvLevelOverride(t *testing.T) {
	chartDir := filepath.Join("..", "..", "..", "charts", "tide")
	cmd := exec.Command("helm", "template", "tide", chartDir, "--set", "fanout.levels.task.maxShape=3")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, out)
	}
	outStr := string(out)

	if !strings.Contains(outStr, "TIDE_FANOUT_MAXSHAPE_TASK\n          value: \"3\"") {
		t.Errorf("--set fanout.levels.task.maxShape=3 should render 3 on TIDE_FANOUT_MAXSHAPE_TASK, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "TIDE_FANOUT_AGGREGATE_CAP\n          value: \"10\"") {
		t.Errorf("overriding task maxShape should NOT affect TIDE_FANOUT_AGGREGATE_CAP (per-field scoping), got:\n%s", outStr)
	}
}
