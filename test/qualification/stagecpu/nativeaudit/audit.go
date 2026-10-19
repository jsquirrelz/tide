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
	"github.com/jsquirrelz/tide/internal/stage"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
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

type SourceBinding struct {
	ApplicationSource string            `json:"applicationSource"`
	ManagerImage      string            `json:"managerImage"`
	Files             map[string]string `json:"files"`
}

func ExpectedSourceBinding() SourceBinding {
	return SourceBinding{ApplicationSource: "5b972c981429de8b5cb904f9347d212550d7b624", ManagerImage: "docker.io/library/tide-candidate-manager@sha256:8b2a46ccb019cccb7521cfd367c2be26582c99987f9ad2761055d6955ba72a09", Files: map[string]string{"internal/controller/stage_task_preparation.go": "f6ccf9e2940b291692cd80465ebef63ed33879851e12a39480a6a11ec26b498e", "internal/stage/task_input.go": "0e30bc637c3ed6a473979eb507c069d6f7fdbef1de641dd857354dee4ceee1f5", "internal/stage/task_prerequisites.go": "29985766f41c1c992fc2bb40b57d768c758f77f42b8b9391d0c5e0235194e0eb", "internal/stage/task_intent.go": "00f67cdaadf0c5cbcfcee172df7f5f3ea5f046457aad33a122f2d2b5533ec034", "internal/stage/task_input_artifact.go": "2be1287ee3160e135af5e417a7c9d37f8c20a7069a30a584de0cfbd651718136", "internal/stage/task_acceptance_artifact.go": "91ce571c758fbc2d60af7d34603a111196b967c90369ca558b983ced5563c9f0", "internal/stage/stage_acceptance_artifact.go": "7c799058b2a645d9da511eb34412ee97f3c85cb6a7e4685f7dbcc267e497be83"}}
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
// Job/Pod specs, annotations and labels are discarded before serialization.
func Capture(ctx context.Context, h HTTPDoer, server, namespace, project string) (Snapshot, error) {
	var s Snapshot
	if namespace == "" || project == "" {
		return s, errors.New("capture requires exact namespace and Project")
	}
	paths := []string{"/apis/tideproject.k8s/v1alpha3/namespaces/" + url.PathEscape(namespace) + "/projects", "/apis/tideproject.k8s/v1alpha3/namespaces/" + url.PathEscape(namespace) + "/stages", "/apis/tideproject.k8s/v1alpha3/namespaces/" + url.PathEscape(namespace) + "/tasks", "/apis/batch/v1/namespaces/" + url.PathEscape(namespace) + "/jobs", "/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods"}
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
		if json.Unmarshal(b, &list) != nil || list.Metadata.ResourceVersion == "" || list.Metadata.Continue != "" || len(list.Items) > 4096 {
			return Snapshot{}, errors.New("capture is incomplete or unversioned")
		}
		if i > 0 && list.Metadata.ResourceVersion != requested {
			return Snapshot{}, errors.New("Exact collection cut mismatch")
		}
		if _, err := http.ParseTime(response.Header.Get("Date")); err != nil {
			return Snapshot{}, errors.New("capture server Date missing")
		}
		projections := []any{}
		for _, item := range list.Items {
			switch i {
			case 0:
				var v tide.Project
				if json.Unmarshal(item, &v) != nil || v.Name != project || v.Namespace != namespace || v.UID == "" {
					return Snapshot{}, errors.New("Project identity mismatch")
				}
				s.Project = &v
				projections = append(projections, v)
			case 1:
				var v tide.Stage
				if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
					return Snapshot{}, errors.New("Stage capture invalid")
				}
				s.Stages = append(s.Stages, v)
				projections = append(projections, v)
			case 2:
				var v tide.Task
				if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
					return Snapshot{}, errors.New("Task capture invalid")
				}
				s.Tasks = append(s.Tasks, v)
				projections = append(projections, v)
			case 3:
				var v batch.Job
				if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
					return Snapshot{}, errors.New("Job capture invalid")
				}
				v.Spec = batch.JobSpec{}
				v.Annotations = nil
				v.Labels = nil
				v.ManagedFields = nil
				s.Jobs = append(s.Jobs, v)
				projections = append(projections, v)
			case 4:
				var v core.Pod
				if json.Unmarshal(item, &v) != nil || v.Namespace != namespace {
					return Snapshot{}, errors.New("Pod capture invalid")
				}
				v.Spec = core.PodSpec{}
				v.Annotations = nil
				v.Labels = nil
				v.ManagedFields = nil
				safe := core.PodStatus{Phase: v.Status.Phase}
				for _, c := range v.Status.ContainerStatuses {
					projected := core.ContainerStatus{Name: c.Name}
					if c.State.Terminated != nil {
						t := c.State.Terminated
						projected.State.Terminated = &core.ContainerStateTerminated{StartedAt: t.StartedAt, FinishedAt: t.FinishedAt, ExitCode: t.ExitCode}
					}
					safe.ContainerStatuses = append(safe.ContainerStatuses, projected)
				}
				v.Status = safe
				s.Pods = append(s.Pods, v)
				projections = append(projections, v)
			}
		}
		if i == 0 {
			if len(list.Items) != 1 {
				return Snapshot{}, errors.New("exact Project missing")
			}
			s.ListVersion = list.Metadata.ResourceVersion
		}
		projected, _ := json.Marshal(projections)
		s.Cuts = append(s.Cuts, Cut{Resource: []string{"projects", "stages", "tasks", "jobs", "pods"}[i], RequestedVersion: requested, Version: list.Metadata.ResourceVersion, ServerDate: response.Header.Get("Date"), ProjectionSHA256: fmt.Sprintf("%x", sha256.Sum256(projected))})
	}
	return s, nil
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
}

