"""Deterministic, non-agentic pod-side shadow-pair evidence pre-step.

Quick task 260729-lge2: this module is NOT a LangChain tool (no `tool`
decorator from langchain_core.tools) and MUST NEVER become one — mirrors
commit.py's discipline exactly. The model never triggers this step and
never influences its output; __main__.main() calls
`substitute_shadow_evidence` deterministically, once, immediately after
prompt resolution and BEFORE the agent loop starts.

Root-fixes the LIVE-CONFIRMED Phase 57 defect: the shadow-pair floor
evaluator's child evidence was gathered by the MANAGER reading a sibling's
out.json cross-namespace (internal/systemloop/experiment_controller.go's
now-deleted siblingEnvelopeChildEvidence, via a Deps.SiblingOut
FilesystemEnvelopeReader mounted at /workspaces in the manager pod) — the
manager mounts the tide-system namespace's tide-projects PVC, but each
sibling's out.json lives on its OWN project-namespace PVC, so that read
always hit a nonexistent path in a real multi-namespace deployment and
silently scored every candidate 0/0. This module moves the read INTO the
evaluator pod instead: the pod already mounts the sibling's own
project-namespace PVC read-write at /workspace/envelopes/<uid> (Phase 51
TASK-04's ReadOnly verifier variant), so this is a same-namespace,
same-mount read.
"""

from __future__ import annotations

import json
import os
from typing import Any

# Byte-match Task 1's Go literals (internal/dispatch/podjob/jobspec.go) —
# the env vars BuildJobSpec conditionally stamps on the subagent container
# when a shadow-pair dispatch sets BuildOptions.ShadowCandidateUID/
# ShadowReferenceUID.
ENV_CANDIDATE_UID = "TIDE_SHADOW_CANDIDATE_UID"
ENV_REFERENCE_UID = "TIDE_SHADOW_REFERENCE_UID"

# Byte-match the substitution tokens system_shadow.tmpl renders in place of
# the deleted Child count/Children lines.
CANDIDATE_TOKEN = "__CANDIDATE_CHILD_EVIDENCE__"
REFERENCE_TOKEN = "__REFERENCE_CHILD_EVIDENCE__"

# Parity with the deleted Go maxShadowChildSummaryBytes
# (internal/systemloop/experiment_controller.go) — bounds the WHOLE
# substituted block before it is interpolated into the judge's prompt
# (T-lge2-01).
MAX_EVIDENCE_BLOCK_BYTES = 2048

# Bounds each per-child spec snippet independently of the overall block cap
# — keeps one outsized child's spec from crowding out every other child's
# name before the overall MAX_EVIDENCE_BLOCK_BYTES truncation ever kicks in.
_SPEC_SNIPPET_MAX_CHARS = 120

_TRUNCATION_MARKER = "…(truncated)"


def substitute_shadow_evidence(prompt: str, workspace_root: str) -> str:
    """Substitute CANDIDATE_TOKEN/REFERENCE_TOKEN in prompt with each
    sibling's real child evidence, read from
    <workspace_root>/envelopes/<uid>/out.json.

    Returns prompt UNCHANGED, byte-for-byte, when NEITHER
    TIDE_SHADOW_CANDIDATE_UID nor TIDE_SHADOW_REFERENCE_UID is set — the
    no-op path every non-shadow dispatch takes (plain SYS-01
    candidate-vs-baseline, every planner/executor/task-verifier envelope),
    since none of those prompts carry either token at all.

    In practice the manager sets both env vars together or neither
    (deriveShadowFloorContext always resolves two sibling UIDs in the same
    reconcile). This function still substitutes each token independently
    so a hypothetical one-set/one-absent envelope degrades gracefully: the
    token for an unset env var is left untouched rather than substituted
    with a fabricated block.
    """
    candidate_uid = os.environ.get(ENV_CANDIDATE_UID, "")
    reference_uid = os.environ.get(ENV_REFERENCE_UID, "")
    if not candidate_uid and not reference_uid:
        return prompt

    out = prompt
    if candidate_uid:
        out = out.replace(CANDIDATE_TOKEN, _read_child_evidence(workspace_root, candidate_uid))
    if reference_uid:
        out = out.replace(REFERENCE_TOKEN, _read_child_evidence(workspace_root, reference_uid))
    return out


def _read_child_evidence(workspace_root: str, sibling_uid: str) -> str:
    """Read sibling_uid's out.json and build its evidence block, or a
    fail-visible "envelope unreadable" block on any read/parse failure.

    Never raises: a sibling that crashed before writing out.json (or wrote
    a malformed one) must still produce a judgeable prompt, not crash the
    evaluator's own dispatch. A genuinely-empty childCRDs list (the sibling
    completed and emitted nothing) is NOT an error — it renders a real,
    visible "Child count: 0", distinct from the unreadable case.
    """
    out_path = os.path.join(workspace_root, "envelopes", sibling_uid, "out.json")
    try:
        with open(out_path, encoding="utf-8") as f:
            doc = json.load(f)
        children = doc.get("childCRDs") or []
        lines = [f"Child count: {len(children)}"]
        if children:
            lines.append("  Children:")
            for child in children:
                kind = child["kind"]
                name = child["name"]
                snippet = _bounded_spec_snippet(child.get("spec"))
                lines.append(f"    - {kind}/{name}: {snippet}")
        block = "\n".join(lines)
    except (FileNotFoundError, OSError, json.JSONDecodeError, KeyError, TypeError) as exc:
        block = f"Child count: unavailable — envelope unreadable: {exc}"
    return _bound_text(block, MAX_EVIDENCE_BLOCK_BYTES)


def _bounded_spec_snippet(spec: Any) -> str:
    """Compact JSON rendering of a child's spec, truncated independently of
    the overall block bound. Never raises — an unrenderable spec (e.g. a
    value json.dumps can't serialize) yields a fixed placeholder rather
    than promoting to the fail-visible "envelope unreadable" path; only the
    out.json READ itself (and each child's kind/name presence) is
    fail-visible."""
    try:
        text = json.dumps(spec, sort_keys=True, separators=(",", ":"))
    except (TypeError, ValueError):
        return "(unrenderable spec)"
    return _bound_text(text, _SPEC_SNIPPET_MAX_CHARS)


def _bound_text(s: str, max_bytes: int) -> str:
    """Truncate s to at most max_bytes (UTF-8 encoded length TOTAL,
    including the appended truncation marker), mirroring the deleted Go
    boundShadowText's shape (internal/systemloop/experiment_controller.go).
    The marker's own bytes are reserved out of the budget so the returned
    string never exceeds max_bytes."""
    encoded = s.encode("utf-8")
    if len(encoded) <= max_bytes:
        return s
    marker_bytes = _TRUNCATION_MARKER.encode("utf-8")
    budget = max(0, max_bytes - len(marker_bytes))
    return encoded[:budget].decode("utf-8", errors="ignore") + _TRUNCATION_MARKER
