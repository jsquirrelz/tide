# Stage workbench qualification — A13–A16 and A18

Browser drivers for the read-only workbench procedures in
`docs/design/tide-reimagined/current-acceptance.md`:

| Script | Procedure |
| --- | --- |
| `a13-selection.mjs` | A13 — selection, identity and history navigation |
| `a14-resilience.mjs` | A14 — late responses, disconnects, missing Pods and scroll retention together |
| `a15-inventory-streams.mjs` | A15 — live dispatch inventory (2d8d0440 handler) and complete streams |
| `a16-accounting-handoff.mjs` | A16 — accounting, attribution, artifacts and approval handoffs |
| `a18-continuity.mjs` | A18 browser continuity — legacy links, graph, panels and workbench scopes beside Stage Projects |
| `observations.py` | Writes each driver's observations from controller state through `kubectl` |

Each driver opens one disposable Chrome browser context over the DevTools
protocol, drives `/workbench` through a dashboard port-forward, and checks the
rendered values against an observations file the run wrote from controller
state. The browser stays read-only. Every request whose method is not `GET` or
`HEAD` fails the page it occurred on.

## Inputs

| Flag | Meaning |
| --- | --- |
| `--dashboard-url` | Dashboard port-forward, e.g. `http://127.0.0.1:49775`. Loopback only. |
| `--debug-port` | Chrome's `--remote-debugging-port` on `127.0.0.1`. |
| `--observations` | Expected-state JSON written by the run (schema below). |
| `--out` | Output directory. Each driver writes `<out>/<a13|a14|a15|a16|a18>/`. |

Start Chrome yourself, bound to loopback, with a throwaway profile:

```sh
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new \
  --remote-debugging-address=127.0.0.1 --remote-debugging-port=49772 \
  --user-data-dir="$(mktemp -d)" --lang=en-US about:blank &
```

`--lang=en-US` matters: A16 parses the token count rendered with
`toLocaleString()`.

## Run

From the repository root, one driver at a time (Node 22+, no dependencies):

```sh
D=scripts/stage-workbench-qualification
ARGS="--dashboard-url http://127.0.0.1:49775 --debug-port 49772 --observations $RUN/observations.json --out $RUN/workbench"
node $D/a13-selection.mjs $ARGS
node $D/a14-resilience.mjs $ARGS          # while liveDispatch's Pod is Running
node $D/a15-inventory-streams.mjs $ARGS   # after every logged Pod has exited
node $D/a16-accounting-handoff.mjs $ARGS
node $D/a18-continuity.mjs $ARGS
```

`observations.py` writes one file per procedure, so each driver gets its own
`--observations`. The live sequence below names them.

Each prints one JSON line:
`{"procedure","verdict","passed","failed","errors":[first failing check ids],"httpErrors","exceptions","mutations"}`.
Exit status: `0` PASS, `1` FAIL, `2` bad arguments or unreadable observations.

Outputs per driver: `report.json` (every check with `verdict`, `observed`,
`expected`, optional `note`; plus all mutations, HTTP errors and screenshot
paths) and PNG screenshots at 1440, 1280 and 390 pixels. Log text never leaves
the browser: stream checks report counts, SHA-256 digests and indices only.

## Verdict rules

- Every check records the observed value. A value that could not be observed is
  recorded as `"unobservable"` and fails.
- A missing observation field fails as `inputs:<field>` and the browser is not
  opened.
- Every phase adds `read-only:<phase>` (zero non-GET/HEAD requests),
  `http:<phase>` (no same-origin HTTP status ≥ 400 beyond the phase's declared
  allowance) and the run adds `exceptions` (zero uncaught page exceptions).
- The verdict is PASS only if every check passed.

## Observations schema

`observations.example.json` is a complete, valid example. Field sources:

