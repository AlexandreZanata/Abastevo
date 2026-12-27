# Abastevo Coins: rewards for useful price visits

Owner decision, 2026-12-22: a signed-in driver who joins the program earns
coins for photographing the price board of a station that needed a price, and
exchanges coins for Premium days. This document owns the rules. Prices,
evidence and consensus keep the rules of
[community pricing](../../backend/community-pricing.md), and the Premium bundle
keeps those of the [store billing contract](../payments/store-billing.md).

The server never reads a coin when it computes a price, a trust tier, a
moderation decision or a ranking. The program is off until
`ANPFUEL_COINS_ENABLED=true` (B-BR-COIN-19).

## Vocabulary

| Term | Meaning |
|---|---|
| Visit | One photo receipt (`photo_capture_id`) of a joined account with at least one `VALIDATED` price. Several fuels on one board are one visit. |
| Coin day, coin week | Calendar day and Monday-to-Sunday week in `America/Sao_Paulo`, from the server's receipt of the visit. |
| Review | A person of the team compares the photo with the prices while the photo exists. |
| Coin | A whole number in the program's own ledger. It is not money. |

## Amounts (policy `coins-v1`)

| Visit | Coins |
|---|---:|
| The station had no community price in the last 7 days | 20 |
| A price changed, or the station had no price for that fuel in the last 24 hours | 10 |
| First independent confirmation: same price, another account, own photo | 5 |
| Anything else, including a tap on "confirm" without a photo | 0 |

100 coins buy 7 days of Premium.

## Joining

- **B-BR-COIN-01 — Joining is a choice.** Contributing never needs the program,
  an account or a location. A signed account joins with one explicit command
  that records the terms version in force and the time, and may leave at any
  time. Another version is refused. Leaving stops earning and location checks at
  once and keeps the balance: a price that is validated after leaving makes no
  visit, also when its receipt is older, while a visit already recorded still
  finishes. Joining again starts a new period: only a receipt issued in the
  current period can become a visit. A receipt issued while another account held
  the device identity pays nobody.
  The complete terms are the public page
  [`/regulamento-abastevo-coins/`](../../../landing/static/regulamento-abastevo-coins/index.html),
  in Portuguese, linked from the joining screen, the rules inside the app and
  the general terms of use. The page, the server and the app name one version,
  and [a test](../../../landing/tests/coins-terms.test.mjs) compares every number
  of the page and of the app's rules with the policy. A text that changes a
  rule needs a new version in the three places.
- **B-BR-COIN-02 — One account per installation.** Joining sends a random
  installation identifier that the app creates for this program and shares
  between the accounts of that phone. The server keeps only its SHA-256 digest.
  A digest belongs to one account: a second account of the same installation is
  refused with `coins.device-in-use`, also after the first one leaves. An
  account may move to a new phone. Reinstalling creates a new identifier, so
  this is a barrier and not proof; reviews and B-BR-COIN-13 cover the rest.

## A valid visit

- **B-BR-COIN-03 — Near the station.** For a joined account the photo receipt
  request may carry the existing location evidence. The server verifies it with
  the frozen location rules, measures the distance to the station pin and keeps
  only a band on the receipt: `NEAR`, `FAR` or `UNKNOWN`. Coordinates, distance
  and accuracy are never stored or logged. `NEAR` needs a `VERIFIED` fix within
  150 m of the pin plus the reported accuracy (at most 100 m), and the pin may
  have any quality that the directory shows. A station without a pin gives
  `NO_PIN` to a fix that passed the same rules; any other fix is `UNKNOWN` there
  too. For an account that did not join, the server stores no band. A failure to
  derive the band never refuses the receipt and never gives `NEAR`.
- **B-BR-COIN-04 — What the visit needs.** `FAR` gives no coins (`too-far`) and
  a missing or `UNKNOWN` band gives no coins (`no-location`). `NO_PIN` goes to
  review (`no-station-pin`). A photo from the system camera, recognized by the
  ten-minute receipt, goes to review (`external-camera`). Only prices still
  `VALIDATED` and visible count; without one the visit gives no coins
  (`price-removed`).
