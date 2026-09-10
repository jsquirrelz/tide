---
phase: 63
slug: multi-provider-endgame-cli-deprecation-decision
status: verified
threats_open: 0
asvs_level: 1
created: 2026-08-13
---

# Phase 63 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.
>
> Register authored at plan time across all 14 plans' `<threat_model>` blocks (87 threats).
> This audit verifies each declared mitigation exists in the implementation at current HEAD
> (post code-review fix pass) — mitigations that moved during hardening are cited where they
> live now. No blind vulnerability scan was performed.

---

## Trust Boundaries

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| subagent container → credproxy sidecar | Model-influenced HTTP requests cross into a process holding real provider API keys | HMAC-signed token; request bodies |
| credproxy sidecar → provider upstreams | Two distinct upstreams, two distinct real keys, selected per request | Real API keys (header-injected) |
| K8s Secret → credproxy sidecar env | Real provider keys enter the pod; the co-located subagent container must never see them | ANTHROPIC_API_KEY / OPENAI_API_KEY |
| envelope `provider.params` / `provider.vendor` → SDK constructor | Operator/CRD-authored key/value pairs cross into a third-party constructor; a vendor field aims traffic | Config strings |
| provider upstream response → BillingHalt | An externally-controlled response body drives a project-wide work-stopping decision | Error bodies (structured classification) |
| LLM structured output → envelope `childCRDs` → reporter → PVC | Model-authored prompt text and child names become filesystem paths and files in a namespace the model's pod cannot reach | LLM-authored text |
| gate-command subprocess output → persisted artifact → repair prompt | Arbitrary command output, potentially containing credentials, becomes durable evidence and model-visible feedback | stdout/stderr (redacted) |
| model-authored winner name → controller winner selection | An LLM-produced string selects which sibling's work is integrated | Winner name (exact-match validated) |
| operator key files → live drivers → provider upstreams | Real keys read from `~/.tide/*.key` drive billable conformance dispatches | Live credentials |
| conformance record (repo artifact) → provider selectability | A committed document is the evidence half of the gate permitting a provider to dispatch | Evidence records |
| external pricing page → CI workflow → GitHub issue body | Attacker-influencable page content flows into a rendered issue in an `issues: write` job | Fetched page text |
| fetched packages (PyPI) → shipped image | New third-party dependency enters the runtime image | `langchain-openai==1.3.5` |

---

## Threat Register

All 87 threats CLOSED. Evidence verified at HEAD 2026-08-13.