```jsonc
{
  "project": { "name", "namespace", "uid" },            // kubectl get project -o json
  "a13": {
    "targets": [{ "kind": "Stage"|"Task", "name", "uid", "title"? }], // ≥1 Stage and ≥1 Task; title = spec title if set
    "titleChanges": [{ "uid", "title" }]?,               // scopes whose title changed during the run
    "replaced": { "kind", "name", "oldUid", "newUid" },  // a scope deleted and recreated with the same name;
                                                         // kind "Project" means obs.project itself, newUid = project.uid
    "maxEvents": 40?                                     // cap on activity events clicked
  },
  "a14": {
    "otherProject": { "name", "namespace", "uid" },     // a second live Project run
    "liveDispatch": { "owner": {kind,name,uid}, "job", "jobUid", "pod", "podUid", "container" }, // Pod Running at start
    "missingPod":   { "owner": {kind,name,uid}, "job", "jobUid", "pod", "podUid", "container" }  // Pod already deleted (TTL/GC)
  },
  "a15": {
    "pollCycles": 4?, "streamTimeoutMs": 30000?,
    "requiredRoles": ["executor","planner","reducer","reporter","verifier"]?, // default: roles in dispatches
    "dispatches": [{
      "jobName", "jobUid", "owner": { "kind", "name", "uid" }, // Job controller owner
      "role", "attempt"?, "archived": bool, "settledCents"?,   // archived = TTL-expired, known from receipts
      "pods": [{ "name", "uid", "phase"?, "containers"? }],
      "log"?: { "container", "pod"?, "terminal": true, "lines": N,
                "sha256": "<hex of lines joined by \\n>" | "lineDigests": ["<hex per line>"] }
    }],
    "eventUids": ["<Kubernetes Event UID>"]?
  },
  "a16": {
    "actor": "qualification-observer"?,
    "projectStatus": { "costSpentCents", "unknownCostDispatches", "tokensSpent", "reservedCents"?, "explicitCapCents"? }, // Project .status.budget / .spec.budget
    "receipts": [{ "id", "role", "cents" }],             // settled receipts; role ∈ planner, planningReview, reducer, planning, executor, taskCheck, outcome
    "scopes": [{
      "kind", "name", "uid",
      "envelopes"?: [{ "kind", "name", "uid", "allocatedCents", "settledCents", "reservedCents", "headroomCents", "holds"? }],
      "artifacts"?: [{ "path", "commit", "sha256", "sourceUID" }],
      "handoff"?: { "command", "actorRequired" } | { "unavailableReason" },
      "revisionApproval"?: "matching" | "stale or mismatched" | "not recorded"
    }]
  },
  "a18": {
    "legacyProjects": [{ "name", "namespace", "uid",
      "scopes": [{ "kind": "Milestone"|"Phase"|"Plan"|"Task", "name", "uid" }],   // dashboard membership, legacy branch
      "plans": [{ "name", "uid", "tasks": ["<Task name>"] }] }],                  // ≥1 Plan with ≥1 Task
    "stageProjects": [{ "name", "namespace", "uid" }]                              // same namespace, topologyMode stages
  }
}
```

Stream expectations must match what the server sends: the dispatch-log handler
opens `pods/log` with `timestamps=true` and `tailLines=200`, so compute them from
`kubectl logs <pod> -c <container> --timestamps --tail=200` after the Pod exits.
The approval command is the controller's quoted
`tide approve stage/<name> --namespace … --generation …` form; record it
from the Stage at the same generation and pending revision the browser will read.

## Checks

### A13 — `a13-selection.mjs`

- `deep-link:<kind>/<name>:{url,status,tree,panes-follow}` — Project, every Stage and Task opened by UID keeps its URL identity, announces `kind/name` with its Resource UID, selects exactly one tree item with the expected title, and every unpinned pane follows it.
- `titles:every-scope`, `titles:changed:<uid>` — tree titles equal native titles from `/scopes`; changed titles render on the same UID.
- `history:select|back-to|forward-to:<scope>` — tree selection pushes history; Back and Forward restore each exact UID and selection.
- `roles:rows`, `roles:<role>:<job>`, `roles:<job>:back`, `roles:covered` — every inventory row (every role) selects its exact Job and owner, and Back returns to the Project.
- `events:snapshot`, `events:<i>:<reason>:{scope,source}` — with activity paused, every event selects its exact scope and, where complete, its exact Job/Pod/container.
- `refresh:selection`, `refresh:pin` — selection and a pinned pane survive reload.
- `collision:synthetic:*`, `collision:replaced-old:*`, `collision:replaced-new:*` — a same-name link with a fabricated or replaced UID shows "Resource absent from this snapshot" and selects nothing; the new UID selects the replacement. A replaced Project (`replaced.kind` `Project`) is checked as a run identity instead: its old UID ends in "Project identity changed" (`replaced-old`) and "Project UID does not match the run in inventory" (`replaced-old-link`), and the current UID selects the root.
- `collision:project-link-stale-uid`, `collision:project-exact-stale-uid` — stale Project UIDs are refused with the identity.ts and useProjectSnapshot errors.
- `width:{1440,1280,390}` — the Task deep link at each width without horizontal overflow.

