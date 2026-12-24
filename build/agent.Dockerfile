# syntax=docker/dockerfile:1

# Image of nanaki-agent, which reports a cluster's instances to the Portal.
# Build it from the repository root with "make docker-agent".

# Compiles for other processors on its own one, which is much faster than emulating them.
FROM --platform=$BUILDPLATFORM golang:1.27.5 AS build
WORKDIR /src

# Dependencies change less often than code, so they get their own layer.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
# Given by Docker for each platform.
ARG TARGETOS TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w \
      -X github.com/jkratz55/nanaki/internal/buildinfo.version=${VERSION} \
      -X github.com/jkratz55/nanaki/internal/buildinfo.commit=${COMMIT} \
      -X github.com/jkratz55/nanaki/internal/buildinfo.date=${DATE}" \
    -o /out/nanaki-agent ./cmd/agent

# No shell and no package manager; runs as uid 65532 (SPEC §17.9).
FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/nanaki-agent /nanaki-agent
ENTRYPOINT ["/nanaki-agent"]
