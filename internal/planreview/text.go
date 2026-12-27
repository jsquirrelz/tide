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
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Text prints the plan for a terminal. full adds the Task prompts and the
// written plan, which are long.
func (p *Plan) Text(full bool) string {
	out := &page{}
	out.head("Project", fmt.Sprintf("%s in %s", p.Project.Name, p.Namespace))
	out.head("Stage", p.Stage.Name)
	out.head("Revision", fmt.Sprintf("%d, %s%s", p.Revision, p.State, otherRevisions(p)))
	out.head("Digest", p.Digest)
	out.head("Author", p.Author)
	if p.ReadCommit != "" {
		out.head("Commit", p.ReadCommit+", which the planner read")
	}
	out.section("Goal")
	out.text(p.Goal)
	out.request(p.Request)
	out.warnings(p.Warnings)
	out.counted(childTitle(p.ChildMode), len(p.Children))
	for _, child := range p.Children {
		out.child(child, len(p.ProjectChecks), full)
	}
	out.counted("Project checks", len(p.ProjectChecks))
	for _, check := range p.ProjectChecks {
		out.item(check)
	}
	if p.IntegrationGate != "" {
		out.section("Integration gate, run after each merge")
		out.item(p.IntegrationGate)
	}
	out.counted("Criteria", len(p.Criteria))
	for _, item := range p.Criteria {
		out.item(item.ID)
		out.indented("      ", item.Description)
	}
	if full {
		out.section("Written plan")
		out.text(p.Document)
	} else {
		out.section("Not shown")
		out.text(hiddenText(p.ChildMode) + " and the written plan. Add --full.")
	}
	out.approve(p.Approve)
	return out.String()
}

// Text prints the comparison for a terminal.
func (d *Diff) Text() string {
	out := &page{}
	out.head("Project", fmt.Sprintf("%s in %s", d.Project.Name, d.Namespace))
	out.head("Stage", d.Stage.Name)
	out.head("From", fmt.Sprintf("revision %d, %s, %s", d.From.Revision, d.From.State, d.From.Digest))
	out.head("To", fmt.Sprintf("revision %d, %s, %s", d.To.Revision, d.To.State, d.To.Digest))
	out.request(d.Request)
	out.warnings(d.Warnings)
	out.counted("Changed children", len(d.Children))
	for _, child := range d.Children {
		out.item(child.Key + "  " + child.Kind)
		for _, field := range child.Fields {
			out.list(field)
		}
		out.long("goal", child.Goal)
		out.long("prompt", child.Prompt)
	}
	if d.Checks != nil {
		out.section("Project checks")
		out.list(*d.Checks)
	}
	out.counted("Changed criteria", len(d.Criteria))
	for _, item := range d.Criteria {
		out.item(item.ID + "  " + item.Kind)
		if item.Before != "" {
			out.indented("      - ", item.Before)
		}
		if item.After != "" {
			out.indented("      + ", item.After)
		}
	}
	out.section("Written plan")
	if d.Document == "" {
		out.text("unchanged")
	} else {
		out.indented("  ", d.Document)
	}
	out.approve(d.Approve)
	return out.String()
}

type page struct{ strings.Builder }

func (o *page) head(name, value string) { fmt.Fprintf(o, "%-9s %s\n", name, printable(value)) }

func (o *page) section(title string) { fmt.Fprintf(o, "\n%s\n", printable(title)) }

// counted heads a list, which is never left blank.
func (o *page) counted(title string, count int) {
	if count == 0 {
		o.section(title)
		o.text("none")
		return
	}
	o.section(fmt.Sprintf("%s (%d)", title, count))
}

func (o *page) item(text string) { fmt.Fprintf(o, "  %s\n", printable(text)) }

func (o *page) text(text string) { o.indented("  ", text) }

// field prints a name and its values, one to a line.
func (o *page) field(name, value string) {
	lead := fmt.Sprintf("    %-13s ", name)
	for line := range strings.SplitSeq(strings.TrimRight(value, "\n"), "\n") {
		o.indented(lead, line)
		lead = strings.Repeat(" ", len(lead))
	}
}

// long prints a text of its own under a name.
func (o *page) long(name, text string) {
	if text != "" {
		o.field(name, "")
		o.indented("      ", text)
	}
}

func (o *page) indented(indent, text string) {
	for line := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		o.WriteString(strings.TrimRight(indent+printable(line), " ") + "\n")
	}
}

func (o *page) list(change ListChange) {
	for _, value := range change.Removed {
		o.field(change.Name, "- "+value)
	}
	for _, value := range change.Added {
		o.field(change.Name, "+ "+value)
	}
}

func (o *page) child(child Child, projectChecks int, full bool) {
	name := child.Key
	if child.Title != "" {
		name += "  " + child.Title
	}
	o.item(name)
	o.field("waits for", orNothing(child.WaitsFor))
	if len(child.PlansAfter) != 0 {
		o.field("plans after", orNothing(child.PlansAfter))
	}
	if paths := writes(child); len(paths) != 0 {
		o.field("may change", strings.Join(paths, "\n"))
	}
	switch {
	case child.ChecksInherited:
		o.field("checks", fmt.Sprintf("the Project's %d", projectChecks))
	case len(child.Checks) != 0:
		o.field("own checks", strings.Join(child.Checks, "\n"))
	}
	for _, line := range settingLines(child.Settings) {
		o.field("setting", line)
	}
	if full {
		o.long("goal", child.Goal)
		o.long("prompt", child.Prompt)
	}
}

func (o *page) request(request *Request) {
	if request == nil {
		return
	}
	o.section(fmt.Sprintf("Answers %s, who asked at %s to change revision %d", request.Actor, request.RequestedAt.UTC().Format(time.RFC3339), request.Revision))
	o.text(request.Feedback)
}

func (o *page) warnings(warnings []Warning) {
	if len(warnings) == 0 {
		return
	}
	o.counted("Look at this first", len(warnings))
	for _, warning := range warnings {
		message := warning.Message
		if warning.Child != "" {
			message = warning.Child + ": " + message
		}
		o.item("! " + message)
	}
}

func (o *page) approve(command string) {
	if command != "" {
		o.section("To approve exactly this revision")
		o.text(command)
	}
}

func otherRevisions(p *Plan) string {
	if len(p.Revisions) < 2 {
		return ""
	}
	return fmt.Sprintf(" (retained: %d to %d)", p.Revisions[0], p.Revisions[len(p.Revisions)-1])
}

func childTitle(mode string) string {
	if mode == "stages" {
		return "Nested Stages"
	}
	return "Tasks"
}

func hiddenText(mode string) string {
	if mode == "stages" {
		return "The goals of the nested Stages"
	}
	return "Task prompts"
}

func orNothing(values []string) string {
	if len(values) == 0 {
		return "nothing"
	}
	return strings.Join(values, ", ")
}

// printable keeps model-written text from steering the terminal.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return utf8.RuneError
		}
		return r
	}, text)
}
