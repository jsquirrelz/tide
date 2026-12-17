/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const dispatchInventoryLimit = 4096
const dispatchReducerRole = "reducer"

var errDispatchMembershipChanged = errors.New("dispatch membership changed during read")

// DispatchesHandler joins actual Job UIDs to retained execution evidence.
type DispatchesHandler struct {
	Client             client.Client
	JobsReader         client.Reader
	BudgetDefaults     *budget.Defaults
	StageWorkspaceRoot string
}
type dispatchOwner struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	UID       string `json:"uid"`
	ParentUID string `json:"parentUid,omitempty"`
	Activity  string `json:"activity,omitempty"`
	Rung      string `json:"rung,omitempty"`
}
type dispatchPod struct {
	Name       string          `json:"name"`
	UID        string          `json:"uid"`
	Phase      corev1.PodPhase `json:"phase"`
	Containers []string        `json:"containers"`
}
type dispatchRow struct {
	Archived     bool          `json:"archived,omitempty"`
	RequestedAt  *metav1.Time  `json:"requestedAt,omitempty"`
	SettledCents *int64        `json:"settledCents,omitempty"`
	UID          string        `json:"uid"`
	Name         string        `json:"name"`
	Namespace    string        `json:"namespace"`
	Role         string        `json:"role"`
	JobRole      string        `json:"jobRole"`
	Activity     string        `json:"activity"`
	Owner        dispatchOwner `json:"owner"`
	Attempt      *int          `json:"attempt,omitempty"`
	State        string        `json:"state"`
	CreatedAt    metav1.Time   `json:"createdAt"`
	StartedAt    *metav1.Time  `json:"startedAt,omitempty"`
	CompletedAt  *metav1.Time  `json:"completedAt,omitempty"`
	Pods         []dispatchPod `json:"pods"`
}
type dispatchInventory struct {
	ProjectUID string        `json:"projectUid"`
	Namespace  string        `json:"namespace"`
	FetchedAt  metav1.Time   `json:"fetchedAt"`
	Coverage   string        `json:"coverage"`
	Dispatches []dispatchRow `json:"dispatches"`
}

