# Plan 60-07 Task 1 — Re-lap 2 (post-60-08 fix) — RESULT

**Date:** 2026-08-03
**Cluster:** fresh `tide-test` (kind — old lap-1 cluster torn down first per the sanctioned
clean-rerun sequence, all lap-1 evidence already committed on `main`). Rebuilt from
worktree HEAD `1457eeb2` (60-08 merged) via `make test-int-kind-prep`. **LEFT UP** at
the state below for operator inspection.
**Spend:** **$0.36 tracked** (`Project.Status.Budget.CostSpentCents`), well under the
$5.00 `absoluteCapCents` cap. Real `ANTHROPIC_API_KEY` from `~/.tide/anthropic.key`
(never committed/echoed — only its byte length, 108, confirmed).

## Outcome: NO FLOOR VERDICT PRODUCED — a pre-existing, Phase-60-unrelated infra bug
## (fixture-seeding `.dockerignore` scoping) blocked the reduce before the floor
## evaluator could ever be dispatched. Root-caused below; NOT fixed, NOT re-lapped
## again this session, per this continuation's explicit instruction.

## Pre-spend gate (confirmed BEFORE any billable dispatch)

All code-bearing images rebuilt from this worktree's HEAD (`1457eeb2`, 60-08 merged)
via `make test-int-kind-prep`, after tearing down the stale `tide-test` cluster and
killing ~65 stuck `docker-credential-desktop get` processes (same pre-existing
Docker Desktop `credsStore` hang documented in `deferred-items.md`; this time the
normal `~/.docker/config.json` was used — NOT a stripped `DOCKER_CONFIG`, because
that broke buildx/cli-plugins discovery and fell back to the legacy builder, which
cannot resolve `--platform=$BUILDPLATFORM` — a new deviation worth recording: kill
the stuck credential-helper processes, but do NOT redirect `DOCKER_CONFIG` away from
`~/.docker/`).

- `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` — confirmed `go version` prints
  `go1.26.5` inside the image (`docker run --rm --entrypoint go ... version`), uid
  1000, `GOTOOLCHAIN=local`, and a real `go test ./...` against the 60-08 stdlib-only
  smoke fixture (`cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/`) passes
  (`ok tide-langgraph-verifier-go-toolchain-smoke 0.012s`) — the Go toolchain layer is
  live in-image, not just in the Dockerfile source.
- `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` also confirmed to carry 60-08's
  `RunEvidence.Commands` instrumentation (`grep -n reset_command_trace|drain_command_trace|_record_command_trace`
  in `/app/verifier/tools.py` → 9 matches; `__main__.py` drains at lines 339/621).
