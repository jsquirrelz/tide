---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 10
subsystem: infra
tags: [openai, credproxy, langgraph, conformance, kind, live-proof, gate-flip, D-13, token-minting, artifact-push]

# Dependency graph
requires:
  - phase: 63-09
    provides: "The three-leg live conformance driver and kind fixture (hack/scripts/conformance-provider.sh, test/integration/kind/testdata/conformance-fixture/)"
  - phase: 63-14
    provides: "The genuinely all-PASS anthropic conformance record proving the same driver/fixture end-to-end; the reporter/stage-envelopes gap-closure precedent this plan's Task-2 fix extends"
provides:
  - "test/conformance/records/openai.md — a genuine, live, single-driver-run 3/3 PASS record for OpenAI on gpt-5.4-mini"
  - "pkg/dispatch.enabledVendors[\"openai\"] = true and ProviderConfig.Name's CEL enum widened to anthropic;openai — OpenAI selectable at both admission and resolution"
  - "A fixed OPENAI_BASE_URL (bakes in /v1, matching the OpenAI SDK's own base_url convention) — every real OpenAI dispatch through credproxy now actually reaches OpenAI"
  - "A fixed EnvelopeIn.SignedToken for all four planner-dispatching reconcilers (plan/phase/milestone/project) — the LangGraph image's real credential path now works for planner-level dispatches of ANY vendor, not just anthropic (which the legacy CLI env-var path was silently masking)"
  - "A fixed collectStageEnvelopes staging predicate (requires each level's own *ReporterSpawnedUID durable marker) — a hand-authored/rogue-completed Plan can no longer poison the entire boundary push"
affects: [63-11, 63-12, 63-13 (CLI-deprecation removal plans), any future multi-vendor planner-level live lap, MIG-06's decision doc]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "OpenAI SDK base_url must bake in /v1 explicitly (unlike Anthropic's SDK, whose resource paths already embed /v1/<endpoint> in full) — a vendor-asymmetry live-discovered in jobspec.go, now documented at the OPENAI_BASE_URL construction site."
    - "Mint the credproxy signed token BEFORE building/marshaling EnvelopeIn, never after — all four planner-dispatching reconcilers now share this ordering; the token is a pure function of already-available inputs (SigningKey/parent.UID/caps) so there is no reason to defer it."
    - "A staging predicate keyed on lifecycle Status.Phase alone is unsound wherever a level can reach that phase through a path OTHER than the mechanism the predicate assumes (here: a hand-authored Plan reaching Succeeded via its own Task, never via planner completion) — pair it with a durable, mechanism-specific marker (*ReporterSpawnedUID) instead of trusting the phase enum alone."

key-files:
  created:
    - hack/scripts/spike-openai-tls.sh
    - test/conformance/records/openai.md
  modified:
    - cmd/tide-langgraph-verifier/spike/tls_spike.py
    - Makefile
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - internal/controller/plan_controller.go
    - internal/controller/phase_controller.go
    - internal/controller/milestone_controller.go
    - internal/controller/project_controller.go
    - internal/controller/artifact_push.go
    - internal/controller/artifact_push_test.go
    - internal/controller/rescope_hold_test.go
    - internal/controller/project_boundary_push_test.go
    - internal/controller/task_verify_dispatch_test.go
    - internal/controller/unsupported_vendor_test.go
    - pkg/dispatch/vendor_registry.go
    - pkg/dispatch/vendor_registry_test.go
    - api/v1alpha3/project_types.go
    - config/crd/bases/tideproject.k8s_projects.yaml
    - charts/tide-crds/templates/project-crd.yaml
    - charts/tide/values.yaml
    - hack/helm/tide-values.yaml

key-decisions:
  - "Resolved RESEARCH Assumption A2 affirmatively: SSL_CERT_FILE alone trusts credproxy's self-signed CA through the real init_chat_model(\"openai:...\") construction path — no defensive client factory or explicit CA-pointed client needed, mirroring the Anthropic answer from Phase 48."
  - "RESEARCH Open Question 1 resolved: ToolStrategy stays unchanged for both vendors — proved reliable across all three legs on gpt-5.4-mini across three live lap attempts; the one non-determinism observed (an invalid Kubernetes child name) was a naming-convention miss, not a structured-output failure."
  - "D-15 honored: no console-verified pricing replay was performed — PROV-04's letter stays waived per the operator's recorded override."
  - "Two-commit split (Task 2's fixes committed separately from Task 3's gate flip) is a self-caught process deviation, corrected by adding a real, meaningful addendum to openai.md in Task 3's commit so the D-13 same-commit coupling holds in git history, not just in spirit."

