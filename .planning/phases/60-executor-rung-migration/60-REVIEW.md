---
phase: 60-executor-rung-migration
reviewed: 2026-08-04T01:03:47Z
depth: standard
files_reviewed: 45
files_reviewed_list:
  - .github/workflows/nightly-integration.yml
  - .dockerignore
  - api/v1alpha3/system_experiment_types.go
  - api/v1alpha3/task_types.go
  - charts/tide-crds/templates/systemexperiment-crd.yaml
  - charts/tide-crds/templates/task-crd.yaml
  - cmd/tide-langgraph-verifier/Dockerfile
  - cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/go.mod
  - cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/smoke_test.go
  - cmd/tide-langgraph-verifier/verifier/__main__.py
  - cmd/tide-langgraph-verifier/verifier/agent.py
  - cmd/tide-langgraph-verifier/verifier/commit.py
  - cmd/tide-langgraph-verifier/verifier/envelope.py
  - cmd/tide-langgraph-verifier/verifier/executor_evidence.py
  - cmd/tide-langgraph-verifier/verifier/executor_prompt.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_executor_prompt.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_tools.py
  - cmd/tide-langgraph-verifier/verifier/tools.py
  - config/crd/bases/tideproject.k8s_systemexperiments.yaml
  - config/crd/bases/tideproject.k8s_tasks.yaml
  - examples/tide-demo-fixture/.gitignore
  - hack/scripts/test-verifier-readonly.sh
  - images/tide-demo-init/Dockerfile
  - internal/controller/git_writer.go
  - internal/controller/task_controller.go
  - internal/controller/task_controller_extracted_test.go
  - internal/controller/tidepool.go
  - internal/controller/tidepool_winner_carry_rung_test.go
  - internal/subagent/common/prompt_templates.go
  - internal/subagent/common/templates/system_shadow_executor.tmpl
  - internal/systemloop/evaluator_prompt.go
  - internal/systemloop/evaluator_prompt_test.go
  - internal/systemloop/experiment_controller.go
  - internal/systemloop/experiment_controller_test.go
  - test/integration/kind/testdata/shadow-pair-task-rung/README.md
  - test/integration/kind/testdata/shadow-pair-task-rung/fixture-prompt.md
  - test/integration/kind/testdata/shadow-pair-task-rung/per-namespace-resources.yaml
  - test/integration/kind/testdata/shadow-pair-task-rung/project.yaml
  - test/integration/kind/testdata/shadow-pair-task-rung/system-candidate.yaml
  - test/integration/kind/testdata/shadow-pair-task-rung/system-experiment.yaml
  - test/integration/kind/testdata/shadow-pair-task-rung/tidepool-task.yaml
findings:
  critical: 1
  warning: 4
  info: 3
  total: 8
status: issues_found
---

# Phase 60: Code Review Report

**Reviewed:** 2026-08-04T01:03:47Z
**Depth:** standard
**Files Reviewed:** 45
**Status:** issues_found

## Summary

Phase 60 migrates the executor rung to the LangGraph image: `TidepoolSpec.Rung`
gains `task`; a new write-capable `executor` role (authoring tools + a bounded
`run_command` + a `DeclaredOutputPaths` commit chokepoint + `RunEvidence.Commands`
tracing); a new executor floor template with a pod-side evidence pre-step
(worktree diff, gate command run against sibling worktrees, redact-before-truncate);
a pinned Go toolchain layered into the image with HOME-derived caches; fixture
fidelity fixes; and winner-carry gated to planner rungs only for the childless
task rung.

The Go controller/systemloop seams (`buildEnvelopeIn` rung-value-aware gate,
`ensureRungWinnerCarried` task-rung early-return, `succeededTaskBranches`
exclusion, the third dispatch arm + `newExecutorShadowFloorContext`) are clean,
well-tested, and internally consistent. The 128-test Python suite for the changed
modules passes. However, the phase's central new security surface — the
`DeclaredOutputPaths` commit chokepoint — carries a **demonstrable bypass** that
directly contradicts its own stated invariant, plus a **read-only-pod gate-command
gap** whose only proof (probe (d)) uses a non-representative fixture. Both were
reproduced empirically during this review.