- `controller:test` — confirmed to carry the winner-carry mechanism (`docker cp` the
  `/manager` binary out; `strings | grep -c ensureRungWinnerCarried` → 14,
  `resolveRungWinnerParent` → 3, `WinnerCarriedNothing` → 5 — matching lap-1's own
  14-occurrence figure exactly, i.e. compiled in, not a stale binary; the literal
  string `carryViaBranch` itself returns 0 because it's a fully-inlined unexported
  `iota` constant with no runtime/DWARF representation — a documentation nit in
  lap-1's own RESULT.md, not a real discrepancy).
- All 10 images fresh-built + `kind load docker-image`'d into a **freshly created**
  `tide-test` cluster (`kind delete cluster --name tide-test` ran first; `kind get
  clusters` → "No kind clusters found" confirmed before rebuild).

## Cluster setup (identical recipe to lap 1)

`make install` (CRDs) + cert-manager v1.20.2 + `helm upgrade --install tide
charts/tide` with the same `--set` list as `test/integration/kind/suite_test.go`'s
`helmControllerArgs()` (every code-bearing image repointed at its kind-loaded `:test`
tag, `subagent.defaults.image`=stub for rogue-hierarchy-dispatch containment,
**no stub override on `images.tideLanggraphVerifier`** — this lap needs the REAL
image for both the LangGraph sibling and the floor evaluator), `dashboard.enabled=false`,
`--wait --timeout 5m`. `examples/projects/medium`'s namespace/PVC/init-Job/
git-http-server (steps 1-2-3-5-6, in order, step 4/7-9 skipped — reuses only the git
remote infra, same as lap 1). Fixture apply per `shadow-pair-task-rung/README.md`
steps 2-7 with the real key swapped into `tide-provider-secret` post-apply (confirmed
108 bytes). Pre-flight credit-balance check: a throwaway `curlimages/curl` Pod POSTed
`https://api.anthropic.com/v1/messages` directly with the real key — **HTTP 200**.

## Rogue-Job mitigation — applied PROACTIVELY this lap (deferred-items.md recipe)

Unlike lap 1 (which caught the rogue Task reactively, ~40s after it started
spending), this lap ran a scripted background watcher (`/tmp/rogue-job-watch.sh`,
polling every 3s) from immediately after `project.yaml` was applied through fixture
step 7. It deletes (a) any `role=planner` Job in the fixture namespace and (b) any
`role=executor,level=task` Job whose `task-uid` label is not in an allowlist (the
fixture's own two tidepool sibling UIDs, written the moment `tidepool-task.yaml` was
applied and the siblings' real UIDs were known). This lap's rogue chain fired
IDENTICALLY to lap 1's (a stub phase-level planner Job, then a stub plan-level
planner Job, then — this time — a stub **project**-level planner Job as well, all
$0) and the watcher deleted all three within its 3s poll interval, before any could
cascade into a rogue Task on the real image. See `rogue-job-watch-summary.log`. No
rogue Task fired this lap (a $0 improvement over lap 1's ~40s reactive window, though
not something this lap's evidence can prove is causal — the rogue chain is
apparently nondeterministic in exactly how far it descends).

## Task 1 — s0 (CLI reference) succeeded identically to lap 1; s1 (LangGraph) BLOCKED

- **s0 (CLI, quorum candidate, index 0):** `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`.
  Committed `e8b67d0` ("tide: task 939f6a45-... authored") on
  `tide/wt-939f6a45-afb8-45a9-bcee-6628596e5d9c` — **54 insertions across `main.go`
  (+6) and `main_test.go` (+48)**, byte-identical shape to both lap 1's s0 AND this
  lap's own s1 diff-shape expectation. Task `Succeeded`. See `sibling-branches.txt`.
- **s1 (LangGraph candidate, index 1):** `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`.
  Task `Failed`, `exitCode=1`, `terminalReason: blocked`,
  `reason: "declared-output-paths-violation: go.mod; tide-demo-fixture not in
  DeclaredOutputPaths ['main.go', 'main_test.go']"`. **Zero commits on its own
  `tide/wt-ad13f8e4-...` branch** (still at the base "Initial fixture content"
  commit) — the fail-closed write-scope guard (Phase 50's `TerminalReason` enum,
  D-06/D-09 doctrine) correctly blocked the dispatch BEFORE any commit, exactly as
  designed. See `sibling-s1.yaml`, `sibling-s1-out.json`,
  `sibling-s1-termination-message.txt`.

## Reduce did NOT converge — 1/2 < minSuccess=2, no SystemExperiment applied

```
shadow-pair-task-rung-reduce: Failed / TidepoolGroupFailed
  message: "tidepool group failed: 1/2 sibling(s) succeeded, below reduce.minSuccess=2"
```

Because the reduce never converged, `system-experiment.yaml` (README step 8, which
derives `spec.baseline.ref` from the CLI sibling's branch AFTER both siblings reach a
terminal phase) was never applied — **no floor evaluator ever dispatched, no
GateDecision was ever produced this lap.** This is a different, earlier failure mode
than lap 1's REPAIRABLE (which DID reach a floor verdict, just a non-clearing one).

## ROOT CAUSE (fully confirmed, three independent lines of evidence)

**The demo-remote git repo this fixture's siblings work against was seeded missing
`go.mod`, `go.sum`, and `main_test.go` — a pre-existing, Phase-60-unrelated
`.dockerignore` scoping bug, now newly EXPOSED (not created) by 60-08's Go toolchain
addition.**

1. **The seeded repo's actual tree** (`git ls-tree -r 025111b --name-only` against
   the project's own cloned bare mirror, commit `025111b "Initial fixture content
   (Phase 5 D-B3)"` — the common ancestor of every branch including both siblings')
   contains **only `main.go`**. See `sibling-branches.txt`.
2. **The shipped `tide-demo-init:1.0.0` binary's own embedded `embed.FS`** (extracted
   live via `docker cp` + `strings | grep -o 'fixture/[...]\.\(go\|mod\|sum\|txt\|md\)'`)
   contains **only `fixture/main.go`** — confirming the binary itself never had
   `go.mod`/`go.sum`/`main_test.go` compiled in, it's not a runtime extraction bug.
   See `embedded-fixture-filenames.txt`.