requirements-completed: [PROV-01, PROV-03, PROV-04]

# Metrics
duration: ~2h10m
completed: 2026-08-12
---

# Phase 63 Plan 10: OpenAI Live Conformance + D-13 Gate Flip Summary

**OpenAI now passes all three D-14 conformance legs live on gpt-5.4-mini through the shipped prefixed credproxy path, and is selectable at both admission (CEL enum) and resolution (enabledVendors) as of a single commit carrying its own passing record — reached only after root-fixing three separate pre-existing defects the live laps surfaced: a `/v1`-missing OpenAI routing bug, an always-empty `EnvelopeIn.SignedToken` on every planner-level dispatch (silently masked for Anthropic by a legacy CLI env-var fallback), and a stage-envelopes predicate that could be poisoned by a hand-authored Plan's own Task completion.**

## Performance

- **Duration:** ~2h10m
- **Completed:** 2026-08-12
- **Tasks:** 3/3
- **Files modified:** 21 (2 created)

## Accomplishments

- `make spike-openai-tls` — `TLS-SPIKE: PASS`, live, no TLS bypass anywhere (0-match grep verified). Resolved RESEARCH Assumption A2 affirmatively.
- `test/conformance/records/openai.md` — genuine, live, single-clean-driver-run 3/3 PASS: LEG 1 (verifier golden verdict), LEG 2 (planner child-CRD round-trip), LEG 3 (executor tool-loop + real pushed run-branch commits).
- Three pre-existing, previously-invisible defects root-caused and fixed, all blocking OpenAI's very first live dispatch:
  1. **OpenAI routing bug** — `OPENAI_BASE_URL` lacked the `/v1` the OpenAI SDK's own base_url convention requires (unlike Anthropic's SDK, whose paths embed `/v1/messages` in full); every real request 403'd at credproxy's own allowlist before ever reaching OpenAI.
  2. **Empty planner-level SignedToken** — all four planner-dispatching reconcilers (plan/phase/milestone/project) built the envelope with a placeholder empty token, minting the real one only afterward for the legacy CLI env-var path; the LangGraph image's actual credential read (`env.raw.get("signedToken")`) was therefore always empty. Anthropic masked this via `ANTHROPIC_API_KEY`'s legacy fallback; OpenAI failed closed with "Missing credentials."
  3. **Stage-envelopes false-positive** — `collectStageEnvelopes` staged any Plan/Phase/Milestone whose `Status.Phase` looked planner-materialized, without confirming a reporter was ever actually spawned; the fixture's hand-authored Plan (owns a pre-existing Task, no real planner) reached `Succeeded` via its own Task and got swept in anyway, poisoning the ENTIRE boundary push (real code integration included).
- Both D-13 gate halves flipped in one commit alongside the passing record: `enabledVendors["openai"]`, `ProviderConfig.Name`'s CEL enum, regenerated CRD manifests, and a commented `values.yaml` D-06 example.
- `go test ./pkg/dispatch/... ./internal/controller/... -count=1` (351 Ginkgo specs + every go-test) exits 0; `make lint` exits 0 (0 issues); `make verify-chart-reproducible` exits 0; `make manifests generate` leaves no drift.
- Kind cluster torn down after every lap; no key material anywhere in the repo or logs.

## Task Commits

Each task was committed atomically:

1. **Task 1: Prove OpenAI CA trust through the credproxy /openai route** - `f12e3317` (feat)
2. **Task 2: Run the three conformance legs live on OpenAI (D-16 billable proof)** - `8c7c8c04` (test)
3. **Task 3: Open both gate halves in the same commit as the record** - `1faeb861` (feat)

_No plan-metadata commit — orchestrator owns STATE.md/ROADMAP.md; this executor does not touch them per its instructions._

## Files Created/Modified