func (h *DispatchesHandler) Get(w http.ResponseWriter, r *http.Request) {
	ns, uid := r.URL.Query().Get("namespace"), r.URL.Query().Get("projectUid")
	if ns == "" || uid == "" {
		writeError(w, http.StatusBadRequest, "namespace and projectUid are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	key := client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}
	var project tidev1alpha3.Project
	if err := h.Client.Get(ctx, key, &project); err != nil {
		if apierrors.IsNotFound(err) {
			writeError(w, 404, "project not found")
		} else {
			writeError(w, 503, "project read failed")
		}
		return
	}
	if string(project.UID) != uid || client.ObjectKeyFromObject(&project) != key {
		writeError(w, http.StatusConflict, "project identity changed")
		return
	}
	members, err := h.members(ctx, &project)
	if err != nil {
		writeError(w, 503, "dispatch ownership inventory unavailable")
		return
	}
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	jobs, pods, ok := readDispatchWorkloads(ctx, reader, ns, w)
	if !ok {
		return
	}
	result := projectDispatches(ns, uid, members, jobs, dispatchPodsByJob(pods))
	if project.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		err := h.includeStageHistory(ctx, reader, &project, &result, members, jobs)
		if errors.Is(err, errDispatchMembershipChanged) {
			writeError(w, http.StatusConflict, errDispatchMembershipChanged.Error())
			return
		}
		if err != nil || ctx.Err() != nil {
			writeError(w, http.StatusServiceUnavailable, "dispatch inventory recheck unavailable")
			return
		}
	}
	writeJSON(w, 200, result)
}

func readDispatchWorkloads(ctx context.Context, reader client.Reader, ns string, w http.ResponseWriter) ([]batchv1.Job, []corev1.Pod, bool) {
	var jobs batchv1.JobList
	var pods corev1.PodList
	opts := []client.ListOption{client.InNamespace(ns), client.Limit(dispatchInventoryLimit + 1)}
	if err := reader.List(ctx, &jobs, opts...); err != nil {
		writeError(w, 503, "job inventory unavailable")
		return nil, nil, false
	}
	if err := reader.List(ctx, &pods, opts...); err != nil {
		writeError(w, 503, "pod inventory unavailable")
		return nil, nil, false
	}
	if len(jobs.Items) > dispatchInventoryLimit || len(pods.Items) > dispatchInventoryLimit || jobs.Continue != "" || pods.Continue != "" {
		writeError(w, 422, "namespace dispatch inventory exceeds the supported 4096-object read bound")
		return nil, nil, false
	}
	return jobs.Items, pods.Items, true
}

func dispatchPodsByJob(pods []corev1.Pod) map[string][]dispatchPod {
	byJob := make(map[string][]dispatchPod)
	for _, pod := range pods {
		ref := metav1.GetControllerOf(&pod)
		if ref == nil || ref.Kind != "Job" || pod.UID == "" {
			continue
		}
		containers := make([]string, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
		for _, c := range pod.Spec.InitContainers {
			containers = append(containers, c.Name)
		}
		for _, c := range pod.Spec.Containers {
			containers = append(containers, c.Name)
		}
		byJob[string(ref.UID)] = append(byJob[string(ref.UID)], dispatchPod{Name: pod.Name, UID: string(pod.UID), Phase: pod.Status.Phase, Containers: containers})
	}
	return byJob
}

func projectDispatches(ns, uid string, members map[string]dispatchOwner, jobs []batchv1.Job, byJob map[string][]dispatchPod) dispatchInventory {
	result := dispatchInventory{ProjectUID: uid, Namespace: ns, FetchedAt: metav1.Now(), Coverage: "current retained Jobs and Pods; TTL-deleted history is not included", Dispatches: []dispatchRow{}}
	seen := make(map[string]bool)
	for _, job := range jobs {
		jobUID := string(job.UID)
		if jobUID == "" || seen[jobUID] {
			continue
		}
		ref := metav1.GetControllerOf(&job)
		if ref == nil {
			continue
		}
		member, ok := members[string(ref.UID)]
		if !ok || member.Name != ref.Name || member.Kind != ref.Kind || !matchesReadLineage(&job, uid, member.Kind, member.Name, member.UID) {
			continue
		}
		role := job.Labels["tideproject.k8s/role"]
		switch role {
		case "planner", "executor", "verifier", "reporter", dispatchReducerRole:
		default:
			continue
		}
		jobRole := role
		if role == "executor" && member.Rung != "" && member.Rung != "task" {
			role = "planner"
		}
		activity := role
		if jobRole == "executor" && member.Activity == "reduce" {
			role = dispatchReducerRole
			activity = dispatchReducerRole
		}
		state := "Pending"
		if job.Status.Active > 0 {
			state = "Running"
		}
		for _, condition := range job.Status.Conditions {
			if condition.Status == corev1.ConditionTrue {
				if condition.Type == batchv1.JobComplete {
					state = "Succeeded"
				}
				if condition.Type == batchv1.JobFailed {
					state = "Failed"
				}
			}
		}
		sources := byJob[jobUID]
		if sources == nil {
			sources = []dispatchPod{}
		}
		sort.Slice(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })
		row := dispatchRow{UID: jobUID, Name: job.Name, Namespace: ns, Role: role, JobRole: jobRole, Activity: activity, Owner: member, State: state, CreatedAt: job.CreationTimestamp, StartedAt: job.Status.StartTime, CompletedAt: job.Status.CompletionTime, Pods: sources}
		if attempt, err := strconv.Atoi(job.Labels[owner.LabelAttempt]); err == nil && attempt >= 0 {
			row.Attempt = &attempt
		}
		seen[jobUID] = true
		result.Dispatches = append(result.Dispatches, row)
	}
	sort.Slice(result.Dispatches, func(i, j int) bool { return result.Dispatches[i].Name < result.Dispatches[j].Name })
	return result
}

func (h *DispatchesHandler) members(ctx context.Context, project *tidev1alpha3.Project) (map[string]dispatchOwner, error) {
	members, _, err := h.scopeMembers(ctx, project)
	return members, err
}

func (h *DispatchesHandler) scopeMembers(ctx context.Context, project *tidev1alpha3.Project) (map[string]dispatchOwner, []dispatchMemberObject, error) {
	if project.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		return h.stageScopeMembers(ctx, project)
	}
	uid := string(project.UID)
	members := map[string]dispatchOwner{uid: {Kind: "Project", Name: project.Name, UID: uid}}
	var ms tidev1alpha3.MilestoneList
	var phases tidev1alpha3.PhaseList
	var plans tidev1alpha3.PlanList
	var tasks tidev1alpha3.TaskList
	lists := []client.ObjectList{&ms, &phases, &plans, &tasks}
	// Cache lists carry a synthetic continuation marker, not API pagination.
	reader := h.JobsReader
	if reader == nil {
		reader = h.Client
	}
	for _, list := range lists {
		if err := reader.List(ctx, list, client.InNamespace(project.Namespace), client.Limit(dispatchInventoryLimit+1)); err != nil {
			return nil, nil, err
		}
		if list.GetContinue() != "" {
			return nil, nil, fmt.Errorf("scope inventory truncated")
		}
	}
	if len(ms.Items)+len(phases.Items)+len(plans.Items)+len(tasks.Items) > dispatchInventoryLimit {
		return nil, nil, fmt.Errorf("scope inventory exceeds limit")
	}
	parents := map[string]string{project.Name: uid}
	objects := make([]dispatchMemberObject, 0, len(ms.Items)+len(phases.Items)+len(plans.Items)+len(tasks.Items))
	add := func(obj client.Object, kind, parentKind, parentName string, next map[string]string) {
		objects = append(objects, dispatchMemberObject{object: obj, kind: kind})
		parentUID, ok := parents[parentName]
		if !ok || obj.GetUID() == "" || !matchesReadLineage(obj, uid, parentKind, parentName, parentUID) {
			return
		}
		key := string(obj.GetUID())
		members[key] = dispatchOwnerFromObject(kind, obj, parentUID)
		next[obj.GetName()] = key
	}
	next := map[string]string{}
	for i := range ms.Items {
		m := &ms.Items[i]
		add(m, "Milestone", "Project", m.Spec.ProjectRef, next)
	}
	parents = next
	next = map[string]string{}
	for i := range phases.Items {
		p := &phases.Items[i]
		add(p, "Phase", "Milestone", p.Spec.MilestoneRef, next)
	}
	parents = next
	next = map[string]string{}
	for i := range plans.Items {
		p := &plans.Items[i]
		add(p, "Plan", "Phase", p.Spec.PhaseRef, next)
	}
	parents = next
	next = map[string]string{}
	for i := range tasks.Items {
		t := &tasks.Items[i]
		if t.Spec.StageRef != nil {
			continue
		}
		add(t, "Task", "Plan", t.Spec.PlanRef, next)
	}
	addOwnedDispatchMembers(uid, members, objects)
	return members, objects, nil
}

