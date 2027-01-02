# derper

Tailscale [DERP relay](https://tailscale.com/kb/1118/custom-derp-servers) server,
from the `kr4t0n/derper` image built in this repo (`images/derper`). Built on the
`common` library chart (>= 0.6.0).

One release runs one DERP node. The pod uses the node's network, so clients reach
it at the node's public address; there is no Service.

## Prerequisites

- **Open ports** on the node's firewall or security group: `service.port` (TCP,
  default 56443) and `stun.port` (UDP, default 3478). Keep `httpPort.port` (TCP,
  default 56480) closed: derper binds it on every interface, and only the kubelet
  and the sidecar on the node need it.
- **DNS:** `hostname` resolves to the node's public address.
- **cert-manager** with an issuer that can sign `hostname` (or an existing TLS
  Secret).
- **tailscaled on the node** when `verifyClients.enabled` (the default).

## Example

```yaml
hostname: derp-sh.example.com
certificate:
  issuerRef:
    kind: ClusterIssuer
    name: letsencrypt-prod
nodeSelector:
  kubernetes.io/hostname: edge-node-1
resources:
  requests: { cpu: 50m, memory: 64Mi }
  limits: { memory: 256Mi }
```

Then add the node to the tailnet policy's `derpMap`:

```json
"derpMap": {
  "Regions": {
    "902": {
      "RegionID": 902, "RegionCode": "sh", "RegionName": "Shanghai",
      "Nodes": [{ "Name": "902a", "RegionID": 902, "HostName": "derp-sh.example.com", "DERPPort": 56443 }]
    }
  }
}
```

## Values