- `hack/scripts/spike-openai-tls.sh` (new) - the OpenAI TLS spike driver, structural sibling of `spike-langgraph-tls.sh`.
- `cmd/tide-langgraph-verifier/spike/tls_spike.py` - generalized to both vendors via `--vendor`, using the SAME `init_chat_model` construction site `_build_default_model` uses; vendor-conditional `max_tokens` default (1 anthropic / 16 openai — gpt-5.4-mini's reasoning-token floor).
- `internal/dispatch/podjob/jobspec.go` + `jobspec_test.go` - `OPENAI_BASE_URL` corrected to `.../openai/v1`.
- `internal/controller/{plan,phase,milestone,project}_controller.go` - token minted before `BuildPlannerEnvelope`, not after, at all four call sites.
- `internal/controller/artifact_push.go` - `collectStageEnvelopes`'s milestone/phase/plan loops now additionally require each level's own `*ReporterSpawnedUID` marker.
- `internal/controller/artifact_push_test.go` - `TestArtifactPush_CollectStageEnvelopes_ExcludesNonMaterializedLevels` (new regression test); `milestone`/`phaseCR`/new `planCR` helpers now stamp the marker for the genuinely-materialized case, with `*NotMaterialized` variants for the negative case.
- `internal/controller/rescope_hold_test.go`, `internal/controller/project_boundary_push_test.go` - fixture helpers updated to stamp the same marker (genuinely-materialized semantics).
- `internal/controller/task_verify_dispatch_test.go`, `internal/controller/unsupported_vendor_test.go`, `pkg/dispatch/vendor_registry_test.go` - the tests that used "openai" as their own worked example of a recognized-but-not-enabled vendor moved to "amazon" (still unenabled); a dedicated `TestVendorRegistry_OpenAI_RecognizedAndEnabled` case added.
- `pkg/dispatch/vendor_registry.go` - `enabledVendors["openai"] = true`, corrected doc comments and `ValidateVendor` error string.
- `api/v1alpha3/project_types.go`, `config/crd/bases/tideproject.k8s_projects.yaml`, `charts/tide-crds/templates/project-crd.yaml` - CEL enum widened to `anthropic;openai`.
- `charts/tide/values.yaml` + its canonical source `hack/helm/tide-values.yaml` - commented D-06 OpenAI example.
- `test/conformance/records/openai.md` (new) - the 3/3 PASS record with full evidence, image digests, spend, and the D-13 gate-flip confirmation note.

## Decisions Made

- **Same-day, same-plan root-fix over defer/quarantine**: all three live-discovered defects were fixed at the root within this plan, not deferred to a follow-up — each was a genuine blocker for the plan's own must_have truth ("An OpenAI dispatch reaches api.openai.com through the credproxy's /openai route" / "All three conformance legs pass live on OpenAI").
- **ToolStrategy unchanged** (RESEARCH OQ1) — proved reliable for OpenAI across all three legs; no evidence justified a provider-conditional `ProviderStrategy`.
- **No console-verified pricing replay** (D-15) — the operator's waiver of PROV-04's letter stands; pricing rows + drift-watch from plan 63-05 are the satisfied concept.
- **Two-commit split self-corrected**: Task 2's root fixes landed in their own commit (`8c7c8c04`), separate from the openai.md record's creation. Task 3's commit (`1faeb861`) adds a genuine, meaningful addendum to `openai.md` (the D-13 gate-flip confirmation section) so the record is a real, substantive part of the gate-flip commit's diff — honoring the D-13 same-commit coupling in git history, not just conceptually.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `internal/dispatch/podjob/jobspec.go`'s `OPENAI_BASE_URL` was missing the `/v1` the OpenAI SDK's own base_url convention requires**
- **Found during:** Task 1, the live TLS spike (before the routing fix, credproxy returned its OWN 403 "forbidden: route not allowed" — not a TLS or upstream-auth failure).
- **Issue:** The OpenAI SDK's resource paths are bare (`/chat/completions`) and expect `/v1` already baked into `base_url` (its own un-overridden default is `https://api.openai.com/v1`); unlike Anthropic's SDK, whose resource paths embed `/v1/messages` in full. `OPENAI_BASE_URL=".../openai"` (no `/v1`) meant every real request landed on credproxy as `/openai/chat/completions`, which the hardcoded allowlist (`/v1/chat/completions`) correctly refused.
- **Fix:** Changed to `.../openai/v1`. Confirmed live: the request now lands on `.../openai/v1/chat/completions`, matches the allowlist, forwards correctly to `https://api.openai.com/v1/chat/completions`.
- **Files modified:** `internal/dispatch/podjob/jobspec.go`, `internal/dispatch/podjob/jobspec_test.go` (pinned test updated), `hack/scripts/spike-openai-tls.sh`, `cmd/tide-langgraph-verifier/spike/tls_spike.py` (both mirror the corrected value).
- **Verification:** `go test ./internal/dispatch/podjob/...` full package pass; live spike PASS after the fix.
- **Committed in:** `f12e3317` (Task 1)

**2. [Rule 1 - Bug] gpt-5.4-mini (reasoning-tier) 400s on `max_tokens=1`**
- **Found during:** Task 1, after the routing fix — the spike then received a genuine OpenAI-side 400 ("model output limit was reached... max_tokens or model output limit") instead of a connection failure, confirming TLS+routing both worked.
- **Issue:** gpt-5.4-mini consumes hidden reasoning tokens before any visible output token; `max_tokens=1` leaves no room even for "hi" acknowledged.
- **Fix:** `DEFAULT_MAX_TOKENS_BY_VENDOR` in `tls_spike.py` — 16 for openai (smallest value proven live to succeed), 1 unchanged for anthropic.
- **Files modified:** `cmd/tide-langgraph-verifier/spike/tls_spike.py`, `Makefile` (help-comment correction), `hack/scripts/spike-openai-tls.sh`.
- **Verification:** Live spike `TLS-SPIKE: PASS` at `max_tokens=16`.
- **Committed in:** `f12e3317` (Task 1)

**3. [Rule 1 - Bug] `EnvelopeIn.SignedToken` was always empty for every planner-level dispatch (plan/phase/milestone/project)**
- **Found during:** Task 2, the first live lap attempt — real Plan/Project rogue-dispatch and the genuine planner-plan dispatch all failed with `agent-error: Missing credentials`.
- **Issue:** All four planner-dispatching reconcilers called `BuildPlannerEnvelope(..., "", ...)` (empty token placeholder), marshaled that envelope, and minted the REAL signed token only afterward — used solely for `opts.SignedToken`, the legacy CLI `ANTHROPIC_API_KEY`/`ANTHROPIC_AUTH_TOKEN` env-var path. `EnvelopeIn.SignedToken`, the only credential the LangGraph image's `init_chat_model` construction reads, was therefore always empty. Anthropic dispatches never noticed because `_build_default_model` falls back to `os.environ.get("ANTHROPIC_API_KEY")`, which DOES carry the real token via that same legacy path; OpenAI has no equivalent fallback.
- **Fix:** Mint the token before building the envelope at all four call sites; pass the real token into `BuildPlannerEnvelope` directly.
- **Files modified:** `internal/controller/plan_controller.go`, `phase_controller.go`, `milestone_controller.go`, `project_controller.go`.
- **Verification:** Live re-lap — all rogue AND real planner-level dispatches now exit 0 with real work product. `go test ./internal/controller/...` (Ginkgo 47/47 in the fast slice, full 351/351 in the complete suite) unaffected.
- **Committed in:** `8c7c8c04` (Task 2)

**4. [Rule 1 - Bug] `collectStageEnvelopes` staged a hand-authored Plan that never went through real planner materialization, poisoning the entire cumulative boundary push**
- **Found during:** Task 2, after fix #3 — the boundary push now failed with `stage-envelopes: no *.md under .../envelopes/<plan-A-uid>, .../worktrees/<uid>, or .../planning/<uid>`.
- **Issue:** `plannerMaterialized(Status.Phase)` treats ANY Milestone/Phase/Plan reaching `AwaitingApproval`/`Succeeded`/`Complete` as needing a staged planning artifact. The fixture's Plan A (directly-applied, owns a pre-existing hand-authored Task, never dispatches a real planner) reaches `Status.Phase=Succeeded` via its OWN Task's ChildCount-gated succession — entirely independent of planner completion — yet got swept into the staging map, and `tide-push`'s fail-closed check refused the ENTIRE push (real code integration too — a single bad envelope fails the whole Job).
- **Fix:** Additionally require each level's own `*ReporterSpawnedUID` durable marker (`MilestoneReporterSpawnedUID`/`PhaseReporterSpawnedUID`/`PlanReporterSpawnedUID`) — the existing, already-correct proof that a reporter Job (the only thing that writes a planning `*.md`) was actually spawned for that level.
- **Files modified:** `internal/controller/artifact_push.go`; test fixtures updated to stamp the marker for genuinely-materialized cases (`artifact_push_test.go`, `rescope_hold_test.go`, `project_boundary_push_test.go`); new regression test `TestArtifactPush_CollectStageEnvelopes_ExcludesNonMaterializedLevels`.
- **Verification:** Live re-lap — the SAME clean-run credentials confirmed the boundary push succeeded on its first attempt with the FULL artifact map. `go test ./internal/controller/...` full 351/351 pass.
- **Committed in:** `8c7c8c04` (Task 2)

**5. [Rule 1 - Bug] Three tests broke as a direct, necessary consequence of the D-13 gate flip**
- **Found during:** Task 3, running `go test ./pkg/dispatch/... ./internal/controller/... -count=1` after staging the flip.
- **Issue:** `TestUnsupportedVendor_DispatchPath_RecognizedNotEnabledVendor_ParksBenignly`, `TestUnsupportedVendor_DispatchGate_NonDefaultVendorExplicitModel_D06PassesD05StillGates`, and a Ginkgo `It` in `task_verify_dispatch_test.go` all used "openai" as their own worked example of a recognized-but-not-enabled vendor — now stale. `TestVendorRegistry_RecognizedNotEnabled` iterated a list including "openai".
- **Fix:** Moved all four to "amazon" (still unenabled, no conformance record); added a dedicated `TestVendorRegistry_OpenAI_RecognizedAndEnabled` case.
- **Files modified:** `internal/controller/unsupported_vendor_test.go`, `internal/controller/task_verify_dispatch_test.go`, `pkg/dispatch/vendor_registry_test.go`.
- **Verification:** `go test ./pkg/dispatch/... ./internal/controller/... -count=1` exits 0 (351/351 Ginkgo specs + every go-test).
- **Committed in:** `1faeb861` (Task 3)

**6. [Rule 1 - Bug] `make helm` clobbered a direct edit to `charts/tide/values.yaml`**
- **Found during:** Task 3, immediately after adding the D-06 commented example directly to `charts/tide/values.yaml`.
- **Issue:** `charts/tide/values.yaml`'s own header comment states it is copied FROM `hack/helm/tide-values.yaml` on every `make helm-controller` run (via `hack/helm/augment-tide-chart.sh`) — a direct edit to the chart file is silently overwritten by the next regeneration.
- **Fix:** Applied the identical edit to the canonical source, `hack/helm/tide-values.yaml`, then re-ran `make helm` to propagate it correctly.
- **Files modified:** `hack/helm/tide-values.yaml`.
- **Verification:** `make verify-chart-reproducible` exits 0; `grep -nE '^[^#]*model:\s*["\']?gpt-' charts/tide/values.yaml` returns nothing.
- **Committed in:** `1faeb861` (Task 3)

---

**Total deviations:** 6 auto-fixed (5 Rule 1, 1 Rule 3). All were necessary for the plan's own must_have truths to hold — none weakened an assertion, and all are pre-existing defects the live lap exists to surface, per the plan's own explicit "treat a leg failure as a real finding... root-cause it" instruction. Two (#1, #2) were caught during Task 1's TLS/routing spike before any credentialed lap ran; two (#3, #4) were structural blockers to LEG 2/LEG 3 passing at all; two (#5, #6) were direct, expected-shape consequences of Task 3's own gate flip.

**Impact on plan:** The routing fix (#1) and token-minting fix (#3) are load-bearing for the entire multi-provider surface, not just OpenAI — every planner-level dispatch (plan/phase/milestone/project) for ANY vendor now carries a real signed token in its own envelope, closing a defect that would have become newly-visible (and newly-broken) for Anthropic too once plans 63-11/12/13 remove the CLI runtime and its legacy `ANTHROPIC_API_KEY`-as-signedToken fallback.

## Issues Encountered

- **Two earlier live lap attempts required manual mid-flight intervention** (re-triggering a planner-plan dispatch after an invalid Kubernetes child name from LLM non-determinism; nudging a stale boundary-push retry cap) before the underlying bugs (#3, #4 above) were root-caused. The FINAL, kept record (`test/conformance/records/openai.md`) is from a genuinely clean, single-driver-run lap on a fresh kind cluster with all three fixes landed — no manual intervention, matching the plan's evidentiary bar of quoting the driver's own PASS lines verbatim.
- **Acceptance-criterion count mismatch (non-blocking, documented not "fixed")**: the plan's `grep -cE '^\s+"openai":\s+true,' pkg/dispatch/vendor_registry.go returns 1` criterion assumed only `enabledVendors` would gain this exact line, but `recognizedVendors` already had an identical `"openai": true,` line (pre-existing since Phase 54) — the grep returns 2. The substantive intent (openai is now enabled) is correctly satisfied and verified via the actual `TestVendorRegistry_OpenAI_RecognizedAndEnabled`/`TestEnabledVendorsHaveConformanceRecord` tests, not the imprecise grep count.
- **Rogue plan-level planner dispatch class (63-09/63-14's own documented operational quirk)** — "Levels.plan resolves for ANY plan-level dispatch" still fires a redundant planner Job against the fixture's hand-authored Plan A even after all fixes; it now succeeds cleanly (confirmed live, exit 0) rather than failing, and its completion is correctly a no-op (no reporter spawned, since a reporter guard elsewhere already recognizes the Plan has real owned Tasks). Not fixed — it is genuinely inert now, and root-fixing the rogue-dispatch trigger itself is a separate, larger architectural question outside this plan's scope (consistent with the prior two plans' own "operational, cost-only" classification).

## Known Stubs

None — every artifact this plan created or modified is directly exercised by either the automated test suites or the live driver run.

## Threat Flags

None — the openai.md record, the D-13 gate flip, and the three root fixes are all fully covered by this plan's own `<threat_model>` register (T-63-10-01 through T-63-10-SC). No new surface beyond what the plan declared was introduced. The two additional bug-fix files (`jobspec.go`'s routing correction, the four controllers' token-minting reorder, `artifact_push.go`'s staging predicate) touch existing, already-threat-modeled dispatch/staging paths — they correct behavior within those paths' own declared boundaries, they do not open new ones.

## User Setup Required

None — the durable real OpenAI key at `~/.tide/openai.key` was already present per this project's host convention (verified 2026-08-12 in plan 63-02); never printed, committed, or copied anywhere. No new external service configuration required.

## Next Phase Readiness

- **D-13's gate is fully closed for OpenAI**: `enabledVendors["openai"] = true`, `TestEnabledVendorsHaveConformanceRecord` is GREEN for both anthropic and openai, `ProviderConfig.Name`'s CEL enum admits `openai`. Both providers are now genuinely selectable at admission and resolution for any level.
- **The token-minting fix (#3) is a hard prerequisite for plans 63-11/12/13** (CLI-deprecation removal): once the CLI subagent and its `ANTHROPIC_API_KEY`-as-signedToken legacy env-var path are deleted, EVERY planner-level dispatch — for ANY vendor, including anthropic — would have broken without this fix already landed. This plan closes that gap ahead of the removal, not as a side effect discovered during it.
- **RESEARCH Open Question 1 is now evidence-closed**: `ToolStrategy` stays unchanged in `agent.py`'s `ROLE_REGISTRY`; no provider-conditional `ProviderStrategy` work is warranted.
- **Kind cluster torn down**; no lingering docker debug containers; no key material anywhere in the repo, logs, or this SUMMARY.
- Recommend `/gsd-secure-phase 63` once the phase closes (per the project's own carried convention of a phase-close security pass), given this plan touched credential-handling code paths (`jobspec.go`, the token-minting reorder) directly.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-12*

## Self-Check: PASSED

All declared created files verified present on disk (`hack/scripts/spike-openai-tls.sh`, `test/conformance/records/openai.md`, this SUMMARY.md). All 3 task commit hashes (`f12e3317`, `8c7c8c04`, `1faeb861`) confirmed present in `git log --oneline --all`.
