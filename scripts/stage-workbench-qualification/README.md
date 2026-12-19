# Stage workbench qualification — A13–A16

Browser drivers for the read-only workbench procedures in
`docs/design/tide-reimagined/current-acceptance.md`:

| Script | Procedure |
| --- | --- |
| `a13-selection.mjs` | A13 — selection, identity and history navigation |
| `a14-resilience.mjs` | A14 — late responses, disconnects, missing Pods and scroll retention together |
| `a15-inventory-streams.mjs` | A15 — live dispatch inventory (2d8d0440 handler) and complete streams |
| `a16-accounting-handoff.mjs` | A16 — accounting, attribution, artifacts and approval handoffs |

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
| `--out` | Output directory. Each driver writes `<out>/<a13|a14|a15|a16>/`. |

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
```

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
    "replaced": { "kind", "name", "oldUid", "newUid" },  // a scope deleted and recreated with the same name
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
- `collision:synthetic:*`, `collision:replaced-old:*`, `collision:replaced-new:*` — a same-name link with a fabricated or replaced UID shows "Resource absent from this snapshot" and selects nothing; the new UID selects the replacement.
- `collision:project-link-stale-uid`, `collision:project-exact-stale-uid` — stale Project UIDs are refused with the identity.ts and useProjectSnapshot errors.
- `width:{1440,1280,390}` — the Task deep link at each width without horizontal overflow.

### A14 — `a14-resilience.mjs`

- `late:held-project-a`, `late:switched-to-b`, `late:held-reads-resolved`, `late:run-summary`, `late:selection-identity`, `late:activity-identity`, `late:roster-no-project-a-sources`, `late:no-cross-run-error`, `late:back-to-a` — Project A reads are held by Fetch interception while the selector switches to B; after release, nothing from A reaches B's summary, selection, activity, roster or budget; Back restores A.
- `abort:{roster,activity}:{surfaced,recovered}` — an aborted read shows an unavailable state, then the next poll recovers.
- `delay:budget-retained` — a held budget read keeps the last accounting rendered without an error.
- `sse:live-before-disconnect`, `sse:disconnect-surfaced`, `sse:auto-reconnected`, `sse:no-duplicate-lines-after-reconnect`, `sse:manual-reconnect-retails` — offline emulation drops the live stream; the state shows reconnecting; a new exact stream opens; the buffer holds no duplicated lines; Reconnect re-tails with retained lines equal to new frames.
- `missing-pod:{source-error,no-retry-loop,workbench-usable,replaced-uid-refused}` — a deleted Pod and a live Pod name with a fabricated UID each end in Source error, with one request and no retry loop.
- `scroll:<width>:<pane>`, `scroll:log-viewport` — pane scroll offsets survive Refresh and a 5-second poll at each width; an unfollowed log viewport stays put.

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

## Not covered

- **Rescope handoff text.** `/workbench` renders no rescope command; the only rescope commands live in `components/OversightSection.tsx`, which nothing mounts.
- **Late responses applied after a Project switch.** Every workbench read uses an `AbortController`, so switching Projects cancels held reads before they can deliver. A14 records each held read as canceled or delivered and asserts that nothing from Project A appears.
- **Scroll offsets across a full page reload.** The workbench persists layout and pins, not scroll offsets. A14 checks retention across Refresh and polling.
- **Artifact link targets.** A16 checks provenance (commit, path, digest, source UID). It does not follow external links in rendered Markdown.

## Offline checks

```sh
D=scripts/stage-workbench-qualification
for f in $D/*.mjs $D/lib/*.mjs $D/test/*.mjs; do node --check "$f"; done
node --test $D/test/*.test.mjs
```

`test/contract.test.mjs` confirms that every selector, aria label, text and API
route the drivers rely on still exists in the frontend and router source
(`lib/probes.mjs` `SOURCE_CONTRACT`).
