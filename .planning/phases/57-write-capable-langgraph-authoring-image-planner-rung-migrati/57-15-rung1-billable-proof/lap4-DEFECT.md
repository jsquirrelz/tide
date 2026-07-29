# Plan 57-15 Task 1 — Lap 4 (post-57-22/23, final-lap attempt) — DEFECT

**Date:** 2026-07-29, fresh `tide-test` kind cluster (images rebuilt from HEAD `8fdb5a08`;
`controller:test`, `tide-reporter:test`, `tide-langgraph-verifier:test` all confirmed carrying
the 57-20/22/23 fixes before dispatch). Both siblings ran `claude-sonnet-4-6` (production tier).

**Outcome: STOPPED before the floor verdict. The reduce FAILED with `WinnerCarriedNothing`.
This is NOT a candidate-quality failure — both siblings produced real, valid output. It is a
NEW winner-carrier plumbing defect that only surfaces now that 57-22/23 unmasked the shipped
path (the exact "wired but never ran the shipped path" class this milestone keeps hitting).**

## Ground truth (both siblings succeeded with real output)

- **s0 (CLI reference, `tide-claude-subagent:57-18`) — the deterministic quorum WINNER (index 0):**
  Succeeded. Committed a real plan decomposition to its own branch `tide/wt-9b468c18…`
  (commit `a3d5eea`): `PLAN.md` (60 lines) + `children/task-01-add-farewell.json`,
  `task-02-update-main.json`, `task-03-add-test.json` — **4 files, 93 insertions**, all three
  valid `kind: Task` CRDs. Its envelope `out.json` carries `childCount: null`, `ChildCRDs: []`
  (the CLI emits via the git-commit channel, not the envelope).
  Captured: `lap4-sibling-0-plan.md`, `lap4-sibling-0-children/`, `lap4-sibling-0-envelope-out.json`.

- **s1 (LangGraph candidate, `tide-langgraph-verifier:test`):** Succeeded. Envelope `out.json`
  carries `childCount: 2`, two valid schema-constrained `kind: Task` children
  (`lap4-sibling-1-children/`, `lap4-sibling-1-envelope-out.json`). The 57-20 emission fix holds;
  the 57-22 DEFECT-1 evaluator-read fix would read these correctly.

- Branch isolation held per-sibling: `lap4-sibling-branches.txt` (s0 branch advanced to `a3d5eea`;
  s1 branch at the run-branch base `d0bc03d`, empty by design — its product is in the envelope).

## Root cause (confirmed in code + runtime)

`cmd/tide-reporter/main.go:369,386` — the `--winner-carry --require-children` reporter that
`ensureRungWinnerCarried` (`internal/controller/tidepool.go:489`) dispatches materializes the
winner's children by reading the winner's **envelope** `out.json` `ChildCRDs` ONLY:

```go
outPath := filepath.Join(cfg.Workspace, "envelopes", cfg.TaskUID, "out.json")
...
if cfg.RequireChildren && len(envOut.ChildCRDs) == 0 {
    // "--require-children set but envelope carries zero child CRDs — refusing a silent zero-carry"
    return exitInvariant
}
```

The winner is the **CLI (Claude Code) sibling**, whose children live on its git worktree/commit
(`worktrees/<uid>/children/*.json`, committed as `a3d5eea`) — its envelope `ChildCRDs` is empty.
So `--require-children` trips → reporter exits invariant → Job `tide-reporter-winner-9b468c18…`
retried 3× → `BackoffLimitExceeded` → `ensureRungWinnerCarried` observes `isJobFailed` →
`carryFailedEmpty` → `failTidepoolWinnerCarriedNothing` fails the reduce.

Because `pickQuorumWinner` deterministically selects index 0 (= the CLI reference), **every
plan-rung shadow-pair hits this** now that 57-22 (reporter Job-name collision) and 57-23
(`--winner-carry` wiring) removed the earlier false-`carryDone` short-circuit that masked it.
Plan owns ZERO materialized winner children (`lap4-crd-state.txt`) — README step-9 assertion fails.

## The channel divergence (the thing a fix must reconcile)

`pkg/dispatch/envelope.go` treats `ChildCRDs` (populated from `envelopes/<uid>/children/*.json`)
as THE child channel; `len(ChildCRDs) == ChildCount` is the completeness invariant. The
LangGraph image writes children into that envelope channel. The CLI (Claude Code) sibling writes
+ commits children to its **git worktree** (`worktrees/<uid>/children/*.json`), and its
envelope-writer does not lift those into `ChildCRDs`. Consumers that read the envelope (the
winner-carry reporter here; the floor evaluator before the 57-22 fix) cannot see a CLI winner's
product.

## Candidate fix shapes (a gap-closure plan should choose deliberately — D-05, not decided here)

- **(A) Reporter dual-channel:** on the `--winner-carry` path, when the envelope `ChildCRDs` is
  empty, read the winner's committed `children/*.json` off its `tide/wt-<uid>` worktree (already
  mounted on the reporter's PVC). Targeted; fixes the winner-carrier only.
- **(B) Envelope-writer unifies the channel at the source:** the CLI sibling's envelope-writer
  populates `ChildCRDs` from the committed `children/*.json`, so `out.json` is uniform across
  images. Benefits every consumer (reporter, floor evaluator, winner-carrier) — likely the truer
  root fix.
- **(C) Scope winner-carry off shadow-pairs:** treat a shadow-pair reduce as evaluation-only
  (57-14's "trace-only" invariant) and skip 57-19 winner-carry when `ShadowPair` is set — nothing
  is integrated from an evaluation. Sidesteps the channel issue for shadow-pairs entirely.

## Disposition (D-05)

Per the plan's D-05 there is **no "stays CLI" outcome** and the floor is **not** relaxed. The plan
rung has not had a clean, complete lap: the shipped winner-carry path failed on a real defect
before any floor verdict was produced. Route to a gap-closure plan for the winner-carrier channel
fix, then re-lap 57-15. Cost this lap: **38¢** (`lap4-COST.md`; a floor — the LangGraph verifier
image never populates `EnvelopeOut.Usage`, tracked gap D-1).

## Bundle (this lap)

`lap4-sibling-0-plan.md`, `lap4-sibling-0-children/`, `lap4-sibling-0-envelope-out.json`,
`lap4-sibling-1-children/`, `lap4-sibling-1-envelope-out.json`, `lap4-sibling-branches.txt`,
`lap4-envelopes.txt`, `lap4-reduce-failure.txt`, `lap4-crd-state.txt`, `lap4-manager.log`
(secret-scanned: 0 matches), `lap4-COST.md`.
