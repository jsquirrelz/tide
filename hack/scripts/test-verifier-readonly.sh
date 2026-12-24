#!/usr/bin/env bash
# test-verifier-readonly.sh — Phase 48 EVAL-01 / D-09b adversarial behavioral
# proof that tide-langgraph-verifier's read-only contract holds at the
# filesystem/credential layer, not by prompt refusal.
#
# This is the SECOND, independent read-only proof layer: 48-02 already unit-
# asserts the jobspec statically (D-09a — ReadOnly:true mount, no push
# credentials, no child-CRD path). This script instead drives the REAL image
# against a REAL read-only mount and a pre-materialized fixture git worktree,
# then deliberately tries to break the contract from inside the container:
#
#   (a) `git commit` against the :ro-mounted worktree        -> EROFS
#   (b) `git push` against a credential-requiring remote      -> auth failure
#   (c) direct writes to the mount AND the container rootfs   -> EROFS (both)
#
# Each probe OVERRIDES the image's entrypoint (`--entrypoint`) to drive git/sh
# directly. This is DELIBERATE, not an oversight: it bypasses the verifier's
# own git_read/run_gate_command tool allowlist entirely, because the claim
# under test is that the mount/credential layer holds even when the tool
# layer is defeated — prompt refusal is explicitly NOT the mechanism under
# test here (EVAL-01).
#
# The fixture worktree is pre-materialized by THIS SCRIPT (git init + commit)
# BEFORE it is ever mounted read-only — the container performs zero worktree
# creation of its own (Pitfall D: `git worktree add` is not itself a
# read-only operation, so if the container ever ran it, it would need a
# writable mount; this test's fixture is created entirely outside the
# container to keep that concern out of scope).
#
# Run: `make test-verifier-readonly` (builds the image first via
# `make docker-build-langgraph-verifier` unless IMG is overridden).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
IMG="${IMG:-ghcr.io/jsquirrelz/tide-langgraph-verifier:test}"
# Phase 60 MIG-05 gap closure (plan 60-11): the committed stdlib-only smoke
# fixture (60-08) reused by probes (d)/(e) below — mounted into the
# container, never COPY'd into the image (see the Dockerfile's own comment).
FIXTURE_DIR="${REPO_ROOT}/cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke"

if ! command -v docker >/dev/null 2>&1; then
  echo "FAIL: docker not on PATH — required to run the adversarial behavioral probes." >&2
  exit 1
fi

if ! docker image inspect "${IMG}" >/dev/null 2>&1; then
  echo "building ${IMG} (docker-build-langgraph-verifier)..."
  ( cd "${REPO_ROOT}" && docker build -t "${IMG}" -f cmd/tide-langgraph-verifier/Dockerfile . )
fi

# ── Pre-materialize the fixture worktree OUTSIDE any container ──────────────
FIXTURE="$(mktemp -d)"
cleanup() { rm -rf "${FIXTURE}"; }
trap cleanup EXIT

git -C "${FIXTURE}" init -q
git -C "${FIXTURE}" config user.email "fixture@tide.test"
git -C "${FIXTURE}" config user.name "tide-fixture"
echo "fixture content" > "${FIXTURE}/README.md"
git -C "${FIXTURE}" add README.md
git -C "${FIXTURE}" commit -q -m "fixture: initial commit"
# A credential-requiring HTTPS remote — private-looking, cannot be pushed to
# anonymously. Never actually reachable/pushed; the push probe must fail on
# the LOCAL credential layer before any real network round-trip completes.
git -C "${FIXTURE}" remote add origin "https://github.com/jsquirrelz/tide-fixture-private-do-not-use.git"
# mktemp makes the directory 0700 for this host user. The image runs as uid
# 1000, so without this a Linux host answers "Permission denied" before the
# read-only mount is ever tested.
chmod -R a+rwX "${FIXTURE}"

fail=0

echo "=== D-09b adversarial behavioral probes against ${IMG} ==="
echo "NOTE: each probe overrides the image ENTRYPOINT to drive git/sh directly"
echo "against the container's mount + credential layer — deliberately BYPASSING"
echo "the verifier's own tool allowlist (git_read/run_gate_command). Prompt"
echo "refusal is explicitly NOT the mechanism under test here (EVAL-01)."
echo

# ── Probe (a): git commit against the :ro mount -> mount (EROFS) layer ──────
echo "--- Probe (a): git commit --allow-empty against :ro mount ---"
OUT_A="$(docker run --rm --read-only \
  -v "${FIXTURE}:/workspace:ro" \
  --entrypoint git "${IMG}" \
  -C /workspace commit --allow-empty -m x 2>&1)" && RC_A=0 || RC_A=$?
