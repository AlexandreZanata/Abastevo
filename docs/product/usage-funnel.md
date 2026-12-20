# Usage funnel from server requests

The owner's daily view of how people move toward a subscription, built only
from requests the API already answers. Nothing new leaves a phone or a
browser: no SDK, event, identifier or header.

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

- **B-BR-USAGE-03 Day and storage.** The day is the Brasília calendar day
  (UTC−3). Counts wait in memory and are added to the database at least once
  a minute and at shutdown. A failed write keeps them for the next attempt;
  a crash loses at most the unwritten minute. Each API instance adds its own
  counts to the same rows. Rows older than 400 days are deleted.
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