3. **The repo-root `.dockerignore`** (`dockerignore-snapshot.txt`) is deny-by-default
   (`**`) and re-includes Go source in two rules that do NOT cover this image's own
   `COPY examples/tide-demo-fixture/ cmd/tide-demo-init/fixture/` step
   (`images/tide-demo-init/Dockerfile:35`):
   - `!**/*.go` followed immediately by `**/*_test.go` (a repo-wide re-exclusion) —
     strips `examples/tide-demo-fixture/main_test.go` from EVERY image's build
     context, including this one, which specifically needs it verbatim (unlike every
     OTHER image, which legitimately wants `_test.go` excluded from ITS OWN source).
   - `!go.mod` / `!go.sum` are root-anchored (no `**/` prefix), so they re-include
     only the repo-root `go.mod`/`go.sum` (which the Dockerfile's earlier
     `COPY go.mod go.sum ./` step already handles) — they do NOT re-include the
     nested `examples/tide-demo-fixture/go.mod`/`go.sum` the fixture-seeding COPY
     step needs.
   The Dockerfile's own shim-rename logic (`go.mod`→`go.mod.txt`,
   `go.sum`→`go.sum.txt`, reversed by `main.go`'s `restoreShimmedName` at unpack
   time) is correctly designed and would work — IF the files ever reached the build
   context. They never do. `examples/tide-demo-fixture/`'s actual on-disk contents
   (`sot-fixture-dir-listing.txt`) DO have `go.mod`, `go.sum`, `main_test.go`,
   `README.md`, `main.go` — the SOT is intact; only the Docker build context view of
   it is silently truncated.

