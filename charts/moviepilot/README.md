# moviepilot

[MoviePilot](https://github.com/jxxghp/MoviePilot) — a media automation tool
(subscriptions, search, organizing). Packaged from the
[jxxghp/moviepilot-v3](https://hub.docker.com/r/jxxghp/moviepilot-v3) image and
built on the shared [`common`](../common) library chart.

## Install

```bash
helm repo add kr4t0n https://kr4t0n.github.io/helm-charts
helm repo update
helm install moviepilot kr4t0n/moviepilot -n moviepilot --create-namespace
```

Then open the web UI:

```bash
kubectl -n moviepilot port-forward svc/moviepilot 8080:8080
# http://127.0.0.1:8080
```

## Configuration

| Key | Description | Default |
|---|---|---|
| `image.repository` | Image | `jxxghp/moviepilot-v3` |
| `image.tag` | Tag and index digest (empty ⇒ chart `appVersion`) | `3.3.10`, by digest |
| `strategy` | Deployment update strategy | `{type: Recreate}` |
| `service.port` | Web UI port | `8080` |
| `persistence.size` | Config volume (`/config`) size | `4Gi` |
| `persistence.storageClass` | StorageClass (empty ⇒ cluster default) | `""` |
| `extraEnvs` | Extra env vars (e.g. `TZ`) | `[]` |
| `existingSecret.{enabled,name}` | Load env vars from a Secret | disabled |
| `extraVolumes` / `extraVolumeMounts` | Mount a media library | `[]` |
| `ingress.*` | See [`common`](../common) (className / hosts / tls) | disabled |

See [`values.yaml`](./values.yaml) for the full list.

## Notes

- **Persistence** creates one PVC, `<release>` (`/config`, config + data,
  `4Gi`). V3 caches its browser (CloakBrowser) on it too, in
  `/config/.browser/cloakbrowser`, unless `CLOAKBROWSER_CACHE_DIR` points
  elsewhere.
- **Image version**: `image.tag` pins the `moviepilot-v3` 3.3.10 index (amd64
  and arm64) by digest. Not the `moviepilot-v3t` free-threaded build, which upstream calls
  experimental. Chart 0.6.1 and older ran the `moviepilot-v2` image; see
  [Upgrading from V2](#upgrading-from-v2).
- **Update strategy**: `Recreate`, so the old pod stops before the new one
  starts. The pod is a singleton on ReadWriteOnce volumes, and two MoviePilot
  pods must never run on one `/config`.
- **AI agent**: off by default. Add `AI_AGENT_ENABLE: "false"` to `extraEnvs`
  to pin it off: V3 reads the process environment ahead of `/config/app.env`,
  and its web settings refuse to change a value the environment sets.
  CVE-2026-77931 (the agent's command tool) is not fixed in V3: the advisory
  covers MoviePilot through 3.1.5 and names no fixed version.
- **Admin password**: V3 ignores `SUPERUSER_PASSWORD` and keeps the password
  hash in its database. Existing V2 accounts carry over.
- **Time zone**: set `TZ` via `extraEnvs`.

## Upgrading

- **To 0.6.9 (MoviePilot 3.3.6 → 3.3.10):** the first 3.3.10 start adds 3
  Alembic revisions (head `ce71a8c5df04` → `9b7c4d2e1f60`: `f3a7c1d9e2b4`
  adds nullable episode-rule columns on `transferhistory`, `a4c9e2f1b8d3`
  creates the `mediaserverfavorite` table, and `9b7c4d2e1f60` backfills
  independent agent permissions for existing local accounts and approved
  channel authorizations). `9b7c4d2e1f60`'s `downgrade()` keeps granted
  permissions and its migration marker, and older releases refuse to start on
  a revision they don't know, so going back to 0.6.8 or older requires
  restoring a pre-upgrade database backup (see 0.6.6 below; coming from 0.6.5
  runs 9 migrations total, and from 0.6.5 or older the 0.6.8
  notification-template note below applies). Code/update downloads and GitHub-token requests now
  verify HTTPS certificates (`verify=True`): any deployment behind a
  TLS-inspecting proxy (`PROXY_HOST`) or a private-CA `GITHUB_PROXY` mirror
  must set both `REQUESTS_CA_BUNDLE` (sync) and `SSL_CERT_FILE` (async) in
  `extraEnvs`, pointing to a bundle that includes both public and private CAs
  (writing them only to `/config/app.env` is not enough). `PLUGIN_MARKET`'s
  built-in default grows from 112 to 116 repositories (set `PLUGIN_MARKET` in
  `extraEnvs` to pin a fixed list), and `BIG_MEMORY_MODE` now automatically
  falls back to the standard memory profile whenever the container's cgroup
  memory limit is below 4 GiB.
- **To 0.6.8 (MoviePilot 3.3.5 → 3.3.6):** the first 3.3.6 start adds 2
  Alembic revisions (head `c7e0a3f5b912` → `ce71a8c5df04`: `d46f3b90ce27`
  adds an index on `subscribeactivity`, and `ce71a8c5df04` the nullable column
  `mediaserveritem.title_initial`), and 3.3.5 refuses to start on a revision
  it doesn't know, so the way back to 0.6.7 is a copy of the database taken
  before the upgrade (see 0.6.6 below). Coming from 0.6.5 or older, the
  template rewrite `f2a6c8e1d903` runs in its 3.3.6 form: it keeps each custom
  `title` and `text` that passes validation, drops legacy `rich_message` and
  fields that fail, and logs only which field failed and why, not the old
  text. So back up any custom notification templates first.
- **To 0.6.7 (MoviePilot 3.3.4 → 3.3.5):** no new database revisions (the
  head stays `c7e0a3f5b912`), so 0.6.6 still starts on a 3.3.5 database.
  Coming from 0.6.5 or older, the 0.6.6 notes below apply too.
- **To 0.6.6 (MoviePilot 3.3.3 → 3.3.4):** the first 3.3.4 start migrates the
  database one way (4 new Alembic revisions, head `9b7a2e4c6d81` →
  `c7e0a3f5b912`; the template rewrite `f2a6c8e1d903` and the merge
  `c7e0a3f5b912` refuse to downgrade, and 3.3.3 refuses to start on a
  revision it doesn't know). Back up the database before upgrading (e.g.
  `/config/user.db` on the default SQLite with no MoviePilot pod running, or
  set `DB_BACKUP_ENABLE: "true"` to copy it to `/config/database_backup`
  before migrating), and back up any custom notification templates first:
  `f2a6c8e1d903` converts compatible plain templates in place and resets
  legacy Markdown (`rich_message`) or unparseable custom templates to
  defaults (logging the pre-upgrade text at `ERROR`).
- **To 0.6.5 (MoviePilot 3.2.6 → 3.3.3):** the first 3.3.3 start migrates the
  database one way. Several of the new schema revisions refuse to downgrade,
  and 3.2.6 won't start on a database revision it doesn't know, so the way
  back to 0.6.4 is a copy of the database taken before the upgrade. Take one
  with no MoviePilot pod running (`/config/user.db` on the default SQLite), or
  set `DB_BACKUP_ENABLE: "true"` so MoviePilot copies it to
  `/config/database_backup` before migrating (off by default). Channels that
  inherited the global auto-download setting come out of the migration with it
  off; turn it back on per channel.
- **To 0.6.4:** the chart no longer creates `<release>-playwright`. V3 never
  writes to `/moviepilot/.cache/ms-playwright`; its browser cache is on the
  config volume. Upgrading makes Helm delete the PVC. If its PersistentVolume's
  reclaim policy is `Retain`, the PV and its storage stay behind, to delete by
  hand. To keep the volume (say, for a plugin that launches Playwright's own
  Chromium), add it back before upgrading:

  ```yaml
  persistence:
    volumes:
      playwright:
        mountPath: /moviepilot/.cache/ms-playwright
        size: 1Gi
  ```

## Upgrading from V2

Chart 0.6.2 moves the image from `jxxghp/moviepilot-v2` (2.15.6, the last V2
release) to `jxxghp/moviepilot-v3`. V3 keeps the same `/config` and database,
but its first start migrates the database schema in place, and V2 can't read
it afterwards. Rolling the release back alone doesn't undo that, so:

1. **Back up the config volume first**, `<release>` (`/config`), with no
   MoviePilot pod running, and check that the copy is complete before V3
   starts. A Longhorn snapshot of a detached volume completes only once the
   volume is attached again. The V2 release's `<release>-playwright` holds only
   V2's Chromium download, and this chart deletes it (see
   [Upgrading](#upgrading)).
2. **Never run V2 and V3 on one `/config`.** Keep this chart's `Recreate`
   default, or scale the Deployment to 0 before the upgrade. A release that
   overrides `strategy` with `RollingUpdate` starts V3 next to V2.
3. **Don't count on V3's own copy.** V3 copies the database to
   `/config/database_backup` before a migration only when `DB_BACKUP_ENABLE` is
   `"true"`, and it defaults to false. That copy sits on the same volume, so it
   doesn't replace the backup in step 1.
4. **The way back is that backup.** Scale V3 to 0, restore the config volume,
   then roll back to the V2 chart. With Longhorn, a backup restores only into a new
   volume, which you bind in place of the claim; a snapshot revert keeps the
   existing volume.

Upstream's guide covers plugins, sites and the checks to run after the switch:
[V3 切换说明](https://wiki.movie-pilot.org/zh/upgrade) and
[docs/v2-to-v3-overview.md](https://github.com/jxxghp/MoviePilot/blob/v3/docs/v2-to-v3-overview.md).
