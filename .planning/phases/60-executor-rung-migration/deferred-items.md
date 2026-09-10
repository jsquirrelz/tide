# Phase 60 — Deferred Items

## Plan 60-01: pre-existing `make lint` goconst failure (out of scope)

**Finding:** `make lint` fails with:
```
internal/controller/span_emission.go:208:10: string `executor` has 3 occurrences, make it a constant (goconst)
```

**Verified pre-existing, unrelated to plan 60-01's diff:**
- `git diff a10a65f6..HEAD -- internal/controller/task_controller.go internal/controller/tidepool.go internal/controller/git_writer.go` (the three files plan 60-01 modified) shows ZERO new `"executor"` string-literal additions in non-test code.
- The literal `"executor"` appears as a real (non-comment, non-test) Go string
  in at least 8 locations across 7 different packages, none touched by this
  plan: `internal/controller/span_emission.go:208`,
  `internal/controller/task_controller.go:2616` (pre-existing, unchanged by
  this plan), `pkg/dispatch/envelope.go:283`, `cmd/manager/main.go:461`,
  `cmd/stub-subagent/main.go:153,835`, `internal/dispatch/podjob/jobspec.go:430`,
  `internal/dispatch/podjob/caps.go:36`.
- `.golangci.yml`'s goconst config already excludes `_test\.go` paths — the
  two new `"executor"` literals plan 60-01's Task 2 test adds
  (`task_controller_extracted_test.go:781-782`) are correctly excluded and
  do not contribute to this finding.

