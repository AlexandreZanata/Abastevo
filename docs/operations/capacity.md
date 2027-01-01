# Capacity and scaling

What one shared VPS (4 vCPUs, 16 GB, other projects beside it) serves, which
settings make it so, and what to change first when it is not enough. Figures
come from the production host with a restored copy of the production data and
the production limits: API 2 CPU / 1 GiB, database 1 CPU / 1 GiB. The load tool
runs on the same host and takes part of the same processors.

## Measured

### The API and the web tier

24 public routes of the site and the app in one realistic mix, no edge cache,
the load starting right after a restart of the API. The requests went straight
to the two services, without the host Caddy in front of them. "Before" had one
processor for the API and "now" has two, so not all of the gain comes from the
code:

| Requests per second | Before, slowest 5 % | Now, slowest 5 % | Now, refused |
|---|---|---|---|
| 1 500 | 229 to 366 ms | 6 ms | 0 |
| 2 000 | 5 535 ms, 28 % not sent in time | 8 ms | 0 |
| 3 000 | 4 447 ms, half not sent in time | 31 to 388 ms | 0 |
| 4 000 | 4 447 ms, more than half not sent in time | 49 to 160 ms | 0 |
| 5 000 | not reached | 71 to 1 334 ms | 0, 0 and 317 in three runs |

- **Long run.** 700 requests per second for five minutes, 210 000 requests: none
  failed, and the API stayed at 171 MiB. The slowest 5 % took 6 ms instead of
  167 ms, the slowest 1 % 62 ms instead of 1 780 ms. Other work on the disk
  overlapped the older run, so that comparison is not a fair one.
- **Breaking point.** About 5 000 requests per second without the host Caddy,
  less with it (next section). The first limit is the processor of the host, not
  the database.
- **Stolen processor time.** The provider takes 10 % of the processors in the
  median second and up to 71 % in the worst. In one jump from 200 to 4 000
  requests per second this coincided with 2 236 refusals; the next stage was
  clean again. No setting of ours removes it.
- **After an overload** the old release refused or lost most requests of the
  following stage. The present one answers normally within seconds, because a
  full room answers 503 at once instead of letting work pile up.

### With the host Caddy, on each of the two servers

What a visitor's request really passes except TLS and the CDN, one run of 10 to
12 seconds each, with the same limits, no request refused unless stated. The two
rows with "three of four reads" are how production runs since 2026-12-23. The follower is the server of
[two servers](two-servers.md), with the same 4 vCPUs and 16 GB on paper:

| Load | Present server, slowest 5 % | Second server, slowest 5 % |
|---|---|---|
| All 24 routes, 1 000 a second | 6 ms | not measured |
| All 24 routes, 2 000 a second | 22 ms | not measured |
| All 24 routes, 3 000 a second | half not sent in time | not measured |
| All 24 routes, 2 000 a second, three of four reads kept here | 78 ms | answers the fourth |
| All 24 routes, 3 000 a second, three of four reads kept here | 2 365 a second answered, one in five not sent in time | answers the fourth |
| 13 public API reads, 2 000 a second | 10 ms | 3 ms |
| 13 public API reads, 3 000 a second | 54 ms | 5 ms |
| 13 public API reads, 4 000 a second | not measured | 9 ms |
| 13 public API reads, 6 000 a second | not measured | 127 ms |
| 13 public API reads, 7 000 a second | not measured | 746 of 52 386 refused |

- **Both at once** answered 7 400 public API reads a second, 2 440 and 4 970,
  none refused. The present server was at its limit.
- **The host Caddy is a real cost**: about one processor for 3 000 requests a
  second, as much as the API. A share of the reads sent on to the second server
  from the first one's edge therefore helps little: in the mix of all routes it
  moved the limit from about 2 000 to about 2 400 a second. Two edges, each with
  its own visitors, give the sum above.
- **The second server is the faster one.** The provider took 1 to 7 % of its
  processors during these runs, against 6 to 34 % on the present server, which it
  shares with other projects.
- **People.** A person who is browsing causes roughly one request every 5 to 10
  seconds; that is an estimate from the screens, not a measurement. 2 000
  requests per second are then 10 000 to 20 000 people at the same moment. The
  measured peak of the live service is under 4 requests per second.

### Both servers with visitors of their own

