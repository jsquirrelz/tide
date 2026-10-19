package nativeaudit

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	for _, fault := range []string{"missing pod", "zero overlap", "early join", "same pod", "missing prerequisite identity"} {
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
			}
			if CheckTemporal(roles) == nil {
				t.Fatal("fault passed")
			}
		})
	}
}

func fixture(t *testing.T) (*gogit.Repository, Snapshot) {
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
	b, err := os.ReadFile("../testdata/full-positive/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return repo, s
}
func TestFullNativeAcceptedPositive(t *testing.T) {
	repo, s := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r := Audit(ctx, repo, s)
	if !r.Pass {
		t.Fatalf("genuine accepted full evidence failed: %+v", r)
	}
	if r.CostCents != 152 || r.Tokens != 28 || r.RoleCounts["planner"] != 4 || r.RoleCounts["executor"] != 3 || r.RoleCounts["taskcheck"] != 3 || r.RoleCounts["outcome"] != 4 {
		t.Fatal("full accounting/count mismatch", r)
	}
}
func TestFullNativeMaterialNegatives(t *testing.T) {
	for _, fault := range []string{"deleted historical role", "forged accepted condition", "wrong loop", "wrong charge", "wrong count", "missing Pod", "zero overlap", "early join", "missing intent", "pending accounting", "missing acceptance", "changed acceptance", "stale acceptance identity", "changed integrated commit", "orphan output", "missing output", "unknown accounting", "wrong source contract"} {
		t.Run(fault, func(t *testing.T) {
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
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			r := Audit(ctx, repo, s)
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
			for k, v := range good {
				bad[k] = v
			}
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
			b, _ := json.Marshal(s)
			if strings.Contains(string(b), "SYNTHETIC_CREDENTIAL") {
				t.Fatal("credential-prone spec/annotation projected")
			}
		})
	}
}
