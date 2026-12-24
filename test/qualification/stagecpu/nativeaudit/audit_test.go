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

package nativeaudit

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestMissingEvidenceCannotPass(t *testing.T) {
	r := Audit(context.Background(), nil, Snapshot{})
	if r.Pass || len(r.Errors) == 0 {
		t.Fatal("absent authoritative evidence passed", r)
	}
}

func TestTemporalRequiresOriginalPodOverlapAndJoin(t *testing.T) {
	good := []Role{{Kind: "executor", OwnerUID: "a", ID: "a1", JobUID: "ja", PodUID: "pa", Started: 10, Finished: 30}, {Kind: "executor", OwnerUID: "b", ID: "b1", JobUID: "jb", PodUID: "pb", Started: 20, Finished: 40}, {Kind: "executor", OwnerUID: "join", ID: "j1", JobUID: "jj", PodUID: "pj", Started: 60, Finished: 70, Requested: 51, Reserved: 52, Dispatched: 53, Prerequisites: []Prerequisite{{OwnerUID: "a", ExecutionID: "check-a", Acceptance: tide.StageArtifactRef{Commit: "exact-a"}, IntegratedCommit: "base-a"}, {OwnerUID: "b", ExecutionID: "check-b", Acceptance: tide.StageArtifactRef{Commit: "exact-b"}, IntegratedCommit: "base-b"}}}}
	if err := CheckTemporal(good); err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"missing pod", "zero overlap", "early join", "same pod", "missing prerequisite identity", "one-sided join", "unrelated overlap"} {
		t.Run(fault, func(t *testing.T) {
			roles := append([]Role(nil), good...)
			switch fault {
			case "missing pod":
				roles[0].PodUID = ""
			case "zero overlap":
				roles[1].Started = 31
			case "early join":
				roles[2].Requested = 0
			case "same pod":
				roles[1].PodUID = roles[0].PodUID
			case "missing prerequisite identity":
				roles[2].Prerequisites = []Prerequisite{{}}
			case "one-sided join":
				roles[2].Prerequisites = roles[2].Prerequisites[:1]
			case "unrelated overlap":
				roles[1].Started = 31
				roles = append(roles, Role{Kind: "executor", OwnerUID: "other", ID: "other", JobUID: "jo", PodUID: "po", Started: 12, Finished: 32})
			}
			if CheckTemporal(roles) == nil {
				t.Fatal("fault passed")
			}
		})
	}
}

func TestTemporalRejectsSidecarOnlyInterval(t *testing.T) {
	s := fixtureSnapshot(t)
	for _, role := range s.Roles {
		if role.Kind != "executor" {
			continue
		}
		for i := range s.Pods {
			p := &s.Pods[i]
			if string(p.UID) == role.PodUID {
				p.Status.ContainerStatuses[0].Name = "sidecar"
			}
		}
		a := auditState{project: s.Project, snapshot: s, temporal: true}
		for _, task := range s.Tasks {
			if string(task.UID) == role.OwnerUID {
				a.checkOriginalJobAndPod(role, tide.StagePlannerExecution{JobName: task.Status.StageExecution.JobName})
				if a.temporal {
					t.Fatal("sidecar supplied the executor interval")
				}
				return
			}
		}
	}
	t.Fatal("executor fixture missing")
}

func TestTemporalRequiresSealedDepthAndExactBranchReceipts(t *testing.T) {
	ref := func(uid string) tide.StageArtifactRef {
		return tide.StageArtifactRef{SourceUID: uid, ExecutionID: uid + "-execution", Commit: uid + "-commit"}
	}
	path := func(key string, parents ...string) acceptedPath {
		p := acceptedPath{childKey: key, receipts: []tide.StageArtifactRef{ref(key)}}
		for _, parent := range parents {
			p.receipts = append(p.receipts, ref(parent))
		}
		return p
	}
	role := func(uid string, start float64) Role {
		return Role{Kind: "executor", OwnerUID: uid, ID: ref(uid).ExecutionID,
			JobUID: uid + "-job", PodUID: uid + "-pod", Started: start, Finished: start + 10,
			Requested: start - 3, Reserved: start - 2, Dispatched: start - 1}
	}
	dep := func(uid string) Prerequisite {
		return Prerequisite{OwnerUID: uid, ExecutionID: ref(uid).ExecutionID, Acceptance: ref(uid), IntegratedCommit: "base"}
	}
	paths := map[string]acceptedPath{"first": path("first", "root", "left"),
		"third":  path("third", "root", "right", "inner", "leaf"),
		"second": path("second", "root", "join")}
	roles := []Role{role("first", 10), role("third", 12), role("second", 40)}
	roles[2].Prerequisites = []Prerequisite{dep("left"), dep("right")}
	if err := checkTemporal(roles, paths, true); err != nil {
		t.Fatal(err)
	}
	roles[2].Prerequisites[1].Acceptance.Commit = "stale"
	if checkTemporal(roles, paths, true) == nil {
		t.Fatal("stale branch receipt passed")
	}
	roles[2].Prerequisites = []Prerequisite{dep("root")}
	if checkTemporal(roles, paths, true) == nil {
		t.Fatal("shared root substituted for the two branch dependencies")
	}
	paths["third"] = path("third", "root", "left")
	roles[2].Prerequisites = []Prerequisite{dep("left")}
	if err := checkTemporal(roles, paths, false); err != nil {
		t.Fatal("shared accepted Stage did not cover both Tasks", err)
	}
	if checkTemporal(roles, paths, true) == nil {
		t.Fatal("same-depth overlap qualified a different-depth run")
	}
}

