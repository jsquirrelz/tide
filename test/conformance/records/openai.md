# Conformance record: openai

Plan 63-10. The live three-leg conformance suite run against OpenAI, through
the SAME driver/fixture plan 63-14 proved out for anthropic
(`hack/scripts/conformance-provider.sh`, `test/integration/kind/testdata/
conformance-fixture/`), unmodified.

## Pre-lap TLS/routing spike (Task 1)

`make spike-openai-tls` — `TLS-SPIKE: PASS`. SSL_CERT_FILE alone trusts
credproxy's freshly-minted self-signed CA through the real
`init_chat_model("openai:...")` construction path (RESEARCH Assumption A2
resolved affirmatively; no defensive client factory, no explicit CA-pointed
client needed). `grep -cE 'verify\s*=\s*False|VERIFY_SSL|CURL_CA_BUNDLE|
PYTHONHTTPSVERIFY|insecure' hack/scripts/spike-openai-tls.sh` = 0 — no TLS
bypass anywhere.

The spike surfaced a genuine, pre-existing routing defect (Rule 3, fixed in
the same commit as this record's own laps): `jobspec.go` set
`OPENAI_BASE_URL=".../openai"` (no `/v1`), but the OpenAI SDK's resource
paths are bare (`/chat/completions`) and expect `/v1` already baked into
`base_url` (unlike Anthropic's SDK, whose paths embed `/v1/messages` in
full) — every real OpenAI dispatch 403'd at credproxy's own allowlist before
ever reaching OpenAI. Fixed to `.../openai/v1`. A second live finding:
gpt-5.4-mini (a reasoning-tier model) 400s on `max_tokens=1` — it consumes
hidden reasoning tokens before any visible output token — 16 is the smallest
value proven live to succeed.

## Live finding requiring a root fix before any lap could pass (Task 2)

The first lap attempts surfaced a second, deeper, pre-existing bug (Rule 1,
fixed in the same commit as this record): all four planner-dispatching
reconcilers (`plan_controller.go`, `phase_controller.go`,
`milestone_controller.go`, `project_controller.go`) built and marshaled
`EnvelopeIn` with an EMPTY placeholder `SignedToken` (`BuildPlannerEnvelope(
..., "", ...)`), minting the REAL signed token only afterward for
`opts.SignedToken` — the legacy CLI `ANTHROPIC_API_KEY`/`ANTHROPIC_AUTH_TOKEN`
env-var path (`jobspec.go`). `EnvelopeIn.SignedToken` — the ONLY credential
the LangGraph image's `init_chat_model` construction reads
(`env.raw.get("signedToken")`) — was therefore ALWAYS empty for every
planner-level dispatch. This was invisible for anthropic because
`_build_default_model` falls back to `os.environ.get("ANTHROPIC_API_KEY")`,
which DOES carry the real token via the legacy env-var path; openai has no
such fallback and failed closed with `agent-error: Missing credentials`
before any network attempt. Fixed by minting the token BEFORE building the
envelope at all four call sites (mirrors an existing, already-correct
pattern; the token is a pure function of already-available inputs).

A third, related live finding: `internal/controller/artifact_push.go`'s
`collectStageEnvelopes` staged EVERY Milestone/Phase/Plan whose
`Status.Phase` reached a planner-materialized-looking value
(`plannerMaterialized`), without checking whether a reporter Job — the ONLY
thing that ever writes a planning `*.md` — was actually spawned for that
level. The fixture's own directly-applied, hand-authored Plan (owns a
pre-existing Task, never dispatches a real planner) reaches
`Status.Phase=Succeeded` via its OWN Task's ChildCount-gated succession,
entirely independent of planner completion; a stray/rogue plan-level
dispatch can additionally fire against it (`Levels.plan resolves for ANY
plan-level dispatch`), but since it's redundant its completion never spawns
a reporter. `collectStageEnvelopes` swept this Plan into the cumulative
staging map anyway, and `tide-push`'s fail-closed stage-envelopes check
correctly refused the ENTIRE cumulative push (poisoning real code
integration too — a single bad envelope fails the whole push Job). Fixed by
additionally requiring each level's own `*ReporterSpawnedUID` durable
marker (the existing, already-correct proof that materialization was
actually attempted) before staging it.

