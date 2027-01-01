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
	"strings"

	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func newRepairTaskCmd() *cobra.Command {
	var d stage.TaskDispute
	var dry bool
	cmd := &cobra.Command{
		Use:   "repair-task task/name",
		Short: "Return a resolved requirement dispute for in-scope repair and a fresh independent check",
		Long: "After reviewing the blocked check and running tide resume, select " +
			"disputed declared outputs and explain the observed gap. The next executor starts from its existing " +
			"candidate under the original plan, limits and checks. The reason is retained with the Task and " +
			"sent to the executor. Keep secrets out of it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, ok := strings.CutPrefix(args[0], "task/")
			if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 {
				return fmt.Errorf("repair-task requires task/name")
			}
			if err := d.Validate(); err != nil {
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
			key := client.ObjectKey{Namespace: ns, Name: name}
			if err := stage.RequestTaskRepair(cmd.Context(), c, key, d, dry); err != nil {
				return err
			}
			action := "Repair requested"
			if dry {
				action = "Repair target checked, no write"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s for %s/%s after %s. The controller verifies disputed paths, "+
				"receipts, admission and budget before dispatch. Independent acceptance remains required.\n",
				action, ns, args[0], d.Target.ExecutionID)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&d.Target.UID, "expected-uid", "", "Exact Task UID")
	f.StringVar(&d.Target.ProjectUID, "project-uid", "", "Owning Project UID")
	f.StringVar(&d.Target.StageUID, "stage-uid", "", "Owning Stage UID")
	f.Int64Var(&d.Target.Revision, "revision", 0, "Admitted Stage revision")
	f.StringVar(&d.Target.Digest, "digest", "", "Admitted Stage plan digest")
	f.StringVar(&d.Target.ExecutionID, "execution-id", "", "Settled blocked verification execution ID")
	f.StringVar(&d.OutputSHA256, "output-sha256", "", "SHA-256 of the retained check output")
	f.StringArrayVar(&d.Paths, "path", nil, "Declared file with a disputed observation (repeatable)")
	f.StringVar(&d.Reason, "reason", "", "Reviewed in-scope defect, one line up to 1200 bytes")
	f.BoolVar(&dry, "dry-run", false, "Check API identity and eligibility without writing")
	return cmd
}
