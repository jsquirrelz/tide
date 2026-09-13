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

import "testing"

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
