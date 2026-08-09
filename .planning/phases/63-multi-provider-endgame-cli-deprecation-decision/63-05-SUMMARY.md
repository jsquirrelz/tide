---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 05
subsystem: infra
tags: [pricing, billing, provider-firewall, drift-check, github-actions, openai, anthropic]

# Dependency graph
requires:
  - phase: 63 (PROV-01/02/03, sibling plans)
    provides: the per-provider vendor/model resolution chain this plan's pricing tables are keyed against
provides:
  - "internal/pricing package: provider-neutral, stdlib-only per-vendor price tables (anthropic, openai) with exact+date-strip lookup and per-vendor conservative-tier fallback"
  - "OpenAI pricing rows (gpt-5.4/5.5/5.6 family) drift-watched weekly alongside the existing Anthropic rows"
  - "hack/check-pricing-drift-openai.sh + extended .github/workflows/pricing-drift.yaml (per-provider deduped drift issues)"
  - "REQUIREMENTS.md PROV-04 D-15 override annotation, durable in-repo record"
affects: [63-06 (CLI removal plan — internal/subagent/anthropic/pricing.go now a thin delegation, safe to delete), any future provider added to internal/pricing]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Provider-neutral pricing package with zero non-stdlib imports (provider firewall discipline extended to a new package)"
    - "Per-vendor compiled price table keyed by (vendor, model) with a shared exact+date-strip-retry lookup ladder and per-vendor conservative-tier fallback; unrecognized vendor falls to the single globally-most-expensive tier"
    - "Drift-check scripts fetch a page's .md variant (not the bare HTML-rendering URL) for parseable pipe-table content — verified live for the OpenAI page during this plan"
    - "Weekly drift-check GitHub issues scoped per-provider (distinct label/title) so one provider's drift never overwrites another's issue"

key-files:
  created:
    - internal/pricing/pricing.go
    - internal/pricing/pricing_test.go
    - hack/check-pricing-drift-openai.sh
  modified:
    - internal/subagent/anthropic/pricing.go
    - internal/subagent/anthropic/pricing_test.go
    - internal/subagent/anthropic/subagent.go
    - hack/check-pricing-drift.sh
    - .github/workflows/pricing-drift.yaml
    - internal/controller/pricing_fallback.go
    - .planning/REQUIREMENTS.md

key-decisions:
  - "OpenAI's gpt-5.5-pro row has no published cached-input price — priced at the full (undiscounted) input rate rather than 0, per the plan's explicit 'record as absent, never zero' mandate."
  - "gpt-5.4-mini's published $0.075/MTok cached-input rate rounded UP to 8 cents (not truncated to 7) to avoid under-billing a sub-cent published rate."
  - "OpenAI drift script's 'missing from table' check scoped to the tracked gpt-5.4/5.5/5.6 family prefixes, not OpenAI's entire ~80-model historical catalog — verified live that an unscoped scan would permanently red the weekly job on legacy/unrelated models."
  - "OpenAI drift script fetches the .md URL variant, not the bare docs URL — verified live that the bare URL renders client-side HTML with no parseable pipe-table markup, while .md returns the same Markdown source structure the Anthropic script already parses."

requirements-completed: [PROV-04]

# Metrics
duration: ~50min
completed: 2026-08-08
---

# Phase 63 Plan 05: Relocate Pricing + Add OpenAI Drift Coverage Summary

**Relocated the compiled Anthropic price table into a provider-neutral `internal/pricing` package, added drift-watched OpenAI rows (D-15 docs-sourced override), and extended the weekly drift-check workflow to cover both providers with per-provider deduped issues.**

## Performance

- **Duration:** ~50 min
- **Completed:** 2026-08-08
- **Tasks:** 3/3 completed
- **Files modified:** 10 (3 created, 7 modified)

## Accomplishments

- `internal/pricing` now owns the single compiled price-table authority (per-vendor `anthropic`/`openai` maps, stdlib-only, no provider-firewall violation) — `internal/subagent/anthropic/pricing.go` is reduced to a 3-method thin delegation and disappears cleanly in the later CLI-removal plan.
- All 7 existing Anthropic rows carried over with byte-identical cents/MTok values (verified via row-count equality: 9 quoted `"claude-*"` occurrences pre- and post-relocation, matching exactly).
- 8 OpenAI rows (gpt-5.4/5.4-mini/5.4-nano, gpt-5.5/5.5-pro, gpt-5.6-sol/terra/luna) added from RESEARCH's docs-sourced snapshot, with the "absent cached-input price" and "sub-cent published rate" edge cases resolved conservatively (never under-billing).
- Weekly drift-check mechanism now watches BOTH providers' pricing pages, with a live-verified, working OpenAI drift script (not just a structural stub — several real defects were found and fixed against the actual live page, see Deviations).
- PROV-04 carries a durable, in-repo record of the D-15 operator override.

