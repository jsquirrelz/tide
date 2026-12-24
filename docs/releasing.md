# Release checklist

The current source version is **0.0.11**. Git tags have a `v` prefix; chart
versions and image tags do not. Historical `v1.0.x` milestones predate the
version-number restart and should not be renamed or treated as pending releases.
A version in source does not prove that its images or OCI charts are published.

## Before tagging

1. Run `make test`, `make test-int-fast`, and `make lint`. Run `make test-int`
   against a dedicated Kind cluster. Check the command exit status as well as
   the Ginkgo summary: plain Go tests in the same package can still fail.
2. Run `make verify-version-consistency verify-chart-images-published` and
   `go mod tidy`; confirm `git diff --exit-code -- go.mod go.sum` passes.
3. Run `make helm` and confirm `git diff --exit-code -- charts/` passes.
   Run `helm lint charts/tide` and `helm lint charts/tide-crds`.
4. Run `make test-langgraph-verifier verify-langgraph-schema` and the image's
   read-only behavioral check (`make docker-build-langgraph-verifier test-verifier-readonly`).
5. Check both pricing sources using `hack/check-pricing-drift.sh` and
   `hack/check-pricing-drift-openai.sh`. Resolve drift in
   `internal/pricing/pricing.go`, regenerate its Go golden, and update the
   Python pricing table in the same change. Exit 2 means fetch/parse failure,
   not a successful price check. See `internal/pricing/testdata/README.md`.
6. Run `make release-snapshot` for the five platform CLI binaries. Component
   images are built separately by the seven-entry `build-images` matrix in
   `.github/workflows/release.yaml`; GoReleaser does not build those images.

## Release candidates and publication

The release workflow requires a successful matching release-candidate dry run
before publishing a full release. Use the RC flow documented in
[the install guide](INSTALL.md#maintainer-image-publish-pipeline) and
`.github/workflows/dry-run.yaml`; check its actual result before creating the
full release tag. Tagging and pushing a release is a separate publication action.

The full release pipeline verifies chart reproducibility, builds and publishes
seven component images, publishes CLI archives and checksums, and publishes both
OCI charts. Verify anonymous pulls for the exact version before advertising it
as available. Keep executable examples aligned with the chart `appVersion`.

## CI ownership and required checks

`.github/workflows/ci.yaml` owns main-push/pull-request validation: module
tidiness, linter configuration, lint and architecture checks, dashboard embed
freshness, unit tests, the nine TEST-02 groups (Layer A envtest, Stage Git protocols,
native Git worktree/reference and financial protocols, Stage lifecycle, outcome
admission/activation, outcome completion/settlement/deletion, Task controller
protocols, and the complete controller API suite), chart reproducibility, and the Python
runtime/image/read-only checks. Nightly Kind and intentional live-cost workflows
remain separate. Superseded runs on the same branch or PR are cancelled.

The duplicate `Tests` and `Lint` workflows have been removed. Their unique
`go mod tidy` and `make lint-config` gates moved into `ci.yaml`; its existing
job display names are preserved. Before merging, repository administrators must
replace any required `Tests / Run on Ubuntu` or `Lint / Run on Ubuntu` contexts
with the corresponding surviving `ci` checks. No remote branch-protection
settings are changed by this source update.

Include the nine `Layer A / …` matrix contexts alongside the unit check in
required checks. Moving integration work to independent runners does not update
remote branch-protection settings.
