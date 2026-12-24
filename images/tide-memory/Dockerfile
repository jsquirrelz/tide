# syntax=docker/dockerfile:1
# Build the independent project-memory service (docs/mcp-memory-design.md M2).
# Invoked from REPO ROOT:
#   docker build -t tide-memory:local -f images/tide-memory/Dockerfile .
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

# Copy only what the binary needs.
COPY cmd/tide-memory/ cmd/tide-memory/
COPY internal/memory/ internal/memory/

# Static binary: no CGO, stripped symbols for a smaller image.
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build \
      -ldflags="-s -w" \
      -o /out/tide-memory \
      ./cmd/tide-memory

# Stage 2: minimal runtime image. distroless/static:nonroot enforces USER
# 1000 cleanly across OCI runtimes; the store PVC is mounted read-write.
FROM gcr.io/distroless/static:nonroot@sha256:963fa6c544fe5ce420f1f54fb88b6fb01479f054c8056d0f74cc2c6000df5240

COPY --from=builder /out/tide-memory /usr/local/bin/tide-memory

USER 1000

ENTRYPOINT ["/usr/local/bin/tide-memory"]
