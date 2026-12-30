# comfyui

[ComfyUI](https://github.com/Comfy-Org/ComfyUI) — the node-graph frontend and
backend for generative image/video pipelines. This chart deploys the **CPU-only**
build ([`yanwk/comfyui-boot:cpu`](https://hub.docker.com/r/yanwk/comfyui-boot)),
intended as a *graph orchestrator*: the workflow executes in-cluster while the
actual model inference is delegated to remote APIs. Built on the shared
[`common`](../common) library chart.

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install comfyui kr4t0n/comfyui -n comfyui --create-namespace
```

Then open the web UI:

```bash
kubectl -n comfyui port-forward svc/comfyui 8188:8188
# http://127.0.0.1:8188
```

First start is slow: the image is ~4GB to pull, and the entrypoint copies the
bundled ComfyUI into the (empty) PVC before serving.

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `yanwk/comfyui-boot` |
| `image.tag` | CPU build tag (dated; `cpu` is the rolling tag) and index digest (amd64 only) | `cpu-20261228`, by digest |
| `strategy` | Deployment update strategy, verbatim | `type: Recreate` |
| `service.port` | Web UI / API port | `8188` |
| `persistence.enabled` | Back `/root` with a PVC | `true` |
| `persistence.size` | PVC size | `20Gi` |
| `extraEnvs` | Extra env vars (`CLI_ARGS`, `TZ`, API keys) | `[]` |
| `existingSecret.{enabled,name}` | `envFrom` a Secret holding provider API keys | disabled |
| `extraVolumes` / `extraVolumeMounts` | e.g. an NFS share for outputs | `[]` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Upgrading to 0.6.3

`0.6.3` moves the image from `cpu-20261130` to `cpu-20261228`, which bundles
ComfyUI 0.50.0 (was 0.46.4) and a ComfyUI-Easy-Use with the fix for
CVE-2026-155917. Without that fix, a workflow file can run code on the server:
the `easy simpleMath` and `easy simpleMathDual` nodes run their formula as
Python once the workflow is queued. No values changes are required.

**On an existing install, the new image doesn't bring the fix.** Custom nodes
live on the volume, and an image bump leaves the ones already there as they are.
Check the copy your release runs:

```bash
kubectl -n comfyui exec deploy/comfyui -- \
  grep -c 'eval(formula' /root/ComfyUI/custom_nodes/ComfyUI-Easy-Use/py/libs/math.py
```

`1` means the flaw is there. `0` means it is fixed (`kubectl` then also reports
exit code 1, because `grep` found nothing). Don't go by the version: the startup
log says `v1.4.2` with and without the fix, which is commit `f552f400d` and in
no release yet. To update the node, pull it and restart:

```bash
kubectl -n comfyui exec deploy/comfyui -- \
  git -C /root/ComfyUI/custom_nodes/ComfyUI-Easy-Use --git-dir=.git pull --ff-only
kubectl -n comfyui rollout restart deploy/comfyui
```

Then run the check again. If the pull stops with an error, nothing was updated.

The fixed nodes no longer accept `if … else`, `and`, `or` or `not` in a formula.
The workflow doesn't stop: the node returns `0` and logs a warning. Write
`(a>b)*a+(a<=b)*b` instead of `a if a>b else b`.

**The fix covers these two nodes only.** Other bundled nodes can run code too,
so queue only workflows you made or have read through.

## Notes

- **CPU-only by design.** The `cpu` image is built without the CUDA/ROCm
  runtimes and sets `CLI_ARGS=--cpu`, so ComfyUI never probes for a GPU and no
  device plugin, node selector or toleration is needed. Local model execution
  still *works*, just slowly — this chart assumes you won't do it.
- **Remote inference / API keys.** Nothing in the chart forces remote execution;
  it comes from the nodes you use:
  - *ComfyUI API Nodes* (the built-in Comfy Org ones) authenticate from the
    browser — sign in or paste an API key in the UI. It is stored under
    `/root/ComfyUI/user`, i.e. on the PVC, so it survives restarts. There is no
    server-side env var for it. `--comfy-api-base` (via `CLI_ARGS`) repoints
    them at a different API host.
  - *Third-party nodes* (OpenAI, fal, Replicate, an OpenAI-compatible endpoint,
    …) read process env vars. Put those keys in a Secret and reference it with
    `existingSecret`, rather than inlining them into `extraEnvs`.
- **One PVC holds the whole install.** `/root` is the image's storage root: the
  ComfyUI checkout, `custom_nodes/`, `pip --user` packages, `models/`, `input/`,
  `output/` and `user/` (settings + saved workflows). That means nodes installed
  through the bundled ComfyUI-Manager — and their pip deps — persist across pod
  restarts. It also means `persistence.enabled=false` throws away every node you
  install; keep it on. 20Gi is sized for an API-driven setup with an empty
  `models/`; raise it if you pull local checkpoints.
- **No built-in authentication.** ComfyUI ships none, and the container runs as
  root. Keep the Service `ClusterIP` and port-forward, or put an authenticating
  proxy in front before enabling `ingress`.
- **Ingress and long jobs.** The UI streams progress over a websocket and remote
  API calls can run for minutes, so raise your controller's proxy timeouts (for
  ingress-nginx, `nginx.ingress.kubernetes.io/proxy-read-timeout: "600"` and
  `proxy-send-timeout`) via `ingress.annotations`.
- **`strategy`** defaults to `Recreate`: the pod is a singleton on a
  ReadWriteOnce volume, and a rolling update starts the replacement while the
  old pod still holds the volume. Expect a short outage on every upgrade. See
  [`common`](../common#update-strategy) for the trade-off.
- **Image version.** `appVersion` is the ComfyUI release bundled in the image
  (the newest stable tag at image build time); `image.tag` is the image's own
  dated CPU build. Bump both together when moving to a newer build, or set
  `image.tag: cpu` to always take the latest.
- **A new image doesn't update an existing install.** The entrypoint copies the
  bundled ComfyUI, custom nodes included, to the volume only when
  `/root/ComfyUI/main.py` is missing, so a release that already has one keeps its
  own ComfyUI checkout, `requirements.txt` and custom nodes across image bumps.
  Update them from ComfyUI-Manager.
