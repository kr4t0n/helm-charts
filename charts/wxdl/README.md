# wxdl

Streams the video behind a WeChat Channels share link
(`https://weixin.qq.com/sph/<id>`). Packaged from the
[`kr4t0n/wxdl`](../../images/wxdl) image built in this repo and built on the
shared [`common`](../common) library chart.

The image runs [wx_channels_download](https://github.com/ltaoo/wx_channels_download)
release [`v261123`](https://github.com/ltaoo/wx_channels_download/releases/tag/v261123)
in server mode, behind a gateway of our own. The gateway asks upstream to
resolve the link through Yuanbao, then streams the video from WeChat's CDN to
the caller, byte ranges included. Nothing is stored per request, and upstream's
own API, which has no authentication, listens only on `127.0.0.1` inside the
pod. [`images/wxdl/README.md`](../../images/wxdl/README.md) describes the
gateway, its API and its settings.

**Licence:** upstream is MIT with the Commons Clause, which allows
redistribution but not selling the software. The image ships it at
`/app/LICENSE`.

## Install

Upstream resolves links with your Yuanbao web cookie: log in at
https://yuanbao.tencent.com/ and copy the cookie (upstream's
[`docs/cli/deploy.md`](https://github.com/ltaoo/wx_channels_download/blob/v261123/docs/cli/deploy.md)).
Save it on one line in a file, put it in a Secret, and name the Secret in
`sphCookie.existingSecret`. The chart refuses to render without it.

```bash
kubectl create namespace wxdl
kubectl -n wxdl create secret generic wxdl-sph-cookie --from-file=cookie=./sph-cookie.txt
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install wxdl kr4t0n/wxdl -n wxdl --set sphCookie.existingSecret=wxdl-sph-cookie
```

`--from-file` keeps the cookie off the command line and out of shell history.

## Use

From inside the cluster:

```bash
curl -o video.mp4 'http://wxdl.wxdl.svc:8080/v1/stream?url=https://weixin.qq.com/sph/<id>'
```

Or through a port-forward:

```bash
kubectl -n wxdl port-forward svc/wxdl 8080:8080
curl -o video.mp4 'http://127.0.0.1:8080/v1/stream?url=https://weixin.qq.com/sph/<id>'
```

Add `&codec=h265` for the smaller H.265 file, which falls back to H.264 when
a post has none. `HEAD` and `Range` work, so players can seek.

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `kr4t0n/wxdl` |
| `image.tag` | Image tag and index digest (amd64 and arm64) | `261123-1`, by digest |
| `service.type` | Service type. Anything but `ClusterIP` needs the token | `ClusterIP` |
| `service.port` | The gateway's port | `8080` |
| `sphCookie.existingSecret` | Secret holding the Yuanbao web cookie | **required** |
| `sphCookie.key` | Its key | `cookie` |
| `token.existingSecret` | Secret holding a bearer token for `/v1/stream` | `""` (no token) |
| `token.key` | Its key | `token` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls). Needs the token | disabled |
| `dataVolume.sizeLimit` | `/data`, in memory | `16Mi` |
| `tmpVolume.sizeLimit` | `/tmp` | `16Mi` |
| `resources` | Requests and limits | `10m` CPU and `96Mi` requested, `256Mi` limit |
| `extraEnvs` | Extra env vars (`WXDL_CACHE_TTL`, `WXDL_ALLOWED_HOSTS`, `TZ`) | `[]` |
| `automountServiceAccountToken` | Mount the ServiceAccount's API token | `false` |

See [`values.yaml`](./values.yaml) for the full list.

## Who can call it

With no token, any pod that reaches the Service can make the gateway resolve
links on your Yuanbao account, and nothing limits how many. Upstream warns
that Yuanbao may restrict accounts that resolve links for others. The gateway
caches each link's video URLs for 10 minutes, so a player's seeks don't resolve
it again, but every new link is a new lookup.

- **The token is the control.** Put a token of at least 16 characters in a
  Secret and name it in `token.existingSecret`. `/v1/stream` then needs
  `Authorization: Bearer <token>`. `/healthz` never does, so the probes keep
  working.

  ```bash
  kubectl -n wxdl create secret generic wxdl-token --from-literal=token="$(openssl rand -hex 24)"
  helm upgrade wxdl kr4t0n/wxdl -n wxdl --reuse-values --set token.existingSecret=wxdl-token
  ```

- **Exposure needs the token.** The chart refuses to render an ingress, a
  `NodePort` or `LoadBalancer` Service, or `service.hostPort: true` without
  it. It doesn't check `extraPorts`, so an entry there with a `hostPort`
  renders without the token: set the token before adding one.
- **A NetworkPolicy is not part of the chart.** It restricts callers only on a
  CNI that enforces NetworkPolicy, and flannel, for one, doesn't. Where yours
  does, a policy admitting only the callers' pods on the gateway's port is a
  good addition next to the release.

## Notes

- **Never `hostNetwork`.** Upstream's API on `127.0.0.1` has no
  authentication: it serves any file the process can read, fetches any URL and
  can rewrite its own config. On the node's network every process and
  `hostNetwork` pod on that node could reach it. The chart refuses
  `hostNetwork: true`, and `command` or `args`, which would replace the
  gateway.
- **No API token in the pod.** The chart sets
  `automountServiceAccountToken: false` (from `common` 0.6.3), so the files
  upstream's API can serve hold no Kubernetes credential. Neither the gateway
  nor upstream calls the Kubernetes API.
- **A new cookie needs a pod restart.** The gateway writes the cookie into
  upstream's config once, at start. The Yuanbao cookie lasts about a month
  (upstream's docs). After updating the Secret, run
  `kubectl -n wxdl rollout restart deploy/wxdl`.
- **The cookie stays off the node's disk.** `/data`, where the gateway writes
  upstream's config with the cookie (mode 600), is a memory-backed `emptyDir`
  (tmpfs, which reaches disk only on a node with swap) and counts against the
  memory limit. It held 0.93 MiB in testing. Both
  Secrets are mounted read-only with mode 0440, readable through `fsGroup`.
- **Logs:** the gateway logs one line per request with the link's id, never the
  CDN's signed URL. Upstream logs each link it resolves and that video's token.
- **Resources** were measured on the published image (amd64): 76 MiB at idle
  (upstream 69 MiB, gateway 7 MiB) and 84 MiB at peak after 200 lookups.
  While streaming 640 MiB, the gateway stayed under 11 MiB, and it used about
  1.5 CPU seconds per GiB on loopback, TLS included.
- **Nothing to keep.** The chart has no volume claim. The gateway rewrites
  upstream's config at every start, upstream's database holds nothing the
  gateway needs, and `/data` goes with the pod.
- **The image is pinned by digest.** A base-image bump or a workflow change
  republishes the same `kr4t0n/wxdl` tag, and nodes with `IfNotPresent` keep
  their cached copy. So a new build reaches the cluster only through a chart
  release that moves the digest.