- **B-BR-COIN-05 — New photo.** Repeated bytes are already refused by the
  evidence rules, for 12 months (B-BR-C03). The end of that record changes no
  visit and no ledger entry. A photo whose difference hash is within 4 bits of
  another receipt's photo that is still remembered goes to review
  (`similar-photo`).
- **B-BR-COIN-06 — Unusual price.** A row whose regional signal is `DEVIANT`
  (more than 25% from the regional mean) sends the visit to review
  (`unusual-price`). It is never refused for that alone.
- **B-BR-COIN-07 — Own station.** An account that holds a station
  representation, active or suspended, earns nothing at that station
  (`own-station`). The wallet names those stations, so the app shows none of them
  as a mission and promises no coins there. A visit made or decided during a suspension of B-BR-COIN-13
  earns nothing (`suspended`), also when the team lifted the suspension in the
  meantime. Neither does one of an account whose community trust is `BLOCKED`
  (`blocked`); a block while the coins wait closes the visit too.
- **B-BR-COIN-08 — Amount.** The server waits 10 minutes after the visit's first
  validated price, so the other fuels of the board arrive, and then decides
  once. It compares the visit with the validated, visible observations that
  other receipts sent before it and takes the highest line of the table that
  applies. The age belongs to the fuel, whatever the payment condition; a change
  compares the exact price with the last one of the same fuel, unit and
  condition. The driver's own reports without a photo are left out of that
  comparison, and going back to a price that anybody reported in the last 24
  hours is no change, so a driver gains nothing by typing a wrong price first. A
  confirmation counts only when exactly one person reported that price in the
  last 24 hours and that person is another account; the driver's own report or
  one without an account gives none. A visit without a line gives zero
  (`recent-price`). The amount never changes afterwards, except to zero.
- **B-BR-COIN-09 — Limits.** An account is paid for at most 3 visits a day, one
  a day at the same station, 2 a week at the same station and 100 coins a week.
  Pending and credited visits count. The visit that crosses the weekly limit is
  cut to what is left. A visit over a limit stays valid and earns zero
  (`daily-limit`, `station-limit`, `weekly-limit`). Concurrent visits cannot
  cross a limit.

## Review and release

- **B-BR-COIN-10 — Who is reviewed.** A visit that would earn coins needs a
  review while the account has fewer than 5 approved visits (`new-member`), when
  a rule above flags it, and in a 1-in-10 sample that the contributor cannot
  predict (`sample`).
- **B-BR-COIN-11 — Photo window.** The photo exists for at most 24 hours from
  the start of its upload, and the program never extends that. The deletion
  starts 2 hours earlier, so the review ends 22 hours after the upload began,
  whatever the age of the receipt. An approval needs the stored photo. The queue
  shows the first photos to expire first. Opening a photo needs `coins.review`,
  is audited before the first byte, is `no-store` and never shows a storage
  address. When the photo expires without a decision, a visit flagged by
  B-BR-COIN-04, -05 or -06 closes with zero coins (`review-expired`), and a
  visit that was only `new-member` or `sample` continues to B-BR-COIN-12,
  because the team's delay is not the driver's fault. When the driver sent the
  prices with less than 12 hours of the photo's review left, that delay is the
  driver's: every visit that needed a review then closes with zero coins
  (`review-expired`). A review without a decision does not count as approved.
- **B-BR-COIN-12 — Release.** Coins stay pending for 48 hours from the receipt
  of the visit. They are released earlier when another joined account, near the
  same station and with its own photo, sends the same price for one of the same
  fuels, unless a review is still waiting. A confirming photo that was rejected,
  marked as fraud, sent during a suspension or by a driver who was blocked then
  or is now, or found similar without an approval, does not release. A dispute
  of the visit's prices that is still open, for any reason except
  `PRICE_CHANGED`, holds the release until the team closes the moderation case
  of that price. If every price of the visit stops being `VALIDATED` and
  visible, the visit closes with zero coins (`price-removed`).
- **B-BR-COIN-13 — Decisions.** The team approves a visit, rejects it as an
  honest mistake (zero coins, no other effect) or marks fraud. Fraud closes
  every pending visit of the account, takes back the remaining balance and
  suspends earning and exchanging for a stated number of days or without an end.
  A visit is credited only while no suspension lasts. Lifting a suspension ends
  it at that moment, and a new one that replaces it keeps its start. Premium
  time already received stays. Nobody decides a visit of the app account linked
  to them. Every decision is audited in the same transaction and a closed visit
  never reopens. The audit names the visit, not its station or account, so that
  B-BR-COIN-20 still holds.

