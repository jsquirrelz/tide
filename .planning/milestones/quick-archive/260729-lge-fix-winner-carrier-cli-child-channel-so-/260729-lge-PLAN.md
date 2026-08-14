---
phase: 260729-lge
plan: 01
type: execute
wave: 1
depends_on: []
files_modified:
  - internal/subagent/anthropic/subagent.go
  - internal/subagent/anthropic/childcrd_worktree_lift_test.go
autonomous: true
requirements: [WINNER-CARRY-CLI-CHILD-CHANNEL]

must_haves:
  truths:
    - "A write-capable rung planner sibling that commits children/*.json into its worktree emits an out.json whose ChildCRDs carries those children."
    - "The lifted envelope satisfies len(ChildCRDs)==ChildCount (pkg/dispatch.IsEnvelopeComplete returns true)."
    - "When the envelopes-dir children channel is already non-empty, no worktree double-lift occurs."
    - "An ordinary hierarchy planner (Rung=='') never lifts from a worktree; its envelopes-dir channel is byte-for-byte unchanged."
    - "Executor dispatches (Role=='executor') never enter the child-handoff block and remain zero-children."
  artifacts:
    - path: internal/subagent/anthropic/subagent.go
      provides: "Worktree-lift fallback in the planner child-handoff block"
      contains: "IsRepoWriteCapable"
    - path: internal/subagent/anthropic/childcrd_worktree_lift_test.go
      provides: "Regression test: lift fires, no double-lift, ordinary planner no-lift, invariant holds"
      contains: "IsEnvelopeComplete"
  key_links:
    - from: "internal/subagent/anthropic/subagent.go (planner block)"
      to: "worktrees/<TaskUID>/children"
      via: "readChildCRDs fallback when envelope channel empty AND write-capable"
      pattern: "worktrees.*children"
    - from: "lifted out.ChildCRDs"
      to: "out.ChildCount"
      via: "out.ChildCount = len(children) inside the lift branch"
      pattern: "ChildCount = len"
---

<objective>
Root-fix the confirmed winner-carrier defect from Phase 57 / plan 57-15 lap 4: the
plan-rung shadow-pair winner-carrier cannot materialize a CLI-sibling winner because
the CLI (Claude Code) sibling commits its plan decomposition as git-committed
`children/*.json` on its own `tide/wt-<uid>` worktree branch, but its envelope
`out.json` carries EMPTY `ChildCRDs`. The `--winner-carry --require-children` reporter
reads the winner's children from the envelope `ChildCRDs` ONLY, so it trips the
guardrail, the Job hits BackoffLimitExceeded, `ensureRungWinnerCarried` returns
`carryFailedEmpty`, and the reduce fails `WinnerCarriedNothing` on EVERY plan-rung
shadow-pair (pickQuorumWinner deterministically picks index-0 = the CLI reference).

Fix (shape B, targeted at the true assembly point): the CLI-path envelope assembler in
`internal/subagent/anthropic/subagent.go` populates `EnvelopeOut.ChildCRDs` from the
sibling's committed worktree `children/*.json` when the agent itself did not emit
children into the envelope channel. This unifies the child channel at the source so the
reporter, floor evaluator, and winner-carrier all see a git-emitting winner uniformly —
no per-consumer special-casing.

Purpose: unblock the 57-15 billable proof re-lap; close the "wired but never ran the
shipped path" defect class this milestone keeps hitting.
Output: worktree-lift fallback in the planner child-handoff block + a regression test.
</objective>