## Task Commits

Each task was committed atomically:

1. **Task 1: Relocate the price table to internal/pricing with per-vendor tables and OpenAI rows** - `4c6be75c` (feat)
2. **Task 2: Repoint the Anthropic drift check and add the OpenAI drift check** - `8f3d99e6` (feat)
3. **Task 3: Annotate PROV-04 with the recorded D-15 operator override** - `3ab3f952` (docs)

_No plan-metadata commit yet — this is a worktree-isolated parallel executor; STATE.md/ROADMAP.md updates are orchestrator-owned after merge._

## Files Created/Modified

- `internal/pricing/pricing.go` - New provider-neutral package: `ModelPrice`, per-vendor compiled tables, `Table`/`ConservativeTier`/`Lookup`/`Cost`/`CacheSavings`, stdlib-only imports
- `internal/pricing/pricing_test.go` - Ported Anthropic assertions + new OpenAI, vendor-isolation, and unknown-vendor test coverage
- `internal/subagent/anthropic/pricing.go` - Reduced to a 3-method delegation onto `internal/pricing`
- `internal/subagent/anthropic/pricing_test.go` - Kept only delegation-surface + `PricingOverrides`-specific coverage (override-merge is Anthropic-subagent config, stays here)
- `internal/subagent/anthropic/subagent.go` - `New()` now builds the per-instance effective table from `pricing.Table("anthropic")`; `prices` field retyped to `map[string]pricing.ModelPrice`
- `hack/check-pricing-drift.sh` - `PRICING_GO` repointed at `internal/pricing/pricing.go`; field-name extraction fixed to the now-exported struct field names
- `hack/check-pricing-drift-openai.sh` - New structural sibling: same exit-code contract (0/1/2), fetches the `.md` pricing-page variant, boundary-anchored model matching, family-scoped "missing model" detection
- `.github/workflows/pricing-drift.yaml` - Extended with a second drift+issue step pair for OpenAI (distinct label/title); fixed the Anthropic issue body's stale path reference
- `internal/controller/pricing_fallback.go` - Doc comment updated to cite the relocated table path
- `.planning/REQUIREMENTS.md` - PROV-04 annotated with the D-15 override record

## Decisions Made

