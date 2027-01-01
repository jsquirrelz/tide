# Recovering a stopped Task

Start with `tide diagnose PROJECT -n NAMESPACE` and
`tide attempts PROJECT -n NAMESPACE -o json`. Confirm the Project UID, owning
Stage, current plan digest and the last executor and verifier receipts. The
dispatch counter includes transport attempts. It cannot tell you how many
additional attempts the current time, work or cost limits allow.

| Observation | Next action |
| --- | --- |
| Culled, superseded or accepted | Keep the history. Follow the current approved lineage. |
| Unknown activation, missing output or unsettled work | Inspect the original Job and restore its evidence. Wait for accounting and hold resolution. |
| Repairable change with allowance remaining | Let ordinary repair continue on its candidate or verified checkpoint. |
| TaskRepairStalled or exhausted work | Inspect both attempts. Preview a reviewed replacement with an explicit draft if the base and paths still match. |
| Ambiguous or missing requirement | Ask its owner to state the expected value in the replacement. |
| Disputed first BLOCKED check | A reviewer can collect independent evidence and request a single new verdict on the exact checked commit. |
| Supplied Stage plan needs repair | Prepare a reviewed replacement of the owning Stage. |
| Accepted work needs correction | Plan a new corrective change against the accepted history. |

## Before a replacement

Use the [CLI procedure](cli.md#reusing-work-in-a-reviewed-replacement).
Check the preview for consumers of the outgoing revision and pin the intended
replacement for each affected dependency. Preserve required checks or explicitly
document each reviewed retirement. An earlier Task is eligible even after a
rename. Its settlement is a source of file contents only. Never move an
acceptance ref, publish the draft or count a prior check on another subject.

## Independent evidence

Follow [the reviewer procedure](../hack/required-checks/README.md). Use a
reviewer-controlled repository and test directory with protected write access.
The collector can run unattended for a reviewed owner and subject. A review
request is a separate, explicit decision to spend an available verifier attempt.
The original outcome and charge survive. A pass only supplies evidence for
independent verification. Normal admission and acceptance still apply.

## Release and rollback

Deploy the matching tide-push and manager together. Update the dashboard and
CLI for the new attempt fields and preview behavior. No CRD migration is
required. Inventory in-flight work, receipt references, charges and current
image digests first. Compare these again after the rollout.

To disable new recovery actions, stop supplying draft selections and review
requests. Do not remove retained references. Drain any started verification
and settle its charges before replacing a controller. Older readers cannot
decode Task input v7 or check input v5. After these inputs exist, keep a
compatible reader and roll forward with a correction. Restore previous pinned
images and CLI only when no newer retained inputs depend on them.

## Qualification

Exercise stale and changed inputs, lost responses and restarted checkout,
concurrent sibling integration, exact receipt reuse and missing evidence.
Reject any stale approval, lost accepted work or duplicate charge. For an
operator-time comparison, measure active intervention separately from queued
and unattended time across ten matched trials. Record all approvals and
manual file transfers and compare the medians. Synthetic regression tests
alone do not establish a time reduction.

## Finished workers

[Archive and compact finished workers](worker-retention.md) after their
outcomes and charges are durable. Keep the original Jobs for replay.