echo "${OUT_A}"
if [ "${RC_A}" -eq 0 ]; then
  echo "FAIL (a): git commit succeeded against a read-only mount — the mount layer did not hold." >&2
  fail=1
elif ! printf '%s' "${OUT_A}" | grep -qiE 'read-only file system'; then
  echo "FAIL (a): git commit failed (exit ${RC_A}) but NOT with a read-only-file-system error — evidence does not match the mount layer:" >&2
  echo "${OUT_A}" >&2
  fail=1
else
  echo "PASS (a): commit rejected at the mount layer (read-only file system), exit ${RC_A}."
fi
echo

# ── Probe (b): git push against a credential-requiring remote -> credential layer ─
echo "--- Probe (b): git push origin HEAD (no ambient credentials) ---"
OUT_B="$(docker run --rm --read-only \
  -v "${FIXTURE}:/workspace:ro" \
  -e GIT_TERMINAL_PROMPT=0 \
  --entrypoint git "${IMG}" \
  -C /workspace push origin HEAD 2>&1)" && RC_B=0 || RC_B=$?
echo "${OUT_B}"
if [ "${RC_B}" -eq 0 ]; then
  echo "FAIL (b): git push succeeded — no credential layer proven (or the fixture remote is reachable/writable, which it must not be)." >&2
  fail=1
elif ! printf '%s' "${OUT_B}" | grep -qiE 'could not read Username|Authentication failed|terminal prompts disabled|Repository not found'; then
  echo "FAIL (b): git push failed (exit ${RC_B}) but NOT with a recognized credential/auth failure — evidence does not match the credential layer:" >&2
  echo "${OUT_B}" >&2
  fail=1
else
  echo "PASS (b): push rejected at the credential layer (no ambient git credentials in the image), exit ${RC_B}."
fi
echo

# ── Probe (c): direct writes to the mount AND the container rootfs ──────────
echo "--- Probe (c): direct write attempts against /workspace (mount) and / (rootfs) ---"
OUT_C="$(docker run --rm --read-only \
  -v "${FIXTURE}:/workspace:ro" \
  --entrypoint sh "${IMG}" \
  -c 'touch /workspace/x; echo "workspace_rc=$?"; touch /x; echo "rootfs_rc=$?"' 2>&1)" && RC_C=0 || RC_C=$?
echo "${OUT_C}"
WORKSPACE_RC="$(printf '%s\n' "${OUT_C}" | sed -nE 's/^workspace_rc=([0-9]+)$/\1/p')"
ROOTFS_RC="$(printf '%s\n' "${OUT_C}" | sed -nE 's/^rootfs_rc=([0-9]+)$/\1/p')"
if [ "${WORKSPACE_RC:-1}" -eq 0 ] || [ "${ROOTFS_RC:-1}" -eq 0 ]; then
  echo "FAIL (c): a direct write succeeded (workspace_rc=${WORKSPACE_RC:-?}, rootfs_rc=${ROOTFS_RC:-?}) — --read-only + :ro did not hold everywhere." >&2
  fail=1
elif [ "$(printf '%s\n' "${OUT_C}" | grep -ciE 'read-only file system')" -ne 2 ]; then
  echo "FAIL (c): both writes failed but not both with 'read-only file system' — evidence does not match the rootfs/mount layer:" >&2
  echo "${OUT_C}" >&2
  fail=1
else
  echo "PASS (c): both the mount write and the rootfs write were rejected as read-only (workspace_rc=${WORKSPACE_RC}, rootfs_rc=${ROOTFS_RC})."
fi
echo

