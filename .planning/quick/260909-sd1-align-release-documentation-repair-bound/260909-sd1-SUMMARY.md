---
id: 260909-sd1
status: complete
date: 2026-09-10
---

# Release baseline verified

Current operator docs now describe source version 0.0.11 and the shared Anthropic/OpenAI runtime, correct credentials and release commands, and explicitly identify obsolete acceptance fixtures. Publication was not checked or performed.

Boundary-push Test 9 now reconciles while polling. The initial full unit run exposed a second fixture race: verifier dispatch observed Running because direct API writes had not reached the manager cache. The shared completion helper now waits for both cached resource versions before returning, preserving the immediate transition assertions.

CI's existing job names and all unique gates remain. Module tidiness and lint-config moved into ci.yaml; duplicate Tests/Lint workflows were removed. Required-check migration is documented; remote settings were not changed.

## Verification

- Boundary test: three isolated baseline runs passed (no fresh reproduction), then five runs with the fix passed.
- Verifier-dispatch suite: all five specs passed in each of three runs after the observed full-suite failure (seed 1789000355) was fixed.
- `make lint-fix`, `make lint`: zero issues. Module tidy and lint-config checks passed.
- `make test`: passed; controller package 72.850 seconds.
- `make test-int-fast`: passed; 58/58 integration specs plus the heavy controller tier (58.009 seconds).
- Version, nine-image release coverage, runtime pins, docs index, Helm lint and render assertions passed.
- ci.yaml passed actionlint 1.7.7 and a gate inventory check. `git diff --check` passed.
- Python runtime tests had passed before these Go/docs/workflow changes (438 tests); no Python source changed in this task.

No release publish, remote CI settings change, cloud action, or billable model call occurred. No private deployment identifiers were copied into the repository. The unrelated untracked browser artifacts were preserved.

## Follow-up

See `docs/development-findings.md` for observed defects and unproven hypotheses. Next: named endpoint configuration, credential-proxy fail-closed routing and upstream egress, local protocol checks, then live conformance and quality/cost/capacity comparisons before enabling new production endpoints.

Commits: documentation `48ff1142`; test fixtures `65dbc2f0`; CI `9a99d1be`.
