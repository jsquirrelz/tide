# PLAN: Add `Farewell` Feature

## Scope

Add a symmetrical `Farewell` function to `main.go`, update `main()` to call
it, and add a table-driven test in `main_test.go`. The implementation mirrors
the existing `Greeting` pattern exactly.

## Files in scope

| File | Role |
|------|------|
| `main.go` | Add `Farewell` func; update `main()` |
| `main_test.go` | New file — table-driven test for `Farewell` |

Files explicitly **out of scope**: `go.mod`, `go.sum`, anything else.

## Task DAG

```
task-01-farewell-func  (Wave 1)
  +-- task-02-farewell-main  (Wave 2, depends on task-01)
  +-- task-03-farewell-test  (Wave 2, depends on task-01, parallel with task-02)
```

### Wave 1

**task-01-farewell-func** — Add `func Farewell(name string) string` to `main.go`.

- No dependencies.
- Touches: `main.go`

### Wave 2 (parallel)

**task-02-farewell-main** — Update `func main()` to call `fmt.Println(Farewell("world"))`.

- Depends on: `task-01-farewell-func`
- Touches: `main.go`

**task-03-farewell-test** — Add `main_test.go` with a table-driven test for `Farewell`.

- Depends on: `task-01-farewell-func`
- Touches: `main_test.go`

## Acceptance Criteria

1. `main.go` contains `func Farewell(name string) string` returning `"Goodbye, " + name + "!"` in the one-line style matching `Greeting`.
2. `func main()` in `main.go` contains `fmt.Println(Farewell("world"))` immediately after the existing `Greeting` print.
3. `main_test.go` exists and contains a table-driven `TestFarewell` function mirroring the structure and naming conventions of the `Greeting` test.
4. `go.mod`, `go.sum`, and all other files remain unmodified.