type dispatchMemberObject struct {
	object client.Object
	kind   string
}

// Walk immutable controller links, including strategy hosts and seed/candidate
// Tasks that do not follow legacy spec-parent depth. Each object is visited at
// most once; an orphan or owner cycle cannot acquire Project membership.
func addOwnedDispatchMembers(projectUID string, members map[string]dispatchOwner, objects []dispatchMemberObject) {
	children := make(map[string][]dispatchMemberObject)
	for _, entry := range objects {
		ref := metav1.GetControllerOf(entry.object)
		if ref != nil && entry.object.GetUID() != "" {
			children[string(ref.UID)] = append(children[string(ref.UID)], entry)
		}
	}
	queue := make([]string, 0, len(members)+len(objects))
	for uid := range members {
		queue = append(queue, uid)
	}
	for index := 0; index < len(queue); index++ {
		parent := members[queue[index]]
		for _, entry := range children[parent.UID] {
			obj := entry.object
			uid := string(obj.GetUID())
			if _, known := members[uid]; known {
				continue
			}
			if !matchesReadLineage(obj, projectUID, parent.Kind, parent.Name, parent.UID) {
				continue
			}
			members[uid] = dispatchOwnerFromObject(entry.kind, obj, parent.UID)
			queue = append(queue, uid)
		}
	}
}

func dispatchOwnerFromObject(kind string, obj client.Object, parentUID string) dispatchOwner {
	member := dispatchOwner{Kind: kind, Name: obj.GetName(), UID: string(obj.GetUID()), ParentUID: parentUID, Activity: obj.GetLabels()[owner.LabelTidepoolRole]}
	if task, ok := obj.(*tidev1alpha3.Task); ok {
		member.Rung = task.Spec.Rung
	}
	return member
}

