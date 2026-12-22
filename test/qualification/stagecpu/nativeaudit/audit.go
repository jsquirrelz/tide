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

// Package nativeaudit qualifies captured evidence without acquiring admission authority.
package nativeaudit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/stage"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Snapshot is one pinned API observation; Jobs/Pods must include retained history.
// Catalog is the exact complete captured Git reference name/hash inventory.
type Snapshot struct {
	Project      *tide.Project     `json:"project"`
	Stages       []tide.Stage      `json:"stages"`
	Tasks        []tide.Task       `json:"tasks"`
	Jobs         []batch.Job       `json:"jobs"`
	Pods         []core.Pod        `json:"pods"`
	Catalog      map[string]string `json:"catalog"`
	Roles        []Role            `json:"roles"`
	ListVersion  string            `json:"listVersion"`
	Cuts         []Cut             `json:"cuts,omitempty"`
	CausalSource SourceBinding     `json:"causalSource"`
}

// MaxSnapshotBytes bounds one typed snapshot.
const MaxSnapshotBytes = 64 << 20

// DecodeSnapshot reads one bounded snapshot strictly: a field the current
// API types do not declare, or any input after the snapshot, refuses.
func DecodeSnapshot(r io.Reader) (Snapshot, error) {
	var s Snapshot
	decoder := json.NewDecoder(io.LimitReader(r, MaxSnapshotBytes+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&s); err != nil {
		return Snapshot{}, fmt.Errorf("invalid bounded typed snapshot: %w", err)
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return Snapshot{}, errors.New("trailing snapshot input")
	}
	return s, nil
}

type SourceBinding struct {
	ApplicationSource string            `json:"applicationSource"`
	ManagerImage      string            `json:"managerImage"`
	Files             map[string]string `json:"files"`
}

// These defaults preserve the original qualified reader. A separately built
// reader may bind an authenticated application/image with -ldflags -X; callers
// cannot supply an acceptance override at runtime.
var applicationSource = "5b972c981429de8b5cb904f9347d212550d7b624"
var stageTaskPreparationSHA = "f6ccf9e2940b291692cd80465ebef63ed33879851e12a39480a6a11ec26b498e"
var stageAcceptanceArtifactSHA = "7c799058b2a645d9da511eb34412ee97f3c85cb6a7e4685f7dbcc267e497be83"
var taskAcceptanceArtifactSHA = "91ce571c758fbc2d60af7d34603a111196b967c90369ca558b983ced5563c9f0"
var taskInputSHA = "0e30bc637c3ed6a473979eb507c069d6f7fdbef1de641dd857354dee4ceee1f5"
var taskInputArtifactSHA = "2be1287ee3160e135af5e417a7c9d37f8c20a7069a30a584de0cfbd651718136"
var taskIntentSHA = "00f67cdaadf0c5cbcfcee172df7f5f3ea5f046457aad33a122f2d2b5533ec034"
var taskPrerequisitesSHA = "29985766f41c1c992fc2bb40b57d768c758f77f42b8b9391d0c5e0235194e0eb"
var managerImage = "docker.io/library/tide-candidate-manager@sha256:" +
	"8b2a46ccb019cccb7521cfd367c2be26582c99987f9ad2761055d6955ba72a09"

const (
	auditTaskCheckRole = "taskcheck"
	auditStageKind     = "Stage"
)

func ExpectedSourceBinding() SourceBinding {
	return sourceBinding(applicationSource, managerImage)
}

func sourceBinding(source, image string) SourceBinding {
	return SourceBinding{
		ApplicationSource: source,
		ManagerImage:      image,
		Files: map[string]string{
			"internal/controller/stage_task_preparation.go": stageTaskPreparationSHA,
			"internal/stage/task_input.go":                  taskInputSHA,
			"internal/stage/task_prerequisites.go":          taskPrerequisitesSHA,
			"internal/stage/task_intent.go":                 taskIntentSHA,
			"internal/stage/task_input_artifact.go":         taskInputArtifactSHA,
			"internal/stage/task_acceptance_artifact.go":    taskAcceptanceArtifactSHA,
			"internal/stage/stage_acceptance_artifact.go":   stageAcceptanceArtifactSHA,
		},
	}
}

// Cut records an actual server collection version, not an inferred shared cut.
type Cut struct {
	Resource         string `json:"resource"`
	RequestedVersion string `json:"requestedVersion"`
	Version          string `json:"version"`
	ServerDate       string `json:"serverDate"`
	ProjectionSHA256 string `json:"projectionSHA256"`
}
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// Capture uses one collection RV and Exact matching across all five kinds.
// Jobs retain only bounded financial identity metadata and Suspend; Pods retain
// only original identity and terminated intervals. Other payloads are discarded.
func Capture(ctx context.Context, h HTTPDoer, server, namespace, project string) (Snapshot, error) {
	var s Snapshot
	if namespace == "" || project == "" {
		return s, errors.New("capture requires exact namespace and Project")
	}
	paths := []string{
		"/apis/tideproject.k8s/v1alpha3/namespaces/" + url.PathEscape(namespace) + "/projects",
		"/apis/tideproject.k8s/v1alpha3/namespaces/" + url.PathEscape(namespace) + "/stages",
		"/apis/tideproject.k8s/v1alpha3/namespaces/" + url.PathEscape(namespace) + "/tasks",
		"/apis/batch/v1/namespaces/" + url.PathEscape(namespace) + "/jobs",
		"/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods",
	}
	for i, path := range paths {
		q := url.Values{"limit": {"4096"}}
		requested := s.ListVersion
		if i == 0 {
			q.Set("fieldSelector", "metadata.name="+project)
		} else {
			q.Set("resourceVersion", requested)
			q.Set("resourceVersionMatch", "Exact")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+path+"?"+q.Encode(), nil)
		if err != nil {
			return Snapshot{}, errors.New("invalid capture request")
		}
		response, err := h.Do(req)
		if err != nil {
			return Snapshot{}, errors.New("capture request failed")
		}
		b, readErr := io.ReadAll(io.LimitReader(response.Body, 64<<20+1))
		closeErr := response.Body.Close()
		if readErr != nil || closeErr != nil || response.StatusCode != 200 || len(b) > 64<<20 {
			return Snapshot{}, errors.New("capture response failed or exceeded bound")
		}
		var list struct {
			Metadata struct {
				ResourceVersion string `json:"resourceVersion"`
				Continue        string `json:"continue"`
			} `json:"metadata"`
			Items []json.RawMessage `json:"items"`
		}
		if json.Unmarshal(b,
			&list) != nil ||
			list.Metadata.ResourceVersion == "" ||
			list.Metadata.Continue != "" ||
			len(list.Items) > 4096 {
			return Snapshot{}, errors.New("capture is incomplete or unversioned")
		}
		if i > 0 && list.Metadata.ResourceVersion != requested {
			return Snapshot{}, errors.New("exact collection cut mismatch")
		}
		if _, err := http.ParseTime(response.Header.Get("Date")); err != nil {
			return Snapshot{}, errors.New("capture server Date missing")
		}
		projections, err := captureItems(&s, i, list.Items, namespace, project)
		if err != nil {
			return Snapshot{}, err
		}
		if i == 0 {
			if len(list.Items) != 1 {
				return Snapshot{}, errors.New("exact Project missing")
			}
			s.ListVersion = list.Metadata.ResourceVersion
		}
		projected, _ := json.Marshal(projections)
		s.Cuts = append(s.Cuts,
			Cut{Resource: []string{"projects",
				"stages",
				"tasks",
				"jobs",
				"pods"}[i],
				RequestedVersion: requested,
				Version:          list.Metadata.ResourceVersion,
				ServerDate:       response.Header.Get("Date"),
				ProjectionSHA256: fmt.Sprintf("%x",
					sha256.Sum256(projected))})
	}
	return s, nil
}

func captureItems(s *Snapshot, i int, items []json.RawMessage, namespace, project string) ([]any, error) {
	projections := []any{}
	for _, item := range items {
		switch i {
		case 0:
			var v tide.Project
			if json.Unmarshal(item, &v) != nil || v.Name != project || v.Namespace != namespace || v.UID == "" {
				return nil, errors.New("project identity mismatch")
			}
			s.Project = &v
			projections = append(projections, v)
		case 1:
			var v tide.Stage
			if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
				return nil, errors.New("stage capture invalid")
			}
			s.Stages = append(s.Stages, v)
			projections = append(projections, v)
		case 2:
			var v tide.Task
			if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
				return nil, errors.New("task capture invalid")
			}
			s.Tasks = append(s.Tasks, v)
			projections = append(projections, v)
		case 3:
			var v batch.Job
			if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
				return nil, errors.New("job capture invalid")
			}
			suspend := v.Spec.Suspend
			v.Spec = batch.JobSpec{Suspend: suspend}
			if err := projectFinancialMetadata(&v); err != nil {
				return nil, err
			}
			v.ManagedFields = nil
			s.Jobs = append(s.Jobs, v)
			projections = append(projections, v)
		case 4:
			var v core.Pod
			if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
				return nil, errors.New("pod capture invalid")
			}
			v.Spec = core.PodSpec{}
			v.Annotations = nil
			v.Labels = nil
			v.ManagedFields = nil
			safe := core.PodStatus{Phase: v.Status.Phase}
			for _, c := range v.Status.ContainerStatuses {
				projected := core.ContainerStatus{Name: c.Name}
				if running := c.State.Running; running != nil && !running.StartedAt.IsZero() {
					projected.State.Running = &core.ContainerStateRunning{StartedAt: running.StartedAt}
				}
				if c.State.Terminated != nil {
					t := c.State.Terminated
					projected.State.Terminated = &core.ContainerStateTerminated{StartedAt: t.StartedAt,
						FinishedAt: t.FinishedAt,
						ExitCode:   t.ExitCode}
				}
				safe.ContainerStatuses = append(safe.ContainerStatuses, projected)
			}
			v.Status = safe
			s.Pods = append(s.Pods, v)
			projections = append(projections, v)
		}
	}
	return projections, nil
}

