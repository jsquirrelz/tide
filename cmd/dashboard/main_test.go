/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr/testr"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// Exercise the actual informer request and cached read boundary. Namespace-only
// authorization rejects an accidental cluster-wide LIST instead of hiding it.
func TestDashboardNamespaceCacheReadBoundary(t *testing.T) {
	for _, namespace := range []string{"", "watched"} {
		t.Run("namespace="+namespace, func(t *testing.T) {
			projects := []tidev1alpha3.Project{
				{TypeMeta: metav1.TypeMeta{APIVersion: "tideproject.k8s/v1alpha3", Kind: "Project"}, ObjectMeta: metav1.ObjectMeta{Name: "same-name", Namespace: "watched", UID: "inside"}},
				{TypeMeta: metav1.TypeMeta{APIVersion: "tideproject.k8s/v1alpha3", Kind: "Project"}, ObjectMeta: metav1.ObjectMeta{Name: "same-name", Namespace: "outside", UID: "outside"}},
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				clusterPath := "/apis/tideproject.k8s/v1alpha3/projects"
				namespacePath := "/apis/tideproject.k8s/v1alpha3/namespaces/watched/projects"
				if r.Method != http.MethodGet || (r.URL.Path != clusterPath && r.URL.Path != namespacePath) {
					http.Error(w, "unexpected read", http.StatusNotFound)
					return
				}
				if namespace != "" && r.URL.Path == clusterPath {
					http.Error(w, "cluster-scope read forbidden", http.StatusForbidden)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				items := projects
				if r.URL.Path == namespacePath {
					items = projects[:1]
				}
				if r.URL.Query().Get("watch") == "true" {
					w.WriteHeader(http.StatusOK)
					if r.URL.Query().Get("sendInitialEvents") == "true" {
						encoder := json.NewEncoder(w)
						for _, project := range items {
							if err := encoder.Encode(map[string]any{"type": "ADDED", "object": project}); err != nil {
								t.Error(err)
								return
							}
						}
						bookmark := tidev1alpha3.Project{TypeMeta: projects[0].TypeMeta, ObjectMeta: metav1.ObjectMeta{ResourceVersion: "1", Annotations: map[string]string{"k8s.io/initial-events-end": "true"}}}
						if err := encoder.Encode(map[string]any{"type": "BOOKMARK", "object": bookmark}); err != nil {
							t.Error(err)
							return
						}
					}
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				if err := json.NewEncoder(w).Encode(tidev1alpha3.ProjectList{
					TypeMeta: metav1.TypeMeta{APIVersion: "tideproject.k8s/v1alpha3", Kind: "ProjectList"},
					ListMeta: metav1.ListMeta{ResourceVersion: "1"}, Items: items,
				}); err != nil {
					t.Errorf("encode Project list: %v", err)
				}
			}))
			defer server.Close()
			scheme := runtime.NewScheme()
			if err := tidev1alpha3.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{tidev1alpha3.GroupVersion})
			mapper.Add(tidev1alpha3.GroupVersion.WithKind("Project"), meta.RESTScopeNamespace)
			mapper.Add(tidev1alpha3.GroupVersion.WithKind("ProjectList"), meta.RESTScopeNamespace)
			opts := dashboardCacheOptions(namespace)
			opts.Scheme, opts.Mapper = scheme, mapper
			reader, err := cache.New(&rest.Config{Host: server.URL}, opts)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if _, err := reader.GetInformer(ctx, &tidev1alpha3.Project{}); err != nil {
				t.Fatal(err)
			}
			stopped := make(chan error, 1)
			go func() { stopped <- reader.Start(ctx) }()
			defer func() {
				cancel()
				select {
				case err := <-stopped:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(5 * time.Second):
					t.Error("dashboard cache did not stop")
				}
			}()
			syncCtx, syncCancel := context.WithTimeout(ctx, 5*time.Second)
			defer syncCancel()
			if !reader.WaitForCacheSync(syncCtx) {
				t.Fatal("dashboard cache did not synchronize under its read scope")
			}
			var list tidev1alpha3.ProjectList
			if err := reader.List(ctx, &list); err != nil {
				t.Fatal(err)
			}
			want := 2
			if namespace != "" {
				want = 1
			}
			if len(list.Items) != want {
				t.Fatalf("cached Project count %d, want %d", len(list.Items), want)
			}
			var foreign tidev1alpha3.Project
			err = reader.Get(ctx, client.ObjectKey{Namespace: "outside", Name: "same-name"}, &foreign)
			if namespace != "" && err == nil {
				t.Fatal("foreign Project escaped the namespace read boundary")
			}
			if namespace == "" && (err != nil || foreign.UID != "outside") {
				t.Fatal("default cluster reader lost existing namespace coverage", err)
			}
		})
	}
}