Since 2026-12-25 visitors enter by both servers
([DNS](cloudflare.md#dns)). Measured that day with a second copy of the real
edge file on each server, this time with TLS, and with the load tool on the same
processors, so these figures are lower than the ones above. 22 routes of the site
and the app in one mix, without the CDN cache:

| Load | First server (primary), slowest 5 % | Second server, slowest 5 % |
|---|---|---|
| Alone, 1 000 a second | 13 ms | 11 to 24 ms |
| Alone, 1 500 a second | one in four not sent in time | not measured |
| Alone, 2 000 a second | not measured | 10 ms |
| Alone, 3 000 a second | not measured | one in four not sent in time, 184 refused |
| **Both at once, 1 000 and 1 500 a second** | **25 ms, none refused** | **15 ms, none refused** |
| Both at once, 1 200 and 2 000 a second | two in five not sent in time | 1 816 ms, 4 % not sent in time |

- **2 500 a second together** without an error, in one run of 20 seconds. The
  primary gives way first: 28 % of what the second server receives in this mix
  (pages, forum and community) goes on to it through the link.
- **The CDN cache takes most of that part away.** Pages and public reads answer
  from Cloudflare for one to five minutes, so during a wave the servers mostly see
  "nearby", the forum, the community and signed requests.
- **Right after a release both are weaker.** For about 20 minutes the worker of
  the primary writes the public pages again with half a processor: 1 000 a second
  then took 373 ms instead of 13 ms. In the first two minutes after its API
  restarted the second server took 222 ms at 2 000 a second instead of 10 ms.

"Nearby" is never cached, because it carries the reader's position. It is
answered from an index in memory. Repeated reads come from the
[in-process cache](edge-cache.md#in-process-shared-cache).

## Price history

Rehearsed on the second server with a restored daily copy, the production
limits (database 1 CPU / 1 GiB, API 2 CPU / 1 GiB, importer half a CPU) and the
real ANP files, on 2026-12-23. The readers asked for 3 000 surveyed stations.
Rules: [ANP ingestion](../backend/anp-ingestion.md#weekly-price-history).

| | With 10 weeks, production release | With 120 weeks, this version |
|---|---|---|
| Price rows | 221 970 | 2 129 081 |
| Database | 1.34 GB | 2.21 GB |
| Daily dump | 204 MB | 286 MB, 28 s |
| 6 public price and station reads, 1 500 a second | slowest 5 % 1.7 ms | three runs: 1.7 to 2.5 ms |
| Current price and history only, 3 000 a second | slowest 5 % 1.5 ms, slowest 1 % 2.2 ms | seven of nine runs: 1.5 to 2.1 ms, 2.1 to 5.5 ms |
| Database processor in that last run | 0.14 | 0.14 to 0.20 |
| Rankings of a city or state, mostly not in memory, 50 a second | slowest 5 % 1 244 ms, first run of a new database | three runs: 22 to 108 ms |

No request of the table was refused. Two of the nine runs were slower: the
slowest 1 % took 175 ms in one and 905 ms in the other, where the load program
also gave up sending 1 146 of 90 000 requests. In the first of them the provider
took up to 57 % of the processor for some seconds; it was not recorded in the
other.

- **Import.** 120 weeks took 257 seconds, 2.1 seconds for the median week with
  its download, 83 MiB of memory. Meanwhile 300 reads a second had no error;
  their slowest 1 % took 4 ms and the slowest one 0.8 s. An earlier rehearsal
  took 297 seconds, with 46 ms and 2.1 s.
- **Migration.** 6 seconds with the start of its pod, while 300 reads a second
  had no error and their slowest 1 % took 3 ms. The previous release then served
  the new schema during the whole import, so an automatic rollback stays possible.
- **Weekly comparison.** 36 891 rows from a year of prices in 5 to 7 seconds, once
  after each publication. A request reads finished rows by key.
- **Why current prices stayed cheap.** The read used to visit every week of a
  station; with 104 weeks that cost four times more and 3 000 requests a second
  were refused in part. It now starts at the newest row.
- **A ranking that is not in memory** costs about 10 ms of database, before and
  after. It is the first thing to fill the processor of the database.
- **Correctness.** A second program, without code in common, read 108 ANP sheets:
  1 903 203 prices, 233 885 city averages and the stations of 39 165 city weeks
  were identical, and 36 889 of 36 891 comparisons; the other two differ by
  0.001 BRL of rounding.

## Community feed and summary

Both answer `no-store` and no `304`, on purpose. Measured on 2026-12-23:

| | Feed, 20 items | City summary |
|---|---|---|
| Production, São Paulo and Sinop, sent gzipped | 178 to 179 B, no item yet | 128 B, no item yet |
| Seeded city of 1 500 priced stations, 7 fuels: body, gzipped | 9.7 KB, 1.0 KB | 2.5 KB, 0.34 KB |
| Same seed: database read, median and slowest 5 % of 100 | 13 to 14 ms, 19 to 21 ms | 18 ms, 22 ms |
| Answer from the in-process cache, in a test without a network | 7 to 17 µs | 5 µs |

The seeded times come from a shared development computer: read them as an order
of magnitude. The [in-process cache](edge-cache.md#in-process-shared-cache) holds
each answer for 5 s, so one city and filter reaches the database at most once in
that time, unless a write empties the cache.

A `304` would save at most the body above, and today nobody would ask for one:
Android configures no HTTP cache and the iPhone app sets none, so neither sends
`If-None-Match`. It would also need:

- another cache header than `no-store`: the shared `304` path accepts only
  `public` answers, which lets browsers and the CDN store a copy, and a price
  removed by moderation could then be served from it;
- an entity tag that leaves out `generated_at` and `next_cursor`, both new on
  every render. A client that kept the old body would keep a cursor that expires
  after 15 minutes.

Look again when an app keeps these answers and revalidates them.

## When something fails

Drills on the same copy, with 200 requests per second arriving:

| Failure | What readers saw | Back by itself |
|---|---|---|
| API restarted by a release | nothing | no gap |
| API process killed | 9 of 9 000 requests lost, others waited up to 4 s | 3 s |
| Worker killed | nothing; the running job was finished later | yes |
| Photo storage killed or unreachable for 30 s | nothing on pages and prices | yes |
| Database killed | about half the answers came from memory, the rest failed | 24 s |
| Database frozen, stopped or unreachable for 30 to 60 s | answers from memory for the first seconds, then most failed | within seconds of its return |
| Database disk full | reads went on, writes failed | when space returned |
| 20 000 jobs in the queue | nothing; the slowest 5 % took 30 ms | yes |
| Release that crashes, hangs, does not exist or fails its last check | nothing; the previous images stayed or came back within 36 s | yes |

While the only database is away most pages fail. With a [second
server](two-servers.md) its live copy goes on answering the public reads.

## Database settings

Kept in the data directory with `ALTER SYSTEM`, so they survive a restart and a
new pod. A database restored from a dump starts without them.

| Setting | Value | Why |
|---|---|---|
| `shared_buffers` | `256MB` | The hot tables fit; the pod limit is 1 GiB. Needs a restart |
| `random_page_cost` | `1.1` | The disk is an SSD; the default avoids useful indexes |
| `jit` | `off` | Requests are short; compiling a plan costs more than running it |
| `wal_compression` | `lz4` | 42 % less write-ahead log for small writes, 12 % less for the weekly import, about 545 MB a day without it. The link to the [follower](two-servers.md) carries that log, and its slot may hold 8 GB of it. Set it with the steps below |
| `log_min_duration_statement` | `500ms` | Nothing else tells which query is heavy in production. Set it with the steps below |
| `log_parameter_max_length` | `0` | Keeps the values of a query out of that log |

```sql
ALTER SYSTEM SET shared_buffers = '256MB';
ALTER SYSTEM SET random_page_cost = 1.1;
ALTER SYSTEM SET jit = off;
ALTER SYSTEM SET wal_compression = 'lz4';
ALTER SYSTEM SET log_parameter_max_length = 0;
ALTER SYSTEM SET log_parameter_max_length_on_error = 0;
ALTER SYSTEM SET log_min_duration_statement = '500ms';
```

`ALTER SYSTEM RESET <name>` returns to the default.

### Count the rows that the new checks refuse

Before the merge of the release that brings migrations 000542 and 000571 to 000576.
A merge installs itself, and one stored row in another form stops it at 000542 or
at 000574. The version that serves stays, but from 000571 on it cannot change such
a row either. On the follower, or on the primary when that one is away (`NS`,
`DBPOD`, `OWNER_USER` and `DB_NAME` as in [monitoring](monitoring.md)):

```sh
kubectl -n "$NS" exec -i "$DBPOD" -- env \
  PGOPTIONS='-c default_transaction_read_only=on -c row_security=off -c statement_timeout=300000' \
  psql -X -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 \
  < infra/db/vocabulary-count.sql
```

- **Risk.** Low: one statement that only reads, once through the 0.6 GB of
  `registry_assertions`. It shows counts, never a row.
- **Check.** Twelve lines, each with 0. No program writes another form, so a zero
  stays a zero until the release.
- **If a count is not 0,** do not merge. The line names the check, and so the
  table. A migration that corrects those rows goes into the same release, with a
  free number before 000542 for `directory_stations` and before 000571 for the others.
- **Way back.** None is needed: nothing changes.

### Compress the log of writes and record slow queries

On each server, the follower first: `ALTER SYSTEM` writes a file and is allowed
on a read-only copy. Variables as in the
[session](enterprise-activation.md#0-session-root-on-the-vps-host) and the
[pre-flight](enterprise-activation.md#1-pre-flight-read-only) of the activation.

```sh
db() { kubectl -n "$NS" exec -i "$DBPOD" -- psql -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 "$@"; }
db -c "ALTER SYSTEM SET wal_compression = 'lz4'" \
   -c "ALTER SYSTEM SET log_parameter_max_length = 0" \
   -c "ALTER SYSTEM SET log_parameter_max_length_on_error = 0" \
   -c "ALTER SYSTEM SET log_min_duration_statement = '500ms'" \
   -c "SELECT pg_reload_conf()"
```

- **Risk.** Low: a reload, no restart and no lock. Compressing costs a little
  processor on each write. The log keeps the text of a query, so a value typed
  into the text of a query by hand is recorded when it takes longer than 500 ms.
  The programs send values apart from the text.
- **Check.** `db -c "SELECT name, setting, pending_restart FROM pg_settings WHERE
  name IN ('wal_compression', 'log_min_duration_statement', 'log_parameter_max_length')"`
  answers `lz4`, `500`, `0` and `f`. After `db -c "SELECT pg_sleep(0.6)"`,
  `kubectl -n "$NS" logs "$DBPOD" --since=1m | grep duration` shows that line.
  A line with `Parameters:` below a `duration` line means a wrong setting.
- **Way back.** `ALTER SYSTEM RESET` of the four names and `SELECT pg_reload_conf()`.

### Rebuild the indexes of the job queue

An index does not shrink when its rows leave. On 2026-12-30 those of `job_queue`
took 131 MB for 87 000 rows. A synthetic queue of that size went from 124 to 15 MB
in 0.4 s, while a worker went on with 394 jobs, the longest in 2 ms. It frees
disk; no query got faster. Once is enough: finished schedules are removed in small steps.
On the primary only, and not while a release or the daily backup runs:

```sh
db -c "SET lock_timeout = '5s'" -c "SET statement_timeout = 0" -c "REINDEX TABLE CONCURRENTLY job_queue"
```

- **Risk.** Low: reads and writes of the queue go on. It needs free disk for the
  second copy and holds back a migration of the same table.
- **Check.** `db -c "SELECT pg_size_pretty(pg_indexes_size('job_queue'))"`, and
  no row from `db -c "SELECT indexrelid::regclass FROM pg_index WHERE NOT indisvalid"`.
- **Way back.** None is needed. After an interruption drop each invalid index
  whose name ends in `_ccnew` or `_ccold` with `DROP INDEX CONCURRENTLY`; the old
  ones served all the time.

## Disposable overload and recovery checks

Use the integration runner's isolated PostGIS with synthetic accounts only.
Run each scenario separately from `backend/`, recording machine limits,
background load and wall time. The commands below assume a test-only DSN
provided by that runner.

```sh
export GOMAXPROCS=2
pkg=./internal/modules/organization/adapters
ANPFUEL_MEASURE_FLEETS=1 go test -p 1 -tags=integration -count=1 -timeout=90m -v -run '^TestFleetGPSCapacity$' "$pkg"
ANPFUEL_MEASURE_FLEETS=5 go test -p 1 -tags=integration -count=1 -timeout=90m -v -run '^TestFleetGPSCapacity$' "$pkg"
ANPFUEL_MEASURE_OUTAGE=1 go test -p 1 -tags=integration -count=1 -v -run '^TestFleetDatabaseInterruption$' "$pkg"
ANPFUEL_MEASURE_IDLE=1 go test -p 1 -tags=integration -count=1 -v -run '^TestIdleMinute$' ./internal/platform/jobs
ANPFUEL_MEASURE_WORKER=1 GOMEMLIMIT=640MiB go test -p 1 -tags=integration -count=1 -v -run '^TestWorkerPeakAndPublication$' "$pkg"
ANPFUEL_MEASURE_WARM=1 go test -p 1 -tags=integration -count=1 -v -run '^TestWarmPublicProcessWindows$' ./cmd/api
```

For the stock history boundary, provide the integration runner's disposable
object store as well as PostGIS. Run
`TestReplenishmentOnlyCountsDispensesInOneAuthorizedTank` from the same
package to verify 201 eligible withdrawals and an older excluded one.

The Linux fleet trial enrolls real synthetic identities and vehicles in
100, 500 and 1,000 device cohorts. For synthetic enrollment alone, the
fixture stores use the supported hourly signup ceiling of 2,500. This
allows both cohorts of drivers and their operators to be provisioned on
one disposable server. The default 1,000 would reject the final accounts.
No GPS or session policy changes. Preparation runs in at most two
independent companies concurrently, before the measured window. A dedicated
synthetic manager provisions vehicles and assignments. Its access is rotated
through the normal account refresh and company login before proof expiry.
`TestCapacityManagerNeedsCurrentProofToGrowTheFleet` verifies rejection of
an expired proof and requires a fresh session for the same account.
`ANPFUEL_MEASURE_VEHICLES` selects one
size. Two scheduled fixes per vehicle are separated by three seconds. API
handlers run in-process, backed by PostGIS. Anonymous community reads and
one authenticated panel per fleet run alongside them. The panel samples
one roster page of up to 100 positions at a time, advances by trip ID and
returns to the first page when the cursor is exhausted. A vehicle may be
sampled several times. The bounded sender group queues excess samples so
admission latency alone cannot describe freshness. Compare pending time,
screen age, refusals and total drain time. Process CPU includes the synthetic
clients. Sample PostGIS and container usage separately.

After the senders drain, read every roster page through the authenticated
endpoint. Each expected trip must appear once with its last scheduled fix.
The final p95 and p99 measure that snapshot at page receipt, separately from
periodic observations and write latency. The run fails on a malformed
response, a failed read, missing current samples, a missing or foreign trip,
a superseded fix, or an operation still refused after retries. A recovered
retry counts once. An accepted count does not establish sustained
three-second service. The single-fleet 500
trial also schedules offline deliveries with a shared 16-second minimum and
0–15 seconds of jitter, loses every tenth response deliberately, signs each
retry anew and checks persisted effects, receipts and geofence crossings.

The outage trial cuts a test-only loopback proxy for 30 seconds with public
reads, the private panel, signed GPS from two fleets and a worker report
running together. It never stops the database. A pool admits two concurrent
dials, then one probing connection after failure. Exponential backoff runs
from 100 to 1,600 ms plus up to 50% jitter. For ten seconds following a
failure each verified company may occupy at most two concurrent scoped
transactions in that pool. Callers must present fresh proofs on retry and
retain original operation IDs. No transaction is replayed by the pool.

The worker trial samples a concurrent synthetic portal generation, weekly
workbook checks and import, image sanitizer and PDF renderer with database-backed jobs.
Compare the complete release digest, pages rendered, resident use and queue
age. The cold-start trial sends five requests per second across two equal
two-minute windows, counting misses, database transactions including
probes and refused requests.

## Worker memory

The worker rebuilds the public station pages when their data changes. With a
512 MiB limit that job was killed once and then read about 70 GB again from
disk, because the page cache counts against the limit. It has 1 GiB and
`GOMEMLIMIT=640MiB` since 2026-12-22.

Photo checks run in a [lane of their own](monitoring.md#worker-process), still
one at a time. So do the export build, the portal rebuild and the ANP history
import. One worker-wide admission budget now coordinates those lanes.
It reserves 720 MiB for portal refresh, 640 for enterprise export, 192 per
photo or weekly import, 96 for history import and 64 for company export.
These are scheduling weights. The 928 MiB ceiling keeps the two national
builds apart and leaves space for small jobs, cancellation and lease renewal.
A new reservation also has to fit in the available memory measured from
the Go runtime and cgroup v2 anonymous and kernel memory, allowing reuse
of free Go spans and leaving out the slab that the kernel gives back. After a
portal rebuild that slab holds the names of some 150,000 pages. The weight of a
national build is the peak of the whole container, so with no other reservation
it starts without this last check: a worker at rest kept 396 MiB in production
on 2026-12-31, and waiting for it to shrink would never end. The deployment
assumes the 1 GiB envelope above. A smaller limit can kill a national build.

A national-size build (45,700 stations, 152,000 pages, the production export
window of 12 weeks, 299,520 prices) measured on 2026-12-24 on a loaded
development machine with one processor, `GOMEMLIMIT=640MiB` and a 1 GiB limit,
twice with and twice without the two-year price history:

| Step | With the history | Without |
| --- | --- | --- |
| Export, processor time | 5.0 and 5.1 s | 4.7 and 5.3 s |
| Export, unreclaimable memory | 637 MiB | 637 MiB |
| Portal refresh, processor time | 185 and 246 s | 179 and 198 s |
| Portal refresh, unreclaimable memory | 637 MiB | 669 and 719 MiB |

No run was killed. The history adds 159 pages and 14 MB; its processor cost is
smaller than the spread between runs. The page cache filled the whole limit
in every run, so the memory figure to judge is the unreclaimable one, at most
70% of the limit here. Run it again with `history_measure_test.go` (build tag
`measure`, in the enterprise export jobs).

Peak of each of those jobs, each measured alone with `GOMAXPROCS=1` and
`GOMEMLIMIT=640MiB` on a development computer:

| Job | Peak |
|---|---|
| Photo check, worst accepted file (12 megapixels, four colour channels) | 229 MiB allocated, up to 184 MiB of heap at once. A 12 megapixel phone photo allocates about 38 MiB |
| Portal rebuild, national size (152 000 pages) | 637 to 719 MiB unreclaimable (table above); the container also reached 1 GiB with page cache, without a kill |
| Export build, same size | 637 MiB unreclaimable (table above). An earlier figure of 323 MiB came from a window of 5 weeks; production exports 12 |
| ANP history import | 83 MiB |
| Weekly ANP import | not measured |

These isolated peaks do not establish concurrent usage. Measure the
combination at a representative scale and check the worker's restart count,
unreclaimable memory and oldest queued job before increasing concurrency.

The full portal refresh can reuse station, city and state pages from the
current release when the generation settings and the complete render model
match. The private `.portal-page-index` records bounded SHA-256 keys, page
digests and publication-time offsets. Its own digest is in the refresh
receipt. The generator checks the source bytes and writes a fresh independent
candidate with the new timestamp. An absent or damaged index costs a rebuild.
Official-only builds start cold. Promotion still requires full verification.
`portal.refresh.pages` reports rendered and reused page counts.
On a full API read room, an advisory database notification can slow publication
for 15 seconds. The renderer yields for 50 ms every 32 pages during pressure.
A lost notification does not affect publication correctness.

Progressive photos are refused: a single-scan file passed every check and cost
595 MiB of allocation and 320 MiB of heap.

| Resource | Sum |
|---|---|
| Database connections | None. All lanes share one pool of 10 plus one dedicated notification connection per worker, and a check holds one at a time; beside the API's 20 per server this stays below the database's 100 |
| Processor | None. `GOMAXPROCS=1` and 500m as before; a check and another job share them |

The deploy agent changes images only: apply a new limit with `kubectl patch`.
The namespace quota (8 CPU, 8 GiB of limits) must hold the old and the new API
pod together, 2 CPU and 1 GiB each. When it does not, the agent refuses the
release and the serving pod stays.

## Technology choices

- **PostgreSQL 18, not 19.** Measured on 2026-12-30 with the same data, 20 read
  queries and the three heavy writes on 18.6, 18.7 and 19.0: equal answers, and no
  difference in time that stands out from the noise. In processor instructions,
  which the load of the machine does not change, 19.0 with PostGIS 3.7 takes 2.5 %
  less in the reads, 6 % more in nearby and 27 % less in the weekly import. Going
  back needs a dump and a restore. Compare again when a feature is needed, when
  19 has had some corrections (19.2 or later), or when 18 nears its end of support
  (November 2030). Compare by instructions on one pinned core: by time, the same
  version differed from itself by up to a factor of two.
- **No Redis.** Each API process keeps its cache in memory with no network hop.
  Two servers do not need a shared one: an entry lives 15 seconds at most, and a
  signed or signed-in request always goes to the primary. Limits per client are
  counted in each process, so on the shared reads one client can get up to twice
  its allowance.
- **No PgBouncer.** The API and the worker hold small fixed pools, far below the
  100 connections allowed. It earns its place with several API processes.

## When it is not enough, in this order

During a wave of visitors follow [many people at once](overload.md) instead.

The CDN cache and an entrance on each server are in use since 2026-12-25. Next:

1. Make the second server the primary, with a planned change: it is the faster
   one, and the primary is the first limit.
2. Let the follower answer the forum, community and page reads that it passes on
   today. Each needs a test that its answer may be some milliseconds old.
3. Move the other projects off the first host, or take a host with dedicated
   processors. The API already uses 2 of the 4; more than that starves the rest.
4. Add a [third server](overload.md#growing-later).
