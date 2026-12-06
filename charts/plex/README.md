# plex

[Plex Media Server](https://plex.tv) — organizes and streams your personal
media library. Built on the shared [`common`](../common) library chart.

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install plex kr4t0n/plex -n media --create-namespace
```

Then open the web UI:

```bash
kubectl -n media port-forward svc/plex 32400:32400
# http://127.0.0.1:32400/web
```

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `plexinc/pms-docker` |
| `image.tag` | Tag (empty ⇒ chart `appVersion`) | `""` |
| `service.port` | Web UI / API port | `32400` |
| `service.hostPort` | Also bind the web UI port on the node | `true` |
| `strategy` | Deployment update strategy, verbatim | `type: Recreate` |
| `extraPorts` | Discovery / DLNA / Companion container ports | see `values.yaml` |
| `persistence.size` | Config volume (`/config`) size | `8Gi` |
| `persistence.storageClass` | StorageClass (empty ⇒ cluster default) | `""` |
| `extraEnvs` | Extra env vars (e.g. `TZ`, `ADVERTISE_IP`) | `[]` |
| `existingSecret.*` | Load all keys of a secret as env (e.g. `PLEX_CLAIM`) | disabled |
| `extraVolumes` / `extraVolumeMounts` | Mount your media library | `[]` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |
| `metrics.enabled` | Run the `plex-exporter` sidecar and add its port to the Service | `false` |
| `metrics.image.repository` / `tag` / `pullPolicy` | Exporter image (pinned separately from `appVersion`) | `docker.io/kr4t0n/plex-exporter` / `"0.1.1"` / `IfNotPresent` |
| `metrics.port` | Exporter listen, container and Service port (named `metrics`) | `10065` |
| `metrics.refreshInterval` | `PLEX_REFRESH_INTERVAL` (positive Go duration; match scrape interval, at most `60s` for `plex_sent_bytes_total`) | `60s` |
| `metrics.token.existingSecret` / `existingSecretKey` | Separate Secret holding the server's `X-Plex-Token` (required when enabled) | `""` / `PLEX_TOKEN` |
| `metrics.resources` | Sidecar resource requests and limits | `5m` / `16Mi` req, `64Mi` limit |
| `metrics.securityContext` | Sidecar container securityContext (distroless nonroot `65532:65532`) | see `values.yaml` |
| `metrics.serviceMonitor.*` | Prometheus Operator `ServiceMonitor` (`enabled`, `additionalLabels`, `interval`, `scrapeTimeout`) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Notes

- **Persistence** mounts one PVC named `<release>` at `/config`.
- **Claiming the server**: put `PLEX_CLAIM` in a Secret and reference it via
  `existingSecret`, rather than placing the token in values.
- **Media libraries** are not managed by this chart — mount them yourself with
  `extraVolumes` / `extraVolumeMounts` (NFS, hostPath, an existing PVC, …).
- **`hostPort`** is on by default because Plex's client discovery and
  direct-play expect to reach the server on the node address. It restricts the
  pod to one pod per node; set `service.hostPort: false` if you front Plex with
  an Ingress or LoadBalancer instead.
- **Discovery ports** (GDM, Bonjour, DLNA) are declared on the pod only and are
  *not* published through the Service — matching the pre-library chart. Add
  matching `service.extraPorts` entries if you need them routed.
- **`strategy`** defaults to `Recreate`: the old pod holds the hostPort and the
  ReadWriteOnce config volume, so a rolling update's replacement can never
  start. Expect a short outage on every upgrade. See
  [`common`](../common#update-strategy) for the trade-off.

## Metrics

Setting `metrics.enabled: true` adds a `plex-exporter` sidecar container
([`kr4t0n/plex-exporter`](https://github.com/kr4t0n/narthex/blob/main/cmd/plex-exporter/README.md))
to the Plex pod and adds a `metrics` TCP port (default `10065`) to the
release's Service. It gets no `hostPort`, and the Ingress keeps routing only
the primary `http` port.

- **Pod loopback.** The sidecar leaves `PLEX_URL` at the exporter's default
  (`http://127.0.0.1:32400`) and sets no TLS options: it queries Plex over the
  pod's shared loopback, so the token never leaves the pod. Only `PLEX_TOKEN`,
  `PLEX_REFRESH_INTERVAL` and `PLEX_EXPORTER_LISTEN_ADDRESS` are set.
- **One Secret per server.** Each Plex server has its own `accessToken`,
  obtained with the PIN flow documented in
  [Getting a token](https://github.com/kr4t0n/narthex/blob/main/cmd/plex-exporter/README.md#getting-a-token).
  Store each server's token in a Secret of its own and name it in
  `metrics.token.existingSecret` (key `PLEX_TOKEN` by default). Never put it in
  the top-level `existingSecret`: that Secret is loaded into the Plex
  container's environment via `envFrom`, and the chart refuses to render when
  both point to the same Secret.
- **Not-ready risk and probes.** In Kubernetes a pod's `ContainersReady`
  condition requires every container to be ready, so a sidecar that fails to
  start (missing Secret or key, or invalid config exiting 2) removes the whole
  pod — Plex included — from its Service and Ingress (the `hostPort` still
  answers). To limit that risk:
  - the chart fails at render time when `metrics.enabled` is set without
    `metrics.token.existingSecret` (or with an invalid `metrics.refreshInterval`,
    port conflict, or `existingSecret` reuse);
  - the sidecar has a `livenessProbe` on `/healthz` (which never calls Plex)
    and **no `readinessProbe`**;
  - the exporter never exits when Plex is unreachable or rejects a call
    (reporting `plex_up 0` on a failed refresh, or leaving
    `plex_sent_bytes_total` out while keeping `plex_up 1` when only the
    bandwidth statistics call fails).
- **Refresh interval.** Match `metrics.refreshInterval`
  (`PLEX_REFRESH_INTERVAL`) to `metrics.serviceMonitor.interval` (the scrape
  interval), and keep both at `60s` or less (the default). Plex's bandwidth
  statistics hold about the last two minutes of per-second rows, so when
  successful refreshes are more than about two minutes apart, the seconds
  between them have left Plex's answer and are never counted in
  `plex_sent_bytes_total`.
- **ServiceMonitor.** Setting `metrics.serviceMonitor.enabled: true` alongside
  `metrics.enabled: true` renders a `monitoring.coreos.com/v1` `ServiceMonitor`
  selecting the release's Service on port `metrics` (`/metrics`). Prometheus
  sets `job` to the Service name (the release name), keeping releases distinct.

```yaml
metrics:
  enabled: true
  token:
    existingSecret: plex-metrics-token
  serviceMonitor:
    enabled: true
```

## Upgrading from 0.6.4

`0.6.5` moves the optional `metrics` sidecar (`metrics.image.tag`) from
`kr4t0n/plex-exporter` `0.1.0` to `0.1.1`, which adds the
`plex_sent_bytes_total{location}` counter read from Plex's bandwidth
statistics. Plex Media Server stays at `1.43.6.11212` (`appVersion`
unchanged). No values changes are required: both `metrics.refreshInterval`
and `metrics.serviceMonitor.interval` already default to `60s`, within the
`60s` ceiling documented under [Metrics](#metrics). If you raised either
interval above `60s`, lower it to `60s` or less so refreshes do not fall
more than about two minutes apart and drop seconds from
`plex_sent_bytes_total`. The upgrade updates the `helm.sh/chart`
label (and the sidecar image when `metrics.enabled: true`), which rolls the
pod under `Recreate`, so expect a short outage.

## Upgrading from 0.6.3

`0.6.4` adds the optional `metrics` sidecar (`kr4t0n/plex-exporter` `0.1.0`),
disabled by default (`metrics.enabled: false`). Plex Media Server stays at
`1.43.6.11212` (`appVersion` unchanged). No values changes are required: with
`metrics.enabled: false` the rendered manifests change only in the
`helm.sh/chart` label (which still rolls the pod under `Recreate`, so expect a
short outage). To turn metrics on, create a per-server token Secret first and
set `metrics.enabled: true` and `metrics.token.existingSecret`.

## Upgrading from 0.6.2 (or 0.2.x)

`0.6.3` moves Plex Media Server from `1.43.5.11079` to `1.43.6.11212`, whose
release notes list two security fixes with no CVE ids: library filter value
handling (PM-6355) and stopping restricted users' universal transcodes from
targeting other local services (PM-5765). It also caps `DatabaseCacheSize` at
8–1024 MB (PM-3923), stops starting the legacy plug-in host unless a library
uses a legacy agent or `AllowLegacyAgents` is enabled (PM-6448), and queues
AAC items missing profile metadata for background re-analysis (SUBS-6515).
No values changes are required; back up `/config` or the library database
before upgrading if you want a clean way back. The upgrade restarts the pod
under `Recreate`, so expect a short outage. Releases moving directly from
`0.2.x` also pick up the `0.6.2` fixes below.

## Upgrading from 0.2.x or 0.6.1

`0.6.2` moves Plex Media Server from `1.43.4.10903` to `1.43.5.11079`, whose
release notes list security fixes with no CVE ids: requests arriving through
a proxy (PM-6201), request locality when the local interface is unknown
(PM-6183), library scoping in search results (PM-5958), DVR post-processing
script validation (PM-5538), and distrust of the compromised eMudhra roots
(PM-6479). No values changes are required. The upgrade restarts the pod under
`Recreate`, so expect a short outage.

## Upgrading from 0.1.x

`0.2.0` moves Plex Media Server from `1.43.0.10492` to `1.43.4.10903`. Builds
before `1.43.3.10861` are vulnerable to the Plex2Shell chain
(CVE-2026-96652, CVE-2026-96654, CVE-2026-96655, CVE-2026-96656), which allows
unauthenticated remote code execution; upgrade any release still on `0.1.x`.

It also sets `strategy.type: Recreate` by default. The upgrade itself already
rolls out under the new strategy, so it no longer needs a manual scale to zero.
No values changes are required.

## Upgrading from 0.0.x

`0.1.0` moves rendering to the `common` library. Resource names, the
`app: <release>` selector and the PVC name are unchanged, so existing releases
upgrade in place and reuse their PVC. Two values changes are required:

- **Ingress.** The `ingress.classes[]` list (one Ingress per class) is replaced
  by the shared single-Ingress schema:

  ```yaml
  # before
  ingress:
    enabled: true
    classes:
      - className: traefik
        annotations: {...}
        hosts:
          - host: plex.example.com
            paths:
              - path: /
                pathType: Prefix
        tls:
          - secretName: plex-tls
            hosts: [plex.example.com]

  # after
  ingress:
    enabled: true
    className: traefik
    annotations: {...}
    hosts:
      - host: plex.example.com
    tls:
      - hosts: [plex.example.com]
        secretName: plex-tls
  ```

  The rendered Ingress is now named `<release>` instead of
  `<release>-<className>`, so the old object is replaced. If you need several
  ingress classes, install the chart once per class or manage the extra
  Ingresses outside it.

- **Persistence.** The config volume moved under `persistence.volumes`:

  ```yaml
  # before
  persistence:
    enabled: true
    storageClass: longhorn
    size: 8Gi

  # after
  persistence:
    enabled: true
    storageClass: longhorn
    size: 8Gi
    accessModes: [ReadWriteOnce]
    volumes:
      config:
        mountPath: /config
        claimNameSuffix: ""   # PVC stays named "<release>"
  ```

  The defaults in [`values.yaml`](./values.yaml) already express this, so you
  only need the block if you override `mountPath` or claim naming.

`imagePullPolicy` also moved to `image.pullPolicy`; the old top-level key is
still honoured by the library as a fallback.
