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
