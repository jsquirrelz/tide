# Conformance record: anthropic

This is the D-13 same-commit evidence record `pkg/dispatch.TestEnabledVendorsHaveConformanceRecord`
reads. Format: one `LEG:`/`RESULT:` pair per D-14 leg, each with a one-line
evidence pointer, plus the run's vendor/model/date/cluster/spend.

**Provenance (63-14-relap-2 gap closure — supersedes 63-14-relap's 2/3
record):** the 63-14-relap gap-closure round root-caused but explicitly did
NOT fix an architectural gap: `internal/controller/artifact_push.go`'s
`plannerMaterialized` invariant requires a planning `*.md` envelope on the
shared PVC, but the LangGraph ordinary (non-rung) planner has no file-write
tool at all (D-A4) and so never produced one — the project-level boundary
push hard-failed `stage-envelopes` on all 5 retries
(`.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-14-relap/RESULT.md`).

This round closed that gap with the LOCKED fix shape (operator decision
2026-08-12): the model authors the planning artifact CONTENT inline on the
envelope (`EnvelopeOut.PlanningArtifact` / `ChildCRDEmission.planning_markdown`,
gated to ordinary planners only via `render_planner_system_prompt`'s `rung`
parameter); the trusted in-namespace reporter (`internal/reporter.
WritePlanningArtifact`) writes it to `workspace/planning/<uid>/<filename>.md`
at materialization — a fresh, reporter-owned PVC location that sidesteps the
same cross-uid PVC-permission conflict `WithChildPromptDir`'s `prompts/<uid>/`
precedent (plan 63-14) already worked around; `cmd/tide-push`'s
`stageEnvelopeArtifacts` gained this as a THIRD `*.md` fallback candidate
(after `envelopes/<uid>/` and `worktrees/<uid>/`), never relaxing the
underlying invariant.