type Prerequisite struct {
	OwnerUID         string
	ExecutionID      string
	Acceptance       tide.StageArtifactRef
	IntegratedCommit string
}
type Role struct {
	Kind          string
	OwnerUID      string
	ID            string
	JobUID        string
	PodUID        string
	Started       float64
	Finished      float64
	Requested     float64
	Reserved      float64
	Dispatched    float64
	Prerequisites []Prerequisite
}
type Result struct {
	Pass                          bool           `json:"pass"`
	Authority                     bool           `json:"authority"`
	History                       bool           `json:"history"`
	Finance                       bool           `json:"finance"`
	Temporal                      bool           `json:"temporal"`
	RoleCounts                    map[string]int `json:"roleCounts"`
	CostCents                     int64          `json:"costCents"`
	Tokens                        int64          `json:"tokens"`
	Errors                        []string       `json:"errors"`
	PublicationOrdering           string         `json:"publicationOrdering"`
	PublicationWallClockAvailable bool           `json:"publicationWallClockAvailable"`
	TerminalDisposition           bool           `json:"terminalDisposition"`
}

// Reader exposes only Get/List. It never creates a mutable client or authority.
type Reader struct{ Snapshot Snapshot }

func (r Reader) Get(_ context.Context, key client.ObjectKey, out client.Object, _ ...client.GetOption) error {
	// Replace the entire destination. Decoding JSON into a reused object
	// retains omitted fields and merges maps from an unrelated observation.
	switch dst := out.(type) {
	case *tide.Project:
		if r.Snapshot.Project != nil && key == client.ObjectKeyFromObject(r.Snapshot.Project) {
			r.Snapshot.Project.DeepCopyInto(dst)
			return nil
		}
	case *tide.Stage:
		for i := range r.Snapshot.Stages {
			v := &r.Snapshot.Stages[i]
			if key == client.ObjectKeyFromObject(v) {
				v.DeepCopyInto(dst)
				return nil
			}
		}
	case *tide.Task:
		for i := range r.Snapshot.Tasks {
			v := &r.Snapshot.Tasks[i]
			if key == client.ObjectKeyFromObject(v) {
				v.DeepCopyInto(dst)
				return nil
			}
		}
	default:
		return errors.New("snapshot Get type not allowed")
	}
	return apierrors.NewNotFound(schema.GroupResource{Group: tide.GroupVersion.Group, Resource: "snapshot"}, key.Name)
}