A selection has settled once the Project snapshot has rendered (`lib/checks.mjs` `selectionSettled`): the URL and the announced `kind/name` appear before it does, while the status still reads "Scope inventory unavailable".

### A14 — `a14-resilience.mjs`

- `late:held-project-a`, `late:switched-to-b`, `late:held-reads-resolved`, `late:run-summary`, `late:selection-identity`, `late:activity-identity`, `late:roster-no-project-a-sources`, `late:no-cross-run-error`, `late:back-to-a` — Project A reads are held by Fetch interception while the selector switches to B; after release, nothing from A reaches B's summary, selection, activity, roster or budget; Back restores A.
- `abort:{roster,activity}:{surfaced,recovered}` — an aborted read shows an unavailable state, then the next poll recovers. Every hold or abort lasts one step: releasing the held reads reopens the gate, and `late:back-to-a` requires Project A's roster to render again.
- `delay:budget-retained` — a held budget read keeps the last accounting rendered without an error.
- `sse:live-before-disconnect`, `sse:disconnect-surfaced`, `sse:auto-reconnected`, `sse:no-duplicate-lines-after-reconnect`, `sse:manual-reconnect-retails` — the driver reaches the dashboard through a loopback TCP relay (`lib/proxy.mjs`) and resets every connection on it, the live stream included, refusing new ones for two seconds; the state shows reconnecting; a new exact stream opens; the buffer holds no duplicated lines; Reconnect re-tails with retained lines equal to new frames. Chrome's offline emulation cannot drop the stream: it fails new requests but leaves an established EventSource connected.
- `missing-pod:{source-error,no-retry-loop,workbench-usable,replaced-uid-refused}` — a deleted Pod and a live Pod name with a fabricated UID each end in Source error, with one request and no retry loop.
- `scroll:<width>:<pane>`, `scroll:log-viewport` — pane scroll offsets survive Refresh and a 5-second poll at each width; an unfollowed log viewport stays put. The log check uses the first exact Project A source whose log overflows its viewport (the live dispatch, then each Pod in `/dispatches`), and is unobservable when none does.

### A15 — `a15-inventory-streams.mjs`

- `inventory:no-conflict` — at least `pollCycles` inventory reads, all HTTP 200 (no 409 conflict, no 503 unavailable authority).
- `inventory:identity`, `inventory:api-matches-cluster`, `inventory:coverage`, `inventory:roles`, `inventory:retries`, `inventory:expired-archived` — the response matches every Job, owner, role, attempt, settlement and Pod; archived history is covered; required roles (including reducers and reporters) are present.
- `roster:{1440,1280,390}` — rendered count, rows, archived rows without Pod buttons, and Pod sources equal the recorded state.
- `stream:<role>:<pod>/<container>:{ordered,rendered,complete,ended}` — each exact stream's frames are timestamp-ordered, rendered once each, equal the recorded tail by digest (first mismatch index reported), and end with `ended`.
- `activity:{ordered,paused,rendered,expected-events}` — events newest-first, rendered once in API order, and every recorded Event UID present.

### A16 — `a16-accounting-handoff.mjs`