### Plan 63-01 — CLI deprecation decision record

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-01-01 | Info Disclosure | decision doc content | mitigate | `.planning/notes/cli-deprecation-decision-2026-08.md` — zero credential-pattern matches (`sk-*`/`Bearer *`/`*_API_KEY=` grep = 0) | closed |
| T-63-01-02 | Repudiation | evidence provenance | mitigate | Decision doc evidence tables carry repo-relative artifact paths per claim (doc lines 41–45, 81–85) | closed |
| T-63-01-SC | Tampering | package installs | mitigate | Phase-window git log shows zero dependency-manifest commits from this plan (sole phase dep commit is 63-06's `0849a642`) | closed |

### Plan 63-02 — OpenAI key pre-flight

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-02-01 | Info Disclosure | key → committed artifacts | mitigate | `63-02-openai-key-preflight/preflight.txt` conforms to the four-key line grammar (DATE/HTTP-STATUS/MODEL-COUNT/MODEL-ID); `grep -cE 'sk-'` = 0 | closed |
| T-63-02-02 | Info Disclosure | shell history / process table | mitigate | 63-02-SUMMARY.md:58 — "No key material entered the repository: artifact grammar-checked, sk- grep clean"; key at `~/.tide/openai.key` mode 0600 (SUMMARY:37) | closed |
| T-63-02-03 | Spoofing | api.openai.com endpoint | accept | Accepted Risks Log AR-01 | closed |
| T-63-02-04 | DoS | operator spend | mitigate | preflight.txt records `GET /v1/models` metadata output only (MODEL-COUNT: 126, model-id lines) — no token-billed completion | closed |
| T-63-02-SC | Tampering | package installs | mitigate | curl + shell builtins only; zero dep-manifest commits (phase git log) | closed |

### Plan 63-03 — Envelope schema Go↔Python

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-03-01 | Tampering | envelope key drift across seam | mitigate | `pkg/dispatch/testdata/envelope_in_golden.json` read by BOTH `TestEnvelopeIn_RungGoldenFixtureRoundTrip` (pkg/dispatch/envelope_test.go) and `test_envelope_in_rung_golden_fixture_parity` (verifier/tests/test_envelope.py) | closed |
| T-63-03-02 | EoP | `provider.params` as constructor kwargs | transfer | Transfer target implemented: `verifier/params.py:65` `validate_provider_params` enforced at the single construction site `__main__.py:633`, before `init_chat_model` (:628) | closed |
| T-63-03-03 | DoS | malformed/null optional blocks | mitigate | `verifier/envelope.py:194-195` (`provider.get("params") or {}`, `raw.get("reduce") or None`); `test_read_envelope_in_reduce_null_value_coerces_to_none` (test_envelope.py:179) | closed |
| T-63-03-04 | Info Disclosure | golden fixture contents | mitigate | envelope_in_golden.json:19 `signedToken: "hmac-golden-token=="` — non-secret placeholder | closed |
| T-63-03-SC | Tampering | package installs | mitigate | Zero dep-manifest commits from this plan (phase git log) | closed |

### Plan 63-04 — Credproxy multi-provider routes

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-04-01 | Spoofing | request authentication | mitigate | `internal/credproxy/server.go:309` — `Verify(SigningKey, token, ExpectedTaskUID)` runs FIRST, before `lookupRoute` (:321); 401 tests intact (server_test.go:56) | closed |
| T-63-04-02 | Tampering | cross-provider route confusion | mitigate | `providers.go:34-61` — one `providerRoute` struct binds Prefix+Upstream+KeyEnvVar+Allowlist+classifier; `TestProviderRoute_LookupSelectsProviderByPrefix` (:27), `TestProviderRoute_UnknownProviderPrefixIsUnroutable` (:107) | closed |
| T-63-04-03 | Info Disclosure | real API keys | mitigate | `cmd/credproxy/main.go:157` keys resolved by env-var NAME; startup log emits `resolvedProviderRoutes`/`unresolvedProviderKeyEnvVars` (names, :221-233), never values; subagent sees only the signed token (see T-63-07-01) | closed |
| T-63-04-04 | DoS | false BillingHalt from OpenAI 429 | mitigate | `billing_openai.go:59-67` — 429 + structured `error.type`/`error.code` scoped; negative tests: `rate_limit_exceeded` → false (billing_openai_test.go:42-45), unparseable/empty bodies → false (:72-87) | closed |
| T-63-04-05 | EoP | route allowlist widening | mitigate | `server.go:159-173` `isAllowedForRoute` — baseline per-route allowlist first; extra routes filtered by `effectiveProvider()`, never cross-provider | closed |
| T-63-04-06 | DoS | keyless forwarding | mitigate | `server.go:222-230` keyless route gets no reverse proxy, refused at :323; `main.go:163-167` `os.Exit(1)` when no provider key at all | closed |
| T-63-04-SC | Tampering | package installs | mitigate | go.mod unchanged (phase git log) | closed |

### Plan 63-05 — Pricing table + drift workflow

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-05-01 | Tampering | fetched page → github-script | mitigate | `.github/workflows/pricing-drift.yaml:83-89` and :163-170 — body via `env:` mapping + `process.env.DRIFT_BODY`, never `${{ }}` in JS source (T-63-05-01 comments inline) | closed |
| T-63-05-02 | EoP | workflow permissions | mitigate | pricing-drift.yaml:33 `permissions: {}`; job-level `contents: read` + `issues: write` (:40-42); `persist-credentials: false` (:48) | closed |
| T-63-05-03 | Repudiation | silent under-billing on table miss | mitigate | `internal/pricing/pricing.go:264-280` per-vendor `conservativeTiers` + `globalConservativeTier` (non-zero); miss additionally surfaces as durable `PricingFallbackActive` condition + metric (`internal/controller/pricing_fallback.go`); tests `TestUnknownVendor` (pricing_test.go:582), `TestCost_OpenAI` (:485) | closed |
| T-63-05-04 | Tampering | billing-math regression in relocation | mitigate | Ported suite `internal/pricing/pricing_test.go` — `TestCost_Anthropic` (:214), `TestPricingTableGolden_MatchesCompiledTables` (:97), `TestVendorIsolation` (:560) | closed |
| T-63-05-05 | DoS | drift script misreporting moved page | mitigate | `hack/check-pricing-drift-openai.sh` — fetch/empty-extraction failures exit 2 (:64-89), real drift/parse errors exit 1 (:261-285), kept distinct | closed |
| T-63-05-SC | Tampering | package installs | mitigate | No new module/action (phase git log; workflow uses already-pinned actions) | closed |

### Plan 63-06 — init_chat_model + langchain-openai

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-06-01 | EoP | unvalidated params → constructor | mitigate | `params.py:43-49` per-vendor allowlist validated at `__main__.py:633` BEFORE `init_chat_model`; `test_thinking_budget_rejected_for_openai` (test_params.py:63), `test_unknown_key_rejected_for_every_vendor` (:87) | closed |
| T-63-06-02 | Spoofing | vendor selecting unintended provider | mitigate | `__main__.py:60` `SUPPORTED_VENDORS` frozenset, checked at :874-878 (fail-closed `unsupported-vendor`); controller-side gate in `internal/controller/unsupported_vendor.go` | closed |
| T-63-06-03 | Info Disclosure | real keys in the pod | mitigate | `__main__.py:631` — `api_key = signedToken` from envelope, env fallback names only key vars unpopulated in credproxy pods; no file/mount/envelope-field key read | closed |
| T-63-06-04 | Tampering | supply chain — new PyPI dep | mitigate | `requirements.txt:352-354` `langchain-openai==1.3.5` hash-pinned; `make verify-langgraph-pins` (Makefile:951); sole dep commit `0849a642` | closed |
| T-63-06-05 | Tampering | TLS trust for OpenAI client | mitigate | Zero matches for `verify=False`/TLS-bypass family across `cmd/tide-langgraph-verifier/` + `hack/`; SSL_CERT_FILE path proven live (records/openai.md TLS spike, `TLS-SPIKE: PASS`) | closed |
| T-63-06-SC | Tampering | package installs | mitigate | Exactly one package added, hash-pinned, slopcheck `[OK]` official-source (63-06-SUMMARY); phase git log confirms no other dep commit | closed |

### Plan 63-07 — Per-provider Secrets + D-06 + CRD

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-07-01 | Info Disclosure | provider Secrets → subagent container | mitigate | `internal/dispatch/podjob/jobspec.go:548` EnvFrom on credproxy container ONLY via `buildCredproxyEnvFrom` (:1117-1143); :766-767 subagent has no Secret EnvFrom; `TestBuildJobSpec_SubagentDoesNotReceiveProviderSecret_envFrom` (jobspec_test.go:328) | closed |
| T-63-07-02 | EoP | cross-provider Secret reachability | mitigate | `api/v1alpha3/project_types.go:109-119` per-ProviderConfig `SecretRef` (credproxy-sidecar-only, D-C4); route table binds each key env to its own prefix in one lookup (providers.go:34-61) | closed |
| T-63-07-03 | Tampering | wrong-vendor model on paid dispatch | mitigate | `internal/controller/unsupported_vendor.go:179-195` D-06 park with `ReasonVendorOverrideRequiresModel`; tests incl. default-inherited cases (unsupported_vendor_test.go:248, :305, :441, verifier-chain :347-:517) | closed |
| T-63-07-04 | EoP | premature provider selectability | mitigate | Enum (project_types.go:106) widened only alongside the mechanical gate `TestEnabledVendorsHaveConformanceRecord` (vendor_registry_test.go:145) + `test/conformance/records/openai.md` (D-13 satisfied at HEAD) | closed |
| T-63-07-05 | DoS | provider-scoped halt fragmentation | accept | Accepted Risks Log AR-02; project-wide posture pinned by `TestProxyHandler_OpenAIQuotaExhaustionLatchesProjectWideBillingHalt` (server_test.go:944) | closed |
| T-63-07-06 | Tampering | legacy route rows losing binding | mitigate | `server.go:54-56` `effectiveProvider()` defaults empty Provider to `"anthropic"` (legacy shape), never widening | closed |
| T-63-07-SC | Tampering | package installs | mitigate | No dep-manifest commit from this plan (phase git log) | closed |

### Plan 63-08 — Reduce role on LangGraph

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-08-01 | Tampering | winner not among declared siblings | mitigate | `verifier/agent.py:108-131` exact-match membership, no normalization; tests test_reduce_dispatch.py:89 (case), :97 (whitespace); controller fail-closed membership in `handleTidepoolJudgeCompletion` (task_controller.go:3920+ — non-member/empty → group Failed, "never a guessed default winner") | closed |
| T-63-08-02 | EoP | reduce role acquiring tools | mitigate | `agent.py:158` `"reduce": ([], ToolStrategy(ReduceDecision))`; dedicated reduce branch `__main__.py:1051` closes the verifier-registry fall-through; `test_reduce_role_builds_with_zero_tools...` (:22), `test_reduce_dispatch_never_falls_through_to_verifier_registry` (:465) | closed |
| T-63-08-03 | Spoofing | prompt injection via sibling metadata | accept | Accepted Risks Log AR-03; winner validated against the controller-authored list (agent.py:131) | closed |
| T-63-08-04 | Info Disclosure | sibling diffs on the judge wire | mitigate | `reduce_prompt.py:82-87` — rows carry name/branch/status/verdict only; prompt states no worktree/diff/commit access; no content-fetching step exists | closed |
| T-63-08-05 | Repudiation | silent reduce response-model change | mitigate | 63-08-SUMMARY.md:64, :88 — `out.Verdict` consumer grep recorded hit-by-hit; sole reduce consumer is `out.Reduce.Winner` (task_controller.go) | closed |
| T-63-08-SC | Tampering | package installs | mitigate | requirements untouched by this plan (phase git log) | closed |

### Plan 63-09 — Conformance harness + D-13 gate

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-09-01 | Info Disclosure | provider key in driver output/record | mitigate | `hack/scripts/conformance-provider.sh:126-129` — key read from `~/.tide/<vendor>.key`, refuses if absent; both records credential-clean (`sk-` credential grep = only the "task-authored" false positive) | closed |
| T-63-09-02 | EoP | vendor dispatchable without evidence | mitigate | `TestEnabledVendorsHaveConformanceRecord` (pkg/dispatch/vendor_registry_test.go:145) fails the build for any enabled vendor lacking a three-leg PASS record | closed |
| T-63-09-03 | Repudiation | template record mistaken for evidence | mitigate | `records/anthropic.md` carries observed digests, named cluster, spend, verbatim LEG/RESULT/EVIDENCE lines; FAIL rounds recorded as FAIL (record provenance section documents the 2 prior 2/3-PASS rounds) | closed |
| T-63-09-04 | DoS | uncapped live loop | mitigate | Driver :133-135 refuses to run without a `*CapCents` field in the fixture; fixture carries 500-cent `absoluteCapCents` (record); one-cluster-at-a-time recipe honored (records: "torn down post-run") | closed |
| T-63-09-05 | Tampering | lap against a stale image | mitigate | Records carry pre-spend image digests built from the working tree; 63-11 RESULT.md additionally shows pod `imageID` matched pre-spend digest | closed |
| T-63-09-06 | EoP | conformance suite wired into CI | mitigate | Makefile:297-303 `conformance-provider` standalone; not a prerequisite of `all`(:41)/`test`(:99)/`test-int*`(:137,163,176)/`lint`(:306) | closed |
| T-63-09-SC | Tampering | package installs | mitigate | Driver uses existing tooling only (phase git log) | closed |

### Plan 63-10 — OpenAI conformance + selectability flip

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-10-01 | Tampering | TLS verification bypass | mitigate | Zero matches for `verify=False`/`VERIFY_SSL`/`PYTHONHTTPSVERIFY`/`insecure` family in hack/ + verifier; records/openai.md quotes the zero-match grep; SSL_CERT_FILE alone sufficed (`TLS-SPIKE: PASS`) | closed |
| T-63-10-02 | EoP | ungated provider widening | mitigate | `vendor_registry.go:51-54` enabledVendors={anthropic, openai} only; amazon/google/xai recognized-but-disabled (:45-49); gate test (vendor_registry_test.go:145) + records/openai.md present at HEAD | closed |
| T-63-10-03 | Repudiation | PASS record without a real run | mitigate | records/openai.md — image digests, cluster kind-tide-test, spend, model from the 63-02 live listing (gpt-5.4-mini), plus live-defect narrative (jobspec /v1 fix, token-minting reorder) | closed |
| T-63-10-04 | Info Disclosure | two live keys in one cluster | mitigate | Per-provider `SecretRef` → credproxy-only EnvFrom (jobspec.go:1133-1141); keys at `~/.tide/*.key` outside repo; records credential-clean | closed |
| T-63-10-05 | DoS | uncapped billable lap | mitigate | Fixture budget caps enforced by driver (:133-135); cheap tier used; cluster torn down post-run (record) | closed |
| T-63-10-06 | Spoofing | misleading ValidateVendor error | mitigate | `vendor_registry.go:74-86` — error text names "anthropic, openai" enabled set + full recognized set; stale anthropic-only string absent (grep) | closed |
| T-63-10-SC | Tampering | package installs | mitigate | No new packages (phase git log) | closed |

### Plan 63-11 — Reduce live proof + default flip

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-11-01 | DoS | flipping default onto unproven path | mitigate | 63-11-reduce-live-proof/RESULT.md — first attempt correctly recorded FAIL and did NOT perform Task 2 (:123); re-lap reached genuine PASS (siblings + judge Succeeded, real winner via real controller read path) before the flip; chart default now `tide-langgraph-verifier` (values.yaml:314) | closed |
| T-63-11-02 | EoP | reduce role tools on shipped runtime | mitigate | RESULT.md "Zero-tools evidence" — live (empty subagent stdout, ReduceDecision-only payload) + static in-image `ROLE_REGISTRY` dump against the dispatched digest `sha256:11f3c53a…` | closed |
| T-63-11-03 | Tampering | proof against stale image | mitigate | RESULT.md pre-spend digest tables (both attempts + re-lap, :155-165) with pod `containerStatuses[0].imageID` match | closed |
| T-63-11-04 | DoS | breaking operator image override | mitigate | `charts/tide/templates/deployment.yaml:112` `CLAUDE_SUBAGENT_IMAGE` env name preserved; `subagent.defaults.image` key path unchanged (values.yaml:314 — only the VALUE flipped); three chart-template contract tests pass unmodified (63-11-SUMMARY) | closed |
| T-63-11-05 | Repudiation | described rather than captured winner | mitigate | RESULT.md Channel 1 (out.json `"reduce": {"winner": "reduce-langgraph-fixture-reduce-s0"}`) + Channel 2 (Job termination message `"reduceWinner": "reduce-langgraph-fixture-reduce-s0"`) — verbatim match across independent channels | closed |
| T-63-11-SC | Tampering | package installs | mitigate | No packages; images built from HEAD (phase git log) | closed |

### Plan 63-12 — CLI runtime removal

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-12-01 | DoS | over-broad deletion removing a survivor | mitigate | `internal/subagent/common/` exists at HEAD; `internal/eval/` tests present (protocol_test.go, render_test.go); pre-deletion consumer grep recorded hit-by-hit in 63-12-SUMMARY | closed |
| T-63-12-02 | DoS | chart referencing an unbuilt image | mitigate | Zero `tide-claude-subagent` references in charts/; `make verify-chart-images-published` gate (Makefile:901) green per SUMMARY (9 images) | closed |
| T-63-12-03 | EoP | provider-firewall exemption drift | mitigate | `tools/analyzers/providerfirewall/` — `TestProviderFirewall` (analyzer_test.go:38) with testdata `valid/` (must-not-fire) + `violation/` (must-fire); zero in-tree LLM SDK imports remain outside legal homes | closed |
| T-63-12-04 | Repudiation | losing historical promotion resolvability | mitigate | 63-12-SUMMARY Threat Flags — no registry operation performed; published `ghcr.io/jsquirrelz/tide-claude-subagent` images untouched, historical `PreviousValue` refs stay pullable | closed |
| T-63-12-05 | Tampering | stale comment references | mitigate | Zero non-test source references to `internal/subagent/anthropic` remain in internal/, cmd/, pkg/, tools/ (grep at HEAD); systemloop opaque-path fixtures deliberately preserved | closed |
| T-63-12-SC | Tampering | package installs | mitigate | Subtractive plan; no dep-manifest commits (phase git log) | closed |

### Plan 63-13 — Samples/docs/CI sweep + gate battery

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-13-01 | DoS | samples/fixtures pinning deleted image | mitigate | Zero `tide-claude-subagent` hits in examples/, test/, hack/, .github/ (excluding the historical dogfood salvage capture); image-pin regex widened per SUMMARY | closed |
| T-63-13-02 | Spoofing | docs teaching obsolete posture | mitigate | `docs/project-authoring.md:47-51`, :581-587 — image-selects-framework / vendor-selects-provider distinction + D-06 explicit-model rule documented | closed |
| T-63-13-03 | Repudiation | falsifying dated audit records | mitigate | `git log` on docs/audit/ for the phase window (2026-08-08..13) is empty — historical records untouched | closed |
| T-63-13-04 | Repudiation | false-green test claim | mitigate | 63-13-SUMMARY.md:87 — `make test-int` recorded in the MAKE_EXIT + `^--- FAIL|^FAIL\s` grep + Ginkgo-summary three-part form (58/58 Layer A + 37/37 Layer B); gates.txt in 63-13-phase-gates/ | closed |
| T-63-13-05 | EoP | fixture silently downgraded to stub | mitigate | Conformance fixture templates `__IMAGE__`, substituted by the driver from the working-tree `tide-langgraph-verifier` build (conformance-provider.sh:229); shadow-pair fixtures pin `tide-langgraph-verifier` (test/integration/kind/testdata/shadow-pair-*/system-candidate.yaml) | closed |
| T-63-13-SC | Tampering | package installs | mitigate | YAML/Markdown/regex/shell edits only (phase git log) | closed |

### Plan 63-14 — Prompt-carrying children + staged gate copy

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-63-14-01 | Tampering | `child.Name` as filesystem path segment | mitigate | `internal/reporter/materialize.go:547` `IsDNS1123Subdomain` before path composition; traversal + absolute-path tests (materialize_test.go:972-973: `../../etc/passwd`, `/etc/passwd`) | closed |
| T-63-14-02 | DoS | unbounded model-authored Prompt | mitigate | Go pre-flight materialize.go:354-355 (64 KiB, T-63-14-02 cited in error); Python `childcrd.py:61` MAX_PROMPT_BYTES=64 KiB UTF-8 (:147-150) + `MAX_EMITTED_CHILDREN = 200` (:54, :175) | closed |
| T-63-14-03 | EoP | LLM prompt content crossing into reporter | mitigate | Content written as inert data through one writer (materialize.go:574), read back as text; Kind-allowlist pre-flight (:319) + `stampParentRef` (:267-307) remain authoritative and untouched | closed |
| T-63-14-04 | Spoofing | child with both sourcePath and prompt | mitigate | materialize.go:350 — whole-batch refusal on ambiguous origin | closed |
| T-63-14-05 | DoS | Task pointing at a never-written prompt | mitigate | materialize.go:560-577 — missing writer/dir errors before Create; write (:574) precedes PromptPath stamp; CRD-boundary neither-origin failure pinned by envtest TC-5 (63-14-SUMMARY:131-134) | closed |
| T-63-14-06 | Info Disclosure | credentials in gate output → artifact/prompt | mitigate | `__main__.py:682` `redact.redact_truncate` at capture, before `write_gate_output` (:1190) — D-09 redact-then-truncate ordering; test asserts `[REDACTED]` in the written entry (test_tools.py:608, :631) | closed |
| T-63-14-07 | EoP | staged copy as write-back channel | mitigate | `verifier/tools.py:390-453` — staged under TMPDIR `/scratch`, `symlinks=True` (:426, links copied not followed), removed in `finally` (:453), source tree never the subprocess cwd; one shared implementation for all three callers | closed |
| T-63-14-08 | Tampering | model-chosen gate command → subprocess | mitigate | tools.py:488 `del command  # SECURITY: model-supplied value, always discarded`; command sourced from `GATE_COMMAND_ENV` (:490); `test_run_agent_ignores_model_supplied_gate_command` passes (test_agent.py) | closed |
| T-63-14-09 | Repudiation | described rather than captured result | mitigate | Record emitted by the driver itself with pre-spend digests (records/anthropic.md); both LEG-2 channels — live `spec.promptPath` AND PVC file content read back — captured live (63-14-SUMMARY.md:84, :150) | closed |
| T-63-14-SC | Tampering | package installs | mitigate | Lockfiles untouched (phase git log — sole dep commit remains 63-06's) | closed |

---

## Accepted Risks Log

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| AR-01 | T-63-02-03 | Pre-flight to api.openai.com relies on standard public TLS PKI and the ambient host trust store; no custom CA on this path. The credproxy CA-trust path is separately proven (63-10 TLS spike). | Operator (plan 63-02 approved disposition) | 2026-08-13 |
| AR-02 | T-63-07-05 | D-11: BillingHalt stays project-wide — any provider's exhaustion stops all work. Deliberate simplicity-over-granularity for a single-operator, two-bill deployment; posture pinned by `TestProxyHandler_OpenAIQuotaExhaustionLatchesProjectWideBillingHalt`. | Operator (recorded D-11 decision) | 2026-08-13 |
| AR-03 | T-63-08-03 | Sibling metadata in the reduce prompt is controller-authored (CRD state), and the winner is validated against that same controller-authored list — injected instructions cannot expand the selectable set. Residual risk is rationale text quality, which is advisory only. | Operator (plan 63-08 approved disposition) | 2026-08-13 |

---

## Unregistered Threat Flags

None. Summaries 63-07/09/10/11/12/13/14 each declare their new surface fully covered by their own plan's register; summaries 63-01..06 and 63-08 introduced no flagged surface. The transient debug Pods noted in 63-09/63-14 SUMMARYs were uncommitted, deleted before teardown, and are not attack surface at HEAD.

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-08-13 | 87 | 87 | 0 | gsd-security-auditor (Fable 5) |

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer)
- [x] Accepted risks documented in Accepted Risks Log
- [x] `threats_open: 0` confirmed
- [x] `status: verified` set in frontmatter

**Approval:** verified 2026-08-13
