---
phase: quick-261020-jo7
plan: "01"
subsystem: testing
tags: [normal-gate, provenance, macos, setgid, gotmpdir]
requires:
  - phase: quick-261019-uix
    provides: Previous normal-gate failure and protected-state baseline
provides:
  - Authenticated ordinary normal-target PASS with group-correct GOTMPDIR
  - Immutable failed attempt, real TempDir/setgid control and exact regression controls
affects: [normal-test-gate, qualification]
tech-stack:
  added: []
  patterns: [Installed-only finite guard with exact process wait and immutable prior evidence]
key-files:
  created:
    - .planning/quick/261020-jo7-verify-the-normal-test-gate-outside-sand/261020-jo7-SUMMARY.md
  modified: []
key-decisions:
  - Correct the evidence runner's GOTMPDIR group without changing application code or tests
  - Require real testing.T.TempDir and exact uncached regression controls before the corrected full target
patterns-established:
  - Go 1.26 testing.T.TempDir selects GOTMPDIR directly; test the actual installed-runtime selector
requirements-completed: [QUICK-NORMAL-GATE-PROVENANCE]
duration: 35min
completed: 2026-10-20
---

# Quick 261020-jo7: Normal-gate environment verification

The corrected ordinary make test target passed with actual wait exit 0 after 722.384 seconds, retaining its original selectors, watchdogs, both recipes and final coverage merge. No application or test source changed.

## Outcomes and exact source

| Attempt | Source commit | Actual make exit | Duration | Result |
| --- | --- | --- | --- | --- |
| Initial outside-sandbox attempt | 2f37ed4c771f04c7599c8b52d9f4e8ff9e3840c2 | 2 | 527.934s | 44 passing and two failing package results; first recipe only |
| Corrected GOTMPDIR attempt | 1d19e64d8aaeafa1ab52cf8bbc8cfc29aa91d36f | 0 | 722.384s | Both ordinary recipes and coverage merge completed; zero failure lines |

Each revision differs from c92e39fe only by committed PLAN content. The original immutable worktree manifest retains expected_base 2f37ed4c; the corrected source is a verified descendant. Both attempts ran on the attached worktree-agent-gsd-jo7 branch outside the filesystem sandbox, with EUID 501, effective GID 20, installed Go 1.26.3, installed envtest 1.36.2, no downloads and the existing tools protected by exact make -o paths and variable pins.

The corrected log has 47 successful package results: 24 newly executed and 23 cached. These counts include the controller-helper recipe; cached lines are not new test execution. Two further packages reported no test files and 13 emitted coverage-only 0.0% lines, which are not counted as successful test assertions. Both formerly failing packages were newly executed: dashboard/api passed in 5.509 seconds and tide-import in 0.488 seconds. Nativeaudit passed in 120.780 seconds with 81.2% statement coverage. Controller helpers passed in 6.458 seconds with 35.9% coverage.

The complete ordinary first recipe retained its existing exclusions and VerificationLoopAccounting skip; the second retained its existing Controllers/Stage/Native exclusions. This is qualification of that ordinary target, not those excluded integration groups. No selectors or deadlines were added or changed.

## Evidence-driven environment correction

The initial attempt reproduced TestStageArtifactsExposeOwnOutcomeEvidenceWithoutAcceptance and TestRunEnvelopesBaseSetgid. Its TMPDIR was GID 20 and its disposable chmod probe passed, but GOTMPDIR was under the wheel-GID-0 private packet. Read-only installed-source inspection showed testing/testing.go:1460 explicitly calls os.MkdirTemp(os.Getenv("GOTMPDIR"), pattern); both failing tests use t.TempDir. The Makefile contains no TMPDIR/GOTMPDIR assignment. The installed-source excerpt, SHA-256 and directory stat chain remain preserved with the failed attempt.

Parent extended the active PLAN for a distinct corrected attempt. Both owned TMPDIR and GOTMPDIR now reside under the actual user temporary root and have UID 501, GID 20 and mode 0700. A standalone actual Go test proved testing.T.TempDir used that GOTMPDIR, inherited GID 20, and retained setgid after chmod. It exited 0 in 1.253 seconds. Both exact repository regressions then passed with -count=1 under the identical environment, actual wait exit 0 in 19.257 seconds. The full target launched only after these controls passed. No source fix or test waiver was needed.

