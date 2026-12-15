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
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type scopeInspection struct {
	TopologyMode         string                  `json:"topologyMode"`
	Stage                *stageInspection        `json:"stage,omitempty"`
	ProjectUID           string                  `json:"projectUid"`
	Namespace            string                  `json:"namespace"`
	Scope                dispatchOwner           `json:"scope"`
	Generation           int64                   `json:"generation"`
	ResourceVersion      string                  `json:"resourceVersion"`
	State                string                  `json:"state"`
	Conditions           []metav1.Condition      `json:"conditions"`
	ApprovalRequested    bool                    `json:"approvalRequested"`
	BoundaryPolicy       string                  `json:"boundaryPolicy,omitempty"`
	BoundaryPolicySource string                  `json:"boundaryPolicySource,omitempty"`
	Verification         tidev1.VerificationSpec `json:"verification"`
	VerificationSource   string                  `json:"verificationSource"`
	ApprovalHandoff      approvalHandoff         `json:"approvalHandoff"`
}

type approvalHandoff struct {
	ActorRequired     bool   `json:"actorRequired,omitempty"`
	Command           string `json:"command,omitempty"`
	UnavailableReason string `json:"unavailableReason,omitempty"`
}

// GetInspector exposes native evidence and authored contract resolution, never
// arbitrary annotations, Secret contents or a fabricated plan-revision approval.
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
	if project.Spec.TopologyMode.Effective() == tidev1.TopologyModeStages {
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
	writeJSON(w, 200, inspectNativeScope(&project, obj, member))
	return false
}

func inspectNativeScope(project *tidev1.Project, obj client.Object, member dispatchOwner) scopeInspection {
	level := strings.ToLower(member.Kind)
	result := scopeInspection{TopologyMode: "legacy", ProjectUID: string(project.UID), Namespace: project.Namespace, Scope: member, Generation: obj.GetGeneration(), ResourceVersion: obj.GetResourceVersion(), Conditions: []metav1.Condition{}, ApprovalRequested: gates.CheckApprove(obj, level), VerificationSource: "none"}
	var plan *tidev1.Plan
	var task *tidev1.Task
	effective := project.Spec.Gates
	switch v := obj.(type) {
	case *tidev1.Project:
		result.State, result.Conditions = v.Status.Phase, v.Status.Conditions
	case *tidev1.Milestone:
		result.State, result.Conditions = v.Status.Phase, v.Status.Conditions
	case *tidev1.Phase:
		result.State, result.Conditions = v.Status.Phase, v.Status.Conditions
	case *tidev1.Plan:
		plan = v
		result.State, result.Conditions = v.Status.Phase, v.Status.Conditions
	case *tidev1.Task:
		task = v
		result.State, result.Conditions = v.Status.Phase, v.Status.Conditions
		if v.Spec.Gates.Task != "" {
			effective.Task = v.Spec.Gates.Task
			result.BoundaryPolicySource = "Task.spec.gates.task"
		}
	}
	var authored tidev1.GatePolicy
	switch level {
	case "milestone":
		authored = effective.Milestone
	case "phase":
		authored = effective.Phase
	case "plan":
		authored = effective.Plan
	case "task":
		authored = effective.Task
	}
	if level != "project" {
		result.BoundaryPolicy = string(gates.EvaluatePolicy(effective, level))
		if result.BoundaryPolicySource == "" {
			result.BoundaryPolicySource = "built-in default"
			if authored != "" {
				result.BoundaryPolicySource = "Project.spec.gates." + level
			}
		}
	}
	result.Verification = controller.ResolveVerificationSpec(project, plan, task, level)
	switch {
	case task != nil && task.Spec.Verification.GateCommand != "":
		result.VerificationSource = "Task.spec.verification"
	case plan != nil && plan.Spec.Verification.GateCommand != "":
		result.VerificationSource = "Plan.spec.verification"
	default:
		defaults := project.Spec.Verification
		configured := map[string]*tidev1.VerificationSpec{"project": defaults.Project, "milestone": defaults.Milestone, "phase": defaults.Phase, "plan": defaults.Plan, "task": defaults.Task}
		if configured[level] != nil {
			result.VerificationSource = "Project.spec.verification." + level
		}
	}
	if result.Conditions == nil {
		result.Conditions = []metav1.Condition{}
	}
	result.ApprovalHandoff = nativeApprovalHandoff(project, obj, level, result.State, result.ApprovalRequested)
	return result
}

func nativeApprovalHandoff(project *tidev1.Project, obj client.Object, level, state string, requested bool) approvalHandoff {
	reason := ""
	switch {
	case !project.DeletionTimestamp.IsZero() || !obj.GetDeletionTimestamp().IsZero():
		reason = "The Project or scope is terminating."
	case requested:
		reason = "An approval signal is already present; waiting for controller consumption."
	case state != tidev1.LevelPhaseAwaitingApproval:
		reason = "This scope is not awaiting approval. Approval does not retry failed work."
	case project.UID == "" || obj.GetUID() == "" || obj.GetResourceVersion() == "":
		reason = "The inspected snapshot lacks required immutable identity or resource version."
	case level != "project" && (obj.GetLabels()[owner.LabelProject] != project.Name ||
		obj.GetLabels()[owner.LabelProjectUID] != string(project.UID)):
		reason = "This legacy scope lacks matching Project name and UID labels required by exact approval."
	}
	if reason != "" {
		return approvalHandoff{UnavailableReason: reason}
	}
	args := []string{"tide", "approve", project.Name, "--namespace", project.Namespace,
		"--target", level + "/" + obj.GetName(), "--expected-uid", string(obj.GetUID()),
		"--project-uid", string(project.UID), "--resource-version", obj.GetResourceVersion()}
	for i := range args {
		args[i] = shellQuote(args[i])
	}
	return approvalHandoff{Command: strings.Join(args, " ")}
}

// Quote every argument as POSIX shell data, including server-provided metadata.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
