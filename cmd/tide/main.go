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

// Command tide is the operator-facing CLI for TIDE Projects on Kubernetes.
//
// Per D-C1 the CLI is stateless — every invocation talks directly to the K8s
// API using the standard kubeconfig resolution chain ($KUBECONFIG ->
// ~/.kube/config -> in-cluster ServiceAccount). There is no local cache, no
// `tide login`, and no `kubectl tide`-only configuration file.
//
// Verbs:
//
//	tide apply           — server-side apply wrapper around kubectl apply
//	tide stage-import    — review or create a committed Stage import
//	tide watch           — long-running poll printing live Stage status
//	tide tail            — pod-log stream for a Task
//	tide approve         — approve an exact Stage revision or SystemExperiment
//	tide reject          — halt a Project
//	tide cancel          — destructive cascade
//	tide resume          — release an exact Stage verification hold
//	tide cull            — end a Stage revision or hold a Stage Task
//	tide rescope         — replace a Stage revision
//	tide artifact-get    — fetch PVC artifact via an inspector pod
//	tide describe-budget — render Project budget status
//
// Pitfall 25 mitigation: rootCmd.ExecuteContext receives a signal.NotifyContext
// wrapping context.Background, so Ctrl-C cancels cmd.Context() and long-running
// subcommands return within 1s.
//
// Pitfall 27 mitigation: rootCmd.Use is filepath.Base(os.Args[0]) so Krew-
// installed `kubectl-tide` and direct `tide` invocations both render correct
// help text.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"
)

// version is the CLI version string. Overridable at link time via:
//
//	go build -ldflags "-X main.version=v0.1.0" ./cmd/tide
//
// The default "dev" value is the in-tree development sentinel.
var version = "dev"

// rootCmd is the package-level cobra root. Subcommand files register
// themselves via rootCmd.AddCommand in their init() (D-C3 wiring).
var rootCmd = newRootCmd()

// newRootCmd constructs a fresh root command. Pulled into a constructor so
// tests can build isolated trees without touching the package-level rootCmd.
func newRootCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   filepath.Base(os.Args[0]),
		Short: "Manage TIDE Projects on Kubernetes",
		Long: "tide is the operator CLI for TIDE — Topologically-Indexed Dependency Execution. " +
			"Apply Projects, watch progress, fetch artifacts, and govern Stage revisions without leaving the terminal.",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	registerPersistentFlags(c)
	registerSubcommands(c)
	return c
}

// buildRootForTest is the test-only constructor that mirrors newRootCmd. It
// exists so tests can mutate flags + args on isolated command trees without
// interfering with each other or with the package-level rootCmd.
func buildRootForTest() *cobra.Command {
	return newRootCmd()
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := rootCmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
