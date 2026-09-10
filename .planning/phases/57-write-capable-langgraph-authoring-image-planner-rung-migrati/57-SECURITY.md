---
phase: 57
slug: write-capable-langgraph-authoring-image-planner-rung-migrati
status: verified
threats_open: 0
asvs_level: 1
created: 2026-07-30
---

# Phase 57 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.
> Register authored at plan time across 23 plans (57-01 … 57-23); this audit verifies each
> declared mitigation exists in the implemented tree / evidence bundles — documentation and
> intent were not accepted as evidence. All paths below are repo-relative to
> `/Users/justinsearles/Projects/tide` unless prefixed with the phase dir.

---

## Trust Boundaries

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| repo content → LLM context | Untrusted repository text reaches the model via `read_file`/`git_read`; prompt-injection origin | untrusted text |
| LLM tool-call args → filesystem | Model-chosen `path`/`content` cross into real writes (write-capable image) | untrusted paths/content |
| LLM structured output → K8s CRD graph | Emitted `children[]` is the only channel from a planner pod into typed CRs; pod holds zero K8s verbs | untrusted child specs |
| envelope `Role`/`Rung` → tool/write capability | Manager-authored envelope fields decide write tools and worktree grant | control plane config |
| Task CR spec → dispatch image/role | `DispatchOverride.Image` + `TaskSpec.Rung` select the billable runtime and role | operator/LLM-gated config |
| dispatch pod subprocess → internet | bash/gate-command subprocesses; egress proxy + NetworkPolicy are the only sanctioned path | potentially exfiltrated data |
| dispatch pod → credproxy sidecar | Provider credentials exchanged over loopback only | credentials (signed tokens) |
| chart values → rendered enforcement | Operator `allowedHosts`/backend values become ACL + NetworkPolicy | operator config |
| evaluator verdict → runtime promotion | Floor verdict informs (never decides) which image runs future planner dispatches | evidence for human decision |
| human approval → CRD mutation | Operator approval is the ONLY sufficient condition for promotion | authorization |
| winner sibling out.json → Plan children | LLM-authored ChildCRDs materialized by the least-privilege reporter | untrusted child specs |
| evidence bundles → committed repo | Live-run logs and CRD state committed to a public repository | potentially sensitive logs |
| PyPI / distro repos → build env | One dev-only PyPI dep (57-02); squid from Alpine's own repo (57-05) | supply chain |

---

## Threat Register

Status: **closed** = mitigation verified in code/tests/chart/evidence at the cited location.
Accepted/n-a threats are closed via the Accepted Risks Log below.

### Plan 57-01 — write tools + commit step (Python image)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-01-01 | Tampering | `write_file`/`edit_file` path arg | mitigate | `cmd/tide-langgraph-verifier/verifier/tools.py:91-113` `_resolve_in_worktree` realpath-vs-root; refusal before any FS call; `verifier/tests/test_tools.py:317-335` asserts escaped file never created (traversal + symlink) | closed |
| T-57-01-02 | Repudiation | commit author/committer identity | mitigate | `verifier/commit.py:28-29` env-only (`TIDE_AGENT_NAME`/`TIDE_AGENT_EMAIL`) with compiled defaults; `test_commit.py:35-100` | closed |
| T-57-01-03 | Elevation of Privilege | commit invocation | mitigate | zero `@tool` occurrences in `commit.py` (verified `grep -c` = 0); commit is a non-agentic post-loop step in `verifier/__main__.py` | closed |
| T-57-01-04 | Denial of Service | `read_file` on adversarial large file | mitigate | `tools.py:67,143-149` `MAX_READ_FILE_BYTES=262144` + truncation marker; `tools.py:292,352` `TimeoutExpired` caught separately from `OSError` | closed |
| T-57-01-05 | Information Disclosure | `read_file` reading pod secrets | mitigate | same confinement as T-57-01-01 — `tools.py:137` resolves before `open()`; secret mounts are outside the worktree root | closed |
| T-57-01-SC | Tampering | pip installs | accept | AR-01 | closed |

### Plan 57-02 — schema-constrained child emission

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-02-01 | Elevation of Privilege | `ChildCRDSpec.kind` | mitigate | `verifier/childcrd.py:41` `ChildKind = Literal["Milestone","Phase","Plan","Task","Wave"]`; authoritative Go gate unchanged at `internal/reporter/materialize.go:58-66,268` | closed |
| T-57-02-02 | Tampering | model-authored `sourcePath`/`sharedContext` | mitigate | `childcrd.py:62-74` Kind/Name/Spec only + `extra="forbid"`; `test_childcrd.py:121,133` pin both fields unauthorable | closed |
| T-57-02-03 | Denial of Service | unbounded `children[]` | mitigate | `childcrd.py:54,107` `MAX_EMITTED_CHILDREN=200` + boundary tests `test_childcrd.py:79,91` | closed |
| T-57-02-04 | Tampering | generated-code drift | mitigate | `Makefile:916-924` `verify-langgraph-schema` regenerates to temp dir + `diff -rq` against committed `verifier/models/` | closed |
| T-57-02-SC | Tampering | pypi `datamodel-code-generator` | mitigate | `57-RESEARCH.md:93,113-116` legitimacy audit (`pip index` + `slopcheck [OK]`); `requirements-dev.in:8-14` pinned `==0.71.0`; 393 sha256 hashes in `requirements-dev.txt`; `Dockerfile:36-39` runtime installs `requirements.txt` only (dev deps never shipped); `Makefile:936-937` `verify-langgraph-pins` | closed |

