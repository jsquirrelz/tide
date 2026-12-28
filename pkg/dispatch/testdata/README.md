# pkg/dispatch/testdata — cross-language wire-parity goldens

These fixtures pin the Go↔Python wire contract: each is Go-emitted ONCE and
read by BOTH `go test` and the LangGraph image's pytest suite
(`cmd/tide-langgraph-verifier/verifier/tests/`), so the two sides can never
drift via independently-typed literals (the repo's one-golden convention).

- `envelope_in_golden.json` — EnvelopeIn field parity (controller → subagent).
- `envelope_out_golden.json` — EnvelopeOut **field parity ONLY**. This is a
  read-only parity fixture, NOT a completeness fixture (IN-03, Phase 63 code
  review): it carries `exitCode: 1` with one `childCRDs` entry and
  deliberately NO `childCount` key. Because `exitCode != 0`,
  `IsEnvelopeComplete` short-circuits before the
  `len(ChildCRDs) == ChildCount` check, so the missing field is inert HERE —
  but a real producer document is different: the Python writer
  (`write_envelope_out`) always emits `childCount` alongside `childCRDs`.
  Do NOT extend this fixture to test round-trip completeness; add a distinct
  complete-envelope golden (exitCode 0, childCount present) instead.
- `execution_report_golden.json` — `EnvelopeOut.execution` with every field, every
  `endedBy` value, and the name of an attempt's checkpoint reference.
- `gate_decision_golden.json` — verifier GateDecision verdict parity.
- `message_redaction_golden.json` — redaction-boundary parity.
- `stage_check_evidence_golden.json` — what a check records for each requirement
  (`requirements` of a Task's or a Stage's check). The worker's test builds the same records.
- `stage_replacement_anchor_cases.json` — the decisions of Go's
  `replacementAnchor` (integrated base or retained rescope proposal) over the
  outcome subject repository; the outcome worker must decide each case alike.
  Regenerate with `TIDE_UPDATE_REPLACEMENT_ANCHOR_GOLDEN=1`.
