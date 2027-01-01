# magpie

[magpie](https://github.com/yetone/magpie), an LLM gateway: it serves provider
API keys and coding-assistant subscriptions (ChatGPT, Claude, Grok and more) as
OpenAI-, Anthropic- and Gemini-compatible APIs, and has a browser UI for
providers, keys, routing and usage. Packaged from upstream's
[`ghcr.io/yetone/magpie`](https://github.com/yetone/magpie/pkgs/container/magpie)
image and built on the shared [`common`](../common) library chart. Upstream
ships no Helm chart.

## Install

The browser UI needs a key of 16 or more characters, and the chart refuses to
render without one, so create it first:

```bash
kubectl create namespace magpie
kubectl -n magpie create secret generic magpie --from-literal=MAGPIE_WEB_KEY="$(openssl rand -hex 32)"
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install magpie kr4t0n/magpie -n magpie \
  --set existingSecret.enabled=true --set existingSecret.name=magpie
```

Then print the key, forward the port, open <http://127.0.0.1:3430>, and paste the
key into the sign-in form:

```bash
kubectl -n magpie get secret magpie -o jsonpath='{.data.MAGPIE_WEB_KEY}' | base64 -d; echo
kubectl -n magpie port-forward svc/magpie 3430:3430
```

A browser stays signed in for 400 days, or until the key changes. magpie reads
the key when it starts, so after changing it in the Secret, restart the pod:
`kubectl -n magpie rollout restart deploy/magpie`.

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `ghcr.io/yetone/magpie` |
| `image.tag` | Stable release and its index digest | `0.1.8170@sha256:e1d73a04…` |
| `existingSecret.{enabled,name}` | Load env vars (`MAGPIE_WEB_KEY`) from a Secret | disabled, required |
| `service.port` | Browser UI and model APIs (not `3425`) | `3430` |
| `persistence.size` | `/config` volume size | `5Gi` |
| `persistence.storageClass` | StorageClass (empty ⇒ cluster default; not NFS) | `""` |
| `extraEnvs` | e.g. `MAGPIE_PUBLIC_URL`, `DISABLE_AUTOUPDATER`, `TZ` | `[]` |
| `tmpVolume.sizeLimit` | `/tmp` size limit | `1Gi` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Connect a client

Every model request needs a gateway key. Make one per client in the UI
(*Gateway → Gateway keys*), or in the pod:

```bash
kubectl -n magpie exec deploy/magpie -- magpie gateway-key add "Laptop"
```

It prints the new `sk-magpie-key-…`. Clients send it as their API key to:

- `http://magpie.magpie.svc:3430/v1` for an OpenAI client, or the ingress host
  with `/v1`
- the same address without `/v1` for an Anthropic or Gemini client

`GET /v1/models` lists the models.

A new key can do more than call models: it can read magpie's usage, quotas and
account names, and use the MCP servers you add. To narrow one, take its id from
`magpie gateway-key list`, then:

- `magpie gateway-key models <id> <provider>/<model>` holds it to those models,
  and leaves it only its own requests to read
- `magpie gateway-key mcp <id> none` takes the MCP servers away

## Sign in to a subscription

Add the subscription on the UI's *Providers* page and sign in on the vendor's
page. The vendor then sends the browser to an address on `localhost`, which is
your own computer, so that page doesn't load. Copy its whole address from the
address bar and paste it into the sign-in's **Callback URL** field. The same
works in a terminal:

```bash
kubectl -n magpie exec -it deploy/magpie -- magpie accounts add codex
```

## Notes

- **The web key opens everything.** Whoever holds it can change magpie, read its
  provider keys, and add MCP servers, which run as programs in the pod. magpie
  doesn't limit how often a wrong key is tried, so use a long random one. Paste
  it into the form rather than opening a `/?k=<key>` link: the link puts it in
  the ingress controller's access log and the browser's history.
- **The key stays out of the log.** Before 0.1.8087, magpie printed that link to
  stdout on every start, so the chart drops stdout. magpie's log goes to stderr,
  which `kubectl logs` still shows. A Secret without `MAGPIE_WEB_KEY` stops the
  container with `MAGPIE_WEB_KEY: is not set`.
- **A provider's error message stays out of the log too.** Since 0.6.5, the log
  line of a failed call gives its status but not what the provider said. The
  client still gets the message. To keep it in the log, turn on *Show request
  content* (*Settings → Privacy & Security*) or run
  `magpie settings set showRequestText on` in the pod. The UI then also shows
  what clients send.
- **What answers without a key.** Only static pages and routes that check a
  secret of their own: the UI's sign-in form, icons and manifest; `/me`,
  `/join` and `/deepseek-chat/`, which load nothing without a gateway key; and
  `/magpie-ca.crt`, 404 until magpie's own HTTPS is on. Two things you can turn
  on change that: *Join with a password* lets `/join` hand out gateway keys, and
  a published artifact opens for anyone who has its link (`/a/<id>`).
- **Inside the pod, no key is needed.** magpie's own gateway port, 3425, takes
  any key from the pod itself, and so from `kubectl port-forward` to that port
  and from `extraContainers`. The Service doesn't expose 3425. Other pods can
  reach it at the pod's address, and need a gateway key there too.
- **Behind an ingress**, set `MAGPIE_PUBLIC_URL` to the external address, so the
  UI shows it to clients. Serve the host over HTTPS only: when TLS ends at the
  ingress, magpie doesn't mark its sign-in cookie `Secure`.
  `MAGPIE_ALLOW_IPS` compares the connection's address, which is the ingress
  controller's, so limit clients at the ingress instead.
- **Volume.** Everything magpie keeps is under `/config`: provider keys,
  sign-ins, gateway keys, settings, usage and caches. Back it up as a
  credential store. Use a ReadWriteOnce block volume, not NFS.
- **Set a memory limit.** magpie unpacks a request body of up to 512 MB before
  it asks for a key, so anyone who can reach the port can make it use a lot of
  memory: 1.1 GiB for one such request, 2.1 GiB for two at once (measured on
  0.1.8170). The chart sets no limit. `resources.limits.memory: 3Gi` leaves room
  for two, and past it Kubernetes restarts magpie instead of the node running
  out.
- **One replica, `Recreate`.** The chart refuses `replicaCount` above 1, and the
  old pod stops before the new one starts. On a stop, magpie finishes requests
  in flight for up to 20 seconds, inside Kubernetes' default 30.
- **Upgrading to 0.6.5: some gateway keys reach less.** Up to 0.6.4, a key held
  to a routing group and to certain accounts could also use every other model of
  those accounts' providers. Now it uses only what its list names.
  `magpie gateway-key list` shows each key's id, models and accounts. If a key
  should keep a provider's other models, add `<provider>/*`. The command replaces
  the whole list, so name the group again:

  ```bash
  kubectl -n magpie exec deploy/magpie -- magpie gateway-key models <id> group/autopilot 'openai/*'
  ```

- **Rolling back from 0.6.5 to 0.6.4.** `helm rollback` works on its own.
  Providers, groups, gateway keys and their limits, sign-ins, plugins, settings
  and the usage history all carry over. Two things change:
  - **A key held to a routing group and to certain accounts** can use those
    accounts' other models again. To prevent that, take its accounts off before
    you roll back. It then keeps to its group, but on any account:

    ```bash
    kubectl -n magpie exec deploy/magpie -- magpie gateway-key accounts <id> all
    ```

  - **A pinned MCP tool** (*Library → MCP*) is no longer pinned. The next change
    to the library in 0.6.4 deletes the pin, and upgrading again doesn't bring it
    back.
- **What it downloads.** magpie can't replace itself in this image. Its update
  notice only names a newer image. A Claude sign-in downloads Claude Code into
  `/config/cache`, and magpie then keeps that current: `DISABLE_AUTOUPDATER=1`
  in `extraEnvs` holds its version, and *Download Claude Code automatically* in
  the Claude subscription's *Advanced* turns the download off. A Grok sign-in
  installs xAI's CLI. The first plugin downloads Bun; community plugins update
  themselves unless their page's switch is off. MCP servers fetch their packages
  through `npx` and `uvx`.
- **What it sends.** The chart sets `DO_NOT_TRACK=1`, which turns off magpie's
  daily usage count. magpie still fetches public lists from `usemagpie.ai` and
  `models.dev`, and checks for updates every six hours (*Settings → About →
  Automatic updates*).

## Finding the next Stable

magpie releases many times a day. Its Stable channel moves about once a week, and
at once for an urgent fix. This file names the current version:

```bash
curl -fsSL https://raw.githubusercontent.com/yetone/magpie/channels/stable.json
```

Read the index digest of that version's image, and check that upstream's release
workflow built it from that tag:

```bash
v=0.1.8170
docker buildx imagetools inspect "ghcr.io/yetone/magpie:$v" --format '{{.Manifest.Digest}}'
gh attestation verify "oci://ghcr.io/yetone/magpie:$v" --repo yetone/magpie --source-ref "refs/tags/v$v"
```

Set `image.tag` to `<version>@sha256:<digest>` and `appVersion` to the version.
