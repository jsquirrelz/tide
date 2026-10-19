package nativeaudit

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"io"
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
	good := []Role{{Kind: "executor", OwnerUID: "a", ID: "a1", JobUID: "ja", PodUID: "pa", Started: 10, Finished: 30}, {Kind: "executor", OwnerUID: "b", ID: "b1", JobUID: "jb", PodUID: "pb", Started: 20, Finished: 40}, {Kind: "executor", OwnerUID: "join", ID: "j1", JobUID: "jj", PodUID: "pj", Started: 60, Finished: 70, Requested: 51, Reserved: 52, Dispatched: 53, Prerequisites: []Prerequisite{{OwnerUID: "a", ExecutionID: "check-a", Accepted: 49}, {OwnerUID: "b", ExecutionID: "check-b", Accepted: 50}}}}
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
				roles[2].Requested = 49
			case "same pod":
				roles[1].PodUID = roles[0].PodUID
			case "missing prerequisite identity":
				roles[2].Prerequisites = []Prerequisite{{Accepted: 50}}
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
	for _, fault := range []string{"deleted historical role", "forged accepted condition", "wrong loop", "wrong charge", "wrong count", "missing Pod", "zero overlap", "early join", "missing intent", "pending accounting"} {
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
