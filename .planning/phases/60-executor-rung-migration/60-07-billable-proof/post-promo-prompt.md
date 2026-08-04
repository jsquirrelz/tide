You are working inside a tiny Go module (module `github.com/jsquirrelz/tide-demo-fixture`) whose `main.go` currently defines `func Greeting(name string) string`, which returns the literal string `"Hello, " + name + "!"`, plus a table-driven `TestGreeting` in `main_test.go`.

Add a symmetrical `Salutation` feature, following test-driven development:

1. First, add a new test function `TestSalutation` to `main_test.go`, mirroring `TestGreeting`'s exact table-driven structure and naming conventions (a `cases` slice of `{name, in, want}` with subtests for `"alice"`, `"world"`, and `"empty"`). The `want` values must exercise `Salutation("Alice") == "Hey there, Alice!"`, `Salutation("world") == "Hey there, world!"`, and `Salutation("") == "Hey there, !"`.
2. Run `go test ./...` and confirm it now fails to compile (the `Salutation` function does not exist yet) — this is expected at this point, not an error to work around by deleting the test.
3. Implement `func Salutation(name string) string` in `main.go`, in the same one-line style as `Greeting`, returning the literal string `"Hey there, " + name + "!"`.
4. Update `func main()` to also call `fmt.Println(Salutation("world"))` on a new line immediately after the existing `Greeting` print.
5. Run `go build ./...` and `go test ./...` again and confirm both now pass, including the pre-existing `TestGreeting`.
6. Commit your changes.

Constraints:

- Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and `main_test.go`.
- Do not modify or remove `Greeting`, `TestGreeting`, or their existing behavior.
- Keep the change to exactly the `Salutation` feature described above — this is a bounded comparison fixture, not an invitation to expand scope.
