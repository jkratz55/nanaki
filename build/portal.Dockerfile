# syntax=docker/dockerfile:1

# Image of nanaki-portal, which serves the web UI, the REST API and the agent hub.
# Build it from the repository root with "make docker-portal".
#
# The web UI does not exist yet. The package that adds it (WP-60) also adds a
# Node stage here and builds with "-tags embedweb" (SPEC §13.15).

FROM golang:1.27.5 AS build
WORKDIR /src

# Dependencies change less often than code, so they get their own layer.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w \
      -X github.com/jkratz55/nanaki/internal/buildinfo.version=${VERSION} \
      -X github.com/jkratz55/nanaki/internal/buildinfo.commit=${COMMIT} \
      -X github.com/jkratz55/nanaki/internal/buildinfo.date=${DATE}" \
    -o /out/nanaki-portal ./cmd/portal

# No shell and no package manager; runs as uid 65532 (SPEC §17.9).
FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/nanaki-portal /nanaki-portal
ENTRYPOINT ["/nanaki-portal"]
