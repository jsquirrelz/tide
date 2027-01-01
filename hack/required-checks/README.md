# Independent acceptance checks

This is an opt-in, reviewer-operated workflow. The manager does no Docker work.
Keep the protected Git repository writable only by TIDE and the independent reviewer.
Anyone with direct write access to its objects and refs can manufacture a receipt.
Do not use an executor checkout to retain results. Enable the workflow only after
confirming the runner has the declared native platform and the repository enforces
this separation. A local Docker image's configuration digest identifies the runner.
Emulation does not establish native behavior.

## Define the contract

Pin the exact bytes of a JSON document in a Stage acceptance criterion's
`checkRefs` at `.tide/required/<id>.json`. Use the normal Git commit, source UID
and SHA-256 fields. Choose `task/<childKey>` for a Task that has all dependencies
or `stage` for a later integration obligation. Every obligation applies to the
owning Stage's final commit. Other check references remain descriptive.

```json
{
  "id": "handoff",
  "criterion": "storage",
  "owner": "task/write",
  "testSHA256": "<sha256 of the independent Python test>",
  "runner": "<64 lowercase hex digits of the local image ID>",
  "platform": "linux/amd64",
  "timeoutSeconds": 60,
  "cases": ["delayed_truncate", "delayed_evidence"]
}
```

The reviewer supplies a self-contained trusted Python test. Its first argument
is a read-only copy of the subject without Git metadata. Build under `/tmp` as
an unprivileged user. No credentials, provider or network access are required.
The test must independently verify the assertions, reject skips and zero matches,
and print only a JSON object such as
`{"delayed_truncate":"passed","delayed_evidence":"passed"}`. Do not forward
candidate stdout as the reviewer's report. Keep test code out of candidate control.
The runner rejects links, submodules, duplicate keys, oversized reports and
mismatched results. Keep the test and contract available for the next revision.

## Retain the result

Run from the trusted project repository with the full integrated commit and
approved contract digest. Omit `--retain` for a trial without writing evidence.

```sh
python3 /path/to/tide/hack/required-checks/run.py contract.json test.py \
  --digest "$APPROVED_CONTRACT_SHA256" --subject "$INTEGRATED_COMMIT" --retain
```

A successful run creates the previously absent blob ref
`refs/tide/required-checks/<contract digest>/<subject>`. A failed check creates
no pass. Missing evidence prevents acceptance. A changed commit needs another
run. The original receipt remains available. Save failed runs separately for
review. A missing pass cannot authorize a product repair.

Carry the check reference forward on every plan. To retire or replace one,
include this exact line with the old identity in the reviewed rescope reason.

```text
retire .tide/required/handoff.json storage/<old digest> by <reviewer> because <reason>
```

The reviewer attribution is recorded text. The existing rescope approval and
Kubernetes permissions determine who may authorize the change.

## Reconstruct a reviewed recovery

For a single approved text file, pin a JSON recovery contract with `path`,
`baseSHA256`, `patchSHA256`, `restoredSHA256` and `hunks`. In a disposable
workspace, extract the original file from its approved commit. Before submitting
the candidate, run the following with the authorized relative path.

```sh
python3 /path/to/tide/hack/required-checks/restore.py --contract recovery.json \
  --digest "$RECOVERY_SHA256" --owned-path "$PATH_IN_REPO" --base original \
  --patch approved.diff --output restored
```

The tool checks exact unified diff offsets and requires a new output file.
It never edits the original or starts an executor. Retain that result as a
separate base for reviewing subsequent edits. The integrated commit still needs
all protected tests. This manual preparation step does not intercept ordinary
Job dispatch.

### Review the owners and collect a complete set

From the protected repository, use a trusted export of the reviewed Stage.
The inventory shows each owner, criterion, contract ID, digest and platform.

    python3 /path/to/collect.py stage.json --plan-digest "$PLAN"

For each approved contract, provision the test as `$TRUSTED/<contract-sha256>.py`
outside the subject. Only a reviewer may write that directory or protected refs.
The filename authorizes the complete contract, including its pinned image. The
exported digest is a selection guard. Obtain the export from the approved plan.

    python3 /path/to/collect.py stage.json --plan-digest "$PLAN" --owner task/write --subject "$CHECKED" --trusted "$TRUSTED"

Omit `--owner` at the final Stage commit to run all obligations. Retries skip
only exact passing receipts. Changed pins require review and a new trusted
entry. A failed collection leaves completed passes intact and grants no approval.

### Reconsidering a disputed first BLOCKED verdict

After reviewing the disputed finding, an independent reviewer may add
`--reconsider "$CHECK_OUTPUT_SHA256"` to the Task collection command. Use
the first verifier output digest from `tide diagnose -o json` and its exact
`stageTaskCheck.checkedCommit` as subject. This opts in to one **paid**
independent check. Protect `refs/tide/reconsider/*` with the same create-only,
reviewer-only policy as the check receipts. Do not enable this workflow on a
repository where the executor can write those refs. The request records the
old output digest and original checked commit. Identical repeats are harmless.

TIDE checks every applicable Task-owned contract (1–16), preserves the first
verdict, and presents additional mechanical evidence to a fresh verifier.
The verifier repeats the full original checks on the identical merge. No
executor rerun or approval override occurs. Existing holds still require their
normal resolution, including explicit resume where applicable. The current
Project lease, image, time, capacity, attempt and cost limits still apply.
A changed base, second verdict or missing evidence requires operator review.