**Why not fixed in-plan:** a proper fix (extracting a shared constant) spans
7 unrelated packages this plan's `files_modified` list never named
(`internal/dispatch/podjob`, `internal/pool`, `cmd/manager`,
`cmd/stub-subagent`, `pkg/dispatch`) — out of scope per the executor's scope
boundary ("only auto-fix issues directly caused by the current task's
changes"). Recommend a follow-up quick task or phase-60 gap plan that
introduces one shared `RoleExecutor` (or similar) constant and updates all
~8 call sites in one commit.

**Impact on this plan's own verification:** every task-level `<verify>`
automated check for plan 60-01 passes (Tasks 1-3, confirmed individually).
The plan-level `<verification>` block's `make lint` line is the only
failing item, and it fails for a reason wholly outside this plan's diff.

## Pre-existing, out-of-scope build failure (60-03)

`go build ./...` at the repo root fails on `cmd/tide-demo-init/main.go:112:12: pattern
all:fixture: no matching files found` — a `go:embed all:fixture` directive whose
`fixture/` directory is absent from this worktree checkout. Confirmed pre-existing and
unrelated to plan 60-03's diff:

- `cmd/tide-demo-init/main.go` was last touched by commit `25fce55c` ("fix(15): enable
  anonymous http receive-pack on the demo git server"), unrelated to Phase 60.
- Plan 60-03 touches only `internal/subagent/common/{prompt_templates.go,templates/system_shadow_executor.tmpl}`
  and `internal/systemloop/{evaluator_prompt.go,evaluator_prompt_test.go}`.
- Scoped build (`go build ./internal/... ./api/... ./pkg/...`) succeeds cleanly (exit 0),
  satisfying this plan's own task-level `go build ./internal/...` verification.

Not fixed per the executor's scope boundary (out-of-scope discovery, pre-existing in an
unrelated file). Left for the phase's overall `<verification>` step or a future plan to
address if it blocks a full `go build ./...` gate.

## Pre-existing envtest infra gap (60-03)

`go test ./internal/systemloop/...` (the Ginkgo `TestSystemloop` suite, distinct from the
plain `go test` `TestRenderExecutorShadowFloorPrompt` this plan adds) fails its
`BeforeSuite` with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory`
— the envtest binary bundle is not installed in this sandbox/worktree. Confirmed
unrelated to plan 60-03's diff (the plain, non-Ginkgo
`TestRenderExecutorShadowFloorPrompt` this plan adds passes standalone via
`go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt`). Not
fixed — installing envtest binaries is an environment-provisioning concern outside this
plan's file scope.

## Plan 60-07 Task 1: evaluator image has no Go toolchain (root cause of the REPAIRABLE floor verdict)

**Finding:** `cmd/tide-langgraph-verifier/Dockerfile` is deliberately built `FROM
python:3.13-slim-bookworm` with only `git` installed — its own header comment states
"Single-stage: no Go build stage needed ... this image is pure Python." The executor
floor evaluator's `executor_evidence.py` runs the fixture's gate command
(`go build ./... && go test ./...`) via `subprocess.run(..., shell=True, cwd=<sibling
worktree>)` inside THIS image. With no `go` binary on `PATH`, the shell reports "command
not found" (exit code 127), which the mechanical PASS/FAIL check correctly (per its own
fail-closed design, D-06/D-09) reads as FAIL — a hard `blocker`-severity finding on the
`fixture_gate_command_result` dimension, which alone is enough to keep the floor verdict
at `REPAIRABLE` regardless of the candidate's actual code quality. The evaluator's own
separate `diff_functional_correctness` finding (advisory, high confidence) independently
confirms the LangGraph candidate's real diff is correct and complete — this is an
infrastructure gap in the evaluator's own execution environment, not a candidate defect.

**Verified live:** plan 60-07 Task 1's real billable N=2 shadow-pair lap on the
production tier (`ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, evaluator Job
`tide-verifier-system-4ff37d36-...-1`) — full evidence at
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/RESULT.md` and
`floor-verdict.json`.

**Not fixed in-plan** (Rule 4 territory / precedent from the 57-15 cascade — root-cause,
then route to a SEPARATE gap-closure plan + a fresh re-lap session, never
fix-and-immediately-relap inline within the same billable session): adding a Go
toolchain to `cmd/tide-langgraph-verifier/Dockerfile` reverses a documented,
deliberate "pure Python, no Go build stage" design choice and touches a shipped
component image's supply chain — a decision the operator should confirm before more
billable spend, surfaced at plan 60-07's Task 2 SYS-01 checkpoint rather than silently
reversed mid-lap. **Recommended follow-up:** a gap-closure plan (mirroring 57-20's
shape) that either (a) adds a Go toolchain layer to the evaluator image (matches this
repo's own primary/likely-sole target language for the foreseeable future), or (b)
some narrower alternative the operator prefers (e.g. a documented constraint that
task-rung gate commands must be self-contained / pre-resolve their own toolchain via a
wrapper script) — then a fresh billable re-lap of plan 60-07 Task 1 against the SAME
already-committed sibling branches (no need to re-spend on the coding task itself,
only re-run the evaluator).

## Plan 60-07 Task 1: rogue Task spent on the real CLI image (mitigated live, ~40s)

**Finding:** Within ~15s of applying this fixture's `project.yaml`, the Project's own
admission-time reconciliation raced ahead of this executor: a rogue project-level
planner Job (stub image, $0) apparently emitted a rogue plan-level planner dispatch
against this fixture's own hand-authored Plan (also stub, $0), whose own stub output
emitted a rogue child Task (`stub-task-1`). Unlike every prior mechanics/billable lap
in this ladder, `stub-task-1` is an ORDINARY `Level=task` dispatch, and THIS fixture
pins `Levels.task.image` to the REAL CLI image (`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`)
— so the rogue Task's Job dispatched on the real image and began spending real money on
unrelated stub-generated work before this executor could intervene (the fixture's own
README step 5 only anticipates deleting the rogue PLAN-level planner Job, not a rogue
TASK it might transitively emit).

**Mitigated live:** `kubectl delete job tide-task-b82a11d8-... --ignore-not-found`
within ~40s of the Job's dispatch. The Task transitioned to `Failed` (`exitCode=1
result=`, consistent with a SIGTERM before any envelope was written) and was not
retried (`maxAttemptsPerTask: 1`). `Project.Status.Budget.CostSpentCents` recorded no
attributable delta from this Task. Evidence:
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/rogue-stub-task-1.yaml`.

**Not fixed in-plan** (Rule 4 territory — would require teaching the
hierarchy-planner/materialization path to never emit an ordinary Task under a Plan
whose owning Project pins a real image at a level cheaper levels stay stub for; a
genuine design question, not a one-line fix). Did not affect the real fixture's own
tidepool group (a structurally separate Task tree with distinct UIDs and wave).
**Recommended follow-up:** a future fixture-hardening pass that either seeds
`maxAttemptsPerTask: 0` / a pre-emptive Plan-level dispatch gate for shadow-pair
fixtures, or documents "delete ALL rogue planner AND task Jobs within N seconds of
apply" as a mandatory, scripted (not manual) step in every rung fixture's README.

