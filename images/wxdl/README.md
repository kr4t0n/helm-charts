# wxdl image

[wx_channels_download](https://github.com/ltaoo/wx_channels_download) in server
mode, behind a small gateway of our own that takes a WeChat Channels share link
and streams the video back. Nothing is stored per request: the gateway asks
upstream to resolve the link, then copies the video from WeChat's CDN to the
caller, byte ranges included, so players can seek.

Upstream's HTTP API has no authentication, serves any file the process can read
(`GET /api/file?path=`), fetches any URL (`GET /play?url=`) and can rewrite its
own config. So it listens on `127.0.0.1:2022` inside the container only, and the
gateway on `8080` is the one port to publish.

- **Version:** `VERSION` holds `<upstream release>-<image revision>`, which is
  also the image tag (e.g. `kr4t0n/wxdl:261123-1` for upstream's `v261123`). Bump
  the revision for every change to the image's own files. A merged Dependabot
  base-image bump, or a change to the workflow, rebuilds and republishes the same
  tag, and nodes with `IfNotPresent` keep their cached copy, so the chart pins
  the image by its index digest. A `sha-<commit>` tag is pushed alongside.
- **Upstream binary:** the release tarball for the target arch, checked against
  the release's `checksums.txt`, whose own sha256 is pinned in the `Dockerfile`.
  It is UPX-packed and built by upstream with Go 1.20, so image scanners can't
  read its Go build info and report nothing for it.
- **Base images:** the final stage is `scratch`. The CA bundle comes from the
  Alpine stage and the gateway from the golang stage, both pinned by digest and
  bumped by Dependabot.
- **Platforms:** `linux/amd64` and `linux/arm64`, with no emulation.
- **CI:** `.github/workflows/wxdl-image.yml` builds amd64, runs `smoke.sh` on
  it, then builds both arches. It pushes to Docker Hub only on `main`, with the
  `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` repository secrets. The gateway's
  `go vet` and `go test` run inside the build.
- **Licence:** upstream's `LICENSE` ships at `/app/LICENSE`: MIT with the
  Commons Clause, which allows redistribution but not selling the software.

## API

| Route | |
|---|---|
| `GET /v1/stream?url=<link>[&codec=h264\|h265]` | The video. `HEAD` and `Range` work. `codec=h265` asks for the smaller H.265 file and falls back to H.264 when a post has none. |
| `GET /healthz` | 200 once upstream answers `/api/status`, 503 before. Never needs the token. |

`<link>` must be a share link, `https://weixin.qq.com/sph/<id>`: the only form
upstream resolves without a WeChat page. Errors are plain text: 400 for a bad
link or codec, 401 without the token, and 502 when upstream or the CDN fails,
with upstream's message.

```bash
curl -o video.mp4 'http://127.0.0.1:8080/v1/stream?url=https://weixin.qq.com/sph/<id>'
```

## Settings

| Variable | Default | |
|---|---|---|
| `WXDL_SPH_COOKIE_FILE` | unset | File holding the Yuanbao cookie (`yuanbao.tencent.com`) upstream resolves links with. Without it every link fails. |
| `WXDL_TOKEN_FILE` | unset | File holding a bearer token of at least 16 characters. When set, `/v1/stream` needs `Authorization: Bearer <token>`. |
| `WXDL_LISTEN` | `:8080` | The gateway's address. |
| `WXDL_DATA_DIR` | `/data` | Upstream's config, database and PID file. |
| `WXDL_ALLOWED_HOSTS` | `finder.video.qq.com` | Comma-separated hosts the video may come from, over https only. |
| `WXDL_CACHE_TTL` | `10m` | How long a link's resolved URLs are reused. |
| `WXDL_UPSTREAM_PORT` | `2022` | Upstream's port on `127.0.0.1`. |
| `WXDL_UPSTREAM_BIN` | `/app/wx_video_download` | |

Both secrets are read from files, never from the environment, and must be one
line. A file that is set but missing or empty, or a token that is too short,
stops the container.

## Build and run locally

```bash
docker buildx build --load --build-arg WXDL_VERSION="$(cut -d- -f1 VERSION)" -t wxdl:dev .
docker run --rm -p 127.0.0.1:8080:8080 --read-only --tmpfs /tmp --tmpfs /data:uid=65532,gid=65532 \
  -v "$PWD/sph-cookie:/run/secrets/sph-cookie:ro" -e WXDL_SPH_COOKIE_FILE=/run/secrets/sph-cookie wxdl:dev
sh smoke.sh wxdl:dev "$(cut -d- -f1 VERSION)"
```

Upstream's own server mode still runs from the image:
`--entrypoint /app/wx_video_download` with `server --config <file> --workdir /data`.

## Running notes

- **Keep the service private.** Each new link is resolved through Yuanbao on the
  cookie owner's account, and upstream warns that Yuanbao may restrict accounts
  that resolve links for others. The cache keeps a player's range requests from
  resolving the same link again.
- **Startup:** the gateway is PID 1. It writes upstream's config to
  `/data/config.yaml` (mode 600, holding the cookie), deletes the PID file a
  killed run left behind, and starts upstream. Upstream refuses to start while
  that file names a live process, and in a container its own PID is always the
  same, so without the cleanup one SIGKILL would stop every later start.
- **Shutdown:** SIGTERM goes on to upstream, and the gateway exits when it has
  stopped, killing it after 10 s. If upstream exits on its own, the gateway
  exits 1, so the container restarts.
- **Expired URLs:** the CDN's URLs are signed. When a cached one answers 401 or
  403, the gateway resolves the link once more.
- **Logs:** one line per request, with the link's id, never the CDN's signed URL.
  Upstream logs each link it resolves and that video's token to stdout.
- **Read-only root filesystem** works with writable `/data` and `/tmp`, e.g.
  `emptyDir` volumes. Nothing in `/data` needs to outlive the container.

## Bumping upstream

1. Read the release notes and the diff between the two tags for the parts the
   gateway depends on: the `/api/channels/parse_sph` route and the
   `data.data.feedInfo` fields it reads (`internal/adapter/wxchannels/routes.go`,
   `pkg/scraper/wxchannels/`), the `server --config --workdir` flags and the PID
   file (`cmd/server.go`), and the `api.*` and `cloudflare.sphCookie` keys
   (`internal/config/config.template.yaml`).
2. Set `VERSION` to `<new release>-1`, and the `ADD --checksum` hash to the
   sha256 of the new release's `wx_video_download_v<release>_checksums.txt`.
3. The PR's build runs the smoke test on the new binary.
