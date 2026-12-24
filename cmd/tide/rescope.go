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

// rescope.go — `tide rescope stage/<name>` cobra command (Phase 62 OVR-02).
// Rescope replaces one admitted Stage revision with a pinned replacement
// proposal; the flags and the leased patch live in rescope_stage.go.
package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// newRescopeCmd constructs the cobra command for `tide rescope`.
func newRescopeCmd() *cobra.Command {
	var options stageRescopeOptions
	c := &cobra.Command{
		Use:   "rescope stage/<name>",
		Short: "Replace a Stage revision",
		Long: "Review the affected branch with --dry-run and supply a pinned replacement proposal.\n" +
			"Use --mode drain to wait for running Jobs or --mode cull to cancel them.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !strings.HasPrefix(args[0], "stage/") {
				return fmt.Errorf("tide: rescope targets stage/<name>; got %q", args[0])
			}
			return options.run(cmd, args[0])
		},
	}
	options.flags(c)
	return c
}
