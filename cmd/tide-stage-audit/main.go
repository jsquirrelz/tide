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

// tide-stage-audit is a read-only audit of captured API and native evidence.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/jsquirrelz/tide/test/qualification/stagecpu/nativeaudit"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func run(args []string, stdout, stderr io.Writer) int {
	f := flag.NewFlagSet("tide-stage-audit", flag.ContinueOnError)
	f.SetOutput(stderr)
	repoPath := f.String("repo", "", "captured native bare repository (read only)")
	snapshot := f.String("snapshot", "", "typed pinned API/Job/Pod/chronology JSON (max64MiB)")
	differentDepth := f.Bool("different-depth", false,
		"require the depth-two and depth-four executor branches and their exact join")
	capture := f.Bool("capture", false, "read five Exact-version API collections; no mutation")
	kubeconfig := f.String("kubeconfig", "", "explicit credential file (never emitted)")
	contextName := f.String("context", "", "explicit context")
	namespace := f.String("namespace", "", "exact fresh namespace")
	project := f.String("project", "", "exact Project")
	expectedBinding := f.Bool("expected-source-binding", false,
		"print this reader's compiled source binding without accessing evidence")
	if f.Parse(args) != nil {
		return 2
	}
	if *expectedBinding {
		if f.NArg() != 0 || f.NFlag() != 1 {
			return 2
		}
		if json.NewEncoder(stdout).Encode(nativeaudit.ExpectedSourceBinding()) != nil {
			return 2
		}
		return 0
	}
	if *capture {
		if *differentDepth || *kubeconfig == "" ||
			*contextName == "" ||
			*namespace == "" ||
			*project == "" ||
			f.NArg() != 0 ||
			*repoPath != "" ||
			*snapshot != "" {
			return 2
		}
		loading := &clientcmd.ClientConfigLoadingRules{ExplicitPath: *kubeconfig}
		overrides := &clientcmd.ConfigOverrides{CurrentContext: *contextName}
		config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, overrides).ClientConfig()
		if err != nil {
			fmt.Fprintln(stderr, "explicit capture configuration unavailable")
			return 2
		}
		config.Timeout = 25 * time.Second
		httpClient, err := rest.HTTPClientFor(config)
		if err != nil {
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		s, err := nativeaudit.Capture(ctx, httpClient, config.Host, *namespace, *project)
		if err != nil {
			fmt.Fprintln(stderr, "pinned capture failed")
			return 1
		}
		if json.NewEncoder(stdout).Encode(s) != nil {
			return 2
		}
		return 0
	}
	if *repoPath == "" || *snapshot == "" || f.NArg() != 0 {
		fmt.Fprintln(stderr, "--repo and --snapshot are required")
		return 2
	}
	file, err := os.Open(*snapshot)
	if err != nil {
		fmt.Fprintln(stderr, "snapshot unavailable")
		return 2
	}
	defer func() { _ = file.Close() }()
	var s nativeaudit.Snapshot
	decoder := json.NewDecoder(io.LimitReader(file, 64<<20+1))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&s); err != nil {
		fmt.Fprintln(stderr, "invalid bounded typed snapshot")
		return 2
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		fmt.Fprintln(stderr, "trailing snapshot input")
		return 2
	}
	repo, err := gogit.PlainOpen(*repoPath)
	if err != nil {
		fmt.Fprintln(stderr, "captured native repository unavailable")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	audit := nativeaudit.Audit
	if *differentDepth {
		audit = nativeaudit.AuditDifferentDepth
	}
	result := audit(ctx, repo, s)
	if json.NewEncoder(stdout).Encode(result) != nil {
		return 2
	}
	if !result.Pass {
		return 1
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