// A missing archive limits coverage. A replaced Project or changed membership
// invalidates the entire response, including any live log targets.
func (h *DispatchesHandler) includeStageHistory(ctx context.Context, reader client.Reader, project *tidev1alpha3.Project, result *dispatchInventory, members map[string]dispatchOwner, jobs []batchv1.Job) error {
	result.Coverage = "Current Jobs and Pods only. Retained settlement history is unavailable."
	repo, closeRepo, archiveErr := openStageArtifactRepository(h.StageWorkspaceRoot, string(project.UID))
	if archiveErr == nil {
		defer closeRepo()
		projectRef := tidev1alpha3.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
		// Settlement receipts share Git objects. Revalidate the entire observation
		// before using any of its rows and never reuse proofs across requests.
		history, err := stage.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) ([]stage.SettledDispatch, error) {
			return stage.ReadSettledDispatches(ctx, observed, project.Namespace, projectRef, dispatchInventoryLimit)
		})
		if err == nil {
			if err = addSettledDispatches(result, members, jobs, history); err != nil {
				result.Coverage = "Current Jobs and Pods only. Retained dispatch history could not be reconciled."
			}
		}
	}
	// A failed authoritative read cannot establish a membership conflict.
	key := client.ObjectKeyFromObject(project)
	var fresh tidev1alpha3.Project
	if err := reader.Get(ctx, key, &fresh); err != nil {
		return err
	}
	if fresh.UID != project.UID || client.ObjectKeyFromObject(&fresh) != key || !fresh.DeletionTimestamp.IsZero() ||
		fresh.Spec.TopologyMode.Effective() != tidev1alpha3.TopologyModeStages {
		return errDispatchMembershipChanged
	}
	observed, objects, err := h.stageScopeMembers(ctx, &fresh)
	if err != nil {
		return err
	}
	if !maps.Equal(members, observed) {
		return errDispatchMembershipChanged
	}
	if archiveErr == nil {
		// Review Jobs use the planner accounting lane. The signed transport
		// is bound to the immutable planner input, which supplies the role.
		byJob := map[string]*tidev1alpha3.Stage{}
		for _, entry := range objects {
			if scope, ok := entry.object.(*tidev1alpha3.Stage); ok {
				if e := scope.Status.PlannerExecution; e != nil && !e.Settled && e.JobUID != "" {
					byJob[e.JobUID] = scope
				}
			}
		}
		for i := range result.Dispatches {
			row := &result.Dispatches[i]
			scope := byJob[row.UID]
			if scope == nil || row.Archived {
				continue
			}
			e := scope.Status.PlannerExecution
			if row.Name != e.JobName || row.Owner.UID != e.OwnerUID || row.JobRole != "planner" || row.Attempt == nil || *row.Attempt != int(e.Attempt) {
				return errDispatchMembershipChanged
			}
			input, err := stage.ReadPlannerExecutionInput(ctx, repo, scope)
			if err == nil && input.Round != nil {
				slot := input.Round.Slot
				row.Role, row.Activity = slot.Role, planningActivity(slot.Candidate, slot.Seat)
			}
		}
	}
	return nil
}

func planningActivity(candidate int32, seat int) string {
	if candidate == 0 {
		return "Merge approved proposals"
	}
	if seat > 0 {
		return fmt.Sprintf("Proposal %d review %d", candidate, seat)
	}
	return fmt.Sprintf("Proposal %d", candidate)
}

// addSettledDispatches is all-or-nothing. Live Pods only ever attach to their
// original Job. A replacement using the same name has a different UID.
func addSettledDispatches(inventory *dispatchInventory, members map[string]dispatchOwner, jobs []batchv1.Job, receipts []stage.SettledDispatch) error {
	live := make(map[string]int, len(inventory.Dispatches))
	rows := slices.Clone(inventory.Dispatches)
	for i, row := range rows {
		live[row.UID] = i
	}
	known := make(map[string]bool, len(jobs))
	for i := range jobs {
		known[string(jobs[i].UID)] = true
	}
	for _, d := range receipts {
		member, ok := members[d.Owner.UID]
		if !ok || member.Name != d.Owner.Name || member.Kind != d.Owner.Kind {
			continue
		}
		jobRole, activity := d.Role, d.Role
		if d.Candidate != 0 || d.Role == dispatchReducerRole {
			jobRole = "planner"
			activity = planningActivity(d.Candidate, d.Seat)
		}
		if idx, present := live[d.JobUID]; present {
			row := &rows[idx]
			if row.Name != d.JobName || row.Owner.UID != member.UID || row.Attempt == nil || *row.Attempt != int(d.Attempt) || row.JobRole != jobRole {
				return fmt.Errorf("settled dispatch disagrees with Job")
			}
			if d.Candidate != 0 || d.Role == dispatchReducerRole {
				row.Role, row.Activity = d.Role, activity
			}
			row.SettledCents = new(d.CostCents)
			continue
		}
		if known[d.JobUID] || len(rows) >= dispatchInventoryLimit {
			return fmt.Errorf("unbound dispatch identity or excessive inventory")
		}
		rows = append(rows, dispatchRow{UID: d.JobUID, Name: d.JobName, Namespace: inventory.Namespace, Role: d.Role, JobRole: jobRole, Activity: activity, Owner: member,
			Attempt: new(int(d.Attempt)), State: d.State, Archived: true, RequestedAt: &d.RequestedAt, CompletedAt: d.FinishedAt, SettledCents: new(d.CostCents), Pods: []dispatchPod{}})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].UID < rows[j].UID
		}
		return rows[i].Name < rows[j].Name
	})
	inventory.Dispatches = rows
	inventory.Coverage = "Current Jobs and Pods plus settled Jobs with retained receipts and known owners. Archived times show requests and completion. Live logs require a retained Pod."
	return nil
}
