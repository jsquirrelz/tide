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

// Package main — runners.go holds the cobra-side wiring (RunE bodies) for
// the read-only subcommands. The pure-Go renderers live in
// describe_budget_run.go and artifact_get_run.go so
// the in-memory client.Client fixtures from controller-runtime/pkg/client/fake
// drive them directly without cobra plumbing.

package main

import (
	"fmt"

	"github.com/spf13/cobra"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// requireStageProject refuses a Project of the removed fixed hierarchy. The
// controller never reconciles one (LegacyTopologyUnsupported), so a mutating
// verb acting on it would record intent nothing will ever read. Deletion via
// `tide cancel` stays available.
func requireStageProject(p *tidev1alpha3.Project) error {
	if p.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		return nil
	}
	return fmt.Errorf("tide: project %q uses the removed Milestone/Phase/Plan/Wave hierarchy (%s); "+
		"recreate it with spec.topologyMode: stages, or delete it with tide cancel",
		p.Name, tidev1alpha3.ReasonLegacyTopologyUnsupported)
}

// runDescribeBudget is the cobra RunE adapter for `tide describe-budget`.
func runDescribeBudget(cmd *cobra.Command, args []string) error {
	project := args[0]
	c, err := K8sClient()
	if err != nil {
		return err
	}
	ns, err := resolveNamespace()
	if err != nil {
		return err
	}
	if ns == "" {
		ns = "default"
	}
	return describeBudgetRun(cmd.Context(), c, ns, project, outputFormat, cmd.OutOrStdout())
}
