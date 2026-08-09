---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 09
subsystem: infra
tags: [conformance, kind, langgraph, credproxy, testing, live-proof, vendor-registry]

# Dependency graph
requires:
  - phase: 63-05
    provides: "internal/pricing provider-neutral price tables (drift-check precedent this suite's evidence pointers cite)"
  - phase: 63-06
    provides: "init_chat_model construction in the unified LangGraph image — the dispatch surface this suite exercises"
  - phase: 63-07
    provides: "prefixed credproxy routes (/anthropic, /openai) + D-06 vendor-override-requires-model gate — the routing path D-16 requires the suite to go through"
provides:
  - "hack/scripts/conformance-provider.sh — the three-leg live conformance driver (verifier golden verdict, planner child-CRD round-trip, executor smoke), parameterized by vendor/model/secret-name/image, key-guarded and capped"
  - "test/integration/kind/testdata/conformance-fixture/ — the reusable two-provider kind fixture (namespace.yaml, hierarchy.yaml, README.md)"
  - "make conformance-provider target — developer-invoked only, excluded from every aggregate target"
  - "TestEnabledVendorsHaveConformanceRecord — the D-13 mechanical gate: an enabled vendor without a committed 3-leg PASS record fails a test"
  - "test/conformance/records/anthropic.md — the REAL (not template) evidence record from a live run, currently 1/3 legs PASS"
  - "A root-caused, live-verified finding that the LangGraph unified image's ordinary planner cannot emit materializable Task children (blocks MIG-06's planned CLI removal until fixed)"
affects: [63-10 (OpenAI conformance lap — reuses this same driver/fixture), 63-11/12/13 (CLI-deprecation removal plans — MUST NOT proceed until the LEG 2 gap below is fixed), any future vendor added to enabledVendors]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Live conformance driver reads GateDecision evidence from the verifier's findings.json (OBS-04 chain), never out.json — out.json never carries a verdict field"
    - "A hand-authored Task dispatches on wave-readiness alone (indegree==0), independent of its parent Plan's ValidationState — a Task included in the SAME apply as its Project races the Project's own clone Job (EnvelopeIn.Branch is empty pre-clone); defer the Task's apply until after clone completes"
    - "kubectl exec heredoc/here-string piping requires -i — without it stdin is never attached and `cat > file` silently produces a zero-byte file"
    - "Task loop terminal-state polling must include AwaitingApproval (the onExhaustion=requireApproval halt after MaxIterations), not just Succeeded|Failed|VerifyHalted"

key-files:
  created:
    - hack/scripts/conformance-provider.sh
    - test/integration/kind/testdata/conformance-fixture/namespace.yaml
    - test/integration/kind/testdata/conformance-fixture/hierarchy.yaml
    - test/integration/kind/testdata/conformance-fixture/README.md
    - test/conformance/records/anthropic.md
  modified:
    - Makefile
    - pkg/dispatch/vendor_registry_test.go
    - .planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md

key-decisions:
  - "The fixture pins Spec.Subagent.Image to the unified LangGraph image explicitly (a 4th __IMAGE__ placeholder), not just Vendor/Model — D-14 requires every role to ride this image, and the chart's current default is still the CLI image pre-MIG-06."
  - "LEG 1's evidence lives at .../envelopes/<task-uid>/findings.json, not out.json — a live-discovered driver bug, fixed."
  - "A hand-authored Task must be applied AFTER the Project clones and its prompt is seeded, not in the same apply as the rest of the hierarchy — a live-discovered race, fixed by splitting hierarchy.yaml's last document out of the initial apply."
  - "Per this plan's explicit instruction, a failing leg is recorded as FAIL in the committed record, never weakened to reach PASS — even though this makes TestEnabledVendorsHaveConformanceRecord fail project-wide. This is the D-13 gate's intended, fail-closed behavior, not an accident."

requirements-completed: [PROV-03]

# Metrics
duration: ~3h (extensive live-cluster investigation across 3 lap attempts)
completed: 2026-08-09
---

# Phase 63 Plan 09: Three-Leg Conformance Driver + Live Anthropic Mechanics Lap Summary

