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

package git

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func verificationLoopTestReference(uid, id string) string {
	return fmt.Sprintf("refs/tide/stage-verification-loops/%x/%x", sha256.Sum256([]byte(uid+"\x00"+id)), sha256.Sum256([]byte("1")))
}

func TestStageVerificationLoopReferenceIsImmutable(t *testing.T) {
	t.Parallel()
	repo, base, other := taskCheckFixture(t)
	id, uid := "tide-stage-outcome-"+strings.Repeat("a", 40), "stage-uid"
	ref := verificationLoopTestReference(uid, id)
	if err := RetainStageVerificationLoopEvent(context.Background(), repo, uid, id, 1, base); err != nil {
		t.Fatal(err)
	}
	if err := RetainStageVerificationLoopEvent(context.Background(), repo, uid, id, 1, base); err != nil {
		t.Fatal("exact retry changed immutable archive", err)
	}
	if err := RetainStageVerificationLoopEvent(context.Background(), repo, uid, id, 1, other); err == nil {
		t.Fatal("conflicting archive replaced original charge")
	}
	if gitOut(t, repo, "rev-parse", ref) != base || gitOut(t, repo, "rev-parse", "refs/heads/project") != base {
		t.Fatal("retention changed original archive or Project branch")
	}
}

func TestStageVerificationLoopReferenceRejectsAmbiguousProvenance(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"foreign identity", "empty owner", "long owner", "moving commit", "missing commit", "symbolic", "namespace symlink", "owner symlink", "pending lock", "zero sequence", "oversized sequence", "cancelled"} {
		t.Run(fault, func(t *testing.T) {
			repo, base, _ := taskCheckFixture(t)
			id, uid := "tide-stage-outcome-"+strings.Repeat("a", 40), "stage-uid"
			ref := verificationLoopTestReference(uid, id)
			ctx := context.Background()
			sequence := 1
			switch fault {
			case "foreign identity":
				id = "tide-stage-plan-" + strings.Repeat("a", 40)
			case "empty owner":
				uid = ""
			case "long owner":
				uid = strings.Repeat("a", 129)
			case "moving commit":
				base = "refs/heads/project"
			case "missing commit":
				base = strings.Repeat("f", 40)
			case "symbolic":
				gitRun(t, repo, "symbolic-ref", ref, "refs/heads/project")
			case "namespace symlink", "owner symlink":
				path := filepath.Join(repo, "refs/tide/stage-verification-loops")
				if fault == "owner symlink" {
					path = filepath.Dir(filepath.Join(repo, ref))
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), path); err != nil {
					t.Fatal(err)
				}
			case "pending lock":
				if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, ref)), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, ref)+".lock", []byte("another publisher owns this lock"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "zero sequence":
				sequence = 0
			case "oversized sequence":
				sequence = 4097
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if err := RetainStageVerificationLoopEvent(ctx, repo, uid, id, sequence, base); err == nil {
				t.Fatal("ambiguous provenance supplied an archive reference")
			}
		})
	}
}

func TestStageVerificationLoopReferencePreservesConcurrentWinner(t *testing.T) {
	t.Parallel()
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprintf("identical=%v", same), func(t *testing.T) {
			repo, base, other := taskCheckFixture(t)
			id, uid := "tide-stage-outcome-"+strings.Repeat("a", 40), "stage-uid"
			if same {
				other = base
			}
			start := make(chan struct{})
			var wg sync.WaitGroup
			errs := make([]error, 8)
			commits := make([]string, 8)
			for n := range errs {
				commits[n] = base
				if n%2 != 0 {
					commits[n] = other
				}
				wg.Go(func() {
					<-start
					errs[n] = RetainStageVerificationLoopEvent(context.Background(), repo, uid, id, 1, commits[n])
				})
			}
			close(start)
			wg.Wait()
			winner := gitOut(t, repo, "rev-parse", verificationLoopTestReference(uid, id))
			if winner != base && winner != other {
				t.Fatal("concurrent publishers did not retain one exact commit")
			}
			passed := 0
			for n, err := range errs {
				if err == nil {
					passed++
					if commits[n] != winner {
						t.Fatal("publisher succeeded but its archive was overwritten")
					}
				}
			}
			if passed == 0 {
				t.Fatal("no concurrent publisher retained an archive")
			}
			if err := RetainStageVerificationLoopEvent(context.Background(), repo, uid, id, 1, winner); err != nil {
				t.Fatal("winner retry failed", err)
			}
		})
	}
}

func TestStageVerificationLoopReferenceIgnoresAmbientGitAndHooks(t *testing.T) {
	for _, scenario := range []string{"ambient Git", "repository hook"} {
		t.Run(scenario, func(t *testing.T) {
			repo, base, _ := taskCheckFixture(t)
			id, uid := "tide-stage-outcome-"+strings.Repeat("a", 40), "stage-uid"
			if scenario == "ambient Git" {
				foreign, _ := seedBareRepo(t, t.TempDir())
				t.Setenv("GIT_DIR", foreign)
				t.Setenv("GIT_WORK_TREE", foreign)
				t.Setenv("GIT_CONFIG_COUNT", "1")
				t.Setenv("GIT_CONFIG_KEY_0", "core.bare")
				t.Setenv("GIT_CONFIG_VALUE_0", "false")
			} else {
				hooks := filepath.Join(repo, "hooks")
				if err := os.MkdirAll(hooks, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte("#!/bin/sh\nexit 42\n"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := exec.Command("git", "-C", repo, "update-ref", "refs/tide/hook-control", base).Run(); err == nil {
					t.Fatal("reference hook failure control was not exercised")
				}
			}
			if err := RetainStageVerificationLoopEvent(context.Background(), repo, uid, id, 1, base); err != nil {
				t.Fatal("ambient configuration or repository hooks changed archive authority", err)
			}
		})
	}
}
