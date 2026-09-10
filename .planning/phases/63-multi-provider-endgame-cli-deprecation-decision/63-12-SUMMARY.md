---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 12
subsystem: infra
tags: [go, kubernetes, helm, ci, provider-firewall, chart, release]

# Dependency graph
requires:
  - phase: 63-11
    provides: the proven live tidepool reduce path on the LangGraph image and the chart/manager default-image flip away from the CLI image
provides:
  - a tree with zero CLI-runtime code (internal/subagent/anthropic/, cmd/claude-subagent/, cmd/tide-spike/, images/claude-subagent/ all deleted)
  - zero CLI-image build/release entries (release.yaml matrix, Makefile docker-buildx-snapshot line, spike target all removed)
  - a chart (charts/tide/values.yaml, sourced from hack/helm/tide-values.yaml) with zero references to the removed image, still matrix-covered
  - every decision-doc survivor (internal/subagent/common, the Subagent interface, tidepool/SystemExperiment machinery, the stub-subagent image) intact and passing
affects: [63-13, release-pipeline, provider-firewall, cli-deprecation-decision-doc]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "A guard test that literally parser.ParseFile()'s a hardcoded file list (pkg/dispatch/writesite_guard_test.go) breaks at the parse step, not the assertion step, when one of its named files is deleted — removal plans must grep for AST-walking/file-path-literal tests, not just import statements."
    - "hack/scripts/verify-chart-images-published.sh scans values.yaml for ANY ghcr.io/jsquirrelz/* token including doc comments, not just templated keys — a chart-image removal must scrub prose mentions of the image name, not just the values.yaml key."
    - "The providerfirewall analyzer's internal/subagent/ harness-adapter exemption is architecturally generic (any concrete Subagent implementation), not anthropic-specific — its synthetic must-not-fire fixture re-homes to a vendor-neutral path (valid/internal/subagent/exampleprovider) rather than being deleted, keeping the exemption itself under regression test."

key-files:
  created: []
  modified:
    - internal/reporter/tracesynth.go
    - internal/reporter/materialize.go
    - internal/subagent/common/stream_reader.go
    - internal/controller/pricing_fallback.go
    - internal/pricing/pricing.go
    - internal/pricing/pricing_test.go
    - pkg/dispatch/envelope.go
    - pkg/dispatch/envelope_test.go
    - pkg/dispatch/pricing.go
    - pkg/dispatch/provider.go
    - pkg/dispatch/provider_test.go
    - pkg/dispatch/writesite_guard_test.go
    - tools/analyzers/providerfirewall/analyzer.go
    - tools/analyzers/providerfirewall/analyzer_test.go
    - hack/helm/tide-values.yaml
    - charts/tide/values.yaml
    - .github/workflows/release.yaml
    - Makefile

key-decisions:
  - "The plan's own files_modified frontmatter list (14 paths) was incomplete for comment-only cleanup — the acceptance criterion's own grep sweep (project-wide .go files, not just the named list) caught 9 additional files (pkg/dispatch/{envelope,envelope_test,pricing,provider,provider_test}.go, internal/controller/pricing_fallback.go, internal/pricing/{pricing,pricing_test}.go, pkg/dispatch/writesite_guard_test.go) still citing the deleted path. Fixed all of them so the acceptance grep is genuinely satisfied, not just satisfied against the named list."
  - "pkg/dispatch/writesite_guard_test.go required a real code fix, not a comment edit — it parser.ParseFile()'s two now-deleted files by literal path. Trimmed writeSiteFiles to the sole survivor (cmd/stub-subagent/main.go) and re-baselined minPopulatedLiteralInventory from 15 (across three files) to 17 (the actual populated-literal count in stub-subagent alone, computed by running the test, not estimated)."
  - "The providerfirewall exemption fixture was re-homed (git mv) from valid/internal/subagent/anthropic to valid/internal/subagent/exampleprovider rather than deleted — the internal/subagent/ harness-adapter carve-out is architecturally generic (for any future concrete Subagent implementation), so the must-not-fire regression case stays under test with vendor-neutral naming."
  - "internal/reporter/tracesynth.go's events.jsonl-parsing mechanism is now dormant (no in-tree runtime writes that format any more — the CLI was its sole producer, the LangGraph image self-instruments and skips it via SelfInstruments, and the stub-subagent never wrote it) but was deliberately NOT deleted: it is outside this plan's declared removal scope, cmd/tide-reporter/main.go's synthesizeSpans call site already tolerates a missing events.jsonl as a silent no-op, and it remains the adapter contract for any future non-self-instrumenting Subagent implementation."
  - "hack/scripts/verify-chart-images-published.sh scans values.yaml comments too, so both the images.claudeSubagent key AND every remaining ghcr.io/jsquirrelz/tide-claude-subagent doc-comment mention had to go — including the Phase-63-plan-11 deprecation-status paragraph, rewritten past-tense to reflect the completed removal."
  - "Makefile's docker-buildx-snapshot component count was corrected from 9 to 8 by counting the actual buildx build lines (8), not by assuming a decrement — the release.yaml workflow's own long-stale '8 matrix jobs' prose (actually 10, now 9) was left untouched as pre-existing, out-of-scope drift and logged to deferred-items.md rather than silently 'fixed' alongside this plan's unrelated change."