## Resources, preservation and coverage

Neither attempt hit a guard. The corrected target's peak additional allocation was 1,996,349,440 bytes against the 4 GiB allowance and 512 MiB closure reserve. Its minimum observed host free space was 29,848,334,336 bytes, above the unchanged 8,275,640,320-byte floor including margins. Build-cache growth, both separately owned temporary directories and the corrected packet were measured without double-counting; the prior packet allocation was recorded as baseline. After direct make wait the owned process group was absent. Individual descendant exit statuses remain UNKNOWN.

The corrected merged coverage is 1,884,192 bytes / 23,131 lines. Controller coverage is 1,017,193 bytes / 11,732 lines. Independent byte comparison verified that the merged profile ends in the exact controller profile contents after its header. Copies remain in the corrected packet for worktree cleanup.

Tracked application/generated files are unchanged. All nine protected file/tool records and three unrelated worktree heads match the original baseline; the three protected user files retain mode 0600. Installed tool hashes, sizes, symlinks, modes and mtimes match. No cluster, container, volume, kubeconfig, Docker settings, acceptance document or STATE mutation occurred.

## Immutable artifacts and handoff

Initial attempt: /tmp/tide-normal-gate-20261020-jo7. Its final-handoff.json remains unchanged, SHA-256 56b59f852bb461b50e1732d4e96299ad619517d018b4405d135977479caa82ea. Parent rescued the initial SUMMARY to initial-attempt-SUMMARY-original.md: 6,650 bytes, SHA-256 11849c514bafd00b6e36debc493af668a3b2568be2492dc735ed84b20fdab87c. The original manifest's SUMMARY reference relocates to this authenticated rescue; the old manifest was not rewritten. Executor rechecked all 12 other artifact hashes and this rescued SUMMARY after the corrected target.

Corrected attempt: /tmp/tide-normal-gate-20261020-jo7/corrected-gotmpdir. Its final-handoff.json binds this exact combined SUMMARY, both controls, guard, source/preflight, launch/process/resource samples, entire log, result summary, coverage copies, closure verification and package inventory. Packet mode is 0700 and private files are 0600. All artifacts were created exclusively.

| Corrected artifact | SHA-256 |
| --- | --- |
| normal-make-test.log | 768908264b7df22223d665469278f9fe40f2daf5f25cc88e02245fee3cef711d |
| normal-make-test-process.json | f55e5878514e754ffc9d2d23c1dd69c7b44625a3b54baab52713e6d9c9a89e73 |
| check-normal.py | 2d1eee4b73b8bf3d6e19a73a9689b9d58be3024278a089a74d11544703b16d18 |
| cover-merged.out | ce1c23cfec2f819e2acd8ef52fa61e1b9633c3699ad3b6c2a298876c6b4e483b |
| cover-controller-unit.out | 23a1d57618d45d3cad6d7eb99c0f3a018424c13e175d2b2fe625751c5f06beab |

## Scope, deviations and remaining gates

The initial packet already contained the parent's immutable manifest and focused-control witness. Executor authenticated them and refused to overwrite any run artifact rather than rejecting this authorized fresh run. Parent's focused tool transcript remains accurately distinguished from direct Popen evidence. Parent explicitly requested the read-only installed-runtime follow-up, reviewed the result and committed task 2 before the corrected attempt. No arbitrary repeat was made.

No source commit was expected or made. This combined SUMMARY is uncommitted for exact parent rescue before SDK cleanup. Parent owns durable docs and STATE updates. Earlier sandbox failures, initial attempt failure and historical race failures remain immutable. The normal-target PASS closes no A01–A19 requirement by itself. Different-depth concurrency, broader race/native groups, accepted browser/session/growing-stream/accessibility checks, representative coding and full adoption remain open.

## Self-Check

PASS: both distinct target outcomes, actual waits, source identities, real temporary-directory control, exact regression controls, complete logs, resource samples, package inventory, merged coverage and protected-state evidence are retained. The corrected ordinary target is qualified within its existing scope.
