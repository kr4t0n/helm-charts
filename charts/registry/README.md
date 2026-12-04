# registry

A [Docker Registry](https://distribution.github.io/distribution/) (the official
`registry` image) for hosting container images in-cluster. Built on the shared
[`common`](../common) library chart.

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install registry kr4t0n/registry -n registry --create-namespace
```

Reach it in-cluster at `registry.<namespace>:5000`, or:

```bash
kubectl -n registry port-forward svc/registry 5000:5000
# docker push 127.0.0.1:5000/my-image
```

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `registry` |
| `image.tag` | Tag and index digest (empty ⇒ chart `appVersion`) | `3.1.3`, by digest |
| `service.port` | Registry port | `5000` |
| `service.hostPort` | Also bind `service.port` on the node | `false` |
| `service.hostIP` | With `service.hostPort`, the node address to bind | unset (every address) |
| `persistence.enabled` | Back `/var/lib/registry` with a PVC | `true` |
| `persistence.size` | PVC size | `20Gi` |
| `extraEnvs` | `REGISTRY_*` config env vars | `[]` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Notes

- **Persistence is on by default**: a PVC is mounted at `/var/lib/registry`, so
  pushed images survive pod restarts/rescheduling. Set `persistence.enabled=false`
  for an ephemeral registry (images on the container filesystem, lost on restart).
  Alternatively, point it at object storage (S3/GCS/…) via `REGISTRY_STORAGE_*`
  in `extraEnvs` and leave persistence off.
- **hostPort**: `service.hostPort: true` makes the registry reachable on the
  node itself, which suits a pull-through mirror that nodes pull through. With
  no `service.hostIP` the port is reachable on every node address, a public one
  included, and the registry has no authentication by default. So set
  `service.hostIP` to the private address the clients use. The chart refuses
  `service.hostIP` without `service.hostPort`. Set `strategy.type: Recreate`
  too: while the old pod holds the port, a replacement can't be scheduled on
  that node.
- **Config** is via `REGISTRY_*` environment variables (`extraEnvs`), e.g.
  `REGISTRY_STORAGE_DELETE_ENABLED=true` to allow image deletion.
- **Image version**: `image.tag` pins the `registry` 3.1.3 index by digest, and
  `appVersion` names the same release. Bump both together.
