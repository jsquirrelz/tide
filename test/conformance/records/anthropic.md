# Conformance record: anthropic

This is the D-13 same-commit evidence record `pkg/dispatch.TestEnabledVendorsHaveConformanceRecord`
reads. Format: one `LEG:`/`RESULT:` pair per D-14 leg, each with a one-line
evidence pointer, plus the run's vendor/model/date/cluster/spend.

**Provenance (plan 63-14-relap — supersedes plan 63-14's 2/3 record):**
plan 63-14 closed LEG 1 (verifier sandbox) and LEG 2 (planner child-CRD
round-trip) live, and root-caused LEG 3 as a git merge conflict between the
fixture's own two same-wave Tasks (`hierarchy.yaml`'s `outcomePrompt` and
`hack/scripts/conformance-provider.sh`'s seeded prompt both independently
said "wire a new Println immediately after the existing Greeting print" in
the SAME 12-line `main.go` — a false independence declaration in the
FIXTURE, not a TIDE product bug). This relap closed that specific defect by
making the two Tasks' targets structurally disjoint (each creates its OWN
new file — `conform.go` / `salute.go` — instead of sharing an anchor point
in `main.go`), then re-ran the live lap on a fresh kind cluster
(`kind-tide-test`, torn down after this run). The disjoint-file fix is
CONFIRMED live below: the two Task branches merged locally with ZERO
conflict for the first time in this fixture's history. A SECOND,
previously-invisible defect then surfaced — see LEG 3 below — root-caused
but explicitly NOT fixed, per this relap's own "record honestly, root-cause,
and STOP — do not iterate the fixture toward a manufactured green"
instruction. **This record therefore still stands at 2 of 3 legs PASS.**

vendor: anthropic
model: claude-haiku-4-5
date: 2026-08-12
cluster: kind-tide-test (torn down post-run)
image digests (all :test tags built from HEAD `20869cac` — the SAME commit
plan 63-14 built from; only `test/integration/kind/testdata/conformance-fixture/`
and `hack/scripts/conformance-provider.sh` changed this relap, neither of
which is baked into any image, so no image rebuild was needed or performed):
  - controller: sha256:9e0c0f70cd52dc71d01e9023cbb0843b6dd3ecc691c97c4f43eafa54bf938fd2
  - credproxy: sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5
  - tide-reporter: sha256:4a7d02558f2470d331a8eb922a72c1ce11ad590aac6d4a97bf521ffe5377cc3e
  - tide-push: sha256:59b9ed6a92ef7ddcc948df25894fb806c4b08831a1eba2e6783f83553de7cb67
  - tide-langgraph-verifier (subagent image for all 3 legs, per D-14):
    sha256:0a7f10d79bf199916a9db2beeb65d42c0b9107df987d00deaf5e60041d4a1c8e
spend: 1 project-level rogue planner dispatch + 1 plan-level rogue planner
  dispatch (Plan A) + 1 real plan-level planner dispatch (Plan B, leg 2) +
  1 executor attempt (conformance-fixture-task, leg 3) + 1 independent
  verifier dispatch (leg 1) on claude-haiku-4-5 — all cheap-tier, tiny
  single/zero-function fixture; no individual dispatch exceeded the
  fixture's 500-cent absoluteCapCents. The boundary-push failure below is a
  git operation (5 retries, no LLM calls) — zero added LLM spend from the
  retries. Exact aggregate cost was not surfaced on the Project CRD status
  at the time of inspection (small, well within the cap; no billing halt
  fired) — same limitation plan 63-14 recorded.

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: task b0a45f15-7cda-48b2-aecd-20511e85d0a6's real Anthropic-backed
verifier dispatch produced a parsed GateDecision at
/workspace/<project-uid>/workspace/envelopes/b0a45f15-.../findings.json:
`"verdict": "APPROVED"`. Confirms plan 63-14's staged-copy sandbox fix
still holds live on this relap's fresh cluster.

LEG: planner-child-crd-roundtrip
RESULT: PASS
EVIDENCE: the ordinary (non-rung) plan-level LangGraph planner dispatch
against conformance-fixture-planner-plan (UID 2ddb22df-0e4b-440d-8012-204e620de663)
emitted one schema-valid Task child (kind=Task, name=create-salute-function)
carrying a non-empty top-level `prompt` field instructing creation of a NEW
file salute.go (the relap's disjoint-file wording, read verbatim off
/workspace/<project-uid>/workspace/envelopes/2ddb22df-.../out.json). The
reporter materialized it as Task/create-salute-function with a real
spec.promptPath; the materialized Task reached Succeeded and its real
commit is confirmed under LEG 3's evidence below (salute.go, no other file
touched). Confirms plan 63-14's inline-child-prompt fix still holds live.

