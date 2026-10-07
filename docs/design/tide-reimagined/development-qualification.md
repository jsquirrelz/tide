# Repository development qualification

Stage adoption remains unqualified for production. The manager defaults continue
to disable new Stage admission, planning, Task execution and independent outcome
dispatch. Existing completion and accounting recovery retain their separate paths.

The development configuration replaces the six retained Go source overlays:

- `--development-stage-runtime` explicitly enables the development Stage runtime.
- `--watch-namespace=<isolated-namespace>` is required when that flag is enabled;
  an empty or invalid namespace fails startup before manager construction.
- Project, Stage and Task webhooks admit new Stage work only in that namespace.
  Foreign material changes and new revision seals remain held; metadata/status
  recovery and legacy Task admission remain writable.
- `TIDE_VERIFIER_IMAGE=<image>@sha256:<digest>` uses the existing shared verifier
  configuration for Task and Stage checks. Native runtime resolution still
  validates the pinned image, provider/model, policy and bounded caps. No
  historical Project UID allowlist or image replacement source overlay is needed.

The optional manager flag `--pprof-bind-address` defaults to an empty address,
which disables runtime profiling. For an isolated development manager, use
`--pprof-bind-address=127.0.0.1:6060` and a temporary port-forward to that exact
Pod. Keep CPU profiles and raw diagnostic output private; they can contain
runtime details. Record the extra argument, source/image identity and observation
window with qualification evidence. Profiling does not establish acceptance or
change admission gates, leases, reservations, worker caps or expiry windows.

Use a fresh namespace in a dedicated Kind cluster for the next fixture. The
existing development manager watches `stage-first`; preserve that namespace and
its failed/Unknown attempts. Configure the new manager's cache, reservation
recovery, webhook routing, endpoint credentials and workspace for the isolated
namespace. Namespace scoping is not a substitute for Project leases, identity
validation, accepted dependency readiness or accounting fences.

Build the qualification images from a clean repository revision using the
repository Dockerfiles, for example:

```sh
make docker-build IMG=tide-stage-manager:<revision>
docker build -f Dockerfile.dashboard -t tide-stage-dashboard:<revision> .
```

These are local build commands, not push/deployment commands. The dashboard
Dockerfile runs the frontend build from `package-lock.json` before embedding it.
Capture the target platform explicitly when it differs from the builder host.
The pinned Go, Node and runtime base image digests are in the Dockerfiles; retain
their resolved identities and toolchain/package versions with each build.

Runtime qualification also needs repository builds and recorded identities for
the worker, verifier, credential proxy, push/reporter and deterministic inference
fixture. Passing a host manager compile does not prove those images, overlays,
Job activation or acceptance. Do not layer the qualification binary over an
older development image to conceal build dependencies.

The preservation checkpoint's clean archive at
`/tmp/tide-git-checkpoint-20261004/clean-source` successfully compiled the manager
with:

```sh
go build -mod=readonly -trimpath -buildvcs=false \
  -o /tmp/tide-git-checkpoint-20261004/checkpoint-manager ./cmd/manager
```

That was a host compile of `ee6b67a8`, with Go 1.26.3 on darwin/amd64 and zero
overlays. It predates the development flag and is not the milestone image build.
Its Git archive matches 1,619 qualification entries. Three ignored frontend
build outputs are intentionally absent; their committed embedded counterparts
match the retained hashes, and a fresh frontend build remains required.

The baseline binary refused the new development flag with exit 2. The new focused
tests cover explicit namespace requirements, foreign admission rejection,
authoritative Project/parent identities, empty-scope rejection, recovery writes
and retained namespace-scoped reservation recovery. Broad qualification and
fresh runtime acceptance are recorded separately in the
[current matrix](current-acceptance.md) and [adoption history](adoption-record.md).

