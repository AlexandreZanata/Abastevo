# Usage funnel from server requests

The owner's daily view of how people move toward a subscription, built only
from requests the API already answers. Those four steps require no new
app event or SDK. The separate website counters are described below.

## Rules

- **B-BR-USAGE-01 Source.** A counted request adds 1 to the pair (day,
  step). Nothing else from the request is kept: no IP, user agent, account,
  session, station, coordinates, query string or body.
- **B-BR-USAGE-02 Steps.** Only this fixed table counts, and only 2xx
  answers to the listed method. Adding a step changes this table first.

  | Step | Requests |
  | --- | --- |
  | `price_reads` | `GET /v1/stations/nearby`, `/v1/stations/{station_id}`, `/v1/stations/{station_id}/prices`, `/v1/stations/{station_id}/official-prices`, `/v1/prices/ranking` |
  | `premium_status_checks` | `POST /v1/premium/status` (signed-in Premium page, driver hub, extra-vehicle checks and the Explorar offer of B-BR-STORE-15) |
  | `premium_catalog_reads` | `GET /v1/premium/catalog` (signed-out Premium page, [B-BR-STORE-14](payments/store-billing.md)) |
  | `purchase_verifications` | `POST /v1/premium/purchases/verify` |

  `price_reads` and `premium_status_checks` also count the background checks of
  subscribers, every 3 hours: the targets of saved stations and the city radar
  ([B-BR-NOTIF-11](notifications.md)). They are not visits.

- **B-BR-USAGE-03 Day and storage.** The day is the Brasília calendar day
  (UTC−3). Counts wait in memory and are added to the database at least once
  a minute and at shutdown. A failed write keeps them for the next attempt;
  a crash loses at most the unwritten minute. Each API instance adds its own
  counts to the same rows, over the network when its own database is a standby
  (`ANPFUEL_USAGE_DATABASE_URL`); counts that cannot be written by the time the
  instance stops are lost. Rows older than 400 days are deleted, and pending
  counts of such days are dropped.
- **B-BR-USAGE-04 Report.** `GET /v1/admin/usage?days=N` (1 to 400, default
  30) answers only inside an admin session, behind the admin IP fence. It has
  one row per day, newest first, with every day of the window (zero when
  nothing was counted), the four steps, the accounts created that day, and
  the number of accounts whose paid production subscription (Play or App
  Store, free trials included) is valid now: a purchase that is not retired,
  in state `ACTIVE`, `CANCELED` or `GRACE`, with a stored expiry in the
  future. Unlike the account detail, it does not need a recent verification.
  Steps count requests, not people: one person makes many.
- **B-BR-USAGE-05 Out of scope.** App opens, alerts turned on and screens
  that make no server call are not visible here. Counting them needs
  on-device counters, which first need a privacy policy and Play Data safety
  update ([collection posture](community/metrics.md)).

## Use cases

- **BUC-USAGE-01 Read the funnel.** The owner opens the admin panel's usage
  page and compares price reads, Premium interest, purchases and new
  accounts by day, beside the live paid count.

## Measuring the driver release without new identifiers

For each completed installation cohort in Play, compare first installs and
the share returning on day 7 and day 30. Leave immature windows blank.
Pair that with Play subscription reports for paid starts, renewals, trial
conversions and cancellations in Brazil, by base plan. A trial, rewarded
access, a restore and a verification request are not new payments. Use
the regional bulletin station counts and survey dates as coverage checks.
Never divide a request counter by installed devices to claim conversion.

## Owner overview

- B-BR-USAGE-06. One first-party, same-origin web event counts one page
  load or Play link activation under one of five fixed page families.
  Respect DNT and GPC for these events. No analytics cookie, page URL,
  search term or identifier. Keep these best-effort indicators distinct
  from visitors, app opens, installs and payments. The public event can be
  replayed, so it never drives authorization, compensation or quotas. One
  client address has its own [allowance](../operations/edge-cache.md#in-process-shared-cache);
  an event over it is refused and not counted, and the page does not wait for
  the answer.
- B-BR-USAGE-07. Record only daily coarse totals for public API requests,
  server errors, Pauta checkout attempts and edition responses. Count new
  accounts on creation, not repeat login. Server errors are the `5xx` that
  people got on a public address: a refusal while the API is full, given before
  the route is known, and a handler that crashed before its first byte count
  too. The path of such a refusal only says that the address is public and is
  never kept. A connection cut on purpose counts nothing. Resolve state locally
  in memory from the verified network peer, using the trusted proxy resolver. No raw
  address, city, GPS, account link or external request enters these metrics.
  The reduced [DB-IP Lite](https://db-ip.com/db/download/ip-to-city-lite)
  ranges use [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
  Unresolved region is unknown. Pool low-volume regional totals below five
  per indicator as other. Retain daily rows for the most recent 400 days.
- B-BR-USAGE-08. Import only dated aggregate Play installs from the package's
  official statistics report, with operator identity. A newer snapshot
  replaces that date atomically. Missing dates remain unknown, even when
  clicks exist. Play dates use the reporting calendar, not a derived BRT
  timestamp. No credentials or report bodies in the product database.
- BUC-USAGE-02. The owner compares acquisition, regional activity, API
  errors, pool load, queue backlog, current survey and live Pauta terms
  in the restricted overview or via the operator CLI. The original four
  counters and their route rules are unchanged.
- BUC-USAGE-03. A restricted operator loads only the aggregate package
  overview CSV for com.abastevo. The fetch uses the configured Play service
  identity with read-only Storage scope, a fixed Google host and a validated
  month. Consume Daily Device Installs for each date. A denied or missing
  report is unavailable, never an inferred zero.
