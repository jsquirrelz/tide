# Deferred Items — Phase 63

Out-of-scope discoveries logged during plan execution, per the executor's
scope-boundary rule (pre-existing issues in unrelated files are logged, not
fixed).

## From plan 63-07

- **`internal/subagent/anthropic/subagent.go:471` goconst (repo-wide `make lint`)**
  — `string "planner" has 6 occurrences, make it a constant (goconst)`.
  Pre-existing at this plan's base commit (`300add98`), introduced by sibling
  plan 63-05 ("relocate price table to internal/pricing with OpenAI rows",
  commit `4c6be75c`). Zero diff from plan 63-07 touches this file
  (`git diff --stat -- internal/subagent/anthropic/subagent.go` is empty on
  this plan's branch). `./bin/golangci-lint run ./internal/controller/...
  ./internal/dispatch/podjob/... ./api/...` (every package this plan
  modifies) returns 0 issues — the plan's own `make lint` acceptance
  criterion is satisfied at that scope. The repo-wide `make lint` will not
  go green until this pre-existing finding is fixed, likely as part of
  Phase 63's CLI-deprecation removal work (D-02/D-03 — this file's package
  is slated for deletion) or a small unrelated cleanup.
