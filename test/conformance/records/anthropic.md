# Conformance record: anthropic

This is the D-13 same-commit evidence record `pkg/dispatch.TestEnabledVendorsHaveConformanceRecord`
reads. Format: one `LEG:`/`RESULT:` pair per D-14 leg, each with a one-line
evidence pointer, plus the run's vendor/model/date/cluster/spend.

**Provenance (plan 63-09, Task 3 — supersedes Task 2's historical-evidence
placeholder):** this record is populated from a REAL live run driven
directly through `hack/scripts/conformance-provider.sh` against the
`tide-conformance-fixture` on a fresh, throwaway kind cluster
(`kind-tide-test`, torn down after this run — `kind get clusters` returns
none). Per this plan's own explicit instruction: a failing leg is recorded
as FAIL, not weakened or relaxed to reach a PASS. Two of three legs FAIL —
this plan is therefore INCOMPLETE per its own Task 3 acceptance criteria.
See `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-09-SUMMARY.md`
for the full root-cause writeup and the recommended follow-up gap-closure
plan.

vendor: anthropic
model: claude-haiku-4-5
date: 2026-08-09
cluster: kind-tide-test (torn down post-run)
image digests (all :test tags built from HEAD commit `e79296bb`):
  - controller: sha256:3aba24ea4f224f988e4c63d70b7257a6213ee60d1c3a51e7dbdc2faf3182276e
  - credproxy: sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5
  - tide-reporter: sha256:da38e43756ee48b1d53165b09a17dfa2b6dce195a1d96974182ec62fd825e9f1
  - tide-langgraph-verifier (subagent image for all 3 legs, per D-14): sha256:c4516334b203dc6e0e2bf8acdc479ee6c724d99032da6e4e704ee06ca45119cf
spend: 3 executor attempts + 3 verifier attempts on claude-haiku-4-5 (small
  fixture, single-function diff each) plus small collateral spend from two
  rogue planner dispatches (see SUMMARY "Rogue dispatch" note) — no
  individual dispatch exceeded the fixture's 500-cent absoluteCapCents; the
  0400 request-validation failure (see LEG 2 note) billed zero tokens.

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: task conformance-fixture-task's real Anthropic-backed verifier
dispatch (Job tide-verifier-task-ed76d0e6-e8c9-44fa-91af-a9dd4272fe48-1)
produced a parsed GateDecision at
/workspace/<project-uid>/workspace/envelopes/ed76d0e6-.../findings.json:
`{"verdict": "REPAIRABLE", "summary": "1 of 1 gate command(s) failed",
"findings": [{"dimension": "gate-command", "severity": "blocker", ...}]}`.
Confirms the LangGraph unified image, running under vendor=anthropic
model=claude-haiku-4-5 via init_chat_model, produces the golden-verdict-
shaped structured-output contract (pkg/dispatch.ClassifyVerdict-parseable)
for real — the same shape on all 3 repair attempts (1/2/3), each REPAIRABLE
with 1 finding.

LEG: planner-child-crd-roundtrip
RESULT: FAIL
EVIDENCE: the ordinary (non-rung) plan-level LangGraph planner dispatch
(Job tide-plan-<planner-plan-uid>-1) completed with exitCode 0 and
childCount 1 (a schema-valid child in the model's own tool-call emission),
but the reporter Job's materialization step rejected it:
`tide-reporter: materialize: MaterializeChildCRDs: create
Task/add-salute-function: Task.tideproject.k8s "add-salute-function" is
invalid: spec.promptPath: Invalid value: "": spec.promptPath in body should
be at least 1 chars long`.
ROOT CAUSE (code-verified, not just live-observed): `pkg/dispatch.ChildCRDSpec.SourcePath`
("set BY THE SUBAGENT... when a child file is read off the PVC") is what
`internal/reporter/materialize.go`'s Task case copies onto
`Task.Spec.PromptPath` (`tk.Spec.PromptPath = child.SourcePath`,
`PromptPath` is `MinLength=1` at the API boundary). The LangGraph image's
`cmd/tide-langgraph-verifier/verifier/childcrd.py` `ChildCRDSpec` Pydantic
model has NO `source_path` field at all — an ordinary planner
(`is_repo_write_capable() == False` for role=="planner" with an empty
`rung`) has no worktree and no file-write tool available to it
(`tools.py`'s `write_file` requires a worktree), so it structurally cannot
populate the field the materializer requires. This is vendor-independent
(a framework/runtime gap in the LangGraph image's ordinary-planner Task-child
emission path, not an Anthropic-model conformance issue) but directly
blocks D-14's "every role rides this image" requirement and MIG-06's
planned CLI removal — see SUMMARY for the full analysis and recommended
follow-up.

LEG: executor-smoke
RESULT: FAIL
EVIDENCE: the executor's own worktree (verified by direct PVC/bare-repo
inspection, bypassing the driver's remote-only check) carries a real commit
— `0025b3f "tide: task ed76d0e6-... authored"` on branch
`tide/wt-ed76d0e6-e8c9-44fa-91af-a9dd4272fe48`, diffing only `main.go`,
adding `func Conform(name string) string` exactly as instructed. However,
this branch was NEVER pushed to the git-http-server remote (`git ls-remote`
against it returns nothing) — the Task never reached `Succeeded` (it
exhausted its 3-iteration repair loop at `AwaitingApproval` because LEG 1's
own gate command, `go build ./... && grep -q 'func Conform' main.go`,
returned exit_code=1 on EVERY attempt despite the identical source building
successfully outside the sandbox — see SUMMARY "Open question" for what was
ruled out and what remains unresolved). Per this plan's own acceptance
criterion wording ("the task's own tide/wt-<uid> branch exists ... carries
at least one commit" read together with every other fixture's README
convention of confirming branches on the remote), a local-only,
never-pushed branch does not satisfy the leg as written — recorded FAIL,
not weakened.
