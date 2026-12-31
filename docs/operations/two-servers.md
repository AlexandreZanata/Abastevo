# Two servers

One server holds the **primary** database and does everything. The second one
follows it: a live copy of the database, the same release, the same files. It
answers public reads now, and takes over when the first one ends or fails.

Tools: [`infra/deploy/replica`](../../infra/deploy/replica/). Edge files:
[`infra/caddy/host`](edge-cache.md#host-edge). Release agent and host check of a
pair: [agent README](../../infra/deploy/agent/README.md#two-servers).

## Who does what

| | Primary | Follower |
|---|---|---|
| Visitors | about half of them, by DNS; `admin.` and `developers.` only here | the other half |
| Database | reads and writes | live copy, read only, some milliseconds behind |
| API | everything | anonymous reads of `backend/cmd/api/testdata/split_reads.json` |
| Worker, CronJobs, registry timers | run | wait; they start with the promotion |
| Photo storage | runs | stopped; its files are copied every two minutes, except [help report attachments](backup.md#help-report-attachments). In an [external storage](photo-storage.md), if ever switched on, both use the same files and this copy is empty |
| Pages | served here | the landing, only when the primary's web tier is down; generated pages never |
| Release agent | newest signed release, backup, migrations | the release that the primary runs, after the copy has its migrations |

- **Visitors enter by both.** `abastevo.com.br`, `www.` and `api.` have two
  proxied DNS records since 2026-12-25
  ([Cloudflare](cloudflare.md#dns)). The follower's edge answers the anonymous
  reads with its own API and passes every write, signed read and page through the
  link to the primary, so an answer is the same by either door. The primary's edge
  still gives one of four of its reads to the follower.
- **Writes have one place.** Two databases that both accept writes would need
  conflict rules for every table. Nothing here needs more write capacity.
- **Nobody is promoted automatically.** With two servers neither can tell a dead
  neighbour from a broken link, and two primaries would each keep a part of the
  new writes. A person decides; the command takes seconds.
- **The copy is asynchronous.** The primary does not wait for the follower, so a
  slow link never slows a visitor. A primary that dies without warning can take
  its last moments of writes with it. A planned change loses nothing.

## The link

`link.sh PEER` keeps a TLS 1.3 connection with a pre-shared key over TCP
(stunnel, `abastevo-link.service`). Only the other server's address reaches its
ports. Services are lines of `/etc/abastevo-link/services`:

```
offer db  25432 <ClusterIP of the database>:5432
offer api 25250 127.0.0.1:30250
offer web 25251 127.0.0.1:30251
use   db  25432 10.42.0.1:15432
use   api 25250 127.0.0.1:29250
use   web 25251 127.0.0.1:29251
```

It is not WireGuard, because the provider dropped every UDP packet between the
two servers for many minutes after a copy of about 800 MB. TCP kept working.

## Settings of each server

- `/etc/abastevo-replica.env` from `replica.env.example`, and
  `/etc/abastevo-replica.key`, the replication password, equal on both. It has no
  quote (`'`), backslash, space or line break, and the names of the servers have
  only a-z, 0-9 and `_`: the tools refuse anything else before they start.
- `/etc/abastevo-sync/`: two keys that the follower uses on the primary. In
  `authorized_keys` each line has `restrict`, `from=` the other server and one
  forced command: `ionice -c3 nice -n19 rrsync -ro <files root>`, and
  `cat /var/lib/abastevo-deploy/current.json`.
- `/etc/abastevo-deploy/agent.env`: `ABASTEVO_ROLE`, `ABASTEVO_PRIMARY_STATE`,
  `ABASTEVO_SMOKE_BASE_URL=http://127.0.0.1:8081`.
- `/etc/caddy/abastevo/peers.caddy`: one of `peers/{alone,primary,follower}.caddy`,
  changed only by `replica.sh edge ROLE`.
- The API uses the database of its own server. The Secret
  `abastevo-usage-database`, key `url`, is `ANPFUEL_USAGE_DATABASE_URL`: the same
  address with both databases, own server first
  (`@abastevo-temp-db:5432,10.42.0.1:15432/`), and
  `target_session_attrs=read-write`.
- Every Secret and ConfigMap is equal on both servers. **Change it on both on the
  same day.** `abastevo-replica settings` prints a digest of each; a planned
  change refuses to start while one differs. They are in no backup: when both
  servers are lost they are lost.
- One of them is `abastevo-backup-key`, the public half of the
  [backup key](backup.md#install-the-key). The follower makes no copies, but it
  needs the key and the new backup files before it is promoted: without the key
  it would make no copy and refuse every release.
- So is every `ANPFUEL_` variable that the Deployment gives to the API and to the
  worker. A release changes only the images, so a switch is set by hand on both
  servers, and `settings` compares it too. `ANPFUEL_COINS_ENABLED`
  ([Abastevo Coins](../product/community/coins.md)) must be equal in both
  containers of both servers: with the switch on the primary only, the next change
  of the primary would turn the program off. The version of its terms is part of
  the program and needs no setting: a planned change also requires equal images.

`replica.sh`, `sync.sh` and `link.sh` are installed as
`/usr/local/sbin/abastevo-replica`, `abastevo-sync` and `abastevo-link`, by hand
after a merge.

## Add a follower

1. Host: k3s of the same version and flags with NodePorts on loopback, the host
   Caddy with its certificates and `peers/follower.caddy`, the tools and units of
   the operator with the primary's timers disabled. `/` without `discard` in
   `/etc/fstab`; `fstrim.timer` enabled. Firewall: SSH, the link ports
   for the other server, and 443 for the ranges of `cloudflare-ranges.caddy`.
2. Link, keys and settings above, on both.
3. Namespace, Secrets and ConfigMaps piped from one server to the other, never
   written to a disk or a log; manifests with the database, API and storage at 0
   replicas and the CronJobs suspended. `abastevo-regions` is too large for
   `kubectl apply`: use `create`.
4. Primary: `abastevo-replica open`. It adds the replication role, one
   `pg_hba.conf` line and a slot, and reloads; the database does not restart.
5. Follower: `abastevo-replica copy`, then API and web tier to 1.
6. Follower: `abastevo-sync`, `baseline --sha <release>` of the agent as
   `abastevo-deploy`, then its timer, the sync timer and the host check.
7. Primary: `abastevo-replica edge primary`. Undo: `edge alone`.
8. Ask the new server's own port 443 for the public paths and compare the answers
   with the primary's. Then add its [DNS records](cloudflare.md#dns).

## Every day

```sh
abastevo-replica status        # role, delay in bytes and seconds, slots
cat /var/lib/abastevo-sync/state.json
```

The slot keeps at most 8 GB for an absent follower. After that it needs a new
copy; the disk of the primary stays safe.

The follower leaves the reads by itself when its copy is more than ten minutes
old or lacks a migration. The generated pages (search, prices, stations, forum,
enforcement; the folder is `enterprise/portal`) are about 180,000 files, so a timer
run never reads them: `COPY_PORTAL=yes` copies each new release, `sync.sh --all`
copies the present one. The optional [cold archive](portal-releases.md#install-the-archive-copy-on-a-pair)
instead transfers a single compressed file and receipt per observed release.
It is off by default and never serves pages on a follower.

## Planned change of the primary

Use two distinct SSH names. The only third argument is `--check`. This
preflight never copies media, holds writes or changes roles. It must receive
both settings inventories and both release images before allowing the change.
Install the matching `replica.sh` on both hosts first. Its read-only
`identity` command requires access to PostgreSQL control information. Both
system identifiers must match. Each server must name the other as its peer,
and the standby must receive on its own physical slot with a corresponding
streaming sender on the primary. Missing evidence stops the preflight
before media transfer. Never infer a shared cluster from log positions alone.
Rehearse the order and both failure paths with
`python3 infra/deploy/replica/tests/test_switchover.py` (local fakes only).

Reads go on. Writes wait about 25 seconds: the edge answers 503 with
`Retry-After`, and the app sends its contributions again.

1. The day before: a verified daily backup outside both servers, and the owner
   within reach, who alone can [open it](backup.md#restore-a-copy).
2. New primary: `abastevo-sync --all`, twice; the second run is short.
3. Operator's computer: `switchover.sh OLD NEW --check`, then without `--check`.
   It stops the writers, copies the last photos, waits until the new database
   has the last write of the old one, promotes, turns both edges and makes the
   old server the follower. Before the promotion any failure puts everything
   back by itself. After it nothing goes back by itself.
4. Send a contribution with a photo from a phone.
5. Point `admin` and `developers` in the [DNS](cloudflare.md#dns) to the new
   primary. The other names already have both servers; until then the old edge
   forwards.
6. `abastevo-sync` on the old server, now the follower.
7. Five weeks later, if it is still the follower, delete its old copies. The
   retention of the daily ones runs only with the daily job, which is suspended
   there, and the agent keeps its newest dump until the next one, which a follower
   never makes. First see on the new primary a `daily-*` of today and, in
   `deploy-agent`, a `pre-*` dump with its `.sha256`. Then, on the old server,
   delete the `daily-*` in `/opt/abastevo-temp/backups/daily` and the dumps in
   `/opt/abastevo-temp/backups/deploy-agent`.

The way back is the same command with the names exchanged.

Each change of an edge file closes connections that are being opened at that
instant, a window of about 40 ms.

## New image of the database

Within one major version the files stay as they are: change the image and restart.
Another major version needs [another way](capacity.md#technology-choices). The
follower goes first, because a copy may be newer than its primary and not the other
way round.

Next: PostgreSQL 18.7 with PostGIS 3.7.0, about 50 security corrections. Measured
with the production data: 0.9 % more processor in the reads, 3 to 4 % in nearby. Its
C library and ICU have the versions of the present image, so no text index needs to
be built again. It lacks the geocoder extension, so migration 000541 must be live
on both servers first.

```sh
NS=abastevo-temp
NEW='postgis/postgis:18-3.7@sha256:5444531ee802df86c55f9c9b36f95b1c56b99768278c48105e9e927fe8359a7a'
kubectl -n "$NS" get statefulset abastevo-temp-db -o jsonpath='{.spec.template.spec.containers[0].image}'; echo   # keep it: the way back
kubectl -n "$NS" exec -i abastevo-temp-db-0 -- sh -c \
  'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tAc "SELECT extname, extversion FROM pg_extension"'               # plpgsql and postgis only
k3s crictl pull "$NEW"
kubectl -n "$NS" set image statefulset/abastevo-temp-db postgres="$NEW"
kubectl -n "$NS" rollout status statefulset/abastevo-temp-db --timeout=300s
```

1. The day before: a verified daily backup outside both servers, as in the
   planned change.
2. The follower: the commands above, then `abastevo-replica status` until the
   delay is back to seconds. Leave it like that for a day.
3. The primary, with the release agent held. Public reads come from memory and
   from the follower meanwhile; writes fail for the time of a restart, 24 seconds
   when the database was killed in the [drill](capacity.md#when-something-fails).
4. In the repository, the next release names the same image in every file that
   `git grep -l 60f6ad1d21ea` finds. The backup and the registry jobs may run the
   tools of 18.6 until then. The registry job never downloads its image: keep the
   old one on the host, and pull the new one on both before that release.

- **Risk.** Low, except for one command: do not run `ALTER EXTENSION postgis
  UPDATE` yet. The 3.7 library serves the installed 3.6 functions.
- **Check.** `SELECT version()` answers 18.7 on both, `abastevo-replica status`
  shows a streaming follower, and one nearby search, one name search and one
  contribution work.
- **Way back.** The same `set image` with the image kept in the first command. It
  works until `ALTER EXTENSION postgis UPDATE` runs; run that after a week, on the
  primary only.

## The primary died

If the primary has been isolated and its final portal state is independently
available, a follower with the cold copy enabled can [restore the generated
pages](portal-releases.md#use-the-cold-copy-during-takeover) before takeover.
The sudden loss of the primary together with its disk is not covered by that
copy: the final state cannot be proven, so leave the portal to the worker.

On the follower:

```sh
abastevo-replica takeover
```

It refuses while the other server answers. Then delete the
[DNS records](cloudflare.md#dns) of the dead server and point `admin` and
`developers` here. Without a verified copy the
worker builds the generated pages again from the database, about 25 minutes:
until then `/consultar/`, `/precos/`, `/postos/` and `/forum/` answer 503 with
`Retry-After`, so that search engines and the CDN keep what they have, and the
release agent refuses a new release, because its smoke asks for them.
**Never start the old database again as it was**: empty its directory and run
`abastevo-replica copy` there.

Lost: writes that had not reached the copy, normally milliseconds, photos of the
last two minutes and the attachments of help reports. If both servers are gone,
the owner opens the newest copy and you use [recovery](recovery.md).

## Leave a server

1. Change the primary and keep the old server as the follower for two weeks. Then
   delete its [DNS records](cloudflare.md#dns).
2. Restore one backup of the new server in a test. The owner opens it.
3. New server: `abastevo-replica edge alone`; drop the slot with
   `abastevo-replica close`.
4. Old server: stop `abastevo-link`, delete the keys, Secrets and data of
   Abastevo.
5. The remaining server is alone: until a new follower exists, a loss of its disk
   costs up to a day of writes.

## Rehearsed

2026-12-22, a restored copy of the production data on both servers, with 25
reads and 5 writes per second from outside the change:

| Exercise | Reads | Accepted writes found after it | Writes held |
|---|---|---|---|
| Planned, first server to second | 1 950 of 1 950 | 256 of 256 | 28 s |
| Planned, back | 1 945 of 1 950 | 273 of 273 | 25 s |
| Planned, back, final tools | 1 950 of 1 950 | 281 of 281 | 23 s |
| A step failed before the promotion | all | all | undone by itself, 28 s |
| Primary killed without warning | 1 875 of 1 875 | 267 of 267 | 8 s after the command |

The first copy of 1.4 GB took 37 to 67 seconds. In production the second server
follows and answers a quarter of the public reads since 2026-12-23; both gave the
same 43 answers. Since 2026-12-25 visitors also enter by the second one: 136 of
136 public paths had the same status at both doors, and 810 requests from three
networks had no error. A read sent through the link takes about 7 ms more. The change of
the primary has not been done in production.
