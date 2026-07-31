<!--
fixture-prompt.md — the phase-level decomposition prompt BOTH shadow-pair
siblings receive verbatim (via tidepool-task.yaml's promptPath artifact,
rendered into phase_planner.tmpl's "Original prompt:" section — see
internal/subagent/common/templates/phase_planner.tmpl). Phase 57.1 plan 03
re-pointed this file in place from the plan-rung prompt (decompose-into-Tasks)
to the phase-rung prompt (decompose-into-Plans) — see README.md "Reusing this
fixture for another rung".

Deliberately small and bounded: cheap-tier-completable, cheaply judged by the
floor evaluator, and small enough that a future billable lap costs single
digits of dollars. Targets the demo-remote fixture module
(examples/tide-demo-fixture, cloned via examples/projects/medium's in-cluster
remote — see project.yaml) whose main.go currently defines only
`func Greeting(name string) string` — the SAME target repo/feature as the
plan-rung prompt, decomposed one level up (Plans, not Tasks) so the two
prompts stay directly comparable across rungs.
-->

Decompose this phase into Plans that add a small, symmetrical `Farewell`
feature to this repository's `main.go`, mirroring the style already
established by the existing `Greeting` function. The phase's Plan DAG must
cover exactly these three named deliverables:

1. Plan `plan-01-add-farewell-function`: add `func Farewell(name string)
   string` to `main.go`, returning the literal string `"Goodbye, " + name +
   "!"`, written in the same one-line style as `Greeting`. filesTouched:
   `[main.go]`.
2. Plan `plan-02-wire-farewell-into-main`: update `func main()` to also call
   `fmt.Println(Farewell("world"))` on a new line immediately after the
   existing `Greeting` print. Depends on `plan-01-add-farewell-function`
   (both touch `main.go` — must be sequenced via `dependsOn`, not left as
   parallel siblings in the same wave). filesTouched: `[main.go]`.
3. Plan `plan-03-add-farewell-test`: add a table-driven test for `Farewell`
   in `main_test.go`, mirroring the existing `Greeting` test's structure and
   naming conventions. Depends on `plan-01-add-farewell-function` (needs
   `Farewell` to exist first). filesTouched: `[main_test.go]`.

Constraints:

- Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and
  `main_test.go` across the whole phase.
- Respect the file-touch rule: any two Plans that both declare `main.go` in
  `filesTouched` must be sequenced via `dependsOn`, not left as parallel
  siblings in the same wave.
- Keep the decomposition to exactly 3 Plans, named as above. Do not add
  scope beyond the three deliverables above — this is a bounded comparison
  fixture, not an invitation to expand the feature.
