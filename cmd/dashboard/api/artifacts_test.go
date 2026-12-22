/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr/testr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// newArtifactsRouter wires an ArtifactsHandler over a fake controller-runtime
// client (for CR Gets).
func newArtifactsRouter(t *testing.T, objs ...runtime.Object) http.Handler {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	directReader := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(objs...).Build()
	h := &ArtifactsHandler{
		Client:     rejectingScopeCache{directReader},
		JobsReader: directReader,
		Log:        testr.New(t),
	}
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/nodes/{kind}/{name}/artifacts", h.Get)
	})
	return r
}

func artifactsProject(mode tidev1alpha3.ProjectTopologyMode) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "prj-1", Namespace: "default", UID: "project-uid"},
		Spec:       tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: mode},
	}
}

func getArtifacts(router http.Handler, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response
}

// TestArtifactsValidation: kind allowlist (400), unknown project (404), missing
// ?project= (400).
func TestArtifactsValidation(t *testing.T) {
	router := newArtifactsRouter(t, artifactsProject(tidev1alpha3.TopologyModeStages))

	t.Run("bad kind", func(t *testing.T) {
		resp := getArtifacts(router, "/api/v1/nodes/bogus/m1/artifacts?project=prj-1")
		if resp.Code != http.StatusBadRequest {
			t.Errorf("status=%d want 400", resp.Code)
		}
	})
	t.Run("legacy hierarchy kinds are outside the allowlist", func(t *testing.T) {
		for _, kind := range []string{"milestone", "phase", "plan"} {
			resp := getArtifacts(router, "/api/v1/nodes/"+kind+"/m1/artifacts?project=prj-1")
			if resp.Code != http.StatusBadRequest {
				t.Errorf("kind %s: status=%d want 400", kind, resp.Code)
			}
		}
	})
	t.Run("missing project", func(t *testing.T) {
		resp := getArtifacts(router, "/api/v1/nodes/stage/s1/artifacts")
		if resp.Code != http.StatusBadRequest {
			t.Errorf("status=%d want 400", resp.Code)
		}
	})
	t.Run("unknown project", func(t *testing.T) {
		resp := getArtifacts(router, "/api/v1/nodes/stage/s1/artifacts?project=nope")
		if resp.Code != http.StatusNotFound {
			t.Errorf("status=%d want 404", resp.Code)
		}
	})
	t.Run("kind traversal still 400s (closed allowlist preserved)", func(t *testing.T) {
		resp := getArtifacts(router, "/api/v1/nodes/task%2F..%2Fproject/m1/artifacts?project=prj-1")
		if resp.Code != http.StatusBadRequest {
			t.Errorf("status=%d want 400", resp.Code)
		}
	})
	t.Run("bad kind 400 body names the allowed kinds", func(t *testing.T) {
		resp := getArtifacts(router, "/api/v1/nodes/bogus/m1/artifacts?project=prj-1")
		if !strings.Contains(resp.Body.String(), "stage") || !strings.Contains(resp.Body.String(), "task") {
			t.Errorf("400 body must enumerate the allowed kinds; got: %s", resp.Body.String())
		}
	})
}

// A legacy-topology Project is refused before any artifact read.
func TestArtifactsRefuseLegacyTopology(t *testing.T) {
	router := newArtifactsRouter(t, artifactsProject(""))
	resp := getArtifacts(router, "/api/v1/nodes/project/prj-1/artifacts?project=prj-1&namespace=default&projectUid=project-uid&scopeUid=project-uid")
	if resp.Code != http.StatusUnprocessableEntity || !strings.Contains(resp.Body.String(), "legacy topology is unsupported") {
		t.Fatalf("legacy Project artifacts = %d %s, want 422 legacy refusal", resp.Code, resp.Body.String())
	}
}
