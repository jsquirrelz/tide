<!--
fixture-prompt.md — the project-level decomposition prompt BOTH
shadow-pair siblings receive verbatim (via tidepool-task.yaml's promptPath
artifact, rendered into project_planner.tmpl's "Original prompt (the project
outcome):" section — see
internal/subagent/common/templates/project_planner.tmpl). Phase 57.1 plan 07
re-pointed this file in place from the milestone-rung prompt
(decompose-into-Phases) to the project-rung prompt (decompose-into-Milestones)
— see README.md "Reusing this fixture for another rung".

Deliberately small and bounded: cheap-tier-completable, cheaply judged by the
floor evaluator, and small enough that a future billable lap costs single
digits of dollars. Targets the demo-remote fixture module
(examples/tide-demo-fixture, cloned via examples/projects/medium's in-cluster
remote — see project.yaml) whose main.go currently defines only
`func Greeting(name string) string` — the SAME target repo/feature as the
milestone-rung prompt, decomposed one level up (Milestones, not Phases) so
the four rungs' prompts stay directly comparable.
-->

Decompose this project outcome into Milestones that add a small, symmetrical
`Farewell` feature to this repository's `main.go`, mirroring the style
already established by the existing `Greeting` function. The project's
Milestone DAG must cover exactly these three named deliverables:

1. Milestone `milestone-01-add-farewell-function`: deliver `func Farewell(name
   string) string` in `main.go`, returning the literal string `"Goodbye, " +
   name + "!"`, in the same one-line style as `Greeting`.
2. Milestone `milestone-02-wire-farewell-into-main`: deliver the wiring of
   `Farewell` into `func main()` via `fmt.Println(Farewell("world"))` on a
   new line immediately after the existing `Greeting` print. Depends on
   `milestone-01-add-farewell-function` (both milestones' eventual work
   touches `main.go` — must be sequenced via `dependsOn`, not left as
   parallel siblings).
3. Milestone `milestone-03-add-farewell-test`: deliver a table-driven test
   for `Farewell` in `main_test.go`, mirroring the existing `Greeting` test's
   structure and naming conventions. Depends on
   `milestone-01-add-farewell-function` (needs `Farewell` to exist first).

Constraints:

- Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and
  `main_test.go` across the whole project.
- Respect the file-touch rule: any two Milestones whose eventual downstream
  work touches `main.go` must be sequenced via `dependsOn`, not left as
  parallel siblings.
- Keep the decomposition to exactly 3 Milestones, named as above. Do not add
  scope beyond the three deliverables above — this is a bounded comparison
  fixture, not an invitation to expand the feature.
