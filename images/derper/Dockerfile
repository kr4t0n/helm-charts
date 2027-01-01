# syntax=docker/dockerfile:1

# Cross-compile on the build platform: derper is pure Go, so no emulation is needed.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS build

ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=auto

WORKDIR /src

# Build from this module, not `go install pkg@version`: go install cannot raise a
# transitive dependency, and go.mod pins coder/websocket past the version Tailscale
# selects, to carry a fix Tailscale has not yet released (see README.md).
COPY go.mod go.sum ./
RUN go mod download

ARG TAILSCALE_VERSION
# One source for the Tailscale version: VERSION feeds the image tag, go.mod feeds the
# binary. Fail the build if they diverge, so a VERSION bump that forgets go.mod can't ship.
RUN set -eu; \
    test -n "${TAILSCALE_VERSION}" || { echo "TAILSCALE_VERSION build arg is required" >&2; exit 1; }; \
    pinned="$(go list -m -f '{{.Version}}' tailscale.com)"; \
    if [ "${pinned}" != "v${TAILSCALE_VERSION}" ]; then \
      echo "go.mod pins tailscale.com ${pinned}, but VERSION is v${TAILSCALE_VERSION}" >&2; \
      exit 1; \
    fi

ARG TARGETOS
ARG TARGETARCH
RUN GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
      go build -trimpath -ldflags="-s -w" -o /out/derper tailscale.com/cmd/derper

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG TAILSCALE_VERSION
LABEL org.opencontainers.image.title="derper" \
      org.opencontainers.image.description="Tailscale DERP relay server, built from tailscale.com/cmd/derper" \
      org.opencontainers.image.version="${TAILSCALE_VERSION}" \
      org.opencontainers.image.source="https://github.com/kr4t0n/helm-charts"

COPY --from=build /out/derper /usr/local/bin/derper

USER 65532:65532
ENTRYPOINT ["/usr/local/bin/derper"]