## Balance and exchange

- **B-BR-COIN-14 — Ledger.** Every change of the balance is one immutable entry
  (`EARN`, `REDEEM`, `REVERSAL`) written with the change itself. A visit is
  credited at most once. The balance equals the sum of the entries and is never
  negative.
- **B-BR-COIN-15 — First exchange.** The account must be at least 14 days old
  and have 5 credited visits on 3 different days (`first-exchange`). A balance
  below the price of the offer is refused (`insufficient-balance`), and so is an
  exchange during a suspension or while community trust is `BLOCKED`
  (`suspended`). A block takes nothing from the balance, and the exchange is
  possible again when it ends. Leaving the program does not prevent an exchange.
- **B-BR-COIN-16 — Exchange.** A signed command with an operation ID exchanges
  100 coins for 7 days. Ledger entry and Premium time commit together, and a
  repeated operation returns the first result. Time is added to the later of now
  and the current coin-earned end, at most 31 days ahead (`premium-bank-full`).
  While the account has Premium from a store, the web, the team or a rewarded
  ad, the exchange is refused (`premium-active`), so that coins are not spent on
  days the driver already has. Coin time is a source `coins` of the same PRO bundle in the
  status read, and it unlocks the bundle also while no store is configured. A
  purchase that gives no access, such as a refunded one, never sets the end of
  the status read. Coin time does not extend, replace or end another source, does
  not use the free month and is not a purchase: it does not close the offer to
  subscribe.
- **B-BR-COIN-17 — Not money.** Coins are never sold, transferred, exchanged for
  cash or drawn by lot, and no ranking gives a prize. They do not expire while
  `coins-v1` is in force. The team may end the program with notice.

## Trust, privacy and operation

- **B-BR-COIN-18 — Trust and freedom.** Coins, joining, leaving and exchanging
  never change trust, validation, consensus, moderation or any ranking, and no
  free feature needs them. Outside the program, its review and the Premium it
  pays for, only the account's own data export reads them (B-BR-COIN-20).
