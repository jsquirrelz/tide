# Command isolation

The LangGraph runtime uses Bubblewrap for model-selected commands, read-only Git tools and repository test commands. The trusted Python runtime still owns worktree creation, commits and envelope publication. A command sees a read-only container filesystem, its own writable worktree (or staged test copy), read-only `.git`, private temporary directories and a separate PID namespace. Network access continues to use the pod's egress policy.

File-writing tools reject `.git` paths and use directory file descriptors with no-follow traversal and atomic replacement. This prevents parent-symlink races and avoids changing another file through a planted hard link. Commands cannot alter sibling evidence or the runtime's code. These restrictions protect writes; they do not establish per-task confidentiality within a Project. Accepted memory must remain in a separate service/store.

Before committing, the executor checks its complete Git delta (committed changes
since the checkout base plus uncommitted changes) against declared output paths.
An undeclared write fails even if it was committed during the agent loop. The
controller honors that runtime failure; it does not attribute recent writes
elsewhere on the shared Project PVC to the Task. Planning artifacts, sibling
worktrees and Git transport metadata are separate from the Task's output delta.
Custom runtimes must enforce the same declared-output contract.

## Runtime requirements

The image includes Bubblewrap. Linux and the container runtime must permit unprivileged user, mount and PID namespaces. No root container, added capabilities, privileged mode or service-account permission is required. A startup probe runs before model construction and fails closed when isolation is unavailable; there is no unrestricted-shell fallback or production disable switch.

Docker's default seccomp policy blocks namespace creation in the tested environment. The local proof below relaxes seccomp for that disposable container only. Production needs a reviewed runtime/seccomp policy permitting the required namespace operations; do not copy `seccomp=unconfined` into a deployment as an installation default. TIDE does not modify node policy or chart security defaults. Prove startup and command isolation on the intended worker nodes before upgrading the runtime image.

Nodes with AppArmor add two conditions. Ubuntu 24.04 denies unprivileged user namespaces while `kernel.apparmor_restrict_unprivileged_userns` is 1, and a container runtime's default AppArmor profile can deny the sandbox's mounts. The startup probe fails closed in both cases; the node administrator decides whether to permit them.

`/proc` is hidden because mounting a new proc filesystem beneath a container runtime's masked proc paths can fail. Programs requiring proc introspection are currently unsupported. Git and a standard-library Go test pass the container probe; this is not a compatibility claim for every build system. Go gets an explicit GOROOT. Temporary directories and build caches are private to each command and disappear afterward; account for repeated builds in workload measurements.

The PID namespace is torn down when the command ends or times out, including background children. Filesystem isolation does not authenticate model claims: verify outputs independently, and keep accepted memory and trusted receipts outside agent-controlled storage. Custom runtime images require their own equivalent isolation proof.

## Command output limits

Git reads, model commands and staged gates share a 1 MiB combined stdout/stderr capture limit. Pipes are read concurrently in bounded binary chunks. Exceeding the limit terminates the sandbox, returns exit code 125 and marks the retained output incomplete; a gate cannot pass on overflow. Invalid UTF-8 is replaced during decoding after the byte limit is enforced. A monotonic deadline also covers commands that close their pipes before exiting. Timeout returns 124, and termination reaps the supervisor and closes pipes without an unbounded cleanup read.

## Command time limits

Acceptance commands share the verification Job's wall clock, less a third of it, at least 180 and at most 1200 seconds, kept for the model, and each gets at least 60 seconds. A verification Job has 3600 seconds, or less when the Stage's `verification.maxDuration` leaves less, so the commands together have up to 40 minutes. A command that runs out returns 124 and the work is not accepted.

The verifier model is shown the recorded result of those commands. It does not run them again: its worktree is read-only, so a second run could only repeat the result or time out and contradict it.

## Local proof

This creates only a disposable container and tmpfs workspace; it makes no model requests:

```bash
docker build -t tide-hardening-runtime:local -f cmd/tide-langgraph-verifier/Dockerfile .
docker run --rm --cap-drop ALL --security-opt no-new-privileges \
  --security-opt seccomp=unconfined \
  --tmpfs /workspace:uid=1000,gid=1000 \
  --mount type=bind,src="$PWD/hack/scripts/probe-command-sandbox.py",dst=/probe.py,readonly \
  --entrypoint python tide-hardening-runtime:local /probe.py
```

The same probe also passed inside a non-root Kubernetes 1.33.7 Kind pod with all capabilities dropped and no pod seccomp override, while Cilium 1.20.1 enforced dispatch egress. This local result does not establish compatibility on other worker-node policies.

The probe checks sibling writes, symlink escape, truncation, permission changes, deletion, Git metadata mutation, runtime code mutation, process cleanup after success/timeout, normal file authoring, shared-branch finalization and a staged Go gate. Portable Python unit tests use an explicit test-only sandbox seam; they do not substitute for this Linux proof.

The implementation follows Bubblewrap's mount and PID isolation mechanisms. See the [upstream project](https://github.com/containers/bubblewrap) and [Debian Bookworm manual](https://manpages.debian.org/bookworm/bubblewrap/bwrap.1.en.html).