LEG: executor-smoke
RESULT: FAIL
EVIDENCE: **The disjoint-file fix is CONFIRMED — the specific defect this
relap targeted is CLOSED.** conformance-fixture-task's commit (branch
tide/wt-b0a45f15-7cda-48b2-aecd-20511e85d0a6) creates ONLY conform.go
(func Conform + its own func init()); create-salute-function's commit
(branch tide/wt-00fd8407-f46d-4b1a-a7f6-84ab1a79807a) creates ONLY
salute.go (func Salute + its own func init()). Both diverge from the same
base main.go and NEITHER touches it. Direct inspection of the locally
integrated run-branch worktree
(/workspace/<project-uid>/workspace/worktrees/run-tide/run-conformance-fixture-project-1786549303/)
confirms conform.go AND salute.go both present, byte-correct, and main.go
UNCHANGED from the fixture's base content — a clean 3-way merge with ZERO
conflict, for the first time in this fixture's history. The per-Plan wave
push Jobs confirm this mechanically: both
`tide-push-wave-2ddb22df-0e4b-440d-8012-204e620de663-1` and
`tide-push-wave-7ad0de26-f943-4661-9078-c007089baa46-1` printed
`tide-push: integration-only run — merged 2 task branch(es) into
tide/run-conformance-fixture-project-1786549303 locally; skipping
commit/push` (exit 0, no conflict).

**A SECOND, previously-invisible defect blocks this leg from reaching PASS
— root-caused, NOT fixed (out of this relap's declared scope: fixture
file-collision only).** The project-level boundary push
(`tide-push-cc395714-d9af-4fdd-ac0f-93fb3899305c`, the Job that actually
commits+pushes the run branch to the remote) fails at an EARLIER step than
the merge — `stage-envelopes` — before ever reaching git-merge logic:
`tide-push: stage-envelopes: no *.md under
/workspace/envelopes/cc395714-d9af-4fdd-ac0f-93fb3899305c or
/workspace/worktrees/cc395714-d9af-4fdd-ac0f-93fb3899305c (a
planner-completed level must have at least one)`. All 5 retry attempts
(`Project.Status.boundaryPush.attempts=5`, `lastError=artifact-stage-failed`,
`Condition BoundaryPushed=False reason=PushFailed`) failed identically —
deterministic, not a transient/timing flake. ROOT CAUSE (code-verified):
`internal/controller/artifact_push.go`'s `plannerMaterialized` predicate
carries an explicit invariant in its own doc comment — "a level's planner
has completed and its planning *.md envelope is GUARANTEED present on the
shared PVC" — that was TRUE for the pre-MIG-06 CLI-dispatched planner
(which authors a real PLAN.md via file-write tools in a real worktree) but
is now FALSE for the LangGraph-dispatched ordinary planner Phase 63's
MIG-06 migrated ordinary (non-rung) planners to: `render_planner_system_prompt`
(`cmd/tide-langgraph-verifier/verifier/planner_prompt.py`) explicitly
instructs the model "Do NOT author the child CRDs as files with the Write
tool (write_file); that mechanism belongs to a different dispatch path and
will not be read here. The structured ChildCRDEmission call is your ONLY
way to terminate successfully" — by design, an ordinary LangGraph planner
NEVER writes any file, markdown or otherwise. Direct inspection of BOTH
`envelopes/2ddb22df-.../` (Plan B's real planner) and
`envelopes/cc395714-.../` (a rogue project-level planner dispatch,
matching 63-09/63-14's already-documented "Project.Spec.OutcomePrompt set
triggers the Project's own dispatch" class) confirms: `in.json`, `out.json`,
`children/*.json` — no `*.md` in either. This is a genuine, deterministic,
PRE-EXISTING product-level contract mismatch between the MIG-06 planner
migration and `cmd/tide-push`'s stage-envelopes staging contract, exposed
live for the FIRST time only because plan 63-14's LEG 1+LEG 2 fixes plus
this relap's disjoint-file fix are what first let an ordinary
LangGraph-dispatched planner materialize AND have that materialization
survive long enough for a boundary push to actually attempt staging its
envelope. This is vendor-independent (a controller/tide-push/planner-prompt
contract issue, not an Anthropic-model conformance issue) and is
ARCHITECTURAL in nature (candidate fix shapes: relax the *.md requirement
for LangGraph-dispatched ordinary planners in `cmd/tide-push`'s
stage-envelopes, have the reporter synthesize a placeholder planning *.md
at materialization time, or extend the planner's tool/prompt contract to
author one) — out of this relap's declared scope (fixture-content
collision only) and requires a real design decision, not a fixture edit.
See `63-14-SUMMARY.md`'s Next Phase Readiness and
`.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-14-relap/RESULT.md`
for the full analysis and recommended follow-up.
