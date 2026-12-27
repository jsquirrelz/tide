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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/jsquirrelz/tide/internal/planreview"
)

const (
	planFormatHuman = "human"
	planFormatJSON  = "json"
)

type planOptions struct {
	project, namespace, stage string
	dashboardNamespace        string
	revision, from, to        int64
	full                      bool
	format                    string
}

// newPlanCmd returns the read-only plan commands. They only send GET requests:
// a decision stays with tide approve and tide request-changes.
func newPlanCmd() *cobra.Command {
	options := planOptions{}
	c := &cobra.Command{
		Use:   "plan",
		Short: "Read a Stage plan, or compare two of its revisions",
		Long: "Read a Stage plan, or compare two of its revisions.\n\n" +
			"These commands change nothing. The plan comes from the TIDE dashboard, through the\n" +
			"Kubernetes API server. Approve a plan with tide approve, or send it back with\n" +
			"tide request-changes.",
	}
	c.PersistentFlags().StringVar(&options.stage, "stage", "",
		"Stage to read, when the Project has more than one with a plan")
	c.PersistentFlags().StringVar(&options.dashboardNamespace, "dashboard-namespace", "tide-system",
		"Namespace that TIDE runs in")

	type reading func(context.Context, kubernetes.Interface, planOptions, io.Writer) error
	run := func(read reading) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			cfg, err := RESTConfig()
			if err != nil {
				return err
			}
			cs, err := kubernetes.NewForConfig(cfg)
			if err != nil {
				return fmt.Errorf("build k8s clientset: %w", err)
			}
			if options.namespace, err = resolveNamespace(); err != nil {
				return err
			}
			options.project, options.format = args[0], outputFormat
			return read(cmd.Context(), cs, options, cmd.OutOrStdout())
		}
	}
	show := &cobra.Command{
		Use:     "show PROJECT",
		Short:   "Show one plan revision with everything a decision needs",
		Example: "  tide plan show my-project --namespace my-namespace\n  tide plan show my-project --revision 2 --full",
		Args:    cobra.ExactArgs(1),
		RunE:    run(planShowRun),
	}
	show.Flags().Int64Var(&options.revision, "revision", 0, "Revision to show (default: the current one)")
	show.Flags().BoolVar(&options.full, "full", false, "Also print the Task prompts and the written plan")
	diff := &cobra.Command{
		Use:     "diff PROJECT",
		Short:   "Show what a plan revision changes and what it loses",
		Example: "  tide plan diff my-project --namespace my-namespace\n  tide plan diff my-project --from 2 --to 3",
		Args:    cobra.ExactArgs(1),
		RunE:    run(planDiffRun),
	}
	diff.Flags().Int64Var(&options.from, "from", 0, "Earlier revision (default: the one before --to)")
	diff.Flags().Int64Var(&options.to, "to", 0, "Later revision (default: the current one)")
	c.AddCommand(show, diff)
	return c
}

func planShowRun(ctx context.Context, cs kubernetes.Interface, options planOptions, out io.Writer) error {
	reader, err := newPlanReader(ctx, cs, options)
	if err != nil {
		return err
	}
	view, err := reader.read(ctx, options.stage, options.revision)
	if err != nil {
		return err
	}
	return printPlan(out, options.format, view, func() string { return view.Text(options.full) })
}

func planDiffRun(ctx context.Context, cs kubernetes.Interface, options planOptions, out io.Writer) error {
	reader, err := newPlanReader(ctx, cs, options)
	if err != nil {
		return err
	}
	to, err := reader.read(ctx, options.stage, options.to)
	if err != nil {
		return err
	}
	earlier := options.from
	if earlier == 0 {
		n := slices.Index(to.Revisions, to.Revision)
		if n < 1 {
			return fmt.Errorf("tide: stage %s retains no revision before %d to compare with", to.Stage.Name, to.Revision)
		}
		earlier = to.Revisions[n-1]
	}
	from, err := reader.read(ctx, to.Stage.Name, earlier)
	if err != nil {
		return err
	}
	diff, err := planreview.Compare(from, to)
	if err != nil {
		return fmt.Errorf("tide: %w", err)
	}
	return printPlan(out, options.format, diff, diff.Text)
}

func printPlan(out io.Writer, format string, value any, text func() string) error {
	if format != planFormatJSON {
		_, err := io.WriteString(out, text())
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// planReader asks the dashboard for plans. The dashboard already reads the
// retained workspace, so no helper Pod and no write access are needed.
type planReader struct {
	cs                 kubernetes.Interface
	project, namespace string
	service            corev1.Service
}

func newPlanReader(ctx context.Context, cs kubernetes.Interface, options planOptions) (*planReader, error) {
	if options.format != planFormatHuman && options.format != planFormatJSON {
		return nil, fmt.Errorf("tide: --output must be human or json, not %q", options.format)
	}
	home := options.dashboardNamespace
	services, err := cs.CoreV1().Services(home).List(ctx, metav1.ListOptions{LabelSelector: "control-plane=dashboard"})
	if err != nil {
		return nil, fmt.Errorf("tide: find the TIDE dashboard in namespace %s: %w", home, err)
	}
	if len(services.Items) == 0 {
		return nil, fmt.Errorf("tide: no TIDE dashboard in namespace %s; name its namespace with --dashboard-namespace", home)
	}
	if len(services.Items) > 1 {
		names := make([]string, len(services.Items))
		for n, service := range services.Items {
			names[n] = service.Name
		}
		return nil, fmt.Errorf("tide: namespace %s has more than one TIDE dashboard: %s", home, strings.Join(names, ", "))
	}
	return &planReader{cs: cs, project: options.project, namespace: options.namespace, service: services.Items[0]}, nil
}

// read gets one revision. Without a Stage or a revision the dashboard chooses.
func (r *planReader) read(ctx context.Context, stage string, revision int64) (*planreview.Plan, error) {
	query := map[string]string{"namespace": r.namespace}
	// tide approve names a Stage stage/NAME; both forms work here.
	if stage = strings.TrimPrefix(stage, "stage/"); stage != "" {
		query["stage"] = stage
	}
	if revision != 0 {
		query["revision"] = strconv.FormatInt(revision, 10)
	}
	body, err := r.get(ctx, "plan", query)
	if err != nil {
		return nil, err
	}
	var view planreview.Plan
	if err := json.Unmarshal(body, &view); err != nil || view.Digest == "" {
		return nil, errOldDashboard
	}
	return &view, nil
}

// get reads one resource of the Project.
func (r *planReader) get(ctx context.Context, resource string, query map[string]string) ([]byte, error) {
	path := "/api/v1/projects/" + r.project + "/" + resource
	body, err := r.cs.CoreV1().Services(r.service.Namespace).
		ProxyGet("http", r.service.Name, "http", path, query).DoRaw(ctx)
	if err != nil {
		var refusal struct {
			Error string `json:"error"`
		}
		switch {
		case json.Unmarshal(body, &refusal) == nil && refusal.Error != "":
			return nil, fmt.Errorf("tide: %s", refusal.Error)
		case apierrors.IsForbidden(err):
			return nil, fmt.Errorf("tide: reading from the dashboard needs get on services/proxy in namespace %s: %w",
				r.service.Namespace, err)
		case bytes.HasPrefix(bytes.TrimSpace(body), []byte("404 page not found")):
			return nil, errOldDashboard
		}
		return nil, fmt.Errorf("tide: the dashboard did not answer: %w", err)
	}
	return body, nil
}

var errOldDashboard = errors.New("tide: the installed dashboard does not serve this. " +
	"Upgrade TIDE to the version of this command")
