# Plan 57.1-08 — project-rung billable proof — RESULT

## Task 1 — BLOCKED (external account billing gate, not a floor rejection)

**Task 1 did not complete.** The billable project-rung shadow-pair was dispatched on a
fresh kind cluster, fully mirroring plan 57.1-06/57-15's proven mechanics (all four
code-bearing images rebuilt from current HEAD and confirmed byte-identical to plan
57.1-07's own last build — zero code drift), but **both siblings failed immediately at
the Anthropic API's own account-billing boundary**, before either could author or emit
anything:

- **s0 (CLI reference)**, task-uid `ac8c4e3e-39e2-494a-bbab-1728ea6b8e87`: failed after
  ~12s, `exitCode 1`, **zero token usage** (`inputTokens:0, outputTokens:0,
  estimatedCostCents:0`), `terminalReason: "tool_failure"`.
- **s1 (LangGraph candidate)**, task-uid `1dcf7b88-6d73-4800-b32a-db74f80fe903`: failed
  after ~22s with an explicit, authoritative error from the live Anthropic API itself:

  > `Error code: 400 - {'type': 'error', 'error': {'type': 'invalid_request_error',
  > 'message': 'Your credit balance is too low to access the Anthropic API. Please go
  > to Plans & Billing to upgrade or purchase credits.'}, 'request_id':
  > 'req_011Cdb8AwkCAMoMzrbbmLGdw'}`

This is a genuine, distinct-`request_id` 400 response from `api.anthropic.com`, not a
malformed-key or local/config symptom — a bad or malformed key returns `401
authentication_error`, not this. **The credential is valid; the account backing
`~/.tide/anthropic.key` has insufficient credit balance to serve any request.** s0's
own failure (dispatched at the identical instant against the identical provider
secret, also zero tokens) is the same root cause — the `claude` CLI wrapper simply
does not surface the underlying HTTP error text into its own `reason` field the way
the LangGraph image's Python client does.

**This is not a code defect, not a fixture defect, and not a floor-evaluator finding.**
Per this project's own precedent (`Provider billing-400 halts the entire project` —
PROJECT.md Key Decisions, validated v1.0.1 Phase 13) and CLAUDE.md's Observe First
discipline, a 400 credit-balance response is an external account-state blocker,
structurally the same class this repository already has a dedicated `BillingHalt`
condition for — except here it fired before the Project's own budget rollup could even
register a reservation (`Project.Status.Budget` carries no `costSpentCents` field at
all; **$0.00 real spend incurred**).

Per this project's Rule-3 auto-fix boundary (package-manager installs are explicitly
excluded from auto-fix, and by direct analogy so is a third-party account's credit
balance — no amount of retrying, image rebuilding, or fixture editing changes it), this
executor did **not** attempt a workaround, did **not** substitute a different key or
provider, and did **not** proceed to `system-experiment.yaml` — D-02's baseline
resolution requires a real committed CLI-sibling branch, which does not exist here (s0
never got far enough to write anything). No floor verdict was produced; no
`SystemExperiment` was ever applied.

Full transcript: `run.log` / `run.clean.log`. Raw evidence: `BLOCKER-task-{s0,s1,reduce}.yaml`,
`BLOCKER-pod-{s0,s1}-describe.txt` (redacted — see below), `BLOCKER-pod-{s0,s1}-credproxy.log`,
`BLOCKER-project-state.yaml`.

### Evidence-bundle secret scrub

`kubectl describe pod` initially printed the LITERAL ephemeral credproxy-minted
per-task token under the `ANTHROPIC_API_KEY`/`ANTHROPIC_AUTH_TOKEN` env lines (set via
a direct `value:`, not a `secretKeyRef`, so `describe` renders it — this is a
short-lived, pod-scoped proxy token the subagent uses to reach the LOCAL credproxy
sidecar over `127.0.0.1:8443`; credproxy itself holds and injects the real upstream key
when forwarding to `api.anthropic.com`, so this is not the real
`~/.tide/anthropic.key` value, but it is still credential-shaped). Caught by this
plan's own secret-scan discipline before commit and redacted in place to
`<redacted-ephemeral-credproxy-token>` in both `BLOCKER-pod-{s0,s1}-describe.txt`.
Whole-bundle scan after redaction: `grep -rciE "sk-ant|api[_-]?key|BEGIN [A-Z ]*PRIVATE KEY"`
returns 0 matches for `sk-ant`/`BEGIN PRIVATE KEY`; the only remaining `api[_-]?key`
matches are the bare literal env-var NAME `ANTHROPIC_API_KEY`, never a value — the same
accepted precedent as every prior rung's bundle.

### Cluster teardown

`kind delete cluster --name tide-test` — recorded in `run.log`. No heavy-run resource
was left idle on the constrained-VM host while this is an external, unbounded-duration
blocker outside this executor's control. Re-running Task 1 after the blocker clears
requires only a fresh cluster stand-up (the documented recipe) — no code or fixture
change.

## Required human action

**Add credit to the Anthropic account backing `~/.tide/anthropic.key`:**
https://console.anthropic.com/settings/billing

Once resolved, re-run this plan's Task 1 (a fresh kind cluster; the committed fixture
and rebuilt images need no changes — image digests were confirmed byte-identical to
the last known-good zero-drift build before this attempt). Task 2 (the SYS-01 operator
approval checkpoint) and Task 3 (promotion + rollback + all-four-rungs confirmation)
have not run and cannot run until a floor verdict exists.

## Task 2 / Task 3 — NOT REACHED

No floor evidence exists to present for operator review. Per this plan's own explicit
instruction — "Do NOT self-approve the promotion under any circumstances" — and the
checkpoint protocol's authentication-gate handling, this is being returned as a
`human-action` blocker, not a floor rejection and not a `stays CLI` outcome (that
phrase does not apply: the floor was never evaluated). No CRD was patched, no
promotion was applied, and no operator decision has been solicited yet because there
is nothing substantive to decide on until real evidence exists.