func (r Reader) List(_ context.Context, out client.ObjectList, opts ...client.ListOption) error {
	o := &client.ListOptions{}
	for _, v := range opts {
		v.ApplyToList(o)
	}
	if r.Snapshot.Project == nil || o.Namespace != r.Snapshot.Project.Namespace || r.Snapshot.ListVersion == "" {
		return errors.New("unpinned or unscoped snapshot list")
	}
	start := 0
	var err error
	if o.Continue != "" {
		start, err = strconv.Atoi(o.Continue)
		if err != nil || start < 0 {
			return errors.New("invalid snapshot continuation")
		}
	}
	meta := metav1.ListMeta{ResourceVersion: r.Snapshot.ListVersion}
	switch v := out.(type) {
	case *tide.ProjectList:
		if start > 1 {
			return errors.New("invalid snapshot continuation")
		}
		*v = tide.ProjectList{ListMeta: meta}
		if start == 0 {
			v.Items = []tide.Project{*r.Snapshot.Project.DeepCopy()}
		}
	case *tide.StageList:
		if start > len(r.Snapshot.Stages) {
			return errors.New("invalid snapshot continuation")
		}
		end := len(r.Snapshot.Stages)
		if o.Limit > 0 && int64(end-start) > o.Limit {
			end = start + int(o.Limit)
		}
		if end < len(r.Snapshot.Stages) {
			meta.Continue = strconv.Itoa(end)
		}
		page := tide.StageList{ListMeta: meta, Items: r.Snapshot.Stages[start:end]}
		page.DeepCopyInto(v)
	case *tide.TaskList:
		if start > len(r.Snapshot.Tasks) {
			return errors.New("invalid snapshot continuation")
		}
		end := len(r.Snapshot.Tasks)
		if o.Limit > 0 && int64(end-start) > o.Limit {
			end = start + int(o.Limit)
		}
		if end < len(r.Snapshot.Tasks) {
			meta.Continue = strconv.Itoa(end)
		}
		page := tide.TaskList{ListMeta: meta, Items: r.Snapshot.Tasks[start:end]}
		page.DeepCopyInto(v)
	default:
		return errors.New("snapshot List type not allowed")
	}
	return nil
}

// CheckTemporal requires two distinct original executor Pods with positive
// overlap and a dependent executor whose every original admission phase follows
// its exact accepted prerequisites. The caller authenticates these times to Pods
// and immutable native execution receipts before invoking this predicate.
func CheckTemporal(roles []Role) error {
	return checkTemporal(roles, nil, false)
}

// Each path starts with a verified Task receipt followed by its sealed
// containing Stages. A single parent barrier can cover several executors.
type acceptedPath struct {
	childKey string
	receipts []tide.StageArtifactRef
}

func (p acceptedPath) covers(role Role, prerequisites map[string]tide.StageArtifactRef) bool {
	if len(p.receipts) == 0 || p.receipts[0].ExecutionID != role.ID {
		return false
	}
	for _, ref := range p.receipts {
		if got, ok := prerequisites[ref.SourceUID]; ok && got == ref {
			return true
		}
	}
	return false
}

func checkTemporal(roles []Role, paths map[string]acceptedPath, differentDepth bool) error {
	executors := []Role{}
	var joins []Role
	seenPods := map[string]bool{}
	for _, r := range roles {
		if r.Kind != "executor" {
			continue
		}
		if r.OwnerUID == "" ||
			r.ID == "" ||
			r.JobUID == "" ||
			r.PodUID == "" ||
			seenPods[r.PodUID] ||
			r.Started <= 0 ||
			r.Finished <= r.Started ||
			math.IsNaN(r.Started) ||
			math.IsNaN(r.Finished) ||
			math.IsInf(r.Started,
				0) ||
			math.IsInf(r.Finished,
				0) {
			return errors.New("executor lacks unique original Pod interval")
		}
		seenPods[r.PodUID] = true
		if len(r.Prerequisites) > 0 {
			joins = append(joins, r)
			for _, p := range r.Prerequisites {
				if p.OwnerUID == "" ||
					p.ExecutionID == "" ||
					p.Acceptance.Commit == "" ||
					p.IntegratedCommit == "" ||
					r.Requested <= 0 ||
					r.Reserved < r.Requested ||
					r.Dispatched < r.Reserved ||
					r.Started < r.Dispatched {
					return errors.New("join preceded exact accepted prerequisites")
				}
			}
		} else {
			executors = append(executors, r)
		}
	}
	return checkAcceptedJoin(joins, executors, paths, differentDepth)
}

func checkAcceptedJoin(joins, executors []Role, paths map[string]acceptedPath, differentDepth bool) error {
	for _, join := range joins {
		if paths != nil {
			path := paths[join.OwnerUID]
			if len(path.receipts) == 0 || path.receipts[0].ExecutionID != join.ID ||
				differentDepth && path.childKey != "second" {
				continue
			}
		}
		prerequisites := make(map[string]tide.StageArtifactRef, len(join.Prerequisites))
		for _, p := range join.Prerequisites {
			prerequisites[p.OwnerUID] = p.Acceptance
		}
		var covered []Role
		for _, r := range executors {
			if r.OwnerUID == join.OwnerUID || r.Finished > join.Requested {
				continue
			}
			if paths == nil {
				if _, ok := prerequisites[r.OwnerUID]; !ok {
					continue
				}
			} else if !paths[r.OwnerUID].covers(r, prerequisites) {
				continue
			}
			for _, other := range covered {
				if other.OwnerUID == r.OwnerUID || math.Min(other.Finished, r.Finished) <= math.Max(other.Started, r.Started) {
					continue
				}
				if differentDepth && !differentDepthPair(paths[other.OwnerUID], paths[r.OwnerUID],
					paths[join.OwnerUID], prerequisites) {
					continue
				}
				return nil
			}
			covered = append(covered, r)
		}
	}
	return errors.New("no overlapping independent executor pair covered by the same accepted join")
}