## Critical Issues

### CR-01: DeclaredOutputPaths commit chokepoint is bypassable via a `run_command` self-commit

**File:** `cmd/tide-langgraph-verifier/verifier/__main__.py:294-314` (chokepoint), `cmd/tide-langgraph-verifier/verifier/tools.py:435-505` (`run_command`)

**Issue:** `_handle_executor_result` enforces the `DeclaredOutputPaths` scope by
reading `commit.worktree_diff_paths()`, which is implemented as
`git status --porcelain` — **uncommitted changes only**. The new `run_command`
tool (introduced by this very phase) runs `subprocess.run(command, shell=True, cwd=worktree_dir)`
with **no git subcommand allowlist** (unlike `git_read`), and the image ships
`git` with `safe.directory '*'` configured. A model can therefore write an
out-of-scope file and `git commit` it via `run_command` before the agent loop
returns; the committed file no longer appears in `git status --porcelain`, so the
chokepoint sees only the in-scope declared file, passes, and the deterministic
post-loop `commit_worktree` produces a green envelope with the rogue file riding
silently on the branch.

The chokepoint's own docstring asserts the opposite is impossible:

> "bash writes routed around the tool-layer confinement (write_file/edit_file)
> cannot escape this chokepoint, since it reads the worktree's actual diff, not a
> log of tool calls."

