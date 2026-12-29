# Concurrent signed requests on local TLS

**B-BR-FIS-028 / BUC-FIS-BURST.** A caller recovering the outcome of a
financial write may send a fresh proof for the same operation. A competing
read in another company must observe its own journal, usage and allowance.
Measure a bounded two-company workload under the [existing replay and
metering rules](clients.md). The purpose is to detect accounting or
isolation defects under contention and to separate the time spent serving
a refusal from the time spent serving an accepted request.

Use only two synthetic subscriptions on independent single-completion
links and the real signed webhook reducer with local events. Use the
disposable PostGIS runtime role, an eight-connection pool, the company
router, independent test keys and local TLS. Never connect to a live
merchant, taxpayer, database or remote host. Do not print headers,
request bodies, entity IDs, credentials, user data or document contents.

1. Measure twelve sequential overview reads from company B.
2. Start twelve waves. Each uses a new service sale in company A. Race
   four identical postings with fresh proofs from one client, a concurrent
   overview read from a second client of A and a read from B. Wait for
   the six results before the next wave. Disable redirects.
3. Each wave must return one original, two replays, one refusal with
   `RATE_LIMITED` and `Retry-After: 60` and two successful scoped reads.
   Only the original and the reads consume quota. An in-flight A read may
   see the new sale or the immediately previous state. B must remain empty.
4. Verify journal rows and amounts, signed request receipts, portal usage,
   and reserved attempts in the database. Both companies must consume 24
   units. Company A keeps 48 receipts and company B keeps 24. Distinct
   proofs include the twelve refused attempts. Measure separately under
   the race detector and without instrumentation. Never enforce a latency
   threshold derived from a shared development machine.

Keep the exercise within a minute for unambiguous rolling-window and
attempt counts. Measure wall time, observed percentiles and pool waits.
These samples exclude the reverse proxy, process-wide network allowance,
production infrastructure, high-cardinality ledgers, and real Stripe
sessions. They cannot predict a commercial SLA or cost per request.

## Reproduce

