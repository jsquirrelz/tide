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

// posture_test.go — 260913-ppr. The chart is the fixed contract; these pin the
// binary to it at the three wiring seams where it had silently diverged.
package main

import (
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
)

// charts/tide/templates/servicemonitor.yaml scrapes `scheme: https` on port
// 8443 with insecureSkipVerify against a self-signed cert, and
// docs/observability.md documents `curl -k https://…:8443/metrics`. With
// SecureServing unset, controller-runtime serves plaintext and every scrape
// fails with "server gave HTTP response to HTTPS client" — silently.
func TestManagerMetricsOptionsServeTLS(t *testing.T) {
	opts := managerMetricsOptions(":8443")
	if !opts.SecureServing {
		t.Error("metrics must be served over TLS — the chart's ServiceMonitor scrapes scheme: https")
	}
	if opts.BindAddress != ":8443" {
		t.Errorf("BindAddress = %q, want :8443", opts.BindAddress)
	}
	if opts.FilterProvider != nil {
		t.Error("no FilterProvider: the ServiceMonitor sends no bearer token, so authz here breaks scraping")
	}
}

// charts/tide/values.yaml documents --watch-namespace as wiring through to the
// Manager's cache namespace filter. It reached only the reconciler predicates,
// so a scoped install still ran full-cluster informers.
func TestManagerCacheOptionsHonorWatchNamespace(t *testing.T) {
	if got := managerCacheOptions(""); len(got.DefaultNamespaces) != 0 {
		t.Errorf("empty watch-namespace is the documented all-namespace posture; got %v", got.DefaultNamespaces)
	}
	got := managerCacheOptions("tide-prod")
	if len(got.DefaultNamespaces) != 1 {
		t.Fatalf("scoped install must restrict the cache; got %v", got.DefaultNamespaces)
	}
	if _, ok := got.DefaultNamespaces["tide-prod"]; !ok {
		t.Errorf("cache scoped to the wrong namespace: %v", got.DefaultNamespaces)
	}
}

// A manager shutdown cancels every reconcile. A dispatch start recorded just
// before it must still get its Job: the drain must outlast the commit unit's
// grace and end before the kubelet kills the manager, and leadership must not
// pass to a replacement while a timed-out drain still writes.
func TestManagerShutdownOptionsDrainDispatchCommit(t *testing.T) {
	opts := managerShutdownOptions(ctrl.Options{LeaderElection: true})
	if opts.GracefulShutdownTimeout == nil || *opts.GracefulShutdownTimeout <= 2*stage.DispatchCommitGrace {
		t.Fatalf("graceful shutdown %v does not outlast the dispatch commit unit (%s)", opts.GracefulShutdownTimeout, 2*stage.DispatchCommitGrace)
	}
	if opts.LeaderElectionReleaseOnCancel {
		t.Fatal("releasing leadership on cancel hands it over while a timed-out drain still writes")
	}
	grace := regexp.MustCompile(`(?m)^\s*terminationGracePeriodSeconds:\s*(\d+)\s*$`)
	for _, path := range []string{"../../charts/tide/templates/deployment.yaml", "../../config/manager/manager.yaml"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		match := grace.FindSubmatch(raw)
		if match == nil {
			t.Fatalf("%s sets no terminationGracePeriodSeconds", path)
		}
		seconds, err := strconv.Atoi(string(match[1]))
		if err != nil {
			t.Fatal(err)
		}
		if *opts.GracefulShutdownTimeout >= time.Duration(seconds)*time.Second {
			t.Errorf("%s kills the manager after %ds, before its %s drain ends", path, seconds, *opts.GracefulShutdownTimeout)
		}
	}
}

func TestManagerCacheDiscardsFieldManagementHistory(t *testing.T) {
	for _, namespace := range []string{"", "test"} {
		transform := managerCacheOptions(namespace).DefaultTransform
		if transform == nil {
			t.Fatal("manager retains field ownership history on every cached object")
		}
		obj := &metav1.PartialObjectMetadata{ObjectMeta: metav1.ObjectMeta{
			ResourceVersion: "37", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "writer"}},
		}}
		got, err := transform(obj)
		if err != nil || got != obj || obj.ResourceVersion != "37" || len(obj.ManagedFields) != 0 {
			t.Fatalf("cache changed object identity or retained field ownership: %v, %v", got, err)
		}
	}
}

func TestManagerMemoryTarget(t *testing.T) {
	for raw, want := range map[string]int64{"536870912\n": 384 << 20, "max": 0, "9223372036854771712": 0, "-1": 0, "0": 0, "": 0} {
		if got := managerMemoryTarget(raw); got != want {
			t.Fatalf("cgroup limit %q: got %d, want %d", raw, got, want)
		}
	}
}
