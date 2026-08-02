"""Deterministic, non-agentic pod-side generate-and-filter evidence pre-step.

Phase 59 FAN-04 (D-05): mirrors shadow_evidence.py's proven pod-side
substitution pattern for a SINGLE filter-verifier candidate — the K=1
per-candidate judge dispatched at a generate-and-filter planner seam reads
the ONE candidate it is judging from its own mounted project-namespace PVC
(the pod already mounts it read-write at /workspace/envelopes/<uid>, Phase
51 TASK-04's ReadOnly verifier variant), never a manager-side cross-namespace
read (the deleted Deps.SiblingOut path RESEARCH.md Pitfall 1 warns against).

Unlike shadow_evidence.py this module carries NO reference leg:
generate-filter judges one candidate blind against the seam's own spec, not
against a baseline sibling — so this is a standalone module, not an import
of shadow_evidence's candidate/reference pairing.

This module is NOT a LangChain tool (no `tool` decorator from
langchain_core.tools) and MUST NEVER become one — mirrors shadow_evidence.py
and commit.py's discipline exactly. The model never triggers this step and
never influences its output; __main__.main() calls
`substitute_filter_evidence` deterministically, once, immediately after
prompt resolution and BEFORE the agent loop starts.
"""

from __future__ import annotations

import json
import os
from typing import Any

# Byte-match Task 1's Go literal (internal/dispatch/podjob/jobspec.go) — the
# env var BuildJobSpec conditionally stamps on the subagent container when a
# generate-and-filter dispatch sets BuildOptions.FilterCandidateUID.
ENV_CANDIDATE_UID = "TIDE_FILTER_CANDIDATE_UID"

# Byte-match the substitution token system_filter.tmpl renders in place of
# the single evidence line (Task 3).
CANDIDATE_TOKEN = "__CANDIDATE_CHILD_EVIDENCE__"

# Parity with shadow_evidence.MAX_EVIDENCE_BLOCK_BYTES — bounds the WHOLE
# substituted block before it is interpolated into the judge's prompt
# (mirrors T-lge2-01's tampering mitigation for this single-candidate seam).
MAX_EVIDENCE_BLOCK_BYTES = 2048

# Bounds each per-child spec snippet independently of the overall block cap
# — keeps one outsized child's spec from crowding out every other child's
# name before the overall MAX_EVIDENCE_BLOCK_BYTES truncation ever kicks in.
_SPEC_SNIPPET_MAX_CHARS = 120

_TRUNCATION_MARKER = "…(truncated)"


def substitute_filter_evidence(prompt: str, workspace_root: str) -> str:
    """Substitute CANDIDATE_TOKEN in prompt with the ONE filter candidate's
    real child evidence, read from
    <workspace_root>/envelopes/<uid>/out.json.

    Returns prompt UNCHANGED, byte-for-byte, when TIDE_FILTER_CANDIDATE_UID
    is unset — the no-op path every non-filter dispatch takes (plain
    verifier/shadow/planner/executor prompts never carry this token at
    all).
    """
    candidate_uid = os.environ.get(ENV_CANDIDATE_UID, "")
    if not candidate_uid:
        return prompt
    return prompt.replace(CANDIDATE_TOKEN, _read_child_evidence(workspace_root, candidate_uid))


def _read_child_evidence(workspace_root: str, candidate_uid: str) -> str:
    """Read candidate_uid's out.json and build its evidence block, or a
    fail-visible "envelope unreadable" block on any read/parse failure.

    Never raises: a candidate that crashed before writing out.json (or wrote
    a malformed one) must still produce a judgeable prompt, not crash the
    filter-verifier's own dispatch. A genuinely-empty childCRDs list (the
    candidate completed and emitted nothing) is NOT an error — it renders a
    real, visible "Child count: 0", distinct from the unreadable case. Never
    reads any UID other than the one passed in — this function has no
    sibling-pairing concept at all.
    """
    out_path = os.path.join(workspace_root, "envelopes", candidate_uid, "out.json")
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
    including the appended truncation marker), mirroring
    shadow_evidence._bound_text's shape. The marker's own bytes are
    reserved out of the budget so the returned string never exceeds
    max_bytes."""
    encoded = s.encode("utf-8")
    if len(encoded) <= max_bytes:
        return s
    marker_bytes = _TRUNCATION_MARKER.encode("utf-8")
    budget = max(0, max_bytes - len(marker_bytes))
    return encoded[:budget].decode("utf-8", errors="ignore") + _TRUNCATION_MARKER
