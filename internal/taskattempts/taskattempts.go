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

// Package taskattempts shows what the executor attempts of a Project did with
// their limits, from retained receipts alone. It decides nothing.
package taskattempts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/types"
)

// MaxAttempts bounds one answer.
const MaxAttempts = 4096

// History holds the attempts of a Project's Tasks.
type History struct {
	Project   string `json:"project"`
	Namespace string `json:"namespace"`
	Tasks     []Task `json:"tasks"`
}

// Task is one Task in one Stage revision.
type Task struct {
	Name string `json:"name"`
	// Key is the Task's name in its plan, or empty when the Task is gone.
	Key      string    `json:"key,omitempty"`
	Stage    string    `json:"stage"`
	Revision int64     `json:"revision"`
	Attempts []Attempt `json:"attempts"`
}

// Attempt is one executor run.
type Attempt struct {
	DraftSource *stage.DraftSource `json:"draftSource,omitempty"`
	Number      int32              `json:"number"`
	ID          string             `json:"id"`
	State       string             `json:"state"`
	RequestedAt time.Time          `json:"requestedAt"`
	FinishedAt  *time.Time         `json:"finishedAt,omitempty"`

	// StartCommit is what it worked from. StartUnchecked marks the checkpoint of
	// an earlier attempt, which nothing has checked.
	StartCommit    string `json:"startCommit,omitempty"`
	StartUnchecked bool   `json:"startUnchecked,omitempty"`

	WallClockSeconds int `json:"wallClockSeconds,omitempty"`
	RoundLimit       int `json:"roundLimit,omitempty"`

	Reason       string                    `json:"reason,omitempty"`
	Execution    *dispatch.ExecutionReport `json:"execution,omitempty"`
	Usage        *dispatch.Usage           `json:"usage,omitempty"`
	SettledCents *int64                    `json:"settledCents,omitempty"`

	// Candidate went to the independent check. Checkpoint is unfinished work that
	// was verified again for this answer.
	Candidate  string      `json:"candidate,omitempty"`
	Checkpoint *Checkpoint `json:"checkpoint,omitempty"`

	// Next says what follows the attempt, or why nothing does.
	Next string `json:"next,omitempty"`
	// Unreadable says which receipt could not be read.
	Unreadable string `json:"unreadable,omitempty"`
}

// Checkpoint is an attempt's unfinished work.
type Checkpoint struct {
	Commit string `json:"commit"`
	Files  int    `json:"files"`
}

// Read collects the settled attempts from the repository and the current ones
// from tasks. name, if any, is one Task's name or its key in the plan.
func Read(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, tasks []tidev1.Task, name string) (*History, error) {
	owner := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	inventory, err := stage.ReadTaskSettlementInventory(ctx, repo, project.Namespace, owner, MaxAttempts)
	if err != nil {
		return nil, err
	}
	keys, runs := map[string]string{}, map[string]*tidev1.Task{}
	for _, record := range inventory.Settlements() {
		e := record.Execution
		runs[e.ID] = taskOf(project, record.Task.Name, record.Task.UID, e)
	}
	for n := range tasks {
		task := &tasks[n]
		if task.Spec.StageRef == nil || task.Spec.ProjectRef == nil || *task.Spec.ProjectRef != owner {
			continue
		}
		keys[string(task.UID)] = task.Spec.StageRef.ChildKey
		if e := task.Status.StageExecution; e != nil && runs[e.ID] == nil {
			runs[e.ID] = taskOf(project, task.Name, string(task.UID), *e)
		}
	}
	history := &History{Project: project.Name, Namespace: project.Namespace, Tasks: []Task{}}
	byTask := map[string]*Task{}
	for _, run := range runs {
		e := run.Status.StageExecution
		key := keys[string(run.UID)]
		if key == "" {
			key = e.Parent.ChildKey
		}
		if name != "" && name != run.Name && name != key {
			continue
		}
		id := fmt.Sprintf("%s/%d", run.UID, e.Parent.Revision)
		if byTask[id] == nil {
			byTask[id] = &Task{Name: run.Name, Key: key, Stage: e.Parent.Name, Revision: e.Parent.Revision}
		}
		byTask[id].Attempts = append(byTask[id].Attempts, readAttempt(ctx, repo, run, stage.TaskAttemptLimit(project)))
	}
	for _, task := range byTask {
		slices.SortFunc(task.Attempts, func(a, b Attempt) int { return cmp.Compare(a.Number, b.Number) })
		for n := range task.Attempts[:len(task.Attempts)-1] {
			task.Attempts[n].Next = fmt.Sprintf("attempt %d followed", task.Attempts[n+1].Number)
		}
		history.Tasks = append(history.Tasks, *task)
	}
	slices.SortFunc(history.Tasks, func(a, b Task) int {
		return cmp.Or(a.Attempts[0].RequestedAt.Compare(b.Attempts[0].RequestedAt), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Revision, b.Revision))
	})
	return history, nil
}

