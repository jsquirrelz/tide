<!--
fixture-prompt.md — the plan-level decomposition prompt BOTH shadow-pair
siblings receive verbatim (via tidepool-task.yaml's promptPath artifact,
rendered into plan_planner.tmpl's "Original prompt:" section — see
internal/subagent/common/templates/plan_planner.tmpl). Reused unchanged by
plan 57-15's promotion lap and, with only the rung value changed elsewhere
in this directory, by Phase 57.1's remaining three rungs (this file itself
only changes if a rung needs a different artifact shape — see README.md).

Deliberately small and bounded: cheap-tier-completable, cheaply judged by
the floor evaluator, and small enough that the billable lap in plan 57-15
costs single digits of dollars. Targets the demo-remote fixture module
(examples/tide-demo-fixture, cloned via examples/projects/medium's in-cluster
remote — see project.yaml) whose main.go currently defines only
`func Greeting(name string) string`.
-->

Decompose this plan into Tasks that add a small, symmetrical `Farewell`
feature to this repository's `main.go`, mirroring the style already
established by the existing `Greeting` function. The task DAG must cover
exactly these three named deliverables:

1. Add `func Farewell(name string) string` to `main.go`, returning the
   literal string `"Goodbye, " + name + "!"`, written in the same one-line
   style as `Greeting`.
2. Update `func main()` to also call `fmt.Println(Farewell("world"))` on a
   new line immediately after the existing `Greeting` print.
3. Add a table-driven test for `Farewell` in `main_test.go`, mirroring the
   existing `Greeting` test's structure and naming conventions.

Constraints:

- Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and
  `main_test.go`.
- Respect the file-touch rule: any two tasks that both declare `main.go` in
  `filesTouched` must be sequenced via `dependsOn`, not left as parallel
  siblings in the same wave.
- Keep the decomposition to 2-3 tasks total. Do not add scope beyond the
  three deliverables above — this is a bounded comparison fixture, not an
  invitation to expand the feature.
