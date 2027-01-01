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
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func acceptanceCandidateFixture(t *testing.T, repo *gogit.Repository, base string) (string, string) {
	return candidateCommitFixture(t, repo, base, "executor-fixture-job")
}

func candidateCommitFixture(t *testing.T, repo *gogit.Repository, base, job string) (string, string) {
	t.Helper()
	ctx := context.Background()
	raw := []byte("qualified output\n")
	tree, _, err := storePlannerFiles(ctx, repo, map[string][]byte{"out.txt": raw})
	if err != nil {
		t.Fatal(err)
	}
	// Model a real executor delta. Preserve unrelated files, including the
	// original plan, so a draft cannot silently remove undeclared paths.
	parent, err := repo.CommitObject(plumbing.NewHash(base))
	if err != nil {
		t.Fatal(err)
	}
	old, err := parent.Tree()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range old.Entries {
		if entry.Name != "out.txt" {
			tree.Entries = append(tree.Entries, entry)
		}
	}
	sort.Sort(object.TreeEntrySorter(tree.Entries))
	treeHash, err := storeRootObject(ctx, repo, tree)
	if err != nil {
		t.Fatal(err)
	}
	signature := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1003, 0)}
	hash, err := storeRootObject(ctx, repo, &object.Commit{Author: signature, Committer: signature, ParentHashes: []plumbing.Hash{plumbing.NewHash(base)}, TreeHash: treeHash, Message: "fixture output " + job})
	if err != nil {
		t.Fatal(err)
	}
	return hash.String(), plannerInputDigest(raw)
}

func settleCandidateFixture(t *testing.T, api client.Client, repo *gogit.Repository, prerequisite *tidev1.Task, input *TaskInput, job string) (*tidev1.Task, TaskIntegrationEvidence, TaskVerificationEvidence) {
	t.Helper()
	ctx := context.Background()
	task := prerequisite.DeepCopy()
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	writer := TaskInputWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskInput) error { return nil }}
	ref, err := writer.Persist(ctx, task, input)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
	e.DispatchStartedAt = &metav1.Time{Time: time.Unix(1002, 0)}
	e.State, e.JobUID = plannerRunning, job
	task.Status.StageExecution = e
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	candidate, digest := candidateCommitFixture(t, repo, input.BaseCommit, job)
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, ExitCode: 0, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Unix(1003, 0), Git: &dispatch.GitOutput{HeadSHA: candidate}, Usage: dispatch.Usage{EstimatedCostCents: 37}}
	output, err := (TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.Output, e.FinishedAt = plannerCompleted, output, &metav1.Time{Time: out.CompletedAt}
	e.Settled, e.SettledCostCents = true, new(int64(37))
	task.Status.StageExecution = e
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := (TaskSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task); err != nil {
		t.Fatal(err)
	}
	integration := TaskIntegrationEvidence{BaseCommit: input.BaseCommit, CandidateCommit: candidate, IntegratedCommit: candidate}
	verification := TaskVerificationEvidence{ID: "independent-check-fixture", JobUID: "check-fixture-job", InputDigest: ref.SHA256, CheckedCommit: candidate, Verdict: dispatch.VerdictApproved, Commands: []TaskCommandCheck{{Command: "test -f out.txt", ExitCode: 0}}, Artifacts: []tidev1.StageArtifactRef{{Path: "out.txt", Commit: candidate, SHA256: digest, SourceUID: string(task.UID), ExecutionID: "independent-check-fixture"}}}
	return task, integration, verification
}
func assertTaskAcceptancePipeline(t *testing.T, api client.Client, repo *gogit.Repository, prerequisite, dependent *tidev1.Task, input *TaskInput) {
	t.Helper()
	t.Run("accepted prerequisite selects integrated base", func(t *testing.T) {
		api, repo = isolateTaskAcceptanceFixture(t, api, repo, input)
		ctx := context.Background()
		task, integration, verification := settleCandidateFixture(t, api, repo, prerequisite, input, "executor-fixture-job")
		candidate := integration.CandidateCommit
		assertDraftReceipt(t, repo, input, task, candidate)
		if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(input.Branch), plumbing.NewHash(candidate))); err != nil {
			t.Fatal(err)
		}
		assertTaskIntegrationPublication(t, api, repo, task, input, integration, verification)
		assertTaskCheckRetention(t, api, repo, task, integration, verification)
		assertNativeTaskCheckEvidence(t, repo, task, integration, verification)
		assertTaskAcceptanceRejects(t, api, repo, task, integration, verification)
		checks := 0
		lost := errors.New("lost acceptance retention response")
		accept := TaskAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(_ context.Context, current *tidev1.Task, record *TaskAcceptance) error {
			checks++
			// Callbacks must not mutate stored bytes or the caller's input.
			record.Verification.Verdict = dispatch.VerdictBlocked
			current.Status.StageExecution.SettledCostCents = new(int64(999))
			if checks == 3 {
				return lost
			}
			return nil
		}}
		if receipt, err := accept.Persist(ctx, task, integration, verification); !errors.Is(err, lost) || receipt == nil {
			t.Fatal("lost post-retention result did not retain exact evidence", err)
		}
		receipt, err := accept.Persist(ctx, task, integration, verification)
		if err != nil {
			t.Fatal(err)
		}
		accept.AuthorName = "Changed author configuration"
		again, err := accept.Persist(ctx, task, integration, verification)
		if err != nil || !reflect.DeepEqual(receipt, again) {
			t.Fatal("acceptance retry changed immutable identity", err)
		}
		actualRef, record, err := VerifyAcceptedTask(ctx, api, repo, task)
		if err != nil || !reflect.DeepEqual(actualRef, receipt) || record.Integration.IntegratedCommit != candidate || *record.Execution.SettledCostCents != 37 {
			t.Fatal("accepted receipt lost original provenance", err)
		}
		// A07-merge: a status write to the parent Stage between the ancestry
		// read and the inventory list is a read race, not lost membership.
		if _, _, err := ObserveAcceptedTask(ctx, &containingFixtureReader{Client: api, moveBeforeList: kindStage}, repo, task); err == nil {
			t.Fatal("accepted Task observed through a moved parent Stage")
		} else {
			requireObservationRace(t, err, true)
		}
		// The pre-change path rejects this fully retained accepted prerequisite.
		fresh, err := NewTaskInput(ctx, api, repo, dependent, input.Provider, input.Image, input.Caps)
		if err != nil || fresh.BaseCommit != candidate {
			t.Fatal("accepted prerequisite did not become the dependent's exact Git base", err)
		}
		if fresh.Version != taskInputVersion || len(fresh.Prerequisites) != 1 || fresh.Prerequisites[0].Scope != fresh.Task || fresh.Prerequisites[0].Acceptance != *receipt || fresh.Prerequisites[0].IntegratedCommit != candidate {
			t.Fatal("dependent input did not pin its exact accepted prerequisite")
		}
		assertTaskInputPrerequisiteBindings(t, fresh)
		assertTaskAcceptanceInvalidation(t, api, repo, task, dependent, input, receipt)
	})
}