| Key | Description | Default |
|-----|-------------|---------|
| `hostname` | Public DNS name; the certificate and the DERP map `HostName` | **required** |
| `service.port` | DERP over TLS (`-a`) | `56443` |
| `stun.enabled` / `stun.port` | STUN server (UDP) | `true` / `3478` |
| `httpPort.enabled` / `httpPort.port` | Plain-HTTP listener (`-http-port`) for the default probes and sidecar tailscaled watch; off means `-http-port=-1` and disables both | `true` / `56480` |
| `verifyClients.enabled` | Admit only tailnet devices, via the node's tailscaled | `true` |
| `verifyClients.socket` | Host path of the tailscaled socket | `/var/run/tailscale/tailscaled.sock` |
| `probes` | Replaces the default `/generate_204` probes (see [Probes](#probes)) | `{}` |
| `certificate.create` | Render a cert-manager `Certificate` for `hostname` | `true` |
| `certificate.issuerRef` | Issuer for that Certificate | **required with create** |
| `certificate.existingSecret` | TLS Secret to use when `create` is false | `""` |
| `certReloader.enabled` | Sidecar that restarts derper on certificate renewal and (with `verifyClients` and `httpPort`) on stale tailscaled sockets; off also turns off `shareProcessNamespace` | `true` |
| `certReloader.intervalSeconds` | How often the sidecar checks `/certs` for changes | `60` |
| `extraArgs` | Extra derper flags, appended | `[]` |
| `priorityClassName` | Pod priority class | `""` |

Everything else (`image`, `resources`, `podSecurityContext`, `securityContext`,
`extraEnvs`, `extraVolumes`, `extraVolumeMounts`, `podAnnotations`,
`nodeSelector`, `tolerations`, `affinity`) follows the `common` library contract.

## How it works

- **Flags:** the chart sets `-hostname`, `-a=:<port>`, `-http-port`
  (`httpPort.port`, or `-1` for no plain-HTTP listener), `-certmode=manual`,
  `-certdir=/certs`, `-c` (node key on an emptyDir), `-stun`, `-stun-port` and
  `-verify-clients`.
- **Certificate files:** derper reads `<hostname>.crt` / `.key` from `-certdir`,
  with characters outside `[A-Za-z0-9.-]` stripped from the name. The chart maps
  the Secret's `tls.crt` / `tls.key` to those names.
- **Renewal and stale-socket restarts:** derper loads the certificate once, at
  startup. The `cert-reloader` sidecar shares the pod's PID namespace and sends
  derper SIGTERM when the mounted certificate changes; derper exits cleanly and
  the kubelet restarts it with the new certificate. Relayed connections drop for
  a few seconds. With `verifyClients.enabled` and `httpPort.enabled` on, the
  same sidecar also watches `/debug/check` for tailscaled errors (see
  [Probes](#probes)).
- **SNI:** derper rejects TLS handshakes whose SNI is not `hostname`, so a probe
  against the pod IP fails the handshake. That is why the probes use the
  plain-HTTP listener.
- **Updates:** the strategy is `Recreate`, because a replacement pod cannot bind
  the node's ports while the old one holds them.
- **Node key:** it lives on an emptyDir, so a new pod gets a new key, while a
  container restart keeps it. Clients learn the server key when they connect, so
  this needs no client-side change.

## Probes

With `verifyClients.enabled` and `httpPort.enabled` on and `probes` left empty,
the chart sets:

```yaml
readiness:
  httpGet: { host: 127.0.0.1, path: /generate_204, port: http-plain }
  periodSeconds: 10
  timeoutSeconds: 10
  failureThreshold: 3
liveness:
  httpGet: { host: 127.0.0.1, path: /generate_204, port: http-plain }
  periodSeconds: 30
  timeoutSeconds: 10
  failureThreshold: 5
```

- **What the kubelet probes check:** `/generate_204` answers `204 No Content`
  without querying `tailscaled` or running derper's consistency check, so it
  tests only that derper's HTTP listener is alive. Unlike `/debug/check`,
  `/generate_204` does not acquire derper's server lock (`s.mu`, used when
  registering clients), so a derper wedged on that lock is no longer caught by
  the kubelet probes. Readiness marks the pod not
  Ready after three failures (~30 s; there is no Service, so this changes only
  the pod's status), and liveness restarts derper after five failures (~2–2.5
  minutes). Setting `probes` replaces both defaults, and `httpPort.enabled:
  false` omits them.
- **Stale `tailscaled` sockets (`cert-reloader` sidecar):** the socket mount is
  a `hostPath` `type: Socket` bind mount, which pins the inode present when the
  container started. When `tailscaled` restarts on the node, its systemd unit's
  `RuntimeDirectory=tailscale` deletes and recreates `/var/run/tailscale`, so
  both a socket-file mount and a directory mount go stale and derper refuses
  every client until restarted. With `certReloader.enabled`,
  `verifyClients.enabled` and `httpPort.enabled` all on, `cert-reloader` polls
  `GET /debug/check` on `127.0.0.1` every 30 s (10 s timeout) and reads the HTTP
  500 body. Only when five consecutive reads return HTTP 500 with a tailscaled
  query error (`localClient.Status:` or `verifyClient for self nodekey: failed
  to query local tailscaled status`) does it send
  derper SIGTERM through the shared PID namespace (~2–2.5 minutes) and log one
  line with the matched reason (no client keys or addresses). The new container
  binds the socket at its current path and keeps the node key while the sidecar
  keeps running. Any other response — `200 OK`, a duplicate-connection 500
  without a tailscaled query error, a `tailscaled` 404 for its own key, an
  admission-controller error, a timeout, or a closed port — resets the failure
  counter and leaves listener failures to the kubelet's `/generate_204` probe.
  Setting `certReloader.enabled: false` omits the sidecar and turns off
  `shareProcessNamespace`, disabling both certificate reload and stale-socket
  recovery.
- **Why not probe `/debug/check` from the kubelet (`tailscale/tailscale#8020`):**
  `/debug/check` runs `ConsistencyCheck()`, which also returns HTTP 500
  (`expvar connections = N != clients map says of M`) whenever any client key
  holds two connections at once. Roaming or reconnecting devices can keep an
  overlap open longer than a 2.5-minute probe window, causing a kubelet liveness
  probe on `/debug/check` to kill a healthy derper. Matching only tailscaled's
  error prefixes in the sidecar ignores `#8020`-only 500s while still restarting
  when a tailscaled error appears alone or alongside `#8020`. Once upstream
  fixes [tailscale/tailscale#8020](https://github.com/tailscale/tailscale/issues/8020),
  the default kubelet probes can move back to `/debug/check` and the sidecar's
  `/debug/check` watch can be removed.
- **Why 127.0.0.1:** the plain-HTTP listener serves `/debug` only to loopback
  and tailnet addresses. Under host networking, 127.0.0.1 is the node's
  loopback. Pod Security's baseline level forbids a probe `host` from Kubernetes
  1.34, but host networking and the hostPath socket already need a privileged
  namespace. An `-a` with an address in `extraArgs` binds the listener to that
  address alone, and the probes and sidecar watch reach it only if that address
  is 127.0.0.1.
