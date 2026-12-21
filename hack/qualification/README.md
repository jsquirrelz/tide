# Qualification shipping images

`ship-build.sh` builds the nine images a live qualification pass installs
(manager, credproxy, push, reporter, import, stub, git-http, dashboard,
worker) from a `git archive` of the commit under test and pins each to its
linux/amd64 manifest digest. `ship-bind.sh` then builds the `tide` CLI and the
audit reader bound to that commit and the pinned manager digest.

```
hack/qualification/ship-build.sh <commit> /abs/out/ship-<rev>
hack/qualification/ship-bind.sh /abs/out/ship-<rev>
```

The output keeps the layout the drivers already read: `pins/ROLE.pin` holds
exactly `{image, configID}` and `pins/ROLE.oci.tar` is an OCI layout that names
only that digest, ready to import onto a node. `ship.json` records, per role, the
input hash, whether the pin was reused, and the commit it was built from.
`timings` records each step. Run `ship-build.sh` with no arguments for its
environment knobs. Set `TIDE_SHIP_WAIT_LOCK` to a live pass's lock file to wait for
it before building.

## What makes it fast

- **One persistent builder** (`tide-speed-ship`, docker-container driver). Its
  layer cache and the Go module, Go build, npm and pip cache mounts survive
  between builds. `buildkitd.toml` bounds everything it keeps to 15 GB, and
  each build ends with `docker buildx prune --max-used-space 15GB`. A changed
  `buildkitd.toml` or driver option recreates the builder with its cache kept.
- **Skip unchanged roles.** `ship.py plan` hashes each role's inputs: its
  Dockerfile (base images are pinned there by digest), `.dockerignore`, the build
  settings, and either the Go source of every main-module package its binary
  imports (`go list -deps` for linux/amd64 with CGO off, plus embedded files,
  `go.mod` and `go.sum`) or every file under its declared directories (git-http's
  config, the dashboard SPA, the worker tree). A role whose hash names a stored
  pin (`~/.cache/tide-ship/ROLE/HASH`, three kept per role) reuses it after
  every blob is re-verified against its digest. A hash that cannot be computed
  builds the role and stores nothing.
- **One concurrent bake.** The roles that do build run in one `docker buildx bake`,
  so base images, the module download and shared Go packages are fetched or
  compiled once per cache. The module download takes its cache mount with
  `sharing=locked`: concurrent cold downloads timed out against the proxy.
- **Live passes keep their CPU.** The builder container runs at
  `cpu-shares=256`, a quarter of a kind node's weight, so a pass that starts
  mid-build wins the CPU it contends for.

## Reproducibility

Every built role comes from `OUT/source`, the archive of the commit under test.
A reused pin is the image an earlier commit built from byte-identical inputs;
`ship.json` names that commit. `SOURCE_DATE_EPOCH=0` fixes the image creation
time, so a rebuild of the same inputs from the cache names the same digest as
the reused pin (measured below). Images stay pinned by digest end to end.

## Measured

Host: Intel Mac, 12 threads, Docker Desktop VM with 12 CPUs and 7.7 GiB. A
kind node ran beside every build, and live passes, other builders and other
Go test runs loaded the host throughout (load average 50 to 570), so these
are contended timings; the builder's `cpu-shares=256` yields to that load.

| Build | Roles built | Bake | Total |
|---|---|---|---|
| Previous script, fresh builder, serial | 9 | 1573 s | 1573 s |
| Cold: new builder, empty cache | 9 | 1007 s | 1051 s |
| Warm, no input changed | 0 (9 reused) | 2 s | 35 s |
| Warm, exported constant added to `internal/stage` | manager, dashboard | 284 to 420 s | 324 to 544 s |
| Warm, every role forced (`TIDE_SHIP_FORCE=all`) | 9, all layers cached | 136 s | 220 s |

The forced rebuild named the same nine digests as the cold build, so a reused
pin is what a rebuild produces. The one-package change recompiles eight of
the manager's 1117 packages (`internal/stage` and the seven that import it,
91 000 lines including `internal/controller`) and relinks; the manager and
dashboard both import `internal/controller`, so both rebuild. Its Go build
step took 230 to 365 s against 528 to 633 s cold under the same load.
Builder cache after these builds: 9.1 GB.

## Rejected alternatives

- **A fresh builder per build** (the previous scratch script): every build is
  cold, and nine serial builds each repeat the module download and the
  Kubernetes dependency compile.
- **Relying on BuildKit's cache alone to skip roles.** A fully cached role
  still pays context transfer, export and pinning, and a `COPY . .` role
  (manager, dashboard) misses its build layer on any Go change in the tree.
  The input hash also lets an unchanged role skip the builder entirely.
- **`--cache-to type=local` exports.** They copy the cache onto the host disk
  beside the builder's own copy and add an export to every build; the
  persistent builder already holds the cache, bounded.
- **One shared Go builder stage for all binaries.** It would compile the shared
  dependencies once on a cold cache (the cold bake's concurrent Go builds
  repeat that work), but it forks the shipping Dockerfiles the Makefile and
  release build. Warm builds share the Go build cache mount already, so it
  would only shorten the first build of a builder.
- **`rewrite-timestamp=true` for bit-for-bit layers.** It clamps file times in
  every layer to the epoch, which invalidates the worker's timestamp-checked
  `.pyc` files and recompiles Python imports in every dispatched pod.

## Tests

```
python3 -B -m unittest discover -s hack/qualification
```

Offline; Go is real, Docker is not contacted.
