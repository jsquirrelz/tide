# Phase 54: Runtime Selection Foundation + Observability Gap Closure - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-07-21
**Phase:** 54-Runtime Selection Foundation + Observability Gap Closure
**Areas discussed:** Vendor config surface + image coupling, Unsupported-vendor fail-fast shape, Verifier-tier routing through ResolveProvider, Native-span content posture + export wiring

---

## Vendor config surface + image coupling

| Option | Description | Selected |
|--------|-------------|----------|
| Full mirror of Model | Vendor on LevelConfig + SubagentConfig + chart per-level defaults; compiled fallback "anthropic" | ✓ |
| Per-level CRD + chart only | No project-wide Spec.Subagent.Vendor | |
| Chart-only this phase | No CRD schema change | |

**User's choice:** Full mirror of Model.

| Option | Description | Selected |
|--------|-------------|----------|
| Vendor→image map is the default tier | Chart per-vendor image registry; picking a vendor gets the right image | |
| Independent knobs + resolution-time validation | Separate chains + consistency check | |
| Sentinel-only (status quo coupling) | Image's compiled-in sentinel stays the only mismatch guard | |

**User's choice:** *(freeform)* "There should only be one generic image and vendor/model are passed as arguments for LangGraph to initialize/setup." — dissolved the vendor→image-map framing entirely.

| Option | Description | Selected |
|--------|-------------|----------|
| Split Runtime from Vendor now | New Runtime field (cli \| langgraph) selects image; Vendor = LLM provider args | |
| Keep one Vendor field, treat langgraph as pseudo-vendor | Status-quo semantics until Phase 65 | |
| You decide | | |

**User's choice:** *(freeform)* "No. Vendors are entities like Anthropic, OpenAI, Amazon, Google, X, etc. LangGraph is a framework, not a pseudo-vendor."
**Notes:** Plain-text follow-up resolved the mechanism: "The image is the framework choice. We will have only one image, but we can keep it as a config if users want to build their own images (we should add documentation around what a custom image should read/write eventually)." → D-03/D-04; custom-image contract docs captured as deferred idea.

---

## Unsupported-vendor fail-fast shape

| Option | Description | Selected |
|--------|-------------|----------|
| Every tier that sees the value | CEL enum at admission + manager-startup exit on chart defaults + compiled enabled-registry at resolution | ✓ |
| Registry-only, no CEL enum | Single source of truth, typos surface at resolution | |
| CEL enum broad, registry narrow | Middle ground | |

**User's choice:** Every tier that sees the value.

| Option | Description | Selected |
|--------|-------------|----------|
| Park + explicit condition | No Job; config-error condition (UnsupportedVendor) + event; re-resolves on edit | ✓ |
| Mark the level Failed | Sticky hard failure | |
| Match existing missing-model/image surfacing | Inherit current visibility level | |

**User's choice:** Park + explicit condition.

---

## Verifier-tier routing through ResolveProvider

**Detour:** User asked "Explain the difference between the single image and the verifier," then directed a review of Anthropic Managed Agents docs (vaults, environments, agents, sessions; declaring package managers and network access — "enterprise and production critical"). Key findings mapped to TIDE: agent/environment/session/vault plane separation; one sandbox image with role-as-config (per-tool enablement, permission policies, RO mounts); declarative deny-by-default networking (`allowed_hosts`, `allow_package_managers`); vault secrets substituted at egress (validates credproxy design); versioned immutable agent configs with pin/rollback (SYS-01/MIG-04 prior art).

| Option | Description | Selected |
|--------|-------------|----------|
| One generic image, role as config | CMA pattern; Phase 58 supersedes separate verifier image; instrumentation as shared module | ✓ |
| Two role images, shared base + pin set | Verifier structurally lacks write tooling (stronger anti-gaming) | |
| Defer the call to Phase 58 planning | Record both + keep pattern image-agnostic | |

**User's choice:** One generic image, role as config.
**Notes:** User originally leaned one-image, credited the audit/least-privilege counterargument, and settled on one-image after the CMA review showed least privilege enforced by pod/config layers.

| Option | Description | Selected |
|--------|-------------|----------|
| Same per-level vendor chain as authoring | One vendor axis per level for both tiers | |
| Separate verify-tier vendor knob | Verify tier owns its vendor; cross-provider verification independence | ✓ |
| You decide | | |

**User's choice:** Separate verify-tier vendor knob.

---

## Native-span content posture + export wiring

| Option | Description | Selected |
|--------|-------------|----------|
| Full parity: Python redaction + size guards | redact-before-truncate + D-O5 caps as a span processor; Go↔Python shared golden fixture | ✓ |
| Hide message content on native spans | OPENINFERENCE_HIDE_* — structural spans only | |
| Staged: hide now, parity when authoring image lands | Phase 58 ships the parity processor | |

**User's choice:** Full parity: Python redaction + size guards.

---

## Claude's Discretion

- Exact CEL enum membership (broad enough that Phase 65 enabling openai needs no schema bump)
- Enabled-vendor registry location; image→framework derivation mechanism (default-safe)
- Verify-tier vendor precedence details; CRD field vs chart-only this phase
- Double-emission guard reuse (ADAPT-01); shared-instrumentation module layout

## Deferred Ideas

- Custom-image contract documentation (what a custom subagent image must read/write)
- CMA-style declarative environment config: per-dispatch-class egress policy + package-manager enablement (Phase 58 arc; enterprise/production-critical)
- Default MCP servers for tool calls (github.com/modelcontextprotocol/servers) + configurable custom servers, Managed-Agents-style declaration (Phase 58+ arc)
- Reviewed, not folded: CACHE-F1 direct-SDK caching; GPG signed-commits — both explicitly deferred in REQUIREMENTS.md Future Requirements