func differentDepthPair(a, b, join acceptedPath, prerequisites map[string]tide.StageArtifactRef) bool {
	if a.childKey == "third" {
		a, b = b, a
	}
	// Receipt zero belongs to the Task. Ancestry follows in root-to-leaf order.
	if a.childKey != "first" || len(a.receipts) != 3 ||
		b.childKey != "third" || len(b.receipts) != 5 || len(join.receipts) != 3 {
		return false
	}
	left, right, dependent := a.receipts[2], b.receipts[2], join.receipts[2]
	return a.receipts[1] == b.receipts[1] && a.receipts[1] == join.receipts[1] &&
		left.SourceUID != right.SourceUID && left.SourceUID != dependent.SourceUID &&
		right.SourceUID != dependent.SourceUID &&
		left.SourceUID != "" && right.SourceUID != "" && len(prerequisites) == 2 &&
		prerequisites[left.SourceUID] == left && prerequisites[right.SourceUID] == right
}

// Audit never emits native input/envelope contents. Missing evidence fails closed.
func Audit(ctx context.Context, repo *gogit.Repository, s Snapshot) Result {
	return audit(ctx, repo, s, false)
}

// AuditDifferentDepth additionally requires the depth-two and depth-four
// fixture branches to supply the outputs consumed by the dependent Task.
func AuditDifferentDepth(ctx context.Context, repo *gogit.Repository, s Snapshot) Result {
	return audit(ctx, repo, s, true)
}

func audit(ctx context.Context, repo *gogit.Repository, s Snapshot, differentDepth bool) Result {
	// One exact API cut and one retained Git archive form a single read.
	// ObserveNativeRead independently checks the objects and references again
	// before publishing any result. Project acceptance retains its own fence.
	result, err := stage.ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (Result, error) {
		return auditSnapshot(ctx, view, s, differentDepth), nil
	})
	if err != nil {
		return Result{RoleCounts: map[string]int{}, Errors: []string{"native archive observation failed"}}
	}
	return result
}

func auditSnapshot(ctx context.Context, repo *gogit.Repository, s Snapshot, differentDepth bool) Result {
	a := auditState{
		ctx: ctx, repo: repo, snapshot: s, reader: Reader{s}, project: s.Project,
		result: Result{RoleCounts: map[string]int{}, Errors: []string{},
			PublicationOrdering: "canonical-source-bound exact immutable prerequisite causal evidence"},
		history: true, finance: true, paths: make(map[string]acceptedPath),
		actual: map[string]tide.StagePlannerExecution{}, kinds: map[string]string{},
		owners: map[string]string{}, ownerNames: map[string]tide.ScopeRef{},
	}
	if repo == nil || s.Project == nil || s.ListVersion == "" ||
		len(s.Stages) > 4096 || len(s.Tasks) > 4096 || len(s.Jobs) > 4096 ||
		len(s.Pods) > 4096 || len(s.Roles) > 4096 {
		a.fail("input", errors.New("missing or excessive bounded evidence"))
		return a.result
	}
	a.scope = tide.ScopeRef{Kind: "Project", Name: s.Project.Name, UID: string(s.Project.UID)}
	a.observeAuthority()
	a.collectTaskSettlements()
	a.collectCheckSettlements()
	a.collectOutcomeSettlements()
	a.collectPlannerCatalog()
	a.checkRetainedReferences()
	a.checkCurrentSlots()
	a.checkObligations()
	a.checkFinancialJobs()
	a.checkAcknowledgedCosts()
	a.checkUsage()
	a.checkChronology(differentDepth)
	a.result.TerminalDisposition = a.terminalDisposition()
	a.result.History, a.result.Finance, a.result.Temporal = a.history, a.finance, a.temporal
	a.result.Pass = a.result.Authority && a.result.History && a.result.Finance &&
		a.result.Temporal && len(a.result.Errors) == 0
	sort.Strings(a.result.Errors)
	return a.result
}

type auditState struct {
	ctx                        context.Context
	repo                       *gogit.Repository
	snapshot                   Snapshot
	reader                     Reader
	project                    *tide.Project
	scope                      tide.ScopeRef
	result                     Result
	history, finance, temporal bool
	actual                     map[string]tide.StagePlannerExecution
	kinds, owners              map[string]string
	ownerNames                 map[string]tide.ScopeRef
	catalog                    map[string]string
	paths                      map[string]acceptedPath
}

func (a *auditState) fail(domain string, err error) {
	a.result.Errors = append(a.result.Errors, domain+": "+err.Error())
}

func (a *auditState) observeAuthority() {
	a.result.Authority = true
	if _, err := stage.ObserveAcceptedProject(a.ctx, a.reader, a.repo, a.project); err != nil {
		a.result.Authority = false
		a.fail("authority Project", err)
	}
	stages := make(map[string]tide.StageArtifactRef)
	for i := range a.snapshot.Stages {
		scope := &a.snapshot.Stages[i]
		if ref, _, err := stage.VerifyAcceptedStage(a.ctx, a.reader, a.repo, scope); err != nil {
			a.result.Authority = false
			a.fail("authority Stage", err)
		} else {
			stages[string(scope.UID)] = *ref
		}
	}
	for i := range a.snapshot.Tasks {
		task := &a.snapshot.Tasks[i]
		ref, _, err := stage.ObserveAcceptedTask(a.ctx, a.reader, a.repo, task)
		if err != nil {
			a.result.Authority = false
			a.fail("authority Task", err)
			continue
		}
		chain, err := stage.ReadTaskAncestry(a.ctx, a.reader, task)
		if err != nil {
			a.result.Authority = false
			a.fail("authority Task ancestry", err)
			continue
		}
		path := acceptedPath{childKey: task.Spec.StageRef.ChildKey, receipts: []tide.StageArtifactRef{*ref}}
		for _, parent := range chain.Stages {
			path.receipts = append(path.receipts, stages[string(parent.UID)])
		}
		a.paths[string(task.UID)] = path
	}
}