### Plan 57-03 — tidepool sibling overrides + rung

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-03-01 | Elevation of Privilege | LLM-emitted `siblingOverrides[].image` | mitigate | children still gated by `materialize.go:58-66,268` allowlist + tidepool rails; pod holds zero K8s verbs; un-enum'd-by-design documented at `api/v1alpha3/task_types.go:250-258`; risk surfaced in `57-07-SUMMARY.md:117` | closed |
| T-57-03-02 | Tampering | shared pointer aliasing across siblings | mitigate | `materialize.go:463-469` explicit value-copy into fresh pointer (`ov := overrides[i]`); aliasing-guard test `materialize_test.go:955` | closed |
| T-57-03-03 | Spoofing | reduce CR inheriting runtime/rung | mitigate | `materialize.go:498-499` `reduce.Spec.DispatchOverride = nil` + `reduce.Spec.Rung = ""`; asserted `materialize_test.go:947-951,999-1000` | closed |
| T-57-03-05 | Tampering | cross-rung shadow pair | mitigate | structurally unrepresentable: single `TidepoolSpec.Rung` (`task_types.go:227`), deliberately absent from `DispatchOverride` (`task_types.go:244-245`), copied uniformly `materialize.go:474-478` | closed |
| T-57-03-04 | Denial of Service | `siblingOverrides` length mismatch | mitigate | CEL `size(self.siblingOverrides) == self.n` at `task_types.go:189` + `config/crd/bases/tideproject.k8s_tasks.yaml:402`; short-slice tolerance `materialize.go:463` | closed |
| T-57-03-SC | Tampering | package installs | accept | AR-02 | closed |

### Plan 57-04 — shadow-floor judge prompt

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-04-01 | Tampering | prompt injection via sibling summaries | mitigate | `internal/systemloop/evaluator_prompt.go:97-138` — only branch refs, transport-only UIDs (never rendered), images, bounded `FixturePrompt` (`experiment_controller.go:694` `boundShadowText`); judge dispatch has no write tools and no model-chosen subprocess: reduce role = `[]` (`verifier/agent.py:107`), verifier role's `run_gate_command` discards model args and runs env-fixed command only (`tools.py:303-326`), `git_read` is read-only/confined | closed |
| T-57-04-02 | Repudiation | stale `PromptTemplateVersion` | mitigate | v7 changelog line for `system_shadow.tmpl` at `internal/subagent/common/prompt_templates.go:53-55`; const consumed by `RunEvidence.PromptVersion` (`internal/subagent/anthropic/subagent.go:405`) | closed |
| T-57-04-03 | Spoofing | floor judgment becoming comparative | mitigate | `evaluator_prompt_test.go:166-181` (comparative phrase absent) + `:209-232` (two renderers diverge; both coexist per `evaluator_prompt.go:145-156`) | closed |
| T-57-04-04 | Information Disclosure | secrets in rendered summaries | accept | AR-03 | closed |
| T-57-04-SC | Tampering | package installs | accept | AR-04 | closed |

### Plan 57-05 — egress proxy image

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-05-01 | Information Disclosure | prompt-injected exfiltration via bash tool | mitigate | `images/tide-egress-proxy/squid.conf.tmpl:42` terminal `http_access deny all`; hostname ACL rendered by `entrypoint.sh:55-56`; companion NetworkPolicy delivered in 57-09 (verified there) | closed |
| T-57-05-02 | Elevation of Privilege | empty/unparseable allowlist = allow-all | mitigate | `entrypoint.sh:5-7,59-60` fail-closed: zero allow rules rendered, terminal deny applies | closed |
| T-57-05-03 | Tampering | config injection via `allowedHosts` entry | mitigate | `entrypoint.sh:23` conservative `HOSTNAME_PATTERN` + `:42-48` invalid entries dropped with logged warning before rendering | closed |
| T-57-05-04 | Tampering | proxy base-image supply chain | mitigate | `Dockerfile:18` sole `FROM alpine:3.21@sha256:48b0309c…` (digest-pinned); `:20` `apk add squid=6.12-r0` from Alpine's own repo, no third-party sources, no curl-to-shell | closed |
| T-57-05-05 | Denial of Service | proxy as egress choke point | accept | AR-05 | closed |
| T-57-05-SC | Tampering | package-manager installs | mitigate | equivalent control verified: digest-pinned base + distro-repo-only + explicit version (`Dockerfile:13-20`); no npm/pip/cargo added | closed |

### Plan 57-06 — role registry + children dir

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-06-01 | Elevation of Privilege | registry bug granting write tools to verifier | mitigate | `verifier/agent.py:92-94` verifier entry = `[git_read, run_gate_command]` (no write tools); `test_agent.py:209` asserts on actual `create_agent` args via spy (`:156-176`); ReadOnly PVC + credential omission remain beneath | closed |
| T-57-06-02 | Elevation of Privilege | unknown/absent Role → permissive default | mitigate | `agent.py:121-122` raises `UnknownRoleError`; no default/union; tests `test_agent.py:180,189,199` (unknown/empty/None) | closed |
| T-57-06-03 | Elevation of Privilege | pre-building executor rung surface | mitigate | registry keys are exactly `verifier`/`planner`/`reduce` (`agent.py:92-108`); no executor entry, documented `agent.py:86-91` | closed |
| T-57-06-04 | Tampering | child `name` escaping children dir | mitigate | `verifier/envelope.py:239-303` `_SAFE_CHILD_NAME_CHARS` allowlist + realpath containment re-check + collision raises `ChildWriteError` | closed |
| T-57-06-05 | Tampering | `childCount` vs `len(childCRDs)` disagreement | mitigate | `verifier/__main__.py:191-226` both keys from one serialized list in one branch; miss path writes neither (`:129-132`); `test_envelope.py:245-332` | closed |
| T-57-06-06 | Spoofing | stub `childCount: 0` while children exist | mitigate | `envelope.py:375,418` unconditional `childCount` in stub; `envelope.py:306` `expanded_child_count` mirrors Go; Go/Python parity test `test_envelope.py:365-371` + two-counter test `:375-391` | closed |
| T-57-06-SC | Tampering | package installs | accept | AR-06 | closed |

