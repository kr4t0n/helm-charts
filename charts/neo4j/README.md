# neo4j

[Neo4j](https://neo4j.com) Community server from the official
[`neo4j`](https://hub.docker.com/_/neo4j) image, on the 5.26 LTS line and pinned
by digest. One release runs one server: a StatefulSet with one replica, a
Service and a ConfigMap. There is no cluster, no plugin and no Ingress. The
templates are this chart's own; names, labels and the image reference come from
the [`common`](../common) library's helpers.

## Prerequisites

A Secret in the release's namespace that holds the password of the `neo4j`
login, under the key `password` (`auth.passwordKey`). The chart never creates
one. For example:

```bash
umask 077
openssl rand -base64 24 | tr -d '\n' > password
kubectl -n db create secret generic neo4j-auth --from-file=password
rm password
```

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install neo4j kr4t0n/neo4j -n db --set auth.existingSecret=neo4j-auth
```

Clients in the cluster connect to `neo4j://neo4j.db.svc:7687` or
`bolt://neo4j.db.svc:7687` (Bolt), or to `http://neo4j.db.svc:7474` (HTTP API
and Neo4j Browser). To open a client in the pod, which asks for the password:

```bash
kubectl -n db exec -it neo4j-0 -- cypher-shell -u neo4j
```

It keeps its history in memory only, because the home folder is read-only.

## Values

| Key | Description | Default |
|-----|-------------|---------|
| `image.repository` | Image | `neo4j` |
| `image.tag` | Tag (empty ⇒ chart `appVersion`); set `image.digest` with it | `""` |
| `image.digest` | Index digest of the tag, all architectures (empty ⇒ pull by tag) | the 5.26.35-community index |
| `image.pullPolicy` | Pull policy | `IfNotPresent` |
| `auth.existingSecret` | Secret holding the `neo4j` login's password | **required** |
| `auth.passwordKey` | The password's key in that Secret | `password` |
| `config` | `neo4j.conf` settings by name, see [Server config](#server-config) | see [Server config](#server-config) |
| `service.type` | Service type | `ClusterIP` |
| `service.boltPort` / `service.httpPort` | Service ports | `7687` / `7474` |
| `persistence.existingClaim` | Mount this claim instead of creating one | `""` |
| `persistence.subPath` | Folder of the volume that holds the data (empty ⇒ its root) | `""` |
| `persistence.storageClass` | StorageClass of a created claim (empty ⇒ cluster default) | `""` |
| `persistence.size` | Size of a created claim | `8Gi` |
| `persistence.accessModes` | Access modes of a created claim | `[ReadWriteOnce]` |
| `podSecurityContext` / `securityContext` | Pod and container security contexts, verbatim | see [Security](#security) |
| `probes.{startup,readiness,liveness}` | Probes, verbatim | see [Probes](#probes) |
| `terminationGracePeriodSeconds` | Time for a clean shutdown | `120` |
| `resources` | Requests and limits | `{}` |
| `extraEnvs` | Extra env vars for the server | `[]` |
| `extraVolumes` / `extraVolumeMounts` | Extra volumes | `[]` |
| `podAnnotations`, `imagePullSecrets`, `priorityClassName`, `nodeSelector`, `tolerations`, `affinity` | Pod settings | unset |

**`image.tag` and `image.digest` go together.** With a digest set, the digest
decides what is pulled and the tag is only a label. Setting `image.tag` alone
therefore keeps running the chart's default image. Set both, or set
`image.digest` to `""` to pull by tag.

## Password

- **The Secret sets the password only when the volume is empty.** Neo4j stores
  it, hashed, on the volume. On a volume that already has a `system` database,
  the chart doesn't read the Secret, and the stored password stays.
- A change to the Secret therefore changes nothing in Neo4j. Change the password
  in `cypher-shell -d system` and update the Secret to match:

  ```cypher
  ALTER CURRENT USER SET PASSWORD FROM 'old' TO 'new';
  ```

- It needs at least 8 characters. With a shorter or empty one, the first start
  stops with a line in the log.

## Server config

`config` holds [settings](https://neo4j.com/docs/operations-manual/5/configuration/configuration-settings/)
by their name in `neo4j.conf`. Yours are merged over the chart's; `null` removes
one:

| Setting | Chart's value | Why |
|---------|---------------|-----|
| `server.memory.heap.max_size` | `192m` | see [Memory](#memory) |
| `server.memory.pagecache.size` | `64m` | see [Memory](#memory); without it, the image sets 512M |
| `dbms.usage_report.enabled` | `false` | Neo4j's default sends anonymous usage data to Neo4j |
| `client.allow_telemetry` | `false` | the same for Neo4j Browser and other client applications |
| `server.directories.import` | `import` | `LOAD CSV` reads local files from this folder only; without it, any file in the container |
| `db.tx_log.rotation.retention_policy` | `2 days 2G` | the image's value: how long, and up to which size, transaction logs are kept |

```yaml
config:
  server.memory.heap.max_size: 512m
  db.transaction.timeout: 60s
```

- Quote `"OFF"`, or YAML turns it into `false`.
- A misspelt setting stops the server at start, with the setting's name in the
  log.
- `server.jvm.additional` adds one more line to the JVM flags of the image's own
  `neo4j.conf`, which the chart repeats.
- A change to `config` restarts the pod.

## Memory

The server takes its heap, its page cache and about 300 MiB more. In a test with
the chart's values and a small graph it used about 400 MiB after the start, and
up to 560 MiB after queries and 20,000 inserts and deletes. A limit of 768Mi
leaves room for that.

The heap starts small and grows to `server.memory.heap.max_size`. To take all of
it at the start, as Neo4j recommends for a busy server, set
`server.memory.heap.initial_size` to the same value.

Raise the page cache towards the size of the store files, and the heap for large
queries. Raise `resources` with them: a server whose heap and page cache don't
fit its memory limit stops at start.

## Use an existing claim

To run on data that another Neo4j 5 release wrote, name its claim, the folder in
it that holds the data (the one with `databases/` and `transactions/` in it),
and the user and group that own the files:

```yaml
persistence:
  existingClaim: data-neo4j-0
  subPath: data
podSecurityContext:
  runAsUser: 1001
  runAsGroup: 1001
  fsGroup: 1001
```

These values fit a volume from Bitnami's `neo4j` chart.

1. Stop the old server and wait until its pod is gone. A `ReadWriteOnce` claim
   doesn't stop two pods on one node from mounting it together.
2. Take a snapshot or a backup of the volume: see
   [Going back](#going-back-means-restoring-the-data).
3. Install the release.

- Databases, logins and passwords come with the volume. The Secret must exist,
  but isn't read: see [Password](#password).
- The other server's config and plugins don't come with it.
- Choose this at the first install. Setting or clearing `existingClaim` later
  changes the claim template, which Kubernetes rejects.

## Upgrades

- **Within 5.26** (5.26.35 → 5.26.x): the chart moves `appVersion` and
  `image.digest` together, from the tag's index on Docker Hub. The upgrade
  replaces the pod and keeps the volume.
- **To a newer line** (2025.x and later): read Neo4j's
  [upgrade and migration guide](https://neo4j.com/docs/upgrade-migration-guide/current/)
  first.
- **Rollout.** Every chart version restarts the pod, because the chart's version
  is a pod label. A one-replica StatefulSet deletes the old pod before it
  creates the new one, so two servers never share the volume. Clients see an
  outage from the old server's shutdown until the new one is ready.
- **After a failed start,** such as from a misspelt setting, fix the values,
  upgrade again and delete the pod. Kubernetes doesn't replace a StatefulSet's
  pod that never got ready.

### Going back means restoring the data

**Installing an older version is not a rollback.** Neo4j
[doesn't support downgrades](https://neo4j.com/docs/upgrade-migration-guide/current/):
it asks for a full rollback with a backup from before the upgrade. So take a
snapshot or a backup of the volume before every upgrade you may want to undo,
and restore it together with the older image.

In a test, 5.26.11 did start on data that 5.26.35 had written, and read all of
it: the two have the same store format, kernel version and Lucene version. That
says nothing about later versions.

## What stays fixed

These keep a release upgrading in place. Changing any of them breaks the
upgrade or loses sight of the data:

- **Names.** The StatefulSet, Service and ConfigMap are named after the release
  (`fullnameOverride` changes that), and the pod is `<release>-0`.
- **Selector** `app: <release>`, and the StatefulSet's `serviceName`, the
  release name.
- **The data volume.** The claim template is named `data`, so the created PVC is
  `data-<release>-0`. `persistence.subPath` must keep pointing at the same
  folder: with another one, the server starts empty.

Kubernetes rejects any change to a StatefulSet's spec except its replicas, pod
template, update strategy, `minReadySeconds`, `ordinals`,
`revisionHistoryLimit` and `persistentVolumeClaimRetentionPolicy`. The selector,
`serviceName` and the claim template therefore can't change once the release is
installed, which includes `persistence.existingClaim`,
`persistence.storageClass`, `persistence.size` and `persistence.accessModes`.
Resize the volume by editing the PVC, where the StorageClass allows expansion,
and leave `persistence.size` as it was. The claim template carries no labels, so
a version bump never touches it. The PVC outlives the release: `helm uninstall`
leaves it, and a new install under the same name mounts it again.

## Probes

None of them needs a login.

| Probe | Check | Timing |
|-------|-------|--------|
| startup | `GET /` on the HTTP port, the last to open | every 5 s, up to 10 minutes |
| readiness | `GET /` on the HTTP port | every 10 s, 3 failures |
| liveness | TCP connect to the Bolt port | every 10 s, 3 failures |

At a stop, the server first writes its cached changes to the volume. On slow
storage this took up to 108 seconds in a test, hence the grace period of 120.
After a hard kill, the next start recovers from the transaction logs.

## Security

- The pod runs as uid and gid `7474` (`neo4j` in the image), with
  `runAsNonRoot`, `fsGroup: 7474` (`fsGroupChangePolicy: OnRootMismatch`) and
  seccomp `RuntimeDefault`. Any other uid works too, if it owns the data.
- The container drops all capabilities, disallows privilege escalation and has a
  read-only root filesystem. Its writable paths are the data volume at `/data`,
  and an emptyDir at `/logs`, `/tmp` and `/var/lib/neo4j/conf`.
- **The password** never appears in an env value. The Secret is mounted
  read-only at `/run/secrets/neo4j` with only that key, at mode `0440`. On an
  empty volume the pod passes it to `neo4j-admin`, as an argument of that
  short-lived process. The image's own `NEO4J_AUTH` isn't used: with a slash in
  the password, it prints the password to the log and stops.
- The pod mounts no service account token.
- `enableServiceLinks` is off, and must be: the image takes every `NEO4J_*`
  variable as a setting, and Kubernetes would add `NEO4J_PORT` and others for a
  Service named `neo4j`.
- Only the two Service ports listen, both without TLS. The chart adds no
  NetworkPolicy: any pod that can reach the Service and holds a login can
  connect.

Not included: clustering, backups, plugins, metrics and TLS.
