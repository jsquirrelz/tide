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
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/jsquirrelz/tide/internal/podreceipt"
)

func newCompactCmd() *cobra.Command {
	var apply bool
	var age time.Duration
	var limit int
	cmd := &cobra.Command{
		Use: "compact", Short: "Preview or archive finished Stage worker receipts and remove their Pods",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			c, err := K8sClient()
			if err != nil {
				return err
			}
			report, err := podreceipt.Sweep(cmd.Context(), c, c, ns, age, apply, limit)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "namespace=%s apply=%t eligible=%d removed=%d held=%d\n",
				ns, apply, report.Eligible, report.Removed, report.Held)
			return err
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "Archive and verify before deleting each worker Pod")
	cmd.Flags().DurationVar(&age, "older-than", time.Hour, "Minimum time since terminal Job condition (at least 10m)")
	cmd.Flags().IntVar(&limit, "limit", 100, "Maximum eligible workers in one pass")
	return cmd
}