- `layout:review` — the Review preset gives explorer, workflow, evidence, budget, deliverables and activity.
- `accounting:dom:*`, `accounting:api:*` — recorded, reserved, cap, unknown-cost and token figures equal Project status to the cent, in both the DOM and the `/budget` response.
- `attribution:role:<role>`, `attribution:unattributed`, `attribution:every-charge-once` — each role total equals its receipts; Unattributed equals status minus receipts; roles plus Unattributed equal recorded charges.
- `envelope:<scope>:<envelope>`, `envelope:<scope>:count` — selected and ancestor envelopes (allocation, settled, reserved, headroom, holds) match, each listed once.
- `artifacts:<scope>:<pane>:{state,<path>,http}` — evidence and deliverables panes show each recorded artifact's commit, SHA-256 and source UID, with every artifact read HTTP 200.
- `handoff:<scope>:{command,unavailable,revision-approval}` — the exact approval command after typing the actor, or the controller's unavailable reason, and the revision-approval state.
- `width:{1440,1280,390}` — recorded charges at each width without horizontal overflow.

### A18 — `a18-continuity.mjs`

- `coexistence:{legacy,stages}:<project>` — `/api/v1/projects` lists every recorded Project with its exact UID and topology.
- `legacy:<project>:picker-selected-one`, `legacy:<project>:graph:{Milestone,Phase,Plan}` — the legacy dashboard selects the Project and its planning graph shows each recorded node.
- `legacy-panel:<project>:<Kind>/<name>` — each Milestone, Phase and Plan node opens its own panel with an artifact state that is not an error.
- `legacy-link:#/plan/<plan>` — an old `#/plan/<name>` link, opened fresh (from `about:blank`, so it is a document load rather than a hash change), keeps its hash, reads the Plan with HTTP 200 and shows every recorded Task.
- `link:name-only:<project>`, `workbench:<project>:disclosure`, `deep-link:<project>:<Kind>/<name>:{url,status,tree}` — the name-only workbench link resolves the exact legacy UID; the explorer carries the legacy disclosure; every legacy scope opens by UID.
- `workbench:<stage>:stages` — each Stage Project of the same release still opens as a Stage run.
- `width:{1440,1280,390}` — a legacy Task deep link at each width without horizontal overflow, plus screenshots of the old Plan link.
- `event-streams:{legacy-panels:<project>,legacy-link:#/plan/<plan>,workbench:<width>}` — the page holds at most `MAX_EVENT_STREAMS` (4, the SPA's `MAX_SSE_CONNECTIONS`) open event streams, never two for one URL. Counted from the DevTools network log: `EventSource` requests of the current document that neither finished nor failed.

## Observations producer

`observations.py` (stdlib Python) reads one namespace through
`kubectl --kubeconfig --context` and writes the file a driver takes. Every
capture is a GET. It reproduces the dashboard's own membership rules
(`cmd/dashboard/api/dispatches.go`, `stage_scopes.go`) from the objects, never
from the dashboard's answers, so a dashboard defect cannot confirm itself.

| Subcommand | Writes | Reads |
| --- | --- | --- |
| `track --state DIR` | `DIR/track.json` | Samples Projects, Stages, Tasks, legacy kinds, Jobs and Pods every 5 s until `DIR/stop` exists. Waits for the namespace to appear; stops if its UID changes |
| `replace --state DIR --name N --manifest F [--collect]` | `DIR/created.json` | Creates Project `N` from `F`'s spec with label `tide-qualification-observer=<token>`, deletes it with a UID precondition, waits until it is gone and creates it again. `--collect` deletes only after the first instance runs a `subagent` Pod, records that Pod and waits until the garbage collector removes it |
| `retire --state DIR` | — | Deletes the recreated Project, only if its UID and label are the recorded ones |
| `a13 --state DIR --out F` | A13 | The recreated Project, its Stages and Tasks (Stage titles from `spec.title`) and `replaced` as `kind: Project` |
| `a14 --state DIR --out F --project A --other-project B [--job J] [--missing-replaced]` | A14 | The one running `subagent` container of A's dispatch Jobs, and the most recent dispatch Pod of A the tracker saw that is now gone, or with `--missing-replaced` the Pod `replace --collect` recorded |
| `a15 --state DIR --out F --project P` | A15 | Every listed Job with owner, role, attempt and Pods; archived rows from tracked settled receipts whose Job is gone; per-line SHA-256 of `kubectl logs --timestamps --tail=200` for each exited `subagent` container; activity Event UIDs |
| `a16 --state DIR --out F --project P` | A16 | Project budget, receipts by role, Stage envelopes, CR-pinned artifacts, approval handoff and revision approval per Stage and Task |
| `a18 --out F --legacy L --stage S` | A18 | Legacy hierarchies by UID, each Plan's Tasks, and the Stage Projects |

Exit status `0` wrote the file, `1` refused (one JSON line names the missing
fact; nothing is written), `2` bad arguments.

It refuses, rather than guesses, when:

- The tracker's first sample is later than the Project's creation, any two samples are more than 300 s apart, or its namespace UID differs. A finished dispatch Job lives at least its 600 s TTL, so 300 s samples see every Job.
- An execution slot skipped an attempt, was replaced before its settlement was seen, or changed a settled charge.
- Receipts of the current scopes do not sum to `status.budget.costSpentCents`, an unknown-cost dispatch exists or usage is pending.
- A planning strategy other than `single` is in effect: planner slot roles then live only in retained Git input.
- A logged Pod has not exited (A15), the next Job TTL expiry falls inside `--min-window` (A15, default 240 s), a Task's `loopStatus.costCents` differs from its receipts (A16), or a paid Job's reservation is not settled (A16).
- Zero or several running `subagent` containers match (A14), or no collected Pod was observed.
- `replace` finds the name taken, or any object at the recorded name whose UID or label differs. It never deletes anything else.

Two expectations rest on recorded rather than recomputed facts. The approval
handoff and revision approval use the Stage's sealed `effectivePolicyDigest`
where the dashboard recomputes it from ancestry policy; they differ only if a
policy changed after admission, and then the check fails rather than passes.
Artifacts are the references the CR pins; Git-only acceptance rows are not
reproduced, and a path pinned twice with different references is left out.

Rejected alternatives:

- **Reading receipts from the retained Git repository.** It lives on the
  workspace PVC; the dashboard image is distroless and reading it would need a
  new Pod, a write. The tracker sees the same receipts as settled status slots.
- **Reading the dashboard's own `/dispatches` or `/budget`.** The checks would
  compare the dashboard with itself.
- **Replacing a Stage or Task.** Their names are digests of the Project UID and
  revision (`internal/stage/objects.go` `pendingChildName`), so no run ever
  reuses one, and a hand-made Stage would be reconciled. Only a Project name is
  reused, so A13 replaces the Project and checks it as a run identity.

## Live sequence on the rollback host

Host: the A18/A19 rollback run (`../stage-rollback-qualification/qualify.py`).
Its one namespace holds legacy and Stage Projects under the namespace-scoped
dashboard, and `--workbench-hold DIR` pauses it before the last legacy release:
the last legacy executor is held, every Stage Project has settled, and both
switches are on. The hold ends when `DIR/resume` exists, or after `seconds` from
`holding.json` (at most 40 minutes);
it never decides the rollback verdict. The A02 kit has one Project per
namespace, so it cannot host A14.

```sh
D=$DRV/stage-workbench-qualification; NS=tide-rb-$R8; WB=$SP/wb-$R8
K=(--kubeconfig $KC --context $CTX --namespace $NS)
mkdir -p $WB/hold $WB/out
# 1. Before qualify starts: the tracker must see every Project from its creation.
python3 $D/observations.py track "${K[@]}" --state $WB/state &
python3 $DRV/stage-rollback-qualification/qualify.py execute "${TARGET[@]}" --namespace $NS \
  "${IMAGES[@]}" --tide $S/tide --root $SP/rb-$R8 --workbench-hold $WB/hold &
# 2. When $WB/hold/holding.json appears (about 45-60 min in): browser and port-forward.
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --remote-debugging-address=127.0.0.1 \
  --remote-debugging-port=$DBG --user-data-dir="$(mktemp -d)" --lang=en-US about:blank &
kubectl --kubeconfig $KC --context $CTX -n $NS port-forward --address=127.0.0.1 service/$NS-dashboard $DP:80 &
ARGS="--dashboard-url http://127.0.0.1:$DP --debug-port $DBG --out $WB/out"
# 3. A13's Project starts first; it runs while the settled procedures below read.
python3 $D/observations.py replace "${K[@]}" --state $WB/state --name wb-replaced --manifest $SP/rb-$R8/stage-both-off.json --collect
python3 $D/observations.py a18 "${K[@]}" --out $WB/a18.json --legacy legacy-source --legacy legacy-running \
  --stage stage-imported --stage stage-dispatch-off --stage stage-both-off
node $D/a18-continuity.mjs $ARGS --observations $WB/a18.json
python3 $D/observations.py a16 "${K[@]}" --state $WB/state --out $WB/a16.json --project stage-imported
node $D/a16-accounting-handoff.mjs $ARGS --observations $WB/a16.json
python3 $D/observations.py a15 "${K[@]}" --state $WB/state --out $WB/a15.json --project stage-imported
node $D/a15-inventory-streams.mjs $ARGS --observations $WB/a15.json
# 4. A13 once wb-replaced is accepted (StageReady reason StageProjectAccepted).
python3 $D/observations.py a13 "${K[@]}" --state $WB/state --out $WB/a13.json
node $D/a13-selection.mjs $ARGS --observations $WB/a13.json
# 5. A14 while legacy-running's last executor is held.
python3 $D/observations.py a14 "${K[@]}" --state $WB/state --out $WB/a14.json \
  --project legacy-running --other-project stage-imported --missing-replaced
node $D/a14-resilience.mjs $ARGS --observations $WB/a14.json
# 6. Hand the namespace back, then let qualify finish and clean up.
python3 $D/observations.py retire "${K[@]}" --state $WB/state
touch $WB/hold/resume $WB/state/stop
```

Why this order:

- A16 and A15 read `stage-imported`, which settled before the hold. Dispatch
  Jobs keep their receipts, and so their Pods, for their source's lifetime
  (`internal/dispatch/podjob/jobspec.go`), and every manager start strips the
  TTL a legacy Job still carries (`internal/budget/receipt_retention.go`), so
  its inventory does not move under the driver.
- A13 needs `wb-replaced` admitted; it starts at the beginning of the hold so its
  run overlaps A18, A16 and A15.
- A14 needs a running Pod for the whole driver: `legacy-running`'s held executor
  runs until qualify releases it after the hold. For the same retention reason
  no live Project loses a dispatch Pod, so the collected Pod is the one the
  first `wb-replaced` instance took with it. `--collect` costs that instance's
  first dispatch, usually its planner. Its owner is not in A's snapshot, so the
  roster says the resource is absent, while the log pane still binds the URL's
  exact Pod (`LogConsole.tsx`), the scope status still names it, and the API
  refuses at the missing Job before ownership (`dispatch_logs.go`). A Pod that
  vanishes while its owner stays cannot arise in this build without deleting a
  controller-made Pod, which the producer never does.
- `retire` before `resume`: qualify's cleanup would delete `wb-replaced` too, but
  the producer removes what it created.

A refused capture prints the fact it lacks; fix the cause or wait, then repeat
the same command. Keep each `$WB/out/<procedure>/report.json`, the observations
files and `$WB/state/track.json` with the rollback evidence.

## Not covered

- **Rescope handoff text.** `/workbench` renders no rescope command; the only rescope commands live in `components/OversightSection.tsx`, which nothing mounts.
- **Late responses applied after a Project switch.** Every workbench read uses an `AbortController`, so switching Projects cancels held reads before they can deliver. A14 records each held read as canceled or delivered and asserts that nothing from Project A appears.
- **Scroll offsets across a full page reload.** The workbench persists layout and pins, not scroll offsets. A14 checks retention across Refresh and polling.
- **Artifact link targets.** A16 checks provenance (commit, path, digest, source UID). It does not follow external links in rendered Markdown.
- **Legacy approval and policy text.** A18 opens legacy panels and artifacts; it does not compare the legacy approval handoff or policy figures with controller state.
- **Git-only artifact rows.** Accepted-artifact and acceptance-record rows exist only in the retained repository; `observations.py` records the CR-pinned references.

## Offline checks

```sh
D=scripts/stage-workbench-qualification
for f in $D/*.mjs $D/lib/*.mjs $D/test/*.mjs; do node --check "$f"; done
node --test $D/test/*.test.mjs
(cd $D && python3 -B -m unittest -q test_observations)
```

`test/contract.test.mjs` confirms that every selector, aria label, text and API
route the drivers rely on still exists in the frontend and router source
(`lib/probes.mjs` `SOURCE_CONTRACT`).
