<!--
fixture-prompt.md — the REAL executor task BOTH shadow-pair siblings
receive verbatim (via tidepool-task.yaml's promptPath artifact, rendered
into task_executor.tmpl's prompt body — see
internal/subagent/common/templates/task_executor.tmpl). Phase 60 D-18: unlike
every planner-rung fixture's decompose-into-children prompt, this one is a
real small coding task with a deterministic gate command, so all four floor
dimensions (tool-loop, commit-protocol, diff-correctness, tool-error
recovery) produce real signal instead of a vacuous doc-edit.

Targets the SAME demo-remote fixture module (examples/tide-demo-fixture/,
cloned via examples/projects/medium's in-cluster remote — see project.yaml)
the plan-rung fixture's prompt also names: main.go currently defines only
func Greeting(name string) string plus a table-driven TestGreeting in
main_test.go. Deliberately small: cheap-tier-completable in one tool-loop
pass, cheaply verified by tidepool-task.yaml's gate command
(`go build ./... && go test ./...`), and small enough that a future
billable lap (plan 60-07) costs single digits of dollars.

The TDD instruction below (write the test FIRST, confirm it fails, THEN
implement) is deliberate, not incidental: it gives both siblings' own
tool loop a genuine failing-gate-command state to recover from before the
final passing commit — D-18's "tool-error recovery" dimension — without
hand-seeding a bug into the shared, permanent demo-remote git server (which
other fixtures also clone).
-->

You are working inside a tiny Go module (module `github.com/jsquirrelz/tide-demo-fixture`) whose `main.go` currently defines only `func Greeting(name string) string`, which returns the literal string `"Hello, " + name + "!"`, plus a table-driven `TestGreeting` in `main_test.go`.

Add a symmetrical `Farewell` feature, following test-driven development:

1. First, add a new test function `TestFarewell` to `main_test.go`, mirroring `TestGreeting`'s exact table-driven structure and naming conventions (a `cases` slice of `{name, in, want}` with subtests for `"alice"`, `"world"`, and `"empty"`). The `want` values must exercise `Farewell("Alice") == "Goodbye, Alice!"`, `Farewell("world") == "Goodbye, world!"`, and `Farewell("") == "Goodbye, !"`.
2. Run `go test ./...` and confirm it now fails to compile (the `Farewell` function does not exist yet) — this is expected at this point, not an error to work around by deleting the test.
3. Implement `func Farewell(name string) string` in `main.go`, in the same one-line style as `Greeting`, returning the literal string `"Goodbye, " + name + "!"`.
4. Update `func main()` to also call `fmt.Println(Farewell("world"))` on a new line immediately after the existing `Greeting` print.
5. Run `go build ./...` and `go test ./...` again and confirm both now pass, including the pre-existing `TestGreeting`.
6. Commit your changes.

Constraints:

- Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and `main_test.go`.
- Do not modify or remove `Greeting`, `TestGreeting`, or their existing behavior.
- Keep the change to exactly the `Farewell` feature described above — this is a bounded comparison fixture, not an invitation to expand scope.