func taskOf(project *tidev1.Project, name, uid string, e tidev1.StageTaskExecution) *tidev1.Task {
	task := &tidev1.Task{}
	task.Name, task.Namespace, task.UID = name, project.Namespace, types.UID(uid)
	task.Spec.ProjectRef = &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	task.Spec.StageRef = &e.Parent
	task.Status.StageExecution = &e
	return task
}

// readAttempt never fails: an attempt whose receipts are damaged is still listed.
func readAttempt(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, limit int32) Attempt {
	e := task.Status.StageExecution
	a := Attempt{Number: e.Attempt, ID: e.ID, State: e.State, RequestedAt: e.RequestedAt.UTC(), SettledCents: e.SettledCostCents}
	if e.FinishedAt != nil {
		finished := e.FinishedAt.UTC()
		a.FinishedAt = &finished
	}
	input, err := stage.ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		a.Unreadable = "its input: " + err.Error()
		return a
	}
	a.StartCommit, a.StartUnchecked = input.StartCommit(), input.Repair == nil && input.Draft != nil || input.Repair != nil && input.Repair.Unchecked
	a.WallClockSeconds, a.RoundLimit = input.Caps.WallClockSeconds, input.Caps.Iterations
	if !e.Settled {
		return a
	}
	// A refused checkpoint is reported by the attempt that would have started from it.
	progress, _ := stage.ReadTaskProgress(ctx, repo, input, e)
	if progress != nil {
		a.Checkpoint = &Checkpoint{Commit: progress.Commit, Files: progress.Files}
	}
	if e.Output == nil {
		a.Next = "nothing: it left no result"
		return a
	}
	out, err := stage.ReadTaskOutput(ctx, repo, task, *e.Output)
	if err != nil {
		a.Unreadable = "its result: " + err.Error()
		return a
	}
	a.Reason, a.Execution, a.Usage = out.Reason, out.Execution, &out.Usage
	if out.ExitCode == 0 {
		if out.Git != nil {
			a.Candidate = out.Git.HeadSHA
			a.DraftSource = selection(ctx, repo, input, e.ID, a.Candidate, false)
		}
		a.Next = "its independent check decides"
		return a
	}
	if progress != nil {
		a.DraftSource = selection(ctx, repo, input, e.ID, progress.Commit, true)
	}
	if why := stage.NoFurtherTaskAttempt(out, progress, e.Attempt, limit); why != "" {
		a.Next = "nothing, because " + why
		return a
	}
	a.Next = fmt.Sprintf("attempt %d of %d, unless the Stage plans a new revision", e.Attempt+1, limit)
	if progress != nil {
		a.Next += ", from the checkpoint"
	}
	return a
}

// Text renders the history for a person.
func (h *History) Text() string {
	var b strings.Builder
	if len(h.Tasks) == 0 {
		fmt.Fprintf(&b, "Project %s has no executor attempts yet.\n", h.Project)
	}
	for n, task := range h.Tasks {
		if n > 0 {
			b.WriteString("\n")
		}
		title := task.Name
		if task.Key != "" {
			title = fmt.Sprintf("%s (%s)", task.Key, task.Name)
		}
		fmt.Fprintf(&b, "Task %s, Stage %s revision %d\n", title, task.Stage, task.Revision)
		for _, attempt := range task.Attempts {
			attempt.text(&b)
		}
	}
	return b.String()
}

