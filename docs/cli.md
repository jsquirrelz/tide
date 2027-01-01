# `tide` CLI

The `tide` CLI is the operator-facing entry point to a TIDE control plane.
It manages `Project` CRDs, streams Task pod logs, approves and replaces Stage
revisions, and inspects budget state — without ever requiring a
separate auth flow (it reuses the same kubeconfig as `kubectl`).

## Stage imports

Use `tide stage-import` to review a new run from retained Project work.
The source must be readable through the selected Kubernetes context.
Its recorded base or last pushed commit must match the review. The review,
root proposals and source history must be present in the local Git repository
and available from the destination Git base.

1. Commit a Stage child manifest for each proposed group of roots. Give each
   child a unique key. Use fresh planning and refer only to sibling keys.
2. Commit a [review document](design/tide-reimagined/stage-schema.md#rescope-cull-resume-and-import)
   with `apiVersion: tide.stage-import/v1`, the source Project and commit,
   artifacts, target, root proposals and mapping. Use the original Project UID
   as the source UID. Each mapping names one declared artifact and a target
   child key. Both `context` and `candidateOutput` supply historical inputs
   for new work and retain their declared use in the review.
3. Prepare a destination Project file with only name and namespace under
   metadata. Supply a matching goal in `spec.outcomePrompt`, the destination
   Git and provider credential references, and a budget. Pin the review as
   `spec.stageRootManifest` using its Git path, commit, SHA-256 and source UID.
   Omit status. The CLI sets Stage mode and pins the clone to that commit.
4. Run the review command. Inspect the resulting Project, provenance and
   expanded roots. Pass the exact `reviewSHA256` in a second invocation to
   create the reviewed Project.

```sh
tide stage-import --namespace team -f new-project.yaml --repository ./checkout
tide stage-import --namespace team -f new-project.yaml --repository ./checkout \
  --create "$REVIEW_SHA256"
```

Creation fails on changed inputs or an existing destination. No source
approval, status, spend or execution identity is copied. Candidate outputs
still need independent verification in the new run.

---

## 1. Install

Three install paths. Pick whichever matches your toolchain.

### 1.1 Krew (pending index submission)

[Krew](https://krew.sigs.k8s.io/) is the standard kubectl plugin distribution
channel. TIDE is **not yet in the krew index** — `kubectl krew install tide`
will not resolve until the submission is accepted. The manifest template lives
at `krew-plugins/tide.yaml`; once accepted, Krew will download the platform
tarball from the GitHub Release, verify its `sha256` against the manifest, and
place the binary at `~/.krew/bin/kubectl-tide`. Until then, use §1.2 or §1.3.
(`kubectl` discovers any binary named `kubectl-<verb>` on `$PATH` as a plugin,
so §1.2 + a rename gives you `kubectl tide ...` today.)

### 1.2 Standalone binary from GitHub Releases

If you do not use kubectl plugins, download the archive directly:

```bash
# Pick the right archive for your OS/arch. Release assets use the bare
# version (no v prefix) in the filename; the tag path keeps it.
TAG=v0.0.11
VER=${TAG#v}
OS=linux            # linux | darwin | windows
ARCH=amd64          # amd64 | arm64 (windows: amd64 only)
EXT=tar.gz          # tar.gz for linux/darwin; zip for windows

curl -LO "https://github.com/jsquirrelz/tide/releases/download/${TAG}/tide_${VER}_${OS}_${ARCH}.${EXT}"
tar -xzf "tide_${VER}_${OS}_${ARCH}.tar.gz"     # or `unzip` on windows
sudo mv tide /usr/local/bin/

tide --help
```

The archive ships with `tide` (or `tide.exe`) + `README.md`. Verify the
checksum against `checksums.txt` from the same Release before installing.

### 1.3 From source (Go toolchain required)

```bash
go install github.com/jsquirrelz/tide/cmd/tide@latest
tide --help
```

Pin to a tag (`@v0.1.0`) for reproducible builds. Note: `go install`
binaries report `tide version dev` (no ldflag injection); the GitHub
Release binaries report the actual version.

---

## 2. Invocation forms — `tide` vs `kubectl tide`

The same binary supports both invocation forms; cobra's root command
resolves its `Use:` from `filepath.Base(os.Args[0])`, so help text always
matches the invocation name.

| Form                           | When                                                            |
| ------------------------------ | --------------------------------------------------------------- |
| `tide <verb>`                  | Direct invocation — standalone install (1.2 or 1.3)             |
| `kubectl tide <verb>`          | Plugin invocation — Krew install (1.1) renames binary to `kubectl-tide` |

**Pitfall 27 — completion script name matching.** Cobra's completion
generator uses `os.Args[0]` as the leading binary name in the script. So:

```bash
tide completion bash         # wires `_tide`             — for the `tide` binary
kubectl tide completion bash # wires `__complete kubectl-tide` — for the Krew binary
```

Run completion from the invocation form you actually use, not the other. If
`kubectl tide` completions stop working after install, check
`kubectl plugin list | grep tide` and re-run `kubectl tide completion bash`.

---

## 3. Verb reference

Every verb honours the kubectl-aligned persistent flag surface
(`--kubeconfig`, `--context`, `--namespace`, `-n`, `--output|-o`, plus the
full `--as`, `--as-group`, `--cluster`, `--insecure-skip-tls-verify` set via
`k8s.io/cli-runtime/pkg/genericclioptions`).

`--output|-o` accepts `human` (default) or `json`.

### 3.1 `apply` — server-side apply a TIDE manifest

```bash
tide apply -f project.yaml
```

Reads `project.yaml`, unmarshals into an `unstructured.Unstructured`, and
patches it server-side with `FieldManager: tide-cli, Force: true`. On
schema-validation failures, walks the `StatusError.ErrStatus.Details.Causes`
slice and prints each violation field-by-field — operators see
`spec.targetRepo: required value` instead of a wall of JSON.

The controller starts only worker images pinned as `name@sha256:` and 64
lowercase hex digits. When a `Project` names another image, `apply` prints a
warning on stderr with the field and the image, and says whether planning,
Tasks or both will not start. The Project is still applied; stdout and the exit
status do not change. An image that comes from the chart's default is not
checked.

### 3.2 `watch` — live Project status

```bash
tide watch my-project
tide watch my-project -n tide-system
```

The CLI polls every second and prints a line when status changes. For Stage
Projects it reports the Project UID and the manager's last observed readiness,
admission and dispatch conditions. Missing or older-generation observations
show `Unknown`. A switch can be disabled while completed work stays accepted.

```
default/my-project uid=7e6c54ec-cc15-4e10-b372-e379da7d2640 topology=stages ready=True(StageProjectAccepted) admission=False(DisabledByManager) dispatch=True(EnabledByManager)
```

A Project without `spec.topologyMode: stages` belongs to the removed
Milestone/Phase/Plan/Wave hierarchy. The controller never reconciles it, and
`watch` reports it as unsupported:

```
default/my-project uid=7e6c54ec-cc15-4e10-b372-e379da7d2640 topology=legacy unsupported(LegacyTopologyUnsupported) — recreate with spec.topologyMode: stages
```

Every mutating verb refuses such a Project by name; `tide cancel` still
deletes it.

Ctrl-C terminates within `pollInterval` (1s) via `signal.NotifyContext`
propagation into `cmd.Context()`.

### 3.3 `describe-budget` — budget status (dashboard grammar)

```bash
tide describe-budget my-project
tide describe-budget my-project -o json
```

Reads `Project.Status.Budget.CostSpentCents` against
`Project.Spec.Budget.AbsoluteCapCents` (USD cents, int64) and renders:

```
Project: my-project
Absolute cap:    $50.00 (5000 cents)
Current spend:   $12.34 (1234 cents)
Tokens spent:    1500000
Window start:    2026-05-19T15:00:00Z
Utilization:     24.7%
Status:          within budget
```

When `CostSpentCents > AbsoluteCapCents`, the status line reads
`OVER BUDGET` (uppercase). T-04-C3 mitigation by construction — the
Project summary reads `Status.Budget` + `Spec.Budget.AbsoluteCapCents`; it
never reads secret values. This summary uses the explicit Project cap, not
installation defaults.

### 3.4 `artifact-get` — read a TIDE artifact (dry-run in v1.0)

```bash
tide artifact-get default/my-project/envelopes/abc/out.json
```

Parses the `<ns>/<project>/<path>` ref (path may contain `/` — `SplitN`
with `n=3`). v1.0 ships dry-run only — prints the inspector-pod spec the
real apiserver pod-exec proxy will create:

```
tide artifact-get (dry-run; real apiserver pod-exec proxy lands in plan 04-14)
  namespace: default
  project: my-project
  path: envelopes/abc/out.json
  inspector pod:
    image: busybox:1.36
    command: ["sh", "-c", "cat /workspace/artifacts/envelopes/abc/out.json"]
    volumeMounts:
      - name: workspace
        mountPath: /workspace
    volumes:
      - name: workspace
        persistentVolumeClaim:
          claimName: tide-projects
    ttlSecondsAfterFinished: 30
```

Real implementation lands with the kind harness in plan 04-14.

### 3.5 `tail` — stream Task pod logs (plan 04-08)

```bash
tide tail my-task
tide tail my-task --follow
```

Streams the Task's executor pod logs to stdout. Honours `ctx.Done()` so
Ctrl-C terminates the stream cleanly. v1.0 implementation lands in plan
04-08.

### 3.6 `approve` — signal approval of a human-gated checkpoint

For an inspected Stage revision:

```bash
tide approve stage/my-stage --namespace my-namespace \
  --revision 2 --digest '<plan-digest>' --actor '<operator-label>' \
  --expected-uid '<stage-uid>' --project-uid '<project-uid>' \
  --generation '<observed-metadata-generation>'
```

All six flags are required. The command fences what was reviewed: the Stage
and Project UIDs, the Stage's `metadata.generation`, immutable ancestor
references and the matching pending revision and artifact. It then writes
`status.approval` with an optimistic lock on a fresh read. The record binds the
Stage and Project UIDs, revision, plan digest, reviewed artifact hash and pending
effective-policy digest. `--actor` is operator-supplied provenance; Kubernetes
RBAC authorizes the write. The caller needs read access to the ancestry and patch
access to `stages/status`.

A running Stage's controller rewrites its status every few seconds, so its
resourceVersion never fences an approval. When a status write races the
approval, the command rereads and retries up to five times while the fence
holds; the first fenced read also pins the pending effective-policy digest.
A changed generation or identity refuses with `Stage snapshot or Project
identity changed; inspect again`; a revision that is no longer pending, or
whose plan digest or artifact changed, refuses with `Stage has no matching
pending revision and reviewed artifact; inspect again`; a policy digest that
changes during the command refuses too. Fencing the whole resourceVersion was
rejected: it refused a running Stage on status churn the operator never
reviewed, and every reviewed fact it would catch is already carried by the
generation, the pending revision key and artifact, or the pinned policy
digest. Retrying any conflict without rechecking the fence was rejected too:
it could record approval of a revision that replaced the reviewed one.
`--resource-version` stays accepted for existing scripts; with `stage/name`
it is ignored with a warning. The workbench inspector's copyable command
carries `--generation`.

#### Read a plan first: `plan show` and `plan diff`

```bash
tide plan show my-project --namespace my-namespace
tide plan show my-project --namespace my-namespace --revision 1 --full
tide plan diff my-project --namespace my-namespace --from 1 --to 2
```

Both commands only read. `show` prints one revision of a Stage's plan: its exact
identity and state, the commit its planner read, the goal, the feedback it answers, each Task with what it waits
for, the files it may change and its checks, the Project's checks, the criteria, and
the `tide approve` command for exactly that revision while it waits. `--full` adds
the long texts: Task prompts, the goals of nested Stages and the written plan. `diff` prints what a later revision changes
in all of these, by default the newest revision against the one before it. `-o json`
prints the same facts as an object. Name a Stage with `--stage` when the Project has
more than one with a plan and not exactly one waits for approval.

A revision can mend what the feedback names and break something else. What to look at
comes first:

```text
Look at this first (3)
  ! Task ["importer"] asks its executor for a commit, or for work that is already committed. …
  ! a heading of the written plan says revision 1; this is revision 2
  ! importer: it waited for schema in revision 1 and no longer does

Changed children (1)
  importer  changed
    waits for     - schema
    prompt
        Write src/importer.py. It builds schema.Item values.

      - Leave your changes for TIDE to commit.
      + Compare the base commit with your integrated checkpoint.

Changed criteria (1)
  scope  changed
      - `git status` shows only the two new files.
      + The diff from the base commit to the checked commit lists only the two new files.
```

| Warning | Meaning |
|---|---|
| `openQuestion` | The planner's worker still doubted the finished plan. See [the questions it asks](design/tide-reimagined/stage-schema.md#stage-authoring-transport) |
| `droppedCheck` | A Task's own checks replace the Project's and leave some of them out |
| `sharedFile` | Two Tasks change one file and neither waits for the other |
| `revisionLabel` | A heading of the written plan names another revision. TIDE's number is the right one |
| `outdated` | Work this plan was written from was replaced with `tide rescope`. The plan cannot be approved: send it back |
| `oldCommit` | The planner read a commit that lacks accepted work this Stage builds on, or that could not be compared. TIDE before this version planned every Stage from the Project's original commit |
| `plannerRunMissing` | The planner run that wrote the plan is not retained, so part of its context is unknown |
| `lostDependency` | `diff` only: a child no longer waits for one that it waited for |

No warning refuses a plan, and no warning does not prove one: the rules read prose
and miss things. Questions exist only for plans written by a worker of this version
or later.

The plan comes from the dashboard's read-only
`GET /api/v1/projects/{name}/plan?namespace=…[&stage=…][&revision=…]`, reached through
the Kubernetes API server. The caller needs `list` on `services` and `get` on
`services/proxy` in the namespace TIDE runs in (`--dashboard-namespace`, default
`tide-system`). That access reaches everything the dashboard shows. Revisions are read
from the Project's retained work, so a Project whose work was removed has none left.

A plan that a person supplied, such as the replacement in a rescope, shows `supplied`
as its author and no planner commit. The Project owns its files, and they are shown
only while they match the reviewed proposal that names them. Its history starts with
it: the revision that a rescope replaced is not listed, so `diff` cannot compare the two.

Rejected: a helper Pod that reads the workspace, as `artifact-get` uses, because a
command that only reads should not create anything; and reading Git in the CLI,
because the retained revisions are not on the pushed branch.

#### Send a plan back instead: `request-changes`

A plan that is not right yet goes back to its planner with your feedback:

```bash
tide request-changes stage/my-stage --namespace my-namespace \
  --revision 1 --digest '<plan-digest>' --actor '<operator-label>' \
  --expected-uid '<stage-uid>' --project-uid '<project-uid>' \
  --generation '<observed-metadata-generation>' \
  --feedback-file review.md
```

The flags are those of `approve`, plus `--feedback <text>` or
`--feedback-file <path>` (`-` reads standard input; at most 16384 characters).
A new planner run starts from the plan you refused and your feedback, in the same
Project, and writes the next revision. It reads the accepted work that the Stage
waited for as it is now, including a correction made since the first plan. That
revision needs its own approval. The plan you sent back can no longer be
approved, and none of its Tasks start.

- It works on a planner's first plan while `approval.mode: required` holds it.
  Replace an approved revision with [`rescope`](#310-rescope--replace-a-stage-revision).
  A plan that repairs checked work cannot be sent back yet: approve it, then
  rescope it. A supplied plan has no planner to go back to.
- It also works on a Stage inside another Stage. Stages that wait for it then wait
  for the new revision. Their own plans and approvals stay as they are.
- One request runs at a time. If the new planner run fails or its plan is
  refused, send the revision back again. Repeating a recorded command does nothing.
- Each request costs one planning run, within the Project's budget.
- The planner reads the refused plan and your feedback in one input of at most
  256 KiB. A larger request is refused, and the plan can still be approved.
- The request writes `spec.planChanges`, so the caller needs patch access to
  `stages`. The planner's retained input keeps the request, your feedback and the
  refused proposal.

Matching existing approval preserves its timestamp, so replaying the command
after an uncertain write is idempotent. Approval never discovers its
target. `tide approve PROJECT` lists
up to 16 matching unapproved Stage revision snapshots, each with its UID and
generation, and returns an error without approving any of them. Listings scan
at most 32 pages of 128 namespace records and fence the Project's UID and
generation; larger inventories or pagination failures require inspecting an
explicit Stage target. Truncation is reported, and listed snapshots may change
before an approval command runs.

This records review only. Stage runtime qualification is still pending; approval
does not enable dispatch, prove acceptance, or bypass fresh controller validation
of content, effective policy, admission and holds.

For a parked SystemExperiment promotion, name the experiment explicitly:

```bash
tide approve my-project --system my-experiment
```

This writes the one-shot `tideproject.k8s/approve-system=true` annotation. The
experiment must belong to the Project and be awaiting approval.

### 3.7 `reject` — halt a Project at the next reconcile (plan 04-08)

```bash
tide reject my-project --reason "scope changed"
```

Writes the `tideproject.k8s/reject` annotation. Only the System-loop
experiment controller reads it today; no Project or Stage reconciler halts on
it, so it does not stop Stage dispatch.

### 3.8 `cancel` — destructively cancel a Project (plan 04-08)

```bash
tide cancel my-project --force
```

Foreground-deletes the Project; its Stages and Tasks cascade via owner refs.
Requires `--force` to prevent accidental destruction. `--dry-run` lists the
Project, Stages and Tasks that would be deleted. The per-Project subPath on the
shared `tide-projects` PVC is not removed. This is the one verb that still
acts on a Project of the removed fixed hierarchy.

#### Retry an initial root planner with `retry-planner`

When `Ready=False` reports `StagePlannerFailed` on the first root attempt,
inspect the failure and correct its cause. The message gives the exact retry
command. Check the target first by adding `--dry-run`.

```bash
tide retry-planner stage/"$STAGE_NAME" --namespace team \
  --project-uid "$PROJECT_UID" --expected-uid "$STAGE_UID" \
  --execution-id "$FAILED_PLANNER_ID"
```

This records one request against the settled execution ID. Repeating the same
command leaves a single request. The controller checks the original settlement,
rebuilds the planning input and compares it with the retained input under the
Project lease. A second attempt targets revision 1 and needs fresh budget
and capacity. The first receipt and charge stay in history. Normal plan review,
verification and acceptance still apply. The dry run checks target eligibility
only. Follow dispatch with `tide watch`.

The command cannot retry an unknown result, a nested Stage, a proposed or
admitted plan, or a second failure. A request never advances another attempt
automatically. A failed retry stays parked for review.

### 3.9 `resume` — release a verification hold

For a Stage Project, run `tide watch my-project --namespace team`. A
`StageVerificationBlocked` condition identifies the original Stage or Task
and prints a recovery command. Inspect the retained verdict and confirm
settlement before running that command in the same Kubernetes context.

```bash
tide resume stage/"$STAGE_NAME" --namespace team --project-uid "$PROJECT_UID" \
  --expected-uid "$STAGE_UID" --stage-uid "$STAGE_UID" --revision "$REVISION" \
  --digest "$PLAN_DIGEST" --execution-id "$VERIFIER_ID"
```

For a Task check, the target is `task/<name>` and `--expected-uid` is
the Task UID. The Stage UID, revision and digest belong to its parent.
If a response is lost, repeat the same command. Check `tide watch` again
for other holds. Releasing a hold allows eligible siblings to continue.
The blocked result remains unaccepted and retains its original charge.

A bare Project name resumes nothing — Stage recovery is always target-exact.
`--system <experiment>` releases a SystemExperiment's sticky eval-budget halt
instead.

A `BillingHalt=True` condition on the Project means a provider reported
exhausted credit or quota; new dispatch is held project-wide while running
work settles. Refill the provider account, then run the command its message
prints:

```bash
tide resume my-project --namespace team --billing --project-uid "$PROJECT_UID"
```

The command refuses a replaced Project (different UID) and a Project that is
not halted. It stamps `tideproject.k8s/billing-resumed-at` before setting the
condition False, so billing evidence from dispatches that started earlier
cannot halt the Project again. Nothing probes the provider: the next exhausted
dispatch halts it again.

#### Inspect a settled Task and challenge a disputed verdict

Use `inspect-task` to identify the exact base, candidate, integrated commit
and ordered command receipts. Its JSON includes the Project, Task and Stage
UIDs, revision, plan digest, check ID and output hash. Optional identity
flags refuse a changed check. The source range is inclusive and one-based.

```bash
tide inspect-task task/"$TASK_NAME" --namespace team
tide inspect-task task/"$TASK_NAME" --namespace team \
  --execution-id "$CHECK" --output-sha256 "$OUTPUT" \
  --tree checked --source src/store.go:42-60
```

For Task checks with an invocation ledger, the worker binds each top-level
command and its exit to its own receipt. Integration has the last ordinal,
even if its command repeats an earlier one. The verifier uses this record
to check which command ran. Standard output need only contain text that the
requirement explicitly asks the program to print. A successful exit alone
cannot establish nested commands, test coverage or product behavior. Every
invocation observation requires independent comparison. Earlier receipts
retain their original format.

Select `base`, `candidate` or `checked`. Only tracked regular text files up
to 4 MiB and excerpts of up to 200 lines and 64 KiB are available. Treat the
result as private source. This operator command uses Kubernetes `pods/exec`
in an existing ready dashboard with a read-only `/workspaces` mount. It
requires Task read, dashboard Pod list and Pod exec privileges. Use an
existing trusted operator identity. Pod exec is broad access and should
never be granted to ordinary dashboard viewers for this command. Override
the default `tide-system` with `--dashboard-namespace` if needed. The
Kubernetes exec request identifies the Task UID and check hash for audit.
The helper logs the checked identity and selected blob to stderr. It
creates no Pod and adds no source download endpoint.

For a disputed interpretation of unchanged work, preview one fresh
independent assessment. Use `checked` from the inspection as `CHECKPOINT`.
Select up to eight checked-tree ranges or one-based command numbers in
total. Count the integration command last. The verifier gets the resolved
locations and receipt identities. Source text and operator instructions
cannot be supplied through this request.

```bash
tide challenge-task task/"$TASK_NAME" --namespace team \
  --execution-id "$CHECK" --output-sha256 "$OUTPUT" \
  --checkpoint "$CHECKPOINT" --source src/store.go:42-60 \
  --command 2 --dry-run
```

Review the preview, then repeat without `--dry-run` to record the request.
If the verification hold is still active, use its exact `tide resume task/…`
command after recording it. A previously resolved check can dispatch as
soon as the request is recorded. Repeating the selection cannot buy another
check. A conflicting repair or protected reconsideration stops admission.

Only the first settled check of the current executor qualifies, even when
earlier executors had checks in the same Task. All blockers must be disputed
requirements and all bound commands must have passed. A preview checks
retained evidence, check slots, time and settled cost. The controller repeats
validation under the Project lease and enforces the original reservation,
budget, deadline and hold rules. The challenge consumes a remaining check
slot. It grants no extra executor attempts. The same verifier authority
reruns the original contract at the same integrated commit. A negative or
failed review stops. Only independent approval can advance through normal
acceptance. The original verdict and charges remain in history.

#### Return a disputed Task with `repair-task`

After `tide resume task/…`, an operator who confirmed a defect within the
approved requirements can return the checked draft to the executor. Use
`tide diagnose PROJECT` to find the check ID and output hash. Inspect that
check's retained output and select only declared files with a disputed
observation. Explain the observed defect in one line (up to 1,200 bytes).
The Task annotation and execution history retain this explanation and the
executor sees it. Keep credentials out of the reason.

```bash
tide repair-task task/"$TASK_NAME" --namespace team \
  --project-uid "$PROJECT_UID" --expected-uid "$TASK_UID" \
  --stage-uid "$STAGE_UID" --revision "$REVISION" --digest "$PLAN_DIGEST" \
  --execution-id "$CHECK_ID" --output-sha256 "$CHECK_OUTPUT_SHA256" \
  --path src/example.go --path docs/example.md \
  --reason "The empty input case is skipped and the example describes the old behavior." \
  --dry-run
```

The preview checks current API membership, settlement, resolution, the
attempt limit and declared paths. Remove `--dry-run` to record the request.
Repeating the same request is safe. A different request for the same check
is refused. Follow the Task with `tide watch`.

The controller authenticates the receipts in Git before dispatch. All
blockers must be disputed requirements, every selected path must have
a matching disputed observation, and all bound commands and any integration
gate must have passed. A competing request for independent reconsideration
holds the repair. Missing or conflicting evidence leaves the Task stopped.

Normal Stage and Project holds, admission, attempt limits and budget still
apply. The executor starts from its checked candidate with the original Task
base, instructions, paths and gates. The old verdict and charge stay in
history. Only a new independent check can approve the work. Use a reviewed
rescope if the plan itself needs to change or attempts are exhausted.

### 3.10 `rescope` — replace a Stage revision

Push the complete replacement Stage proposal to a branch of the Project
remote. Use the same pinned inputs for each step. First use `--prepare` to
retain a remote proposal. Omit this step when the commit is already available.
Repeat with `--dry-run` for server validation and a preview. Preview never
persists a Project annotation or requests a fetch. Only use `--force` after
reviewing the affected scopes.

```bash
tide rescope stage/"$STAGE_NAME" --namespace team --project-uid "$PROJECT_UID" \
  --expected-uid "$STAGE_UID" --generation "$GENERATION" --revision 1 \
  --digest "$PLAN_DIGEST" --to-revision 2 --request-id replace-left \
  --mode drain --reason "replace left" \
  --replacement "$REPLACEMENT_ARTIFACT_REF_JSON" \
  --replacement-ref refs/heads/operator/replace-left --prepare
```

With `--prepare` or `--force`, `--replacement-ref` sets the Project's `tideproject.k8s/stage-rescope-proposal`
annotation and waits for `StageProposalRetained` to name the replacement
commit. A manager Job fetches only that branch and retains the commit
without moving the integration branch; the branch must contain the commit,
the commit must descend from the Project base, and it may add at most 256
commits above it. A `False` condition fails the command with its reason
(for example `HistoryTooWide`); fix the branch, or delete the named failed
Job to retry a transient fetch failure. Repeat with `--force` in place of
`--dry-run` to record the rescope. Replaying the same command is
idempotent. `--mode cull` cancels admitted Jobs instead of draining them.

The command fences what was inspected: the Stage UID, its Project UID,
`metadata.generation` and the admitted revision and digest
(`status.admittedRevision.key`). A running Stage's controller rewrites its
status every few seconds, so its resourceVersion never fences an operator
write. The spec patch carries an optimistic lock on a fresh read; when a
status write races it, the command rereads and retries up to five times
while the fence still holds. A changed generation, identity or admitted
revision refuses with `inspect again`. `tide cull stage/<name>` takes the
same `--expected-uid`, `--project-uid`, `--generation`, `--revision` and
`--digest` fence. Both commands still accept `--resource-version` but
ignore it and print a deprecation warning; `--generation` is required.

The replacement corrects what the Stage already delivered. Its Tasks start from the
accepted work of the replaced revisions, not from the Project's original commit, and
the result gets an independent check of its own. The old plan, its check and its cost
stay in the Project's retained work.

The command lists every Stage and Task that depends on the replaced work, and says
what each one needs:

| The dependent | What happens to it |
|---|---|
| has no plan yet | It follows by itself: it waits for the new revision and plans from it |
| has a plan that was never approved, or that was approved but not admitted | That plan was written from the old work and can no longer be approved. The Stage reports `PlanOutdated`. Send the plan back with [`request-changes`](#send-a-plan-back-instead-request-changes) and its planner starts from the new work |
| has an approved and admitted plan, or is a Task | It needs a rescope of its own, or a Task one of its Stage, with a proposal that names the new revision |
| waits with a plan that its parent supplied | It stops for good; only a rescope of its parent replaces it. `--force` refuses this unless you add `--allow-stranded` |

A rescope is refused while a dependent's planner works. Wait for its plan, then
rescope.

Only `stage/<name>` targets are accepted.

### 3.11 `cull` — end a Stage revision or hold a Stage Task

```bash
tide cull stage/"$STAGE_NAME" --namespace team --project-uid "$PROJECT_UID" \
  --expected-uid "$STAGE_UID" --generation "$GENERATION" --revision 1 \
  --digest "$PLAN_DIGEST" --reason "withdrawn" --dry-run
```

A Stage target ends the selected admitted revision and its descendants.
Dependent branches keep their evidence and require rescope. The preview counts
the affected Stages and Tasks; repeat with `--force` in place of `--dry-run` to
record the cull.

A `task/<name>` target sets that Stage Task's cull marker: the Task never
dispatches again and work depending on its evidence waits. It takes `--reason`,
`--dry-run` and `--force`. A Task without `spec.stageRef` is refused.

### 3.12 `completion` — generate shell completion scripts

```bash
tide completion bash > /etc/bash_completion.d/tide
tide completion zsh  > "${fpath[1]}/_tide"
tide completion fish > ~/.config/fish/completions/tide.fish
tide completion powershell > $PROFILE/tide-completion.ps1
```

Provided by cobra's built-in `completion` subcommand. See
§4 below for the Krew-renamed-binary form.

### 3.13 `attempts` — what each Task attempt did

```bash
tide attempts my-project --namespace my-namespace
tide attempts my-project --namespace my-namespace --task write-docs
```

```
Task write-docs (task-1a2b), Stage stage-3c4d revision 2
  Attempt 1: Failed, ended by wall-clock
    reason       wall-clock-exhausted: used 1140 of its 1200 seconds (caps.wallClockSeconds). …
    time         used 19m0s of 20m0s, the last 1m0s kept to finish; model 15m21s, tools 3m33s
    replies      78 of 100
    last request took 19s; allowed 20s, normally 10m0s; 1m20s were left
    tokens       3000 in (1000 cached), 200 out
    cost         37 cents, of at most 900
    started from 5e6f…
    kept         7a8b…, 2 changed files that nothing has checked
    next         attempt 2 followed
```

`ended by` is one of:

| Value | Meaning | What follows |
|---|---|---|
| `finished` | The model ended the run itself | The independent check |
| `wall-clock`, `model-rounds`, `token-limit`, `budget` | The run used up that limit | The check, if only declared files changed; otherwise another attempt from the kept work. Both wait for money when the budget is used up |
| `no-progress`, `repeated-calls` | The run changed nothing for 60 replies, or repeated itself | The same |
| `terminated` | Kubernetes or a person stopped the Pod | Another attempt, from the kept work |
| `provider-timeout`, `provider-unavailable` | The provider had its full time and did not answer, or failed | Nothing by itself. The work is kept |
| `billing` | The provider's credit is used up | Nothing until `tide resume` |
| `error` | Anything else | Another attempt |

"Another attempt" always stays within `maxAttemptsPerTask`. A `kept` commit is no
result: nothing has checked it, and it is on no branch. `git show <commit>` prints it in
the Project's repository on the workspace volume.

The command reads `GET /api/v1/projects/{name}/attempts?namespace=…[&task=…]` as
[`plan show`](#read-a-plan-first-plan-show-and-plan-diff) does and needs the same access.
It shows what the receipts hold, so attempts of an older worker have no times.

---

## 4. Completion

Match the script-binding to the invocation form you actually use (Pitfall
27). The completion script's first line resolves to `os.Args[0]`.

### 4.1 Bash

Standalone (`tide`):
```bash
sudo tide completion bash > /etc/bash_completion.d/tide
```

Krew (`kubectl tide`):
```bash
sudo kubectl tide completion bash > /etc/bash_completion.d/kubectl-tide
```

### 4.2 Zsh

Standalone:
```bash
tide completion zsh > "${fpath[1]}/_tide"
```

Krew:
```bash
kubectl tide completion zsh > "${fpath[1]}/_kubectl-tide"
```

### 4.3 Fish

Standalone:
```bash
tide completion fish > ~/.config/fish/completions/tide.fish
```

Krew:
```bash
kubectl tide completion fish > ~/.config/fish/completions/kubectl-tide.fish
```

---

## 5. Troubleshooting

**`kubectl tide` not found after Krew install.**
```bash
kubectl plugin list | grep tide
ls -la ~/.krew/bin/kubectl-tide
echo $PATH | tr ':' '\n' | grep krew
```
Ensure `~/.krew/bin` is on `$PATH` (Krew adds this during init —
`kubectl krew` itself fails without it).

**Help text shows `Usage: tide ...` after `kubectl tide --help`.**
Pre-Pitfall-27 build; verify `tide version` reports v0.1.0 or later. The
fix sets `Use: filepath.Base(os.Args[0])` so the help banner reflects the
actual invocation name.

**`kubectl tide completion bash` produces a script that doesn't tab-complete.**
The script's leading binary name must match how kubectl invokes it. Re-run
under the form you use (`kubectl tide ...`, not `tide ...`).

**Wrong cluster / namespace.**
TIDE never invents its own auth — it reuses `kubectl`'s persistent flags.
Confirm you're pointed where you think:
```bash
tide --context my-cluster --namespace tide-system watch my-project
```
or `kubectl config current-context && kubectl config view --minify`.

**Verifying a release archive's signature.**
v1.0 ships unsigned (SLSA provenance + cosign are v1.x). Verify the
sha256 against `checksums.txt` from the Release:
```bash
curl -LO https://github.com/jsquirrelz/tide/releases/download/v0.1.0/checksums.txt
sha256sum -c checksums.txt --ignore-missing
```

---

## 6. Security

v1.0 supply-chain posture:

- **Binary signing:** none — v1.x roadmap item per
  `.planning/phases/04-.../04-RESEARCH.md` §A4.
- **SLSA provenance:** none in v1.0; deferred per RESEARCH §A4.
- **sha256 integrity:** Krew install verifies sha256 from
  `krew-plugins/tide.yaml` against the downloaded archive; mismatches fail
  install. `checksums.txt` is published in every GitHub Release.
- **Build symbol stripping:** `-s -w` ldflags strip debug + DWARF; no
  source paths in shipped binaries (T-04-Release-leak mitigation).
- **No baked secrets:** `ANTHROPIC_API_KEY` is runtime-only per CLAUDE.md;
  goreleaser hooks (`go mod tidy`, `make tide-lint`) never read secrets.

Operators concerned about supply-chain hardening should track v1.x
release notes for cosign signature + SLSA provenance landing.

### Reusing work in a reviewed replacement

Run `tide attempts PROJECT -n NAMESPACE -o json` and inspect the chosen
`tasks[].attempts[].draftSource`. Copy the entire object into the replacement
Task manifest at `children[].spec.draftSource`. Preview the supplied replacement
and review the changed plan digest before approval. The child key may change.
This selection is optional and never inferred from the most recent attempt.

Only a settled candidate or verified failed checkpoint from an earlier revision
of the same Stage qualifies. The accepted base must still match at dispatch.
The full diff must fit both declarations. A missing receipt, stale base or
out-of-scope edit stops delivery. Remove the selection and review a fresh plan
if the base has advanced. The executor starts at the draft and subsequent
repairs take precedence. Every new result still needs its own independent check.

### When a repair stops

`TaskRepairStalled` means two independently checked attempts produced the same
candidate and integration trees and the same structured failure. The next
automatic repair stops. Changed files, a concurrent integration change or a
different cause leave the existing retry policy in force. This guard applies
to new inputs. It never changes retained attempts or charges.

Use `tide diagnose PROJECT -n NAMESPACE` to inspect the last receipts and a
revision-bound preview command. Confirm the current plan, affected dependencies,
ownership and remaining allowance before preparing any replacement. The example
requires a new request ID and reviewed replacement file. A preview does not
submit work. A new revision needs its own review and normal admission.
