# Concurrent qualification sweep

`sweep.py` runs the fixture drivers (failure, flow, admission, rollback) as shards: one driver and one procedure selection per namespace and Helm release. Shards start longest-first into `--lanes` slots (default 3, the measured safe load of one 4 CPU / 6 GiB node). A shard gives up its slot when its driver prints its teardown line (`{"phase": "teardown", ...}`), so the next shard installs while the last one's Projects settle and its namespace is removed; the sweep still waits for every driver's exit status. `--quiet-seconds` passes one quiet window to every driver; by default each keeps its own. The default command is inert and prints the plan with its projected wall time.

```sh
python3 -B -m unittest discover -s scripts/stage-qualification-sweep
scripts/stage-qualification-sweep/sweep.py --lanes 3            # inert: shards, namespaces, projection
scripts/stage-qualification-sweep/sweep.py execute --lanes 3 \
  --kubeconfig "$KUBECONFIG_PATH" --context "$CONTEXT" --node-uid "$NODE_UID" \
  --tide "$PWD/bin/tide" --root /absolute/fresh/directory \
  --image manager=REF@sha256:DIGEST ...                         # the same --image set every driver takes
```

Each shard writes `<root>/<namespace>.out` and its driver's evidence under `<root>/<namespace>/`; `<root>/sweep.json` records each shard's start, duration and exit. Exit 0 means every shard passed. A failed shard never stops the others.

Isolation is what makes the shards safe to overlap. A06 and A07-accept withdraw rules from the manager ClusterRole of their own release, and every manager restart deletes only its own release's Pod, so neither reaches another shard. The serial order inside `failure.py` (README, Schedule) exists only because its procedures share one release.

Raise `--lanes` only with node evidence: `docker stats`, `MemoryPressure` and manager restarts across a full sweep. Per-Job worker time doubled (11 s to 27 s) when the host load average passed 30.

Rejected alternatives:

- **One namespace per driver, procedures concurrent inside it** (failure's own schedule): A06 and A07-accept must still run alone there, and one manager restart freezes every procedure in the release.
- **A shell chain with a lock file** (the previous sweep): strictly serial, with 30 s polling between suites.