### Plan 57-07 — rung-shaped dispatch

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-07-01 | Elevation of Privilege | LLM child emitting `dispatchOverride`/`rung` | mitigate | children pass `MaterializeChildCRDs` allowlist + rails (`materialize.go:58-66,268`); pod zero K8s verbs; risk surfaced for a future phase in `57-07-SUMMARY.md:117` | closed |
| T-57-07-02 | Spoofing | reduce CR judging on candidate runtime/rung | mitigate | dispatch-branch guard `!isReduceCR` `task_controller.go:2474-2475`; `materialize.go:498-499`; asserted `materialize_test.go:947-951` | closed |
| T-57-07-03 | Denial of Service | planner-floor Job with executor-floor token | mitigate | `task_controller.go:~1153-1159` `tokenJobKind` (via `dispatchLevelForTask`) threaded through `DefaultCaps` → `wallClock` → `credproxy.Sign`, with explicit T-57-07-03 comment | closed |
| T-57-07-04 | Information Disclosure | shadow children into production graph | accept | AR-07 (invariant verified: trace-only reporter naming `reporter_jobspec.go:262,514-524`) | closed |
| T-57-07-05 | Tampering | `SelfInstruments` missing overridden image | mitigate | `task_controller.go:1523` `SelfInstruments(resolveTaskImage(...))` | closed |
| T-57-07-SC | Tampering | package installs | accept | AR-08 | closed |

### Plan 57-08 — planner entrypoint path

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-08-01 | Information Disclosure | `promptPath` outside workspace | mitigate | `verifier/__main__.py:104-114,399` `_resolve_prompt_path` realpath confinement; structured fail on escape/missing — `test_planner_dispatch.py:179,205` | closed |
| T-57-08-02 | Spoofing | silent zero-children "success" | mitigate | `__main__.py:120-158` `_fail_emission_miss` writes `exitCode=1` + `terminalReason="invalid_output"` to out.json AND stub, zero children artifacts; tests `test_planner_dispatch.py:237,266,290` | closed |
| T-57-08-03 | Tampering | partially-written children dir | mitigate | `__main__.py:172-191` serialize once after full validation; miss path writes zero artifacts (`:132`) | closed |
| T-57-08-04 | Elevation of Privilege | verifier role taking planner branch | mitigate | role resolved once at start; branch keyed on it (`__main__.py:436`); `test_planner_dispatch.py:432` verifier envelope takes verdict path, no childCRDs | closed |
| T-57-08-05 | Tampering | module missing from shipped image | mitigate | `cmd/tide-langgraph-verifier/Dockerfile:54-66` explicit COPYs + `:76-90` build-time `python -c "import … verifier.childcrd, verifier.commit, verifier.models …"`; negative self-test performed and recorded `57-08-SUMMARY.md:71` | closed |
| T-57-08-06 | Repudiation | commit provenance | mitigate | env-sourced identity (`commit.py:28-29`); entrypoint passes no identity arg; `test_commit.py:35-100` compiled-identity assertions | closed |
| T-57-08-07 | Spoofing | stub `childCount: 0` after real emission | mitigate | `__main__.py:226` `child_count=envelope.expanded_child_count(children)` from same serialized list; `test_planner_dispatch.py:61` happy path + `:104` tidepool expansion | closed |
| T-57-08-SC | Tampering | package installs | accept | AR-09 | closed |

### Plan 57-09 — deny-all-except NetworkPolicy chart

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-09-01 | Information Disclosure | arbitrary outbound exfiltration | mitigate | `hack/helm/dispatch-egress-networkpolicy.yaml` deny-all Egress except proxy Service + kube-dns (both selected by labels, never ClusterIPs); proxy ACL is 57-05's layer; live-proven in 57-12 | closed |
| T-57-09-02 | Tampering | hostnames rendered into `ipBlock.cidr` | mitigate | zero `ipBlock`/`cidr` in template (grep-verified) + explicit failure-mode comment `dispatch-egress-networkpolicy.yaml:88-93`; live kind proof exercises real hostnames | closed |
| T-57-09-03 | Elevation of Privilege | unknown `backend` renders no enforcement | mitigate | Helm `fail` guard `dispatch-egress-networkpolicy.yaml:96-98` (cites T-57-09-03) | closed |
| T-57-09-04 | Elevation of Privilege | proxy pod privileged/writable-root | mitigate | `hack/helm/egress-proxy.yaml:118-176`: `runAsNonRoot`, `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem: true`, writable `emptyDir` for cache/config only | closed |
| T-57-09-05 | Denial of Service | default-on egress breaking installs | mitigate | `charts/tide/values.yaml:414` `enabled: false` + rationale `:410-412`; live enable/disable in 57-12 | closed |
| T-57-09-06 | Spoofing | selector missing a dispatch Job kind | mitigate | policy selects `tideproject.k8s/role In (planner,executor,verifier)` — the exact label stamped at `internal/dispatch/podjob/jobspec.go:347,367,391`; live dispatch exercised in 57-12 | closed |
| T-57-09-07 | Tampering | edits to generated tree reverted by `make helm` | mitigate | authored in `hack/helm/` with copy lines `augment-tide-chart.sh:177-186`; `Makefile:873` `verify-chart-reproducible` | closed |
| T-57-09-SC | Tampering | package installs | accept | AR-10 | closed |

