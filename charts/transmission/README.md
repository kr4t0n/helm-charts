# transmission

[Transmission](https://transmissionbt.com/) with its web UI. Packaged from the
[linuxserver/transmission](https://hub.docker.com/r/linuxserver/transmission)
image and built on the shared [`common`](../common) library chart.

## Install

Put the web UI and RPC login in a Secret with the keys `USER` and `PASS`, then
install with `auth.existingSecret` naming it. The chart refuses to render
without it (see [Login](#login)):

```bash
kubectl create namespace transmission
kubectl -n transmission create secret generic transmission-auth \
  --from-literal=USER=admin --from-literal=PASS="$(openssl rand -hex 16)"
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install transmission kr4t0n/transmission -n transmission \
  --set auth.existingSecret=transmission-auth
```

Then open the web UI:

```bash
kubectl -n transmission port-forward svc/transmission 9091:9091
# http://127.0.0.1:9091
```

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `linuxserver/transmission` |
| `image.tag` | linuxserver build tag and index digest (amd64 and arm64) | `4.1.4-r0-ls371`, by digest |
| `service.port` | Web UI and RPC port | `9091` |
| `extraPorts` | Extra container ports (BitTorrent `51413` TCP+UDP) | bttcp/btudp |
| `persistence.size` | Config volume (`/config`) size | `1Gi` |
| `persistence.storageClass` | StorageClass (empty ⇒ cluster default) | `""` |
| `auth.existingSecret` | Secret holding the login | **required** |
| `auth.userKey` / `auth.passwordKey` | Its keys | `USER` / `PASS` |
| `auth.enabled` | `false` leaves the login to your own values, as before 0.6.3 | `true` |
| `existingSecret.{enabled,name}` | Load every key of a Secret as env vars (`envFrom`) | disabled |
| `extraEnvs` | Extra env vars (`PUID`, `PGID`, `TZ`, `PEERPORT`, …) | `[]` |
| `extraVolumes` / `extraVolumeMounts` | Mount `/downloads` (and `/watch`) | `[]` |
| `securityContext` | Capabilities for linuxserver's root init | see below |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Login

The image's init turns the RPC login off whenever `USER` or `PASS` is empty
or unset, and anyone who reaches the web/RPC port of a daemon with no login
controls it, including the program it runs when a torrent completes. So the
chart reads both from `auth.existingSecret` and sets them on the container
itself, ahead of `extraEnvs`, as `secretKeyRef`s with `optional: false`:

| Env var | From |
|---|---|
| `USER` | key `auth.userKey` (`USER`) of `auth.existingSecret` |
| `PASS` | key `auth.passwordKey` (`PASS`) of `auth.existingSecret` |

A Secret or key that doesn't exist stops the pod at
`CreateContainerConfigError`, and an empty value stops it at the
`check-login` init container, so the daemon's first start in a pod gets a
non-empty login. `check-login` runs `/bin/sh` from the same image as uid
65534, with no capabilities and a read-only root filesystem.

A container restart re-reads the Secret but doesn't re-run `check-login`, so
a value emptied while the pod runs would bring the daemon back with no login.
The readiness and liveness probes catch this. Each asks
`http://127.0.0.1:<service.port>/transmission/rpc` once without the login,
using the image's `curl`, and passes only on `401`: a daemon with no login
answers `409`. The restarted container doesn't turn ready, so the Service
sends it no clients, and liveness restarts it until the Secret holds the
login again. Clients that reach the pod's own address or a `hostPort` still
get a daemon with no login until liveness acts, 60 to 95 seconds after its
port opens at the default timings. The probes check that a login is
required, not that it is the Secret's: with a `settings.json` saved in
Transmission 5's key format, the daemon ignores the login the init writes,
and the probes pass while the file's own login is on.

Each probe counts as a failed login. So keep Transmission's
`anti-brute-force-enabled` off, its default. With it on, the daemon refuses
every client after `anti-brute-force-threshold` failed logins with no
successful one between them (100 by default, about 12 minutes of probes
while no client logs in), until liveness restarts it.

While `auth.enabled` is `true` (the default), the chart fails to render when:

- `auth.existingSecret` is empty. An `existingSecret` (`envFrom`) Secret
  doesn't count, since it can lack either key;
- `extraEnvs` names `USER`, `PASS`, `FILE__USER` or `FILE__PASS`. The
  `FILE__` variables make the image's init read the value from a file instead;
- `command` or `args` is set, since they replace the image's init, which applies
  the login;
- `securityContext.capabilities` drops `DAC_OVERRIDE` (or `ALL`) without adding
  it back (see [Notes](#notes)).

Only `auth.enabled: false` turns this off: the chart then renders as 0.6.2
did, and the login is yours to set through `existingSecret` or `extraEnvs`.
Without `USER` and `PASS`, the daemon runs with no login.

The chart can't read a Secret's contents. So a `FILE__USER` or `FILE__PASS`
key in an `existingSecret` (`envFrom`) Secret still replaces the login. Keep
those keys out of it.

**What a release sets.** At least:

```yaml
auth:
  existingSecret: transmission-auth
```

The RPC whitelists are a further layer the chart leaves to you, set in
`extraEnvs`: `WHITELIST`, the client IP addresses allowed (comma-separated,
`*` wildcards, e.g. `127.0.0.1,192.168.*.*`), and `HOST_WHITELIST`, the host
names the web UI may be reached by, such as an ingress host. Unset, the
image's init turns each one off. Keep `127.0.0.1` in `WHITELIST`: the probes
connect from it, and an address the list leaves out gets `403`, which fails
them.

**Upgrading from 0.6.2.** A release that set its login through
`existingSecret` can keep that Secret: set `auth.existingSecret` to the same
name, and the chart reads `USER` and `PASS` from it. A release with no login
fails to render until it sets one, or sets `auth.enabled: false`.

## Notes

- **Persistence** mounts one PVC named `<release>-config` at `/config`
  (`settings.json`, torrent files and resume state). The init chowns it to
  `PUID:PGID` recursively on every start.
- **The image owns part of `settings.json`.** On every start linuxserver's init
  writes these settings from the environment, so edits made in the web UI do
  not survive a restart:
  - `USER` + `PASS` set ⇒ authentication on with those credentials; either one
    empty or unset ⇒ authentication **off**. The chart sets both (see
    [Login](#login)).
  - `WHITELIST` / `HOST_WHITELIST` set ⇒ the RPC IP / host whitelist on with
    that list; unset ⇒ the whitelist **off**.
  - `PEERPORT` and `UMASK`, when set.

  Everything else in `settings.json` is the daemon's own. It saves the file on
  exit, overwriting edits made while it runs, so change those settings in the
  web UI.
- **Capabilities.** The chart drops all capabilities and adds back the four the
  init needs: `CHOWN` to chown `/config`, `SETUID` / `SETGID` to drop to
  `PUID:PGID`, and `DAC_OVERRIDE` for root to rewrite `settings.json`, which
  the chown hands to `PUID`. Without `DAC_OVERRIDE` the rewrite fails, and the
  daemon starts with authentication off whatever `USER` / `PASS` say, so the
  chart refuses to render without it while `auth.enabled` is `true`. Docker
  mods (`DOCKER_MODS`) install packages at start and may need more.
- **Downloads**: mount a volume at `/downloads` via
  `extraVolumes`/`extraVolumeMounts`. Completed downloads land in
  `/downloads/complete` and in-progress ones in `/downloads/incomplete`. The
  init chowns `/downloads` and those two directories to `PUID:PGID`, but not
  their contents.
- **Watch folder**: `.torrent` files dropped into `/watch` are added
  automatically and renamed to `*.torrent.added`. Nothing is mounted there by
  default: it is only useful as a volume shared with whatever produces the
  files, since adding through the web UI or RPC covers everything else. Without
  a mount the daemon logs `Couldn't watch '/watch'` once per start, which is
  harmless.
- **BitTorrent port**: `51413` (TCP+UDP) is declared on the **pod** via
  `extraPorts` but is **not** published by the Service. To accept inbound peers,
  add a matching `service.extraPorts` entry and an appropriate Service type or
  host setup. To use another port, set `PEERPORT` and change both `extraPorts`
  entries to match.
- **Alternative web UIs**: the built-in UI needs no setup. For another one, copy
  its files onto the config volume (e.g. `/config/web`, with `index.html` at
  its top) and set `TRANSMISSION_WEB_HOME=/config/web` in `extraEnvs`. The
  image no longer bundles any. Its old theme paths
  (`/flood-for-transmission`, `/transmission-web-control`, …) now serve only a
  notice page.
- **Probes**: the startup probe is a TCP check on the web port. While
  `auth.enabled` is `true`, readiness and liveness run the login check (see
  [Login](#login)) with the timings from `probes.readiness` and
  `probes.liveness`. A handler set there is replaced, `timeoutSeconds`
  defaults to `5`, and a probe set to `null` stays off. With
  `auth.enabled: false` all three render as `values.yaml` sets them, TCP
  checks by default, as in 0.6.2.
- **Time zone and ids**: set `TZ`, `PUID` and `PGID` (both default to `911`) via
  `extraEnvs`.
