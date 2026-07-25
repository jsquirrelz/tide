---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 05
subsystem: infra
tags: [docker, squid, egress, networkpolicy, ci, release, kind]

# Dependency graph
requires:
  - phase: 57 (57-02)
    provides: the write-capable authoring image whose bash/gate-command subprocess this proxy is the sanctioned egress path for
provides:
  - "images/tide-egress-proxy/ — a digest-pinned, non-root Squid forward-proxy image with a fail-closed, config-rendered hostname ACL"
  - "docker-build-egress-proxy Makefile target (single-arch :test build)"
  - "docker-buildx-snapshot ninth stanza (multi-arch snapshot build)"
  - "test-int-kind-prep build + kind-load wiring for tide-egress-proxy:test"
  - "release.yaml build-images matrix entry for tide-egress-proxy"
affects: [57-09 (chart egress.backend selector + NetworkPolicy), 57-11 (egress_policy_test.go kind spec)]

# Tech tracking
tech-stack:
  added: ["squid 6.12-r0 (Alpine v3.21 main repo)"]
  patterns:
    - "Marker-based template rendering in POSIX sh (awk index()-match substitution) instead of a templating library, matching the project's shell-entrypoint precedent (tide-git-http-server)"
    - "Fail-closed config rendering: absence of a valid input renders a comment, never an unconditional allow rule"

key-files:
  created:
    - images/tide-egress-proxy/Dockerfile
    - images/tide-egress-proxy/squid.conf.tmpl
    - images/tide-egress-proxy/entrypoint.sh
  modified:
    - Makefile
    - .github/workflows/release.yaml
    - .dockerignore

key-decisions:
  - "Squid runs as its own package-created uid/gid 31 (squid), not a minted uid 1000 — the proxy never touches the shared artifact PVC (no D-G3 fsGroup coupling), and /var/cache/squid + /var/log/squid are already owned by that uid out of the box"
  - "Rendered config and squid's PID file both live under /var/cache/squid (the one writable path) — squid's default /var/run/squid.pid is not writable by a non-root user, so pid_filename is redirected there in the template"
  - "entrypoint.sh forwards args verbatim to squid when given (e.g. --version) so acceptance/CI checks don't need a valid runtime config first; a dedicated render-only arg renders the config and exits without starting squid, for inspecting the fail-closed output"
  - "Listener port is configurable via TIDE_EGRESS_PROXY_PORT (default 3128), substituted through the same marker-replacement mechanism as the ACL, per the plan's 'single configurable port' requirement"

patterns-established:
  - "New published image full blast-radius checklist (PATTERNS.md Gap 4): Dockerfile location, single-arch make target, buildx snapshot stanza (+ corrected count), kind test-int preload, release matrix entry — all landed in one plan/commit set, avoiding the tide-langgraph-verifier precedent of shipping unwired for two phases"

requirements-completed: [MIG-01]

# Metrics
duration: ~20min
completed: 2026-07-24
---

# Phase 57 Plan 05: Egress Forward-Proxy Image Summary

**Digest-pinned Alpine+Squid forward-proxy image (`tide-egress-proxy`) with a runtime-rendered, fail-closed hostname ACL, wired through the full build/publish path (Makefile single-arch, buildx snapshot, kind preload, release matrix).**

## Performance

- **Completed:** 2026-07-24
- **Tasks:** 3/3
- **Files modified:** 6 (3 created under `images/tide-egress-proxy/`, 3 modified: Makefile, release.yaml, .dockerignore)

## Accomplishments