## Plan 60-08 Task 1: local Docker Desktop `credsStore` hang blocks `docker pull` of a PUBLIC image (environmental, workaround applied)

**Finding:** `docker pull golang:1.26-bookworm` (needed to resolve the live digest per
this Dockerfile's own FROM-digest discipline) hung indefinitely (30+ min, zero
progress output) on this local dev machine. Root cause: `~/.docker/config.json` sets
`"credsStore": "desktop"`, so every `docker pull`/`docker build` invokes
`docker-credential-desktop get` for a credential lookup — even for a fully public,
unauthenticated image. `ps aux` showed dozens of long-stuck `docker-credential-desktop
get` processes accumulated over several PRIOR days (`Sun05AM`, `Sun07AM`, etc.,
never exiting), confirming this credential helper is generally wedged on this host,
not a one-off. Network reachability to `registry-1.docker.io` was independently
confirmed fine (`curl -sI` returned `401` instantly) — the hang is entirely in the
credential-helper subprocess, not the registry.

**Worked around live:** killed the stuck `docker pull`/`docker-credential-desktop`
processes, then re-ran both the digest-resolution pull AND the Task 1 `docker build`
with `DOCKER_CONFIG=/tmp/docker-config-nocreds` pointed at a minimal
`{"auths": {}}` config (no `credsStore` key) — both completed normally in under a
minute. Digest resolved live:
`golang:1.26-bookworm@sha256:1ecb7edf62a0408027bd5729dfd6b1b8766e578e8df93995b225dfd0944eb651`.

**Not fixed in-plan** (environmental/host config, outside this plan's file scope —
`~/.docker/config.json` is not a repo artifact). **Recommended follow-up:** if this
recurs on a future session, skip straight to the `DOCKER_CONFIG=<empty-auths-dir>`
workaround rather than waiting on a hung `docker pull`/`docker build`; a longer-term
fix would restart/reset Docker Desktop's credential helper or switch
`~/.docker/config.json`'s `credsStore` off entirely on this host.

**Correction found live in the 60-07 re-lap (2026-08-03):** redirecting
`DOCKER_CONFIG` to a stripped `{"auths": {}}` directory (as this workaround
originally recommended) breaks `docker`'s buildx/cli-plugins discovery (plugins are
found via `~/.docker/cli-plugins/`, not re-derivable from an alternate
`DOCKER_CONFIG` dir) — `docker build` silently falls back to the legacy builder,
which cannot resolve `--platform=$BUILDPLATFORM` build args (`failed to parse
platform ""`) and hard-fails every multi-arch-aware Dockerfile in this repo. The
correct workaround is: kill the stuck `docker-credential-desktop get` processes
(`pkill -f "docker-credential-desktop get"`) and build with the NORMAL
`~/.docker/config.json` in place (do NOT redirect `DOCKER_CONFIG`). Confirmed live:
killing ~65 stuck helper processes and rebuilding with the default Docker config
completed all 10 `make test-int-kind-prep` image builds normally.

## Plan 60-07 re-lap 2 (2026-08-03, post-60-08): demo-remote fixture seeded missing go.mod/go.sum/main_test.go — `.dockerignore` build-context scoping bug (NOT a Phase 60 defect, newly EXPOSED by 60-08)