func assertTaskInputPrerequisiteBindings(t *testing.T, input *TaskInput) {
	t.Helper()
	raw, err := encodeTaskInput(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"valid", "missing prerequisite", "legacy asserted receipt", "declaring scope", "revision", "receipt source", "receipt digest", "receipt commit", "integration commit", "self dependency", "duplicate snapshot"} {
		t.Run("retained prerequisite/"+scenario, func(t *testing.T) {
			copy, err := DecodeTaskInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing prerequisite":
				copy.Prerequisites = nil
			case "legacy asserted receipt":
				copy.Version = 2
			case "declaring scope":
				copy.Prerequisites[0].Scope.UID = "replacement-scope"
			case "revision":
				copy.Prerequisites[0].Prerequisite.Revision++
			case "receipt source":
				copy.Prerequisites[0].Acceptance.SourceUID = "replacement-task"
			case "receipt digest":
				copy.Prerequisites[0].Acceptance.SHA256 = "unknown"
			case "receipt commit":
				copy.Prerequisites[0].Acceptance.Commit = "main"
			case "integration commit":
				copy.Prerequisites[0].IntegratedCommit = "main"
			case "self dependency":
				copy.Prerequisites[0].Prerequisite.Target.UID = input.Task.UID
			case "duplicate snapshot":
				copy.Prerequisites = append(copy.Prerequisites, copy.Prerequisites[0])
			}
			encoded, err := canonicalJSON(copy)
			if err != nil {
				t.Fatal(err)
			}
			_, err = DecodeTaskInput(encoded)
			if (scenario == "valid") != (err == nil) {
				t.Fatal("retained prerequisite binding", scenario, err)
			}
		})
	}
}