func (a *auditState) add(kind, owner string, e tide.StagePlannerExecution) {

	key := owner + "/" + e.ID
	if _, ok := a.actual[key]; ok {
		a.history = false
		a.fail("history", errors.New("duplicate native attempt"))
		return
	}
	a.actual[key] = e
	a.kinds[key] = kind
	a.owners[key] = owner
	a.result.RoleCounts[kind]++
	if e.State == "Unknown" ||
		!e.Settled ||
		e.SettledCostCents == nil ||
		e.Output == nil ||
		e.JobUID == "" ||
		e.FinishedAt == nil ||
		e.DispatchStartedAt == nil ||
		e.Reservation == nil {
		a.history = false
		a.finance = false
		a.fail("history", errors.New("native role lacks terminal original work or exact acknowledgement"))
		return
	}
	if *e.SettledCostCents < 0 || *e.SettledCostCents > math.MaxInt64-a.result.CostCents {
		a.finance = false
		a.fail("finance", errors.New("invalid aggregate charge"))
		return
	}
	a.result.CostCents += *e.SettledCostCents
}

func (a *auditState) collectTaskSettlements() {
	taskInv, err := stage.ReadTaskSettlementInventory(a.ctx, a.repo, a.project.Namespace, a.scope, 4096)
	if err != nil {
		a.history = false
		a.fail("history executor", err)
	} else {
		for _, v := range taskInv.Settlements() {
			b, _ := json.Marshal(v.Execution)
			var e tide.StagePlannerExecution
			_ = json.Unmarshal(b, &e)
			a.ownerNames[v.Task.UID] = v.Task
			a.add("executor", v.Task.UID, e)
		}
	}
}

func (a *auditState) collectCheckSettlements() {
	checkInv, err := stage.ReadTaskCheckSettlementInventory(a.ctx, a.repo, a.project.Namespace, a.scope, 4096)
	if err != nil {
		a.history = false
		a.fail("history taskcheck", err)
	} else {
		for _, v := range checkInv.Settlements() {
			b, _ := json.Marshal(v.Execution)
			var e tide.StagePlannerExecution
			_ = json.Unmarshal(b, &e)
			a.ownerNames[v.Task.UID] = v.Task
			a.add(auditTaskCheckRole, v.Task.UID, e)
		}
	}
}

func (a *auditState) collectOutcomeSettlements() {
	outcomeInv, err := stage.ReadOutcomeSettlementInventory(a.ctx, a.repo, a.project.Namespace, a.scope, 4096)
	if err != nil {
		a.history = false
		a.fail("history outcome", err)
	} else {
		for _, v := range outcomeInv.Settlements() {
			a.ownerNames[v.Stage.UID] = v.Stage
			a.add("outcome", v.Stage.UID, v.Execution.StagePlannerExecution)
		}
	}
}

func (a *auditState) collectPlannerCatalog() {
	// The canonical package has no planner inventory export. Bound the complete
	// captured reference catalog, then delegate validation to ReadPlannerSettlement.
	refs, err := a.repo.References()
	a.catalog = map[string]string{}
	if err != nil {
		a.history = false
		a.fail("catalog", err)
	} else {
		err = refs.ForEach(func(ref *plumbing.Reference) error {
			if len(a.catalog) >= 16384 {
				return errors.New("reference inventory exceeds canonical scan bound")
			}
			if err := a.ctx.Err(); err != nil {
				return err
			}
			a.catalog[ref.Name().String()] = ref.Hash().String()
			if !strings.HasPrefix(ref.Name().String(), "refs/tide/stage-planner-settlements/") {
				return nil
			}
			commit, err := a.repo.CommitObject(ref.Hash())
			if err != nil {
				return err
			}
			f, err := commit.File("planner-settlement.json")
			if err != nil {
				return err
			}
			if f.Size > 16<<20 {
				return errors.New("planner settlement object exceeds bound")
			}
			stream, err := f.Reader()
			if err != nil {
				return err
			}
			b, readErr := io.ReadAll(io.LimitReader(stream, 16<<20+1))
			closeErr := stream.Close()
			if readErr != nil {
				return readErr
			}
			if closeErr != nil {
				return closeErr
			}
			var identity stage.PlannerSettlement
			if err := json.Unmarshal(b, &identity); err != nil {
				return errors.New("planner settlement identity malformed")
			}
			_,
				v,
				err := stage.ReadPlannerSettlement(a.ctx,
				a.repo,
				a.project.Namespace,
				a.scope,
				identity.Stage,
				identity.Execution.ID)
			if err != nil {
				return err
			}
			a.ownerNames[v.Stage.UID] = v.Stage
			a.add("planner", v.Stage.UID, v.Execution)
			return nil
		})
		refs.Close()
		if err != nil {
			a.history = false
			a.fail("catalog", err)
		}
	}
	if !reflect.DeepEqual(a.catalog, a.snapshot.Catalog) {
		a.history = false
		a.fail("catalog", errors.New("captured full reference catalog differs"))
	}
}

func (a *auditState) checkRetainedReferences() {
	// Every retained intent must have an acknowledged terminal receipt, even if
	// its API slot or owner was subsequently deleted. This catches missing tails.
	inputCommits := map[string]bool{}
	outputRefs := map[string]string{}
	for key, e := range a.actual {
		inputCommits[e.Input.Commit] = true
		namespaces := map[string]string{"planner": "stage-outputs",
			"executor":         "task-outputs",
			auditTaskCheckRole: "task-check-outputs",
			"outcome":          "stage-outcome-outputs"}
		if e.Output != nil {
			name := fmt.Sprintf("refs/tide/%s/%x/%x",
				namespaces[a.kinds[key]],
				sha256.Sum256([]byte(a.owners[key])),
				sha256.Sum256([]byte(e.ID)))
			outputRefs[name] = e.Output.Commit
			if a.catalog[name] != e.Output.Commit {
				a.history = false
				a.finance = false
				a.fail("history", errors.New("acknowledged output retention reference missing"))
			}
		}
		prefixes := map[string]string{"planner": "stage-inputs",
			"executor":         "task-inputs",
			auditTaskCheckRole: "task-check-inputs",
			"outcome":          "stage-outcome-inputs"}
		suffix := e.Input.Commit
		if a.kinds[key] == auditTaskCheckRole || a.kinds[key] == "outcome" {
			suffix = e.Input.SHA256
		}
		name := fmt.Sprintf("refs/tide/%s/%x/%s", prefixes[a.kinds[key]], sha256.Sum256([]byte(a.owners[key])), suffix)
		if a.catalog[name] != e.Input.Commit {
			a.history = false
			a.fail("history", errors.New("original immutable intent retention reference missing"))
		}
	}
	for name, hash := range a.catalog {
		if strings.HasPrefix(name,
			"refs/tide/stage-outputs/") ||
			strings.HasPrefix(name,
				"refs/tide/task-outputs/") ||
			strings.HasPrefix(name,
				"refs/tide/task-check-outputs/") ||
			strings.HasPrefix(name,
				"refs/tide/stage-outcome-outputs/") {
			if outputRefs[name] != hash {
				a.history = false
				a.finance = false
				a.fail("history", errors.New("published native output lacks exact terminal acknowledgement"))
			}
		}
		if strings.HasPrefix(name,
			"refs/tide/stage-inputs/") ||
			strings.HasPrefix(name,
				"refs/tide/task-inputs/") ||
			strings.HasPrefix(name,
				"refs/tide/task-check-inputs/") ||
			strings.HasPrefix(name,
				"refs/tide/stage-outcome-inputs/") {
			if !inputCommits[hash] {
				a.history = false
				a.fail("history", errors.New("native intent lacks terminal acknowledged role"))
			}
		}
	}
}

