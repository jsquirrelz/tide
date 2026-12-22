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

// artifacts.go — GET /api/v1/nodes/{kind}/{name}/artifacts (plan 37-07, DASH-01).
//
// Serves the pinned artifacts a Stage Project scope recorded, read from the
// retained Project workspace (stage_artifacts.go). Every response carries an
// R-04 state discriminator — available | absent | error — so the UI never has
// to disambiguate an empty list.
//
// DASH-05 zero-mutation contract: this handler is HTTP GET only; the router's
// TestZeroMutationRoutes walks the route tree and fails the build on any
// non-GET registration.
package api

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// artifactKinds is the closed allowlist of node kinds a client may request.
// Any other value is a 400 — the name/kind never touch a filesystem path, but
// the allowlist keeps the prefix filter well-formed and rejects garbage early
// (T-37-07-04 path-traversal mitigation).
var artifactKinds = map[string]bool{
	"project": true,
	"stage":   true,
	"task":    true,
}

// ArtifactsHandler serves GET /api/v1/nodes/{kind}/{name}/artifacts from the
// read-only controller-runtime Client and the retained Stage workspace mount.
type ArtifactsHandler struct {
	StageWorkspaceRoot string
	Client             client.Client
	JobsReader         client.Reader
	Log                logr.Logger
}

// artifactFile is one planning artifact blob. Content is the FULL file body as
// a string (no caps, no truncation — D-03); SizeBytes is its byte length.
// Mirrors the TS ArtifactFile type (dashboard/web/src/lib/api.ts, plan 37-05).
type artifactFile struct {
	Name      string                         `json:"name"`
	Path      string                         `json:"path"`
	Content   string                         `json:"content"`
	SizeBytes int64                          `json:"sizeBytes"`
	Reference *tidev1alpha3.StageArtifactRef `json:"reference,omitempty"`
	Evidence  string                         `json:"evidence,omitempty"`
	Encoding  string                         `json:"encoding,omitempty"`
}

// nodeArtifacts is the R-04 state-discriminated response. State is always
// present; Branch/CommitSHA are set only in the available state; Error only in
// the error state; Files is ALWAYS a (possibly empty) array, never null.
// Mirrors the TS NodeArtifacts type (plan 37-05).
type nodeArtifacts struct {
	Source     string         `json:"source,omitempty"`
	ScopeState string         `json:"scopeState,omitempty"`
	ProjectUID string         `json:"projectUid,omitempty"`
	ScopeUID   string         `json:"scopeUid,omitempty"`
	Namespace  string         `json:"namespace,omitempty"`
	State      string         `json:"state"`
	Branch     string         `json:"branch,omitempty"`
	CommitSHA  string         `json:"commitSHA,omitempty"`
	Files      []artifactFile `json:"files"`
	Error      string         `json:"error,omitempty"`
}

// emptyState builds a nodeArtifacts in a non-available state with an
// always-serialized empty Files array (empty-array-not-null contract).
func emptyState(state string) nodeArtifacts {
	return nodeArtifacts{State: state, Files: make([]artifactFile, 0)}
}

// Get implements GET /api/v1/nodes/{kind}/{name}/artifacts?project=<name>&namespace=<ns>&projectUid=<uid>&scopeUid=<uid>.
//
// Flow: validate kind against the closed allowlist → resolve the Project CR →
// refuse a legacy-topology Project → read the scope's pinned Stage artifacts.
// Read failures of the retained workspace return 200 with state:"error"; only
// apiserver/CR errors are 4xx/5xx.
func (h *ArtifactsHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	kind := chi.URLParam(r, "kind")
	name := chi.URLParam(r, "name")

	if !artifactKinds[kind] {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid kind %q (must be one of project, stage, task)", kind))
		return
	}

	projectName := r.URL.Query().Get("project")
	if projectName == "" {
		writeError(w, http.StatusBadRequest, "missing required query parameter: project")
		return
	}
	namespace := r.URL.Query().Get("namespace")
	if (r.URL.Query().Get("projectUid") != "" || r.URL.Query().Get("scopeUid") != "") && (namespace == "" || r.URL.Query().Get("projectUid") == "" || r.URL.Query().Get("scopeUid") == "") {
		writeError(w, http.StatusBadRequest, "namespace, projectUid and scopeUid must be supplied together")
		return
	}
	if namespace == "" {
		namespace = "default"
	}

	var proj tidev1alpha3.Project
	if err := h.Client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("project %s not found", projectName))
			return
		}
		h.Log.Error(err, "get project failed", "project", projectName, "namespace", namespace)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to get project: %s", err.Error()))
		return
	}
	if rejectLegacyTopology(w, &proj) {
		return
	}
	h.getStageArtifacts(w, r, &proj, kind, name)
}