**Finding:** The fresh billable re-lap of plan 60-07 Task 1 (after gap plan 60-08
added a real Go toolchain to `tide-langgraph-verifier:test`) surfaced a reduce
failure BEFORE any floor evaluator could dispatch: s1 (the LangGraph candidate)
`Failed` with `terminalReason: blocked`, `reason: "declared-output-paths-violation:
go.mod; tide-demo-fixture not in DeclaredOutputPaths ['main.go', 'main_test.go']"`.
Root cause (three independent lines of evidence, full detail + evidence files in
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/relap-2/RESULT.md`):
the `examples/projects/medium` demo-remote git repo this fixture's siblings work
against was seeded by `tide-demo-init:1.0.0` with **only `main.go`** — missing
`go.mod`, `go.sum`, and `main_test.go` — because the repo-root `.dockerignore`'s
deny-by-default rules (`**/*_test.go` re-exclusion, plus root-anchored-only
`!go.mod`/`!go.sum`) silently strip those three files from EVERY image's Docker
build context, including `images/tide-demo-init/Dockerfile`'s
`COPY examples/tide-demo-fixture/ cmd/tide-demo-init/fixture/` step — even though
that Dockerfile's own shim-rename logic (`go.mod`→`go.mod.txt`, reversed by
`main.go`'s `restoreShimmedName` at unpack time) is correctly designed to carry
them through IF they ever reached the build context. The SOT at
`examples/tide-demo-fixture/` itself is intact (has all 5 files); only the Docker
build context view of it is truncated.

**Why this predates Phase 60 but was never seen before:** the CLI sibling
(`claude -p --bare`, Write/Edit auto-approved, Bash not, per this repo's own
CLAUDE.md) never invokes `go build`/`go test` itself — it just writes
`main.go`/`main_test.go` directly, so it never discovers the missing `go.mod`. No
other fixture reusing this demo-remote (`examples/projects/medium`,
`shadow-pair-plan-rung`) dispatches a real build/test command against `main.go`
itself. `shadow-pair-task-rung/fixture-prompt.md` is the first prompt in the whole
ladder to literally instruct "Run `go test ./...`" / "Run `go build ./...`" as
steps — and until 60-08 the LangGraph image had no `go` binary to run them with
(the SAME symptom surfaced one layer up, at the EVALUATOR's own gate-command
execution, as lap 1's `fixture_gate_command_result` finding). Now that a real
toolchain exists, the candidate's own agent loop follows the prompt literally,
discovers the repo doesn't build, and attempts `go mod init` to fix it — which the
SAME prompt's own constraints explicitly forbid ("Do not modify `go.mod`...").
The fixture-prompt's literal build instructions are now self-contradictory against
the repo's actual (buggy) seeded state.

**Not fixed in-plan** (Rule 4 — two candidate fix shapes exist, neither a
same-file patch, both outside this session's declared file scope): **(a)** fix the
`.dockerignore` scoping (e.g. `!examples/tide-demo-fixture/**`) so
`tide-demo-init` faithfully reproduces its SOT — closes the true root, unrelated to
Phase 60, arguably a standing correctness bug regardless; or **(b)** narrow
`fixture-prompt.md`'s own literal build-command instructions so the LangGraph
candidate isn't directed to self-verify against a repo state the fixture doesn't
actually guarantee, relying on the EVALUATOR's own external `gateCommand` instead.
**Recommended follow-up:** a gap-closure plan (operator picks (a), (b), or both)
followed by a fresh billable re-lap of plan 60-07 Task 1. $0.36 spent this lap (s0's
real successful dispatch only; s1 blocked before any commit). Cluster `tide-test`
left up at the reduce-Failed state for operator inspection.

## Plan 60-07 Task 1 re-lap 3: `go build ./...` (fixture-prompt.md step 5's own literal
## instruction) writes a stray build artifact the write-scope guard correctly blocks
## (NEW defect, distinct from relap-2's missing-go.mod cause — that one is CLOSED)

**Finding:** After gap plan 60-09 fixed the demo-remote fixture's build-context seeding
(confirmed live this lap: the base commit now carries all 5 SOT files —
`README.md`/`go.mod`/`go.sum`/`main.go`/`main_test.go` — where relap-2's base commit had
only `main.go`), a fresh re-lap (relap-3) still did not clear the floor: the LangGraph
sibling (`s1`) was blocked by the SAME class of fail-closed guard (`terminalReason:
blocked`, `declared-output-paths-violation`) but for a **different, newly-exposed** reason:
`"tide-demo-fixture not in DeclaredOutputPaths ['main.go', 'main_test.go']"` — a single
violated path, not the two (`go.mod` + `tide-demo-fixture`) relap-2 hit.

`examples/tide-demo-fixture/go.mod`'s module is `github.com/jsquirrelz/tide-demo-fixture`,
a single root `package main` with no subpackages. `fixture-prompt.md`'s own step 5
literally instructs both siblings to "Run `go build ./...` and `go test ./...` again" as a
verification step. Per `go build`'s documented behavior, `go build ./...` matching exactly
ONE main package (as here) writes a resulting executable to the working directory named
after the module/checkout directory's last path segment (`tide-demo-fixture`) — unlike the
"compiles but discards the artifact" behavior that only applies when `./...` resolves to
MULTIPLE packages. That stray binary is exactly the violated path name in s1's own
envelope/termination message.

**Why only the LangGraph sibling hits this:** the CLI sibling (`claude -p --bare
--permission-mode acceptEdits`, per this repo's own CLAUDE.md note) has Write/Edit
auto-approved but NOT Bash — it never actually executes `go build`/`go test` itself, only
writes `main.go`/`main_test.go` via Write/Edit, so it structurally cannot produce a stray
build artifact regardless of what the prompt's step 5 says. The LangGraph candidate's full
agentic tool loop DOES execute Bash literally, including this fixture's own deliberate
D-18 "tool-error recovery" verification step — so only it is exposed.

**Verified live:** plan 60-07 Task 1's re-lap 3 (a fresh billable N=2 shadow-pair on the
production tier, all images including `tide-demo-init:1.0.0` rebuilt from HEAD `8f237f32`
with 60-09 merged) — full evidence at
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/relap-3/RESULT.md`.
$0.31 spent. Reduce failed 1/2 < minSuccess=2 before any floor evaluator dispatched (same
earlier-stage block shape as relap-2, different root cause).

**Not fixed in-plan** (Rule 4 territory — mirrors relap-2's own already-deferred pair of
candidate fix shapes (a)/(b), and this continuation's explicit instruction: root-cause,
do NOT fix inline, do NOT re-lap again, report). Two candidate fix shapes, genuinely
architectural (a design choice between hardening the shared fixture SOT vs. narrowing this
rung's own prompt), not a same-file patch:

- **(a) Add a `.gitignore` (or equivalent) to `examples/tide-demo-fixture/`** excluding a
  build artifact named after the module's last path segment (`/tide-demo-fixture`), so the
  write-scope guard's untracked-file check never sees it. Narrowest generalizing fix (any
  future single-root-package fixture reusing this prompt shape is covered), but touches
  the SOT shared with `examples/projects/medium` and every other fixture that clones it —
  needs the same blast-radius disclosure discipline 60-09 applied to its own
  `.dockerignore` change.
- **(b) Narrow `fixture-prompt.md`'s own literal step 5 instruction** — e.g. `go build -o
  /dev/null ./...` (explicitly discards the binary) or `go vet ./...` in place of the bare
  `go build ./...` re-verification step (keep `go test ./...`, which compiles to a temp
  binary outside the module root and is not itself a hazard). Narrower blast radius (only
  this rung's own fixture-prompt.md), but changes what the LangGraph candidate's own
  tool-error-recovery dimension (D-18) actually exercises.

**Recommended follow-up:** a gap-closure plan (mirroring 60-09's own shape) implementing
EITHER (a) or (b) per operator direction, then a fresh billable re-lap (relap-4) of plan
60-07 Task 1.

## Plan 60-10

**1. Cross-runtime write-scope divergence: the Go CLI harness's `Validate` is NOT
gitignore-aware (LangGraph chokepoint is)**

**Finding:** Plan 60-10 Task 1 pinned (characterization tests, no runtime code change —
the enumeration was already correct) that the LangGraph executor's commit chokepoint
(`cmd/tide-langgraph-verifier/verifier/commit.py`'s `worktree_diff_paths`) enumerates
writes via `git status --porcelain`, which excludes gitignored files by construction. The
Go CLI harness's equivalent scope check, `internal/harness/outputs.go`'s `Validate`, does
NOT share this property — it performs a raw `filepath.WalkDir(workspaceRoot, ...)` with a
runStart mtime time-fence, never consulting `.gitignore` at all. So the SAME fixture
`.gitignore` (added in Task 2) cleans the LangGraph runtime's write-scope view but leaves
the CLI harness's `Validate` walk unaffected — an ignored build artifact is invisible to
one runtime's scope check and (if `Validate` is ever exercised against a path outside
`declaredOutputPaths`) still visible to the other's. In practice the CLI sibling never
triggers this today (per relap-3's own root cause: `claude -p --bare` has Bash disabled,
so it never runs `go build` itself), but the divergence is real and unpinned by any test.

**Not fixed in-plan:** teaching `Validate` to consult `git check-ignore`/`git status`
instead of a bare filesystem walk is a non-trivial behavioral change to a shared,
load-bearing Go harness path (`internal/harness/outputs.go`), not a one-line consistency
fix, and is well outside plan 60-10's declared `<files>` scope. **Candidate future
shape:** teach `Validate` to shell out to `git check-ignore --stdin` (or equivalent) for
git-backed workspaces so both runtimes converge on git-status-native write-scope
semantics; would need its own plan with a characterization test pinning the current
raw-walk behavior first (TDD RED before the change).

**2. Product-level question: write-scope behavior on a real target repo with NO
`.gitignore` at all**

**Finding:** Plan 60-10's fixture `.gitignore` (Task 2) answers the write-scope question
for THIS repo's demo fixture, but not the general product question: a real target repo
that has a `go build`-able main package and no `.gitignore` whatsoever would still trip
BOTH runtimes' fail-closed guards on the exact same stray-binary class of violation
relap-3 hit — there is no default build-artifact-pattern awareness in either chokepoint,
and no documented operator guidance steering task gate commands to pre-clean or
explicitly declare their build outputs.

**Not fixed in-plan** (a genuine product/design question, not a bug in this plan's
scope): neither candidate shape — (i) teaching the chokepoints a default
build-artifact-pattern allowlist (e.g. common compiled-binary name heuristics), or (ii)
documenting an operator-facing constraint that gate commands must pre-clean/declare their
own build outputs — is built by this plan. **Recommended follow-up:** surface at a future
operator checkpoint (mirrors the SYS-01 checkpoint precedent) once a second real-world
target repo without a `.gitignore` is actually exercised, rather than speculatively
building either shape against a single fixture's evidence.

## Plan 60-07 Task 1 re-lap 4 (2026-08-03, post-60-10): the executor floor evaluator's
## own gate-command re-execution fails closed — `GOCACHE=/tmp/go-build` cannot be
## created under the evaluator Job's `readOnlyRootFilesystem: true` (NEW defect class,
## first exposed now that both siblings + reduce clear for the first time)

**Finding:** Re-lap 4 is the first lap in this ladder where both task-rung siblings
committed successfully AND the quorum reduce converged (`Succeeded`,
`TidepoolQuorumApproved`) — closing relap-2's missing-go.mod defect (60-09) and relap-3's
stray-build-artifact write-scope violation (60-10) for good. This let the
`SystemExperiment` dispatch a REAL floor evaluator against real evidence for the first
time ever on this rung. The evaluator recorded `GateDecision: BLOCKED` with a
"Diff Correctness" blocker finding citing `Fixture gate-command result: FAIL
(exit_code=1)` for the candidate.

**Root-caused via direct reproduction (not inference), twice, with escalating fidelity**
(full detail: `.planning/phases/60-executor-rung-migration/60-07-billable-proof/relap-4/RESULT.md`):
the evaluator pod's own re-execution of the fixture's gate command
(`go build ./... && go test ./...`, run pod-side by `executor_evidence.py` against each
sibling's committed worktree, per Phase 60 plan 05's D-07) fails BEFORE it ever
evaluates either sibling's actual diff, because `GOCACHE=/tmp/go-build` — baked into
`cmd/tide-langgraph-verifier/Dockerfile` as a hardcoded image-level `ENV` by plan 60-08
— cannot be created: the evaluator Job's own pod spec sets
`readOnlyRootFilesystem: true` with no writable mount at `/tmp` (only a separate
`/scratch` `emptyDir` is writable, and `HOME`/`TMPDIR` are both explicitly redirected to
`/scratch` at the Job-spec level, but `GOCACHE` is a hardcoded Dockerfile `ENV`, not
derived from `HOME`, so the `/scratch` redirection never reaches it). Confirmed
symmetric — reproduced the identical failure against BOTH siblings' worktrees, so this
is an evaluator-environment defect, not evidence about either candidate's code quality
(both siblings' actual diffs are correct and functionally equivalent — see
`relap-4/sibling-branches.txt`).

**Why this predates re-lap 4 but was never seen before:** 60-08's own toolchain-layer
plan verified uid-1000 writability of `/tmp/go-build` via
`testdata/go-toolchain-smoke/`, but that smoke test never exercised
`readOnlyRootFilesystem: true` — the actual constraint the SystemExperiment evaluator
Job's real pod spec applies. relap-1 never reached this code path (no toolchain at all,
exit 127 further upstream). relap-2/relap-3 both blocked at the reduce stage, before any
floor evaluator ever dispatched. Only relap-4, the first lap to clear reduce, could ever
exercise the evaluator's own gate-command re-execution against a real, reachable
worktree.

**Not fixed in-plan** (Rule 4 territory — this continuation's own explicit instruction:
root-cause, do NOT fix inline, do NOT re-lap again — report): two candidate fix shapes,
neither a same-file patch, both outside plan 60-07 Task 1's declared `<files>` scope
(`check_promotion.py` only):

- **(a) Mount a writable `emptyDir` at `/tmp`** on the evaluator Job's pod spec (mirrors
  the existing `/scratch` mount pattern) — closes the gap for ANY future gate command
  needing a writable `/tmp`, not just Go's GOCACHE, but touches the Job-building code in
  `internal/systemloop` and the Dockerfile's own `readOnlyRootFilesystem` contract.
- **(b) Repoint `GOCACHE`/`GOPATH` at `/scratch`** in
  `cmd/tide-langgraph-verifier/Dockerfile` (`GOCACHE=/scratch/go-build`,
  `GOPATH=/scratch/go`) — narrower blast radius (only this image's own Go env), matches
  the existing `HOME`/`TMPDIR` redirection, but doesn't generalize to a future
  non-Go gate command with its own hardcoded `/tmp`-rooted cache path.

**Recommended follow-up:** a gap-closure plan (mirroring 60-09/60-10's shape) implementing
(a), (b), or both per operator direction, then a fresh billable re-lap (relap-5) of plan
60-07 Task 1. $0.21 spent this lap (both siblings' real dispatches + the evaluator's own
LLM call). Cluster `tide-test` left up at the `AwaitingApproval`/BLOCKED state for
operator inspection.

## CLOSED by plan 60-11 (2026-08-03): relap-4's GOCACHE-under-read-only-rootfs defect fixed

Plan 60-11 implemented option (b) above — `GOPATH`/`GOCACHE` derived from `HOME` at
runtime instead of hardcoded `/tmp/go`/`/tmp/go-build` — closing the relap-4 defect this
entry describes. Two permanent, non-billable docker-run contract probes now guard
against recurrence in BOTH pod classes (`hack/scripts/test-verifier-readonly.sh` probes
d/e, wired into `make test-verifier-readonly`, already in `ci.yaml`): probe (d)
reproduces the read-only evaluator pod contract and was RED against the unfixed image
with the exact relap-4 signature (`mkdir /tmp/go-build: read-only file system`), GREEN
after; probe (e) reproduces the write-capable executor-sibling pod contract as a
regression guard, GREEN before and after. `readOnlyRootFilesystem` stays `true`, no new
writable mount was added (reuses the existing `/scratch` emptyDir), and the PodSpec is
byte-identical — no `internal/dispatch/podjob/jobspec.go` change. Option (a) (mounting a
writable `emptyDir` at `/tmp`) was NOT taken — narrower blast radius won.

A probe-fidelity bug was found and fixed live while verifying the GREEN state: Docker's
`--tmpfs /scratch` mounts `noexec` by default, unlike the real pod's plain
disk-backed `emptyDir{}` (no `Memory` medium), which is exec-capable — the fixed image's
compiled test binary failed to exec from `/scratch` with "permission denied" until the
probe's tmpfs mount was given an explicit `exec` option. This was a bug in the NEW probe
this same plan added, not evidence of a product defect.

**The re-lap (relap-5 of plan 60-07 Task 1) is explicitly NOT part of this plan** — see
`60-11-SUMMARY.md`.

**Confirmed CLOSED live by re-lap 5 (2026-08-04):** a fresh billable N=2 shadow-pair on
the production tier, all images rebuilt from HEAD (`0ab4e2e1`, 60-11 merged), the full
read-only probe suite re-run against the freshly built `tide-langgraph-verifier:test`
(all 5 probes PASSED incl. d/e), then a real floor-evaluator dispatch against both
siblings' real committed diffs returned **APPROVED, 0 findings** — the exact class of
verdict relap-4's GOCACHE defect structurally prevented. Full evidence:
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/relap-5/RESULT.md`.

## Plan 60-07 Task 1 re-lap 5 (2026-08-04): two environmental/operational notes, neither a Phase 60 code defect

**1. `docker pull` (not just `docker build`) also hits the Docker Desktop
`docker-credential-desktop` hang, and the SAFE workaround differs by command.** Pulling
`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (not part of `make test-int-kind-prep`'s
build list, so it must be pulled fresh when not already cached locally) hung on
`docker-credential-desktop get` — confirmed directly via `timeout 15
docker-credential-desktop get` (exit 124), with network reachability to `ghcr.io`
independently confirmed fine (instant `401` on an unauthenticated manifest HEAD).
`DOCKER_CONFIG=<empty-auths-dir> docker pull ...` is a SAFE workaround for a plain pull
(unlike `docker build`, which needs the normal `~/.docker/cli-plugins/` for buildx
platform-arg resolution per the 60-08 deferred-item's own correction) — pulled cleanly
in under a minute. Not fixed in-plan (host Docker Desktop config, outside any repo file's
scope); recommended follow-up: if this recurs, go straight to
`DOCKER_CONFIG=<empty-auths-dir> docker pull` for pulls and the normal config for builds,
rather than waiting on a hung credential-helper call each time.

**2. A hand-rolled pre-flight credit-balance probe with nested shell quoting can produce
a FALSE `HTTP_401`, masking a valid key.** The first pre-flight check's `-H` header
construction used nested single/double quotes to interpolate `$ANTHROPIC_API_KEY` inside
a `jq`-templated pod command, which caused the LITERAL string `$ANTHROPIC_API_KEY` to be
sent unexpanded — Anthropic correctly rejected it as `invalid x-api-key` (401). A
simplified single-double-quoted `-H "x-api-key: $ANTHROPIC_API_KEY"` re-run against the
SAME key immediately returned `200` with a real completion. Not a product defect;
recommended follow-up for any future ad-hoc pre-flight probe: prefer the simplest
quoting shape (a single double-quoted `-c` string with a real env var reference) over
nested quote-escaping, and re-verify a `401` against a THIS-SESSION-CONFIRMED-VALID key
with a second, differently-constructed request before concluding the key itself is bad.

## Plan 60-12 Task 1: controller-side gate-result backstop DEFERRED (new wire schema needed)

**Finding:** Task 1 makes the executor-FLOOR gate-command dominance structural on the
POD side (`_apply_executor_floor_gate_dominance` in
`cmd/tide-langgraph-verifier/verifier/__main__.py`, applied at the `env.level=='system'`
verdict-emission point). The 60-VERIFICATION.md human item 2 disposition also raised a
Go-side (controller) cross-check as a candidate hardening shape: have
`internal/systemloop/experiment_completion.go`'s `patchRunningTerminal` independently
verify the substituted gate result before trusting `out.Verdict`, mirroring the pod-side
dominance one layer up.

**Not built — assessed and deferred per the operator's own pre-recorded decision**
("include it only if it doesn't require new wire schema; if it does, document as
deferred," 60-VERIFICATION.md human item 2's `why_human`): a controller-side cross-check
would require the pod to RETURN the substituted candidate/reference gate result to the
Go controller, and today that value is computed pod-side and never crosses the
EnvelopeOut/GateDecision wire seam — `pkg/dispatch.GateDecision`
(`verdict: Verdict; summary: string; findings: []Finding`) has no field for it. Adding
one is a wire-schema change (new field on `EnvelopeOut`/`GateDecision`, both the Go
struct and its Python pydantic mirror, plus the shared golden fixture
`pkg/dispatch/testdata/gate_decision_golden.json` both languages' tests read) — squarely
outside this plan's `files_modified` scope and the "no new wire schema" condition the
operator's decision gated on.

**Candidate future shape (if ever built):** add a structured
`ExecutorFloorGateResult {candidateGateResult, referenceGateResult string}` (or similar)
field to `pkg/dispatch.GateDecision` (mirrored in `verifier/verdict.py`'s `GateDecision`
pydantic model), populated by `_apply_executor_floor_gate_dominance`'s captured
`ExecutorFloorGateEvidence` before `model_dump`, then read by
`patchRunningTerminal`/`ClassifyVerdict` as an independent cross-check against
`out.Verdict` — closing the loop so even a malicious or buggy pod-side
`_apply_executor_floor_gate_dominance` cannot forge an APPROVED past the controller.
The pod-side downgrade this plan ships is sufficient for now: the controller already
classifies the now-honest (downgraded) verdict via the unchanged `ClassifyVerdict`, and
the floor is a human-gated park (never auto-promotes) with throwaway task-rung sibling
branches (D-03) as the existing safety net.
