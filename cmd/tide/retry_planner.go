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

	"github.com/jsquirrelz/tide/internal/operator"
	"github.com/spf13/cobra"
)

func newRetryPlannerCmd() *cobra.Command {
	var o operator.PlannerRetryOptions
	cmd := &cobra.Command{
		Use:   "retry-planner stage/name",
		Short: "Request one more attempt after a failed first root planner",
		Long: "Retry a settled, failed first root planner with the same inputs. " +
			"This preserves its receipt and cost. The new attempt uses the normal Project budget " +
			"and requires controller admission.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := o.Target(args[0]); err != nil {
				return err
			}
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
			if err := operator.RequestPlannerRetry(cmd.Context(), c, ns, args[0], o); err != nil {
				return err
			}
			message := "Planner retry requested"
			if o.DryRun {
				message = "Planner retry target checked, no write"
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(),
				"%s for %s/%s after %s. Controller admission and budget checks still apply.\n",
				message, ns, args[0], o.ExecutionID)
			return nil
		},
	}
	cmd.Flags().StringVar(&o.UID, "expected-uid", "", "Exact Stage UID")
	cmd.Flags().StringVar(&o.ProjectUID, "project-uid", "", "Owning Project UID")
	cmd.Flags().StringVar(&o.ExecutionID, "execution-id", "", "Settled failed planner execution ID")
	cmd.Flags().BoolVar(&o.DryRun, "dry-run", false, "Check the target without recording the retry")
	return cmd
}