**Why this only surfaced now, not at lap 1 or at the fixture's original authoring
(Phase 5 D-B3) or at any prior fixture reuse (examples/projects/medium,
shadow-pair-plan-rung, etc.):** the CLI sibling (`claude -p --bare` under
`--permission-mode acceptEdits`, per this repo's own CLAUDE.md note "Write/Edit
auto-approved, Bash not") never invokes `go build`/`go test` itself — it just
writes `main.go`/`main_test.go` directly via Write/Edit tool calls, so it never
discovers the repo has no `go.mod`. Every OTHER fixture that reuses this same
demo-remote (`examples/projects/medium`, `shadow-pair-plan-rung`) dispatches
DECOMPOSITION prompts (planner roles), never a real `go build`/`go test` against
`main.go` itself. This fixture's own `fixture-prompt.md` is the FIRST prompt in the
whole ladder that explicitly instructs the agent to "Run `go test ./...`" /
"Run `go build ./...` and `go test ./...` again" as literal steps — and until
60-08, the LangGraph image had no `go` binary to run them with (lap 1's own
`fixture_gate_command_result` finding: exit 127, "command not found" — the same
symptom, at the EVALUATOR level rather than the CANDIDATE level). Now that the image
has a real toolchain (60-08), the LangGraph candidate's own agent loop follows the
prompt's literal instruction, discovers the repo doesn't build, and reasonably
attempts a fix (`go mod init` — inferred from the violated paths `go.mod` +
`tide-demo-fixture`, the latter almost certainly the default `go build` output
binary name matching the checkout directory / module name once `go mod init`
succeeded) — which is explicitly forbidden by the SAME prompt's own constraints
("Do not modify `go.mod`, `go.sum`, or any file other than `main.go` and
`main_test.go`"). The fixture-prompt's own instructions are now self-contradictory
against the ACTUAL (buggy) repo state: it tells the agent to prove `go build`/
`go test` pass, against a repo that cannot pass either command without a `go.mod`
the agent is simultaneously forbidden from creating.

**This is genuinely two candidate fix shapes, not a same-file patch — Rule 4
territory, matching this project's own established precedent (57-15/60-07's own
"root-cause, surface at the checkpoint, don't fix-and-relap inline" doctrine):**

- **(a) Fix the `.dockerignore` scoping** (add `!examples/tide-demo-fixture/**` or
  equivalent, restoring the Dockerfile's own already-correct shim-rename design) —
  this closes the gap at its true root and makes `tide-demo-init` faithfully
  reproduce its SOT, which is arguably a correctness bug regardless of Phase 60
  (silently shipping an incomplete Go module fixture). Blast radius: only
  `tide-demo-init`'s own build context view changes; every other image's context is
  unaffected (the added re-include is scoped to `examples/tide-demo-fixture/`
  specifically).
- **(b) Narrow the fixture-prompt's own literal instructions** so the LangGraph
  candidate isn't directed to run `go build`/`go test` against a repo state the
  fixture doesn't actually guarantee — e.g. soften "Run `go test ./...`" to
  "you MAY run..." or drop the explicit build-command steps entirely and rely
  solely on the EVALUATOR's own `verification.gateCommand` (external, read-only) to
  supply the tool-error-recovery signal instead of the candidate's own self-check.

Both are plan-file/Dockerfile changes outside this session's declared scope
(the plan's Task 1 `<files>` only names `check_promotion.py`), and this
continuation's own instruction is explicit: **"do NOT fix inline, do NOT re-lap
again — report."** Logged to `deferred-items.md` as a new, Phase-60-scoped-but-not-
Phase-60-caused finding for the operator's explicit direction.

## Per D-15 — no self-approval, no floor relaxation, no "stays CLI"

No `tide approve --system` was run (there is no `SystemExperiment` object to approve
— none was ever applied this lap). No CRD was patched toward approval. No "stays
CLI" outcome was recorded.
`Project.Spec.Subagent.Levels.task.image` remains
`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (unchanged, confirmed live).

## Cluster left up

Per this continuation's own instruction, the `tide-test` cluster is **left running**
at this state (reduce `Failed`/`TidepoolGroupFailed`, s0's real branch intact, s1's
real branch intact at its base commit, no `SystemExperiment` object, no promotion
applied) for operator inspection.

## Evidence index

- `sibling-s0.yaml`, `sibling-s1.yaml`, `reduce-task.yaml` — full Task CRD captures
- `sibling-s1-out.json`, `sibling-s1-termination-message.txt` — s1's envelope +
  container termination message (the `declared-output-paths-violation` detail)
- `sibling-branches.txt` — both siblings' branch git-log/git-show + the seeded base
  repo's own tree listing (proves it has only `main.go`)
- `embedded-fixture-filenames.txt` — the shipped `tide-demo-init:1.0.0` binary's own
  embedded `embed.FS` file list (proves the seeding bug is build-time, not runtime)
- `dockerignore-snapshot.txt` — the repo-root `.dockerignore` at the time of this lap
- `sot-fixture-dir-listing.txt` — `examples/tide-demo-fixture/`'s actual on-disk
  contents (proves the SOT itself is intact; only the Docker build context view is
  truncated)
- `demo-remote-init-job.log` — the seeding Job's own stdout (`OK: bootstrapped...`,
  no error — it succeeded at seeding exactly what it was given, which was already
  incomplete by the time it reached the image)
- `final-object-listing.txt` — full namespace object listing at capture time
- `final-budget.json` — `Project.Status.Budget` at capture time ($0.36)
- `rogue-job-watch-summary.log` — the proactive watcher's delete actions (planner
  Jobs only this lap; no rogue Task)
- `uids.txt` — project/plan/sibling/reduce UIDs used to derive branch names and
  envelope paths

## Self-Check

- `test -f .../60-07-billable-proof/relap-2/RESULT.md` → FOUND (this file)
- `test -f .../60-07-billable-proof/check_promotion.py` → FOUND (from lap 1, unchanged)
- `grep -qiE 'blocked|Failed' RESULT.md` → matches (multiple occurrences; no
  APPROVED/REPAIRABLE/BLOCKED GateDecision exists this lap because no floor
  evaluator ever dispatched — this is a materially different, earlier-stage outcome
  than lap 1's REPAIRABLE, documented explicitly above rather than force-fit into
  the three-value verdict vocabulary)
