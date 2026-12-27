# Notifications: in-app inbox, account events and local alerts

The bell in the app header opens **Notifications**, one list of everything the
app told the person, newest first. Items come from two places that never mix
their data:

- **Account notifications** are created by the backend for a signed account
  (someone replied to your forum topic, your community price was validated or
  rejected). They live in the server inbox and follow the account.
- **Local alerts** are created on the device from data the device already has
  (a fuel got cheaper in your city after a new ANP week, a tracked vehicle
  price dropped, a new ANP week arrived). They are never sent to the server.

Push goes from our server through Firebase Cloud Messaging
([ADR-029](../decisions/029-push-delivery-from-the-vps-through-fcm.md)). Its
first use only wakes the device for a new ANP week (B-BR-NOTIF-07). The
alert itself is still created locally. Account push remains future work
([notification content](notification-content.md)).

## B-BR-NOTIF-01 Notifications screen

- The header bell opens Notifications on every screen that shows it; Settings
  stays reachable from Perfil and from the screen's settings action.
- One list, newest first: account notifications (signed accounts only) and
  local alerts. Each row has an icon per kind, a title, one or two lines of
  body, the relative time and an unread dot.
- "Mark all as read" marks every listed item read. Opening an item marks it
  read. Replies open the topic, contributions open My contributions and
  vehicle price alerts open Explore.
- The Android list accepts only the most recent refresh. A tap consumes
  the displayed unread state once. A server read already in flight must
  preserve read acknowledgments made in the meantime.
- B-BR-NOTIF-01/03/04. The last account page, posted IDs, read commands
  and account notifications in the shade belong to one API origin,
  account and sign-in family. A renewal in that family keeps them.
  Signing out, deleting the account or starting a different sign-in family
  retires those copies. Reconcile the owner again on offline reads, worker
  delivery and completion of asynchronous operations. Discard legacy pages
  and posted IDs without an owner. Local alerts and the survey baseline
  remain on the device. Store an opaque scope, never session credentials.
- A city drop opens the saved comparison in the inbox, including every fuel
  that fell and both survey periods when recorded. Keep older notices readable
  without guessing dates from the delivery time. A new-week item shows local
  ANP averages for that exact survey and the city selected when opened.
  Explain a missing selection, a removed week or absent coverage separately.
  Offer retry after a read failure. Neither detail changes the active week
  or city, starts a download, requests location or requires an account.
- Signed out, the screen shows local alerts and a sign-in hint for account
  notifications. Offline, it shows local alerts and the last account page it
  read, marked as not refreshed. Empty: an empty state with a link to
  notification settings.
- Anyone can enable weekly ANP notices from the inbox, without signing in,
  adding a vehicle, granting location access or buying Premium. Explain that
  Android's notification permission also covers account updates. Only request
  it after an explicit tap, never on entry or resume. After a refusal, offer
  Android settings instead of requesting again. A muted price channel has a
  direct channel settings action. Recheck access on return and keep imported
  city and week notices readable regardless of delivery permission.

## B-BR-NOTIF-02 Account notification inbox (backend)

- Table `account_notifications`: one row per `(account_id, event_key)`, so a
  repeated or retried event never notifies twice. Rows expire 30 days after
  creation; reads skip expired rows and writes purge a bounded number of them.
- Producers insert in the same transaction as the event they describe,
  through an explicit port of the notifications module. A producer never
  notifies the actor about their own action.
- Only active accounts receive rows; account erasure deletes the inbox in
  batches and deleting an account row cascades to it.
- v1 kinds and payloads (JSON object ≤ 2 KiB, no email, no GPS, no tokens;
  author names are the public forum alias already visible on the topic, empty
  when the reply has none):

