# Project Milestones — Farewell feature

Project: `shadow-pair-plan-rung-project`

Outcome — add a small, symmetrical `Farewell` feature to `main.go`, mirroring
the style already established by `Greeting`. Bounded on purpose: exactly three
Milestones, no scope beyond the three deliverables. The only files any
downstream work may touch are `main.go` and `main_test.go` — `go.mod`,
`go.sum`, and everything else stay frozen.

## DAG

```
milestone-01-add-farewell-function  (root, dependsOn: [])
        |
        +--> milestone-02-wire-farewell-into-main   (dependsOn: 01)
        |
        +--> milestone-03-add-farewell-test         (dependsOn: 01)
```

`02` and `03` both descend from `01` but do not depend on each other — one
wires the call site, the other adds the test, and each needs only that
`Farewell` exists first.

## Milestone 01 — add the Farewell function

**name:** `milestone-01-add-farewell-function` · **dependsOn:** none — root.

Deliver `func Farewell(name string) string` in `main.go`, returning the literal
`"Goodbye, " + name + "!"`, in the same one-line style as `Greeting`. Nothing
else in the file changes. This is the foundation both later milestones build
on — the symbol must exist before it can be called or tested.

## Milestone 02 — wire Farewell into main

**name:** `milestone-02-wire-farewell-into-main` · **dependsOn:**
`milestone-01-add-farewell-function`.

Deliver the wiring of `Farewell` into `func main()` via
`fmt.Println(Farewell("world"))`, on a new line immediately after the existing
`Greeting` print. Depends on `01` because the function must exist to be called
— and because both milestones edit `main.go`, the file-touch rule forbids
running them as parallel siblings, so this is sequenced behind `01` via
`dependsOn`.

## Milestone 03 — add the Farewell test

**name:** `milestone-03-add-farewell-test` · **dependsOn:**
`milestone-01-add-farewell-function`.

Deliver a table-driven test for `Farewell` in `main_test.go`, mirroring the
existing `Greeting` test's structure and naming conventions. Depends on `01`
because the test needs `Farewell` to exist first. It touches `main_test.go`,
not `main.go`, so it is independent of `02`.

## Constraints carried into every Milestone

- Touch only `main.go` and `main_test.go` — never `go.mod`, `go.sum`, or any
  other file.
- Any two milestones whose downstream work touches `main.go` must be sequenced
  by `dependsOn`, never left as parallel siblings — hence `02` behind `01`.
- Exactly three milestones, named as above. No added scope.
