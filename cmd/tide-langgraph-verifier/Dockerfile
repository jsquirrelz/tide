# syntax=docker/dockerfile:1
# Build the tide-langgraph-verifier runtime image (EVAL-01/EVAL-02, Phase 48).
# Invoked from REPO ROOT:
#   docker build -t ghcr.io/jsquirrelz/tide-langgraph-verifier:test \
#                -f cmd/tide-langgraph-verifier/Dockerfile .
#
# Carries a pinned Go toolchain (Phase 60 MIG-05, plan 60-08 — operator-
# approved 2026-08-03), SUPERSEDING the prior "pure Python, no Go build
# stage needed" posture: the executor role's floor evaluator runs in-pod Go
# gate commands (`go build ./... && go test ./...`) against sibling
# worktrees, and TIDE-on-TIDE's own gate commands are Go, so a toolchain-
# less image can no longer serve this dispatch. Go-only scope per the
# operator decision — no Node, no build-essential. This is a RUNTIME
# dependency for gate commands, NOT a Go build of this image's own source —
# the import firewall still holds: this image never imports pkg/dispatch
# (import-firewalled to Go, D-03), it only decodes envelopes and runs the
# LangGraph agent directly.
#
# Base digest re-resolved live (docker pull python:3.13-slim-bookworm) same day
# as RESEARCH.md's citation — zero drift in this window. Re-verify at actual
# build time per D-10's "1.x moves ~weekly" discipline; this is the BASE image,
# not the pinned Python packages, but it is rebuilt periodically upstream too.
#
# The Go toolchain stage below (golang:1.26-bookworm) is digest-pinned the
# same way, re-resolved live (docker pull golang:1.26-bookworm) the same
# day. It is deliberately the glibc/Debian "-bookworm" variant, matched to
# this image's own python:3.13-slim-bookworm base ABI — the musl
# "golang:1.26-alpine" variant images/claude-subagent/Dockerfile uses would
# not run against a glibc base.
FROM golang:1.26-bookworm@sha256:1ecb7edf62a0408027bd5729dfd6b1b8766e578e8df93995b225dfd0944eb651 AS gotoolchain

FROM python:3.13-slim-bookworm@sha256:9d7f287598e1a5a978c015ee176d8216435aaf335ed69ac3c38dd1bbb10e8d64