- Built `images/tide-egress-proxy/` — `alpine:3.21@sha256:...` base, `squid=6.12-r0` pinned from Alpine's own v3.21 `main` repo (no third-party sources, no curl-to-shell), running as squid's own non-root uid/gid 31
- `squid.conf.tmpl` + `entrypoint.sh` implement the fail-closed contract live-verified against a running proxy: an empty/unset `TIDE_EGRESS_ALLOWED_HOSTS` renders zero `http_access allow` rules (only the terminal `http_access deny all` fires); a populated allowlist renders an `acl ... dstdomain` line that squid's own `-k parse` accepts, and a live container proved the ACL functionally — an allowed host got a real proxied connection attempt (`TCP_MISS_ABORTED`, blocked only by the sandbox's own network isolation) while a non-allowlisted host got `TCP_DENIED/403`
- Per-entry validation drops (with a logged warning) any allowlist entry containing whitespace, a URL scheme, a path, or shell metacharacters — live-tested against `evil; rm -rf /`, `bad host`, and `http://scheme.com`, all three dropped while `github.com` and `.githubusercontent.com` passed
- Wired the full blast-radius checklist from PATTERNS.md Gap 4 in one plan: `docker-build-egress-proxy` make target, a ninth `docker-buildx-snapshot` stanza (plus corrected "8 component images" → "9" in both the target's help text and its `@echo`), `test-int-kind-prep` build + `kind load docker-image` lines, and the `release.yaml` `build-images` matrix entry (10 components total) — explicitly noting in the matrix comment that the chart key lands in plan 57-09, correcting the `tide-langgraph-verifier` precedent of shipping unwired for two phases

## Task Commits

1. **Task 1: Author the forward-proxy image with a config-rendered hostname ACL** - `742dd797` (feat)
2. **Task 2: Wire the image into the Makefile build and kind-load paths** - `642e0970` (feat)
3. **Task 3: Add the release build-images matrix entry** - `81397e62` (feat)

**Plan metadata:** committed alongside this SUMMARY (worktree mode — orchestrator merges and records the final metadata commit).

## Files Created/Modified

- `images/tide-egress-proxy/Dockerfile` - digest-pinned Alpine base, pinned Squid package install, non-root USER 31:31, ENTRYPOINT
- `images/tide-egress-proxy/squid.conf.tmpl` - hostname-ACL skeleton: configurable `http_port`, disabled ICP/HTCP peer discovery, no disk cache, `pid_filename` redirected to the writable cache dir, terminal `http_access deny all`
- `images/tide-egress-proxy/entrypoint.sh` - reads `TIDE_EGRESS_ALLOWED_HOSTS`/`TIDE_EGRESS_ALLOWED_HOSTS_FILE` (file takes precedence), validates each entry against a conservative hostname pattern, renders the marker-based template, execs squid (or forwards args verbatim, or renders-only)
- `Makefile` - `docker-build-egress-proxy` target, ninth `docker-buildx-snapshot` stanza + corrected component count, `test-int-kind-prep` build/load lines
- `.github/workflows/release.yaml` - `tide-egress-proxy` entry in the `build-images` matrix
- `.dockerignore` - re-include `images/tide-egress-proxy/entrypoint.sh` (the deny-all default was silently dropping the shell script from the build context; `squid.conf.tmpl` was already covered by the existing `!**/*.tmpl` re-include)

## Decisions Made

- Squid's own package-created uid 31 is the runtime user, not a minted uid 1000 — this image never mounts or writes the shared artifact PVC, so it has no D-G3 fsGroup coupling to other containers in the pod, and reusing the package's own ownership of `/var/cache/squid`/`/var/log/squid` avoids an extra `chown` step
- Rendered config + squid's PID file both live under `/var/cache/squid` (the single writable path referenced by the chart's future `emptyDir` mount) — discovered live that Squid's default `/var/run/squid.pid` is not writable by a non-root user and fails the container at startup; fixed by adding `pid_filename /var/cache/squid/squid.pid` to the template
- `entrypoint.sh` always renders the config first, then either forwards remaining args verbatim to squid (so `docker run ... --version` works without a prior valid config) or execs squid with the rendered config when no args are given; a `render-only` arg exists purely so the fail-closed acceptance criterion can be checked without starting a long-running foreground process

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `.dockerignore` was silently excluding `entrypoint.sh` from the build context**
- **Found during:** Task 1 (first `docker build` attempt)
- **Issue:** The repo's `.dockerignore` denies everything by default and re-includes only explicitly listed paths/globs. `squid.conf.tmpl` matched the existing `!**/*.tmpl` re-include, but `entrypoint.sh` matched nothing and the build failed with `"/images/tide-egress-proxy/entrypoint.sh": not found`.
- **Fix:** Added a re-include entry `!images/tide-egress-proxy/entrypoint.sh`, following the exact precedent of `tide-git-http-server`'s own `entrypoint.sh` re-include a few lines above it.
- **Files modified:** `.dockerignore`
- **Verification:** `docker build` succeeded after the fix; re-ran all Task 1 acceptance criteria green.
- **Committed in:** `742dd797` (part of Task 1 commit)