**This fix is CONFIRMED live below — the boundary push succeeded with ZERO
retries (`Project.Status.boundaryPush` empty, `BoundaryPushed=True`) for the
FIRST time in this fixture's history**, and both the plan-level and a
rogue project-level ordinary planner's real, LLM-authored planning Markdown
(`PLAN.md`, `MILESTONES.md`) are present on the pushed run branch. A
SEPARATE, PRE-EXISTING limitation then blocks LEG 3's specific evidence
check — root-caused below, confirmed NOT a regression from this round (git
archaeology across all three prior live runs, commits `2d9cf383`/`2b4b8080`/
this one, shows LEG 3's `git ls-remote` check has never once passed; every
prior record independently confirmed the SAME underlying work was correct
via direct PVC/remote inspection, bypassing the driver's own check). Per
this round's own explicit instruction ("record honestly, root-cause, STOP —
no manufactured greens"), this is recorded honestly rather than expanding
scope into the driver script's LEG 3 acceptance criterion, which is a
fix-shape decision (redefine what "conformant" means for LEG 3) outside
this round's locked mandate. **This record therefore stands at 2 of 3 legs
PASS — the SAME position as `2b4b8080`, but the specific defect blocking
progress past it is now different and closed.**

vendor: anthropic
model: claude-haiku-4-5
date: 2026-08-12
cluster: kind-tide-test (torn down post-run)
image digests (all :test tags built from HEAD `c1e12e6d`):
  - controller: sha256:ad2bad73a9f0857304d77eed68e8bd3deaa8a0129f4dfcd30ad2c4036761d98e
  - credproxy: sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5
  - tide-reporter: sha256:9f94c018102d4819e6de9114a77cac5a28e085616f5f03bf3c0549e38ba0eee2
  - tide-push: sha256:3b3037f223bf7629b0e26a8ab60e6cfe587f4c8d544da0c3c50bde5554a30c58
  - tide-langgraph-verifier (subagent image for all 3 legs, per D-14):
    sha256:11f3c53af88a158dd993d82cb4ede51e1c215a4ba4b52d6a090c4f14396c7d33
spend: 3 planner-role dispatches (project, phase, plan — the project/phase
  dispatches are the already-documented `Project.Spec.OutcomePrompt`
  rogue-dispatch class, 63-09/63-14) + 1 real plan-level planner dispatch
  (leg 2) + 2 executor attempts (leg 3, both Tasks) + 1 independent verifier
  dispatch (leg 1) on claude-haiku-4-5 — all cheap-tier, `estimated-cost:100`
  cents per Job label, well within the fixture's 500-cent
  `absoluteCapCents`. No billing halt fired.

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: task cbf28ed8-b78d-4d77-af53-35187a6f732a's real Anthropic-backed
verifier dispatch produced a parsed GateDecision at
/workspace/<project-uid>/workspace/envelopes/cbf28ed8-.../findings.json:
`"verdict": "APPROVED"`.

LEG: planner-child-crd-roundtrip
RESULT: PASS
EVIDENCE: the ordinary (non-rung) plan-level LangGraph planner dispatch
against conformance-fixture-planner-plan emitted one schema-valid Task
child (kind=Task, name=create-salute-go) carrying a non-empty top-level
`prompt` field AND a non-empty top-level `planning_markdown` field (this
round's new required emission — confirmed the emission-miss fail-closed
check never fired). The reporter materialized the Task with a real
`spec.promptPath`, wrote the planning_markdown content to
`workspace/planning/9e5f7713-.../PLAN.md`, and the materialized Task
reached Succeeded; its real commit is confirmed under LEG 3's evidence note
below (salute.go, no other file touched).

LEG: executor-smoke
RESULT: FAIL (driver-script limitation — NOT the targeted defect; NOT a
regression from this round)
EVIDENCE: **The targeted defect (stage-envelopes `*.md` gap) is CONFIRMED
CLOSED — this is the FIRST run in this fixture's history where the
project-level boundary push succeeded with ZERO retries**
(`Project.Status.boundaryPush` empty, `BoundaryPushed=True`, message: `Run
branch "tide/run-conformance-fixture-project-1786552303" pushed to remote`).
Direct inspection of the pushed run branch (cloned from the remote
git-http-server) confirms:
  - `conform.go` (conformance-fixture-task's commit) and `salute.go`
    (create-salute-go's commit) both present with exactly the instructed
    content; `main.go` untouched by either — the 63-14-relap disjoint-file
    fix still holds.
  - `git log` on the run branch shows BOTH individual task commits (`tide:
    task cbf28ed8-... authored`, `tide: task cb91a79f-... authored`) merged
    in via `IntegrateTaskBranches` (`tide: integrate tide/wt-cbf28ed8-...`,
    `tide: integrate tide/wt-cb91a79f-...`) — a clean merge, zero conflict.
  - `.tide/planning/plan/conformance-fixture-planner-plan/PLAN.md` and
    `.tide/planning/project/conformance-fixture-project/MILESTONES.md` are
    BOTH present on the remote with real, coherent, LLM-authored Markdown
    content (not placeholders) — **direct, live confirmation this round's
    fix (`internal/reporter.WritePlanningArtifact` + `cmd/tide-push`'s third
    stage-envelopes fallback) works end-to-end against a real Anthropic
    dispatch.**

  What still fails LEG 3 as the driver script currently checks it:
  `hack/scripts/conformance-provider.sh`'s LEG 3 assertion does
  `git ls-remote <remote> tide/wt-<task-uid>` — but `tide/wt-<uid>` is a
  branch LOCAL to the shared bare repo on the PVC (created by `git worktree
  add -b tide/wt-<uid>` and merged in-place by `pkg/git.IntegrateTaskBranches`,
  which operates entirely within `bareRepoPath` — see `cmd/tide-push/main.go:944-945`).
  Only the MERGED run branch is ever pushed to the remote; the per-task
  `tide/wt-<uid>` branch is never intended to reach origin by the product's
  own design. **This is NOT new**: git archaeology confirms LEG 3's
  `git ls-remote` check has failed on EVERY prior live run of this fixture
  (`2d9cf383`, plan 63-09's Task 3: "this branch was NEVER pushed to the
  git-http-server remote... a local-only, never-pushed branch does not
  satisfy the leg as written — recorded FAIL, not weakened"; `2b4b8080`,
  63-14-relap: confirmed the same commit content via direct PVC inspection,
  "bypassing the driver's remote-only check"). Recommended follow-up
  (a dedicated plan, not a `/gsd-quick`/`/gsd-debug` — this is a fix-shape
  decision about what LEG 3 should assert, not a bug fix): change LEG 3's
  evidence-gathering to verify the pushed RUN branch's tree contains the
  Task's declared output files with the right content (the same check this
  record's evidence note above performs by hand), rather than checking for
  a remote ref the product never creates.