func TestTaskAcceptanceContract(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"Stage checks", "Task override", "disabled still requires checks", "missing checks", "superseded contract", "artifact traversal", "duplicate artifacts", "too many commands"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			input := &TaskInput{Spec: tidev1.TaskSpec{DeclaredOutputPaths: []string{"out.txt"}}, Policy: ResolvePolicy(PolicyLayer{Policy: &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{GateCommand: new("stage-check"), Commands: new([]string{"stage-extra"}), RequiredArtifacts: new([]string{"evidence.txt"})}}})}
			want := []string{"stage-check", "stage-extra"}
			switch scenario {
			case "Task override":
				input.Spec.Verification = tidev1.VerificationSpec{GateCommand: "task-check", Commands: []string{"task-extra"}, RequiredArtifacts: []string{"task-evidence.txt"}}
				want = []string{"task-check", "task-extra"}
			case "disabled still requires checks":
				input.Policy.Policy.Verification.Enabled = new(false)
			case "missing checks":
				input.Policy.Policy.Verification.GateCommand = nil
				input.Policy.Policy.Verification.Commands = new([]string{})
			case "superseded contract":
				input.Spec.Verification.Phase = "Superseded"
			case "artifact traversal":
				input.Spec.DeclaredOutputPaths = []string{"../out.txt"}
			case "duplicate artifacts":
				input.Policy.Policy.Verification.RequiredArtifacts = new([]string{"out.txt", "out.txt"})
			case "too many commands":
				input.Policy.Policy.Verification.Commands = new(make([]string, 17))
			}
			commands, paths, err := TaskAcceptanceContract(input)
			valid := scenario == "Stage checks" || scenario == "Task override" || scenario == "disabled still requires checks"
			if valid != (err == nil) {
				t.Fatal("contract validity", err)
			}
			if valid && (!reflect.DeepEqual(commands, want) || len(paths) != 2 || paths[1] != "out.txt") {
				t.Fatal("contract lost authored checks or declared artifact obligations")
			}
		})
	}
}

func isolateTaskAcceptanceFixture(t *testing.T, api client.Client, repo *gogit.Repository, input *TaskInput) (client.Client, *gogit.Repository) {
	t.Helper()
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(worktree.Filesystem.Root())); err != nil {
		t.Fatal(err)
	}
	repo, err = gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Copy through the underlying client: the fixture reader's read counters
	// belong to the inventory being copied, and parallel copies must not share them.
	if reader, ok := api.(*containingFixtureReader); ok {
		api = reader.Client
	}
	ctx := context.Background()
	var project tidev1.Project
	var stages tidev1.StageList
	var tasks tidev1.TaskList
	if err := api.Get(ctx, client.ObjectKey{Namespace: input.Namespace, Name: input.Spec.ProjectRef.Name}, &project); err != nil {
		t.Fatal(err)
	}
	if err := api.List(ctx, &stages); err != nil {
		t.Fatal(err)
	}
	if err := api.List(ctx, &tasks); err != nil {
		t.Fatal(err)
	}
	objects := make([]client.Object, 0, 1+len(stages.Items)+len(tasks.Items))
	objects = append(objects, &project)
	for n := range stages.Items {
		objects = append(objects, &stages.Items[n])
	}
	for n := range tasks.Items {
		objects = append(objects, &tasks.Items[n])
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api = fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(objects...).Build()
	return &containingFixtureReader{Client: api}, repo
}

func assertTaskAcceptanceRejects(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) {
	t.Helper()
	for _, scenario := range []string{"no independent authority", "authority lost", "executor supplied check", "executor Job reused", "wrong input", "wrong checked commit", "blocked verdict", "failed command", "missing command", "extra command", "missing artifact", "artifact digest", "artifact attempt", "unmerged candidate", "missing commit", "candidate output mismatch"} {
		t.Run(scenario, func(t *testing.T) {
			encoded, err := canonicalJSON(verification)
			if err != nil {
				t.Fatal(err)
			}
			var checks TaskVerificationEvidence
			if err := json.Unmarshal(encoded, &checks); err != nil {
				t.Fatal(err)
			}
			merge := integration
			writer := TaskAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskAcceptance) error { return nil }}
			switch scenario {
			case "no independent authority":
				writer.Check = nil
			case "authority lost":
				writer.Check = func(context.Context, *tidev1.Task, *TaskAcceptance) error { return context.Canceled }
			case "executor supplied check":
				checks.ID = task.Status.StageExecution.ID
			case "executor Job reused":
				checks.JobUID = task.Status.StageExecution.JobUID
			case "wrong input":
				checks.InputDigest = strings.Repeat("f", 64)
			case "wrong checked commit":
				checks.CheckedCommit = integration.BaseCommit
			case "blocked verdict":
				checks.Verdict = dispatch.VerdictBlocked
			case "failed command":
				checks.Commands[0].ExitCode = 1
			case "missing command":
				checks.Commands = nil
			case "extra command":
				checks.Commands = append(checks.Commands, checks.Commands[0])
			case "missing artifact":
				checks.Artifacts = nil
			case "artifact digest":
				checks.Artifacts[0].SHA256 = strings.Repeat("f", 64)
			case "artifact attempt":
				checks.Artifacts[0].ExecutionID = task.Status.StageExecution.ID
			case "unmerged candidate":
				merge.IntegratedCommit = integration.BaseCommit
			case "missing commit":
				merge.BaseCommit = strings.Repeat("f", 40)
			case "candidate output mismatch":
				merge.CandidateCommit = integration.BaseCommit
			}
			if ref, err := writer.Persist(context.Background(), task, merge, checks); err == nil || ref != nil {
				t.Fatal("invalid evidence retained acceptance", err)
			}
			if _, _, err := ReadTaskAcceptance(context.Background(), repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID); !errors.Is(err, ErrTaskAcceptanceMissing) {
				t.Fatal("rejection published a retained acceptance", err)
			}
		})
	}
}

