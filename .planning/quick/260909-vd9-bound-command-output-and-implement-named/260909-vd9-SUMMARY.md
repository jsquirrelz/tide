---
status: complete
---

# Bounded commands and named inference endpoints

Implemented F-20 and the named endpoint contract through configuration, production dispatch, credentials, SDK construction, usage and capacity. Deterministic planner/executor/verifier Jobs passed in isolated Kind, including persisted artifacts. Actual OpenRouter/provider qualification and infrastructure economics remain separate gates.

## Changes

- Command tools share a 1 MiB combined stdout/stderr byte bound. Overflow kills the sandbox and returns 125 with explicit incomplete-output evidence; timeout returns 124. Both pipes are consumed concurrently, deadlines are monotonic, process groups are killed and reaped without an unbounded drain. Mandatory Bubblewrap isolation and protected Git/evidence paths remain intact.
- `TIDE_INFERENCE_ENDPOINTS` is an operator-owned startup registry. Project global/level endpoint references and a verifier endpoint reference resolve an immutable profile/digest. Protocol, URL, model/revision, namespace grants, selected key/CA, usage and capacity stay together; invalid references and incompatible explicit overrides fail closed.
- All production Job builders use the checked boundary. Named sidecars receive only the selected key and signing key, enforce the precise route/model/provider pin, reject redirects and allow one inference request in flight. The SDK uses only loopback TLS, disables retries and never consults public base-URL fallback for a named profile.
- One active leader shares uncached, serialized Job admission. Nonterminal Jobs provide durable capacity reservations across controller restarts. Positive budget estimates remain independent of token pricing. Unknown/missing receipts retain a positive unsettled debit and provenance; panel status persistence preserves metadata.
- Corrected two confirmed defects: cached SDK input was double-priced, and repair dispatch could publish Running before a rejected Job Create. Repair retries now reuse N+1 after a post-Create status conflict.
- Added an anonymous, zero-cost fixture generator and read-only artifact checker under `hack/probe-inference/`. Configuration, reproduction steps and limitations are documented in `docs/inference-endpoints.md`; findings F-20–F-23 distinguish fixes from production constraints.

## Verification

- F-20 red regression returned success after 2 MiB of command output before the fix. Real subprocess regressions and the built-image Linux sandbox probe pass, including stdout/stderr floods, binary decoding, timeout and delayed-child cleanup after overflow. The image probe also retained normal writes, trusted commit and staged Go gates.
- `make test-langgraph-verifier`: 481 passed in 17.50s. Installed SDK + actual role graphs cover tools/result IDs, planner child emission, executor commit, verifier structured verdict, complete/missing usage and 401/429/500 without hidden retries.
- Cached-input red regression returned 1,050 cents instead of 550; the corrected regression passes while preserving normalized token totals.
- Go regressions cover strict profile parsing, a Go-emitted Python digest fixture, namespace/model precedence, per-role Job credentials, TLS path/model/redirect denial, OpenRouter provider pinning, concurrent admission, restart, Project budget headroom, lost runtime receipts, panel provenance and both repair failure windows.
- `make test`: exit 0, including controller envtest (78.050s), all Go packages, schema checks and architecture analyzers. Final resolver/repair targeted regressions also pass.
- Targeted race detection passed for `pkg/dispatch`, `internal/credproxy` and `internal/dispatch/podjob` endpoint tests. Required lint reports zero issues. CRD/DeepCopy/chart generation and Helm lint pass; generated sources were not hand-edited and chart values were not changed.
- Final local runtime image: `sha256:e416a7b709eba4cdea8fb819243fbc4e01f1cd5827ada72bfb2d65b115dc0b2d`. Credential proxy image: `sha256:83e1475162fef8b6e50ff9633ab99121b30d06d6efa2b912203e5b434de15d0b`.
- Final Kind Kubernetes 1.33.7 fixture: all three production-built role Jobs succeeded through the real native TLS sidecar. Six fake-upstream requests total; every role reports 16 input and 4 output tokens and endpoint digest `1b7474d6cd053d602cd7d3a7e24118e0ce480bfdfb6cd1a73aecc754356e4674`. The read-only checker verified the planner child/planning artifact, executor Git SHA and declared file, and verifier APPROVED after its command gate. The cluster was removed.

## Limits and next work

This fixture exercises actual runtime Jobs but does not install the manager in-cluster. Resolver/admission are separately tested in Go. Prior Cilium/Squid TLS allow/deny evidence is unchanged; the new role fixture uses ordinary Kind networking. Model quality, provider-specific streamed usage/errors, remote revision fidelity, measured throughput/queue/OOM behavior, billing reconciliation and infrastructure idle costs still need qualification.

Capacity belongs to one leader-elected installation and stable alias. Shared hardware behind multiple aliases/installations needs serving-side quotas. Admission scans retained Jobs; large-inventory control-plane load is unmeasured. Reservations are estimates with settlement lag, not a transactional hard spending ceiling. The unknown-cost counter counts usage rollups; panel aggregation is one rollup. No automatic settlement repair or infrastructure cost collector is implemented.

Next: evaluate agentgateway as the adopted shared gateway, implement TIDE Jobs as clients of third-party MCP servers (M0–M1), then independent scoped memory with provenance, acceptance, expiration and deletion (M2). Complete M3 and live inference/workload evidence before deployment. Do not build a TIDE MCP server. No paid calls without explicit authorization/credentials; no cloud/account access or resources. Keep deployment configuration and all private environment information outside this public repository.

## Commits

- `8fa697fe`: bounded command capture, regressions, Linux probe and F-20 documentation.
- `8cb1d882`: corrected cached-input accounting and regression.
- `2261352b`: named endpoint API/configuration, checked dispatch, proxy/SDK/accounting/capacity, repair ordering, generated artifacts, fixtures and documentation.

Added-line/new-file privacy scan, whitespace checks, Helm lint/render and the commit-time chart reproducibility hook passed. All test clusters created in this task were removed. No cloud/account access, billable requests, pushes or private environment references were used; user-owned untracked browser files were untouched.
