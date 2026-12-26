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
	"io"
	"os"

	"github.com/jsquirrelz/tide/internal/operator"
	"github.com/spf13/cobra"
)

// planFeedbackMaxBytes bounds a feedback file before the API's own limit of
// 16384 characters applies.
const planFeedbackMaxBytes = 65536

// newRequestChangesCmd is the cobra command constructor for
// `tide request-changes`.
func newRequestChangesCmd() *cobra.Command {
	var options operator.StagePlanChangesOptions
	var feedbackFile string
	c := &cobra.Command{
		Use:   "request-changes <stage/name>",
		Short: "Send a plan that waits for approval back to its planner",
		Long: "Records what has to change in the exact Stage plan you reviewed. A new planner run starts from that " +
			"plan and your feedback and writes the next revision, which needs its own approval. " +
			"The plan you send back can no longer be approved, and none of its Tasks start. " +
			"Only a planner's first plan can be sent back, before its approval; " +
			"replace an approved revision with tide rescope.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if feedbackFile != "" {
				text, err := readPlanFeedback(feedbackFile, cmd.InOrStdin())
				if err != nil {
					return err
				}
				options.Feedback = text
			}
			if _, err := operator.ValidateStagePlanChanges(args[0], options); err != nil {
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
			if err := operator.RequestStagePlanChanges(cmd.Context(), c, ns, args[0], options); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Sent %s/%s revision %d back for changes. "+
				"The planner writes revision %d, which needs its own approval.\n",
				ns, args[0], options.Revision, options.Revision+1)
			return nil
		},
	}
	flags := c.Flags()
	flags.StringVar(&options.UID, "expected-uid", "", "Exact Stage UID")
	flags.StringVar(&options.ProjectUID, "project-uid", "", "Owning Project UID")
	flags.Int64Var(&options.Revision, "revision", 0, "Exact Stage plan revision being sent back")
	flags.StringVar(&options.Digest, "digest", "", "Exact Stage behavioral plan digest being sent back")
	flags.Int64Var(&options.Generation, "generation", 0, "Inspected Stage metadata.generation")
	flags.StringVar(&options.Actor, "actor", "",
		"Operator-supplied provenance; Kubernetes RBAC authorizes the write")
	flags.StringVar(&options.Feedback, "feedback", "", "What has to change, for the planner")
	flags.StringVar(&feedbackFile, "feedback-file", "", "Read the feedback from a file, or from standard input with -")
	c.MarkFlagsMutuallyExclusive("feedback", "feedback-file")
	return c
}

func readPlanFeedback(path string, stdin io.Reader) (string, error) {
	source := stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("tide: read --feedback-file: %w", err)
		}
		defer func() { _ = file.Close() }()
		source = file
	}
	raw, err := io.ReadAll(io.LimitReader(source, planFeedbackMaxBytes+1))
	if err != nil {
		return "", fmt.Errorf("tide: read --feedback-file: %w", err)
	}
	if len(raw) > planFeedbackMaxBytes {
		return "", fmt.Errorf("tide: --feedback-file is larger than %d bytes", planFeedbackMaxBytes)
	}
	return string(raw), nil
}
