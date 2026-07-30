# Plan: Add Farewell Feature

## Overview

Adds a symmetrical `Farewell` feature to `main.go` and `main_test.go`,
mirroring the style established by the existing `Greeting` function.

## Deliverables

1. `func Farewell(name string) string` added to `main.go` returning
   `"Goodbye, " + name + "!"` in the same one-liner style as `Greeting`.
2. `func main()` updated to call `fmt.Println(Farewell("world"))` on a new
   line immediately after the existing `Greeting` print.
3. A table-driven test for `Farewell` added to `main_test.go`, mirroring
   the `Greeting` test's structure and naming conventions.

## Task DAG

```
task-01-farewell-impl  ──► task-02-farewell-test
```

### Wave 0 (independent)

| Task | Files Touched | Description |
|------|---------------|-------------|
| `task-01-farewell-impl` | `main.go` | Add `Farewell` func + update `main()` |

### Wave 1 (depends on Wave 0)

| Task | Files Touched | Description |
|------|---------------|-------------|
| `task-02-farewell-test` | `main_test.go` | Table-driven test for `Farewell` |

## Constraints

- `go.mod`, `go.sum`, and all other files remain untouched.
- Both deliverables that touch `main.go` (items 1 and 2) are combined into
  `task-01-farewell-impl` to satisfy the file-touch rule.
- `task-02-farewell-test` declares `dependsOn: [task-01-farewell-impl]` for
  logical sequencing (test mirrors the confirmed implementation).

## Acceptance Criteria

- `main.go` contains `func Farewell(name string) string` returning
  `"Goodbye, " + name + "!"` as a one-liner.
- `main.go`'s `func main()` calls `fmt.Println(Farewell("world"))` on the
  line immediately following `fmt.Println(Greeting("world"))`.
- `main_test.go` contains a table-driven test function for `Farewell` whose
  structure mirrors the existing `Greeting` test.