func (a *auditState) checkCurrentSlots() {
	checkSlot := func(owner string, value any) {
		b, err := json.Marshal(value)
		if err != nil {
			a.history = false
			return
		}
		if string(b) == "null" {
			return
		}
		var e tide.StagePlannerExecution
		if json.Unmarshal(b, &e) != nil {
			a.history = false
			return
		}
		if original, ok := a.actual[owner+"/"+e.ID]; !ok || !reflect.DeepEqual(original, e) {
			a.history = false
			a.fail("history", errors.New("current API slot differs from complete native archive"))
		}
	}
	for _, v := range a.snapshot.Stages {
		checkSlot(string(v.UID), v.Status.PlannerExecution)
		checkSlot(string(v.UID), v.Status.VerificationExecution)
	}
	for _, v := range a.snapshot.Tasks {
		checkSlot(string(v.UID), v.Status.StageExecution)
		checkSlot(string(v.UID), v.Status.StageCheckExecution)
	}
	for kind, minimum := range map[string]int{"planner": 4, "executor": 3, auditTaskCheckRole: 3, "outcome": 4} {
		if a.result.RoleCounts[kind] < minimum {
			a.history = false
			a.fail("history", fmt.Errorf("%s coverage %d below %d", kind, a.result.RoleCounts[kind], minimum))
		}
	}
}

func (a *auditState) checkObligations() {
	obligations, obligationErr := budget.ReadProjectObligations(a.ctx, a.reader, a.project, a.snapshot.Jobs)
	if obligationErr != nil {
		a.finance = false
		a.fail("finance obligations", obligationErr)
	} else if len(obligations) != 0 {
		a.finance = false
		a.fail("finance obligations", errors.New("outstanding original Project obligations remain"))
	}
}

func (a *auditState) checkFinancialJobs() {
	// Every native paid role retains its original financial Job identity. A
	// retained acknowledgement may outlive its current source slot; it cannot
	// substitute a missing native original attempt in this complete audit.
	nativeJobs := map[string]bool{}
	for key, e := range a.actual {
		matches := 0
		for _, job := range a.snapshot.Jobs {
			if string(job.UID) != e.JobUID {
				continue
			}
			matches++
			nativeJobs[string(job.UID)] = true
			owner := a.ownerNames[a.owners[key]]
			controller := metav1.GetControllerOf(&job)
			lane := map[string]string{"planner": "planner",
				"executor":         "executor",
				auditTaskCheckRole: "verifier",
				"outcome":          "verifier"}[a.kinds[key]]
			labels := job.Labels
			if controller == nil ||
				controller.APIVersion != tide.GroupVersion.String() ||
				controller.Kind != owner.Kind ||
				controller.Name != owner.Name ||
				string(controller.UID) != owner.UID ||
				job.Name != e.JobName ||
				job.Namespace != a.project.Namespace ||
				labels["tideproject.k8s/project-uid"] != string(a.project.UID) ||
				labels["tideproject.k8s/task-uid"] != owner.UID ||
				labels["tideproject.k8s/role"] != lane ||
				labels["tideproject.k8s/attempt"] != strconv.FormatInt(int64(e.Attempt),
					10) ||
				e.Reservation == nil ||
				labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents,
					10) ||
				labels["tideproject.k8s/level"] == "system" {
				a.finance = false
				a.fail("finance Jobs", errors.New("native role financial Job metadata differs from original receipt"))
			}
		}
		if matches != 1 {
			a.finance = false
			a.fail("finance Jobs", errors.New("native role lacks one original financial Job"))
		}
	}
	for _, job := range a.snapshot.Jobs {
		role := job.Labels["tideproject.k8s/role"]
		financial := role == "planner" ||
			role == "executor" ||
			role == "verifier" ||
			job.Labels["tideproject.k8s/estimated-cost"] != "" ||
			job.Labels["tideproject.k8s/task-uid"] != "" ||
			strings.HasPrefix(job.Name,
				"tide-stage-")
		if financial && !nativeJobs[string(job.UID)] {
			a.history = false
			a.finance = false
			a.fail("finance Jobs", errors.New("financial Job lacks its original native role archive"))
		}
	}
}

func (a *auditState) checkAcknowledgedCosts() {
	costs, err := stage.ReadTaskAcknowledgedCosts(a.ctx, a.reader, a.repo, a.project, 4096)
	if err == nil {
		err = costs.VerifyCoverage()
	}
	if err != nil {
		a.finance = false
		a.fail("finance Task coverage", err)
	}
	if a.project.Status.Budget.PendingUsage != nil ||
		a.project.Status.Budget.UnknownCostDispatches != 0 ||
		a.project.Status.Budget.CostSpentCents != a.result.CostCents {
		a.finance = false
		a.fail("finance", errors.New("project pending/Unknown/total differs from full native charges"))
	}
}