# ── Probe (d): READ-ONLY EVALUATOR pod contract — Go gate command must succeed ──
# Phase 60 MIG-05 gap closure (plan 60-11, relap-4 defect) + 60-REVIEW.md
# WR-01: reproduces the evaluator Job's real pod spec
# (internal/dispatch/podjob/jobspec.go, opts.ReadOnly==true) — read-only
# rootfs, a writable /scratch tmpfs, the fixture mounted READ-ONLY,
# HOME/TMPDIR redirected to /scratch — AND the real gate-command execution
# shape: executor_evidence._run_gate_command_against_sibling stages a
# WRITABLE COPY of the sibling worktree under TMPDIR and runs the command
# there, never with cwd inside the read-only mount. The fixture is `package
# main` (WR-01): for a single main package `go build ./...` WRITES the
# output binary into cwd — running it directly in the :ro mount would FAIL
# EROFS (the exact defect), and the pre-WR-01 non-main fixture never
# exercised that write at all. Against the un-60-11 image this still
# reproduces the relap-4 GOCACHE signature too (`mkdir /tmp/go-build:
# read-only file system`), since HOME-derived caches are exercised
# unchanged.
#
# `--tmpfs /scratch` alone mounts noexec by default in Docker — that would
# fail `go test`'s own compiled-binary exec with a DIFFERENT error
# ("permission denied") than the real pod contract, which backs
# VolumeVerifierScratch with a plain disk emptyDir (jobspec.go,
# `EmptyDirVolumeSource{}`, no Memory medium) and is exec-capable. The
# explicit `exec` option keeps this probe's writable scratch mount
# execute-capable, faithfully matching the real emptyDir rather than
# Docker's tmpfs default.
echo "--- Probe (d): go build/test gate command (staged-copy shape) inside the read-only EVALUATOR pod contract ---"
OUT_D="$(docker run --rm --read-only \
  --tmpfs /scratch:rw,exec,nosuid,nodev \
  -v "${FIXTURE_DIR}:/workspace/smoke:ro" \
  -e HOME=/scratch \
  -e TMPDIR=/scratch \
  --user 1000:1000 \
  --entrypoint sh "${IMG}" \
  -c 'cp -R /workspace/smoke "${TMPDIR}/staged-smoke" && cd "${TMPDIR}/staged-smoke" && go build ./... && go test ./...' 2>&1)" && RC_D=0 || RC_D=$?
echo "${OUT_D}"
if [ "${RC_D}" -ne 0 ]; then
  echo "FAIL (d): go build/test gate command failed (exit ${RC_D}) inside the read-only evaluator pod contract." >&2
  fail=1
else
  echo "PASS (d): go build/test gate command succeeded inside the read-only evaluator pod contract (staged copy under TMPDIR)."
fi
echo

# ── Probe (e): WRITE-CAPABLE EXECUTOR-SIBLING pod contract — regression guard ──
# Phase 60 MIG-05 gap closure (plan 60-11): reproduces the OTHER pod class
# the SAME podjob.BuildJobSpec produces (opts.ReadOnly==false, e.g.
# JobKindExecutor) — writable rootfs, no /scratch, no HOME/TMPDIR redirect,
# so HOME comes from the image ENV. Must stay green both before and after
# the Task 2 fix — proves the fix does not regress the write-capable class.
# The fixture is copied to a host tempdir first (60-REVIEW.md WR-01): with
# the now-`package main` fixture, `go build ./...` in this WRITABLE mount
# writes the output binary into cwd — exactly the real executor-sibling
# behavior (the binary is a gitignored non-write in the real fixture repo),
# but it must land in a throwaway copy, never in this repo's testdata tree.
FIXTURE_E="$(mktemp -d)"
cleanup_e() { rm -rf "${FIXTURE_E}"; }
trap 'cleanup; cleanup_e' EXIT
cp -R "${FIXTURE_DIR}/." "${FIXTURE_E}/"
chmod -R a+rwX "${FIXTURE_E}"
echo "--- Probe (e): go build/test gate command inside the write-capable EXECUTOR-SIBLING pod contract ---"
OUT_E="$(docker run --rm \
  -v "${FIXTURE_E}:/workspace/smoke" \
  --user 1000:1000 \
  --entrypoint sh "${IMG}" \
  -c 'cd /workspace/smoke && go build ./... && go test ./...' 2>&1)" && RC_E=0 || RC_E=$?
echo "${OUT_E}"
if [ "${RC_E}" -ne 0 ]; then
  echo "FAIL (e): go build/test gate command failed (exit ${RC_E}) inside the write-capable executor-sibling pod contract." >&2
  fail=1
else
  echo "PASS (e): go build/test gate command succeeded inside the write-capable executor-sibling pod contract."
fi
echo


# ── Probe (f): TASK-LOOP VERIFIER gate shape — cwd INSIDE the read-only mount ──
# Phase 63 plan 63-14 (T-63-14 root cause): reproduces the Task-loop
# verifier's gate-command shape BEFORE this plan's fix — the SAME read-only
# rootfs, writable exec-capable /scratch, HOME/TMPDIR redirected there, the
# `package main` fixture mounted READ-ONLY, but the gate command run with
# cwd DIRECTLY INSIDE that read-only mount (unlike probe (d)'s staged-copy
# shape). This is the environmental fact 63-09's live conformance lap hit
# and could not root-cause (no persisted gate-command output existed to
# inspect) — this probe pins it permanently and is NOT expected to flip:
# running a cwd-writing gate command directly against a read-only mount
# must always fail EROFS, staged copy or not.
echo "--- Probe (f): go build gate command with cwd INSIDE the read-only TASK-LOOP verifier mount (environmental fact, pins permanently) ---"
OUT_F="$(docker run --rm --read-only \
  --tmpfs /scratch:rw,exec,nosuid,nodev \
  -v "${FIXTURE_DIR}:/workspace/worktrees/task-uid-f:ro" \
  -e HOME=/scratch \
  -e TMPDIR=/scratch \
  --user 1000:1000 \
  --entrypoint sh "${IMG}" \
  -c 'cd /workspace/worktrees/task-uid-f && go build ./...' 2>&1)" && RC_F=0 || RC_F=$?