// Reader exposes only Get/List. It never creates a mutable client or authority.
type Reader struct{ Snapshot Snapshot }

func (r Reader) Get(_ context.Context, key client.ObjectKey, out client.Object, _ ...client.GetOption) error {
	var source client.Object
	switch out.(type) {
	case *tide.Project:
		if r.Snapshot.Project != nil && key == client.ObjectKeyFromObject(r.Snapshot.Project) {
			source = r.Snapshot.Project
		}
	case *tide.Stage:
		for i := range r.Snapshot.Stages {
			v := &r.Snapshot.Stages[i]
			if key == client.ObjectKeyFromObject(v) {
				source = v
				break
			}
		}
	case *tide.Task:
		for i := range r.Snapshot.Tasks {
			v := &r.Snapshot.Tasks[i]
			if key == client.ObjectKeyFromObject(v) {
				source = v
				break
			}
		}
	default:
		return errors.New("snapshot Get type not allowed")
	}
	if source == nil {
		return apierrors.NewNotFound(schema.GroupResource{Group: tide.GroupVersion.Group, Resource: "snapshot"}, key.Name)
	}
	b, err := json.Marshal(source)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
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
	switch v := out.(type) {
	case *tide.StageList:
		if start > len(r.Snapshot.Stages) {
			return errors.New("invalid snapshot continuation")
		}
		end := len(r.Snapshot.Stages)
		if o.Limit > 0 && int64(end-start) > o.Limit {
			end = start + int(o.Limit)
		}
		v.Items = append([]tide.Stage(nil), r.Snapshot.Stages[start:end]...)
		v.ResourceVersion = r.Snapshot.ListVersion
		if end < len(r.Snapshot.Stages) {
			v.Continue = strconv.Itoa(end)
		}
	case *tide.TaskList:
		if start > len(r.Snapshot.Tasks) {
			return errors.New("invalid snapshot continuation")
		}
		end := len(r.Snapshot.Tasks)
		if o.Limit > 0 && int64(end-start) > o.Limit {
			end = start + int(o.Limit)
		}
		v.Items = append([]tide.Task(nil), r.Snapshot.Tasks[start:end]...)
		v.ResourceVersion = r.Snapshot.ListVersion
		if end < len(r.Snapshot.Tasks) {
			v.Continue = strconv.Itoa(end)
		}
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
	executors := []Role{}
	joins := 0
	seenPods := map[string]bool{}
	for _, r := range roles {
		if r.Kind != "executor" {
			continue
		}
		if r.OwnerUID == "" || r.ID == "" || r.JobUID == "" || r.PodUID == "" || seenPods[r.PodUID] || r.Started <= 0 || r.Finished <= r.Started || math.IsNaN(r.Started) || math.IsNaN(r.Finished) || math.IsInf(r.Started, 0) || math.IsInf(r.Finished, 0) {
			return errors.New("executor lacks unique original Pod interval")
		}
		seenPods[r.PodUID] = true
		if len(r.Prerequisites) > 0 {
			joins++
			for _, p := range r.Prerequisites {
				if p.OwnerUID == "" || p.ExecutionID == "" || p.Acceptance.Commit == "" || p.IntegratedCommit == "" || r.Requested <= 0 || r.Reserved < r.Requested || r.Dispatched < r.Reserved || r.Started < r.Dispatched {
					return errors.New("join preceded exact accepted prerequisites")
				}
			}
		} else {
			executors = append(executors, r)
		}
	}
	overlap := false
	for i, a := range executors {
		for _, b := range executors[i+1:] {
			if a.OwnerUID != b.OwnerUID && math.Min(a.Finished, b.Finished) > math.Max(a.Started, b.Started) {
				overlap = true
			}
		}
	}
	if !overlap || joins == 0 {
		return errors.New("independent Pod overlap or accepted dependent join missing")
	}
	return nil
}

// Audit never emits native input/envelope contents. Missing evidence fails closed.
func Audit(ctx context.Context, repo *gogit.Repository, s Snapshot) Result {
	r := Result{RoleCounts: map[string]int{}, Errors: []string{}, PublicationOrdering: "canonical-source-bound exact immutable prerequisite causal evidence"}
	fail := func(domain string, err error) { r.Errors = append(r.Errors, domain+": "+err.Error()) }
	if repo == nil || s.Project == nil || s.ListVersion == "" || len(s.Stages) > 4096 || len(s.Tasks) > 4096 || len(s.Jobs) > 4096 || len(s.Pods) > 4096 || len(s.Roles) > 4096 {
		fail("input", errors.New("missing or excessive bounded evidence"))
		return r
	}
	reader := Reader{s}
	project := s.Project
	scope := tide.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	authority := true
	if _, err := stage.ObserveAcceptedProject(ctx, reader, repo, project); err != nil {
		authority = false
		fail("authority Project", err)
	}
	for i := range s.Stages {
		if _, _, err := stage.VerifyAcceptedStage(ctx, reader, repo, &s.Stages[i]); err != nil {
			authority = false
			fail("authority Stage", err)
		}
	}
	for i := range s.Tasks {
		if _, _, err := stage.ObserveAcceptedTask(ctx, reader, repo, &s.Tasks[i]); err != nil {
			authority = false
			fail("authority Task", err)
		}
	}
	r.Authority = authority
	history := true
	finance := true
	actual := map[string]tide.StagePlannerExecution{}
	kinds := map[string]string{}
	owners := map[string]string{}
	ownerNames := map[string]tide.ScopeRef{}
	add := func(kind, owner string, e tide.StagePlannerExecution) {
		key := owner + "/" + e.ID
		if _, ok := actual[key]; ok {
			history = false
			fail("history", errors.New("duplicate native attempt"))
			return
		}
		actual[key] = e
		kinds[key] = kind
		owners[key] = owner
		r.RoleCounts[kind]++
		if e.State == "Unknown" || !e.Settled || e.SettledCostCents == nil || e.Output == nil || e.JobUID == "" || e.FinishedAt == nil || e.DispatchStartedAt == nil || e.Reservation == nil {
			history = false
			finance = false
			fail("history", errors.New("native role lacks terminal original work or exact acknowledgement"))
			return
		}
		if *e.SettledCostCents < 0 || *e.SettledCostCents > math.MaxInt64-r.CostCents {
			finance = false
			fail("finance", errors.New("invalid aggregate charge"))
			return
		}
		r.CostCents += *e.SettledCostCents
	}
	taskInv, err := stage.ReadTaskSettlementInventory(ctx, repo, project.Namespace, scope, 4096)
	if err != nil {
		history = false
		fail("history executor", err)
	} else {
		for _, v := range taskInv.Settlements() {
			b, _ := json.Marshal(v.Execution)
			var e tide.StagePlannerExecution
			_ = json.Unmarshal(b, &e)
			ownerNames[v.Task.UID] = v.Task
			add("executor", v.Task.UID, e)
		}
	}
	checkInv, err := stage.ReadTaskCheckSettlementInventory(ctx, repo, project.Namespace, scope, 4096)
	if err != nil {
		history = false
		fail("history taskcheck", err)
	} else {
		for _, v := range checkInv.Settlements() {
			b, _ := json.Marshal(v.Execution)
			var e tide.StagePlannerExecution
			_ = json.Unmarshal(b, &e)
			ownerNames[v.Task.UID] = v.Task
			add("taskcheck", v.Task.UID, e)
		}
	}
	outcomeInv, err := stage.ReadOutcomeSettlementInventory(ctx, repo, project.Namespace, scope, 4096)
	if err != nil {
		history = false
		fail("history outcome", err)
	} else {
		for _, v := range outcomeInv.Settlements() {
			ownerNames[v.Stage.UID] = v.Stage
			add("outcome", v.Stage.UID, v.Execution.StagePlannerExecution)
		}
	}
	// The canonical package has no planner inventory export. Bound the complete
	// captured reference catalog, then delegate validation to ReadPlannerSettlement.
	refs, err := repo.References()
	catalog := map[string]string{}
	if err != nil {
		history = false
		fail("catalog", err)
	} else {
		err = refs.ForEach(func(ref *plumbing.Reference) error {
			if len(catalog) >= 16384 {
				return errors.New("reference inventory exceeds canonical scan bound")
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			catalog[ref.Name().String()] = ref.Hash().String()
			if !strings.HasPrefix(ref.Name().String(), "refs/tide/stage-planner-settlements/") {
				return nil
			}
			commit, err := repo.CommitObject(ref.Hash())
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
			_, v, err := stage.ReadPlannerSettlement(ctx, repo, project.Namespace, scope, identity.Stage, identity.Execution.ID)
			if err != nil {
				return err
			}
			ownerNames[v.Stage.UID] = v.Stage
			add("planner", v.Stage.UID, v.Execution)
			return nil
		})
		refs.Close()
		if err != nil {
			history = false
			fail("catalog", err)
		}
	}
	if !reflect.DeepEqual(catalog, s.Catalog) {
		history = false
		fail("catalog", errors.New("captured full reference catalog differs"))
	}
	// Every retained intent must have an acknowledged terminal receipt, even if
	// its API slot or owner was subsequently deleted. This catches missing tails.
	inputCommits := map[string]bool{}
	outputRefs := map[string]string{}
	for key, e := range actual {
		inputCommits[e.Input.Commit] = true
		namespaces := map[string]string{"planner": "stage-outputs", "executor": "task-outputs", "taskcheck": "task-check-outputs", "outcome": "stage-outcome-outputs"}
		if e.Output != nil {
			name := fmt.Sprintf("refs/tide/%s/%x/%x", namespaces[kinds[key]], sha256.Sum256([]byte(owners[key])), sha256.Sum256([]byte(e.ID)))
			outputRefs[name] = e.Output.Commit
			if catalog[name] != e.Output.Commit {
				history = false
				finance = false
				fail("history", errors.New("acknowledged output retention reference missing"))
			}
		}
		prefixes := map[string]string{"planner": "stage-inputs", "executor": "task-inputs", "taskcheck": "task-check-inputs", "outcome": "stage-outcome-inputs"}
		suffix := e.Input.Commit
		if kinds[key] == "taskcheck" || kinds[key] == "outcome" {
			suffix = e.Input.SHA256
		}
		name := fmt.Sprintf("refs/tide/%s/%x/%s", prefixes[kinds[key]], sha256.Sum256([]byte(owners[key])), suffix)
		if catalog[name] != e.Input.Commit {
			history = false
			fail("history", errors.New("original immutable intent retention reference missing"))
		}
	}
	for name, hash := range catalog {
		if strings.HasPrefix(name, "refs/tide/stage-outputs/") || strings.HasPrefix(name, "refs/tide/task-outputs/") || strings.HasPrefix(name, "refs/tide/task-check-outputs/") || strings.HasPrefix(name, "refs/tide/stage-outcome-outputs/") {
			if outputRefs[name] != hash {
				history = false
				finance = false
				fail("history", errors.New("published native output lacks exact terminal acknowledgement"))
			}
		}
		if strings.HasPrefix(name, "refs/tide/stage-inputs/") || strings.HasPrefix(name, "refs/tide/task-inputs/") || strings.HasPrefix(name, "refs/tide/task-check-inputs/") || strings.HasPrefix(name, "refs/tide/stage-outcome-inputs/") {
			if !inputCommits[hash] {
				history = false
				fail("history", errors.New("native intent lacks terminal acknowledged role"))
			}
		}
	}
	checkSlot := func(owner string, value any) {
		b, err := json.Marshal(value)
		if err != nil {
			history = false
			return
		}
		if string(b) == "null" {
			return
		}
		var e tide.StagePlannerExecution
		if json.Unmarshal(b, &e) != nil {
			history = false
			return
		}
		if original, ok := actual[owner+"/"+e.ID]; !ok || !reflect.DeepEqual(original, e) {
			history = false
			fail("history", errors.New("current API slot differs from complete native archive"))
		}
	}
	for _, v := range s.Stages {
		checkSlot(string(v.UID), v.Status.PlannerExecution)
		checkSlot(string(v.UID), v.Status.VerificationExecution)
	}
	for _, v := range s.Tasks {
		checkSlot(string(v.UID), v.Status.StageExecution)
		checkSlot(string(v.UID), v.Status.StageCheckExecution)
	}
	for kind, minimum := range map[string]int{"planner": 4, "executor": 3, "taskcheck": 3, "outcome": 4} {
		if r.RoleCounts[kind] < minimum {
			history = false
			fail("history", fmt.Errorf("%s coverage %d below %d", kind, r.RoleCounts[kind], minimum))
		}
	}
	costs, err := stage.ReadTaskAcknowledgedCosts(ctx, reader, repo, project, 4096)
	if err == nil {
		err = costs.VerifyCoverage()
	}
	if err != nil {
		finance = false
		fail("finance Task coverage", err)
	}
	if project.Status.Budget.PendingUsage != nil || project.Status.Budget.UnknownCostDispatches != 0 || project.Status.Budget.CostSpentCents != r.CostCents {
		finance = false
		fail("finance", errors.New("Project pending/Unknown/total differs from full native charges"))
	}
	// Numeric usage is independently reconciled from each canonical output.
	for key, e := range actual {
		owner := ownerNames[owners[key]]
		for _, v := range s.Stages {
			if string(v.UID) == owner.UID {
				owner.Name = v.Name
			}
		}
		for _, v := range s.Tasks {
			if string(v.UID) == owner.UID {
				owner.Kind = "Task"
				owner.Name = v.Name
			}
		}
		if owner.Name == "" {
			history = false
			fail("history", errors.New("historical owner name witness missing"))
			continue
		}
		if e.Output == nil {
			continue
		}
		commit, err := repo.CommitObject(plumbing.NewHash(e.Output.Commit))
		if err != nil {
			finance = false
			continue
		}
		file, err := commit.File(e.Output.Path)
		if err != nil || file.Size > 16<<20 {
			finance = false
			continue
		}
		stream, err := file.Reader()
		if err != nil {
			finance = false
			continue
		}
		b, readErr := io.ReadAll(io.LimitReader(stream, 16<<20+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil {
			finance = false
			continue
		}
		if err := requireUsageNumbers(b); err != nil {
			finance = false
			fail("finance", err)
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
		if json.Unmarshal(b, &out) != nil || out.Usage.CostUnknown || e.SettledCostCents == nil || out.Usage.EstimatedCostCents != *e.SettledCostCents || out.Usage.InputTokens < 0 || out.Usage.OutputTokens < 0 || out.Usage.InputTokens > math.MaxInt64-r.Tokens || out.Usage.OutputTokens > math.MaxInt64-r.Tokens-out.Usage.InputTokens {
			finance = false
			fail("finance", errors.New("native usage differs from acknowledged charge"))
			continue
		}
		r.Tokens += out.Usage.InputTokens + out.Usage.OutputTokens
	}
	if project.Status.Budget.TokensSpent != r.Tokens {
		finance = false
		fail("finance", errors.New("Project token total differs from all native usage"))
	}
	temporal := reflect.DeepEqual(s.CausalSource, ExpectedSourceBinding())
	if !temporal {
		fail("temporal", errors.New("pinned canonical application source/image ordering contract differs"))
	}
	seen := map[string]bool{}
	for _, v := range s.Roles {
		key := v.OwnerUID + "/" + v.ID
		e, ok := actual[key]
		if !ok || seen[key] || kinds[key] != v.Kind || e.JobUID != v.JobUID || e.DispatchStartedAt == nil || e.Reservation == nil || v.Requested != float64(e.RequestedAt.UnixNano())/1e9 || v.Reserved != float64(e.Reservation.ReservedAt.UnixNano())/1e9 || v.Dispatched != float64(e.DispatchStartedAt.UnixNano())/1e9 {
			temporal = false
			fail("temporal", errors.New("chronology differs from native original intent"))
			continue
		}
		seen[key] = true
		jobs := 0
		for _, j := range s.Jobs {
			if string(j.UID) == v.JobUID && j.Name == e.JobName && j.Namespace == project.Namespace {
				jobs++
			}
		}
		pods := 0
		for _, p := range s.Pods {
			if string(p.UID) != v.PodUID || p.Namespace != project.Namespace {
				continue
			}
			owned := false
			for _, o := range p.OwnerReferences {
				if o.Kind == "Job" && string(o.UID) == v.JobUID {
					owned = true
				}
			}
			for _, c := range p.Status.ContainerStatuses {
				if owned && c.State.Terminated != nil && v.Started == float64(c.State.Terminated.StartedAt.UnixNano())/1e9 && v.Finished == float64(c.State.Terminated.FinishedAt.UnixNano())/1e9 {
					pods++
				}
			}
		}
		if jobs != 1 || pods != 1 {
			temporal = false
			fail("temporal", errors.New("exact original Job and terminated Pod interval missing"))
		}
		if v.Kind == "executor" {
			input, err := stage.ReadTaskInputArtifact(ctx, repo, ownerNames[v.OwnerUID], e.Input)
			if err != nil || input == nil || len(input.Prerequisites) != len(v.Prerequisites) {
				temporal = false
				fail("temporal", errors.New("join prerequisite coverage differs from immutable input"))
			} else {
				for _, native := range input.Prerequisites {
					matched := false
					expectedID := native.Acceptance.ExecutionID
					if native.Prerequisite.Target.Kind == "Task" {
						ref, accepted, readErr := stage.ReadTaskAcceptance(ctx, repo, project.Namespace, scope, native.Prerequisite.Target, native.Acceptance.ExecutionID)
						if readErr != nil || ref == nil || *ref != native.Acceptance {
							temporal = false
							fail("temporal", errors.New("join exact acceptance record unavailable"))
						} else {
							expectedID = accepted.Verification.ID
							if accepted.Integration.IntegratedCommit != native.IntegratedCommit {
								temporal = false
								fail("temporal", errors.New("prerequisite integrated commit differs"))
							}
						}
					} else if native.Prerequisite.Target.Kind == "Stage" {
						ref, accepted, readErr := stage.ReadStageAcceptance(ctx, repo, project.Namespace, scope, native.Prerequisite.Target, native.Acceptance.ExecutionID)
						if readErr != nil || ref == nil || *ref != native.Acceptance || accepted.CheckedCommit != native.IntegratedCommit {
							temporal = false
							fail("temporal", errors.New("exact Stage prerequisite acceptance differs"))
						}
					} else {
						temporal = false
						fail("temporal", errors.New("unsupported prerequisite kind"))
					}
					for _, p := range v.Prerequisites {
						if p.OwnerUID == native.Prerequisite.Target.UID && p.ExecutionID == expectedID && p.Acceptance == native.Acceptance && p.IntegratedCommit == native.IntegratedCommit {
							matched = true
						}
					}
					if !matched {
						temporal = false
						fail("temporal", errors.New("join lost exact native prerequisite identity"))
					}
				}
			}
		}
		// The controller reads and fences exact accepted prerequisites before it
		// samples RequestedAt and publishes TaskIntent. Immutable input binding
		// proves that causal order under the pinned application source contract.
		// FinishedAt is only a necessary lower bound, never publication time.
		for _, p := range v.Prerequisites {
			matched := false
			for key, e := range actual {
				if owners[key] == p.OwnerUID && e.ID == p.ExecutionID && e.FinishedAt != nil && v.Requested >= float64(e.FinishedAt.UnixNano())/1e9 {
					matched = true
				}
			}
			if !matched {
				temporal = false
				fail("temporal", errors.New("join intent precedes prerequisite terminal lower bound or identity is absent"))
			}
		}
	}
	if len(seen) != len(actual) {
		temporal = false
		fail("temporal", errors.New("chronology lacks every actual historical role"))
	}
	if err := CheckTemporal(s.Roles); err != nil {
		temporal = false
		fail("temporal", err)
	}
	r.History = history
	r.Finance = finance
	r.Temporal = temporal
	r.Pass = r.Authority && r.History && r.Finance && r.Temporal && len(r.Errors) == 0
	sort.Strings(r.Errors)
	return r
}

func requireUsageNumbers(b []byte) error {
	var out struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if json.Unmarshal(b, &out) != nil || out.Usage == nil {
		return errors.New("explicit usage object missing")
	}
	for _, key := range []string{"inputTokens", "outputTokens", "estimatedCostCents", "iterations", "cacheReadTokens", "cacheCreationTokens"} {
		value, ok := out.Usage[key]
		var number int64
		if !ok || string(value) == "null" || json.Unmarshal(value, &number) != nil || number < 0 {
			return errors.New("explicit canonical numeric usage missing or invalid")
		}
	}
	return nil
}