### Plan 57-10 — proxy env plumbing

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-10-01 | Information Disclosure | credproxy traffic through egress proxy | mitigate | `jobspec.go:831` NO_PROXY = `127.0.0.1,localhost,::1,.svc,.svc.cluster.local`; dedicated test `jobspec_test.go:1612-1632` asserts `ANTHROPIC_BASE_URL`'s host in NO_PROXY | closed |
| T-57-10-02 | Elevation of Privilege | single-case env vars | mitigate | `jobspec.go:833-838` all six upper+lower vars; `jobspec_test.go:1531,1577-1593` | closed |
| T-57-10-03 | Denial of Service | hardcoded default endpoint | mitigate | `jobspec.go:827-830` empty ⇒ nil (no env emitted); `cmd/manager/main.go:243` empty=skip; byte-identical PodSpec test `jobspec_test.go:1543-1549` | closed |
| T-57-10-04 | Spoofing | one dispatch class unproxied | mitigate | `TestBuildJobSpec_EgressProxyEnvPresentForEveryJobKind` `jobspec_test.go:1640` | closed |
| T-57-10-05 | Tampering | dual-wiring miss | mitigate | wired at `cmd/manager/main.go:578,713,792` + `internal/controller/dispatch_helpers.go:363` + `task_controller.go:212` (matches `VerifierImage` precedent) | closed |
| T-57-10-SC | Tampering | package installs | accept | AR-11 | closed |

### Plan 57-11 — emission-miss re-emit loop

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-11-01 | Denial of Service | unbounded re-emit loop | mitigate | shared `LoopStatus.Iteration` + existing exhaustion (`plan_controller.go:621,684`); `TestPlanReEmitExhaustion` `plan_controller_test.go:856-894` pins terminal Failed, never a park | closed |
| T-57-11-02 | Spoofing | crash/cap-exceeded earning free retry | mitigate | `internal/controller/planner_failure.go:91-96` requires `TerminalReason == invalid_output` exactly (+ ExitCode!=0, zero children); `plan_controller_test.go:768-787` `tool_failure` stays Failed | closed |
| T-57-11-03 | Tampering | controller fabricating children | mitigate | branch synthesizes a Finding only (`plan_controller.go:691-726`); `plan_controller_test.go:752-758` asserts finding annotation, no ChildCRDs write path | closed |
| T-57-11-04 | Elevation of Privilege | LangGraph children bypassing CLI-path validation | mitigate | `TestMaterializeChildCRDsMixedFleetParity` `materialize_test.go:1053-1111` — both sources through the SAME `MaterializeChildCRDs` | closed |
| T-57-11-05 | Repudiation | second parallel iteration counter | mitigate | one shared counter (`plan_controller.go:621` "never a second"); no new counter initialization in diff | closed |
| T-57-11-SC | Tampering | package installs | accept | AR-12 | closed |

### Plan 57-12 — live egress proof + lint gate

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-12-01 | Information Disclosure | egress rendered but not enforced | mitigate | `test/integration/kind/egress_policy_test.go:139-155` proxy Ready gates; live deny (403 CONNECT)/allow (200)/direct-denial from a pod carrying the policy's own selector labels; live results `57-12-SUMMARY.md:70-74,115` | closed |
| T-57-12-02 | Spoofing | test proving only the proxy ACL | mitigate | `egress_policy_test.go:200-217` clears proxy env and requires failure — passes only with NetworkPolicy present and selecting (cites T-57-12-02) | closed |
| T-57-12-03 | Information Disclosure | credproxy through egress proxy (live) | mitigate | `egress_policy_test.go:220-224` `localhost_not_proxied` live assertion | closed |
| T-57-12-04 | Repudiation | green `make test-int` hiding a failed go-test | mitigate | `57-12-PLAN.md:67-68,146-154` criteria read `MAKE_EXIT` + `^--- FAIL|^FAIL\s` grep; executed and recorded `57-12-SUMMARY.md:115` (full re-run, 30/30) | closed |
| T-57-12-05 | Tampering | lint gate wired then suppressed | mitigate | `make lint` in `ci.yaml`; exits 0 with 0 issues; 3 first-run findings root-fixed, zero new `//nolint` (`57-12-SUMMARY.md:76,130`) | closed |
| T-57-12-SC | Tampering | package installs | accept | AR-13 | closed |

### Plan 57-13 — floor judgment + gated promotion

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-13-01 | Elevation of Privilege | autonomous promotion bypassing the human | mitigate | `experiment_controller_test.go:853` parks at `AwaitingApproval` for BOTH APPROVED and BLOCKED — no auto-reject, no pre-filter | closed |
| T-57-13-02 | Spoofing | candidate/reference slots swapped | mitigate | numeric `LabelTidepoolIndex` ordering with contract comment `experiment_controller.go:653,682-683`; test `:688` candidate slot always index 1 | closed |
| T-57-13-03 | Tampering | prompt injection via artifact summaries | mitigate | bounded orchestrator-assembled fields only (`experiment_controller.go:694` + pod-side `shadow_evidence.py:44-134` bounds, see T-57-22-01); judge has no write tools / no model-chosen subprocess (`agent.py:94,107`; `tools.py:303-326`) | closed |
| T-57-13-04 | Tampering | bait-and-switch on `Target.Value` | mitigate | promotion applies the dispatch-time snapshot, never a live re-read (`experiment_controller.go:798-826,892`) | closed |
| T-57-13-05 | Repudiation | rollback can't restore pre-promotion value | mitigate | `PromotionRecord.PreviousValue` pointer; nil-vs-empty pinned `internal/systemloop/promotion_test.go:140-174` + `experiment_controller_test.go:887-929` | closed |
| T-57-13-06 | Spoofing | judging a running/partial pair | mitigate | exactly-two (`experiment_controller.go:113,640`; test `:810`) + both-terminal precondition (`:589`; test `:822-835` requeues on non-terminal) | closed |
| T-57-13-SC | Tampering | package installs | accept | AR-14 | closed |