Use the [disposable loopback database](workspace.md#reproduce-the-beta-checks) with
`ANPFUEL_TEST_DATABASE_URL` set privately as for the other integration
tests. From `backend/` run the two checks separately.

```sh
GOMAXPROCS=3 go test -race -count=1 -tags=integration -v -run '^TestFiscalSignedBurst$' ./internal/modules/organization/adapters
GOMAXPROCS=3 go test -count=5 -tags=integration -v -run '^TestFiscalSignedBurst$' ./internal/modules/organization/adapters
```

The [test](../../../backend/internal/modules/organization/adapters/fiscal_burst_integration_test.go)
measures from dispatch to reading the full HTTPS response. Signing, test
setup and provisioning are outside the per-call stopwatch. The control
starts with a cold connection. Later calls can reuse idle connections.
Each wave uses an eight-connection shared database pool and six requests.
The in-process router omits the [front-door budget](client-cli.md#operational-limits).
Do not use these numbers to raise any limit.

## Observation on 2026-12-29 in MT

The race-instrumented run passed separately. Five uninstrumented runs
processed 420 calls. Per run, 12 sales produced 12 original receipts, 24
uncharged replays and 12 limited responses. Both portal counters agreed
with the database. The other company remained empty in every read.
The 84 calls took 588–772 ms together, including the sequential control.
No acquisition encountered an empty pool. This does not measure row lock
wait time. Retain the timings as local observations on a shared computer.

| Result | Calls per run | Median of run p50 (ms) | Median of run p95 (ms) | Worst single call (ms) |
|---|---:|---:|---:|---:|
| B, sequential reads | 12 | 5.596 | 15.141 | 22.409 |
| B, concurrent reads | 12 | 10.795 | 36.780 | 45.822 |
| A, concurrent reads | 12 | 28.361 | 67.085 | 127.562 |
| A, original sale | 12 | 11.811 | 25.607 | 38.697 |
| A, receipt replay | 24 | 26.290 | 47.275 | 80.640 |
| A, refused replay | 12 | 41.888 | 85.047 | 95.567 |

Percentiles use nearest rank within each run. With 12 calls the p95 is
the maximum. A refusal follows competing successful writes and can spend
time in their queue. These values do not isolate refusal CPU or database
cost. Keep uncharged attempts in capacity planning. Before setting an SLA,
measure sustained arrivals through the deployed proxy, mixed data sizes,
lock waits, retry storms, pool pressure, cost and reconciliation across
replicas. Observe privacy and the [commercial assumptions](economics.md).

## Database work per signed request

**B-BR-FIS-037 / BUC-FIS-ACTIVITY.** The [cost and upgrade tests](../../../backend/internal/modules/organization/adapters/fiscal_activity_integration_test.go)
use the same synthetic plan, an unprivileged runtime login, fresh proofs
and the signed company router. Use an isolated local PostGIS database as
above. From `backend/` run the following commands separately.

```sh
GOMAXPROCS=3 go test -count=3 -v -tags=integration -run '^TestFiscalMachineCost$' ./internal/modules/organization/adapters
GOMAXPROCS=3 go test -race -count=1 -v -tags=integration -run '^TestFiscal(SignedBurst|Machine.*)$' ./internal/modules/organization/adapters
GOMAXPROCS=3 go test -race -count=1 -tags=integration -run '^TestFiscalUpgradeRecoveryAndRuntimeIsolation$' ./internal/platform/migrate
```

Compare the number of pgx query starts for one request in the same
fixture. The tracer counts transaction commands and ordinary queries.
It excludes batch setup, connection setup and any work outside that pool.
It never records query text, bind values, signatures or request data.
The test first confirms the tracer sees the original purchase's watermark,
balance and posting statements. An exhausted purchase must reach none of
those three statements. The test checks this property without prescribing
a fixed count for unrelated account or authorization checks.

| Outcome | Before, schema 533 | With observation, schema 534 |
| --- | ---: | ---: |
| New purchase | 42 | 41 |
| Overview | 36 | 34 |
| First or second recovery | 37 | 35 |
| Third recovery, limited | 34 | 34 |
| Overview at full quota | 28 | 27 |
| Purchase at full quota | 42 | 32 |

On 2026-12-29 in MT, the pre-change fixture failed the exhausted purchase
assertion. Three local runs without the race detector on PostgreSQL 18.6 and
PostGIS 3.6.4 returned the second column of measurements consistently.
The new path combines durable replay detection, temporary reservation and
a snapshot of the term allowance. It still rechecks the final charge under
the meter lock. Refused attempts now update the same aggregate once.
These counts cannot establish latency, CPU, WAL volume or a BRL saving.

An injected constraint failure blocks both an otherwise valid purchase
and the record of a refusal. Check no entry, audit event, meter, proof
reservation or receipt survives. After removing the fault the original
purchase can succeed once. Prune successful temporary proofs and check a
duplicate still conflicts against its durable receipt. In the upgrade
exercise, two router instances with independent pools share one database.
Start at 24,999 units without prior observations. Twelve concurrent reads
must produce one charged response and eleven quota refusals. At full quota
an 8,192-byte request is refused after admission and its 8,193-byte neighbor
is rejected before admission. The final readout must show twelve refusals.

### Confirm the mandate after acquiring locks

**B-BR-FIS-047 / BUC-FIS-CONFIRM-MANDATE.** Preserve the
[signed admission rules](clients.md) while removing two database calls.
The first read still supplies the key and scopes. After the existing
authority checks and locks, `ConfirmFiscalMandate` validates the same
grant and active assignment and returns the database instant. Billing
keeps its own term lookup. The [interruption test](../../../backend/internal/modules/organization/adapters/fiscal_mandate_integration_test.go)
pauses the request after the first proof lookup, just before acquiring
the account lock. Another connection commits a revocation, expiry or
replacement of the original owner assignment. Expect 401, 401 and 403
respectively, with no billing query, proof reservation, journal entry,
receipt, audit posting or counter change.

Run the race-enabled signed tests above and compare query starts without
instrumentation from the race detector. Use the same disposable database
server for the two revisions, with a fresh database for each case.

```sh
GOMAXPROCS=3 go test -count=2 -v -tags=integration -run '^TestFiscal(MachineCost|MachineVolume|SignedBurst)$' ./internal/modules/organization/adapters
```

On 2026-12-29 in MT the comparison used schema 539 at `996a58467` and
the new query on the same host. Run order was control twice, candidate
four times, control twice. The repeat control used a Go overlay restoring
the earlier machine store, generated client queries and cost tracer.
Per-request counts agreed in every repetition.

| Outcome | Control | Single confirmation |
|---|---:|---:|
| New purchase | 41 | 39 |
| Overview | 34 | 32 |
| First or second recovery | 35 | 33 |
| Replay rate limit | 34 | 32 |
| Invalid month | 29 | 27 |
| Full quota read | 27 | 25 |
| Full quota purchase | 32 | 30 |

One 240-attempt mix below used 7,530 query starts instead of 8,010.
The same 60 charges, 60 free recoveries, 120 refusals and 30 ledger
entries remained. For the separate 84-request TLS burst, the median of
four per-run p95 readings for the busy company's overview was 79.71 ms
in the control and 76.72 ms in the candidate. Each group has only
twelve samples per run. These local observations cannot price an attempt,
establish a sustained capacity or predict customer latency.

### Logging volume under repeated calls

**BUC-FIS-ACTIVITY.** Reconcile 240 independently signed attempts in the
same term. Run this exercise by itself on a disposable server. Expect
60 charged results, 60 free recoveries and 120 refusals. The refusals
must include 30 replay limits, 30 invalid months and 60 quota limits.
After the 30 purchases and 30 reads, use two recoveries and one refused
retry for each purchase. After the invalid months set only the synthetic
paid count to its limit. Send 30 reads with an 8,192-byte body followed
by 30 fresh purchases. The journal must still contain only 30 entries.

Measure PostgreSQL write-ahead log (WAL) position before and after each
group of 30. Exclude signing, setup and artificial quota exhaustion.
Use counts and ledger assertions as the correctness checks. The WAL
delta covers the whole server and is sensitive to checkpoints, background
work and page layout. It cannot establish a cost or a performance guarantee.

For attribution in this local drill, run a separate test server preloaded
with the [PostgreSQL 18 statistics module](https://www.postgresql.org/docs/18/pgstatstatements.html)
and top-level query tracking. Only with `ANPFUEL_TEST_FISCAL_WAL=1`, the
test owner installs the bundled extension inside the temporary fixture
database. There is no application dependency or production migration.
Record differences in aggregate statement WAL bytes and full page images
filtered to that database and its ordinary runtime user. Do not access or
print SQL text or bind values. Never reset statistics. Refuse missing or
evicted statistics. Keep cluster-wide volume separate from this estimate.

On an isolated server preloaded with `pg_stat_statements`, use
`pg_stat_statements.track=top` and enough statistics slots for the
migration chain. In this exercise the default 5,000 slots evicted entries.
The test rejected the run. A new test instance with 50,000 slots retained
all six runs. No setting change on a shared host is required.

```sh
GOMAXPROCS=3 ANPFUEL_TEST_FISCAL_WAL=1 go test -tags=integration -count=3 -v -run '^TestFiscalMachineVolume$' ./internal/modules/organization/adapters
```

On 2026-12-29 in MT, both implementations used the expanded schema in
fresh databases. A local Go overlay selected the earlier query bindings
and the client, machine and workspace stores from `0413ab240` for the
control, retaining receipt and ledger checks. Only the new implementation
can assert activity. Order was old, new, new, old, old, new. The
[maintained workload](../../../backend/internal/modules/organization/adapters/fiscal_volume_integration_test.go)
reports each batch and validates all four outcome totals. Use only
measurements with no statistics eviction. Compare median statement WAL
bytes for each group across three runs of each version.

| 30 signed requests | Earlier reader and writer | With verified activity |
| --- | ---: | ---: |
| New purchases | 91,301 | 91,301 |
| Overview reads | 34,410 | 34,410 |
| First recoveries | 45,831 | 48,143 |
| Second recoveries | 37,500 | 39,630 |
| Replay limit | 17,844 | 22,260 |
| Invalid month | 20,826 | 24,576 |
| Exhausted reads with 8 KiB payload | 16,770 | 20,946 |
| Exhausted purchases | 71,623 | 35,812 |

Over 240 calls the median of the run totals went from 336,105 to 317,078
statement WAL bytes. The pgx query starts fell from 8,580 to 8,010.
The earlier stop on purchases explains most of the difference. A workload
with mostly refused reads or free retries can cost more because the new
aggregate is written for those outcomes. Cluster deltas also included
unrelated writes and varied sharply. The in-process exercise omits the
edge, TLS, real payments, production data sizes, sustained pressure and
storage invoices. Do not convert the difference to BRL or an SLA.