The clean `014c27b3` archive now builds the manager, dashboard, worker/verifier,
credential proxy, push, reporter and fixture Git HTTP server through their
repository Dockerfiles. All seven images are loaded into the dedicated Stage Kind
cluster and have explicit manifest-digest aliases verified through CRI. The CLI
also compiles from that archive with Go 1.26.3 and no Go overlay/workspace flags.
The manager compiler is Go 1.26.4; the worker carries Go 1.26.5 and Python 3.13.14.
Exact commands, input/image identities, logs and installed Python versions are in
[repository build evidence](evidence/stage-repository-build-qualification.json).
The original disk-full build failure and subsequent capacity/recovery actions
remain recorded. Build cache reuse is permitted; byte-identical images and
snapshot-pinned operating-system package repositories are not demonstrated.
Original manager/dashboard deployments remain unchanged. The fresh namespace
uses a namespaced RoleBinding to the existing manager role, with no new
ClusterRoleBinding. Its webhook registrations select only the fresh namespace.
Namespace access probes and authoritative missing-Project rejection pass.
Inference profile `namespaces`, revision, URL and CA reference must all be
reconciled with the installation; copying a previous namespace grant is rejected.
The first zero-overlay A01 run failed during endpoint Job admission because one
query still requested cluster-wide inventory. Its Unknown attempt and 10-cent
conservative settlement remain retained; it will not be revived. The namespace-inventory correction is checkpointed at `1b11959f`, passes
required lint/unit checks, and all seven images plus the CLI rebuild from its
verified Git archive. Each exact runtime digest resolves through CRI. Only the
new qualification manager rolls out; the corresponding A01 Project later accepts.
Namespaced installations own only their configured inventory; separately
installed managers still require disjoint endpoint capacity. Empty-scope
installations retain cluster-wide inventory.
See [runtime evidence](evidence/stage-clean-runtime-qualification.json).
Clean native A01 subsequently accepts on `1b11959f`; clean A02 on `a0fbf612`
fails positive executor overlap and advancement-bound check replacement. The
contention/bounded-check composition now builds all seven images and the CLI
from clean `cd961494`, with exact CRI identities and no overlays. Its isolated
manager was Ready; the fresh unchanged parallel fixture ended FAIL at its bounded
capture: no executor overlap, and a containing outcome remained suspended past
its original windows. Bounded Task replacement acceptance passed independently.
The focused expiry correction `afc2fdfb` passes source qualification and all seven
clean image builds plus CLI. Its manager rollout preserves namespace configuration,
and the original expired outcome stops and settles Unknown once. Eleven paid
archives reconcile 20 fixture cents / 200 tokens; no pending usage or active
worker Pods remain. This is recovery of a failed attempt, without new acceptance.
See [expiry build evidence](evidence/stage-outcome-expiry-repository-build.json)
and [live recovery](evidence/stage-outcome-activation-expiry.json). Dashboard
is built/loaded, but fresh workbench deployment and browser correlation remain
pending. See [current build evidence](evidence/stage-bounded-check-repository-build.json).


The accepted-condition correction `7f712273` subsequently passes all seven clean
repository image builds plus CLI, zero overlays and exact Kind CRI identities.
Only the isolated manager image/source annotation rolls out. A bounded live
observation preserves both retained TaskAccepted conditions for 65 seconds /
12 captures, with original accounting and 26 native repository catalogs exact.
This does not accept the failed A02 run or establish latency/concurrency gains.
Dashboard remains built/loaded with fresh deployment and browser qualification
pending. See [the latest build receipt](evidence/stage-accepted-condition-repository-build.json).

The subsequent `9f1f5fb0` admission-read correction now passes all seven clean
repository image builds plus CLI and verified Kind identities, with zero overlays.
Only the isolated manager image/source annotation changes; both original accepted
conditions stay stable for 60 seconds / 11 captures, with original accounting and
26 Git catalogs exact. [Current build receipt](evidence/stage-admission-reads-repository-build.json)
records scope and limits. No fresh concurrent acceptance or browser gain is claimed.

## Isolated host-backed Kind storage

The 2026-10-07 [storage receipt](evidence/stage-host-backed-kind-storage-20261007.json)
qualifies one development node, `tide-host-backed-20261007`, for subsequent
candidate integration. Its task-owned 12 GiB sparse host file is loop-mounted
ext4; `/var/lib/containerd`, kubelet, etcd, local-path PVCs and Pod/container logs
use that filesystem. Actual containerd 2.2.0 overlay snapshots, a tiny OCI import
and clean marker remount pass before Kind creation. The original 7 GiB host floor
and 625,229,824-byte import margin remain unchanged.

Kind 0.31.0 uses the pinned v1.33.7 base through its original entrypoint. Because
Kind's automatic `/var` volume would copy about 463 MiB onto the nearly full
shared VM, a minimal audited derived node layer adds a wrapper and whiteouts
`/var`; exact fresh-image seed files are preserved on the owned ext4 filesystem
and restored once. No retained cluster's live store is copied. The node receives
2 CPU / 3 GiB limits before upstream initialization. Bootstrap passes in
116.55 / 600 seconds. Private kubeconfig/context leave the default unchanged.

Independent API, etcd, CoreDNS, local-path, actual PVC write/image execution,
DNS and Kubernetes Service connectivity pass. Exactly one owned-node restart
preserves ConfigMap data/resourceVersion, four fixture UIDs, PVC marker
inode/size/mtime/hash, Node UID, 10 Pod UIDs and 11 image identities. Final gates
finish in 231.25 / 300 seconds; real DNS recovers at 227.07 seconds after a
failure despite cached Ready. Initial helper-image, RBAC and DNS failures remain
recorded. Pod restarts are 1, or 2 for local-path; they are not reset.

Parent independently confirms current readiness, traffic, storage devices and
marker/image/object identity. All 94 retained financial scopes/specs and 39
accepted conditions remain exact. Retained manager/dashboard UIDs, pins,
readiness and restarts 4/2 remain unchanged, as do Docker settings and default
kubeconfig bytes/context. Full retained Pod-status exactness fails: the existing
repository seed init-container deliberately exits on an existing repository and
continues retrying (253 to 258). Its original UID/PVC and listener recovery remain
preserved. Historical zero-restart failure and seed idempotence gap stay open.

This is one development node and one restart, not host-reboot or production
storage durability qualification. The file remains in a private `/tmp` packet;
the wrapper's stale initial loop attachment was retired and its active loop is
retained. Inspect actual receiving-filesystem footprint plus the original margin
before each candidate import. No TIDE candidate is deployed and no inference or
A02 acceptance occurs here. Next: canonical manager import, fresh current
dashboard/support builds, and the unchanged concurrent Task/join acceptance run.
