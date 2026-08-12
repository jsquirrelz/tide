# Conformance record: anthropic

This is the D-13 same-commit evidence record `pkg/dispatch.TestEnabledVendorsHaveConformanceRecord`
reads. Format: one `LEG:`/`RESULT:` pair per D-14 leg, each with a one-line
evidence pointer, plus the run's vendor/model/date/cluster/spend.

**Provenance (plan 63-14 — supersedes plan 63-09's incomplete-run record):**
this record is populated from a REAL live re-lap driven directly through
`hack/scripts/conformance-provider.sh` against the `tide-conformance-fixture`
on a fresh, throwaway kind cluster (`kind-tide-test`, torn down after this
run — `kind get clusters` returns none). Two real defects plan 63-09
root-caused but did not fix are closed in this plan and directly confirmed
live here:

1. **LEG 2 (planner-child-crd-roundtrip), CLOSED.** 63-09 found the
   ordinary (non-rung) plan-level LangGraph planner had no way to populate
   the required `Task.Spec.PromptPath` — it has no worktree/file-write
   tool. Plan 63-14 added a model-authored inline `ChildCRDSpec.Prompt`
   field, written to the PVC by the trusted in-namespace reporter before
   Create. Confirmed live below: the planner emitted a schema-valid Task
   child, the reporter wrote its prompt artifact, and the Task materialized
   with a real, stamped `PromptPath`.
2. **LEG 1 (verifier-golden-verdict) sandbox gate, CLOSED.** 63-09 found the
   verifier's gate command (`go build ./...`) failed inside the read-only
   evaluator pod's mount with a `read-only file system` error, even though
   the identical code built cleanly outside the sandbox. Plan 63-14
   root-caused this to `cwd=worktree_dir` running directly inside the
   pod's read-only `/workspace` mount, and generalized Phase 60 WR-01's
   staged-writable-copy fix (previously scoped to ONE call site) to all
   three gate-running call sites. Confirmed live below: the verifier's real
   gate command now returns exit 0 and the Task's independent verifier
   dispatch produces a genuine `APPROVED` verdict.

**A THIRD, previously-unseen defect surfaced live during this re-lap** (see
LEG 3 below) — a genuine git merge conflict between this fixture's own two
Tasks, exposed for the first time because both fixes above let BOTH Tasks
reach `Succeeded` simultaneously in the same run (63-09 never got either
Task that far). Root-caused, NOT fixed — see LEG 3's evidence and
`63-14-SUMMARY.md`'s Deviations section for the full analysis and why no
in-scope fix was applied. Per this plan's own explicit instruction: a
failing leg is recorded as FAIL, never weakened or relaxed to reach a PASS.
**This record therefore stands at 2 of 3 legs PASS** — a real, confirmed
improvement over 63-09's 1 of 3, but `TestEnabledVendorsHaveConformanceRecord`
remains correctly RED pending a follow-up fix to the fixture's prompt design
(not this plan's declared file scope).

vendor: anthropic
model: claude-haiku-4-5
date: 2026-08-12
cluster: kind-tide-test (torn down post-run)
image digests (all :test tags built from HEAD after plan 63-14's Tasks 1-3
landed; confirmed identical before AND after the live spend below — no
image rebuild happened mid-run):
  - controller: sha256:9e0c0f70cd52dc71d01e9023cbb0843b6dd3ecc691c97c4f43eafa54bf938fd2
  - credproxy: sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5
  - tide-reporter: sha256:4a7d02558f2470d331a8eb922a72c1ce11ad590aac6d4a97bf521ffe5377cc3e
    (rebuilt ONE time, live-during-lap, to fix a live-discovered directory-
    permission defect between the mechanics lap and the final proof lap —
    see 63-14-SUMMARY.md item 7; this is the digest the FINAL, recorded lap
    ran against)
  - tide-langgraph-verifier (subagent image for all 3 legs, per D-14):
    sha256:0a7f10d79bf199916a9db2beeb65d42c0b9107df987d00deaf5e60041d4a1c8e
spend: 2 executor attempts (conformance-fixture-task + add-salute-function)
  + 1 verifier attempt on claude-haiku-4-5 (small fixture, single-function
  diffs) + 2 rogue-dispatch attempts (see note below) — no individual
  dispatch exceeded the fixture's 500-cent absoluteCapCents; exact
  aggregate cost was not surfaced on the Project/Milestone CRD status at
  the time of inspection (small, well within the cap; no billing halt
  fired).

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: task conformance-fixture-task (uid 095c7699-66b5-4764-ac0d-4c61aeebead4)'s
real Anthropic-backed verifier dispatch produced a parsed GateDecision at
/workspace/<project-uid>/workspace/envelopes/095c7699-.../findings.json:
`{"verdict": "APPROVED", "summary": "{\"verdict\":\"APPROVED\",\"summary\":\"Gate
command passed (exit 0) with all required artifacts present: Conform
function implemented in main.go, builds successfully, and function is
grep-detectable.\",\"findings\":[]}", "findings": []}`. This is the FIRST
time in this fixture's history the verifier's real `go build ./... &&
grep -q 'func Conform' main.go` gate command has ever returned exit 0
inside the pod's read-only mount — plan 63-14's staged-copy fix confirmed
live, closing 63-09's sandbox defect.

LEG: planner-child-crd-roundtrip
RESULT: PASS
EVIDENCE: the ordinary (non-rung) plan-level LangGraph planner dispatch
(Job tide-plan-d3b53a43-744c-4fda-b305-9097529d2889-1, against
conformance-fixture-planner-plan) emitted one schema-valid Task child
(kind=Task, name=add-salute-function) carrying a non-empty top-level
`prompt` field. The reporter Job (tide-reporter-d3b53a43-...) materialized
it successfully — Task/add-salute-function was created with
`spec.promptPath` stamped verbatim to:
  `prompts/d3b53a43-744c-4fda-b305-9097529d2889/add-salute-function.json`
Reading that exact path back off the live PVC (via the reader Pod)
confirms the promptArtifact file plan 63-14's reporter fix wrote:
  `{"spec":{"prompt":"Add a new exported function to main.go:\n\n1. Create
  func Salute(name string) string that returns the literal string
  \"Salutations, \" + name + \"!\" in the same one-line style as the
  existing Greeting function.\n\n2. Wire the Salute function into func
  main() by adding a new line immediately after the existing Greeting
  print statement. The new line must be: fmt.Println(Salute(\"world\"))\n\n
  3. Only modify main.go. Do not modify go.mod, go.sum, or any other
  files. Do not add a test file.\n\n4. The final main.go should have both
  the Greeting function and the new Salute function defined, and main()
  should print both Greeting(\"world\") and Salute(\"world\") on
  consecutive lines."}}`
Both independent channels (the live `spec.promptPath` value AND the real
file content at that path) confirm plan 63-14's Task 1 fix works live —
this is the first time an ordinary LangGraph plan-level planner's Task-child
emission has ever materialized successfully in this project's history.
The materialized Task's own dispatch (Job
tide-task-0e88acf6-7d1b-4825-9a3c-f2301fc654ef-1) then ran to real
`Succeeded` completion, committing a correct, single-file diff (see LEG 3's
evidence for the full commit content) — proving the wired prompt was read
correctly at dispatch, not merely written correctly at materialization.

LEG: executor-smoke
RESULT: FAIL
EVIDENCE: conformance-fixture-task's own worktree (verified by direct
PVC/bare-repo inspection) carries a real, correct commit — `3730b50 "tide:
task 095c7699-... authored"` on branch
`tide/wt-095c7699-66b5-4764-ac0d-4c61aeebead4`, diffing ONLY `main.go`,
adding `func Conform(name string) string` and its `main()` wiring exactly
as instructed (5 insertions, 0 deletions — `git show --stat` confirmed).
The Task reached `Succeeded` (the FIRST time ever for this fixture — plan
63-14's LEG 1 fix was the blocker). However, this branch was NEVER pushed
to the git-http-server remote (`git ls-remote` returns only `master` at
its original, unmodified content) — `git ls-remote` against ALL branches
shows the boundary-push AND both per-Plan wave-push Jobs
(tide-push-<project-uid>, tide-push-wave-5c280261-..., tide-push-wave-
d3b53a43-...) ALL failed identically: `tide-push: merge conflict
integrating tide/wt-095c7699-66b5-4764-ac0d-4c61aeebead4 into
tide/run-conformance-fixture-project-1786547712`.
ROOT CAUSE (code-verified via direct bare-repo inspection, not just
live-observed): a genuine git content conflict between conformance-fixture-
task's commit (adds `func Conform`, inserts `fmt.Println(Conform("world"))`
immediately after the existing Greeting print) and add-salute-function's
own commit (adds `func Salute`, inserts `fmt.Println(Salute("world"))` at
the IDENTICAL anchor point — both prompts independently specify "immediately
after the existing Greeting print"). Both diverge from the same 12-line
base `main.go`; a 3-way merge cannot reconcile two insertions at the exact
same line without a real conflict. This is NOT a regression in TIDE's
push/integration mechanism — `tide-push` correctly detected the conflict
and failed LOUDLY rather than silently corrupting the run branch or
force-overwriting either commit, which is the intended fail-closed
behavior. It is a FIXTURE-CONTENT collision between this fixture's own two
Tasks, exposed for the FIRST TIME by this plan's fixes (63-09 never
observed it because neither Task ever reached `Succeeded` before).
This is vendor-independent (a fixture-design property, not an Anthropic-
model conformance issue) but is the reason this leg cannot be recorded PASS
without either editing the fixture's prompts (out of this plan's declared
file scope — `test/conformance/records/anthropic.md` only — and explicitly
prohibited by this plan's own instruction not to adjust the fixture to
manufacture a green) or accepting the FAIL honestly, as recorded here — see
63-14-SUMMARY.md for the full analysis and the recommended follow-up fix
shape.

Note on rogue dispatches (matches this project's established "Levels.plan
resolves for ANY plan-level dispatch" / "Project.Spec.OutcomePrompt set
triggers the Project's own dispatch" class, first documented in plan
63-09): this lap also triggered a plan-level rogue dispatch against
conformance-fixture-verifier-task-plan (Job tide-plan-5c280261-..., 17s,
haiku-tier) and a project-level rogue dispatch against the Project itself
(Job tide-project-34ca575e-...-1, 17s, haiku-tier). Both completed cheaply
and neither invalidated any of the three leg assertions above — same
operational, cost-only class 63-09 already logged, not a new finding.