func (a *auditState) checkUsage() {
	// Numeric usage is independently reconciled from each canonical output.
	for key, e := range a.actual {
		owner := a.ownerNames[a.owners[key]]
		for _, v := range a.snapshot.Stages {
			if string(v.UID) == owner.UID {
				owner.Name = v.Name
			}
		}
		for _, v := range a.snapshot.Tasks {
			if string(v.UID) == owner.UID {
				owner.Kind = "Task"
				owner.Name = v.Name
			}
		}
		if owner.Name == "" {
			a.history = false
			a.fail("history", errors.New("historical owner name witness missing"))
			continue
		}
		if e.Output == nil {
			continue
		}
		commit, err := a.repo.CommitObject(plumbing.NewHash(e.Output.Commit))
		if err != nil {
			a.finance = false
			continue
		}
		file, err := commit.File(e.Output.Path)
		if err != nil || file.Size > 16<<20 {
			a.finance = false
			continue
		}
		stream, err := file.Reader()
		if err != nil {
			a.finance = false
			continue
		}
		b, readErr := io.ReadAll(io.LimitReader(stream, 16<<20+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil {
			a.finance = false
			continue
		}
		if err := requireUsageNumbers(b); err != nil {
			a.finance = false
			a.fail("finance", err)
			continue
		}
		var out struct {
			Usage struct {
				InputTokens        int64 `json:"inputTokens"`
				OutputTokens       int64 `json:"outputTokens"`
				CostUnknown        bool  `json:"costUnknown"`
				EstimatedCostCents int64 `json:"estimatedCostCents"`
			} `json:"usage"`
		}
		if json.Unmarshal(b,
			&out) != nil ||
			out.Usage.CostUnknown ||
			e.SettledCostCents == nil ||
			out.Usage.EstimatedCostCents != *e.SettledCostCents ||
			out.Usage.InputTokens < 0 ||
			out.Usage.OutputTokens < 0 ||
			out.Usage.InputTokens > math.MaxInt64-a.result.Tokens ||
			out.Usage.OutputTokens > math.MaxInt64-a.result.Tokens-out.Usage.InputTokens {
			a.finance = false
			a.fail("finance", errors.New("native usage differs from acknowledged charge"))
			continue
		}
		a.result.Tokens += out.Usage.InputTokens + out.Usage.OutputTokens
	}
	if a.project.Status.Budget.TokensSpent != a.result.Tokens {
		a.finance = false
		a.fail("finance", errors.New("project token total differs from all native usage"))
	}
}

func (a *auditState) checkOriginalIntent(v Role, seen map[string]bool) (tide.StagePlannerExecution, bool) {
	key := v.OwnerUID + "/" + v.ID
	e, ok := a.actual[key]
	if !ok ||
		seen[key] ||
		a.kinds[key] != v.Kind ||
		e.JobUID != v.JobUID ||
		e.DispatchStartedAt == nil ||
		e.Reservation == nil ||
		v.Requested != float64(e.RequestedAt.UnixNano())/1e9 ||
		v.Reserved != float64(e.Reservation.ReservedAt.UnixNano())/1e9 ||
		v.Dispatched != float64(e.DispatchStartedAt.UnixNano())/1e9 {
		a.temporal = false
		a.fail("temporal", errors.New("chronology differs from native original intent"))
		return tide.StagePlannerExecution{}, false
	}
	seen[key] = true
	return e, true
}

func (a *auditState) checkOriginalJobAndPod(v Role, e tide.StagePlannerExecution) {
	jobs := 0
	for _, j := range a.snapshot.Jobs {
		if string(j.UID) == v.JobUID && j.Name == e.JobName && j.Namespace == a.project.Namespace {
			jobs++
		}
	}
	pods := 0
	for _, p := range a.snapshot.Pods {
		if string(p.UID) != v.PodUID || p.Namespace != a.project.Namespace {
			continue
		}
		owned := false
		for _, o := range p.OwnerReferences {
			if o.Kind == "Job" && string(o.UID) == v.JobUID {
				owned = true
			}
		}
		for _, c := range p.Status.ContainerStatuses {
			if owned && c.Name == "subagent" &&
				c.State.Terminated != nil &&
				v.Started == float64(c.State.Terminated.StartedAt.UnixNano())/1e9 &&
				v.Finished == float64(c.State.Terminated.FinishedAt.UnixNano())/1e9 {
				pods++
			}
		}
	}
	if jobs != 1 || pods != 1 {
		a.temporal = false
		a.fail("temporal", errors.New("exact original Job and terminated Pod interval missing"))
	}
}

func (a *auditState) checkPrerequisiteInputs(v Role, e tide.StagePlannerExecution) {
	if v.Kind == "executor" {
		input, err := stage.ReadTaskInputArtifact(a.ctx, a.repo, a.ownerNames[v.OwnerUID], e.Input)
		if err != nil || input == nil || len(input.Prerequisites) != len(v.Prerequisites) {
			a.temporal = false
			a.fail("temporal", errors.New("join prerequisite coverage differs from immutable input"))
		} else {
			for _, native := range input.Prerequisites {
				matched := false
				expectedID := native.Acceptance.ExecutionID
				switch native.Prerequisite.Target.Kind {
				case "Task":
					ref,
						accepted,
						readErr := stage.ReadTaskAcceptance(a.ctx,
						a.repo,
						a.project.Namespace,
						a.scope,
						native.Prerequisite.Target,
						native.Acceptance.ExecutionID)
					if readErr != nil || ref == nil || *ref != native.Acceptance {
						a.temporal = false
						a.fail("temporal", errors.New("join exact acceptance record unavailable"))
					} else {
						expectedID = accepted.Verification.ID
						if accepted.Integration.IntegratedCommit != native.IntegratedCommit {
							a.temporal = false
							a.fail("temporal", errors.New("prerequisite integrated commit differs"))
						}
					}
				case auditStageKind:
					ref,
						accepted,
						readErr := stage.ReadStageAcceptance(a.ctx,
						a.repo,
						a.project.Namespace,
						a.scope,
						native.Prerequisite.Target,
						native.Acceptance.ExecutionID)
					if readErr != nil ||
						ref == nil ||
						*ref != native.Acceptance ||
						accepted.CheckedCommit != native.IntegratedCommit {
						a.temporal = false
						a.fail("temporal", errors.New("exact Stage prerequisite acceptance differs"))
					}
				default:
					a.temporal = false
					a.fail("temporal", errors.New("unsupported prerequisite kind"))
				}
				for _, p := range v.Prerequisites {
					if p.OwnerUID == native.Prerequisite.Target.UID &&
						p.ExecutionID == expectedID &&
						p.Acceptance == native.Acceptance &&
						p.IntegratedCommit == native.IntegratedCommit {
						matched = true
					}
				}
				if !matched {
					a.temporal = false
					a.fail("temporal", errors.New("join lost exact native prerequisite identity"))
				}
			}
		}
	}
}

func (a *auditState) checkPrerequisiteLowerBounds(v Role) {
	// The controller reads and fences exact accepted prerequisites before it
	// samples RequestedAt and publishes TaskIntent. Immutable input binding
	// proves that causal order under the pinned application source contract.
	// FinishedAt is only a necessary lower bound, never publication time.
	for _, p := range v.Prerequisites {
		matched := false
		for key, e := range a.actual {
			if a.owners[key] == p.OwnerUID &&
				e.ID == p.ExecutionID &&
				e.FinishedAt != nil &&
				v.Requested >= float64(e.FinishedAt.UnixNano())/1e9 {
				matched = true
			}
		}
		if !matched {
			a.temporal = false
			a.fail("temporal", errors.New("join intent precedes prerequisite terminal lower bound or identity is absent"))
		}
	}
}

func (a *auditState) checkChronology(differentDepth bool) {
	a.temporal = reflect.DeepEqual(a.snapshot.CausalSource, ExpectedSourceBinding())
	if !a.temporal {
		a.fail("temporal", errors.New("pinned canonical application source/image ordering contract differs"))
	}
	seen := map[string]bool{}

	for _, v := range a.snapshot.Roles {
		e, ok := a.checkOriginalIntent(v, seen)
		if !ok {
			continue
		}
		a.checkOriginalJobAndPod(v, e)
		a.checkPrerequisiteInputs(v, e)
		a.checkPrerequisiteLowerBounds(v)
	}
	if len(seen) != len(a.actual) {
		a.temporal = false
		a.fail("temporal", errors.New("chronology lacks every actual historical role"))
	}
	if err := checkTemporal(a.snapshot.Roles, a.paths, differentDepth); err != nil {
		a.temporal = false
		a.fail("temporal", err)
	}
}

func requireUsageNumbers(b []byte) error {
	var out struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if json.Unmarshal(b, &out) != nil || out.Usage == nil {
		return errors.New("explicit usage object missing")
	}
	for _, key := range []string{"inputTokens",
		"outputTokens",
		"estimatedCostCents",
		"iterations",
		"cacheReadTokens",
		"cacheCreationTokens"} {
		value, ok := out.Usage[key]
		var number int64
		if !ok || string(value) == "null" || json.Unmarshal(value, &number) != nil || number < 0 {
			return errors.New("explicit canonical numeric usage missing or invalid")
		}
	}
	return nil
}

// projectFinancialMetadata retains only nonsecret classifier identity fields.
// Invalid bounded acknowledgement identity refuses capture rather than emitting
// arbitrary annotation values. Suspend is preserved separately from Pod specs.
func projectFinancialMetadata(job *batch.Job) error {
	labels := map[string]string{}
	for _, key := range []string{"project-uid",
		"task-uid",
		"stage-uid",
		"attempt",
		"role",
		"estimated-cost",
		"level",
		"verify-seat",
		"filter-verifier"} {
		name := "tideproject.k8s/" + key
		if value, ok := job.Labels[name]; ok {
			if len(value) > 253 || strings.ContainsAny(value, "\r\n\x00") {
				return errors.New("financial Job label exceeds safe bound")
			}
			labels[name] = value
		}
	}
	annotations := map[string]string{}
	for _, name := range []string{"tideproject.k8s/usage-acknowledgement", budget.ReduceDispatchAnnotation} {
		if value, ok := job.Annotations[name]; ok {
			if len(value) > 1024 || strings.ContainsAny(value, "\r\n\x00") {
				return errors.New("financial Job acknowledgement exceeds safe bound")
			}
			annotations[name] = value
		}
	}
	controller := metav1.GetControllerOf(job)
	if reduced := annotations[budget.ReduceDispatchAnnotation]; reduced != "" {
		if controller == nil {
			return errors.New("reduce acknowledgement lacks owner")
		}
		prefix := "tide-reduce-" + string(controller.UID) + "-"
		suffix := strings.TrimPrefix(reduced, prefix)
		n, err := strconv.Atoi(suffix)
		if !strings.HasPrefix(reduced, prefix) || err != nil || n < 0 || strconv.Itoa(n) != suffix {
			return errors.New("reduce acknowledgement identity invalid")
		}
	}
	if ack := annotations["tideproject.k8s/usage-acknowledgement"]; ack != "" {
		if controller == nil || job.UID == "" || labels["tideproject.k8s/project-uid"] == "" {
			return errors.New("financial acknowledgement identity missing")
		}
		dispatch := job.Name
		if labels["tideproject.k8s/filter-verifier"] == "true" {
			dispatch = annotations[budget.ReduceDispatchAnnotation]
		}
		expected := string(job.UID) +
			"/" +
			labels["tideproject.k8s/project-uid"] +
			"/" +
			string(controller.UID) +
			"/" +
			dispatch
		if dispatch == "" || ack != expected {
			return errors.New("financial acknowledgement identity invalid")
		}
	}
	job.Labels = labels
	job.Annotations = annotations
	safe := batch.JobStatus{Active: job.Status.Active,
		Succeeded:      job.Status.Succeeded,
		Failed:         job.Status.Failed,
		StartTime:      job.Status.StartTime,
		CompletionTime: job.Status.CompletionTime}
	for _, c := range job.Status.Conditions {
		safe.Conditions = append(safe.Conditions,
			batch.JobCondition{Type: c.Type,
				Status:             c.Status,
				LastProbeTime:      c.LastProbeTime,
				LastTransitionTime: c.LastTransitionTime})
	}
	job.Status = safe
	return nil
}
