# kikoeru

[Kikoeru](https://github.com/umonaca/kikoeru-express) — a self-hosted audio
library server (originally for DLsite ASMR / audio works) with a web player.
Packaged from the [number17/kikoeru](https://hub.docker.com/r/number17/kikoeru)
image and built on the shared [`common`](../common) library chart.

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install kikoeru kr4t0n/kikoeru -n kikoeru --create-namespace
```

Then open the web UI:

```bash
kubectl -n kikoeru port-forward svc/kikoeru 8888:8888
# http://127.0.0.1:8888
```

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `number17/kikoeru` |
| `image.tag` | Tag (empty ⇒ chart `appVersion`) | `""` |
| `service.port` | Web UI port | `8888` |
| `persistence.size` | Size of the one claim holding `sqlite`/`covers`/`config` | `1Gi` |
| `persistence.storageClass` | StorageClass (empty ⇒ cluster default) | `""` |
| `extraEnvs` | Extra env vars (e.g. `TZ`) | `[]` |
| `extraVolumes` / `extraVolumeMounts` | Mount your audio library | `[]` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Notes

- **Persistence** creates one PVC, `<release>`, sized from `persistence.size`.
  The database, the cover-art cache and the config files each live in their own
  subdirectory of it (`sqlite`, `covers`, `config`), mounted with `subPath`.
- **Your audio library** is mounted via `extraVolumes` + `extraVolumeMounts`
  (e.g. an NFS share), then scanned from the Kikoeru admin UI.
- **Image version**: `number17/kikoeru` publishes date-stamped tags
  (`vX.Y.Z-YYYYMMDD`), so `appVersion` tracks a specific build. Pin `image.tag`
  to a different build if needed.
- **Time zone**: set `TZ` via `extraEnvs` for correct local times.

## Upgrading from 0.6.1 or earlier

Up to 0.6.1 the chart made three claims, `<release>-sqlite`, `<release>-covers`
and `<release>-config`. From 0.6.2 it makes one claim, `<release>`, and the
upgrade deletes the three old claims, because they don't carry
`helm.sh/resource-policy: keep`. Whether their data survives depends on the
StorageClass's reclaim policy. To move the data across:

1. Annotate the old claims, so the upgrade leaves them in place:
   `kubectl -n <ns> annotate pvc <release>-sqlite <release>-covers <release>-config helm.sh/resource-policy=keep`
2. Upgrade with `--set replicaCount=0`, so Kikoeru doesn't start on the empty
   claim and write a fresh database and config into it.
3. Copy each old claim into the subdirectory of the same name on the new one,
   with a one-off pod that mounts both.
4. Upgrade again without `replicaCount`, then delete the old claims.