// auditDeadline bounds one audit of the full fixture, which the parallel
// fault cases run side by side on a loaded host.
const auditDeadline = 2 * time.Minute

func fixture(t *testing.T) (*gogit.Repository, Snapshot) {
	t.Helper()
	return fixtureRepo(t), fixtureSnapshot(t)
}

func fixtureRepo(t *testing.T) *gogit.Repository {
	t.Helper()
	dir := t.TempDir()
	f, err := os.Open("../testdata/full-positive/repo.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	archive := tar.NewReader(gz)
	for {
		h, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsLocal(h.Name) || h.Size > 16<<20 {
			t.Fatal("unsafe fixture")
		}
		path := filepath.Join(dir, h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			b, err := io.ReadAll(io.LimitReader(archive, 16<<20+1))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, b, 0600); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("unsafe fixture type")
		}
	}
	repo, err := gogit.PlainOpen(filepath.Join(dir, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func fixtureSnapshot(t *testing.T) Snapshot {
	t.Helper()
	b, err := os.ReadFile("../testdata/full-positive/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := DecodeSnapshot(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotReaderIsolatesEvidenceAndReplacesPriorResults(t *testing.T) {
	s := fixtureSnapshot(t)
	reader := Reader{s}
	ctx := context.Background()
	scope, task := &s.Stages[0], &s.Tasks[0]
	scope.Annotations = map[string]string{"source": "sealed"}
	task.Labels = map[string]string{"source": "sealed"}
	for _, item := range []client.Object{s.Project, scope, task} {
		dst := item.DeepCopyObject().(client.Object)
		dst.SetAnnotations(map[string]string{"stale": "older cut"})
		if err := reader.Get(ctx, client.ObjectKeyFromObject(item), dst); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(item, dst) {
			t.Errorf("%T retained fields from an earlier read", dst)
		}
	}

	ns := client.InNamespace(s.Project.Namespace)
	var stages tide.StageList
	var tasks tide.TaskList
	if err := reader.List(ctx, &stages, ns, client.Limit(1)); err != nil {
		t.Fatal(err)
	}
	if err := reader.List(ctx, &tasks, ns, client.Limit(1)); err != nil {
		t.Fatal(err)
	}
	if stages.Continue != "1" || tasks.Continue != "1" {
		t.Fatal("expected paginated lists")
	}
	stages.Items[0].Annotations["source"] = "changed"
	tasks.Items[0].Labels["source"] = "changed"
	if scope.Annotations["source"] != "sealed" || task.Labels["source"] != "sealed" {
		t.Error("list caller mutated the original evidence")
	}
	if err := reader.List(ctx, &stages, ns, client.Continue(stages.Continue)); err != nil {
		t.Fatal(err)
	}
	if err := reader.List(ctx, &tasks, ns, client.Continue(tasks.Continue)); err != nil {
		t.Fatal(err)
	}
	if stages.Continue != "" || tasks.Continue != "" || stages.ResourceVersion != s.ListVersion ||
		tasks.ResourceVersion != s.ListVersion || len(stages.Items) != len(s.Stages)-1 || len(tasks.Items) != len(s.Tasks)-1 {
		t.Error("last page retained an earlier continuation or lost its exact cut")
	}
}

type auditFilesystem struct {
	billy.Filesystem
	catalogs int
}

func (f *auditFilesystem) ReadDir(path string) ([]os.FileInfo, error) {
	if filepath.Clean(path) == "refs" {
		f.catalogs++
	}
	return f.Filesystem.ReadDir(path)
}

func TestFullNativeAcceptedPositive(t *testing.T) {
	t.Parallel()
	repo, s := fixture(t)
	fs := &auditFilesystem{Filesystem: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
	repo.Storer = filesystem.NewStorage(fs, cache.NewObjectLRU(0))
	ctx, cancel := context.WithTimeout(context.Background(), auditDeadline)
	defer cancel()
	r := Audit(ctx, repo, s)
	t.Logf("complete reference catalog walks: %d", fs.catalogs)
	if !r.Pass || !r.TerminalDisposition {
		t.Fatalf("genuine accepted full evidence failed: %+v", r)
	}
	// The outer audit and Project acceptance each read and revalidate once.
	if fs.catalogs != 4 {
		t.Fatalf("expected independent Project and archive reference checks, got %d walks", fs.catalogs)
	}
	if r.CostCents != 152 || r.Tokens != 28 || r.RoleCounts["planner"] != 4 || r.RoleCounts["executor"] != 3 || r.RoleCounts["taskcheck"] != 3 || r.RoleCounts["outcome"] != 4 {
		t.Fatal("full accounting/count mismatch", r)
	}
}

func TestTerminalDispositionDoesNotRequireAcceptancePass(t *testing.T) {
	t.Parallel()
	repo, s := fixture(t)
	rootUID := ""
	for _, v := range s.Stages {
		if v.Spec.ParentRef.Kind == "Project" {
			rootUID = string(v.UID)
		}
	}
	prefix := fmt.Sprintf("refs/tide/stage-acceptances/%x/", sha256.Sum256([]byte(rootUID)))
	removed := 0
	for name := range s.Catalog {
		if strings.HasPrefix(name, prefix) {
			if err := repo.Storer.RemoveReference(plumbing.ReferenceName(name)); err != nil {
				t.Fatal(err)
			}
			delete(s.Catalog, name)
			removed++
		}
	}
	if removed != 1 {
		t.Fatal("fixture lacks one original root acceptance", removed)
	}
	r := Audit(context.Background(), repo, s)
	if r.Pass || r.Authority || !r.History || !r.Finance || !r.TerminalDisposition {
		t.Fatalf("stopped canonical work incorrectly depends on acceptance success: %+v", r)
	}
}

func TestTerminalDispositionRejectsAdmissionGaps(t *testing.T) {
	s := fixtureSnapshot(t)
	v := s.Stages[0].DeepCopy()
	if !terminalStageSlots(v) {
		t.Fatal("full fixture lacks terminal Stage slots")
	}
	v.Status.VerificationExecution = nil
	if terminalStageSlots(v) {
		t.Fatal("planner-to-outcome admission gap became quiet")
	}
	v = s.Stages[0].DeepCopy()
	v.Status.PendingRevision = v.Status.AdmittedRevision
	if terminalStageSlots(v) {
		t.Fatal("pending revision became quiet")
	}
	if terminalSlot(nil) || terminalState("Requested", false, nil, nil) {
		t.Fatal("missing or queued original intent became quiet")
	}
	jobs := append([]batch.Job(nil), s.Jobs...)
	jobs[0] = *jobs[0].DeepCopy()
	jobs[0].Status.Conditions = nil
	if stoppedJobsAndPods(jobs, s.Pods) {
		t.Fatal("nonterminal Job became quiet")
	}
}
func TestFullNativeMaterialNegatives(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"deleted historical role", "forged accepted condition", "wrong loop", "wrong charge", "wrong count", "missing Pod", "zero overlap", "early join", "missing intent", "pending accounting", "missing acceptance", "changed acceptance", "stale acceptance identity", "changed integrated commit", "orphan output", "missing output", "unknown accounting", "wrong source contract"} {
		t.Run(fault, func(t *testing.T) {
			// Each fault audits its own copy of the fixture repository, so
			// the faults run in parallel and none sees another's edits.
			t.Parallel()
			repo, s := fixture(t)
			switch fault {
			case "deleted historical role", "missing intent":
				prefix := "refs/tide/task-settlements/"
				if fault == "missing intent" {
					prefix = "refs/tide/task-inputs/"
				}
				for name := range s.Catalog {
					if strings.HasPrefix(name, prefix) {
						if err := repo.Storer.RemoveReference(plumbing.ReferenceName(name)); err != nil {
							t.Fatal(err)
						}
						delete(s.Catalog, name)
						break
					}
				}
			case "forged accepted condition":
				for name := range s.Catalog {
					if strings.HasPrefix(name, "refs/tide/stage-acceptances/") {
						if err := repo.Storer.RemoveReference(plumbing.ReferenceName(name)); err != nil {
							t.Fatal(err)
						}
						delete(s.Catalog, name)
						break
					}
				}
			case "wrong loop":
				s.Roles[0].ID = "forged-attempt"
			case "wrong charge":
				s.Project.Status.Budget.CostSpentCents++
			case "wrong count":
				s.Roles = s.Roles[:len(s.Roles)-1]
			case "missing Pod":
				s.Pods = s.Pods[1:]
			case "zero overlap":
				for i := range s.Roles {
					if s.Roles[i].Kind == "executor" && s.Roles[i].OwnerUID == "cpu-task-third" {
						s.Roles[i].Started = 1200
						s.Roles[i].Finished = 1299
					}
				}
			case "early join":
				for i := range s.Roles {
					if len(s.Roles[i].Prerequisites) > 0 {
						s.Roles[i].Requested = 100
					}
				}
			case "wrong source contract":
				s.CausalSource.ApplicationSource = "unreviewed"
			case "unknown accounting":
				s.Project.Status.Budget.UnknownCostDispatches = 1
			case "orphan output", "missing output":
				for name, hash := range s.Catalog {
					if strings.HasPrefix(name, "refs/tide/task-outputs/") {
						if fault == "missing output" {
							if err := repo.Storer.RemoveReference(plumbing.ReferenceName(name)); err != nil {
								t.Fatal(err)
							}
							delete(s.Catalog, name)
						} else {
							name = name + "-orphan"
							if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName(name), plumbing.NewHash(hash))); err != nil {
								t.Fatal(err)
							}
							s.Catalog[name] = hash
						}
						break
					}
				}
			case "missing acceptance", "changed acceptance", "stale acceptance identity", "changed integrated commit":
				for i := range s.Roles {
					if len(s.Roles[i].Prerequisites) > 0 {
						p := &s.Roles[i].Prerequisites[0]
						switch fault {
						case "missing acceptance":
							p.Acceptance = tide.StageArtifactRef{}
						case "changed acceptance":
							p.Acceptance.Commit = strings.Repeat("a", 40)
						case "stale acceptance identity":
							p.ExecutionID = "old-execution"
						case "changed integrated commit":
							p.IntegratedCommit = strings.Repeat("a", 40)
						}
						break
					}
				}
			case "pending accounting":
				s.Project.Status.Budget.PendingUsage = &tide.PendingUsageSettlement{}
			}
			ctx, cancel := context.WithTimeout(context.Background(), auditDeadline)
			defer cancel()
			r := Audit(ctx, repo, s)
			if ctx.Err() != nil {
				t.Fatal("audit timeout cannot establish a negative control", ctx.Err())
			}
			if r.Pass {
				t.Fatal("material fault passed", fault)
			}
		})
	}
}

func TestExplicitNumericUsage(t *testing.T) {
	good := map[string]any{"inputTokens": int64(0), "outputTokens": int64(0), "estimatedCostCents": int64(0), "iterations": int64(0), "cacheReadTokens": int64(0), "cacheCreationTokens": int64(0)}
	check := func(u any) error { b, _ := json.Marshal(map[string]any{"usage": u}); return requireUsageNumbers(b) }
	if err := check(good); err != nil {
		t.Fatal(err)
	}
	for key := range good {
		for _, value := range []any{nil, "0", 0.5, -1} {
			bad := map[string]any{}
			maps.Copy(bad, good)
			bad[key] = value
			if check(bad) == nil {
				t.Fatalf("invalid numeric %s accepted", key)
			}
		}
		bad := map[string]any{}
		for k, v := range good {
			if k != key {
				bad[k] = v
			}
		}
		if check(bad) == nil {
			t.Fatalf("missing numeric %s accepted", key)
		}
	}
	if check(nil) == nil {
		t.Fatal("absent usage accepted")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestCapturePinsActualServerCutAndProjectsCredentials(t *testing.T) {
	for _, fault := range []string{"", "mismatch", "expired", "continue", "missing Date"} {
		t.Run(fault, func(t *testing.T) {
			calls := 0
			h := transportFunc(func(r *http.Request) (*http.Response, error) {
				i := calls
				calls++
				q := r.URL.Query()
				if i == 0 {
					if q.Get("fieldSelector") != "metadata.name=fixture" {
						t.Fatal("unscoped Project")
					}
				} else if q.Get("resourceVersion") != "700" || q.Get("resourceVersionMatch") != "Exact" {
					t.Fatal("unversioned read")
				}
				rv := "700"
				continuation := ""
				status := 200
				if fault == "mismatch" && i == 2 {
					rv = "701"
				}
				if fault == "expired" && i == 2 {
					status = 410
				}
				if fault == "continue" && i == 2 {
					continuation = "next"
				}
				item := map[string]any{"metadata": map[string]any{"name": "fixture", "namespace": "fresh", "uid": fmt.Sprintf("id%d", i), "annotations": map[string]string{"private": "SYNTHETIC_CREDENTIAL"}}, "spec": map[string]any{"containers": []any{map[string]any{"env": []any{map[string]string{"name": "SYNTHETIC", "value": "SYNTHETIC_CREDENTIAL"}}}}}}
				if i < 3 {
					delete(item, "spec")
					delete(item["metadata"].(map[string]any), "annotations")
				}
				if i == 4 {
					item["status"] = json.RawMessage(`{"phase":"Running","containerStatuses":[
						{"name":"subagent","state":{"running":{"startedAt":"2026-10-19T11:59:59Z"}},"containerID":"SYNTHETIC_CREDENTIAL"},
						{"name":"push","state":{"waiting":{"message":"SYNTHETIC_CREDENTIAL"}}}
					]}`)
				}
				b, _ := json.Marshal(map[string]any{"metadata": map[string]string{"resourceVersion": rv, "continue": continuation}, "items": []any{item}})
				header := http.Header{"Date": []string{"Mon, 19 Oct 2026 12:00:00 GMT"}}
				if fault == "missing Date" {
					header.Del("Date")
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
			})
			s, err := Capture(context.Background(), h, "https://synthetic.invalid", "fresh", "fixture")
			if fault != "" {
				if err == nil {
					t.Fatal("bad cut passed")
				}
				return
			}
			if err != nil || calls != 5 || len(s.Cuts) != 5 {
				t.Fatal("complete pinned capture failed", err, calls)
			}
			states := s.Pods[0].Status.ContainerStatuses
			if len(states) != 2 || states[0].State.Running == nil ||
				states[0].State.Running.StartedAt.UTC().Format(time.RFC3339) != "2026-10-19T11:59:59Z" ||
				states[1].State.Running != nil {
				t.Fatal("live executor start lost or attributed to the wrong container")
			}
			b, _ := json.Marshal(s)
			if strings.Contains(string(b), "SYNTHETIC_CREDENTIAL") {
				t.Fatal("credential-prone spec/annotation projected")
			}
		})
	}
}

func TestFinancialJobsCannotEscapeNativeAndObligationAudit(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"active missing source", "terminal unacknowledged", "active existing source", "invalid source kind", "wrong estimate", "missing estimate", "wrong role", "missing labels", "wrong acknowledgement", "terminal acknowledged without archive", "outstanding source without Job"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			repo, s := fixture(t)
			job := batch.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-project-" + string(s.Project.UID) + "-1", Namespace: s.Project.Namespace, UID: "orphan-job", Labels: map[string]string{"tideproject.k8s/project-uid": string(s.Project.UID), "tideproject.k8s/task-uid": string(s.Project.UID), "tideproject.k8s/attempt": "1", "tideproject.k8s/role": "planner", "tideproject.k8s/estimated-cost": "10"}, OwnerReferences: []metav1.OwnerReference{{APIVersion: tide.GroupVersion.String(), Kind: "Project", Name: "missing-original", UID: s.Project.UID, Controller: new(true)}}}}
			switch fault {
			case "outstanding source without Job":
				extra := s.Stages[0].DeepCopy()
				extra.Name = "extra-unstarted-source"
				extra.UID = "extra-source-uid"
				extra.Status.VerificationExecution = nil
				e := extra.Status.PlannerExecution
				e.ID = "tide-stage-plan-" + strings.Repeat("e", 40)
				e.JobName = e.ID
				e.OwnerUID = string(extra.UID)
				e.JobUID = ""
				e.State = "Requested"
				e.Settled = false
				e.SettledCostCents = nil
				e.FinishedAt = nil
				e.DispatchStartedAt = nil
				e.Output = nil
				s.Stages = append(s.Stages, *extra)
				obligations, err := budget.ReadProjectObligations(context.Background(), Reader{s}, s.Project, s.Jobs)
				if err != nil || len(obligations) != 1 {
					t.Fatal("unstarted original source fixture lacks canonical obligation", err)
				}
			case "terminal acknowledged without archive":
				job = canonicalRetainedOrphanJob(t, s)
			case "active existing source":
				job.OwnerReferences[0].Name = s.Project.Name
			case "terminal unacknowledged":
				job.Status.Conditions = []batch.JobCondition{{Type: batch.JobComplete, Status: core.ConditionTrue}}
			case "invalid source kind":
				job.OwnerReferences[0].Kind = "Secret"
			case "wrong estimate", "missing estimate", "wrong role", "missing labels", "wrong acknowledgement":
				job = *s.Jobs[0].DeepCopy()
				switch fault {
				case "wrong estimate":
					job.Labels["tideproject.k8s/estimated-cost"] = "999"
				case "missing estimate":
					delete(job.Labels, "tideproject.k8s/estimated-cost")
				case "wrong role":
					job.Labels["tideproject.k8s/role"] = "invalid"
				case "missing labels":
					job.Labels = nil
				case "wrong acknowledgement":
					job.Annotations = map[string]string{"tideproject.k8s/usage-acknowledgement": "forged"}
				}
				s.Jobs[0] = job
			}
			if strings.HasPrefix(fault, "active") || fault == "terminal unacknowledged" || fault == "invalid source kind" || fault == "terminal acknowledged without archive" {
				s.Jobs = append(s.Jobs, job)
			}
			r := Audit(context.Background(), repo, s)
			if r.Pass || r.Finance {
				t.Fatalf("financial evidence bypassed obligation classification: %+v", r)
			}
		})
	}
}

// TestExportCanonicalFinancialSnapshot adds only canonical financial Job
// metadata/acknowledgements to the existing native writer fixture. No native
// bytes, role identities, charges or original timestamps are replaced.
func TestExportCanonicalFinancialSnapshot(t *testing.T) {
	destination := os.Getenv("TIDE_EXPORT_FINANCIAL_SNAPSHOT")
	if destination == "" {
		t.Skip("explicit offline snapshot export only")
	}
	if !filepath.IsAbs(destination) {
		t.Fatal("absolute export path required")
	}
	s := fixtureSnapshot(t)
	scheme := runtime.NewScheme()
	if err := tide.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := batch.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	objects := make([]client.Object, 0, 1+len(s.Stages)+len(s.Tasks)+len(s.Jobs))
	objects = append(objects, s.Project.DeepCopy())
	for i := range s.Stages {
		objects = append(objects, s.Stages[i].DeepCopy())
	}
	for i := range s.Tasks {
		objects = append(objects, s.Tasks[i].DeepCopy())
	}
	type original struct {
		owner client.Object
		e     tide.StagePlannerExecution
		lane  string
	}
	originals := map[string]original{}
	for _, role := range s.Roles {
		var owner client.Object
		var execution any
		lane := ""
		for i := range s.Stages {
			v := &s.Stages[i]
			if string(v.UID) == role.OwnerUID {
				owner = v
				if role.Kind == "planner" {
					execution = v.Status.PlannerExecution
				} else {
					execution = v.Status.VerificationExecution
					lane = "verifier"
				}
			}
		}
		for i := range s.Tasks {
			v := &s.Tasks[i]
			if string(v.UID) == role.OwnerUID {
				owner = v
				if role.Kind == "executor" {
					execution = v.Status.StageExecution
					lane = "executor"
				} else {
					execution = v.Status.StageCheckExecution
					lane = "verifier"
				}
			}
		}
		if owner == nil {
			t.Fatal("native role owner absent")
		}
		b, err := json.Marshal(execution)
		if err != nil {
			t.Fatal(err)
		}
		var e tide.StagePlannerExecution
		if err := json.Unmarshal(b, &e); err != nil || e.ID != role.ID || e.Reservation == nil || e.SettledCostCents == nil {
			t.Fatal("native execution identity invalid", err)
		}
		kind := "Stage"
		if role.Kind == "executor" || role.Kind == "taskcheck" {
			kind = "Task"
		}
		roleLabel := "planner"
		if lane != "" {
			roleLabel = lane
		}
		for i := range s.Jobs {
			job := &s.Jobs[i]
			if string(job.UID) != e.JobUID {
				continue
			}
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(owner, tide.GroupVersion.WithKind(kind))}
			job.Labels = map[string]string{"tideproject.k8s/project-uid": string(s.Project.UID), "tideproject.k8s/task-uid": role.OwnerUID, "tideproject.k8s/attempt": strconv.FormatInt(int64(e.Attempt), 10), "tideproject.k8s/role": roleLabel, "tideproject.k8s/estimated-cost": strconv.FormatInt(e.Reservation.Cents, 10), "tideproject.k8s/level": strings.ToLower(kind)}
			if kind == "Stage" {
				job.Labels["tideproject.k8s/stage-uid"] = role.OwnerUID
			}
			job.Annotations = nil
			job.Spec = batch.JobSpec{Suspend: new(false)}
			job.Status = batch.JobStatus{StartTime: e.DispatchStartedAt.DeepCopy(), CompletionTime: e.FinishedAt.DeepCopy(), Succeeded: 1, Conditions: []batch.JobCondition{{Type: batch.JobComplete, Status: core.ConditionTrue}}}
		}
		originals[role.OwnerUID+"/"+role.ID] = original{owner, e, lane}
	}
	for i := range s.Jobs {
		objects = append(objects, s.Jobs[i].DeepCopy())
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tide.Project{}, &tide.Stage{}, &tide.Task{}, &batch.Job{}).WithObjects(objects...).Build()
	ctx := context.Background()
	before := s.Project.Status.Budget
	for _, role := range s.Roles {
		original := originals[role.OwnerUID+"/"+role.ID]
		if err := c.Get(ctx, client.ObjectKeyFromObject(s.Project), s.Project); err != nil {
			t.Fatal(err)
		}
		kind := "Stage"
		if role.Kind == "executor" || role.Kind == "taskcheck" {
			kind = "Task"
		}
		s.Project.Status.Budget.PendingUsage = &tide.PendingUsageSettlement{SourceKind: kind, SourceName: original.owner.GetName(), SourceUID: role.OwnerUID, DispatchID: role.ID, PreviousDispatchID: role.ID, Lane: original.lane, SourceCostCents: *original.e.SettledCostCents, SourceCostRecorded: true}
		if err := c.Status().Update(ctx, s.Project); err != nil {
			t.Fatal(err)
		}
		if err := budget.FinishPendingUsage(ctx, c, c, s.Project); err != nil {
			t.Fatal("canonical retained acknowledgement writer", err)
		}
	}
	for i := range s.Jobs {
		if err := c.Get(ctx, client.ObjectKeyFromObject(&s.Jobs[i]), &s.Jobs[i]); err != nil {
			t.Fatal(err)
		}
		if s.Jobs[i].Annotations["tideproject.k8s/usage-acknowledgement"] == "" {
			t.Fatal("canonical acknowledgement missing")
		}
	}
	if !reflect.DeepEqual(before, s.Project.Status.Budget) {
		t.Fatal("financial export changed original tally")
	}
	obligations, err := budget.ReadProjectObligations(ctx, Reader{s}, s.Project, s.Jobs)
	if err != nil || len(obligations) != 0 {
		t.Fatal("financial fixture not fully settled", err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRetainedFinancialAcknowledgementSurvivesDeletedSource(t *testing.T) {
	s := fixtureSnapshot(t)
	var removed tide.Stage
	for _, v := range s.Stages {
		if v.Status.PlannerExecution != nil {
			removed = v
			break
		}
	}
	kept := []tide.Stage{}
	for _, v := range s.Stages {
		if v.UID != removed.UID {
			kept = append(kept, v)
		}
	}
	s.Stages = kept
	obligations, err := budget.ReadProjectObligations(context.Background(), Reader{s}, s.Project, s.Jobs)
	if err != nil || len(obligations) != 0 {
		t.Fatal("canonical retained paid Job lost deleted-owner recovery", err)
	}
	for i := range s.Jobs {
		if string(s.Jobs[i].UID) == removed.Status.PlannerExecution.JobUID {
			delete(s.Jobs[i].Annotations, "tideproject.k8s/usage-acknowledgement")
			break
		}
	}
	if _, err := budget.ReadProjectObligations(context.Background(), Reader{s}, s.Project, s.Jobs); err == nil {
		t.Fatal("missing acknowledgement hid deleted original source")
	}
}

func TestCaptureRetainsOnlyBoundedFinancialMetadataAndSuspend(t *testing.T) {
	job := batch.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-stage-plan-" + strings.Repeat("a", 40), UID: "job", Labels: map[string]string{"tideproject.k8s/project-uid": "project", "tideproject.k8s/role": "planner", "tideproject.k8s/task-uid": "source", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "10", "arbitrary": "SYNTHETIC_PRIVATE"}, Annotations: map[string]string{"arbitrary": "SYNTHETIC_PRIVATE"}, OwnerReferences: []metav1.OwnerReference{{UID: "source", Controller: new(true)}}}, Spec: batch.JobSpec{Suspend: new(true), Template: core.PodTemplateSpec{Spec: core.PodSpec{Containers: []core.Container{{Args: []string{"SYNTHETIC_PRIVATE"}}}}}}}
	ack := "job/project/source/" + job.Name
	job.Annotations["tideproject.k8s/usage-acknowledgement"] = ack
	if err := projectFinancialMetadata(&job); err != nil {
		t.Fatal(err)
	}
	if job.Labels["tideproject.k8s/role"] != "planner" || job.Annotations["tideproject.k8s/usage-acknowledgement"] != ack {
		t.Fatal("financial classifier evidence discarded")
	}
	// Capture owns Pod-spec stripping; this helper owns metadata/status only.
	job.Spec = batch.JobSpec{Suspend: job.Spec.Suspend}
	b, _ := json.Marshal(job)
	if strings.Contains(string(b), "SYNTHETIC_PRIVATE") || job.Spec.Suspend == nil || !*job.Spec.Suspend {
		t.Fatal("unsafe projection or lost Suspend")
	}
	job.Annotations["tideproject.k8s/usage-acknowledgement"] = strings.Repeat("x", 1025)
	if projectFinancialMetadata(&job) == nil {
		t.Fatal("unbounded acknowledgement accepted")
	}
}

func canonicalRetainedOrphanJob(t *testing.T, s Snapshot) batch.Job {
	t.Helper()
	ctx := context.Background()
	source := s.Stages[0].DeepCopy()
	source.Name = "deleted-historical-source"
	source.UID = "deleted-historical-uid"
	source.ResourceVersion = ""
	source.Status.VerificationExecution = nil
	e := source.Status.PlannerExecution
	e.OwnerUID = string(source.UID)
	e.ID = "tide-stage-plan-" + strings.Repeat("f", 40)
	e.JobName = e.ID
	e.JobUID = "historical-orphan-job"
	job := batch.Job{ObjectMeta: metav1.ObjectMeta{Name: e.ID, Namespace: source.Namespace, UID: types.UID(e.JobUID), Labels: map[string]string{"tideproject.k8s/project-uid": string(s.Project.UID), "tideproject.k8s/task-uid": string(source.UID), "tideproject.k8s/role": "planner", "tideproject.k8s/attempt": strconv.FormatInt(int64(e.Attempt), 10), "tideproject.k8s/estimated-cost": strconv.FormatInt(e.Reservation.Cents, 10)}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(source, tide.GroupVersion.WithKind("Stage"))}}, Status: batch.JobStatus{Conditions: []batch.JobCondition{{Type: batch.JobComplete, Status: core.ConditionTrue}}}}
	scheme := runtime.NewScheme()
	if err := tide.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := batch.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := s.Project.DeepCopy()
	project.ResourceVersion = ""
	project.Status.Budget.PendingUsage = &tide.PendingUsageSettlement{SourceKind: "Stage", SourceName: source.Name, SourceUID: string(source.UID), DispatchID: e.ID, PreviousDispatchID: e.ID, SourceCostCents: *e.SettledCostCents, SourceCostRecorded: true}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tide.Project{}, &tide.Stage{}, &batch.Job{}).WithObjects(project, source, &job).Build()
	if err := budget.FinishPendingUsage(ctx, c, c, project); err != nil {
		t.Fatal("canonical orphan acknowledgement fixture", err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(&job), &job); err != nil {
		t.Fatal(err)
	}
	if job.Annotations["tideproject.k8s/usage-acknowledgement"] == "" {
		t.Fatal("fixture lacks canonical retained acknowledgement")
	}
	return job
}
func TestNativeHistoryFinancePreservesDeletedOwner(t *testing.T) {
	t.Parallel()
	repo, s := fixture(t)
	s.Stages = s.Stages[1:]
	r := Audit(context.Background(), repo, s)
	if !r.History || !r.Finance || r.Authority || r.Pass {
		t.Fatalf("deleted current graph must lose authority while exact historical native and financial proof survives: %+v", r)
	}
}
func TestFullNativeRetainedPlannerSlotHistory(t *testing.T) {
	t.Parallel()
	repo, s := fixture(t)
	for i := range s.Stages {
		s.Stages[i].Status.PlannerExecution = nil
	}
	r := Audit(context.Background(), repo, s)
	if !r.Pass {
		t.Fatalf("original archived planner history with retained canonical acknowledgement lost: %+v", r)
	}
}

func TestFullNativeAllowsUnpricedCloneReporterJobs(t *testing.T) {
	t.Parallel()
	repo, s := fixture(t)
	for _, role := range []string{"clone", "reporter"} {
		labels := map[string]string{}
		if role == "reporter" {
			labels["tideproject.k8s/role"] = "reporter"
		}
		s.Jobs = append(s.Jobs, batch.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-" + role + "-" + string(s.Project.UID), Namespace: s.Project.Namespace, UID: types.UID("synthetic-" + role), Labels: labels}, Status: batch.JobStatus{Conditions: []batch.JobCondition{{Type: batch.JobComplete, Status: core.ConditionTrue}}}})
	}
	r := Audit(context.Background(), repo, s)
	if !r.Pass {
		t.Fatalf("unpriced clone/reporter infrastructure became financial native work: %+v", r)
	}
}
