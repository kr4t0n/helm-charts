# clickhouse

[ClickHouse](https://clickhouse.com) server from the official
[`clickhouse/clickhouse-server`](https://hub.docker.com/r/clickhouse/clickhouse-server)
image, on the 26.8 LTS line and pinned by digest. One release runs one server: a
StatefulSet with one replica, a Service and a ConfigMap. There is no Keeper, no
replication and no Ingress. The templates are this chart's own; names, labels
and the image reference come from the [`common`](../common) library's helpers.

## Prerequisites

- A Secret in the release's namespace that holds the admin password, under the
  key `clickhouse-password` (`auth.passwordKey`). The chart never creates one.
  For example:

  ```bash
  umask 077
  openssl rand -base64 24 | tr -d '\n' > password
  kubectl -n db create secret generic clickhouse-auth \
    --from-file=clickhouse-password=password
  rm password
  ```

- On amd64, a node whose CPU has AVX2. ClickHouse's default build needs it since
  26.6.

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install clickhouse kr4t0n/clickhouse -n db \
  --set auth.existingSecret=clickhouse-auth
```

Clients in the cluster connect to `clickhouse.db.svc`, on port 8123 (HTTP) or
9000 (native). To open a client in the pod as `auth.username`, which asks for
the password:

```bash
kubectl -n db exec -it clickhouse-0 -- clickhouse-client --password
```

For another login, add `--user <name>`.

## Values

| Key | Description | Default |
|-----|-------------|---------|
| `image.repository` | Image | `clickhouse/clickhouse-server` |
| `image.tag` | Tag (empty ⇒ chart `appVersion`); set `image.digest` with it | `""` |
| `image.digest` | Index digest of the tag, all architectures (empty ⇒ pull by tag) | the 26.8.79.8 index |
| `image.pullPolicy` | Pull policy | `IfNotPresent` |
| `auth.username` | Admin login; letters, digits, `_` and `-` | `default` |
| `auth.existingSecret` | Secret holding its password | **required** |
| `auth.passwordKey` | The password's key in that Secret | `clickhouse-password` |
| `config` | XML elements for the server config, see [Server config](#server-config) | `""` |
| `service.type` | Service type | `ClusterIP` |
| `service.httpPort` / `service.nativePort` | Service ports | `8123` / `9000` |
| `persistence.existingClaim` | Mount this claim instead of creating one | `""` |
| `persistence.subPath` | Folder of the volume that holds the data (empty ⇒ its root) | `""` |
| `persistence.storageClass` | StorageClass of a created claim (empty ⇒ cluster default) | `""` |
| `persistence.size` | Size of a created claim | `8Gi` |
| `persistence.accessModes` | Access modes of a created claim | `[ReadWriteOnce]` |
| `podSecurityContext` / `securityContext` | Pod and container security contexts, verbatim | see [Security](#security) |
| `probes.{startup,readiness,liveness}` | Probes, verbatim | see [Probes](#probes) |
| `terminationGracePeriodSeconds` | Time for a clean shutdown | `60` |
| `resources` | Requests and limits | `{}` |
| `extraEnvs` | Extra env vars for the server | `[]` |
| `extraVolumes` / `extraVolumeMounts` | Extra volumes | `[]` |
| `podAnnotations`, `imagePullSecrets`, `priorityClassName`, `nodeSelector`, `tolerations`, `affinity` | Pod settings | unset |

**`image.tag` and `image.digest` go together.** With a digest set, the digest
decides what is pulled and the tag is only a label. Setting `image.tag` alone
therefore keeps running the chart's default image. Set both, or set
`image.digest` to `""` to pull by tag.

## Admin login

- The image's entrypoint creates the login at every start, from
  `auth.username` and the password file. Unlike a login made in SQL, it isn't
  stored in the database: after the Secret changes, restart the pod to use the
  new password.
- It has every privilege except managing named collections, and may create
  users and grants in SQL (`access_management`). Give each application its own
  login. Those are stored on the data volume, in `access/`.
- With any name but `default`, the image's built-in `default` login, which has
  no password, is removed. With `default`, that login gets the password.
- An empty password in the Secret stops the pod at start, with a line in its
  log. The entrypoint alone would start a server whose admin login takes no
  password.

## Server config

The chart's own settings (`config.d/10-chart.xml`) make the server listen on
all addresses, log to the container's output at level `information`, and turn
off the MySQL, PostgreSQL and interserver ports. The elements in `config` go
into a second file that is merged after it, so they win. Leave out the
surrounding `<clickhouse>` tag. A change to `config` restarts the pod.

ClickHouse logs its own activity to tables in the `system` database, which grow
on the data volume even while no client is connected. To turn some of them off:

```yaml
config: |
  <asynchronous_metric_log remove="1"/>
  <background_schedule_pool_log remove="1"/>
  <metric_log remove="1"/>
  <query_log remove="1"/>
  <text_log remove="1"/>
  <trace_log remove="1"/>
```

After a crash or an internal error, the server sends an anonymized report to
ClickHouse, as the image does by default. To turn that off, add
`<send_crash_reports><enabled>false</enabled></send_crash_reports>`.

## Use an existing claim

To run on data that another ClickHouse release wrote, name its claim, the
folder in it that holds the data (the one with `metadata/` and `store/` in it),
and the user and group that own the files:

```yaml
persistence:
  existingClaim: data-clickhouse-shard0-0
  subPath: data
podSecurityContext:
  runAsUser: 1001
  runAsGroup: 1001
  fsGroup: 1001
```

These values fit a volume from Bitnami's `clickhouse` chart.

1. Read ClickHouse's changelog for every version between the two.
2. Stop the old server and wait until its pod is gone. A `ReadWriteOnce` claim
   doesn't stop two pods on one node from mounting it together.
3. Take a snapshot or a backup of the volume: see
   [Going back](#going-back-needs-the-old-data).
4. Install the release.

- The databases and the logins created in SQL come with the volume. The admin
  login doesn't: it comes from `auth`.
- Choose this at the first install. Setting or clearing `existingClaim` later
  changes the claim template, which Kubernetes rejects.
- Older servers save a processed copy of their config in
  `preprocessed_configs/` on the volume, and `users.xml` in it can hold their
  admin password in clear text. This chart mounts an in-memory folder over it,
  which hides the old copy but doesn't delete it. Use a new password, or delete
  the copy.

## Upgrades

- **Within 26.8** (26.8.79.8 → 26.8.x): the chart moves `appVersion` and
  `image.digest` together, from the tag's index on Docker Hub. The upgrade
  replaces the pod and keeps the volume.
- **To a newer line:** read the changelog's "Backward Incompatible Change"
  sections for every version in between. When the two are more than a year
  apart, [ClickHouse's guide](https://clickhouse.com/docs/operations/update)
  recommends an upgrade with downtime, which a single server always has, or a
  stop at a version in between.
- **Rollout.** Every chart version restarts the pod, because the chart's version
  is a pod label. A one-replica StatefulSet deletes the old pod before it
  creates the new one, so two servers never share the volume. Clients see an
  outage from the old server's shutdown until the new one is ready.

### Going back needs the old data

**Installing an older version is not a rollback.** A newer server writes and
merges data in formats an older one can't read. The older server still starts
normally, sets those parts aside and answers queries without them, with no error
to the client. In a test from 25.7.5 to 26.8.79.8 and back, 100 rows inserted
on 26.8 were missing on 25.7.5. So were all 9,000 rows of a table that 26.8 had
only merged, which ClickHouse does in the background without any new writes.

So take a snapshot or a backup of the volume before every upgrade you may want
to undo, and restore it together with the older image.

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

All three ask `GET /ping` on the HTTP port, which needs no login.

| Probe | Timing |
|-------|--------|
| startup | every 5 s, up to 10 minutes |
| readiness | every 10 s, 3 failures |
| liveness | every 10 s, 3 failures |

## Security

- The pod runs as uid and gid `101` (`clickhouse` in the image), with
  `runAsNonRoot`, `fsGroup: 101` (`fsGroupChangePolicy: OnRootMismatch`) and
  seccomp `RuntimeDefault`. Any other uid works too, if it owns the data.
- The container drops all capabilities, disallows privilege escalation and has
  a read-only root filesystem. Its writable paths are the data volume at
  `/var/lib/clickhouse` and emptyDirs at `/tmp`, `/etc/clickhouse-server/users.d`
  and `/var/lib/clickhouse/preprocessed_configs`.
- **The password** is read from a file, never from an env value. The Secret is
  mounted read-only at `/run/secrets/clickhouse` with only that key, at mode
  `0440`. The entrypoint and the server each write a copy in clear text, to the
  last two emptyDirs above. Those are in memory, so the password never reaches
  the data volume or its backups.
- **Client history.** `clickhouse-client` in the pod saves the statements you
  type, passwords in them included, in clear text to
  `/tmp/.clickhouse-client-history` (`CLICKHOUSE_HISTORY_FILE`). That file isn't
  on the data volume, and it is deleted with the pod.
- The pod mounts no service account token and gets no service link env vars.
- The chart adds no NetworkPolicy: any pod that can reach the Service and holds
  a login can connect.

Not included: Keeper, replication, backups, metrics and TLS.