**2. [Rule 1 - Bug] The credproxy-topology "tell" acceptance check caught the plan's own explanatory comment**
- **Found during:** Task 1 (acceptance-criteria pass)
- **Issue:** The `<action>` block's own guidance text (warning not to add an `api.anthropic.com`/`api.openai.com` allow rule) was transcribed nearly verbatim into `squid.conf.tmpl`'s header comment, which then matched the acceptance criterion's own regex (`grep -crE "api\.(anthropic|openai)\.com"` expected 0 hits) — a self-inflicted false positive on a check designed to catch functional inclusion, not commentary.
- **Fix:** Reworded the comment to convey the same Pitfall-3 warning without the literal token pattern ("an LLM provider's API host" instead of the literal domains).
- **Files modified:** `images/tide-egress-proxy/squid.conf.tmpl`
- **Verification:** `grep -rE "api\.(anthropic|openai)\.com" images/tide-egress-proxy/` returns 0 matches; rebuilt and re-ran the full Task 1 acceptance suite.
- **Committed in:** `742dd797` (part of Task 1 commit)

**3. [Rule 2 - Missing Critical] Port was described as "configurable" in the plan but the first draft hardcoded it**
- **Found during:** Task 1 self-review, before commit
- **Issue:** The plan's action block requires "Bind the listener to a single configurable port (default 3128)"; the first draft hardcoded `http_port 3128` in the template with a comment implying it was overridable, which would have been misleading dead documentation.
- **Fix:** Added a second template marker (`TIDE_EGRESS_PROXY_PORT_LINE`) and had `entrypoint.sh` substitute it from `TIDE_EGRESS_PROXY_PORT` (default `3128`) using the same awk marker-replacement mechanism already built for the ACL.
- **Files modified:** `images/tide-egress-proxy/squid.conf.tmpl`, `images/tide-egress-proxy/entrypoint.sh`
- **Verification:** Rendered with default and confirmed `http_port 3128` in output; the mechanism is a direct extension of the already-tested ACL renderer.
- **Committed in:** `742dd797` (part of Task 1 commit)

---

**Total deviations:** 3 auto-fixed (1 blocking, 1 bug, 1 missing-critical)
**Impact on plan:** All three were necessary for the image to build, pass its own acceptance criteria, and honor the plan's explicit "configurable port" requirement. No scope creep — no new files beyond what the plan specified, and `verify-chart-images-published.sh` was confirmed untouched (`git diff --stat` shows zero changes to it).

## Issues Encountered

- Squid's default `/var/run/squid.pid` is not writable by a non-root container user and made the proxy exit 1 on start (`FATAL: failed to open /var/run/squid.pid: (13) Permission denied`) — diagnosed via `docker logs` on a non-`--rm` container per this repo's "read runtime logs before hypothesizing" rule, fixed by redirecting `pid_filename` to the already-writable `/var/cache/squid`. Confirmed resolved: the container now stays `running` and squid logs `Created PID file (/var/cache/squid/squid.pid)`.
- This sandbox's interactive `grep` is shell-aliased to a `ugrep`-backed wrapper that returned a false `0` for one of the plan's literal `$(IMAGE_TAG)` acceptance-criteria greps despite the correct text being present (confirmed via `grep -F` and `command grep`, which both matched). Documenting this here in case it recurs for a future executor in the same sandbox — the underlying file content is correct; verify with `command grep` if the aliased `grep` disagrees with a literal-string `-F` check.

## User Setup Required

None - no external service configuration required. This plan ships the default enforcement backend image only; the chart-level `egress.backend` selector, `allowedHosts` config surface, and companion `NetworkPolicy` are plan 57-09's scope (per this plan's own Backend seam note).

## Next Phase Readiness

- `tide-egress-proxy:test` builds cleanly and is preloaded into the `tide-test` kind cluster by `test-int-kind-prep`, ready for plan 57-11's `egress_policy_test.go` to dispatch it live
- The release matrix publishes `tide-egress-proxy` on every non-rc tag; `verify-chart-images-published.sh` will automatically start enforcing coverage once plan 57-09 adds the corresponding chart image key — no script change needed
- No blockers. Plan 57-09 (chart `egress.backend` selector + NetworkPolicy + `allowedHosts` config) is the next consumer of this image and can proceed independently of any other 57-05 follow-up.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-24*