// TestTelemetryEnabledFromEnv covers the D-13/D-14 env resolution: the
// chart-passed PROMETHEUS_ENABLED is authoritative when it is a literal
// "true"/"false"; anything else (legacy env-less deploys included) falls
// back to PROM_ENDPOINT presence so old charts keep behaving sensibly.
func TestTelemetryEnabledFromEnv(t *testing.T) {
	tests := []struct {
		name         string
		promEnabled  *string // nil = unset
		promEndpoint *string // nil = unset
		want         bool
	}{
		{name: "explicit true", promEnabled: new("true"), want: true},
		{
			name:         "explicit false wins over set PROM_ENDPOINT",
			promEnabled:  new("false"),
			promEndpoint: new("http://prometheus:9090"),
			want:         false,
		},
		{
			name:         "unset falls back to PROM_ENDPOINT presence",
			promEndpoint: new("http://x"),
			want:         true,
		},
		{name: "unset with no PROM_ENDPOINT is disabled", want: false},
		{
			name:         "unrecognized value falls back to PROM_ENDPOINT presence",
			promEnabled:  new("yes"),
			promEndpoint: new("http://x"),
			want:         true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setOrUnsetEnv(t, "PROMETHEUS_ENABLED", tt.promEnabled)
			setOrUnsetEnv(t, "PROM_ENDPOINT", tt.promEndpoint)
			if got := telemetryEnabledFromEnv(); got != tt.want {
				t.Errorf("telemetryEnabledFromEnv() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestPhoenixBaseURLFromEnv covers the Phase 46 OBS-04 / D-10 resolution:
// PHOENIX_BASE_URL is a bare passthrough — unset yields "" (the no-link
// sentinel), set yields the raw value with no normalization.
func TestPhoenixBaseURLFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value *string // nil = unset
		want  string
	}{
		{name: "unset", want: ""},
		{name: "set", value: new("http://phoenix.tide-system:6006"), want: "http://phoenix.tide-system:6006"},
		{name: "set with trailing slash — no server-side normalization", value: new("http://phoenix.tide-system:6006/"), want: "http://phoenix.tide-system:6006/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setOrUnsetEnv(t, "PHOENIX_BASE_URL", tt.value)
			if got := phoenixBaseURLFromEnv(); got != tt.want {
				t.Errorf("phoenixBaseURLFromEnv() = %q, want %q", got, tt.want)
			}
		})
	}
}

// setOrUnsetEnv sets the env var when v is non-nil, otherwise guarantees it
// is unset. t.Setenv registers restoration either way (its cleanup restores
// the pre-test value even after os.Unsetenv).
func setOrUnsetEnv(t *testing.T, key string, v *string) {
	t.Helper()
	if v != nil {
		t.Setenv(key, *v)
		return
	}
	t.Setenv(key, "") // register cleanup restoring the original value
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("Unsetenv(%s): %v", key, err)
	}
}

// TestConfigRouteRegistered asserts the Phase 38 TELEM-03 route lands in the
// composed route table exactly once, as GET, and that
// Dependencies.TelemetryEnabled flows through RegisterRoutes into the
// response body.
func TestConfigRouteRegistered(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("add scheme: %v", err)
	}
	spa := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html></html>")},
	}
	r := RegisterRoutes(Dependencies{
		Client:           fake.NewClientBuilder().WithScheme(scheme).Build(),
		Log:              testr.New(t),
		SPAFS:            spa,
		TelemetryEnabled: true,
		PhoenixBaseURL:   "http://phoenix.tide-system:6006",
	})

	// Route-table shape: GET /api/v1/config appears exactly once.
	count := 0
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if route == "/api/v1/config" {
			count++
			if method != http.MethodGet {
				t.Errorf("route /api/v1/config registered as %s, want GET (DASH-05)", method)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("chi.Walk: %v", err)
	}
	if count != 1 {
		t.Fatalf("GET /api/v1/config registered %d times, want exactly 1", count)
	}

	// Wire contract end-to-end: the injected boolean reaches the body.
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/v1/config")
	if err != nil {
		t.Fatalf("GET /api/v1/config: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: want 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	want := `{"telemetryEnabled":true,"phoenixBaseURL":"http://phoenix.tide-system:6006"}`
	if got := strings.TrimSpace(string(body)); got != want {
		t.Errorf("body: want %q, got %q", want, got)
	}
}
