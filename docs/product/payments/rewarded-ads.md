# Rewarded ads: earn Premium time by watching ads

Owner request, 2026-12-19: let a signed-in Android user watch rewarded video
ads to earn Premium time, as the owner's game Quarteto does. This document owns
the rules. The Premium bundle, its sources and the benefit list stay those of
the [store billing contract](store-billing.md) (B-BR-STORE-02, -13). The
server side is in the `subscription` module; the Android side is described in
[Android rewarded ads](../../android/rewarded-ads.md).

What differs from Quarteto: Quarteto credits its in-game currency on the phone
when the SDK reports the reward. Abastevo Premium is a server entitlement
(B-BR-STORE-03), so a reward counts only after AdMob's server-side
verification (SSV) callback reaches the API and passes the checks below.

## How many ads equal one month of Premium

The owner nets about R$8.50 of the R$10 monthly plan after Google's 15%
service fee. AdMob reports eCPM as the publisher's own earnings per 1,000
impressions, so no second fee applies.

```text
revenue per ad (R$)      r = eCPM_USD × USD_BRL / 1000
ads for one month        A = 8.50 / r
ads for one Premium day  A / 30
```

Inputs, read on 2026-12-19:

- Brazil Android rewarded eCPM: US$2.03 (Appodeal benchmarks, all app
  categories, September 2024, as quoted by
  [Moonetix](https://moonetix.com/academy/monetization/highest-cpm-countries))
  and US$3.08 (CAS.AI data in Tenjin's report, mobile games, Q2 2024, as quoted
  by [appadrevenue](https://www.appadrevenue.com/guides/mobile-ad-ecpm-by-country)).
  No measured 2026 Brazil figure was found; 2026 planning guides give US$1–3.
  Abastevo is a utility, not a game, and requests non-personalized ads
  (B-BR-ADS-08), which usually earn less: expect the low half of the range.
- USD/BRL: R$5.77, the close of 2026-12-16
  ([Brasil 61](https://brasil61.com/n/preco-do-dolar-fecha-em-r-5-77-e-euro-encerra-a-r-6-15-bras2617642)).

| Case | eCPM (US$) | Revenue per ad | Ads for one month | Ads per Premium day |
|------|-----------:|---------------:|------------------:|--------------------:|
| Low | 1.00 | R$0.0058 | 1,473 | 49 |
| Typical | 2.03 | R$0.0117 | 726 | 24 |
| High | 3.08 | R$0.0178 | 478 | 16 |

At parity a user would watch about 24 ads, some 12 minutes of video, for each
Premium day. Nobody does that, so ads cannot be priced to replace the
subscription. They earn from users who would never pay and let them try
Premium.

**Recommended defaults** (server configuration, B-BR-ADS-03; the owner can
change them without an app release):

- one verified ad = **6 hours** of Premium, so **4 ads = 1 day** and
  **120 ads = 30 days**;
- at most **4 credited ads per account per day** (Brasília calendar day), so
  ads earn at most one Premium day per day;
- earned time never runs more than **7 days** ahead.

A user who earns a full month this way brings R$0.69 / R$1.41 / R$2.13
(low / typical / high), 8–25% of a subscription. On Android today Premium
unlocks only the second and third vehicle, and vehicles created during Premium
stay after it ends ([vehicle registration](../vehicle-registration.md#existing-data-lapse-and-upgrade)):
one Premium period of any length unlocks that benefit for good, which the free
month (B-BR-STORE-12) already gives. Ads change that little; their value is the
ad revenue itself and a taste of Premium. For parity-priced ads set
`ANPFUEL_ADS_REWARD_MINUTES=60` (24 ads per day).

## Rules

- **B-BR-ADS-01 — Only on request.** The only ad format is a rewarded video.
  It starts only from a signed-in user's own tap on "Watch an ad" in the
  Premium screen. No banners, interstitials or app-open ads, and no ad on any
  other screen, during navigation or a contribution, at start-up or on its
  own. A user with Premium from a store, the web or an admin grant sees no ad
  offer. Without a connection or a loaded ad the button says so in words;
  nothing locks and nothing is lost.
- **B-BR-ADS-02 — Server-verified reward.** The SDK's "reward earned" callback
  grants nothing. Before the ad, the app asks the server for a one-time reward
  ticket and passes its ID to AdMob as SSV custom data. Premium time is
  credited only when the API receives AdMob's SSV callback and:
  the ECDSA signature verifies against a key from Google's key server (cached
  for at most 24 hours); the ad unit is the configured one; the custom data
  names an open, unexpired ticket of an active account; the transaction ID was
  never seen. The server's own clock and rule decide the amount; the callback's
  `reward_amount`, `reward_item` and `timestamp` do not.
- **B-BR-ADS-03 — Amount and limits.** Each verified ad credits
  `minutes_per_ad` (default 360). An account is credited for at most
  `daily_limit` ads (default 4) per calendar day in `America/Sao_Paulo`, by the
  server's clock. Earned time stacks from the later of now and the current
  ad-earned end, and never runs more than `bank_days` (default 7) past now; a
  credit that would cross that bound is cut to it. A ticket is issued only
  while one more full credit fits both limits, counting open tickets.
- **B-BR-ADS-04 — Tickets.** A ticket is valid for 30 minutes and credits at
  most once. An account has at most 2 open tickets and at most 20 tickets an
  hour. Requests carry a fresh session proof and a device signature, like a
  purchase verification (B-BR-STORE-04), and the operation ID makes a retry
  return the same ticket. A callback that arrives for an expired, used or
  unknown ticket, after the daily limit or for an account that is no longer
  active, credits nothing.
- **B-BR-ADS-05 — Idempotent callbacks.** AdMob retries a callback up to five
  times when it does not get `200`. Every callback whose signature verifies
  gets `200`, whether it credited or not, and a repeated transaction ID never
  credits again. A bad signature or malformed callback gets `400`; a channel
  that is off, keys that cannot be fetched or a database failure get `503`.
- **B-BR-ADS-06 — An additive Premium source.** Ad-earned time is a source
  `ads` of the same PRO bundle in the status read (B-BR-STORE-02), with its own
  `valid_until`. It never extends, delays or replaces a store, web or admin
  source, is not a purchase, does not use up or start a free trial and ends on
  its own without renewal or cancellation.
- **B-BR-ADS-07 — Honest offer.** Before the ad starts, the offer names the
  time one ad earns, how many ads are left today, the earned end when there is
  one, and the benefits the app delivers (B-BR-STORE-13: on Android, up to
  three vehicles on the device). After the ad, the app shows the credited end
  only once the server confirms it. While the callback has not arrived the app
  says the reward is being confirmed; an ad closed early earns nothing and says
  so.
- **B-BR-ADS-08 — Consent and privacy.** Nothing of the ads SDK runs before
  the user's first tap: the SDK's automatic start-up is removed, the consent
  step of Google's User Messaging Platform (UMP) runs first, and the SDK starts
  only when UMP allows ads. Ads are requested non-personalized, rated for
  teens at most. The app does not declare the advertising ID permission. AdMob
  receives only the ticket ID as custom data: no account ID, name, e-mail,
  vehicle or location from Abastevo. The SSV `user_id` is not set.
- **B-BR-ADS-09 — Trust and freedom.** Watching ads never changes trust,
  moderation, ranking, contribution weight or verification. Registration,
  contributions and every free feature never require an ad.
- **B-BR-ADS-10 — Retention and deletion.** The server keeps per ticket its
  account, operation ID, times, state, the SHA-256 digest of the AdMob
  transaction ID and the credited minutes, and per account the ad-earned end.
  An account's tickets older than 30 days are deleted when it asks for a new
  one. Account deletion erases both in the deleting transaction.
- **B-BR-ADS-11 — Fail closed.** The channel is off until the server has the
  rewarded ad unit ID and a valid policy, and the build has the AdMob app and
  ad unit IDs. Off means: the offer reads `enabled: false`, tickets answer
  `503`, the callback answers `503` and the app shows no ad button. Debug
  builds use Google's sample IDs, which never pay and never reach the API.

## Use cases

- **BUC-ADS-01 — Earn Premium time.** Signed-in user without paid Premium opens
  Premium → the offer shows "+6 h of Premium, 4 ads left today" → tap → ticket
  → UMP consent where required → ad plays to the end → AdMob calls the API →
  ticket credited → the app sees the credit and shows the new Premium end →
  the second vehicle can be added.
- **BUC-ADS-02 — Closed early or no ad.** The user closes the ad early, or no ad
  loads → nothing is credited; the button stays. The app keeps that open
  ticket and, on the next tap, reuses it when the server still reads it open
  and at least 5 minutes of its 30 remain, so ads that never played do not
  fill the 2 open tickets. Otherwise the ticket expires and the app asks for a
  new one.
- **BUC-ADS-03 — Limit reached.** The fifth ad of the day is refused before it
  starts; the button says when ads come back (midnight, Brasília time).
- **BUC-ADS-04 — Late or repeated callback.** AdMob retries a callback or the
  app polls before it arrives → the first verified callback credits once, the
  rest answer `200` with no change; the app keeps polling for about 20 seconds,
  then says the time will appear shortly.

## API contract (v1)

`POST /v1/premium/ad-rewards/offer`, JSON, `Cache-Control: no-store`, with the
session proof (`family_id`, `access_token`) and an optional `ticket_id` of the
owner's own ticket:

```json
{
  "enabled": true,
  "minutes_per_ad": 360,
  "daily_limit": 4,
  "credited_today": 1,
  "open_tickets": 0,
  "can_request": true,
  "reason": "ok",
  "earned_until": "2026-12-20T15:00:00Z",
  "day_resets_at": "2026-12-20T03:00:00Z",
  "ticket": {"ticket_id": "<uuid>", "state": "credited", "credited_minutes": 360}
}
```

`reason` is `ok`, `daily-limit`, `bank-full`, `busy` (open-ticket or hourly
limit) or `off`. `earned_until` and `ticket` may be `null`. Ticket `state` is
`open`, `credited`, `refused` or `expired`; `credited_minutes` is `0` unless
credited.

`POST /v1/premium/ad-rewards/tickets` takes the session proof and a fresh UUID
`operation_id`, signed by the device key bound to the account (as
`/v1/premium/purchases/verify`), and returns
`{"ticket_id": "<uuid>", "expires_at": "<RFC 3339>", "offer": {…}}`.
Errors: `400` invalid, `401` or `403` session proof or signature, `429` limit
(`subscription.ad-daily-limit`, `subscription.ad-bank-full` or
`subscription.ad-busy`, with `Retry-After`), `503` off or unavailable. An
`operation_id` is unique per account, so a replay returns the same ticket.

`GET /v1/premium/ad-rewards/verify` is the SSV callback URL entered in AdMob.
It needs no session: the signature is the authentication (B-BR-ADS-05).

## Configuration

| Variable | Default | Meaning |
|----------|---------|---------|
| `ANPFUEL_ADS_REWARDED_AD_UNIT` | empty (off) | AdMob rewarded ad unit ID, `ca-app-pub-…/…` |
| `ANPFUEL_ADS_REWARD_MINUTES` | 360 | Premium minutes per verified ad, 1–1440 |
| `ANPFUEL_ADS_DAILY_LIMIT` | 4 | Credited ads per account per Brasília day, 1–48 |
| `ANPFUEL_ADS_BANK_DAYS` | 7 | How far ad-earned time may run ahead, 1–31 days |
| `ANPFUEL_ADS_SSV_KEYS_URL` | `https://www.gstatic.com/admob/reward/verifier-keys.json` | Verifier key list; only tests change it |

The Android release build reads the public AdMob IDs from the
`ANPFUEL_ADMOB_APP_ID` and `ANPFUEL_ADMOB_REWARDED_UNIT` environment
variables (repository variables in CI). Without them it ships no ad offer.

## Owner-only steps before ads go live

1. AdMob account with the Google account of the Play Console; add the app
   `com.abastevo` (published on Google Play) and one **Rewarded** ad unit, for
   example "Premium". Give the agent the app ID `ca-app-pub-…~…` and the unit
   ID `ca-app-pub-…/…`: both are public and may live in repository variables.
2. In the ad unit, turn on **server-side verification** with the callback URL
   `https://abastevo.com.br/v1/premium/ad-rewards/verify` (the API host of
   production) and use AdMob's "Verify URL" test once step 4 is live: until
   the server has the ad unit ID the callback answers `503`. There is no SSV
   secret: the signature uses Google's public keys. The edge (Cloudflare)
   refuses some automated agents; if the test gets `403` or a challenge page,
   let that path through the WAF for AdMob's requests.
3. In AdMob → Privacy & messaging, publish the consent message (GDPR and US
   state regulations) for the app, so UMP has a form where the law needs one.
4. Set `ANPFUEL_ADS_REWARDED_AD_UNIT` on the VPS (Secret `abastevo-temp-secrets`)
   and the reward variables if they differ from the defaults; set the repository
   variables `ANPFUEL_ADMOB_APP_ID` and `ANPFUEL_ADMOB_REWARDED_UNIT`.
5. Publish `app-ads.txt` with the line AdMob shows at
   `https://abastevo.com.br/app-ads.txt` (the listing's website host).
6. Play Console, **before** uploading the first build with the IDs: App
   content → Ads: "Yes, my app contains ads"; Advertising ID: not used; Data
   safety: add the AdMob rows of the
   [Play readiness record](../../store/play-readiness.md#ads-admob-rewarded-video).
7. Publish the updated privacy policy (version 1.2 or later, section "Anúncios
   recompensados") with or before that build. The app carries the version in
   `PublishedLegalDocuments` (B-BR-TA03), so after updating, every user sees the
   terms screen once more and accepts the new version.
8. After the release that adds the tables, apply `infra/db/runtime-role.sql`
   by hand as for every schema change.

### B-BR-ADS-11 / BUC-ADS-01 — An optional second unit for iOS

Keep the existing Android unit, account, credit policy, transaction deduplication and ticket limits. An operator can add a distinct rewarded unit from the same publisher in `ANPFUEL_ADS_IOS_REWARDED_AD_UNIT`. A verified callback can name either configured unit. The two apps share each account's quota and balance. A ticket still admits exactly one credit across all devices. Do not treat the callback's amount, name or user ID as evidence.

An enabled offer may carry the public `ios_ad_unit` ID, including in an issued ticket. Only send it when the optional unit is valid and the server is configured. iOS must compare it to its own build configuration before presenting an ad. An old or Android-only deployment cannot offer a payable iOS impression. Never use an Android ID as the iOS fallback. Invalid optional configuration leaves iOS off without interfering with the existing Android channel. Do not configure sample units on a live service.
