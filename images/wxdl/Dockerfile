# syntax=docker/dockerfile:1

# The release ships a static binary per arch, so fetching and checking it needs no emulation.
FROM --platform=$BUILDPLATFORM alpine:3.24.4@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS fetch

ARG WXDL_VERSION
ARG TARGETARCH

RUN test -n "${WXDL_VERSION}" || { echo "WXDL_VERSION build arg is required" >&2; exit 1; }

# Pinning the release's checksums file pins every asset it lists, so an asset
# replaced on the release fails the build. Update the hash with WXDL_VERSION.
ADD --checksum=sha256:527f1aa8b409121a64873a2cdb36766dc34945505f946ef72571b5169dbe00df \
    https://github.com/ltaoo/wx_channels_download/releases/download/v${WXDL_VERSION}/wx_video_download_v${WXDL_VERSION}_checksums.txt /tmp/checksums.txt

WORKDIR /tmp
RUN case "${TARGETARCH}" in \
      amd64) arch=x86_64 ;; \
      arm64) arch=arm64 ;; \
      *) echo "unsupported TARGETARCH ${TARGETARCH}" >&2; exit 1 ;; \
    esac \
 && asset="wx_video_download_v${WXDL_VERSION}_linux_${arch}.tar.gz" \
 && wget -q -O "${asset}" "https://github.com/ltaoo/wx_channels_download/releases/download/v${WXDL_VERSION}/${asset}" \
 && grep -E "^[0-9a-f]{64}  ${asset}\$" checksums.txt > asset.sha256 \
 && test "$(wc -l < asset.sha256)" -eq 1 \
 && sha256sum -c asset.sha256 \
 && mkdir -p /out/app /out/rootfs/data /out/rootfs/tmp \
 && tar -xzf "${asset}" -C /out/app wx_video_download LICENSE \
 && chown -R 0:0 /out/app \
 && chmod 0755 /out/app/wx_video_download \
 && chmod 0644 /out/app/LICENSE \
 && chmod 0700 /out/rootfs/data \
 && chmod 1777 /out/rootfs/tmp

# The gateway is pure Go: test it, then cross-compile it, on the build platform.
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS gateway

ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=local \
    GOFLAGS=-trimpath

WORKDIR /src
COPY gateway/ ./
RUN go vet ./... && go test ./...
# Declared after the tests, so both platforms share one test run.
ARG TARGETOS
ARG TARGETARCH
RUN GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -ldflags="-s -w" -o /out/wxdl-gateway .

FROM scratch

ARG WXDL_VERSION
LABEL org.opencontainers.image.title="wxdl" \
      org.opencontainers.image.description="wx_channels_download in server mode, behind a gateway that streams the video of a WeChat Channels share link" \
      org.opencontainers.image.version="${WXDL_VERSION}" \
      org.opencontainers.image.source="https://github.com/kr4t0n/helm-charts"

COPY --from=fetch /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=fetch /out/app/ /app/
COPY --from=fetch --chown=65532:65532 /out/rootfs/ /
COPY --from=gateway /out/wxdl-gateway /app/wxdl-gateway

ENV HOME=/data
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/wxdl-gateway"]