vendor: openai
model: gpt-5.4-mini
date: 2026-08-12
cluster: kind-tide-test (torn down post-run)
head commit: f12e3317 (Task 1's commit) + the Task-2 root fixes above,
  staged in the working tree at lap time, landed in this same commit
  alongside this record (D-13 same-commit coupling)
image digests (all :test tags, built from the working tree carrying the
  Task-2 root fixes above):
  - controller: sha256:21a7a0aeccfd1aee0d479ef120bb380f3f4d2b6cdda623b4b469382f1f05fd53
  - credproxy: sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5
  - tide-reporter: sha256:9f94c018102d4819e6de9114a77cac5a28e085616f5f03bf3c0549e38ba0eee2
  - tide-push: sha256:3b3037f223bf7629b0e26a8ab60e6cfe587f4c8d544da0c3c50bde5554a30c58
  - tide-langgraph-verifier (subagent image for all 3 legs, per D-14):
    sha256:11f3c53af88a158dd993d82cb4ede51e1c215a4ba4b52d6a090c4f14396c7d33
spend: 1 real plan-level planner dispatch (leg 2) + 1 executor attempt (leg
  3) + 1 independent verifier dispatch (leg 1), all cheap-tier gpt-5.4-mini
  (`tideproject.k8s/estimated-cost:100` cents per Job label on the task and
  verifier Jobs), well within the fixture's 500-cent `absoluteCapCents`. No
  billing halt fired. Two earlier lap attempts against the same 500-cent cap
  spent similarly cheaply while surfacing and confirming the three root
  fixes above; the record below is from the final, clean, single-driver-run
  lap with all three fixes landed and no manual mid-run intervention.

**All three legs genuinely PASS, live, for the first time against OpenAI.**
`go test ./pkg/dispatch/ -run TestEnabledVendorsHaveConformanceRecord
-count=1` confirms GREEN for openai once the enabledVendors flip (Task 3)
lands alongside this record.

## RESEARCH Open Question 1 — ToolStrategy vs ProviderStrategy

`ToolStrategy` (unchanged in `agent.py`'s `ROLE_REGISTRY`) proved reliable
for OpenAI across all three legs: the verifier's tool-forced `GateDecision`
emission (leg 1), the planner's tool-forced `ChildCRDEmission` (leg 2), and
the executor's tool loop + deterministic commit chokepoint (leg 3) all
converged cleanly on gpt-5.4-mini with no structured-output failures
observed across three live lap attempts. The one live non-determinism
observed (an earlier lap attempt's planner emitting a Kubernetes-unsafe
child name, `create_salute_go` with underscores instead of hyphens) is a
naming-convention miss, not a `ToolStrategy` structured-output failure — the
tool call itself succeeded and produced a schema-valid `ChildCRDEmission`;
the reporter's DNS-1123 validation correctly rejected the unsafe name and a
fresh attempt produced a valid one. This is normal LLM-output variance the
existing re-plan/retry path already handles, not evidence against
`ToolStrategy`. The plan's default (keep `ToolStrategy` unchanged for both
vendors) stands; no provider-conditional `ProviderStrategy` is warranted by
this evidence.

## D-15 — no pricing console replay

No console-verified live pricing probe was performed for this lap, per D-15
(operator-waived PROV-04 letter): the OpenAI pricing rows landed in plan
63-05 and are drift-watched by the extended `pricing-drift.yaml` mechanism —
the satisfied concept is "pricing rows exist and are drift-watched before
billable dispatch," not an empirical per-lap probe.

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: task f47583df-e04e-4cca-aeba-47de5c75dcd4 findings.json carries a parsed GateDecision ("verdict": "APPROVED")

LEG: planner-child-crd-roundtrip
RESULT: PASS
EVIDENCE: 1 child Task(s) materialized under conformance-fixture-planner-plan

LEG: executor-smoke
RESULT: PASS
EVIDENCE: run branch tide/run-conformance-fixture-project-1786558101 pushed tip carries conform.go (func Conform) + salute.go (func Salute), with 2 task-authored commits as ancestors

## D-13 gate flip

`pkg/dispatch/vendor_registry.go`'s `enabledVendors["openai"] = true` and
`api/v1alpha3/project_types.go`'s `ProviderConfig.Name` CEL enum widening to
`anthropic;openai` (plus the regenerated CRD manifests and the commented
`charts/tide/values.yaml` D-06 example) land in THIS SAME commit as this
record — the same-commit coupling `TestEnabledVendorsHaveConformanceRecord`
enforces mechanically.
