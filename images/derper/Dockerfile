# syntax=docker/dockerfile:1

# Cross-compile on the build platform: derper is pure Go, so no emulation is needed.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.24@sha256:b06f2e2c1335c73a9a528db388690cf5190e2d93d1352bfe962ddd2cfc21b968 AS build

ARG TAILSCALE_VERSION
ARG TARGETOS
ARG TARGETARCH

ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=auto

RUN test -n "${TAILSCALE_VERSION}" || { echo "TAILSCALE_VERSION build arg is required" >&2; exit 1; }
# Cross-compiled installs land in $GOPATH/bin/<os>_<arch>/ instead of $GOPATH/bin/.
RUN GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
      go install -trimpath -ldflags="-s -w" "tailscale.com/cmd/derper@v${TAILSCALE_VERSION}" \
 && install -D "$(find /go/bin -type f -name derper)" /out/derper

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG TAILSCALE_VERSION
LABEL org.opencontainers.image.title="derper" \
      org.opencontainers.image.description="Tailscale DERP relay server, built from tailscale.com/cmd/derper" \
      org.opencontainers.image.version="${TAILSCALE_VERSION}" \
      org.opencontainers.image.source="https://github.com/kr4t0n/helm-charts"

COPY --from=build /out/derper /usr/local/bin/derper

USER 65532:65532
ENTRYPOINT ["/usr/local/bin/derper"]