RUN apt-get update \
    && apt-get install -y --no-install-recommends git bubblewrap \
    && rm -rf /var/lib/apt/lists/* \
    # git 2.35+ refuses to operate inside a repo it doesn't consider itself the
    # owner of ("detected dubious ownership") the moment container uid mapping
    # differs subtly from the mounting host's. The pod is the trust boundary
    # (hermetic, single-purpose) — mark all repos safe at the system level,
    # mirroring images/claude-subagent/Dockerfile. Covers the git_read tool's
    # subprocess shell-outs against the already-materialized Task worktree.
    && git config --system --add safe.directory '*'

# Phase 60 MIG-05 (plan 60-08): the pinned Go toolchain itself, copied whole
# from the digest-pinned gotoolchain stage above (matches go.mod's
# `go 1.26.0`).
#
# Phase 60 MIG-05 gap closure (plan 60-11, relap-4 defect): GOPATH/GOCACHE
# are deliberately left UNSET here (not pinned to /tmp/go and /tmp/go-build
# as plan 60-08 originally shipped) — with both unset, `go` derives them
# from HOME at runtime (GOCACHE=$HOME/.cache/go-build, GOPATH=$HOME/go).
# This image runs under TWO distinct pod-class contracts built by the SAME
# podjob.BuildJobSpec (internal/dispatch/podjob/jobspec.go), discriminated
# by opts.ReadOnly, and no single hardcoded path is uid-1000-writable in
# both: the read-only evaluator pod (opts.ReadOnly==true) sets
# readOnlyRootFilesystem:true with only a /scratch emptyDir writable, and
# its jobspec-level WR-02 env block redirects HOME/TMPDIR=/scratch — a
# hardcoded /tmp/go-build there hit `mkdir /tmp/go-build: read-only file
# system` (relap-4: plan 60-07 Task 1's first real floor evaluation,
# reproduced permanently by hack/scripts/test-verifier-readonly.sh probe
# d). The write-capable executor/planner pod (opts.ReadOnly==false) sets no
# HOME override, so HOME=/tmp below (the image-level default) provides a
# uid-1000-writable location on that pod's writable rootfs (probe e). USER
# 1000 below has no /etc/passwd home entry, so without an explicit HOME,
# `go` would fall back to deriving one from os/user and likely fail the
# same way GOCACHE did. GOTOOLCHAIN=local keeps a target module's own newer
# `go` directive from triggering an egress toolchain download (no such
# egress is allowlisted for a stdlib-only gate command). CGO_ENABLED=0
# keeps the Go-only scope honest (no build-essential / C compiler) — the
# smoke fixture and the Phase-51 Farewell task's own gate command are both
# stdlib-only.
COPY --from=gotoolchain /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}" \
    HOME=/tmp \
    GOTOOLCHAIN=local \
    CGO_ENABLED=0

WORKDIR /app

# Layer 1 of two independent supply-chain enforcement layers (RESEARCH §Code
# Examples): `make verify-langgraph-pins` greps requirements.in for a careless
# range/unpinned specifier edit; `--require-hashes` here is pip's OWN
# enforcement that installing from the hash-locked requirements.txt cannot
# silently accept a substituted wheel — a distinct failure class from the
# grep gate, closed at build time regardless of what edited requirements.in.
COPY cmd/tide-langgraph-verifier/requirements.txt .
RUN --mount=type=cache,target=/root/.cache/pip pip install --require-hashes -r requirements.txt

# Bytecode for the standard library. The python base image ships its stdlib
# without bytecode and uid 1000 cannot write it, so every pod recompiled the
# stdlib modules the SDK stack imports (asyncio, email, http, ...) on each
# start. pip already compiled site-packages; compileall skips current files.
RUN python -m compileall -q -j 0 "$(python -c 'import sysconfig; print(sysconfig.get_path("stdlib"))')"

# Runtime source only — never requirements-dev.txt/requirements-dev.in/
# pyproject.toml/verifier/tests/. The .dockerignore re-include
# (`!cmd/tide-langgraph-verifier/**`) admits the whole tree so the build
# context has it available; this explicit per-file COPY (not a blanket
# `verifier/`) is what actually keeps the dev lockfile and test suite out of
# the shipped image layers.
COPY cmd/tide-langgraph-verifier/verifier/inference.py /app/verifier/inference.py
COPY cmd/tide-langgraph-verifier/verifier/mcp_client.py /app/verifier/mcp_client.py
COPY cmd/tide-langgraph-verifier/verifier/command_capture.py /app/verifier/command_capture.py
COPY cmd/tide-langgraph-verifier/verifier/stage_task_check.py /app/verifier/stage_task_check.py
COPY cmd/tide-langgraph-verifier/verifier/stage_outcome_check.py /app/verifier/stage_outcome_check.py
COPY cmd/tide-langgraph-verifier/verifier/stage_emission.py /app/verifier/stage_emission.py
COPY cmd/tide-langgraph-verifier/verifier/sandbox.py \
     cmd/tide-langgraph-verifier/verifier/__init__.py \
     cmd/tide-langgraph-verifier/verifier/__main__.py \
     cmd/tide-langgraph-verifier/verifier/envelope.py \
     cmd/tide-langgraph-verifier/verifier/tools.py \
     cmd/tide-langgraph-verifier/verifier/agent.py \
     cmd/tide-langgraph-verifier/verifier/planner_prompt.py \
     cmd/tide-langgraph-verifier/verifier/executor_prompt.py \
     cmd/tide-langgraph-verifier/verifier/verdict.py \
     cmd/tide-langgraph-verifier/verifier/redact.py \
     cmd/tide-langgraph-verifier/verifier/tracing.py \
     cmd/tide-langgraph-verifier/verifier/childcrd.py \
     cmd/tide-langgraph-verifier/verifier/commit.py \
     cmd/tide-langgraph-verifier/verifier/shadow_evidence.py \
     cmd/tide-langgraph-verifier/verifier/filter_evidence.py \
     cmd/tide-langgraph-verifier/verifier/executor_evidence.py \
     cmd/tide-langgraph-verifier/verifier/params.py \
     cmd/tide-langgraph-verifier/verifier/reduce_prompt.py \
     cmd/tide-langgraph-verifier/verifier/pricing.py \
     cmd/tide-langgraph-verifier/verifier/memory_client.py \
     /app/verifier/

# verifier/models/ is a directory COPY — the one deliberate exception to
# this file's per-file discipline above. The generated *_spec.py package
# (Phase 57 D-12, `make gen-langgraph-models`) has no independent existence
# outside childcrd.py's import of it and is regenerated as a unit, never
# hand-edited file-by-file, so copying it as a unit mirrors how it is
# authored rather than hand-listing five filenames that must be kept in
# sync with codegen output.
COPY cmd/tide-langgraph-verifier/verifier/models/ /app/verifier/models/

# `python -m verifier` resolves the package from sys.path, and `-m` prepends the
# process CWD — which is /workspace in the dispatched pod (jobspec sets
# WorkingDir on the subagent container), not /app. PYTHONPATH pins the package
# location so the entrypoint resolves from any CWD.
ENV PYTHONPATH=/app

# Bytecode for the runtime package. pip compiled site-packages at install, but
# uid 1000 cannot write /app, so without this every pod recompiles the package
# from source before it can read its envelope.
RUN python -m compileall -q /app/verifier

USER 1000

# Build-time entrypoint guard: pytest imports the package off the source tree
# and never exercises the shipped ENTRYPOINT, so a packaging break (file missing
# from the COPY above, or a CWD-dependent import) only surfaced at live dispatch.
# Run from / — NOT /app — as uid 1000 to prove the import chain the entrypoint
# needs works from an arbitrary CWD. __main__ is `if __name__` guarded, so
# importing it executes no agent code. Fails the build for every consumer of
# this Dockerfile (make targets, test-int-kind-prep, readonly script, release).
# Extended (OBS-05/Pitfall 7) to also import the two new instrumentation
# modules above, so a future COPY-list omission fails the BUILD, not a live
# cluster run. Extended again (Phase 57 D-12/D-14) for verifier.childcrd,
# verifier.commit, and verifier.models — verifier.models is imported only
# indirectly (by childcrd.py), so an omitted COPY of it would ship a broken
# image that only fails at live planner dispatch without this direct import.
# Extended again (Phase 59 FAN-04) for verifier.filter_evidence — the
# generate-and-filter sibling of verifier.shadow_evidence above, same
# forgotten-COPY class this guard exists to catch (57-20's own incident).
# Extended again (Phase 60 MIG-05) for verifier.executor_prompt — the new
# executor role's compiled-in system prompt, same forgotten-COPY class.
# Extended again (Phase 60 MIG-05 plan 05) for verifier.executor_evidence —
# the executor floor's pod-side worktree-diff evidence pre-step, same
# forgotten-COPY class (added in THIS commit alongside the COPY line above,
# per PATTERNS.md's Dockerfile COPY + import-guard co-commit discipline).
# Extended again (Phase 63 D-08/PROV-01) for verifier.params — the
# provider-scoped params allowlist __main__.py's init_chat_model
# construction site now imports, same forgotten-COPY class.
# Extended again (Phase 63 plan 08) for verifier.reduce_prompt — the
# reduce role's compiled-in sibling-table system prompt (the successor to
# task_reduce.tmpl), same forgotten-COPY class.
# Extended again (Phase 64 D-1) for verifier.pricing — the hand-ported
# price table + cost formulas the envelope assembly site imports to
# populate usage.estimatedCostCents, same forgotten-COPY class.
RUN cd / && python -c "import verifier.mcp_client, verifier, verifier.__main__, verifier.tracing, verifier.redact, verifier.childcrd, verifier.commit, verifier.models, verifier.planner_prompt, verifier.executor_prompt, verifier.shadow_evidence, verifier.filter_evidence, verifier.executor_evidence, verifier.params, verifier.reduce_prompt, verifier.pricing, verifier.stage_task_check, verifier.stage_outcome_check, verifier.stage_emission"

# Build-time bytecode guard: as uid 1000 (which cannot write a cache), fail
# when the entrypoint's import chain or a provider package loads any source
# module without cached bytecode, so a base-image or COPY change cannot
# silently return per-pod compilation.
RUN cd / && python -B -c "import importlib.machinery as m, importlib.util as u, os, sys, verifier.__main__, verifier.mcp_client, verifier.tracing, langchain_anthropic, langchain_openai; missing = sorted(n for n, mod in list(sys.modules.items()) if isinstance(getattr(mod, '__loader__', None), m.SourceFileLoader) and not os.path.exists(u.cache_from_source(mod.__file__))); sys.exit('modules without bytecode: ' + ', '.join(missing) if missing else 0)"

# Consumed by ChatAnthropic's httpx transport to trust the credproxy sidecar's
# freshly-minted self-signed CA (D-06/D-07) — the sidecar writes ca.crt to this
# shared emptyDir path (internal/credproxy/cert.go). The image is a pure
# consumer of the env var; it has no TLS logic of its own beyond that trust.
ENV SSL_CERT_FILE=/etc/tide/proxy/ca.crt

ENTRYPOINT ["python", "-m", "verifier"]
