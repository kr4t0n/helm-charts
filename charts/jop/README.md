# jop

JOP, a personal transfer queue: a browser extension sends it a magnet and the
page's metadata, JOP imports the magnet into 115, hands the resolved download
URL to aria2, and files the finished media into a library with Javalin-style
NFO and artwork. Packaged from the [`kr4t0n/jop`](https://hub.docker.com/r/kr4t0n/jop)
image and built on the shared [`common`](../common) library chart.

## Install

JOP refuses to start without an access token of 24 or more characters, and the
chart refuses to render without one, so create it first:

```bash
kubectl create namespace jop
kubectl -n jop create secret generic jop --from-literal=JOP_TOKEN="$(openssl rand -hex 32)"
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install jop kr4t0n/jop -n jop \
  --set existingSecret.enabled=true --set existingSecret.name=jop
```

Then open the dashboard and sign in with the token:

```bash
kubectl -n jop get secret jop -o jsonpath='{.data.JOP_TOKEN}' | base64 -d; echo
kubectl -n jop port-forward svc/jop 4310:4310
# http://127.0.0.1:4310
```

The extension needs the same address and token. From another machine, expose
JOP through `ingress` with TLS.

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `kr4t0n/jop` |
| `image.tag` | Tag (empty ⇒ chart `appVersion`) | `""` |
| `existingSecret.{enabled,name}` | Load env vars (`JOP_TOKEN`, 115/aria2/Plex credentials) from a Secret | disabled, required |
| `service.port` | Dashboard + API port (sets `JOP_PORT`) | `4310` |
| `persistence.size` | Data volume (`/app/data`: SQLite + `.env.connections`) size | `1Gi` |
| `persistence.storageClass` | StorageClass (empty ⇒ cluster default; not NFS) | `""` |
| `persistence.volumes.media` | The aria2 download volume, for library organization | unset |
| `extraEnvs` | Connection defaults and paths (see below), `TZ`, proxy | `[]` |
| `podSecurityContext` | uid/gid JOP runs and writes as | `1000:100`, `fsGroup: 100` |
| `extraInitContainers` | e.g. own the data volume when `fsGroup` is off | `[]` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Notes

- **One replica, `Recreate`.** JOP keeps its queue in SQLite and runs one
  process per database. The chart refuses `replicaCount` above 1, and the old
  pod stops before the new one starts.
- **Data volume.** `/app/data` holds the database with its WAL files and
  `.env.connections`, where the dashboard saves connection settings and 115's
  rotated tokens. Back them up together. Keep it on block storage: SQLite's
  file locking is unreliable on NFS.
- **Connections.** 115, aria2 and Plex can be set from the environment
  (`extraEnvs`, or the Secret for tokens and the RPC secret) or in the
  dashboard's *Connections*. Values saved in the dashboard override the
  environment from the next restart.
- **Endpoints.** Point JOP at aria2 and Plex through their Services, e.g.
  `http://aria2.downloader.svc:8080/jsonrpc`. JOP accepts plain HTTP only to
  cluster, private-network and loopback addresses, and HTTPS anywhere. It
  exits at startup on plain HTTP to any other host, set in `extraEnvs` or the
  Secret. The RPC secret and the Plex token then cross the pod network
  unencrypted, unless the network plugin encrypts it.
- **Same egress as aria2.** 115 may bind a download URL to the address that
  resolved it, and aria2 is the one that downloads it. Schedule JOP
  (`nodeSelector` / `affinity`) where its outbound address matches aria2's.
- **Proxy.** JOP also looks titles up on JavDB. If that's unreachable from the
  cluster, set `NODE_USE_ENV_PROXY=1` and `HTTPS_PROXY` in `extraEnvs`
  (Node's `fetch` ignores `HTTPS_PROXY` without the first), and keep 115 direct
  with `NO_PROXY=.115.com,...`.
- **Probes.** JOP has no health endpoint, so all three probes request `/`,
  which serves the dashboard without the token.

## Library organization

JOP moves completed downloads into `<library>/<catalog>/` with an NFO and
artwork. It needs the aria2 download directory mounted writable, and two paths
for the same directory: `ARIA2_DOWNLOAD_DIR` as aria2 sees it, and
`JOP_MEDIA_ROOT` as JOP sees it. Mount the volume at the same path aria2 uses
and the two match. `JOP_OUTPUTS_DIR` sets the library, by default
`JOP_MEDIA_ROOT/outputs`.

JOP runs as `1000:100`, so it can move what an aria2 running as
`PUID 1000` / `PGID 100` downloads. For a different owner, change
`runAsUser` / `runAsGroup` to match.

`fsGroup` applies to every volume in the pod, and CSI drivers with
fsGroupPolicy `File` (csi-driver-nfs, for one) regroup a whole shared volume on
first mount. So with a shared NFS volume, turn `fsGroup` off and have an init
container hand the fresh data volume to JOP's user instead:

```yaml
existingSecret:
  enabled: true
  name: jop
persistence:
  volumes:
    media:
      existingClaim: library   # the claim aria2 downloads to, in this namespace
      mountPath: /library
extraEnvs:
  - { name: ARIA2_RPC_URL, value: "http://aria2.downloader.svc:8080/jsonrpc" }
  - { name: ARIA2_DOWNLOAD_DIR, value: /library/downloads }
  - { name: JOP_MEDIA_ROOT, value: /library/downloads }
  - { name: JOP_OUTPUTS_DIR, value: /library/outputs }
podSecurityContext:
  fsGroup: null
  fsGroupChangePolicy: null
extraInitContainers:
  - name: data-owner
    image: kr4t0n/jop:0.0.3
    command: [chown, "1000:100", /app/data]
    securityContext:
      runAsUser: 0
      runAsNonRoot: false
      allowPrivilegeEscalation: false
      readOnlyRootFilesystem: true
      capabilities:
        drop: [ALL]
        add: [CHOWN]
    volumeMounts:
      - { name: data-volume, mountPath: /app/data }
```

The claim has to live in JOP's namespace: install JOP next to aria2, or bind a
second claim to the same share there. Set `ARIA2_RPC_SECRET` in the Secret.
