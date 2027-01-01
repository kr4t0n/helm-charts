# derper image

Tailscale's DERP relay server (`tailscale.com/cmd/derper`), built from source.
Tailscale publishes no official derper image or chart, so this image is built
here at a pinned Tailscale version.

- **Version:** `VERSION` holds the Tailscale release to build, and is also the
  image tag (`kr4t0n/derper:<version>`). A `sha-<commit>` tag is pushed alongside
  it.
- **Module override (`go.mod` / `go.sum`):** `go install pkg@version` cannot
  raise a transitive dependency, so the image builds from a small Go module in
  this directory that requires `tailscale.com` and pins
  `github.com/coder/websocket` to `v1.8.17` (fixing
  [GHSA-33vc-2298-wqj8](https://github.com/coder/websocket/security/advisories/GHSA-33vc-2298-wqj8),
  which affects `< 1.8.16`; Tailscale `v1.104.2` requires `v1.8.15`). The
  `Dockerfile` verifies that `go.mod`'s `tailscale.com` version matches
  `VERSION` and fails the build if they diverge, so bumping `VERSION` requires
  updating `go.mod` and `go.sum` together. **When to drop it:** once a Tailscale
  release requires `github.com/coder/websocket` `v1.8.16` or later, delete
  `go.mod` and `go.sum` and return the `Dockerfile` to
  `go install tailscale.com/cmd/derper@v${TAILSCALE_VERSION}`.
- **Base images:** pinned by digest. The binary is static (`CGO_ENABLED=0`) and
  runs as uid/gid 65532 (distroless `nonroot`). The user is numeric so that
  Kubernetes `runAsNonRoot` can verify it.
- **Platforms:** `linux/amd64` and `linux/arm64`, cross-compiled without emulation.
- **CI:** `.github/workflows/derper-image.yml` builds on pull requests and pushes
  to Docker Hub on `main`. It needs the `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`
  repository secrets.

## Build locally

```bash
docker buildx build --build-arg TAILSCALE_VERSION="$(cat VERSION)" -t derper:dev .
docker run --rm derper:dev -h
```

## Running notes

- As a non-root user, derper needs `-c <path>` pointing at a writable file for its
  node key. It creates the file on first start.
- `--verify-clients` asks the local `tailscaled` over its socket; mount the host's
  `/var/run/tailscale/tailscaled.sock`.
- With `-certmode manual`, derper reads `<hostname>.crt` and `<hostname>.key` from
  `-certdir` **once, at startup**. A renewed certificate takes effect only after a
  restart.