| Kind | Producer | Payload |
| --- | --- | --- |
| `forum.reply` | the first publication of a reply on a topic of the account: comments are premoderated, so this happens when an operator approves it (`ReviewCommentTx`), only while the topic (and the parent, for an answer) is published; re-approval after an edit stays silent; parent-comment authors are not notified | `topic_id`, `topic_title` (≤ 160), `comment_id`, `author_name` (≤ 80) |
| `contribution.validated` | a community observation attributed to a contributor bound to the account reaches a VALIDATED decision (`RecordDecisionTx`, used by the worker and by moderators) | `observation_id`, `station_id`, `station_name` (≤ 160), `fuel` (wire product, e.g. `ETHANOL`) |
| `helpdesk.reply` | support replies to a help report of the account, in the same transaction as the reply ([B-BR-HELP-07](helpdesk.md)) | `report_id`, `number`, `subject` (≤ 120) |
| `contribution.rejected` | the same observation reaches a REJECTED decision, including a later moderator invalidation (so one observation may produce both notices) | same as validated, plus `reason`: `invalid-station`, `invalid-supersedes`, `evidence-owner-mismatch`, `evidence-timeout`, `evidence-reused`, `contributor-blocked` or `moderation-invalid` |

- Unknown kinds are skipped by the app, so new kinds can ship server-first.

## B-BR-NOTIF-03 Account notification API

- `POST /v1/notifications/list`, a private session read like the ledger record
  pages: `{family_id, access_token, limit (1..50, default 30), before?}` →
  `{items: [{notification_id, kind, created_at, read, payload}], next_before,
  unread}`. `before` is the sealed `next_before` cursor (bound to the account,
  valid for 15 minutes); `next_before` is null on the last page.
- `POST /v1/notifications/read`, a signed write (device key bound to the
  account): `{family_id, access_token, operation_id, notification_ids (1..50)}`
  or `{..., all: true}` → `{marked}`, the number of the caller's live
  notifications the request covers (all read afterwards), so a replay answers
  the same. Ids of other accounts are ignored, never revealed.
- Both are `Cache-Control: no-store`. Any session or proof failure returns the
  generic `401 notifications.auth-required`; a malformed body, limit or cursor
  returns `400 notifications.invalid`; a store failure returns 503.

## B-BR-NOTIF-04 Account notifications on the device

- While signed in, a periodic background job (at most every 3 hours, network
  required, battery not low) reads the first page. For each unread item it has
  not shown before it posts an Android notification in the "Account updates"
  channel: at most three per run, then one summary. Shown ids are remembered on
  the device (bounded to the last 200).
- No Android notification is posted without the OS notification permission;
  the inbox still shows every item.

## B-BR-NOTIF-05 Local alerts

- Created on the device after a successful ANP weekly import, from local data
  only:
  - `local.city_average_drop`: a fuel's weekly average in the selected city
    fell from the previous imported week (one alert per city and week, listing
    the fuels that fell, largest drop first). Use the two most recent
    imported periods only when they do not overlap. Both averages must
    match the city, state, municipal scope and respective survey dates.
    The periods need not be consecutive calendar weeks;
  - `local.vehicle_price_drop`: the existing per-vehicle alert (UC-014);
  - `local.new_week`: an ANP survey week newer than the newest one seen
    before was imported (the first import only records that baseline, and
    downloading an older week announces nothing).
- Schedule local evaluation after a complete or partial weekly import,
  including imports initiated by Home or startup. Station-only downloads
  and failed weekly summaries do not trigger it. Recheck after activating
  a previously imported week or explicitly checking for updates. A cached
  week can become active after the earlier evaluation used a different
  week for the vehicle.
- Queue evaluations in order. Finish an active delivery before starting
  the next one. A failed vehicle check must still allow the weekly check.
  Allow up to three attempts for a failed evaluation before moving on.
  A scheduler error must not invalidate an import or prevent navigation.
- Every local alert is kept in a device inbox (last 100, 30 days) and listed on
  the Notifications screen. An Android notification is posted only with the OS
  permission, in the existing price-alert channel.
- Read state of local alerts is device-local.

## B-BR-NOTIF-06 Alert offer on Explorar

- Explorar offers the city price alert of B-BR-NOTIF-05 once the driver has
  seen a station list with prices. It shows with ANP prices for the selected
  city, only while Android can still show its permission question, so never
  when alerts are already on, after a refusal or before Android 13.
- The card uses the inbox text, including that the permission covers account
  notices. Only its button opens the Android question. Closing the card or
  answering the question ends the offer for good, and so does leaving it
  unanswered on three days with a station visit; the inbox keeps the same
  choice.
- It takes the place of the three benefit shortcuts while it shows, so
  Explorar never grows by a card. The Premium offer of B-BR-STORE-15 uses the
  same place and waits while this offer shows.

## B-BR-NOTIF-07 New ANP week notice

