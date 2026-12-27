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
	"context"
	"encoding/json"
	"io"

	"github.com/spf13/cobra"
	"k8s.io/client-go/kubernetes"

	"github.com/jsquirrelz/tide/internal/taskattempts"
)

// newAttemptsCmd returns the read-only list of a Project's executor attempts.
func newAttemptsCmd() *cobra.Command {
	options := planOptions{}
	task := ""
	c := &cobra.Command{
		Use:   "attempts PROJECT",
		Short: "Show what each Task attempt did with its time, and where its work is",
		Long: "Show what each Task attempt did with its time, and where its work is.\n\n" +
			"For every attempt: its limits and what it used of them, how it ended, the commit it\n" +
			"started from, the commit that keeps unfinished work, and what follows. This command\n" +
			"changes nothing. It reads through the TIDE dashboard, as tide plan does.",
		Example: "  tide attempts my-project --namespace my-namespace\n  tide attempts my-project --task write-docs",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := RESTConfig()
			if err != nil {
				return err
			}
			cs, err := kubernetes.NewForConfig(cfg)
			if err != nil {
				return err
			}
			if options.namespace, err = resolveNamespace(); err != nil {
				return err
			}
			options.project, options.format = args[0], outputFormat
			return attemptsRun(cmd.Context(), cs, options, task, cmd.OutOrStdout())
		},
	}
	c.Flags().StringVar(&task, "task", "", "Only this Task: its name, or its key in the plan")
	c.Flags().StringVar(&options.dashboardNamespace, "dashboard-namespace", "tide-system",
		"Namespace that TIDE runs in")
	return c
}

func attemptsRun(ctx context.Context, cs kubernetes.Interface, options planOptions, task string, out io.Writer) error {
	reader, err := newPlanReader(ctx, cs, options)
	if err != nil {
		return err
	}
	query := map[string]string{"namespace": options.namespace}
	if task != "" {
		query["task"] = task
	}
	body, err := reader.get(ctx, "attempts", query)
	if err != nil {
		return err
	}
	var history taskattempts.History
	if err := json.Unmarshal(body, &history); err != nil || history.Project == "" {
		return errOldDashboard
	}
	return printPlan(out, options.format, history, history.Text)
}