### Plan 57-14 — cheap-tier mechanics lap (evidence: `57-14-rung1-mechanics/`)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-14-01 | Tampering | shadow children leaking into production graph | mitigate | trace-only reporter naming `reporter_jobspec.go:262,514-524`; live capture `crd-state.txt` + `57-14-SUMMARY.md:111` "Trace-only invariant held" | closed |
| T-57-14-02 | Elevation of Privilege | mechanics lap accidentally promoting | mitigate | `crd-state.txt:302` `levels.plan.image` = CLI incumbent unchanged; SystemCandidate description records "no promotion is applied from it"; no PromotionRecord | closed |
| T-57-14-03 | Denial of Service | cluster OOM from concurrent heavy runs | mitigate | `RUN-INFO.md:15-17` one-cluster recipe + teardown confirmed via `kind get clusters` | closed |
| T-57-14-04 | Information Disclosure | credentials in committed evidence | mitigate | `57-14-SUMMARY.md:243-250` pre-commit grep of `manager.log`/`crd-state.txt` (key applied via dry-run pipe, never echoed); re-verified this audit: zero key-shaped matches in bundle | closed |
| T-57-14-05 | Repudiation | defect silently worked around | mitigate | `DEFECTS.md` present with per-entry root cause, fix, files modified, fixing commit | closed |
| T-57-14-SC | Tampering | package installs | accept | AR-15 | closed |

