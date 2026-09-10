---
phase: 60-executor-rung-migration
plan: 11
subsystem: infra
tags: [docker, go-toolchain, langgraph, readonlyrootfilesystem, gocache, gap-closure]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: "plan 60-08's Go toolchain layer on tide-langgraph-verifier + testdata/go-toolchain-smoke fixture; plan 60-07's live billable proof (relap-4) that root-caused this defect"
provides:
  - "tide-langgraph-verifier's Go GOCACHE/GOPATH derived from HOME instead of hardcoded /tmp paths, so the fixture gate command (go build ./... && go test ./...) succeeds under BOTH pod classes podjob.BuildJobSpec produces"
  - "two permanent, non-billable docker-run contract probes (d/e) in hack/scripts/test-verifier-readonly.sh guarding both pod classes' Go-cache write contract, wired into make test-verifier-readonly / ci.yaml"
affects: ["60-07 relap-5 (unblocked, not executed by this plan)"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Runtime-derived cache/module dirs from HOME (not hardcoded absolute paths) as the portable pattern for any HOME/TMPDIR-respecting toolchain running under a pod-class-discriminated (opts.ReadOnly) image"
    - "docker run --tmpfs mount must add an explicit exec option to faithfully reproduce a K8s plain disk-backed emptyDir{} (Docker's --tmpfs defaults noexec; K8s emptyDir with no Memory medium does not)"

key-files:
  created: []
  modified:
    - hack/scripts/test-verifier-readonly.sh
    - cmd/tide-langgraph-verifier/Dockerfile
    - .planning/phases/60-executor-rung-migration/deferred-items.md

key-decisions:
  - "Took option (b) from the relap-4 deferred-item (repoint GOCACHE/GOPATH via HOME), not option (a) (mount a writable /tmp emptyDir) — narrower blast radius, matches the existing HOME/TMPDIR=/scratch jobspec redirect, and generalizes to any future HOME-respecting toolchain (cargo/npm) without a jobspec change"
  - "readOnlyRootFilesystem stays true; no new writable mount added — the fix reuses the existing /scratch emptyDir via HOME redirection, PodSpec is byte-identical (no jobspec.go change)"

patterns-established:
  - "Pod-class discriminator for this image's two dispatch shapes is opts.ReadOnly (internal/dispatch/podjob/jobspec.go), not Kind — JobKindExecutor call sites never set ReadOnly, so the write-capable pod never gets the HOME override"

requirements-completed: [MIG-05]

# Metrics
duration: ~20min
completed: 2026-08-03
---

# Phase 60 Plan 11: Executor Rung Migration — Gap Closure (Go Cache Env Alignment) Summary

**Removed tide-langgraph-verifier's hardcoded `GOCACHE=/tmp/go-build`/`GOPATH=/tmp/go` and set `HOME=/tmp` instead, so `go build ./... && go test ./...` derives a uid-1000-writable cache location from HOME under both the read-only evaluator pod contract (HOME=/scratch via jobspec) and the write-capable executor-sibling pod contract (HOME=/tmp via image default) — closing the relap-4 defect that false-blocked every real task-rung floor evaluation.**

## Performance

- **Duration:** ~20 min
- **Completed:** 2026-08-03T23:15:26Z
- **Tasks:** 2 completed
- **Files modified:** 2 declared (`hack/scripts/test-verifier-readonly.sh`, `cmd/tide-langgraph-verifier/Dockerfile`) + 1 bookkeeping (`deferred-items.md`)

## Accomplishments

- RED-first: added probe (d) reproducing the exact read-only evaluator pod contract (`--read-only`, `/scratch` tmpfs, fixture mounted `:ro`, `HOME=/scratch`/`TMPDIR=/scratch`, `--user 1000:1000`) and confirmed it fails against the unfixed image with the EXACT relap-4 signature: `mkdir /tmp/go-build: read-only file system`
- Added probe (e) reproducing the write-capable executor-sibling pod contract (writable rootfs, no `/scratch`, no HOME/TMPDIR override) as a regression guard — green before and after
- GREEN: removed the hardcoded `GOPATH=/tmp/go`/`GOCACHE=/tmp/go-build` `ENV` lines from `cmd/tide-langgraph-verifier/Dockerfile`, added `HOME=/tmp`; `GOTOOLCHAIN=local` and `CGO_ENABLED=0` retained unchanged
- `make test-verifier-readonly` now exits 0 with `PASS (d)`, `PASS (e)`, and `ALL PASSED`; probes a/b/c (the pre-existing mount/credential/rootfs proofs) remain green and byte-unchanged
- Closed the relap-4 entry in `deferred-items.md` in place, recording which option (b, not a) was taken and why

## Task Commits

Each task was committed atomically:

1. **Task 1: RED — add both pod-class Go-cache contract probes** - `85d69d4b` (test)
2. **Task 2: GREEN — derive Go's cache/module dirs from HOME** - `0ecafe25` (fix)

**Bookkeeping:** `d2f1a1f9` (docs: close relap-4 deferred-item entry)

## Files Created/Modified

- `hack/scripts/test-verifier-readonly.sh` - added probe (d) (read-only evaluator pod contract, RED-first) and probe (e) (write-capable executor-sibling pod contract, regression guard); probes a/b/c untouched
- `cmd/tide-langgraph-verifier/Dockerfile` - removed hardcoded `GOPATH=/tmp/go`/`GOCACHE=/tmp/go-build`, added `HOME=/tmp`, rewrote the block's comment to record the two-pod-class constraint and the plan 60-08 supersession
- `.planning/phases/60-executor-rung-migration/deferred-items.md` - appended a closing note under the relap-4 entry (Rule: append, don't recreate)

## Decisions Made

- **Option (b) over option (a):** repointing `GOCACHE`/`GOPATH` via `HOME` (this plan) rather than mounting a new writable `emptyDir` at `/tmp` on the evaluator pod. Rationale: narrower blast radius (image-ENV-only, zero `jobspec.go`/PodSpec change), matches the existing `HOME`/`TMPDIR=/scratch` WR-02 redirect already in place, and generalizes to any future HOME-respecting toolchain (cargo/npm) without further jobspec work — whereas (a) would need to touch `internal/dispatch/podjob` and widen the read-only pod's writable surface for a Go-specific problem.
- **`HOME` (not a Go-specific env var) is the derivation source**, per the plan's own design: Go's own runtime behavior is to derive `GOCACHE=$HOME/.cache/go-build` and `GOPATH=$HOME/go` when both are unset, so no new env var or wrapper script was needed — just removing the two hardcodes.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Probe (d)'s `--tmpfs /scratch` mount lacked the `exec` option, causing a false-negative post-fix**
- **Found during:** Task 2 (GREEN verification, after rebuilding the fixed image)
- **Issue:** After the Dockerfile fix, probe (d) still failed — but with a DIFFERENT error than the relap-4 signature: `fork/exec /scratch/go-build.../....test: permission denied`. Root cause: Docker's `--tmpfs /scratch` mounts `noexec` by default (`mount | grep scratch` confirmed `rw,nosuid,nodev,noexec,relatime`), unlike the real evaluator pod's `VolumeVerifierScratch`, which `internal/dispatch/podjob/jobspec.go` backs with a plain `corev1.EmptyDirVolumeSource{}` (no `Memory` medium) — an ordinary disk-backed directory that IS exec-capable. This was a fidelity bug in the new probe added by Task 1, not a defect in the Dockerfile fix.
- **Fix:** Added an explicit `exec` mount option (`--tmpfs /scratch:rw,exec,nosuid,nodev`) so the probe's writable scratch mount matches the real pod's exec-capable emptyDir. Verified directly (`mount | grep scratch` → no `noexec`) before re-running the full suite.
- **Files modified:** `hack/scripts/test-verifier-readonly.sh`
- **Verification:** Re-ran `make docker-build-langgraph-verifier && make test-verifier-readonly`; `MAKE_EXIT=0`, `PASS (d)`, `PASS (e)`, `ALL PASSED`.
- **Committed in:** `0ecafe25` (part of Task 2's commit — the probe fix and the Dockerfile fix were verified together in the same GREEN run)

---

**Total deviations:** 1 auto-fixed (1 bug fix in the newly-added test probe)
**Impact on plan:** Necessary for the probe to be a faithful, meaningful GREEN proof — without it, probe (d) would have stayed permanently red for a mount-fidelity reason unrelated to the fix under test. No scope creep; fix stayed inside the plan's own declared `hack/scripts/test-verifier-readonly.sh` file.

## Issues Encountered

- Three stale `docker-credential-desktop get` processes were present at session start (per the plan's own environmental note precedent from 60-08). Killed via `pkill -f "docker-credential-desktop get"` before the first build; both `make docker-build-langgraph-verifier` invocations completed normally afterward with the NORMAL `~/.docker/config.json` in place (no `DOCKER_CONFIG` redirect).
- Applied plan-checker correction 1 (exit-honest `&&` chain + fresh log path) for the Task 2 GREEN verification, so a rebuild failure could not have left the grep chain reading a stale log.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The relap-4 root cause is closed and permanently guarded by non-billable probes (d)/(e), wired into `make test-verifier-readonly` (already in `ci.yaml`).
- **Relap-5 of plan 60-07 Task 1 (a fresh billable re-lap against the fix) is explicitly NOT part of this plan** — per the plan's own `<success_criteria>` and this session's scope, the re-lap is deferred to a follow-up session/plan. The already-committed sibling branches from relap-4 may still be usable for a re-lap depending on how stale that evidence is judged to be (same cluster or a fresh re-dispatch).
- `readOnlyRootFilesystem` and the PodSpec are unchanged — no jobspec, chart, or controller code was touched by this plan, so no downstream code review is needed beyond the two declared files.

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*

## Self-Check: PASSED

- `hack/scripts/test-verifier-readonly.sh` — FOUND
- `cmd/tide-langgraph-verifier/Dockerfile` — FOUND
- `.planning/phases/60-executor-rung-migration/deferred-items.md` — FOUND
- `.planning/phases/60-executor-rung-migration/60-11-SUMMARY.md` — FOUND
- Commit `85d69d4b` (Task 1 RED) — FOUND
- Commit `0ecafe25` (Task 2 GREEN) — FOUND
- Commit `d2f1a1f9` (deferred-items close-out) — FOUND
- Commit `a7989311` (SUMMARY) — FOUND
