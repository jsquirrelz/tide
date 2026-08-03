// Phase 60 MIG-05 (plan 60-08): stdlib-only smoke fixture proving the
// evaluator image's pinned Go toolchain runs `go build ./... && go test
// ./...` to green as uid 1000 — the exact gate-command class that returned
// exit 127 at plan 60-07 before this toolchain layer landed. Never COPY'd
// into the shipped image (see Dockerfile's per-file COPY discipline); this
// tree only exists for the docker-build-time and CI verify step.
module tide-langgraph-verifier-go-toolchain-smoke

go 1.26.0
