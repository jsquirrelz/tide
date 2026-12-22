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

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type scopeInspection struct {
	TopologyMode         string             `json:"topologyMode"`
	Stage                *stageInspection   `json:"stage,omitempty"`
	ProjectUID           string             `json:"projectUid"`
	Namespace            string             `json:"namespace"`
	Scope                dispatchOwner      `json:"scope"`
	Generation           int64              `json:"generation"`
	ResourceVersion      string             `json:"resourceVersion"`
	State                string             `json:"state"`
	Conditions           []metav1.Condition `json:"conditions"`
	ApprovalRequested    bool               `json:"approvalRequested"`
	BoundaryPolicy       string             `json:"boundaryPolicy,omitempty"`
	BoundaryPolicySource string             `json:"boundaryPolicySource,omitempty"`
	VerificationSource   string             `json:"verificationSource"`
	ApprovalHandoff      approvalHandoff    `json:"approvalHandoff"`
}

type approvalHandoff struct {
	ActorRequired     bool   `json:"actorRequired,omitempty"`
	Command           string `json:"command,omitempty"`
	UnavailableReason string `json:"unavailableReason,omitempty"`
}

// GetInspector exposes Stage evidence and policy resolution, never arbitrary
// annotations, Secret contents or a fabricated plan-revision approval.
func (h *DispatchesHandler) GetInspector(w http.ResponseWriter, r *http.Request) {
	ns, uid, scopeUID := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid"), r.URL.Query().Get("scopeUid")
	if ns == "" || uid == "" || scopeUID == "" {
		writeError(w, 400, "namespace, projectUid and scopeUid are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	for range stageSnapshotAttempts {
		if !h.readInspection(w, ctx, reader, client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}, uid, scopeUID) {
			return
		}
	}
	writeError(w, 409, "Stage inspection changed during read")
}

func (h *DispatchesHandler) readInspection(w http.ResponseWriter, ctx context.Context, reader client.Reader, key client.ObjectKey, uid, scopeUID string) bool {
	var project tidev1.Project
	if err := reader.Get(ctx, key, &project); err != nil {
		writeError(w, 503, "Project inspection unavailable")
		return false
	}
	if string(project.UID) != uid {
		writeError(w, 409, "project identity changed")
		return false
	}
	if rejectLegacyTopology(w, &project) {
		return false
	}
	members, objects, err := h.scopeMembers(ctx, &project)
	if err != nil {
		writeError(w, 503, "scope inspection inventory unavailable")
		return false
	}
	member, ok := members[scopeUID]
	if !ok {
		writeError(w, 409, "selected scope identity changed")
		return false
	}
	var obj client.Object = &project
	for _, entry := range objects {
		if string(entry.object.GetUID()) == scopeUID {
			obj = entry.object
			break
		}
	}
	result, err := inspectStageScope(ctx, reader, &project, obj, member)
	if errors.Is(err, errStageSnapshotAdvanced) {
		return true
	}
	if err != nil {
		writeError(w, 409, "Stage inspection identities or ancestry changed; inspect again")
		return false
	}
	writeJSON(w, 200, result)
	return false
}

// Quote every argument as POSIX shell data, including server-provided metadata.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