- Every 15 minutes the worker compares the latest current published ANP
  survey week with the last week it recorded. A week whose end date is later
  sends one FCM message to the topic `anp_week`. The message carries only the
  kind `anp_week`, the version `1` and the survey start and end dates
  (`YYYY-MM-DD`). It has high priority, collapses with the previous notice
  and expires after 3 days.
- Each week is recorded once and sent once. A send that fails is retried by
  the next check. A send Google accepted but that was not recorded may repeat
  once, and the device ignores a week it already has. A republished or older
  week sends nothing. The first check records the current week without
  sending. A week that ended more than 14 days before today's Brasília date
  is recorded as skipped.
  Without a configured server key the check does not run.
- Only a Play build with Firebase client settings joins the topic. It joins
  while Android lets the app post notifications, which is what turns the
  local alerts of B-BR-NOTIF-05 on. It leaves the topic and deletes its
  token when that stops. The app rechecks at every start and whenever it
  returns to the foreground, and joins again every 7 days in case Google
  replaced its token. No token, city, fuel or account is sent to our server.
- A valid notice schedules the normal weekly import after a random wait of
  up to 30 minutes, under the network rule of the daily sync (Wi-Fi only when
  the driver chose it). The wait spreads the downloads. A malformed notice, an unknown kind or a week the device
  already has does nothing. The import then runs the local evaluation of
  B-BR-NOTIF-05, so the alert, its text, the inbox and the one-per-city-and-week
  limit stay exactly as they are. The periodic sync keeps working without
  push.

## B-BR-REVIEW-01 Google Play rating request

- The Play build may show Google's own rating card when the driver comes back
  to Explorar from a station list with prices, on at least the second day with
  such a visit. Opening the app never triggers it.
- The app asks Google at most once every 120 days. Google decides whether the
  card appears and does not tell the app; the app never shows a message, a
  question, a button or a reward around it, and a failure stays silent.
- It never competes with another question: skip it while the alert offer, the
  Premium offer (B-BR-STORE-15), a location request or the update notice
  (B-BR-UPDATE-01) is pending.
- Visit days and the last request stay on the device and are never sent.

## B-BR-UPDATE-01 New version notice

- Explorar tells the driver that a newer version is out, at most once every
  7 days, whatever they answer. "Agora não" or closing it never blocks the app.
- The Play build asks Google Play whether this install can update. The GitHub
  build reads the public release list. A debug build never asks.
- It shows up to three highlights the driver does not have yet, newest first,
  in the app language. Without a published highlight it says only that a new
  version is ready. The list is editorial and cannot hide or force the notice.
- "Atualizar" opens Google Play's own update screen, or the store page when Play
  does not allow it. The GitHub build opens the page of that release.
- It waits for the location request, the alert offer and the Premium offer, and
  the rating request waits for it. No answer, no network or a failure stays silent.
- The day of the last notice stays on the device. The requests carry no account,
  location or device identifier.

Details: [update notice](../android/update-notice.md).

Code: backend module `notifications` (`backend/internal/modules/notifications`),
Android `ui/notifications`, local inbox in `data/local/notifications`.

## B-BR-NOTIF-08 / BUC-NOTIF-08 — Device price targets for favourites

From Saved places a signed-in driver opts in per saved station, liquid fuel and
maximum BRL/L. Store only the rule under an opaque key scoped to account, origin
and saved item on this device. Deactivation needs no subscription. A periodic
network-constrained worker checks current favourites only, with a fresh verified
alerts.advanced entitlement before lookup and before delivery. Require an exact
STANDARD litre, a fresh, available, unexpired community observation, current
owner and OS permission. Skip stale caches, ambiguous matches, source mixing,
unknown or disputed amounts, future reports and repeat deliveries for the
same observation. Never infer today's price from the ANP week. Recheck the
saved item after lookup. No guaranteed delivery time or background GPS.

## B-BR-NOTIF-09 / BUC-NOTIF-09 — Optional driver reminders

The device starts with both reminders off. From Notifications, opt into
a monthly spending reminder (only with a recorded purchase last month)
or an ethanol comparison using the driver's two km/L inputs. Use the
latest local city survey ending in the past seven days, with at least
five stations for each liquid, and compare exact cost per kilometre.
Skip ties and duplicate, stale or incomplete pairs. Recheck the account,
OS access and consent before posting. Limit to one notice per period,
without a private amount, plate or account name on the lock screen.

