# Plan: Add Farewell Feature

**Plan name:** shadow-pair-plan-rung-plan
**Scope:** `main.go`, `main_test.go`
**Constraint:** Do not touch `go.mod`, `go.sum`, or any other file.

---

## Objective

Extend the demo-remote fixture module with a symmetrical `Farewell` function that
mirrors the style of the existing `Greeting` function, wire it into `main()`, and
cover it with a table-driven test.

---

## Deliverables

| # | Deliverable | File | Task |
|---|------------|------|------|
| 1 | `func Farewell(name string) string` one-liner | `main.go` | task-01-add-farewell |
| 2 | `fmt.Println(Farewell("world"))` in `main()` | `main.go` | task-02-update-main |
| 3 | Table-driven test for `Farewell` | `main_test.go` | task-03-add-test |

---

## Task DAG

Wave 0: `task-01-add-farewell`
Wave 1: `task-02-update-main`, `task-03-add-test` (disjoint files, safe parallel)

task-01-add-farewell has no dependencies.
task-02-update-main depends on task-01-add-farewell (same file, serialised).
task-03-add-test depends on task-01-add-farewell (tests the new function).

---

## File-Touch Ownership

| File | Owner Tasks |
|------|-------------|
| `main.go` | task-01-add-farewell then task-02-update-main (sequenced via dependsOn) |
| `main_test.go` | task-03-add-test |

No concurrent-wave tasks share a file path — file-touch rule satisfied.

---

## Acceptance Criteria

### task-01-add-farewell
- `main.go` contains a one-liner `func Farewell(name string) string` returning `"Goodbye, " + name + "!"`.
- Style matches the existing `Greeting` function.

### task-02-update-main
- `func main()` in `main.go` calls `fmt.Println(Farewell("world"))` immediately after the existing `Greeting` print.

### task-03-add-test
- `main_test.go` exists and contains a table-driven `TestFarewell` that mirrors `TestGreeting`.
- File is valid Go.
