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

package stage

import (
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/memory"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestInspectOnlyBoundedText(t *testing.T) {
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	id := progressCommit(t, repo, map[string]string{
		"safe": "alpha\nbeta\ngamma\n", "link": "safe", "binary": "a\x00b", "nonutf": "\xff", "long": strings.Repeat("x", 65537),
		"large": strings.Repeat("a\n", 1+(2<<20)),
	}, "link").String()
	got, err := readCheckedSource(repo, id, SourceRange{"safe", 2, 3})
	if err != nil || got.Lines != 3 || got.Text != "beta\ngamma\n" || !validDigest(got.SHA256) || !validRootCommit(got.Blob) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, name := range []string{"link", "link/child", "binary", "nonutf", "long", "large", "missing", "./safe", "../safe", "/safe", "a/../safe", "safe/", "a\\b", ".Git/config", "abc\x1b"} {
		if result, err := readCheckedSource(repo, id, SourceRange{name, 1, 1}); err == nil || result != nil {
			t.Errorf("read %q", name)
		}
	}
	for _, bad := range []SourceRange{{"safe", 1, 4}, {"safe", 0, 3}, {"safe", 2, 1}, {"safe", 1, 201}} {
		if _, err := readCheckedSource(repo, id, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestChallengeAllowance(t *testing.T) {
	now := time.Now()
	e := &tidev1.StageTaskCheckExecution{RequestedAt: metav1.NewTime(now), SettledCostCents: new(int64(13))}
	p := &tidev1.StagePolicy{
		Integration:  &tidev1.StageIntegrationPolicy{MaxInfrastructureAttempts: new(int32(2))},
		Verification: &tidev1.StageVerificationPolicy{MaxDuration: &metav1.Duration{Duration: time.Hour}, BudgetCents: new(int64(50))},
	}
	in := &TaskCheckInput{Subject: &TaskInput{Policy: ResolvedPolicy{Policy: p}}}
	if err := challengeAllowance(in, e, now); err != nil {
		t.Fatal(err)
	}
	if challengeAllowance(in, e, now.Add(time.Hour)) == nil {
		t.Fatal("expired check allowed")
	}
	p.Integration.MaxInfrastructureAttempts = new(int32(1))
	if challengeAllowance(in, e, now) == nil {
		t.Fatal("no extra check slot allowed")
	}
	p.Integration.MaxInfrastructureAttempts = new(int32(2))
	e.SettledCostCents = new(int64(50))
	if challengeAllowance(in, e, now) == nil {
		t.Fatal("no budget allowed")
	}
}

func TestChallengeSelectors(t *testing.T) {
	c := TaskChallenge{Target: VerificationTarget{ProjectUID: "p", StageUID: "s", UID: "t", Revision: 1, Digest: strings.Repeat("a", 64), ExecutionID: "check"},
		OutputSHA256: strings.Repeat("b", 64), Checkpoint: strings.Repeat("c", 40)}
	for _, bad := range [][]int{nil, {0}, {1, 1}, {19}, {1, 2, 3, 4, 5, 6, 7, 8, 9}} {
		c.Commands = bad
		if c.Validate() == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	c.Commands = []int{4}
	loc := SourceRange{"src/unchanged.txt", 3, 7}
	c.Locations = []SourceRange{loc}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Locations = append(c.Locations, loc)
	if c.Validate() == nil {
		t.Fatal("accepted duplicate source")
	}
}

func TestChallengeCommandLocations(t *testing.T) {
	const command = "printf '%s' value"
	r := &dispatch.StageTaskCheckResult{Commands: []dispatch.StageTaskCommandResult{{Command: "first"}, {Command: command}}, IntegrationGateResult: &dispatch.StageTaskCommandResult{Command: "gate"}}
	facts := commandFacts(r, "Instructions\nRun "+command+" now")
	if len(facts) != 3 || strings.Contains(facts[0], "literal") || !strings.Contains(facts[1], "command #2 sha256="+dispatch.CommandDigest(command)) || !strings.Contains(facts[1], "line 2 byte 5 length 17 bytes") || strings.Contains(facts[1], command) || !strings.Contains(facts[2], "integration #3") {
		t.Fatal(facts)
	}
}
