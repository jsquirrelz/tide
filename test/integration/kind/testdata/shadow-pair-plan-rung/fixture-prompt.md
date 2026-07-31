<!--
fixture-prompt.md — the milestone-level decomposition prompt BOTH
shadow-pair siblings receive verbatim (via tidepool-task.yaml's promptPath
artifact, rendered into milestone_planner.tmpl's "Original prompt:" section
— see internal/subagent/common/templates/milestone_planner.tmpl). Phase
57.1 plan 05 re-pointed this file in place from the phase-rung prompt
(decompose-into-Plans) to the milestone-rung prompt (decompose-into-Phases)
— see README.md "Reusing this fixture for another rung".

Deliberately small and bounded: cheap-tier-completable, cheaply judged by the
floor evaluator, and small enough that a future billable lap costs single
digits of dollars. Targets the demo-remote fixture module
(examples/tide-demo-fixture, cloned via examples/projects/medium's in-cluster
remote — see project.yaml) whose main.go currently defines only
`func Greeting(name string) string` — the SAME target repo/feature as the
phase-rung prompt, decomposed one level up (Phases, not Plans) so the three
prompts stay directly comparable across rungs.
-->

Decompose this milestone into Phases that add a small, symmetrical
`Farewell` feature to this repository's `main.go`, mirroring the style
already established by the existing `Greeting` function. The milestone's
Phase DAG must cover exactly these three named deliverables:

1. Phase `phase-01-add-farewell-function`: deliver `func Farewell(name
   string) string` in `main.go`, returning the literal string `"Goodbye, " +
   name + "!"`, in the same one-line style as `Greeting`.
2. Phase `phase-02-wire-farewell-into-main`: deliver the wiring of
   `Farewell` into `func main()` via `fmt.Println(Farewell("world"))` on a
   new line immediately after the existing `Greeting` print. Depends on
   `phase-01-add-farewell-function` (both phases' eventual work touches
   `main.go` — must be sequenced via `dependsOn`, not left as parallel
   siblings in the same wave).
3. Phase `phase-03-add-farewell-test`: deliver a table-driven test for
   `Farewell` in `main_test.go`, mirroring the existing `Greeting` test's
   structure and naming conventions. Depends on
   `phase-01-add-farewell-function` (needs `Farewell` to exist first).

Constraints:

- Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and
  `main_test.go` across the whole milestone.
- Respect the file-touch rule: any two Phases whose eventual Plan/Task work
  touches `main.go` must be sequenced via `dependsOn`, not left as parallel
  siblings in the same wave.
- Keep the decomposition to exactly 3 Phases, named as above. Do not add
  scope beyond the three deliverables above — this is a bounded comparison
  fixture, not an invitation to expand the feature.
