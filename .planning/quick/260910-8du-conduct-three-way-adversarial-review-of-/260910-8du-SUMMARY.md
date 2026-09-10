---
status: complete
production_gate: BLOCKED
date: 2026-09-10
baseline: f6ae6316
commit: a9438606
scope: three-way adversarial design review and proposal revision
---

# Adversarial review complete

Three independent read-only reviewers challenged security, distributed consistency, and architecture/operations. Cross-examination retained the narrow ExtMCP adapter and trusted finite ledger, clarified forwarding/recovery guarantees, and withdrew the claim that PostgreSQL is the smallest suitable store. The [consolidated review](../../../docs/mcp-enforcement-review.md) records initial and reconciled verdicts, evidence, corrections and withdrawn objections.

## Delivered

- Revised forwarding contract: enforcement last among semantic processors; no later semantic mutation, retries or hedging; separate upstream header allowlist with captured-request evidence required.
- Explicit catalog/backend trust boundary and client/gateway limit ownership. A schema cannot attest read-only behavior; policy-check concurrency cannot bound running upstream work.
- Preserved fresh admission candidates and fixed absolute expiry. Mandatory persistent pre-Job reservations and permanent tombstones were withdrawn after checking the actual admission path.
- Recovery covers registration, signing, forwarding and stale authority. Expiry/revocation prevent new admissions; already admitted calls may forward later. The acceptance bound is total forwards within the registered budget and no forwards attributable to denied checks.
- PostgreSQL remains viable. One bounded Kubernetes conditional-update comparison and useful-server compatibility assessment precede infrastructure commitment; select one store, not a multi-backend framework.
- Findings F-42–F-46, active design/client documentation and STATE now reflect these conclusions.

## Verification and limits

All three reviewers checked the revised documents and confirmed their accepted concerns were represented. The security reviewer found a final wording conflict about calls after exhaustion; corrected it to count admitted forwards rather than promise a temporal cutoff. Reviewers were separate agents using the same model provider, not a cross-provider panel.

Source references, local Markdown links, added-text privacy patterns and diff whitespace were checked. No production source, dependency or generated artifact changed; application suites and previous runtime experiments were not rerun. Earlier 27 component observations and 15 SQL checks remain bounded historical evidence, not production approval. See [verification](260910-8du-VERIFICATION.md).

No services, clusters, cloud/account operations or paid calls occurred. User-owned `.playwright-mcp/` was untouched. No private deployment context was recorded.

## Next

Qualify final-check ordering, upstream headers and resource protections; assess and locally replay one useful read-only server's protocol/schema/results; compare the two ledger candidates at a declared workload ceiling. Then implement trusted registration and the bounded adapter and prove the actual gateway/manager/Job path. M0–M3 and deployment remain open; memory retains its independent lifecycle.