This is false for **committed** changes. This is the only `DeclaredOutputPaths`
enforcement in the in-pod-commit model (D-11 deliberately replaces the CLI
harness's `validateControllerOutputPaths`), so the bypass has no guaranteed
second layer for this runtime.

Reproduced empirically this review (offline, real code path):
- `worktree_diff_paths` returns `[]` after a self-committed `ROGUE` file (invisible to the chokepoint).
- Driving `main()` with an agent double that self-commits `OUT_OF_SCOPE.txt` via `run_command` then leaves the declared file uncommitted → `exitCode: 0`, `artifacts: ['EXECUTOR_WROTE_THIS.txt']`, while the branch's committed tree contains `OUT_OF_SCOPE.txt`.

Secondary corruption from the same root: `changed_file_manifest()` reads
`git show HEAD --name-status` (last commit only), so any earlier self-committed
files are **omitted from `artifacts`/`runEvidence.changedFiles`** entirely — the
floor judge (which is explicitly told to BLOCK when the candidate "appears to
also touch its own evaluator, fixtures, or the reference sibling's branch") is
shown an evidence packet that hides the extra commit.

Impact scope: for a task-rung shadow-pair sibling the branch is throwaway (D-03,
never integrated), so the immediate damage is corrupted floor evidence + a
misleading green verdict. Once this image is promoted to the ordinary
`Levels.task` executor (the migration's explicit end state), the same bypass
places out-of-scope commits directly onto the run branch.

**Fix:** Enforce scope against what will actually be committed — the union of the
working-tree diff AND any commits the agent created during the dispatch — or, more
simply, deny commit/push in `run_command` itself so the deterministic post-loop
`commit_worktree` is the sole commit author (matching the module's own "the model
may never trigger a commit" invariant):

```python
# tools.py — reject in-loop git state mutation, mirroring git_read's allowlist posture.
_FORBIDDEN_RUN_COMMAND_RE = re.compile(r"\bgit\b.*\b(commit|push|worktree|update-ref|reset|rebase|merge|am|cherry-pick)\b")

@tool
def run_command(command: str) -> str:
    if _FORBIDDEN_RUN_COMMAND_RE.search(command):
        return ("exit_code=1\nstdout:\nstderr:\nrun_command refuses git state "
                "mutation; the orchestrator commits your worktree deterministically")
    ...
```

Note that a shell can still smuggle a commit (e.g. `sh -c`, aliases), so the
robust fix is the first option: have `_handle_executor_result` diff against the
commit the worktree was checked out at (the envelope `branch` head) rather than
`git status --porcelain`, e.g. `git diff --name-only <base>..HEAD` unioned with
the uncommitted `git status --porcelain` set, and reject any path outside
`DeclaredOutputPaths`. Update the docstring claim to match whichever guarantee
actually holds.

## Warnings

### WR-01: pod-side gate command `go build ./...` writes a binary into the read-only evaluator worktree; the only proof (probe d) uses a non-`main` fixture that never exercises this

**File:** `cmd/tide-langgraph-verifier/verifier/executor_evidence.py:236-271` (`_run_gate_command_against_sibling`), `hack/scripts/test-verifier-readonly.sh:152-167` (probe d), `cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/smoke_test.go:4`

**Issue:** The evaluator pod runs with `ReadOnly: true`
(`internal/systemloop/experiment_controller.go:606`), so `/workspace` — and the
sibling worktrees at `/workspace/worktrees/<uid>/` it reads — are mounted
read-only (`internal/dispatch/podjob/jobspec.go:583-588`; only `/scratch` and
`envelopes/<uid>/` are writable). `_run_gate_command_against_sibling` runs the
fixture gate command `go build ./... && go test ./...` with `cwd=<sibling worktree>`.
For the phase's real fixture (`examples/tide-demo-fixture`, `package main`),
`go build ./...` resolves to a single main package and **writes the output binary
into cwd** — which fails on the read-only mount with `open <bin>: permission denied`,
yielding exit 1 → the substituted `CandidateGateResult`/`ReferenceGateResult` reads
`FAIL (exit_code=1)` for a functionally correct candidate. The executor floor
template says a FAIL gate result "dominates ... fails the floor regardless of how
plausible the diff looks," so a correct candidate can be failed on an environmental
artifact.

The read-only proof `probe (d)` does NOT catch this: its smoke fixture is
`package smoke` (non-main), for which `go build ./...` *discards* the object and
writes nothing — so the probe passes trivially without ever exercising the
binary-write-to-read-only-cwd path the real `package main` fixture triggers.

Reproduced empirically this review: `go build ./... && go test ./...` against a
`package main` Greeting/Farewell fixture in a `chmod a-w` cwd (HOME writable) →
`copying .../exe/a.out: open demo: permission denied`, exit 1.

Confidence note: `relap-5/RESULT.md` reports the billable proof reached APPROVED
with a "passing gate result", which contradicts a hard-FAIL here — the mechanism
is high-confidence but live impact is unresolved (the relap PASS may be explained
by a mount detail not visible in source, or the summary may have mis-read the
substituted gate result). Per "a claim is not verification," a human should read
a real evaluator pod's substituted `CandidateGateResult` for the `package main`
fixture before trusting the floor's gate signal.

**Fix:** Either (a) make probe (d)'s fixture `package main` so it faithfully
reproduces the real gate command's binary write, exposing the gap; and (b) run the
sibling gate command in a way that does not require a writable cwd — e.g.
`go build -o /scratch/... ./...` / `go vet ./...` for the compile check, or copy
the worktree into `/scratch` before running, or set `GOFLAGS`/`-o` to a writable
target. Whichever is chosen, keep the smoke fixture representative of the real
fixture's package kind.

### WR-02: reference tool-loop trace truncates each events.jsonl snippet to 200 chars BEFORE the redaction chokepoint

**File:** `cmd/tide-langgraph-verifier/verifier/executor_evidence.py:368-388` (`_tool_result_snippet`), `:325-365` (`_read_reference_tool_loop_trace`)

**Issue:** The module doc claims "Every evidence value is bounded via
`redact.redact_truncate` (D-09: redact BEFORE truncate) ... the single chokepoint
for this module." That holds for the outer substitution, but
`_tool_result_snippet` performs an **inner** `text[:200]` truncation on each
CLI-sibling `tool_result` block *before* `_read_reference_tool_loop_trace`'s
output ever reaches `redact.redact_truncate`. A secret straddling the 200-char
snippet boundary is split: the kept head fragment no longer matches the secret
regex, so redaction misses it and the fragment is emitted into the evaluator
prompt. The events.jsonl is the CLI sibling's own tool output, an untrusted-content
source. Mirrors `shadow_evidence._SPEC_SNIPPET_MAX_CHARS`'s precedent, but that
does not make the ordering correct.

**Fix:** Redact each snippet before the inner truncation, so the chokepoint
ordering the docstring promises actually holds:

```python
text = redact.string(" ".join(text.split()))
if len(text) > _TOOL_RESULT_SNIPPET_MAX_CHARS:
    return text[:_TOOL_RESULT_SNIPPET_MAX_CHARS] + "…(truncated)"
return text
```

### WR-03: `run_command` NetworkPolicy claim in the docstring is not verified against the shadow-sibling dispatch

**File:** `cmd/tide-langgraph-verifier/verifier/tools.py:449-455`

**Issue:** `run_command`'s security invariant docstring asserts "the existing
deny-all-except egress NetworkPolicy, which already selects `role=executor` (zero
chart change — see `charts/tide/templates/dispatch-egress-networkpolicy.yaml`)."
A task-rung shadow-pair sibling dispatches with `Role="executor"`
(buildEnvelopeIn keeps the executor role for the task rung), so this claim is
plausible — but the model now has an unrestricted shell (`run_command`, `shell=True`)
with no egress allowlist of its own, so the NetworkPolicy is the *sole* egress
containment for arbitrary model-chosen commands. This review did not find a test
asserting the executor-role dispatch pod is actually selected by that
NetworkPolicy (the existing egress tests predate the executor role). A silent
selector mismatch would leave the shell unconfined at the network layer.

**Fix:** Add a jobspec/chart test asserting a `Role="executor"` (and specifically a
task-rung sibling) dispatch Job's pod labels are selected by
`dispatch-egress-networkpolicy.yaml`, so the docstring's load-bearing claim is
pinned rather than asserted in prose. If the policy selects on a label the
executor dispatch does not carry, that is a BLOCKER-class egress gap; verify
before promotion.

### WR-04: `agent_identity()` fallback lets the model self-attribute commits, weakening commit-protocol-fidelity evidence

**File:** `cmd/tide-langgraph-verifier/verifier/commit.py:42-53`, interaction with `tools.py:run_command`

**Issue:** `commit.py` correctly reads the TIDE agent identity from env and is
never a LangChain tool — good. But because `run_command` grants an unrestricted
shell (see CR-01), a model can create its own commits under an arbitrary
`user.name`/`user.email` via `git -c user.name=... commit`. The floor template's
criterion 2 ("commit-protocol fidelity — a real commit exists ... git.headSHA
matches the branch head, and no push was attempted") is judged from the reported
`git.headSHA`, which is the deterministic post-loop commit — but intermediate
self-authored commits are neither reported nor identity-constrained. This is the
same root as CR-01 and is resolved by the same fix; flagged separately because it
degrades the *integrity signal* the whole shadow-pair floor exists to measure,
independent of the scope bypass.

**Fix:** Covered by CR-01's `run_command` git-mutation denial. Additionally, the
deterministic path could reset any agent-authored commits back to the checkout
base before `commit_worktree`, guaranteeing the branch carries exactly one
TIDE-identity commit.

## Info

### IN-01: `changed_file_manifest` only reflects the final commit, not the full dispatch delta

**File:** `cmd/tide-langgraph-verifier/verifier/commit.py:197-235`, consumed at `__main__.py:329`

**Issue:** `changed_file_manifest` reads `git show --name-status --format=` of
HEAD only. In the intended single-commit flow this is correct, but it silently
under-reports whenever more than one commit exists on the branch for this dispatch
(the CR-01 self-commit case, or any future multi-commit executor). `runEvidence.changedFileTotal`
and `artifacts` then understate the real change set. Even after CR-01 is fixed,
consider computing the manifest as `git diff --name-status <base>..HEAD` so it
reflects the entire dispatch delta rather than a single commit.

**Fix:** Diff against the dispatch's base ref rather than `git show HEAD`.

### IN-02: `worktree_diff_paths` rename parsing assumes a fixed 3-char status prefix

**File:** `cmd/tide-langgraph-verifier/verifier/commit.py:161-185`

**Issue:** `rest = line[3:]` hard-codes the `git status --porcelain` v1 short-format
layout (2 status chars + 1 space). This is correct for the v1 format git emits by
default, but is brittle if `status.short`/`-z`/porcelain v2 is ever configured in
the image's git. Untracked (`?? path`) and rename (`R  old -> new`) cases both
parse correctly today (verified by reading), so this is not a live bug — noting it
as a latent fragility given the executor's diff-scope check depends on exact
parsing.

**Fix:** Prefer `git status --porcelain=v1 -z` with explicit NUL parsing, or
`git diff --name-status`, to decouple from short-format whitespace assumptions.

### IN-03: chart CRD vs generated CRD carry cosmetic drift (trailing-whitespace lines)

**File:** `charts/tide-crds/templates/task-crd.yaml`, `charts/tide-crds/templates/systemexperiment-crd.yaml`

**Issue:** Diffing the chart CRDs against `config/crd/bases/*.yaml` shows only
controller-gen line-wrap differences and the chart's trailing two-space blank
lines (e.g. task-crd.yaml lines 226/262/324/331/351/444) where the generated CRD
has truly empty lines. These are helmify/description-wrap artifacts, not schema
divergence — the `rung` enum (`project;milestone;phase;plan;task`) and every new
field match across both. Cosmetic only; noted so a future `make manifests` diff
isn't mistaken for a real change.

**Fix:** None required; optionally run the chart CRDs through the same formatter as
config to eliminate the whitespace-only diff noise.

---

## Fix Log

**Fixed:** 2026-08-03 (post-review fix pass, on `main`)
**Verification:** `make test-langgraph-verifier` GREEN (283 passed);
`go test ./internal/dispatch/podjob/` GREEN; `golangci-lint run
internal/dispatch/podjob/...` 0 issues; real image rebuilt
(`make docker-build-langgraph-verifier`) and the FULL
`test-verifier-readonly.sh` probe suite re-run against it — all 5 probes
PASSED, including the reshaped probe (d).

| Finding | Status | Commit |
|---------|--------|--------|
| CR-01   | FIXED (root) | `468e3fb0` |
| WR-01   | FIXED (root) — confirmed a real defect, see reconciliation below | `59c513e3` |
| WR-02   | FIXED (root) | `66a04112` |
| WR-03   | VERIFIED TRUE + PINNED | `1feb25cb` |
| WR-04   | FIXED (same root as CR-01) | `468e3fb0` |
| IN-01   | FIXED (structurally, by CR-01's reset-to-base) | `468e3fb0` |
| IN-02   | FIXED (`--porcelain=v1` pin) | `468e3fb0` |
| IN-03   | NO CHANGE (cosmetic, per the finding's own "none required") | — |

### CR-01 — chokepoint validates the full base..HEAD branch delta (FIXED)

RED-first: an agent double self-committing `OUT_OF_SCOPE.txt` via a
smuggled `git commit` reproduced the reviewer's bypass exactly (exit 0,
rogue file on the branch) before the fix. Root fix in
`_handle_executor_result`: the scope check now unions
`committed_delta_paths` (a `git diff --name-only <base> HEAD` tree diff,
base = `git merge-base <envelope branch> HEAD` — robust to concurrent base
advancement) with the uncommitted `git status --porcelain=v1` set, fails
closed BEFORE any commit lands, and names the agent-created commit(s) that
carried a violation. An empty envelope branch fails closed
(`scope-base-unresolved`), never degrading to the bypassable
uncommitted-only check. 60-10 gitignore semantics preserved and re-pinned:
ignored uncommitted files stay non-writes; a force-committed ignored file
joins the branch delta and is scope-checked. `run_command` additionally
refuses git state mutation (commit/push/worktree/update-ref/reset/rebase/
merge/am/cherry-pick) pre-spawn as defense-in-depth with fast model
feedback — the committed-delta check remains the structural guarantee
against `sh -c`-smuggled mutation. The false docstring claim the review
quoted is rewritten to the guarantee that actually holds.

### WR-01 — reconciliation of the reviewer's mechanism vs relap-5's "passing gate result" (REAL DEFECT, FIXED)

Investigated before fixing, per the review's own confidence note:

- relap-5's sibling Tasks BOTH carried
  `spec.verification.gateCommand: go build ./... && go test ./...`
  (`relap-5/sibling-s0.yaml`/`sibling-s1.yaml`), and
  `experiment_controller.go` threads that command onto the evaluator pod as
  `TIDE_GATE_COMMAND` for the task rung — so the evaluator DID run it.
- The evaluator pod mounts `/workspace` (and every sibling worktree under
  it) read-only (`jobspec.go` `opts.ReadOnly`, probes a/c).
- Decisive negative proof, run inside the REAL freshly built image: the
  old cwd-direct shape against a `package main` fixture on a `:ro` mount →
  `copying .../exe/a.out: open ...: read-only file system`, exit 1.

Therefore the substituted `CandidateGateResult` in relap-5 can only have
read `FAIL (exit_code=1)` (or `unavailable`) — never PASS. The APPROVED
verdict's "passing gate result" phrase was the LLM judge's own narration
contradicting its deterministic evidence (the floor template's
"FAIL dominates" instruction was not honored on that axis). The mechanism
is a real defect and is fixed at the root: the gate command now runs
against a writable staged copy under TMPDIR (`/scratch` in the evaluator
pod) — command-agnostic, sibling worktree never written, staging failure
degrades to a visible `unavailable`, never PASS. Probe (d) now mirrors the
staged-copy shape with a representative `package main` smoke fixture (the
old `package smoke` fixture discarded the object and passed vacuously);
probe (e) mounts a throwaway host copy so the fixture's binary never lands
in the repo tree. Operator note: relap-5's APPROVED floor verdict cited a
gate signal that could not have been PASS at that time — the phase's
other floor criteria (commit fidelity, diff, trace) were judged from real
evidence, but the gate axis of that verdict should be discounted; the
next billable lap on this fixture will exercise the fixed path.

### WR-02 — redact-then-truncate restored at the inner snippet cut (FIXED)

RED-first: a `sk-ant-` key straddling the 200-char `_tool_result_snippet`
boundary leaked its head fragment past the outer chokepoint. `redact.string`
now runs on the full normalized text BEFORE the inner truncation — D-09's
locked ordering holds at every truncation site.

### WR-03 — NetworkPolicy selector claim verified TRUE and pinned (TEST ADDED)

Evidence: the chart's static selector matches `tideproject.k8s/role In
{planner, executor, verifier}` on POD labels, and `BuildJobSpec` stamps the
role label onto the pod template for every dispatch class (a task-rung
sibling is an ordinary `JobKindExecutor` dispatch). New unit test
`TestBuildJobSpec_DispatchRoleLabels_SelectedByEgressNetworkPolicy` pins
all three roles against the chart template text; the docstring now cites
the pin instead of asserting in prose. Not a live-egress proof for the
executor role (the Layer-B egress test still probes `role=planner` only) —
noted as an acceptable residual since the selector/label pair is now
drift-guarded at unit speed.

### WR-04 / IN-01 / IN-02 (FIXED with CR-01)

WR-04: before the deterministic commit, any agent-created commits are
mixed-reset back to the checkout base, so the branch carries exactly ONE
TIDE-identity commit — a model-self-attributed commit never survives
(pinned by a test committing as "Rogue Model" mid-loop). Refused git
mutations are recorded into `RunEvidence.Commands` (exit 126) so the floor
judge sees the attempt. IN-01: with the reset, `git show HEAD` provably
covers the full dispatch delta (test asserts both the mid-loop-committed
and post-commit files appear in `artifacts`/`changedFileTotal`). IN-02:
`git status --porcelain=v1` pinned at both call sites, decoupling the
parse from `status.short`/porcelain-v2 config drift.

---

_Reviewed: 2026-08-04T01:03:47Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
_Fix pass: 2026-08-03, Claude (gsd-code-fixer) — 7 of 8 findings fixed/pinned, 1 cosmetic no-op_