patterns-established:
  - "Comment-only reconciliation after a package deletion must be verified by re-running the SAME acceptance grep the plan specifies, not by re-reading the plan's own files_modified list — the list is a planning-time estimate, the grep is the actual contract."
  - "git mv + a subsequent Write-tool content edit on the moved file must both land in git add before commit — a git mv alone stages a 100%-similarity rename; the content edit sits unstaged on top and is silently excluded from a plain `git commit` without an explicit `git add` of that path."

requirements-completed: [MIG-06]

# Metrics
duration: ~55min
completed: 2026-08-12
---

# Phase 63 Plan 12: CLI Subagent Runtime Removal Summary

**Deleted the anthropic-CLI subagent package, binary, spike, and image (internal/subagent/anthropic/, cmd/claude-subagent/, cmd/tide-spike/, images/claude-subagent/) and every build/release/chart reference to it, while keeping the full decision-doc survivor set (internal/subagent/common, the Subagent interface, tidepool/SystemExperiment machinery, the stub-subagent image) intact and green.**

## Performance

- **Duration:** ~55 min
- **Completed:** 2026-08-12
- **Tasks:** 2 of 2 complete
- **Files modified:** 41 total (18 comment/config edits, 1 rename, 20 deletions, 2 deleted directories' contents)

## Accomplishments

- Deleted `internal/subagent/anthropic/` (11 files, ~2,800 lines), `cmd/claude-subagent/` (3 files), `cmd/tide-spike/` (the CACHE-01 cross-pod cache spike, CLI-specific by construction), `internal/eval/cost_replay_test.go` + its `stream_real.jsonl` fixture (the CLI's own stream-json wire-format replay test), and `images/claude-subagent/` (Dockerfile + .dockerignore).
- Reconciled every consumer found by the plan's mandated pre-deletion grep, plus 9 additional `.go` files the grep's own acceptance criterion (not the plan's `files_modified` estimate) surfaced as still citing the deleted path.
- Re-derived the `tools/analyzers/providerfirewall` exemption set against the post-deletion tree: confirmed via grep that no in-tree Go file imports an LLM SDK any more, then re-homed (not deleted) the analyzer's synthetic "must-not-fire" fixture from `valid/internal/subagent/anthropic` to `valid/internal/subagent/exampleprovider`, keeping both a must-fire and a must-not-fire case under test.
- Fixed a real (non-comment) breakage in `pkg/dispatch/writesite_guard_test.go`: its AST guard test literally `parser.ParseFile()`'s a hardcoded file list that named both deleted files. Trimmed the list to `cmd/stub-subagent/main.go` and re-baselined the populated-literal floor from 15 (estimated across three files) to 17 (the actual count for stub-subagent alone, measured by running the test).
- Removed the CLI image's entire build/release/chart surface in one change (Task 2): the `images/claude-subagent/` Dockerfile, the `tide-claude-subagent` release-matrix entry, the Makefile's `spike` target and its `docker-buildx-snapshot` buildx line (component count corrected 9→8, verified against actual build lines), and the `images.claudeSubagent` chart key plus every remaining `ghcr.io/jsquirrelz/tide-claude-subagent` token in `charts/tide/values.yaml`'s doc comments (the coverage gate scans comments too).
- Confirmed via the pre-deletion consumer grep (recorded below) and the post-deletion sweep that the removal did not touch a single survivor: `internal/subagent/common/`, the `Subagent` interface, tidepool/SystemExperiment machinery, and the stub-subagent image's own tests all pass unmodified.

### Pre-deletion consumer grep (Task 1, run before any edit)

`grep -rn "subagent/anthropic" --include='*.go' --include='*.sh' --include='*.yaml' --include='*.yml' --include='Makefile' . | grep -v '^./.planning' | grep -v '^./.worktrees'` returned the following hit classes (full raw output captured in the execution transcript; summarized here with disposition):

| Hit location | Disposition | Reason |
|---|---|---|
| `cmd/claude-subagent/*.go` (3 files) | Deleted | The binary itself |
| `cmd/tide-spike/main.go` | Deleted | CLI-specific spike |
| `tools/analyzers/providerfirewall/analyzer.go`, `analyzer_test.go` | Rewritten | Generic `internal/subagent/` exemption, not anthropic-specific |
| `tools/analyzers/providerfirewall/testdata/src/valid/internal/subagent/anthropic/allowed.go` | Rehomed | → `valid/internal/subagent/exampleprovider/allowed.go` |
| `tools/analyzers/providerfirewall/testdata/src/github.com/anthropics/anthropic-sdk-go/sdk.go` | Rewritten | Comment cites the rehomed fixture path |
| `test/integration/kind/testdata/{verify-panel-fixture,billable-judge-fixture}/*.yaml` (4 files) | Left | Not `.go`; not in `files_modified`; fixture comments describing a still-accurate in-pod read pattern (`readPromptArtifact`), out of scope |
| `internal/reporter/tracesynth.go` | Rewritten | Comment-only; behavior restated directly, dormancy noted honestly |
| `internal/reporter/materialize.go` (3 sites) | Rewritten | Comment-only; points at the LangGraph image's own mirror instead |
| `internal/controller/pricing_fallback.go` | Rewritten | Comment-only; not in plan's `files_modified`, caught by acceptance grep |
| `internal/eval/cost_replay_test.go` | Deleted | CLI stream-json replay test; subject dies with the package |
| `internal/systemloop/{promotion,candidate_controller,experiment_controller}_test.go` | Left untouched | Opaque `ChangedPaths` test-data strings, not real references (plan's own explicit instruction) |
| `internal/pricing/pricing.go`, `pricing_test.go` | Rewritten | Comment-only; not in plan's `files_modified`, caught by acceptance grep |
| `hack/check-pricing-drift.sh` | Left | Not `.go`; already says "the dying ... CLI package" — historically accurate, out of scope |
| `examples/projects/{large,dogfood}/*.yaml` (5 files) | Left | Not `.go`; historical/example outcome-prompt text for past or example runs, out of scope, not in `files_modified` |
| `pkg/dispatch/{envelope,envelope_test,pricing,provider,provider_test}.go` | Rewritten | Comment-only; not in plan's `files_modified`, caught by acceptance grep |
| `pkg/dispatch/writesite_guard_test.go` | Fixed (code + comment) | Real AST-walk guard parsing deleted files by literal path |

**cmd/tide-spike removal — workflow-invocation check:** `grep -rn 'make spike\b\|make spike$' .github/ hack/ docs/` returned zero hits for the bare `spike` target (only `spike-langgraph-tls`/`spike-openai-tls`, unrelated, unaffected targets). CACHE-F1 (direct-SDK cross-pod caching) remains the deferred todo it already was; removing the spike does not close it — the direct-SDK path (already the production default post-63-11) is what makes CACHE-F1 reachable, per the decision doc.

## Task Commits

Each task was committed atomically:

1. **Task 1: Delete the CLI runtime packages and reconcile every consumer** — `5ea9f338` (feat)
2. **Fixup: stage the re-homed providerfirewall fixture's content edit** — `39da3e4d` (fix) — see Deviations
3. **Task 2: Remove the CLI image's build, release, and chart surface atomically** — `b510d227` (feat)

**Plan metadata:** this commit (docs: this SUMMARY.md).

## Files Created/Modified

- `internal/subagent/anthropic/` (11 files) — deleted (the CLI-shell-out package)
- `cmd/claude-subagent/` (3 files) — deleted (the binary)
- `cmd/tide-spike/main.go` — deleted (CLI-specific cache spike)
- `internal/eval/cost_replay_test.go` + `testdata/fixtures/stream_real.jsonl` — deleted (CLI stream-json replay test)
- `images/claude-subagent/` (2 files) — deleted (Dockerfile + .dockerignore)
- `tools/analyzers/providerfirewall/analyzer.go`, `analyzer_test.go` — generic `internal/subagent/` exemption wording; test references the rehomed fixture
- `tools/analyzers/providerfirewall/testdata/src/valid/internal/subagent/{anthropic → exampleprovider}/allowed.go` — renamed + content rewritten (package name, comment)
- `tools/analyzers/providerfirewall/testdata/src/github.com/anthropics/anthropic-sdk-go/sdk.go` - comment path update
- `internal/reporter/tracesynth.go`, `materialize.go` — comment-only rewrites (4 sites)
- `internal/subagent/common/stream_reader.go` — package doc rewrite (D-C1 contract, vendor-neutral)
- `internal/controller/pricing_fallback.go` — comment-only rewrite
- `internal/pricing/pricing.go`, `pricing_test.go` — comment-only rewrites (4 sites)
- `pkg/dispatch/envelope.go`, `envelope_test.go`, `pricing.go`, `provider.go`, `provider_test.go` — comment-only rewrites
- `pkg/dispatch/writesite_guard_test.go` — real fix: `writeSiteFiles` trimmed to the survivor, `minPopulatedLiteralInventory` re-baselined 15→17
- `Makefile` — removed `spike` target + `docker-buildx-snapshot`'s claude-subagent line, corrected component count 9→8
- `.github/workflows/release.yaml` — removed the `tide-claude-subagent` matrix entry; reworded two QEMU-rationale comments
- `hack/helm/tide-values.yaml` (source) + `charts/tide/values.yaml` (regenerated via `make helm`) — removed `images.claudeSubagent` block and every remaining `tide-claude-subagent` token, including doc comments

## Decisions Made

See `key-decisions` in the frontmatter above for the full list. Summarized: the plan's `files_modified` list was a planning-time estimate, not the actual reconciliation scope — the acceptance grep (run against the whole `.go` tree) is what's authoritative, and it surfaced 9 files beyond the named list. `pkg/dispatch/writesite_guard_test.go` needed a genuine code fix (not just a comment edit) because it parses deleted files by literal path. The providerfirewall fixture was re-homed rather than deleted since its exemption is architecturally generic. `tracesynth.go`'s mechanism is now dormant but deliberately kept (out of declared removal scope, already tolerant of absence, and reusable by a future non-self-instrumenting runtime).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `pkg/dispatch/writesite_guard_test.go` parses deleted files by literal path**
- **Found during:** Task 1, post-deletion `go build`/test sweep
- **Issue:** `writeSiteFiles` hardcoded `cmd/claude-subagent/main.go` and `internal/subagent/anthropic/subagent.go`; the test's `parser.ParseFile()` would fail at the parse step (not a comment-only issue) once those files were deleted.
- **Fix:** Trimmed `writeSiteFiles` to `cmd/stub-subagent/main.go` (the sole surviving write site); re-baselined `minPopulatedLiteralInventory` from 15 to 17 by running the test against the new file list and reading the real count, not estimating.
- **Files modified:** `pkg/dispatch/writesite_guard_test.go`
- **Verification:** `go test ./pkg/dispatch/... -run TestEnvelopeOutWriteSites_AlwaysSetTerminalReason -v` passes.
- **Committed in:** `5ea9f338`

**2. [Rule 1 - Bug] Comment-only reconciliation was scoped too narrowly against the plan's `files_modified` list**
- **Found during:** Task 1, running the plan's own acceptance-criterion grep against the whole `.go` tree (not the named-file list)
- **Issue:** `pkg/dispatch/{envelope,envelope_test,pricing,provider,provider_test}.go`, `internal/controller/pricing_fallback.go`, and `internal/pricing/{pricing,pricing_test}.go` all still cited the deleted `internal/subagent/anthropic` path in comments, but were absent from the plan's `files_modified` list (which named only `internal/reporter/{tracesynth,materialize}.go` and `internal/subagent/common/stream_reader.go` for comment-only work).
- **Fix:** Rewrote each hit to describe behavior directly (referencing the surviving LangGraph mirror or simply removing the dead path citation), matching the task's own read_first framing ("comment-only references to the deleted package's file paths").
- **Files modified:** listed above.
- **Verification:** `grep -rln "subagent/anthropic" --include='*.go' .` returns only the three explicitly-excluded `internal/systemloop/*_test.go` opaque-path fixtures.
- **Committed in:** `5ea9f338`

**3. [Rule 1 - Bug] `git mv` + content edit didn't fully stage before the first commit**
- **Found during:** Post-Task-1-commit self-check
- **Issue:** `git mv` on the providerfirewall fixture staged a pure 100%-similarity rename; the subsequent content edit (package name, comment rewrite) via the Write tool was never explicitly `git add`'d, so the first commit captured the OLD content under the NEW path — silently reintroducing a `subagent/anthropic` hit and a `package anthropic` / directory-name mismatch.
- **Fix:** Staged and committed the actual content edit in a small follow-up commit (`39da3e4d`), never amending the already-created commit.
- **Files modified:** `tools/analyzers/providerfirewall/testdata/src/valid/internal/subagent/exampleprovider/allowed.go`
- **Verification:** `git show HEAD:...allowed.go` now shows the corrected content; `go test ./tools/analyzers/... -count=1` passes; the project-wide grep sweep is clean.
- **Committed in:** `39da3e4d`

**4. [Process deviation, non-functional] `images/claude-subagent/` deletion landed in the Task 1 commit instead of Task 2's**
- **Found during:** Post-Task-2 review
- **Issue:** `images/claude-subagent/` was `git rm`'d during early investigation (before the Task 1/Task 2 split was locked in) and remained staged through the Task 1 commit, so it landed there instead of in Task 2's commit alongside the rest of the build/release/chart surface removal.
- **Fix:** None needed — the deletion is squarely within Task 2's own declared scope (`images/claude-subagent/` is in Task 2's `<files>` list) and the final tree state is correct; only the commit attribution is imprecise. Documented here rather than rewriting history.
- **Files modified:** none (informational only).
- **Committed in:** `5ea9f338` (should have been `b510d227`)

---

**Total deviations:** 4 (2 Rule 1, 1 Rule 3, 1 non-functional process note).
**Impact on plan:** All three functional fixes were necessary for correctness — a broken test, an incomplete grep-driven scope, and an unstaged content edit that would have shipped a stale fixture. The fourth is a commit-attribution note with zero functional impact. No scope creep beyond the plan's own "reconcile every consumer" mandate.

## Issues Encountered

None beyond the deviations above.

## Known Stubs

None — this plan is purely subtractive; no new UI, data flow, or partial wiring was introduced.

## Threat Flags

None. This plan introduces no new network endpoints, auth paths, file-access patterns, or schema changes — it is a pure removal. All five STRIDE threats named in the plan's own threat register were addressed as designed:
- T-63-12-01 (DoS, over-broad deletion): mitigated — the survivor set (`internal/subagent/common`, `internal/eval`'s other tests) is asserted intact by `go test ./internal/eval/... ./internal/subagent/... -count=1` passing, and the pre-deletion consumer grep is recorded hit-by-hit above.
- T-63-12-02 (DoS, chart referencing an unbuilt image): mitigated — the chart key, comment tokens, Dockerfile, snapshot build line, and release matrix entry all moved in Task 2, gated by `make verify-chart-images-published` (green, 9 images).
- T-63-12-03 (EoP, provider-firewall exemption drift): mitigated — re-derived against the post-deletion tree, confirmed no in-tree LLM SDK import remains, both must-fire and must-not-fire cases still pass.
- T-63-12-04 (Repudiation, losing historical promotion resolvability): mitigated — no registry operation was performed at any point in this plan; published `ghcr.io/jsquirrelz/tide-claude-subagent` images remain pullable for historical `SystemExperiment.PreviousValue` resolution.
- T-63-12-05 (Tampering, stale comment references): mitigated — every comment-only reference to the deleted package's file paths was rewritten to state behavior directly (see the consumer-grep disposition table above); the `internal/systemloop` opaque-path test fixtures were identified as non-references and deliberately left alone.
- T-63-12-SC (Tampering, npm/pip/cargo installs): mitigated — this plan added zero packages to any ecosystem; `go build`/`go vet`/`go mod tidy` confirm no `go.mod`/`go.sum` drift.

## Deferred Items

Logged to `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md` (out of scope for this plan, pre-existing, not caused by this diff):

- `.github/workflows/release.yaml`'s own prose ("Gate 4 — build and push all 8 component images", "8 matrix jobs" in three places) has been stale since `tide-import`/`tide-langgraph-verifier`/`tide-egress-proxy` were added without updating the count — the real number was 10 before this plan (matching the decision doc), now 9. Left untouched; this plan's own touched comments (the two QEMU-rationale ones) were corrected, but the pre-existing drift is a separate, unrelated bug.
- `api/v1alpha3/project_types.go:209`'s `SubagentConfig.Image` doc comment still cites `"ghcr.io/jsquirrelz/tide-claude-subagent:v0.1.0"` as an illustrative `Example:` value — purely cosmetic (a doc-comment string, not a functional default), not in this plan's `files_modified`, and not caught by the plan's own `.go`-file acceptance grep (which targets the literal `subagent/anthropic` package-path substring, not the `tide-claude-subagent` image-name substring). Left for a future doc-polish pass.
- `test/integration/kind/testdata/{verify-panel-fixture,billable-judge-fixture}/*.yaml` (4 files) and `hack/check-pricing-drift.sh` still name `internal/subagent/anthropic/subagent.go:readPromptArtifact` in comments describing a pattern that is now implemented by the LangGraph image instead — accurate in spirit, stale in specific file citation, not `.go` files, not in `files_modified`, left untouched.
- `examples/projects/{large,dogfood}/*.yaml` (5 files) contain historical/example `outcomePrompt` text instructing a past or example run to mirror `internal/subagent/anthropic/`'s layering for a hypothetical Codex/OpenAI subagent — these are point-in-time example artifacts, not live specs, not `.go` files, not in `files_modified`, left untouched.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- Plan 63-12 is COMPLETE: the CLI subagent runtime is fully removed from the tree (package, binary, spike, image, build entries, chart reference), the decision doc's survivor set is intact and green, the chart-to-matrix coverage gate is green, and published images remain pullable.
- Full verification suite green on the final committed state: `go build ./...`, `go vet ./...`, `make lint` (0 issues), `make test-int-fast` (58/58 envtest + heavy controller specs), `make test` (full unit tier, all packages green), `make verify-chart-images-published` (9 images), `make verify-version-consistency`, `make verify-chart-reproducible` (zero diff), `make helm-lint-validate`, `make helm-assert` (9 permutations), `make manifests` (zero diff), `go mod tidy` (zero drift).
- The decision doc's release-image count (`.planning/notes/cli-deprecation-decision-2026-08.md` §Removal Scope: "10 → 9") is confirmed correct by this plan's own `verify-chart-images-published` output.
- Ready for whatever plan follows in Phase 63's remaining wave (PROV-01..04 multi-provider work, per the phase's own sequencing).

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-12*

## Self-Check: PASSED

All declared created/modified files verified present on disk (`pkg/dispatch/writesite_guard_test.go`, `internal/subagent/anthropic` confirmed gone, `tools/analyzers/providerfirewall/testdata/src/valid/internal/subagent/exampleprovider` confirmed present, this SUMMARY.md and `deferred-items.md`). All 3 commit hashes (`5ea9f338`, `39da3e4d`, `b510d227`) confirmed present in `git log --oneline --all`.