### Plan 57-15 — billable proof + operator-gated promotion (evidence: `57-15-rung1-billable-proof/`)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-15-01 | Information Disclosure | credentials in evidence bundle | mitigate | key stays at `~/.tide/anthropic.key`; audit grep of full bundle: zero key-shaped matches | closed |
| T-57-15-02 | Elevation of Privilege | promotion without explicit human decision | mitigate | `RESULT.md:83-89` verbatim OPERATOR DECISION "Approved" at the SYS-01 park; controller parks every outcome at `AwaitingApproval` (57-13) | closed |
| T-57-15-03 | Spoofing | promotion "verified" by CRD read only | mitigate | `post-promotion-dispatch.log` (Job image = promoted ref, SUCCEEDED) + `post-promotion-children/` (2 children) + `check_promotion.py` assertion (d) | closed |
| T-57-15-04 | Repudiation | rollback can't restore pre-promotion state | mitigate | `rollback.txt` + `image-after-rollback.txt` live captures; `check_promotion.py` assertion (e) strict null-vs-empty against recorded `previous_value` | closed |
| T-57-15-05 | Tampering | scope creep into remaining rungs | mitigate | `RESULT.md:77-91` explicit 57.1 handoff (phase/milestone/project rungs owed); no other rung fixture applied | closed |
| T-57-15-06 | Denial of Service | unbounded billable spend | mitigate | fixture `evalCapCents: 200` / `absoluteCapCents: 500` (in `rollback.txt` spec); `COST.md` records 29¢ actual | closed |
| T-57-15-07 | Spoofing | vacuous baseline ref | mitigate | `lap5-baseline-ref-applied.txt`: derived `tide/wt-<uid>` via `pkg/git.TaskBranchName` equals live-applied ref; neither placeholder nor `tide/run-` (57-18's `check_branches.py:111-128` pattern enforces the shape) | closed |
| T-57-15-SC | Tampering | package installs | accept | AR-16 | closed |

### Plan 57-16 — rung gate on worktree grant

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-16-01 | Elevation of Privilege | widened gate granting write to ordinary planner | mitigate | gate `Role=="executor" \|\| Rung != ""` at `pkg/dispatch/envelope.go:263`; `Rung` populated only in `rungLevel != "task" && !isReduceCR` block `task_controller.go:2474-2475`; `internal/harness/worktree_test.go:96-121` zero `addWorktreeFunc` calls for planner/Rung==""; `TestBuildPlannerEnvelope_NeverEmitsRung` `dispatch_helpers_test.go:212-238` | closed |
| T-57-16-02 | Elevation of Privilege | CRD-authorable `TaskSpec.Rung` self-grant | accept | AR-17 (enum verified: `task_types.go:410` `+kubebuilder:validation:Enum=project;milestone;phase;plan`) | closed |
| T-57-16-03 | Tampering | Go/Python `rung` key drift | mitigate | shared golden `pkg/dispatch/testdata/envelope_in_golden.json` read by `envelope_test.go:1505-1515` AND `verifier/tests/conftest.py:51` / `test_envelope.py:115-119` | closed |
| T-57-16-04 | Spoofing | reduce CR given a worktree | mitigate | `task_controller.go:2474-2475` `isReduceCR` excluded; `materialize.go:499` empties reduce rung; asserted `materialize_test.go:950-951` | closed |
| T-57-16-05 | Repudiation | 57-15 dispatching against the unfixed gap | mitigate | `57-15-PLAN.md:5` `wave: 10` + `:65-71` planning-commit amendment rationale | closed |
| T-57-16-SC | Tampering | package installs | accept | AR-18 | closed |

### Plan 57-17 — worktree cwd + commit directive

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-17-01 | Tampering | crafted `TaskUID` traversal via `cmd.Dir` | mitigate | `internal/subagent/anthropic/subagent.go:327-331` `filepath.Join(WorkspaceRoot, "worktrees", in.TaskUID)` + `os.Stat` existing-dir gate; TaskUID is K8s-assigned | closed |
| T-57-17-02 | Elevation of Privilege | widening write capability with the cwd move | mitigate | `--add-dir eventsDir` untouched (`subagent.go:305`); pinned `subagent_test.go:366,430` | closed |
| T-57-17-03 | Spoofing | prompt directive treated as enforcement | accept | AR-19 (57-18 live re-proof executed; structural half in Go; v9 moved commit to deterministic Go post-step — `prompt_templates.go:62-76`) | closed |
| T-57-17-04 | Denial of Service | executor-path regression from `cmd.Dir` | mitigate | degrade-gate on dir existence `subagent.go:320-331`; suites `./internal/subagent/... ./internal/harness/... ./cmd/claude-subagent/... ./internal/controller/...` green (`57-17-SUMMARY.md:84,126`) | closed |
| T-57-17-05 | Repudiation | template edit without version/golden/ratchet co-bump | mitigate | commit `3566fa94` co-bumps template + const + ratchet; v8 changelog `prompt_templates.go:57-61` | closed |
| T-57-17-06 | Information Disclosure | prompt block leaking credentials/remotes | mitigate | `templates/plan_planner.tmpl:135-152` references only `{{.TaskUID}}`/`{{.Branch}}` inside the `{{if .Rung}}` block | closed |
| T-57-17-SC | Tampering | package installs | accept | AR-20 | closed |

### Plan 57-18 — branch-isolation live proof (evidence: `57-18-branch-isolation-proof/`)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-18-01 | Information Disclosure | credentials in evidence bundle | mitigate | audit grep of full bundle: zero key-shaped matches; key never echoed | closed |
| T-57-18-02 | Spoofing | two branches not proven to be distinct siblings | mitigate | `sibling-uids.txt` UID map + `check_branches.py` asserts each branch UID appears in it | closed |
| T-57-18-03 | Tampering | cross-branch / run-branch stray commits | mitigate | `branches.txt` captures run-branch log alongside both sibling logs (b909e3b on run branch; 50e0715 only on s0's `tide/wt-` branch) | closed |
| T-57-18-04 | Elevation of Privilege | promotion slipping into the cheap lap | mitigate | `crd-state.txt:130-131` PromotionRecord check empty; no `tide approve --system` run | closed |
| T-57-18-05 | Denial of Service | two kind clusters OOMing the VM | mitigate | `teardown.txt`: one cluster, deleted, `kind get clusters` → "No kind clusters found" | closed |
| T-57-18-06 | Repudiation | stale image "proving" an unshipped fix | mitigate | fresh cluster per lap (`teardown.txt`) + plan-unique `:57-18` image tags (`sibling-uids.txt` overrides) + per-lap fix-liveness tracking (`RESULT.md:3-5`; laps 1-4 re-run precisely because fixes weren't live, `BLOCKER.md`) | closed |
| T-57-18-07 | Denial of Service | unbounded cheap-tier spend | mitigate | `COST.md`: $0.46 vs `absoluteCapCents: 500`; `evalCapCents: 200` unused | closed |
| T-57-18-08 | Tampering | vacuous baseline from stale run-branch fallback | mitigate | `baseline-ref.txt` deterministic `tide/wt-<uid>` derivation with real commit; `check_branches.py:111-128` refuses any non-`tide/wt-` ref; repo-wide grep: zero `status.branchName`/`status.git.branchName` instruction sites remain | closed |
| T-57-18-SC | Tampering | package installs | accept | AR-21 | closed |

### Plan 57-19 — winner-carry materialization

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-19-01 | Tampering / Elevation | winner out.json → materialization | mitigate | reporter reuses `MaterializeChildCRDs` UNCHANGED (`cmd/tide-reporter/main.go` → `internal/reporter/materialize.go:58-66,268,330-341`: allowlist, parentRef override, ownerRef, AlreadyExists idempotency); only the reporter SPAWN is new (`tidepool.go:489+`) | closed |
| T-57-19-02 | Spoofing / Elevation (D-A4) | `ensureRungWinnerCarried` gate | mitigate | `internal/controller/tidepool.go:490-492` `Rung==""` → `carryViaBranch` (no reporter, no materialization path); tests `tidepool_test.go:235-236,341-342` | closed |
| T-57-19-03 | Repudiation (false-green) | winner-integration path | mitigate | rung winner excluded from `--integrate-task-branches` (`internal/controller/git_writer.go:115-121`); zero-children reporter hard-fails `exitInvariant` via `RequireChildren` (`cmd/tide-reporter/main.go:182,194`) → reduce Failed `ReasonWinnerCarriedNothing` (`tidepool.go:398-427`) | closed |
| T-57-19-04 | Repudiation / DoS | judge settlement re-entry double-count | mitigate | `TidepoolWinnerSettledUID` per-attempt marker stamped FIRST, before roll-up (`task_controller.go:3183-3193` with ordering rationale); test `tidepool_test.go:1209` | closed |
| T-57-19-SC | Tampering | package installs | accept | AR-22 | closed |

### Plan 57-20 — emission contract + recursion fail-closed

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-20-01 | Tampering | planner system prompt | mitigate | `verifier/planner_prompt.py:24` compiled-in constant; `agent.py:166` system prompt swapped only for planner, raw promptPath text stays the user turn | closed |
| T-57-20-02 | Denial of Service | non-converging loop crash-looping | mitigate | `agent.py:173-174` `GraphRecursionError` → `__main__.py:436-446` `_fail_emission_miss` (`invalid_output`, fail-closed); test `test_planner_dispatch.py:311` | closed |
| T-57-20-03 | Elevation of Privilege | contract leaking to non-planner roles | mitigate | both injection and conversion gated `role == "planner"` (`agent.py:166,173-174`; unchanged propagation documented `:78`); non-leak test `test_agent.py:284` | closed |
| T-57-20-04 | Tampering | child-CRD schema bypass | accept | AR-23 | closed |
| T-57-20-SC | Tampering | package installs | mitigate | verified via `git show --stat` on all 57-20 commits (8513e5a4, 77b762cb, d2fb84f3, a0e1027f): zero `requirements*` touches; pins pre-existing + hash-locked (`Dockerfile:37 --require-hashes`) | closed |

### Plan 57-21 — dispatch attempt race

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-21-01 | Tampering | attempt arithmetic under requeue | mitigate | `resolveDispatchAttempt` keys in-flight attempt on optimistically-locked `Status.Attempt` (`task_controller.go:2290-2313`, called `:1103`); RED regression `task_dispatch_attempt_race_test.go:26` | closed |
| T-57-21-02 | Denial of Service | final-attempt dispatch falsely exhausted | mitigate | idempotency guard + optimistic lock on the ExceededAttempts patch (`task_controller.go:1118-1123` `MergeFromWithOptimisticLock`) | closed |
| T-57-21-03 | Elevation / budget bypass | max-attempts weakening | accept | AR-24 (pinning tests verified present: `TestPrepareDispatch_FailedPriorAttemptStillExhausts` `task_dispatch_attempt_race_test.go:341`, `TestPrepareDispatch_ExceedMaxAttempts` `task_controller_extracted_test.go:383`) | closed |

### Plan 57-22 — floor-judge child evidence + reporter name collision

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-22-01 | Info disclosure / Tampering | LLM-authored child names into judge prompt | mitigate | bounding present at the evolved (pod-side, quick task 260729-lge2) location: `verifier/shadow_evidence.py:44-134` — whole block ≤ `MAX_EVIDENCE_BLOCK_BYTES=2048`, per-spec snippets ≤ 120 chars, count is `len(children)` int (`:103`); explicitly mirrors the deleted Go `boundShadowText` shape (`:131-134`) | closed |
| T-57-22-02 | Tampering | PVC path read for sibling out.json | accept | AR-25 (UID-typed path segments verified `internal/dispatch/podjob/backend.go:100-101`) | closed |
| T-57-22-03 | Tampering / false-green | winner-carry reporter Job-name collision | mitigate | `WinnerCarryReporterJobNameFor(winnerSibling.UID)` (`tidepool.go:513-524` with DEFECT-2 rationale); `winner_carry_collision_test.go:103-106`; kind proof children land under the Plan `test/integration/kind/shadow_winner_carry_test.go:74-277` | closed |

### Plan 57-23 — reporter step-7 skip

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-57-23-01 | Tampering | pre-check skip weakening create-site guards | mitigate | skip removes only the coarse `ChildrenAlreadyMaterialized` pre-check (`cmd/tide-reporter/main.go:399-415`); all create-site guards unchanged: allowlist `materialize.go:268`, ownerRef `:330-332`, AlreadyExists idempotency `:334-341` | closed |
| T-57-23-02 | Elevation of Privilege | ordinary dispatch reaching the skip branch | mitigate | skip keys strictly on `cfg.WinnerCarry` (`main.go:407-411`); flag emitted only when `opts.WinnerCarrySiblingUID != ""` (`reporter_jobspec.go:387-393`, set solely by `ensureRungWinnerCarried`); ordinary-shape test `reporter_jobspec_test.go:146,184` + flag-off test `main_test.go:1222-1226` | closed |
| T-57-23-03 | Denial of Service | retried winner-carry re-materializing | accept | AR-26 (idempotency verified `materialize.go:334-341`) | closed |
| T-57-23-SC | Tampering | package installs | n/a | AR-27 — no installs; Go module graph unchanged | closed |

---

## Accepted Risks Log

Accepted-by: plan-time threat register (operator-approved Phase 57 plans); transcribed by this audit.

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| AR-01 | T-57-01-SC | No new Python dependency; `requirements.in`/`requirements-dev.in` untouched by 57-01. The legitimacy gate for the one new dev dep lives in plan 57-02 (verified there). | plan-time register | 2026-07-30 |
| AR-02 | T-57-03-SC | No package installs — Go-only, no `go.mod` change. | plan-time register | 2026-07-30 |
| AR-03 | T-57-04-04 | Summaries are orchestrator-assembled from CRD status fields and git refs, not pod env or secret mounts; existing redaction layer (`verifier/redact.py`, present in image) still applies on the span path. | plan-time register | 2026-07-30 |
| AR-04 | T-57-04-SC | No installs — Go templates and Go test files only. | plan-time register | 2026-07-30 |
| AR-05 | T-57-05-05 | A proxy outage degrades bash-tool network access only; LLM traffic is unaffected (credproxy, localhost) and dispatch itself still runs. HA proxy replicas are an operator concern, not a v1 requirement. | plan-time register | 2026-07-30 |
| AR-06 | T-57-06-SC | No dependency change — both new capabilities use already-pinned `langchain` and stdlib. | plan-time register | 2026-07-30 |
| AR-07 | T-57-07-04 | Structurally impossible today: a Task's reporter Job is trace-only (`tide-reporter-trace-` prefix, verified `reporter_jobspec.go:262,514-524`) and never calls `MaterializeChildCRDs`. Recorded as a verified invariant; a future materializing Task reporter must revisit. | plan-time register | 2026-07-30 |
| AR-08 | T-57-07-SC | No dependency change — Go-only. | plan-time register | 2026-07-30 |
| AR-09 | T-57-08-SC | No dependency change — the Dockerfile's `--require-hashes` install layer untouched (`Dockerfile:37`). | plan-time register | 2026-07-30 |
| AR-10 | T-57-09-SC | Chart templates only — no package installs. The proxy image's supply-chain controls are in plan 57-05's register (verified there). | plan-time register | 2026-07-30 |
| AR-11 | T-57-10-SC | No dependency change — Go and chart template only. | plan-time register | 2026-07-30 |
| AR-12 | T-57-11-SC | No dependency change — Go only. | plan-time register | 2026-07-30 |
| AR-13 | T-57-12-SC | No new dependency; golangci-lint already version-pinned and installed by the existing Makefile target. | plan-time register | 2026-07-30 |
| AR-14 | T-57-13-SC | No dependency change — Go and CRD regeneration only. | plan-time register | 2026-07-30 |
| AR-15 | T-57-14-SC | No package installs — fixture YAML and evidence capture only; images used are those built by 57-05/57-08 under their own (verified) supply-chain controls. | plan-time register | 2026-07-30 |
| AR-16 | T-57-15-SC | No installs — runs already-built, already-audited images and captures evidence. | plan-time register | 2026-07-30 |
| AR-17 | T-57-16-02 | `TaskSpec.Rung` carries a kubebuilder enum restricted to the four planner levels (verified `task_types.go:410`); RBAC on Task creation is already the trust boundary for dispatch generally; a worktree grants no credential surface — subagent pods hold no git remote creds (two-tier git model; `tide-push` owns the remote). | plan-time register | 2026-07-30 |
| AR-18 | T-57-16-SC | No installs — one Go field, one predicate, one assignment, one Python field in already-audited packages. | plan-time register | 2026-07-30 |
| AR-19 | T-57-17-03 | A template directive steers an agentic model and cannot bind it — 57-18 re-proved this live on a real cluster; the structural half (worktree existence + cwd, and the v9 deterministic Go-side commit post-step) is enforced in Go. | plan-time register | 2026-07-30 |
| AR-20 | T-57-17-SC | No installs — Go source and a compiled-in template in already-audited packages. | plan-time register | 2026-07-30 |
| AR-21 | T-57-18-SC | No installs — runs already-built, already-audited images and captures evidence. | plan-time register | 2026-07-30 |
| AR-22 | T-57-19-SC | No package-manager installs — pure Go edits + one Python reporter flag + doc/test change, zero new dependencies; `make verify-langgraph-pins` unaffected. | plan-time register | 2026-07-30 |
| AR-23 | T-57-20-04 | The model must supply required `TaskSpec` fields, but authoritative validation stays the existing `ChildCRDSpec` validator + controller-side `ChildKindAllowlist` (T-308) — unchanged; the prompt only makes valid emission likely, never trusted. | plan-time register | 2026-07-30 |
| AR-24 | T-57-21-03 | The fix must not weaken exhaustion: a genuinely-FAILED Job at `Status.Attempt` still falls through to `nextAttempt`; pinned by `TestPrepareDispatch_FailedPriorAttemptStillExhausts` + `TestPrepareDispatch_ExceedMaxAttempts` (both verified present). | plan-time register | 2026-07-30 |
| AR-25 | T-57-22-02 | `FilesystemEnvelopeReader.ReadOut` builds the path from UID-typed segments (verified `backend.go:100-101` — no user-controlled path components); a read miss fails open to count 0 — no privilege gained. | plan-time register | 2026-07-30 |
| AR-26 | T-57-23-03 | `BackoffLimit=2` retries re-Create each child; AlreadyExists is idempotent success (verified `materialize.go:334-341`), so no duplicate CRs and no etcd growth. | plan-time register | 2026-07-30 |
| AR-27 | T-57-23-SC (n/a) | No npm/pip/cargo installs; Go module graph unchanged (no new imports). Recorded for register completeness. | plan-time register | 2026-07-30 |

---

## Threat Flags (from SUMMARYs)

- `57-14-SUMMARY.md:243-250` — "None beyond the plan's own `<threat_model>`"; T-57-14-04 actively verified pre-commit (informational; maps to T-57-14-04).
- `57-22-SUMMARY.md:172-174` — "None beyond the plan's own pre-declared threat register" (informational).
- Deviations sweep across all 23 SUMMARYs found no unregistered attack surface. Notable deviations all map to registered threats: 57-07 token-kind widening → T-57-07-03; 57-12 live selector-bug fix → T-57-09-06/T-57-12-01; 57-18's v9 deterministic Go-side commit post-step (`cmd/claude-subagent`, gated on `env.IsRepoWriteCapable()`) → T-57-17-03/T-57-16-01 (non-regression pinned at `cmd/claude-subagent/commit_test.go:238`).

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-07-30 | 138 | 138 | 0 | gsd-security-auditor (Claude) |

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer — 111 mitigate, 26 accept, 1 n/a)
- [x] Accepted risks documented in Accepted Risks Log (27 entries)
- [x] `threats_open: 0` confirmed
- [x] `status: verified` set in frontmatter

**Approval:** verified 2026-07-30