func assertTaskAcceptanceInvalidation(t *testing.T, api client.Client, repo *gogit.Repository, task, dependent *tidev1.Task, input *TaskInput, receipt *tidev1.StageArtifactRef) {
	t.Helper()
	ctx := context.Background()
	for _, scenario := range []string{"missing acceptance", "symbolic acceptance", "missing output", "missing settlement", "rewound integration branch", "superseded parent revision", "changed effective policy", "Task verification halt", "Task unknown verification hold", "Task rescope hold", "Task verification halted phase"} {
		t.Run(scenario, func(t *testing.T) {
			var restore func()
			name := taskAcceptanceReference(string(task.UID), task.Status.StageExecution.ID)
			switch scenario {
			case "missing output":
				scope, err := taskOutputScope(task)
				if err != nil {
					t.Fatal(err)
				}
				name = retainedOutputReference(scope)
			case "missing settlement":
				name = taskSettlementReference(string(task.UID), task.Status.StageExecution.ID)
			case "rewound integration branch":
				name = plumbing.NewBranchReferenceName(input.Branch)
			}
			if strings.HasPrefix(scenario, "Task ") {
				restore = holdTaskAcceptanceFixture(t, ctx, api, task, scenario)
			} else if scenario == "superseded parent revision" || scenario == "changed effective policy" {
				var parent tidev1.Stage
				if err := api.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
					t.Fatal(err)
				}
				original := parent.Spec.DeepCopy()
				if scenario == "superseded parent revision" {
					parent.Spec.Plan.Revision++
				} else {
					parent.Spec.Policy = &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{GateCommand: new("false")}}
				}
				if err := api.Update(ctx, &parent); err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := api.Get(ctx, client.ObjectKeyFromObject(&parent), &parent); err != nil {
						t.Fatal(err)
					}
					parent.Spec = *original
					if err := api.Update(ctx, &parent); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				previous, err := repo.Reference(name, false)
				if err != nil {
					t.Fatal(err)
				}
				switch scenario {
				case "rewound integration branch":
					err = repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(input.BaseCommit)))
				case "symbolic acceptance":
					err = repo.Storer.SetReference(plumbing.NewSymbolicReference(name, plumbing.NewBranchReferenceName(input.Branch)))
				default:
					err = repo.Storer.RemoveReference(name)
				}
				if err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := repo.Storer.SetReference(previous); err != nil {
						t.Fatal(err)
					}
				}
			}
			defer restore()
			if _, _, err := VerifyAcceptedTask(ctx, api, repo, task); err == nil {
				t.Fatal("invalidated evidence still supplied accepted work")
			}
			if fresh, err := NewTaskInput(ctx, api, repo, dependent, input.Provider, input.Image, input.Caps); err == nil || fresh != nil {
				t.Fatal("invalidated prerequisite still prepared dependent input")
			}
		})
	}
	if ref, _, err := ReadTaskAcceptance(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID); err != nil || !reflect.DeepEqual(ref, receipt) {
		t.Fatal("current invalidation destroyed historical acceptance", err)
	}
}

func holdTaskAcceptanceFixture(t *testing.T, ctx context.Context, api client.Client, task *tidev1.Task, scenario string) func() {
	t.Helper()
	original := task.Status.DeepCopy()
	if scenario == "Task verification halted phase" {
		task.Status.Phase = tidev1.LevelPhaseVerifyHalted
	} else {
		hold, status := tidev1.ConditionVerifyHalt, metav1.ConditionTrue
		switch scenario {
		case "Task unknown verification hold":
			status = metav1.ConditionUnknown
		case "Task rescope hold":
			hold = tidev1.ConditionRescopeHold
		}
		task.Status.Conditions = []metav1.Condition{{Type: hold, Status: status}}
	}
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
		task.Status = *original
		if err := api.Status().Update(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
}