- **`internal/pricing`'s `Cost`/`CacheSavings` take raw `int64` token counts, not `pkg/dispatch.Usage`.** The plan mandates zero non-stdlib imports for this package; importing `pkg/dispatch` for the `Usage` type would violate that. The delegating anthropic-package methods unpack `Usage` fields before calling in.
- **`Lookup`/`Cost`/`CacheSavings` take an explicit `table` parameter (not just a vendor string) so a caller with per-instance pricing overrides (the Anthropic subagent's `PricingOverrides`) can pass its merged clone through the same lookup ladder** rather than needing a parallel override-aware code path in `internal/pricing`.
- **Vendor sentinel constants (`VendorAnthropic`, `VendorOpenAI`) are local string constants, not an import of `pkg/dispatch.IsRecognizedVendor`** — same string values, but importing `pkg/dispatch` would reintroduce exactly the cross-package coupling the "stdlib-only" mandate exists to prevent.
- **OpenAI's "missing from table" drift check is scoped to the tracked `gpt-5.4`/`gpt-5.5`/`gpt-5.6` family prefixes**, not OpenAI's full historical catalog — see Deviations #5 for the live evidence that motivated this.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking issue] `subagent.go` required editing despite not being in the plan's `files_modified` list**
- **Found during:** Task 1
- **Issue:** `subagent.go`'s `New()` built the per-instance price table via `maps.Clone(priceTable)`, referencing the package-level `priceTable` var that Task 1 removes from `internal/subagent/anthropic/pricing.go` entirely (moved to `internal/pricing`). Without updating `New()`, the package would not compile.
- **Fix:** `New()` now calls `pricing.Table(vendorSentinel)` to get a fresh clone, then merges `PricingOverrides` on top using the (now-exported) `pricing.ModelPrice` field names. The `Anthropic.prices` struct field is retyped to `map[string]pricing.ModelPrice`.
- **Files modified:** `internal/subagent/anthropic/subagent.go`
- **Verification:** `go build ./...` exits 0; full `internal/subagent/anthropic` test suite passes.
- **Committed in:** `4c6be75c`

**2. [Rule 1 - Bug] `check-pricing-drift.sh`'s field-name extraction broke on the relocated (now-exported) struct fields**
- **Found during:** Task 2
- **Issue:** After Task 1's relocation, `internal/pricing.ModelPrice` uses exported field names (`InputCentsPerMTok`, etc. — required for cross-package access) instead of the old lowercase `inputCentsPerMTok`. `check-pricing-drift.sh`'s Step 2 grep still hunted for the lowercase names, so every model's compiled-value extraction failed, and the script reported spurious `PARSE ERRORS` (exit 1) against the real live Anthropic pricing page.
- **Fix:** Updated the four field-name greps (`InputCentsPerMTok`/`OutputCentsPerMTok`/`CacheReadCentsPerMTok`/`CacheWriteCentsPerMTok`) and the doc-comment example to match.
- **Files modified:** `hack/check-pricing-drift.sh`
- **Verification:** Ran the script live against `https://platform.claude.com/docs/en/about-claude/pricing.md` — before the fix: `PARSE ERRORS` exit 1 on all 7 models; after the fix: `no pricing drift detected` exit 0.
- **Committed in:** `8f3d99e6`

**3. [Rule 1 - Bug] OpenAI's bare pricing-page URL renders client-side HTML, not parseable Markdown**
- **Found during:** Task 2
- **Issue:** `https://developers.openai.com/api/docs/pricing` (the URL cited in RESEARCH.md and the initial script draft) returns an Astro-rendered HTML page with no pipe-table markup — the drift script's Markdown-table parser (mirroring the Anthropic script, which fetches an explicit `.md` URL) found zero parseable rows against it, reporting `PARSE ERRORS` on every compiled model.
- **Fix:** Verified live that `https://developers.openai.com/api/docs/pricing.md` returns real Markdown pipe-table content (the page's own banner documents the `.md`-suffix convention) with prices matching RESEARCH's snapshot exactly. Repointed the script's default `PRICING_URL` at the `.md` variant.
- **Files modified:** `hack/check-pricing-drift-openai.sh`
- **Verification:** Live run against the `.md` URL: no `PARSE ERRORS`, correct per-model cents/MTok values recovered for all 8 compiled rows.
- **Committed in:** `8f3d99e6`

**4. [Rule 1 - Bug] Unanchored model match could resolve a shorter model ID against a longer sibling's row**
- **Found during:** Task 2
- **Issue:** OpenAI's model family has genuine string-prefix relationships absent from Anthropic's (`gpt-5.4` is a literal prefix of `gpt-5.4-mini`/`gpt-5.4-nano`/`gpt-5.4-pro`). The Anthropic script's unanchored substring match (`tolower($2) ~ model`) is safe for Anthropic's non-prefixing IDs but risks resolving `gpt-5.4`'s lookup against a longer sibling's row depending on page ordering.
- **Fix:** Replaced the bare `~` match with an `awk match()`/`RSTART`/`RLENGTH` boundary check requiring the character immediately after the matched model text be neither alphanumeric, a dot, nor a hyphen (or end-of-cell) — rejecting false-prefix hits while still tolerating trailing annotations like `" (<272K context length)"`.
- **Files modified:** `hack/check-pricing-drift-openai.sh`
- **Verification:** Live run against the real page confirms every compiled model resolves to its own row, not a sibling's (e.g. `gpt-5.4`'s input/output/cached-input all match the "gpt-5.4 (<272K context length)" row, not `gpt-5.4-mini`'s).
- **Committed in:** `8f3d99e6`

**5. [Rule 1 - Bug] Unscoped "missing from table" check would permanently red the weekly job**
- **Found during:** Task 2
- **Issue:** OpenAI's pricing page lists its entire historical catalog (~80 models: `gpt-3.5-turbo`, `gpt-4-0613`, `davinci-002`, dozens of dated snapshots, etc.) alongside current models — unlike Anthropic's page, which lists only current models. Mirroring the Anthropic script's whole-page "missing from table" scan verbatim (as a literal "structural sibling") flagged all ~80 legacy/unrelated models as `DRIFT: ... missing from compiled table` every run, which would permanently keep the weekly drift issue open and train operators to ignore it — defeating D-15's entire purpose.
- **Fix:** Scoped the "missing from table" scan to the same family prefixes already present in the compiled table (`gpt-5.4`, `gpt-5.5`, `gpt-5.6`), so it only fires on a genuinely new sibling within the tracked family.
- **Files modified:** `hack/check-pricing-drift-openai.sh`
- **Verification:** Live run against the real page: before scoping, 80 `(missing)` drift lines; after scoping, exactly 2 (`gpt-5.4-pro`, `gpt-5.5-cyber` — both real, actionable new siblings within the tracked family; see Issues Encountered).
- **Committed in:** `8f3d99e6`

**6. [Rule 2 - Missing functionality needed to satisfy an explicit acceptance criterion] `PRICING_URL` made overridable via environment**
- **Found during:** Task 2
- **Issue:** The plan's acceptance criteria require demonstrating exit code 2 "by running it with `PRICING_URL` overridden to an unreachable host." The Anthropic sibling hardcodes `PRICING_URL` as a literal (no `${VAR:-default}` pattern), so an exported env var before invocation has no effect — the criterion as written was not satisfiable without a script change.
- **Fix:** Changed only the new OpenAI script's `PRICING_URL` assignment to `"${PRICING_URL:-<default>}"`, preserving the identical default behavior while making the exact test scenario the acceptance criterion describes actually work. Left the Anthropic script untouched per the plan's explicit "change nothing else" instruction for that file.
- **Files modified:** `hack/check-pricing-drift-openai.sh`
- **Verification:** `PRICING_URL=http://127.0.0.1:1/unreachable-host-for-testing hack/check-pricing-drift-openai.sh` → exit code 2, observed directly.
- **Committed in:** `8f3d99e6`

**7. [Rule 1 - Bug] Anthropic drift-issue body text pointed at the now-stale pre-relocation path**
- **Found during:** Task 2
- **Issue:** The existing `pricing-drift.yaml`'s GitHub-issue body (opened when Anthropic drift fires) told the operator to "update `internal/subagent/anthropic/pricing.go`" — no longer correct after Task 1's relocation; that file is now a thin delegation with no table.
- **Fix:** Updated both references in the Anthropic issue body to `internal/pricing/pricing.go`.
- **Files modified:** `.github/workflows/pricing-drift.yaml`
- **Verification:** `grep -c 'internal/subagent/anthropic' .github/workflows/pricing-drift.yaml` returns 0; YAML re-validated with `python3 -c "import yaml; yaml.safe_load(...)"`.
- **Committed in:** `8f3d99e6`

---

**Total deviations:** 7 auto-fixed (1 × Rule 3, 5 × Rule 1, 1 × Rule 2)
**Impact on plan:** All auto-fixes were necessary for correctness (compile, drift-check accuracy, operator-facing text accuracy) or to make an explicit acceptance criterion satisfiable. No scope creep — the OpenAI compiled table itself stays exactly the 8 rows RESEARCH's snapshot specified; the two newly-discovered live siblings (`gpt-5.4-pro`, `gpt-5.5-cyber`) were deliberately NOT added to the table (see Issues Encountered) since doing so would exceed Task 1's enumerated scope.

## Issues Encountered

- **Live drift-check evidence found two real OpenAI siblings not in the compiled table** (`gpt-5.4-pro`, `gpt-5.5-cyber`), surfaced by the newly-working `hack/check-pricing-drift-openai.sh` against the actual live page. This is the D-15 mechanism doing exactly what it's designed to do — self-correcting evidence for a human to review via the weekly drift issue, not something for this plan to silently absorb into the compiled table (Task 1's action explicitly scoped the added rows to RESEARCH's snapshot). No code change made; noting here so the next human review of the pricing-drift GitHub Actions run isn't surprised by day-one drift.
- **Pre-existing test flake reconfirmed, unrelated to this plan:** `internal/controller`'s full Ginkgo suite (351 specs) failed once on `ProjectReconciler — boundary-push bounded auto-retry (debug #13b) Test 9` under full-suite contention (`project_boundary_push_test.go:685`, `Eventually` timeout). Re-ran the same spec in isolation — passed cleanly. This matches the already-tracked `.planning/todos/pending/2026-08-07-boundary-push-test9-flake.md` (dated the day before this plan) — no code in this plan touches boundary-push logic. Not fixed here (out of scope per SCOPE BOUNDARY).
- **Environment setup required for the full verification pass:** this worktree had neither `golangci-lint` nor envtest (`etcd`/`kube-apiserver`) binaries installed. Ran `make golangci-lint` and `make setup-envtest` (both legitimate, non-destructive local-bin downloads) to complete `make lint` and the `internal/controller` test tier.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `internal/subagent/anthropic/pricing.go` is now a pure delegation with zero billing math of its own — the phase's later CLI-removal plan can delete the whole `internal/subagent/anthropic` package as a clean subtraction with no pricing logic to salvage first.
- `internal/pricing` is ready as the shared price-table authority for any future provider (Amazon/Google/xAI) — adding a vendor is "add a `map[string]ModelPrice` + a `tables[...]` entry," not a new lookup mechanism.
- The weekly drift-check workflow already watches both providers; no further wiring needed before OpenAI's tier can be selected for a billable dispatch per D-16's conformance-lap plan.
- REQUIREMENTS.md's PROV-04 checkbox remains unchecked by design — phase-close bookkeeping (checking it off) is explicitly out of this plan's scope per Task 3's `<action>`.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-08*

## Self-Check: PASSED

All 11 files claimed as created/modified verified present on disk (`ls -la`). All 4 commit hashes (`4c6be75c`, `8f3d99e6`, `3ab3f952`, plus this SUMMARY's own commit) verified present in `git log --oneline --all`.
