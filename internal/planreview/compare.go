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

package planreview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// Kinds of a change.
const (
	Added   = "added"
	Removed = "removed"
	Changed = "changed"
)

// Diff is what one revision changes in another.
type Diff struct {
	Namespace string    `json:"namespace"`
	Project   Reference `json:"project"`
	Stage     Reference `json:"stage"`
	From      Side      `json:"from"`
	To        Side      `json:"to"`
	// Request is the feedback the later revision answers.
	Request *Request `json:"request,omitempty"`
	// Warnings are those of the later revision, and what it lost.
	Warnings []Warning         `json:"warnings"`
	Children []ChildChange     `json:"children"`
	Criteria []CriterionChange `json:"criteria"`
	Checks   *ListChange       `json:"projectChecks,omitempty"`
	// Document is a unified diff of the written plan, empty when it is the same.
	Document string `json:"document,omitempty"`
	Approve  string `json:"approve,omitempty"`
}

// Side is one of the two compared revisions.
type Side struct {
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
	State    string `json:"state"`
}

// ChildChange is one Task or nested Stage that differs.
type ChildChange struct {
	Key    string       `json:"key"`
	Kind   string       `json:"kind"`
	Fields []ListChange `json:"fields,omitempty"`
	// Goal and Prompt are unified diffs of a nested Stage's goal and a Task's
	// instructions.
	Goal   string `json:"goal,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

// ListChange is what left and what joined one field.
type ListChange struct {
	Name    string   `json:"name"`
	Removed []string `json:"removed,omitempty"`
	Added   []string `json:"added,omitempty"`
}

// CriterionChange is one acceptance criterion that differs.
type CriterionChange struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// Compare reports what the later plan changes. Both must be of one Stage.
func Compare(from, to *Plan) (*Diff, error) {
	if from == nil || to == nil || from.Stage != to.Stage || from.Project != to.Project {
		return nil, fmt.Errorf("two revisions of one Stage are required")
	}
	if from.Revision >= to.Revision {
		return nil, fmt.Errorf("revision %d is not later than revision %d", to.Revision, from.Revision)
	}
	result := &Diff{Namespace: to.Namespace, Project: to.Project, Stage: to.Stage, From: Side{from.Revision, from.Digest, from.State}, To: Side{to.Revision, to.Digest, to.State},
		Request: to.Request, Warnings: slices.Clone(to.Warnings), Children: []ChildChange{}, Criteria: compareCriteria(from.Criteria, to.Criteria), Document: textDiff(from.Document, to.Document), Approve: to.Approve}
	if change := listChange("checks", from.ProjectChecks, to.ProjectChecks); change != nil {
		result.Checks = change
	}
	before := childrenByKey(from.Children)
	after := childrenByKey(to.Children)
	waits := to.reach()
	for _, child := range to.Children {
		old, existed := before[child.Key]
		if !existed {
			result.Children = append(result.Children, ChildChange{Key: child.Key, Kind: Added})
			continue
		}
		if change := compareChild(old, child); change != nil {
			result.Children = append(result.Children, *change)
		}
		for _, name := range old.WaitsFor {
			// A prerequisite that left the plan is a removed child, and one the
			// child still reaches through another is not lost.
			if _, kept := after[name]; kept && !waits[child.Key][name] {
				result.Warnings = append(result.Warnings, Warning{WarningLostDependency, child.Key, fmt.Sprintf("it waited for %s in revision %d and no longer does", name, from.Revision)})
			}
		}
	}
	for _, child := range from.Children {
		if _, kept := after[child.Key]; !kept {
			result.Children = append(result.Children, ChildChange{Key: child.Key, Kind: Removed})
		}
	}
	return result, nil
}

func childrenByKey(children []Child) map[string]Child {
	byKey := make(map[string]Child, len(children))
	for _, child := range children {
		byKey[child.Key] = child
	}
	return byKey
}

func compareChild(old, child Child) *ChildChange {
	change := ChildChange{Key: child.Key, Kind: Changed, Goal: textDiff(old.Goal, child.Goal), Prompt: textDiff(old.Prompt, child.Prompt)}
	for _, field := range []*ListChange{
		listChange("title", []string{old.Title}, []string{child.Title}),
		listChange("waits for", old.WaitsFor, child.WaitsFor),
		listChange("plans after", old.PlansAfter, child.PlansAfter),
		listChange("files", old.FilesTouched, child.FilesTouched),
		listChange("outputs", old.Outputs, child.Outputs),
		listChange("checks", old.Checks, child.Checks),
		listChange("settings", settingLines(old.Settings), settingLines(child.Settings)),
	} {
		if field != nil {
			change.Fields = append(change.Fields, *field)
		}
	}
	if len(change.Fields) == 0 && change.Goal == "" && change.Prompt == "" {
		return nil
	}
	return &change
}

func settingLines(settings map[string]json.RawMessage) []string {
	lines := make([]string, 0, len(settings))
	for name, value := range settings {
		var compact bytes.Buffer
		if json.Compact(&compact, value) != nil {
			compact.Reset()
			compact.Write(value)
		}
		lines = append(lines, name+"="+compact.String())
	}
	slices.Sort(lines)
	return lines
}

func listChange(name string, before, after []string) *ListChange {
	change := ListChange{Name: name, Removed: without(before, after), Added: without(after, before)}
	if len(change.Removed) == 0 && len(change.Added) == 0 {
		return nil
	}
	return &change
}

func compareCriteria(before, after []Criterion) []CriterionChange {
	changes := []CriterionChange{}
	for _, item := range after {
		n := slices.IndexFunc(before, func(old Criterion) bool { return old.ID == item.ID })
		switch {
		case n < 0:
			changes = append(changes, CriterionChange{ID: item.ID, Kind: Added, After: item.Description})
		case before[n].Description != item.Description:
			changes = append(changes, CriterionChange{ID: item.ID, Kind: Changed, Before: before[n].Description, After: item.Description})
		}
	}
	for _, item := range before {
		if !slices.ContainsFunc(after, func(kept Criterion) bool { return kept.ID == item.ID }) {
			changes = append(changes, CriterionChange{ID: item.ID, Kind: Removed, Before: item.Description})
		}
	}
	return changes
}

const diffContext = 2

// textDiff is a line diff in the usual -/+ form, with a little context around
// each change and "…" for the unchanged lines between them.
func textDiff(before, after string) string {
	if before == after {
		return ""
	}
	type line struct {
		mark byte
		text string
	}
	var lines []line
	for _, part := range diff.Do(before, after) {
		mark := byte(' ')
		switch part.Type {
		case diffmatchpatch.DiffDelete:
			mark = '-'
		case diffmatchpatch.DiffInsert:
			mark = '+'
		}
		for text := range strings.Lines(part.Text) {
			lines = append(lines, line{mark, strings.TrimRight(text, "\r\n")})
		}
	}
	near := func(n int) bool {
		for i := max(0, n-diffContext); i <= min(len(lines)-1, n+diffContext); i++ {
			if lines[i].mark != ' ' {
				return true
			}
		}
		return false
	}
	var out strings.Builder
	skipped := false
	for n, item := range lines {
		if !near(n) {
			skipped = true
			continue
		}
		if skipped && out.Len() != 0 {
			out.WriteString("  …\n")
		}
		skipped = false
		out.WriteString(strings.TrimRight(string(item.mark)+" "+item.text, " \t"))
		out.WriteByte('\n')
	}
	if out.Len() == 0 {
		return "  (only line endings or the final newline differ)\n"
	}
	return out.String()
}