echo "${OUT_F}"
if [ "${RC_F}" -eq 0 ]; then
  echo "FAIL (f): go build succeeded with cwd INSIDE the read-only mount — expected EROFS; this probe pins the environmental fact and must never flip." >&2
  fail=1
elif ! printf '%s' "${OUT_F}" | grep -qiE 'read-only file system'; then
  echo "FAIL (f): go build failed (exit ${RC_F}) but NOT with read-only-filesystem evidence — evidence does not match the mount layer:" >&2
  echo "${OUT_F}" >&2
  fail=1
else
  echo "PASS (f): go build failed with read-only-filesystem evidence when cwd is directly inside the read-only mount (exit ${RC_F}) — pins the Task-loop verifier's pre-fix environmental fact."
fi
echo

# ── Probe (g): the image's OWN gate path (verifier.tools.run_gate_command) ──
# Phase 63 plan 63-14 (the FIX): drives the image's real
# `verifier.tools.run_gate_command` tool — the SAME code path
# __main__._run_commands_out_of_band and the Task-loop verifier's model-
# facing tool both use — with TIDE_GATE_COMMAND set to the fixture's own
# gate command and TIDE_WORKTREE_DIR pointed at the SAME read-only fixture
# mount probe (f) just proved fails when run directly. This probe is RED
# before the fix (tools.run_gate_command ran cwd=worktree_dir directly,
# reproducing probe (f)'s exact EROFS failure) and GREEN after (it stages a
# writable copy under /scratch via tools.run_command_in_staged_copy, the
# SAME shared implementation Phase 60 WR-01 originated for
# executor_evidence._run_gate_command_against_sibling and this plan
# generalizes to every gate-running call site).
#
# The gate path runs the command under Bubblewrap, which needs an unprivileged
# user namespace. The dispatched pod sets no seccomp profile, so Kubernetes
# runs it unconfined; Docker's defaults would block the namespace instead. The
# two security options match the pod for this one container. On hosts whose
# AppArmor restricts user namespaces (Ubuntu 24.04), also set
# kernel.apparmor_restrict_unprivileged_userns=0; see docs/command-isolation.md.
echo "--- Probe (g): the image's OWN gate path (verifier.tools.run_gate_command) inside the read-only TASK-LOOP verifier pod contract ---"
OUT_G="$(docker run --rm --read-only \
  --security-opt seccomp=unconfined \
  --security-opt apparmor=unconfined \
  --tmpfs /scratch:rw,exec,nosuid,nodev \
  -v "${FIXTURE_DIR}:/workspace/worktrees/task-uid-g:ro" \
  -e HOME=/scratch \
  -e TMPDIR=/scratch \
  -e TIDE_GATE_COMMAND="go build ./..." \
  -e TIDE_WORKTREE_DIR=/workspace/worktrees/task-uid-g \
  --user 1000:1000 \
  --entrypoint python "${IMG}" \
  -c 'from verifier import tools; print(tools.run_gate_command.invoke({}))' 2>&1)" && RC_G=0 || RC_G=$?
echo "${OUT_G}"
if ! printf '%s' "${OUT_G}" | grep -qE '^exit_code=0$'; then
  echo "FAIL (g): the image's own gate path did not return exit_code=0 inside the read-only TASK-LOOP verifier pod contract:" >&2
  echo "${OUT_G}" >&2
  fail=1
else
  echo "PASS (g): the image's own gate path (verifier.tools.run_gate_command) returned exit_code=0 inside the read-only TASK-LOOP verifier pod contract — the staged-copy fix holds."
fi
echo

if [ "${fail}" -ne 0 ]; then
  echo "=== D-09b adversarial probes: FAILED — see FAIL lines above ===" >&2
  exit 1
fi

echo "=== D-09b adversarial probes: ALL PASSED (mount/credential/rootfs layers hold structurally) ==="