<investigation_result>
CONFIRMED before committing to shape B (per the task's mandate):

- `internal/harness/envelope_io.go` is ONLY the serializer — `WriteEnvelopeOut(path, out)`
  takes an already-assembled `EnvelopeOut`. It is NOT where `ChildCRDs` is populated, so it
  is NOT the fix site. (This is the "trace to the actual assembler" branch of the task.)
- The actual CLI-path assembler is `internal/subagent/anthropic/subagent.go` `Run()`. The
  child channel is populated in the `if in.Role == "planner"` block (currently L465–483):
  `children, _ := readChildCRDs(filepath.Join(eventsDir, "children"), relPrefix); out.ChildCRDs = children`
  where `eventsDir = filepath.Join(a.opts.WorkspaceRoot, "envelopes", in.TaskUID)`.
- THE DIVERGENCE: a write-capable rung sibling has its subprocess cwd set to its worktree
  (L327–332, gated on `in.IsRepoWriteCapable()`), and the rung template makes it write +
  git-commit `children/*.json` INTO `<workspaceRoot>/worktrees/<TaskUID>/children/`. But
  `readChildCRDs` only ever scans `<eventsDir>/children` = `envelopes/<uid>/children`, which
  is empty for that sibling → `out.ChildCRDs = nil`. This matches the lap-4 runtime evidence
  exactly (s0 committed 3 valid `kind:Task` children to `worktrees/<uid>/children/`, envelope
  `childCount: null`, `ChildCRDs: []`).
- `readChildCRDs` already enforces the child-Kind allowlist, traversal defense, and
  name-required guards, so reusing it for the worktree read gives the lifted children the
  SAME validation as envelope children (security-positive, no new attack surface).

Shape B is implementable at this site. Alternatives A/C (lap4-DEFECT.md §"Candidate fix
shapes") are not needed.
</investigation_result>

<execution_context>
@$HOME/.claude/get-shit-done/workflows/execute-plan.md
@$HOME/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@.planning/STATE.md
@.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/lap4-DEFECT.md

<interfaces>
<!-- Contracts the executor needs. Extracted from the codebase — no exploration required. -->

From internal/subagent/anthropic/subagent.go (the fix site, current shape):
```go
// eventsDir := filepath.Join(a.opts.WorkspaceRoot, "envelopes", in.TaskUID)
// cmd.Dir gate already present at ~L327:
if in.IsRepoWriteCapable() {
    worktreeDir := filepath.Join(a.opts.WorkspaceRoot, "worktrees", in.TaskUID)
    if fi, statErr := os.Stat(worktreeDir); statErr == nil && fi.IsDir() {
        cmd.Dir = worktreeDir
    }
}
// ...
// planner child-handoff block (~L465–483), the code to change:
if in.Role == "planner" {
    relPrefix := filepath.Join("envelopes", in.TaskUID, "children")
    children, readErr := readChildCRDs(filepath.Join(eventsDir, "children"), relPrefix)
    if readErr != nil {
        out.ExitCode = 1
        out.Reason = fmt.Sprintf("read child CRDs: %s", truncate(readErr.Error(), 256))
        out.TerminalReason = pkgdispatch.TerminalReasonInvalidOutput
        return out, nil
    }
    out.ChildCRDs = children
}
```

From pkg/dispatch/envelope.go:
```go
type EnvelopeOut struct {
    // ...
    ChildCRDs  []ChildCRDSpec `json:"childCRDs,omitempty"`
    ChildCount int            `json:"childCount,omitempty"`
}
// Completeness invariant the winner-carry + import path checks:
func IsEnvelopeComplete(env EnvelopeOut) bool // ExitCode==0 && len(ChildCRDs)==ChildCount

// EnvelopeIn.IsRepoWriteCapable(): Role=="executor" || Rung != "".
// Inside Role=="planner" it reduces to Rung != "" — the rung shadow-pair sibling.
```

From internal/subagent/anthropic/subagent.go — readChildCRDs signature (reuse verbatim):
```go
func readChildCRDs(childrenDir, relPrefix string) ([]pkgdispatch.ChildCRDSpec, error)
// - missing dir → (nil, nil) (degrade-not-fail)
// - enforces childKindAllowlist, traversal defense, name-required
// - stamps SourcePath = filepath.Join(relPrefix, <file>.json) on each child
```

From internal/subagent/anthropic tests (helpers to reuse in the new test file):
```go
func envelopeFixture(uid string) pkgdispatch.EnvelopeIn        // Role=="executor", Level=="task" by default
func newFakeExecAnthropic(t, workspaceRoot, fixtureContent) *Anthropic // fakes claude via `bash -c 'cat fixture'`
func writeChild(t, childrenDir, name, body string)            // writes one child JSON (childcrd_read_test.go)
const fixtureStreamJSON = ...                                  // canned exit-0 stream-json
// Rung-sibling shape (from TestRun_Dir): in.Role="planner"; in.Level="plan"; in.Rung="plan"
```
</interfaces>
</context>

<tasks>

<task type="auto">
  <name>Task 1: Add failing regression test for the worktree child-CRD lift (RED)</name>
  <files>internal/subagent/anthropic/childcrd_worktree_lift_test.go</files>
  <behavior>
    - LIFT FIRES: a write-capable rung planner (Role="planner", Level="plan", Rung="plan")
      with children committed to `<workspaceRoot>/worktrees/<uid>/children/*.json` and NO
      `envelopes/<uid>/children/` dir → out.ChildCRDs carries those children (correct count,
      names, kinds), each SourcePath prefixed `worktrees/<uid>/children/`, out.ChildCount ==
      len(out.ChildCRDs), and pkgdispatch.IsEnvelopeComplete(out) == true.
    - NO DOUBLE-LIFT: same rung sibling but with children ALSO present in
      `envelopes/<uid>/children/` → out.ChildCRDs comes from the envelopes channel only
      (len == envelopes count; a worktree-only child name is absent) — the len(children)==0
      short-circuit prevents any append/double-count.
    - ORDINARY PLANNER NO-LIFT: Role="planner", Rung="" with children present ONLY under
      `worktrees/<uid>/children/` → out.ChildCRDs is empty (IsRepoWriteCapable()==false, so
      the envelopes-dir channel is authoritative and unchanged; D-A4 invariant intact).
  </behavior>
  <action>
Create `internal/subagent/anthropic/childcrd_worktree_lift_test.go` (package `anthropic`).
Model the harness on subagent_test.go: build the runner with `newFakeExecAnthropic(t, tmp,
fixtureStreamJSON)` so the faked claude exits 0 without touching the filesystem, then write
the child fixtures manually with the existing `writeChild` helper (from childcrd_read_test.go)
so the test controls exactly which channel is populated. Base each envelope on
`envelopeFixture(uid)` and set the rung shape `in.Role="planner"; in.Level="plan";
in.Rung="plan"` (matching TestRun_Dir's rung sibling). Create `<tmp>/worktrees/<uid>` so the
cmd.Dir gate is realistic (the faked exec ignores cwd; the lift reads the dir directly).

Write the three sub-tests from the behavior block. For the LIFT-FIRES case write two valid
`kind:Task` children into `<tmp>/worktrees/<uid>/children/` (e.g. task-01/task-02) and leave
`<tmp>/envelopes/<uid>/children/` absent; assert len==2, ordered names, SourcePath begins
`worktrees/<uid>/children/`, out.ChildCount==len(out.ChildCRDs), and
`pkgdispatch.IsEnvelopeComplete(out)`. For NO-DOUBLE-LIFT write distinct children into BOTH
dirs and assert only the envelopes-dir children surface. For ORDINARY-NO-LIFT set Rung="" and
assert out.ChildCRDs is empty.

Assert Kind allowlist reuse implicitly by using only Task children (valid) — do not add a
disallowed-Kind case here (childcrd_read_test.go already covers readChildCRDs's guards; this
file proves the lift wiring, not re-proving readChildCRDs). Run to confirm the LIFT-FIRES and
NO-DOUBLE-LIFT cases FAIL against current code (current code never reads the worktree, so
out.ChildCRDs is empty for LIFT-FIRES) — this is the RED baseline.
  </action>
  <verify>
    <automated>go test ./internal/subagent/anthropic/ -run TestRun_WorktreeChildLift -count=1</automated>
  </verify>
  <done>New test file compiles and runs; the LIFT-FIRES and NO-DOUBLE-LIFT sub-tests FAIL against unmodified subagent.go (RED); ORDINARY-NO-LIFT passes (behavior already correct today).</done>
</task>

<task type="auto">
  <name>Task 2: Implement the worktree child-CRD lift in the CLI-path assembler (GREEN)</name>
  <files>internal/subagent/anthropic/subagent.go</files>
  <action>
In the existing `if in.Role == "planner"` block (currently ~L465–483), after the `readErr`
handling and BEFORE `out.ChildCRDs = children`, insert a worktree-lift fallback:

  if len(children) == 0 && in.IsRepoWriteCapable() {
      wtRelPrefix := filepath.Join("worktrees", in.TaskUID, "children")
      wtChildren, wtErr := readChildCRDs(filepath.Join(a.opts.WorkspaceRoot, "worktrees", in.TaskUID, "children"), wtRelPrefix)
      if wtErr != nil {
          out.ExitCode = 1
          out.Reason = fmt.Sprintf("read worktree child CRDs: %s", truncate(wtErr.Error(), 256))
          out.TerminalReason = pkgdispatch.TerminalReasonInvalidOutput
          return out, nil
      }
      children = wtChildren
      out.ChildCount = len(children) // preserve len(ChildCRDs)==ChildCount for the winner-carry + import consumers (IsEnvelopeComplete)
  }
  out.ChildCRDs = children

Gate rationale to encode in the comment (concise, matching the file's voice): a write-capable
rung sibling had cmd.Dir pointed at its worktree above and commits children INTO
`worktrees/<uid>/children/`, not the envelopes dir — lift them into ChildCRDs so out.json is
uniform across images. Reuse the SAME `readChildCRDs` so the Kind allowlist + traversal
defense apply identically. Fire ONLY when the envelope channel came up empty
(`len(children)==0`) so an ordinary CLI planner never double-lifts, and ONLY for a
write-capable dispatch via `in.IsRepoWriteCapable()` — the single shared predicate (matching
the cmd.Dir gate at ~L327), never a locally re-spelled `Role=="executor" || Rung!=""`. Inside
`Role=="planner"` this reduces to `Rung != ""` (the rung shadow-pair sibling); an ordinary
hierarchy planner keeps the envelopes-dir channel (D-A4 intact) and an executor never reaches
this block. Stamp ChildCount only on the lift branch — leave the ordinary path's ChildCount
behavior byte-for-byte unchanged (zero regression risk to existing tidepool/succession
gating). A missing worktree children dir yields (nil,nil) → ChildCRDs stays empty, which the
reporter's `--require-children` then fails loudly on (correct "carried nothing" surface), same
degrade-not-fail posture as the cmd.Dir gate.
  </action>
  <verify>
    <automated>go build ./... && go test ./internal/subagent/anthropic/ -count=1</automated>
  </verify>
  <done>The whole repo builds; the full internal/subagent/anthropic package test suite passes, including all three TestRun_WorktreeChildLift sub-tests (GREEN); no other test in the package regresses.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

| Boundary | Description |
|----------|-------------|
| model output → cluster CRD graph | The planner subprocess's committed `children/*.json` become server-side CRDs via the reporter; the subagent pod has zero K8s verbs, so these files are the only channel in. |

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-lge-01 | Tampering/Elevation | worktree-lift in subagent.go planner block | mitigate | The lift reuses `readChildCRDs`, which already enforces the child-Kind allowlist (Milestone/Phase/Plan/Task/Wave only), traversal/symlink defense, and name-required — worktree children get the SAME validation as envelope children; the controller re-enforces the allowlist at materialize time. No new bypass. |
| T-lge-02 | Spoofing (channel confusion) | double-lift / cross-sibling child bleed | mitigate | Lift is gated on `len(children)==0` (envelope channel empty) AND `IsRepoWriteCapable()`, and reads ONLY `worktrees/<in.TaskUID>/children` (the dispatch's own per-Task worktree) — cannot pull another sibling's children. |
| T-lge-SC | Tampering | package installs | accept | No new dependencies; pure Go stdlib edit in an existing package. |
</threat_model>

<verification>
Repo builds (`go build ./...`). The affected package `internal/subagent/anthropic` tests
pass in full (`go test ./internal/subagent/anthropic/ -count=1`), covering: lift fires for a
write-capable rung sibling, no double-lift when the envelope channel is populated, ordinary
planner never lifts, and `IsEnvelopeComplete` holds on the lifted envelope. No live-cluster
step in this quick — the 57-15 billable re-lap (dispatch against a rebuilt
`tide-claude-subagent` image) is the downstream proof, owned by re-lapping 57-15, not by this
fix plan.
</verification>

<success_criteria>
- `internal/subagent/anthropic/subagent.go`: the `Role=="planner"` block reads worktree
  children when the envelope channel is empty AND the dispatch is write-capable, stamping
  `out.ChildCount = len(children)` on that branch.
- `go build ./...` succeeds.
- `go test ./internal/subagent/anthropic/ -count=1` is green, including all three
  `TestRun_WorktreeChildLift` sub-tests.
- LangGraph / direct-emit path unregressed: no lift when `len(children) != 0`.
- Executor and ordinary-planner paths byte-for-byte unchanged (no lift; Rung=="" /
  Role=="executor" never fire the branch).
</success_criteria>

<output>
Create `.planning/quick/260729-lge-fix-winner-carrier-cli-child-channel-so-/260729-lge-SUMMARY.md` when done.
</output>