**Built and committed the full PROV-03 conformance harness (driver script, two-provider kind fixture, Makefile target, D-13 mechanical gate test) and ran it live against Anthropic on a fresh kind cluster — the mechanics lap surfaced and fixed three real driver bugs, and root-caused one vendor-independent product defect (the LangGraph image's ordinary planner cannot emit materializable Task children) that blocks the phase's planned CLI removal until a follow-up plan fixes it.**

## Performance

- **Duration:** ~3h (Tasks 1-2 ~1h; Task 3's live cluster setup, 3 lap attempts, and root-cause investigation ~2h)
- **Completed:** 2026-08-09
- **Tasks:** 3/3 executed (Task 3 completed its own stated mechanics-lap purpose — proving the harness catches real bugs — but did NOT achieve its literal "all three legs PASS" acceptance criterion)
- **Files modified:** 8 (5 created, 3 modified)

## Accomplishments

- A complete, reusable three-leg live conformance driver (`hack/scripts/conformance-provider.sh`) that dispatches through the REAL controller → Job → credproxy-sidecar → `tide-langgraph-verifier` image path (D-16), never a docker-direct bypass — key-guarded, cap-guarded, parameterized by vendor+model+secret-name+image so the SAME fixture serves both Anthropic and (in plan 63-10) OpenAI.
- `TestEnabledVendorsHaveConformanceRecord` (TDD RED→GREEN, `pkg/dispatch/vendor_registry_test.go`) makes D-13's same-commit discipline mechanical: an enabled vendor without a committed 3-leg PASS record fails the build, naming the exact missing path or failing leg. Demonstrated live with a temporary bogus vendor, then reverted (`git diff pkg/dispatch/vendor_registry.go` empty).
- **The mechanics lap did exactly what it exists to do**: proved the harness dispatches, observes, and reports correctly, and caught THREE real bugs in the driver itself (all fixed) plus ONE real, previously-unknown product defect in the LangGraph image (root-caused, not yet fixed — out of this plan's scope, flagged as blocking).
- LEG 1 (verifier golden verdict) PASSED live: a real Anthropic-backed verifier dispatch produced a parsed `GateDecision` (`REPAIRABLE`, with structured findings) on all 3 repair attempts — proving the LangGraph image's structured-output contract works end-to-end under `init_chat_model`.

## Task Commits

Each task was committed atomically:

1. **Task 1: Author the three-leg conformance driver, fixture, and make target** - `6b3661a7` (feat)
2. **Task 2 (TDD RED): add failing test for the D-13 gate** - `0ad884d5` (test)
3. **Task 2 (TDD GREEN): commit initial anthropic conformance record** - `94f5a14b` (feat)
4. **Fix found before Task 3's live spend: pin fixture Image to the unified LangGraph image** - `e79296bb` (fix)
5. **Task 3: live-run the suite against anthropic; fix driver bugs found live; record real (mixed) results** - `2d9cf383` (test)

_No plan-metadata commit yet — this is a worktree-isolated parallel executor; STATE.md/ROADMAP.md updates are orchestrator-owned after merge._

## Files Created/Modified

- `hack/scripts/conformance-provider.sh` - The live driver: PROVIDER/MODEL validation, key-file guard, fixture-cap self-check, kind-cluster prerequisite check, applies the reused `examples/projects/medium` git remote, splits hierarchy.yaml's Task out of the initial apply (clone-race fix), seeds the promptPath via `kubectl exec -i`, polls to terminal states (including `AwaitingApproval`), gathers LEG 1/2/3 evidence, emits a machine-readable record.
- `test/integration/kind/testdata/conformance-fixture/namespace.yaml` - Namespace + PVC + PVC-prewarm Pod + a PVC-mounted reader Pod + per-namespace `tide-subagent`/`tide-push`/`tide-reporter` SAs/Roles/RoleBindings.
- `test/integration/kind/testdata/conformance-fixture/hierarchy.yaml` - Project (parameterized Vendor/Model/Image/SecretName) + Milestone + Phase + two Plans (one hand-authored with a Task for legs 1+3, one deliberately un-materialized for leg 2's real planner dispatch) + the Task.
- `test/integration/kind/testdata/conformance-fixture/README.md` - Numbered apply-order documentation mirroring existing billable-fixture conventions.
- `Makefile` - `conformance-provider` target, excluded from every aggregate target (`test`/`test-int*`/`lint`/`all`).
- `pkg/dispatch/vendor_registry_test.go` - `TestEnabledVendorsHaveConformanceRecord` + `conformanceRecordsDir`/`conformanceLegs` helpers, stdlib-only (SUB-01 import firewall).
- `test/conformance/records/anthropic.md` - The real evidence record (see Deviations for the full mixed-result writeup).
- `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md` - Logged the LEG 2 product defect (flagged CRITICAL, not deferred-as-out-of-scope) and the open go-build-environment question.

## Decisions Made

- **Fixture Image pinned explicitly to the unified LangGraph image**, not left to the chart default (which is still the CLI image pre-MIG-06) — otherwise the suite would silently prove nothing about `init_chat_model` for the planner/executor legs. Found and fixed before any live spend (Task 3 pre-flight).
- **LEG 1's evidence source is `findings.json`, not `out.json`** — `out.json` never carries a `"verdict"` key; the verifier's parsed `GateDecision` lands at the OBS-04 findings-chain path. Live-discovered, fixed.
- **The Task must be applied AFTER the Project clones and the prompt is seeded**, not in the same `kubectl apply` as the rest of the hierarchy — a hand-authored Task dispatches on wave-readiness (indegree==0) alone, independent of `Plan.Status.ValidationState`. This contradicts the reasoning several PRIOR fixtures' own README comments state ("Task IS included directly... safe... reconcileWaveMaterialization... refuses to run until ValidationState=='Validated'") — that reasoning covers the ValidationState-gated leg correctly, but does NOT cover the Project-clone race THIS fixture is the first to exercise (a Task applied in the same breath as its own not-yet-cloned Project). Live-discovered via the "empty branch" worktree-setup failure, fixed by document-splitting the fixture apply.
- **A failing leg is recorded as FAIL in the committed record, never weakened to reach PASS** — per the plan's own explicit Task 3 instruction. `test/conformance/records/anthropic.md` now shows 1 PASS + 2 FAIL, which correctly fails `TestEnabledVendorsHaveConformanceRecord` project-wide. This is deliberate, plan-mandated, fail-closed behavior — not an accident, and not something this executor should have silently avoided by leaving the (inaccurate) Task-2-authored historical-evidence placeholder in place.

## Deviations from Plan

### Auto-fixed Issues (Rule 1 — bugs found and fixed during Task 3's live run)

**1. [Rule 1 - Bug] Fixture Image left unpinned would have silently bypassed init_chat_model for 2 of 3 legs**
- **Found during:** Task 3 pre-flight review, before any live spend
- **Issue:** The fixture set `Spec.Subagent.Vendor`/`.Model` but not `.Image`; the chart's current default subagent image is still the CLI image (MIG-06's flip is a later plan), so the planner and executor legs would have dispatched through the wrong runtime entirely, proving nothing about `init_chat_model`.
- **Fix:** Added a fourth `__IMAGE__` placeholder to hierarchy.yaml, substituted by the driver (default `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`).
- **Files modified:** `test/integration/kind/testdata/conformance-fixture/hierarchy.yaml`, `hack/scripts/conformance-provider.sh`
- **Verification:** `kubectl describe pod` on the live executor/verifier pods confirmed `Image: ghcr.io/jsquirrelz/tide-langgraph-verifier:test` for both roles.
- **Committed in:** `e79296bb`

**2. [Rule 1 - Bug] Task dispatched before the Project finished cloning, failing closed on "empty branch"**
- **Found during:** Task 3, first live lap
- **Issue:** Applying the Task in the same `kubectl apply` as the Project raced the Project's clone Job. `EnvelopeIn.Branch` (`pkg/dispatch/envelope.go`) is populated from `Project.Status.Git.BranchName`, empty (and `omitempty`-dropped from the wire) until `CloneSucceeded`. The dispatched executor's LangGraph worktree pre-step (`verifier/commit.py:ensure_worktree`) fails closed: `"worktree-setup-failed: ensure_worktree: empty branch"` — exit 1 before any real API call (zero tokens billed, but a wasted dispatch).
- **Fix:** Split hierarchy.yaml's last document (confirmed the sole Task) out of the initial apply; apply everything else first, wait for `Status.Git.CloneComplete==true`, seed the prompt, THEN apply the Task.
- **Files modified:** `hack/scripts/conformance-provider.sh`
- **Verification:** Re-ran live — the executor pod's worktree step succeeded, real work committed (`git log` inside the worktree shows commit `0025b3f`).
- **Committed in:** `2d9cf383`

**3. [Rule 1 - Bug] `kubectl exec` without `-i` silently produced a zero-byte promptPath, causing a real Anthropic API 400**
- **Found during:** Task 3, second live lap (after fix #2)
- **Issue:** The prompt-seeding step piped a here-string into `kubectl exec ... -- sh -c "cat > file"` without the `-i` flag. Without `-i`, `kubectl exec` never attaches stdin to the remote process, so `cat` received no input and created a 0-byte file. The executor then dispatched with an empty inline prompt, and the real Anthropic API returned `400 - messages.0: user messages must have non-empty content` (a request-validation failure — Anthropic does not bill tokens for a 400, confirmed no cost impact, but the dispatch attempt was wasted).
- **Fix:** Added `-i` to the `kubectl exec` invocation.
- **Files modified:** `hack/scripts/conformance-provider.sh`
- **Verification:** Re-ran live (third lap) — `kubectl exec ... cat <path>` confirmed the seeded file now carries the real prompt JSON; the executor's real dispatch succeeded (`exitCode: 0, changedFileCount: 1, terminalReason: "completed"`).
- **Committed in:** `2d9cf383`

**4. [Rule 1 - Bug] LEG 1's evidence-reading targeted the wrong file, and the terminal-state poll missed a real terminal phase**
- **Found during:** Task 3, third live lap
- **Issue:** (a) LEG 1's script read `out.json` for a `"verdict"` field — `out.json` never carries one (it's the executor's own summary/RunEvidence envelope); the verifier's real, parsed `GateDecision` lands at `.../envelopes/<task-uid>/findings.json` (the OBS-04 findings-chain path). (b) The poll loop's terminal-state set (`Succeeded|Failed|VerifyHalted`) omitted `AwaitingApproval` — the `onExhaustion=requireApproval` halt state a Task reaches after `MaxIterations` REPAIRABLE verdicts (the chart default is 3). The Task genuinely reached this stable terminal state, but the loop kept spinning toward its own 900s timeout.
- **Fix:** (a) Re-pointed LEG 1's read at `findings.json`. (b) Added `AwaitingApproval` to the terminal-state case statement.
- **Files modified:** `hack/scripts/conformance-provider.sh`
- **Verification:** Confirmed live: `findings.json` on the PVC showed `{"verdict": "REPAIRABLE", "summary": "1 of 1 gate command(s) failed", ...}` — a real, well-formed, parseable `GateDecision`. LEG 1 now correctly reports PASS.
- **Committed in:** `2d9cf383`

---

**Total deviations:** 4 auto-fixed (all Rule 1 — bugs discovered and fixed within this plan's own driver script, no scope expansion into other files).
**Impact on plan:** All four fixes were necessary for the driver to work at all; none weakened any assertion. The fixes are what made it possible to observe the REAL, honest leg-by-leg outcome documented below — which is itself the mechanics lap's whole point.

### NOT auto-fixed (Rule 4 territory — out of this plan's scope, flagged for a follow-up plan)

**5. [Real product defect, root-caused, not fixed] The LangGraph image's ordinary (non-rung) plan-level planner cannot emit materializable Task children**
- **Found during:** Task 3, all three live laps (consistent across every attempt)
- **Issue:** `internal/reporter/materialize.go`'s Task-child case copies `child.SourcePath` onto the mandatory (`MinLength=1`) `Task.Spec.PromptPath` — `pkg/dispatch.ChildCRDSpec.SourcePath` is documented as "set BY THE SUBAGENT... when a child file is read off the PVC." The LangGraph image's `cmd/tide-langgraph-verifier/verifier/childcrd.py` `ChildCRDSpec` Pydantic model has **no `source_path` field at all**, and an ordinary planner (`role=="planner"`, `rung==""`) has `is_repo_write_capable()==False` — no worktree, no `write_file` tool — so it is structurally incapable of producing one. The reporter's materialization then fails closed with `spec.promptPath: Invalid value: "": spec.promptPath in body should be at least 1 chars long`, and the whole planner Job retries indefinitely without ever converging (observed: two duplicate `add-salute-function` emission attempts on the rogue dispatch alone).
- **Why not fixed here:** This is a genuine architectural gap in the LangGraph image's Task-child emission mechanism (it needs SOME way to record a durable, PVC-resident prompt artifact and report its path back — mirroring what the CLI subagent's file-write-based emission has always done), not a small localized bug. It touches Python source entirely outside this plan's declared file scope and requires a real design decision (does the reporter write the file itself from an inline prompt field, or does the LangGraph image gain a narrow non-worktree "write to workspace/children/" tool that preserves the D-A4 zero-repo-write invariant for ordinary planners?).
- **Significance:** Every prior "plan rung" proof (Phase 57/57.1) exercised the RUNG-MARKED shadow-pair mechanism — comparing CLI-vs-LangGraph candidates via a completely different materialization path (`ensureRungWinnerCarried`, winner-carry) — never the ORDINARY hierarchy planner path this fixture's leg 2 exercises. This appears to be the first time an ordinary LangGraph plan-level planner's Task-child emission has ever run end-to-end in this project's history, and it fails 100% of the time. **This directly blocks MIG-06's planned CLI removal**: the CLI subagent is currently the ONLY runtime in this project that correctly emits materializable Task children for an ordinary planner. Removing it before this gap is closed would break the single most fundamental planner operation in the system (every Plan must decompose into Tasks for any work to happen at all).
- **Recommendation:** A dedicated gap-closure plan, sequenced BEFORE any of 63-11/12/13 (CLI removal), root-causing the intended design (reporter-writes-the-file vs. LangGraph-gains-a-narrow-write-tool) and fixing it with a RED-first regression test exercising an ordinary (non-rung) plan-level planner end-to-end — the exact test class that was missing.
- **Logged:** `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md`, `test/conformance/records/anthropic.md`'s LEG 2 entry.

**6. [Open question, not root-caused] The verifier's gate command (`go build ./...`) failed inside the sandbox despite the identical code building cleanly outside it**
- **Found during:** Task 3, third live lap — all 3 repair attempts
- **Issue:** `run_gate_command`'s `go build ./... && grep -q 'func Conform' main.go` returned `exit_code=1` against the executor's real, correct committed code (verified: the exact same `main.go` content builds with `go build ./...` exit 0 locally). This kept the Task loop from ever reaching a clean `Succeeded` (it exhausted at `AwaitingApproval` after 3 REPAIRABLE verdicts), which cascaded into LEG 3's remote-branch check failing (a real commit exists on the Task's local worktree branch, confirmed via direct PVC/bare-repo inspection — `git log` shows commit `0025b3f` on `tide/wt-ed76d0e6-...` — but it was never pushed to the remote since push apparently only happens for a `Succeeded` task).
- **Ruled out:** the code itself (builds fine locally); an empty `go.sum` (zero external deps — no network/checksum-DB fetch should be needed); the GOCACHE/HOME-under-read-only-root wiring (the `/scratch` emptyDir + `HOME=/scratch`/`TMPDIR=/scratch` env override for the `opts.ReadOnly` verifier variant is present in `internal/dispatch/podjob/jobspec.go`, matching Phase 60's documented fix).
- **Not isolated further:** the gate command's own captured stdout/stderr is not persisted anywhere retrievable beyond the one-line `findings.json` evidence string (`"command ... exited with exit_code=1"`); getting the real compiler error would need either a code change (persist full gate-command output) or a live debug session with pod-exec access mid-run.
- **Recommendation:** A `/gsd-debug` session (or the same follow-up gap-closure plan) should reproduce this directly against the real `tide-langgraph-verifier:test` image with a shell into the running verifier pod, capturing the actual `go build` stderr.

## Issues Encountered

- **Rogue dispatches (operational, cost-only, not a correctness blocker):** Both live laps triggered TWO unintended real dispatches beyond the fixture's own 3 intended legs — a plan-level rogue planner against `conformance-fixture-verifier-task-plan` (matching this project's already-documented "Levels.plan resolves for ANY plan-level dispatch" class), and a project-level rogue planner against the Project itself (a new instance of the same class, since `Project.Spec.OutcomePrompt` being set apparently triggers the Project's own MILESTONE.md-authoring dispatch regardless of already having a hand-authored Milestone). Both completed cheaply (haiku-tier, tiny prompts, `exitCode 0`) with small real spend, neither invalidated any of the three intended leg assertions. Not fixed in this plan (matches the project's established "rogue-Job note (operational, not a product defect)" precedent from prior fixtures) — a future revision of this fixture could proactively delete these Jobs post-dispatch, mirroring `shadow-pair-task-rung/README.md`'s own step 5.
- **Two background-process management mistakes early in Task 3** (a shell `&` combined with `run_in_background:true` caused a premature "completed" notification while the underlying `make test-int-kind-prep` process was still building images, detached but not lost) — recovered by locating the orphaned PID and blocking on it properly; no data lost, just extra polling steps. Documented here for process-hygiene awareness, not a code deviation.

## Known Stubs

None — every artifact this plan created is directly exercised by either the gate test (`TestEnabledVendorsHaveConformanceRecord`) or the live driver run; no placeholder/mock wiring was introduced.

## Threat Flags

None — all new surface (the driver script, the fixture, the reader Pod, the D-13 gate test) is covered by this plan's own `<threat_model>` register (T-63-09-01 through T-63-09-SC). Two transient, uncommitted debug Pods (`git-worktree-inspect`, `conformance-fixture-git-check-*`) were created and deleted during live diagnosis to inspect PVC/git state directly — neither is part of any committed artifact and both were removed before cluster teardown.

## User Setup Required

None - no external service configuration required (the Anthropic key at `~/.tide/anthropic.key` was already present per this project's durable host convention).

## Next Phase Readiness

- **The conformance harness itself is proven correct and reusable**: 4 real driver bugs were found and fixed live; the driver now correctly dispatches through the real path, reads the right evidence files, and reports honest leg-by-leg results. Plan 63-10's OpenAI lap can reuse this SAME driver/fixture unmodified (just `PROVIDER=openai MODEL=<explicit-id>` once `~/.tide/openai.key` exists).
- **`TestEnabledVendorsHaveConformanceRecord` is now RED for anthropic** (2 of 3 legs FAIL) — this is the correct, intended, plan-mandated fail-closed state. `go test ./pkg/dispatch/...` and `make lint`'s dependency chain will show this failure until the LEG 2 defect (item 5 above) is fixed and a genuinely passing record is committed. This is NOT this plan's own scope creep to fix — the plan explicitly instructs recording the FAIL and stopping.
- **BLOCKER for 63-11/12/13 (CLI-deprecation removal):** do not proceed with removing `internal/subagent/anthropic/` or the CLI image until the LEG 2 gap (item 5) is closed. The CLI is currently the only runtime proven to correctly emit Task children from an ordinary plan-level planner dispatch.
- **Recommended immediate next step:** a dedicated gap-closure plan (or `/gsd-debug` session) addressing item 5 (design + fix the LangGraph ordinary-planner Task-child emission gap) and, ideally in the same pass, item 6 (root-cause the verifier sandbox's `go build` failure). Once both are fixed, re-run `make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5 RECORD_OUT=test/conformance/records/anthropic.md` to produce a genuinely all-PASS record.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-09*

## Self-Check: PASSED

All 8 declared created/modified files verified present on disk (`ls -la`). All 5 commit hashes (`6b3661a7`, `0ad884d5`, `94f5a14b`, `e79296bb`, `2d9cf383`) confirmed present in `git log --oneline --all`.
