# syntax=docker/dockerfile:1
# Build the separate MCP policy service; the gateway is independently operated.
# Invoked from REPO ROOT:
#   docker build -t ghcr.io/jsquirrelz/tide-mcp-policy:v0.1.0-dev \
#                -f images/mcp-policy/Dockerfile .
#
# Stage 1: compile a static Linux binary.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:a6a091eac01ceac4b97496fe2957a49b6cdd83365337d5f46f6f73710424e805 AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /workspace

# Cache the dependency layer before copying source.
COPY go.mod go.sum ./
# One download at a time fills the shared module cache; concurrent builds wait for it.
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked go mod download

# Copy only what the binary needs (see .dockerignore for exclusions).
COPY cmd/mcp-policy/ cmd/mcp-policy/
COPY internal/mcp/ internal/mcp/
COPY api/ api/
COPY pkg/dispatch/ pkg/dispatch/

# Static binary: no CGO, stripped symbols for a smaller image.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build \
      -ldflags="-s -w" \
      -o /out/mcp-policy \
      ./cmd/mcp-policy

# Stage 2: minimal runtime image.
# distroless/static:nonroot ships /etc/passwd so the container runtime
# enforces USER 1000 cleanly across all OCI runtimes (D-G3).
FROM gcr.io/distroless/static:nonroot@sha256:963fa6c544fe5ce420f1f54fb88b6fb01479f054c8056d0f74cc2c6000df5240

COPY --from=builder /out/mcp-policy /usr/local/bin/mcp-policy

# Run as non-root UID 1000 — matches D-G3 requirement (T-02-05-07).
USER 1000

ENTRYPOINT ["/usr/local/bin/mcp-policy"]