- **B-BR-COIN-19 — Off by default.** With `ANPFUEL_COINS_ENABLED` unset or
  false, the wallet answers `enabled: false`, join and exchange answer `503
  coins.off`, no band is stored and no visit is created. Turning the program off
  stops new visits; visits already pending, and one of an earlier price that is
  still being recorded, finish and the balance stays.
  The app then shows nothing about coins, except to who has a balance, pending
  coins or a membership: one quiet row of Comunidade opens the wallet, where the
  balance and the movements can be read, exchanges are paused and the person can
  leave. The monthly ranking of B-BR-COIN-23 gives its place back to the
  [all-time one](public-drivers.md) in the app.
  The API and the worker need the same value, on
  [both servers](../../operations/two-servers.md#settings-of-each-server).
  The owner turns it on after the privacy policy, the
  [Play Data safety form](../../store/coins-store-answers.md) and the program
  terms describe it.
- **B-BR-COIN-20 — Retention and deletion.** A visit forgets its station and its
  receipt 90 days after it was made; the ledger keeps the amount and the time. A
  visit that still waits at that age closes with zero coins first (`expired`).
  Deleting the account erases its program data in the same transaction. The
  account's data export includes the membership, the balance, the ledger and the
  visits with their band, at most the latest 1,000 of each, and says when a list
  was cut. It leaves out the installation digest and the reasons of a review,
  which would show how the sample of B-BR-COIN-10 is drawn. The
  [account data export](../../security/free-account-access.md#server-account-data-export-b-br-exp-0110--buc-a04)
  carries the same program data and follows its own list limits (B-BR-EXP-10).

## Community reads

These reads answer with the program on or off and never show a balance.

- **B-BR-COIN-21 — City goal.** For one city: the active stations, how many got
  a validated, visible community price in the current coin week, with or
  without a photo, and the weekly goal, which is a quarter of the active
  stations, rounded up, between 5 and all of them.
- **B-BR-COIN-22 — Missions.** Active stations without a community price in the
  last 7 days, nearest first when the request has a position and by name in a
  chosen city; a request has one of the two. The position follows the rules of
  the nearby read and is not stored. Each station carries its pin, its distance
  when a position was sent and the day of its last community price, or none.
  The answer says the amount of the first line of the table only while the
  program is on.
- **B-BR-COIN-23 — Monthly ranking.** Public drivers by number of visits in a
  calendar month of `America/Sao_Paulo`, for Brazil, a state or a city: the
  current month or one of the 11 before it. One account, station and day with a
  validated, visible price is one visit, whatever the number of fuels and with
  or without a photo, and the driver does not need to have joined. Eligibility,
  public names, tie-breaking and privacy follow
  [public drivers](public-drivers.md). The all-time ranking does not change.
  The server counts a month once for all readers. A count serves sixty times as
  long as it took, at most a minute, or ten minutes for a month that ended, and
  at most as long again while the next one runs: seconds while the month is
  small, two minutes when it is large. A name, a photo and the right to be
  listed are always those of now, so a suspended or deleted account leaves the
  list at once.
- **B-BR-COIN-24 — Station guardian.** The account with the most days with a
  visit at a station in the last 30 days, at least 3, counted as in
  B-BR-COIN-23. Eligibility and ties are those of public drivers. The title
  connects a named driver to a place, so it is public only for a joined account that
  turned it on, and turning it off takes effect on the next read. When the
  leader did not turn it on, the station shows no guardian and nothing about
  the reason; the next driver does not take the place. A representative, active
  or suspended, is never the guardian of their own station and does not count
  as its leader. While the program is off, no station shows a guardian. The app
  reads the title once for each opened station page and shows the public name,
  the photo and the days below the community price; a tap opens the public
  profile. The page does not wait for that read, and without a guardian or an
  answer it shows nothing about it.
- **B-BR-COIN-25 — Own standing.** A signed account reads its own place for one
  city and the current month: visits, place in the city, the state and Brazil,
  how many visits the place above has, and the stations it is the guardian of
  with the days counted, also when the public title is off. An account without a
  visit has no place, and an area without a visit has none either. An account
  that the public ranking leaves out gets its visits and no place. The titles
  come from the 50 stations where the account has the most days. The answer
  never names another driver, and the read works with the program on or off. The
  own visits are counted for each answer and compared with the shared count of
  B-BR-COIN-23: a new visit moves the driver at once, and a visit of somebody
  else shows with the ranking. One account reads it at most 30 times at once and
  then every ten seconds.

## Use cases

- **BUC-COIN-01 — Join.** Signed driver → reads the rules → allows location →
  joins → the wallet shows zero coins and the limits of the week.
- **BUC-COIN-02 — Earn.** Joined driver at a station without a recent price →
  photographs the board → prices validated → 20 coins pending → the team
  approves → another driver confirms or 48 hours pass → coins credited.
- **BUC-COIN-03 — No coins, still useful.** The driver has no location or
  repeats a recent price → the price is published as always and the wallet says
  why the visit earned zero.
- **BUC-COIN-04 — Exchange.** Balance of 100, account of 14 days, 5 credited
  visits on 3 days → 7 days of Premium → the balance shows zero.
- **BUC-COIN-05 — Review.** Team member opens the queue → opens the photo → sees
  the prices sent and the flags → approves, rejects or marks fraud.
- **BUC-COIN-06 — Two accounts, one phone.** The second account cannot join and
  keeps contributing without coins.
- **BUC-COIN-07 — Leave or delete.** Leaving keeps the balance. Deleting the
  account erases everything here.

## HTTP API

The [OpenAPI contract](../../../contracts/openapi/v1.yaml) owns the shapes. Owner
routes are `POST` with the session proof in the body and `no-store`; those marked
signed also need the device signature, like a purchase verification.

| Route | Result |
|---|---|
| `POST /v1/coins/wallet` | Program state, balance, pending coins, limits, first-exchange progress, offers and the latest visits with reasons |
| `POST /v1/coins/ledger` | Balance entries, newest first, by cursor |
| `POST /v1/coins/join` (signed) | Joins with `installation_id` and `terms_version` |
| `POST /v1/coins/leave` (signed) | Leaves |
| `POST /v1/coins/settings` (signed) | Turns the public guardian title on or off |
| `POST /v1/coins/redeem` (signed) | Exchanges one offer with an `operation_id` |
| `GET /v1/community/goal` | City goal |
| `GET /v1/community/missions` | Stations that need a price |
| `GET /v1/community/drivers/monthly` | Monthly ranking by visits |
| `GET /v1/stations/{station_id}/guardian` | Public guardian or `null` |
| `POST /v1/community/drivers/standing` | Own monthly place, visits and guardian titles, with the session proof and `no-store` |
| `GET /v1/admin/coins/overview` | Waiting reviews, coins pending, credited and exchanged |
| `GET /v1/admin/coins/reviews`, `GET /v1/admin/coins/reviews/{id}` | Queue and detail |
| `POST /v1/admin/coins/reviews/{id}/photo` | Audited photo |
| `POST /v1/admin/coins/reviews/{id}/decide` | Approve, reject or fraud |
| `GET /v1/admin/coins/accounts/{id}` | Program state of one account |
| `POST /v1/admin/coins/accounts/{id}/suspension` | Suspends or lifts a suspension |

With [two servers](../../operations/two-servers.md) the primary answers every
route of this table, and the live copy none: a driver must see the own change,
such as a new visit in the own place, on the next read. `/guardian` lies below `/v1/stations/`, whose other reads go to
both servers, so the edge and `split_reads.json` name it as an exception
(B-BR-COIN-24). While the copy waits for a promotion its worker makes, settles
and releases no visit.

The owner routes answer these stable codes. An account sends at most 30 signed
commands an hour, from all its phones together.

| Status | Codes |
|---|---|
| 400 | `coins.invalid` |
| 401 | `coins.auth-required`: session, signature or device of another account |
| 409, joining | `coins.device-in-use`, `coins.terms-outdated`, `coins.not-joined` |
| 409, exchange | `coins.first-exchange`, `coins.insufficient` (reason `insufficient-balance`), `coins.premium-active`, `coins.premium-bank-full`, `coins.suspended`, `coins.conflict` (operation ID used for something else) |
| 429 | `coins.quota` with `Retry-After` |
| 503 | `coins.off`, `coins.unavailable` |

Every screen of the app counts the day of B-BR-COIN-09 in the same way: the
different stations of today's visits that may still earn or did, without the ones
that the app already told to earn nothing. When that day or the week is full, or
during a suspension, the missions stay without an amount. The app names an amount
after a price only when the server gave the distance of the station, it is at most
150 m, and the price is validated. The server validates a moment after it took the
price, so the celebration asks up to three times within five seconds and then reads
goal and visits; without that answer it says that the visit is being checked. The
celebration of a price whose screen was left before the answer shows once in
Comunidade, within ten minutes and only while the process lives.

The Android clients are in `data/remote/coins`. They map every code to one
failure of the app; a code, a status or an answer that they do not know counts as
"unavailable" and never as a success. A 404, a 405 or `coins.off` means that the
program is off, and that answer is kept for ten minutes, so a closed program costs
one request for each route and not one for each return to a screen. The server
refuses with `coins.off` before it looks for an earlier exchange, so after a lost
answer the app keeps the operation ID and reports the result as unknown, until a
later entry `REDEEM` of the ledger proves that the exchange happened. Reads may
be sent again over a new connection; signed commands are not.

Reviews need the permission `coins.review`; account state and suspension need
`coins.manage` ([backoffice](../backoffice.md)).

## Worker

The visit is recorded inside the transaction that validates the price, in a
savepoint. When it fails, the price is still validated and a `coins-visit` job
of the same transaction records the visit later. It tries for almost 20 hours,
in the end once an hour, also when the program is switched off meanwhile. A
fault should still be repaired soon: nobody can review a visit that is recorded
after the time limit of its photo, and one flagged by B-BR-COIN-04, -05 or -06
then closes with zero coins (B-BR-COIN-11). From the third failure on, the alert
[`coin_visits_waiting`](../../operations/monitoring.md#waiting-coin-visits) tells
the operator. A driver who left, an account that is not active and a receipt
already deleted give no visit. The log `coins.visit-recorded` says whether one was
created. A `coins-sweep` job every minute settles, releases and forgets up to
100 visits of each step.