func (a Attempt) text(b *strings.Builder) {
	line := func(name, format string, values ...any) {
		fmt.Fprintf(b, "    %-12s %s\n", name, fmt.Sprintf(format, values...))
	}
	ended := a.State
	if a.Execution != nil && a.State != "Completed" || a.Execution != nil && a.Execution.EndedBy != dispatch.RunFinished {
		ended += ", ended by " + string(a.Execution.EndedBy)
	}
	fmt.Fprintf(b, "  Attempt %d: %s\n", a.Number, ended)
	if a.Unreadable != "" {
		line("unreadable", "%s", a.Unreadable)
	}
	if a.Reason != "" {
		line("reason", "%s", strings.Join(strings.Fields(a.Reason), " "))
	}
	if r := a.Execution; r != nil {
		used := "used " + seconds(r.ElapsedSeconds)
		if r.WallClockSeconds > 0 {
			used += fmt.Sprintf(" of %s, the last %s kept to finish", seconds(float64(r.WallClockSeconds)), seconds(float64(r.FinishSeconds)))
		}
		line("time", "%s; model %s, tools %s%s", used, seconds(r.ModelSeconds), seconds(r.ToolSeconds), waited(r.WaitedSeconds))
		line("replies", "%d of %d", r.Rounds, r.RoundLimit)
		if last := r.LastRequest; last != nil {
			line("last request", "took %s; allowed %s, normally %s; %s were left", seconds(last.Seconds), seconds(last.TimeoutSeconds), seconds(last.LimitSeconds), seconds(last.RemainingSeconds))
		}
	} else if a.WallClockSeconds > 0 {
		line("limits", "%s and %d replies", seconds(float64(a.WallClockSeconds)), a.RoundLimit)
	}
	if u := a.Usage; u != nil {
		line("tokens", "%d in (%d cached), %d out", u.InputTokens, u.CacheReadTokens, u.OutputTokens)
	}
	if a.SettledCents != nil {
		cost := fmt.Sprintf("%d cents", *a.SettledCents)
		if a.Usage != nil && a.Usage.CostUnknown {
			cost += " reserved, the real cost is unknown"
		}
		if a.Execution != nil && a.Execution.CostLimitCents > 0 {
			cost += fmt.Sprintf(", of at most %d", a.Execution.CostLimitCents)
		}
		line("cost", "%s", cost)
	}
	if a.StartCommit != "" {
		from := a.StartCommit
		if a.StartUnchecked {
			from += ", an earlier attempt's unchecked work"
		}
		line("started from", "%s", from)
	}
	if a.Candidate != "" {
		line("handed in", "%s", a.Candidate)
	}
	switch {
	case a.Checkpoint != nil:
		line("kept", "%s, %d changed files that nothing has checked", a.Checkpoint.Commit, a.Checkpoint.Files)
	case a.State == "Failed":
		line("kept", "nothing")
	}
	if a.Execution != nil && a.Execution.CheckpointProblem != "" {
		line("not kept", "the newest work: %s", a.Execution.CheckpointProblem)
	}
	if a.Next != "" {
		line("next", "%s", a.Next)
	}
}

func seconds(value float64) string {
	return time.Duration(value * float64(time.Second)).Round(time.Second).String()
}

func waited(value float64) string {
	if value == 0 {
		return ""
	}
	return ", waiting for the provider " + seconds(value)
}

// A selection is a locator. Admission authenticates the result, paths and destination again.
func selection(ctx context.Context, repo *gogit.Repository, in *stage.TaskInput, executor, commit string, checkpoint bool) *stage.DraftSource {
	if in.Spec.StageRef == nil || in.Spec.ProjectRef == nil || commit == "" || commit == in.BaseCommit {
		return nil
	}
	ref, _, err := stage.ReadTaskSettlement(ctx, repo, in.Namespace, *in.Spec.ProjectRef, in.Task, executor)
	if err != nil {
		return nil
	}
	if _, _, err = stage.ReadTaskAcceptance(ctx, repo, in.Namespace, *in.Spec.ProjectRef, in.Task, executor); !errors.Is(err, stage.ErrTaskAcceptanceMissing) {
		return nil
	}
	return &stage.DraftSource{Task: in.Task, Stage: *in.Spec.StageRef, ExecutorID: executor, SettlementSHA256: ref.SHA256, BaseCommit: in.BaseCommit, Commit: commit, Checkpoint: checkpoint}
}