## B-BR-NOTIF-10 / BUC-NOTIF-10 — Weather alerts of the chosen city

- Off by default. The switch is in Notifications and in Settings, free and
  without an account. Only an explicit tap turns it on, and only that tap may
  ask for Android's notification permission. Without the permission the notices
  still reach the inbox, and the card says so.
- While it is on, a periodic job (every 3 hours, network required, battery not
  low) asks our server for the INMET alerts of the municipality the person
  chose, by its public IBGE code. It never reads the device location. While it
  is off, no job is scheduled. Without a chosen city nothing is requested and
  the card asks for one.
- One notice per INMET alert id. When INMET changes an alert, the saved notice
  follows it and the phone does not ring again. Alerts that ended are not
  announced, leave the inbox and are cleared from the notification shade.
- Notices use their own "Weather alerts" channel. Severity (potential danger,
  danger, great danger) is written in the title and has its own icon; color is
  never the only sign.
- The detail shows INMET's period, risks and instructions as published, with
  the source. Its link opens only `inmet.gov.br`.
- A failed read keeps what is already saved and waits for the next period.

## B-BR-NOTIF-11 / BUC-NOTIF-11 — City price radar

A Premium driver names a city, a fuel and a maximum price once. The phone then
says when a station of that city is within the limit, in the ANP survey or in a
community report. The weekly notices of B-BR-NOTIF-05 stay free and unchanged.

- **Radar.** One radar is a municipality, a fuel and a maximum price in the
  fuel's own unit (litre or m³). An account keeps up to 5 on the device, one per
  city and fuel. Saving the same pair again replaces the limit. Radars are kept
  under an opaque key of origin and account and never leave the device.
- **No cooking gas.** The directory knows most sellers of 13 kg cylinders only
  by CNPJ, without a name, a city or an address. A notice could not say where to
  go, and most cities would answer zero, so the radar does not offer that fuel.
- **Before the purchase.** Anyone, also without an account, can open the radar,
  choose a city and a fuel and see what the latest ANP survey has there: the
  number of stations, the lowest price and the survey dates, or that the survey
  has no price of that fuel in that city. Only saving needs `alerts.advanced`.
  This reading and the raw ANP prices stay free.
- **Check.** While the account has a radar, a job runs every 3 hours, with
  network and battery not low. Without a radar no job is scheduled. It asks for
  the published ranking and the community feed by municipality and fuel, without
  the limit, the account or any location. It verifies the entitlement before the
  lookup and again, with the account and the radar, before the notice. A saved
  radar is checked at once, but only after the person has answered the question
  about notifications. A check in which a reading failed does not wait for the
  next period: Android tries it twice more within about two minutes, and the
  iPhone the next time it looks at the radars, at least one minute later.
- **ANP notice.** At most one per city and survey. It joins every radar of the
  city and names up to 3 stations, the cheapest first, with the survey dates. The
  detail lists up to 10 stations per fuel, each with the day it was visited. Only
  the latest published survey counts, and only while it ended at most 14 days
  ago. A failed reading of one fuel, or answers from two surveys, leaves the city
  for the next run. Without a station within the limit nothing is announced, so a
  corrected survey or a new limit can still announce that week.
- **Community notice.** Separate from the ANP notice and named as a community
  price. It uses only `AVAILABLE`, `STANDARD` reports that have not expired. The
  same station, fuel and price is announced once in 30 days. New reports of one
  run and city share one notice. Every price within the limit that a run read
  counts as told, also the ones beyond the 10 that the detail lists.
- **Never mixed.** A notice has one source. Neither says that the price is
  today's: the ANP one shows the survey dates and the community one shows when
  the price was reported.
- **Permission.** Saving a radar may ask for the notification permission.
  Without it the notices still reach the inbox, and the card says so.
- **End of the subscription.** The radars stay saved and paused, and the card
  says so. Editing needs Premium; removing never does.
- **Account.** Leaving the account hides its radars and takes its radar notices
  out of the inbox and the notification shade of the device; a survey that was
  told stays told. Erasing the account removes the radars. When it was erased on
  another device, they go as soon as the server says so.

Shared cases: [price-radar-v1.psv](../../contracts/testdata/parity/price-radar-v1.psv).
