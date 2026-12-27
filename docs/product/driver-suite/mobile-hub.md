# Mobile driver hub and Premium states contract

Date: 2026-10-26. B-BR-DRV-01/20. Freeze before behavior.

## Navigation entry

- A real `driver-hub` route is reachable from Perfil and from Veículos. It is a
  child of the Perfil tab, so the four-tab shell (Explorar, Comunidade, Mapa,
  Perfil), existing map deep links and back behavior stay unchanged.
- The hub exposes only existing real destinations: vehicle form/list, ledger
  entries and monthly indicators/export. No driver function is fabricated.

- "Calculadora de viagem" is always listed, also without a vehicle. The
  screen itself explains the Premium access
  ([trip calculator](../../android/premium-area.md#trip-calculator)).

## Access states and retained data

- The hub derives state from the signed session and server-derived Premium
  status: VERIFIED, OFFLINE, LAPSED, UNAVAILABLE or SIGNED_OUT. It never infers
  entitlement from a local toggle.
- OFFLINE/UNAVAILABLE retain local vehicle/ledger/monthly actions and a retry.
  In the Android hub the inactive subscription card explains the free first
  vehicle and the Premium limit of three on the device. The sign-in card
  explains how to check access. Neither card promises trial eligibility.
  LAPSED still offers read, correction and monthly export of held data; the
  Premium action opens the existing Premium screen. No checkout, price, trial
  or trust/reputation change is created.
- SIGNED_OUT keeps every action on the device open. The card says that the hub
  works without an account and shows no lock. It offers the existing sign-in
  flow for the subscription check and the account's own records, and never shows
  another owner's records.

## First use and failures

- With no vehicle, the hub explains the vehicle-first path and opens the real
  vehicle form/list. With a vehicle, it opens real ledger entries and monthly
  indicators/export.
- With no vehicle and no verified subscription (inactive, signed out, offline or
  unavailable), the Android hub leads with what is free: "the first vehicle is
  free" and the way to the vehicles, then the trip calculator row with a lock
  (the calculator needs a verified Premium), then a compact Premium card with
  the access state and its one action (Premium options, sign-in or retry), then
  the retained-data and reputation notes. The whole Premium card is the action.
  A vehicle or a verified subscription brings back the usual hub.
- Loading shows a skeleton in the shape of that page; vehicle/status failures
  show actionable retry/error copy. No placeholder success is shown.
- Shift control is not implemented in this phase (DRV-18); the hub does not
  render a fake shift action. This is an explicit scope boundary, not an
  acceptance claim for shift forms.

## Typed numbers

Money and km fields of the work page (B-BR-DRV-02) read both signs, because a
keyboard may offer only the dot. A sign is never dropped in silence:

- With comma and dot, the last one is the decimal mark and the other groups
  thousands.
- One sign alone is the decimal mark of the region, or a thousands mark when it
  is the other sign and makes complete groups of three after a first group of
  one to three digits without a leading zero (`10.000` in Brazil). Otherwise it
  is the decimal mark (`12.50` is R$ 12,50, never R$ 1.250,00).
- More than two decimals of a real, more than three of a km, incomplete or mixed
  groups, a sign, an exponent and values above R$ 10 billion or 10 million km
  are refused with a message.

The platform, the ownership, the basis of a distance, the period of a goal and
the kind of a service are chosen in words; the stored codes stay the same and
never reach the driver. Android also takes the name of another platform or
service, and shows a text typed before there were choices as it was typed.

Every maintenance plan has its own button to record a service. A reading that is
not a number is refused instead of replaced by the previous one. Unknown empty
km show a dash.

Shared cases: [driver-work-v1.psv](../../../contracts/testdata/parity/driver-work-v1.psv).

## Evidence boundary

JVM route/state tests and owned-emulator Compose tests must cover the hub,
states and four-tab/back behavior. The driver mobile/day gates remain later.

## iOS Driver Hub

The personal hub offers signed-out manual shifts and account-scoped hosted accounting. Manual shift recovery works with the local vehicle and exact window. GPS is an explicit option for a running shift. See the [iOS GPS lifecycle](gps-lifecycle.md#ios-session-lifecycle) for stop conditions and evidence.

Hosted earnings require an explicitly selected platform, interval, IANA time zone and exact centavos. The person declares either an inclusive net or every item in the breakdown. An absent value stays absent. The hub can enroll the selected vehicle after vehicle-dataset consent and device verification. It submits the earnings with the original operation ID through the protected signed queue. A conflict parks the immutable entry and prompts review.

Retained earnings and signed report reads continue when paid access lapses. Building a new report requires the server's current `professional.report` capability. See the [revisioned reports contract](reports.md) for coverage and signed route requirements.

## B-BR-DRV-DAY / BUC-DRV-DAY — Today's take-home estimate

A local calculator in Work is free for each accessible vehicle, including
signed-out use. Vehicle limits and hosted Premium reports keep their own
access rules. A driver enters one day of net earnings after platform fees,
fuel, weekly rent, days worked per week (1–7), kilometres including empty
travel, other cost per km excluding rent and fuel, and a take-home goal.
An explicit zero is valid. No reads from other apps or the hosted service.

Allocate rent by working days and round this daily share and the distance
cost separately to centavos, half up. Subtract these two estimates and fuel
from earnings. Losses keep their sign. The goal percentage counts positive
take-home only, rounded down and capped at 100. A zero goal has no percentage.
The break-even rate per km covers all three costs over the distance entered,
rounded **up** to the next centavo when necessary. Zero distance gives no rate.
This estimate neither posts to the ledger nor replaces a shift or saved goal.

Charge an overnight shift entirely to its local start date. Choose today or
yesterday when entering it. Refresh these choices at local midnight and on resume.
Keep the selected start date and its input in place until the driver picks
a different date, even if a long pause moved it outside those two days. Save on
request only, replacing the last calculation for this owner (or guest) and
vehicle on this device. A date change starts empty unless that date matches
the saved calculation. Offer a way to clear it. Never sync or back it up.
What was typed and not saved survives rotation and leaving the page, in memory
only, per vehicle and for the account that typed it; another account never sees
it. When the server confirms that an account was deleted, erase its saved
calculations, shifts, earnings, payouts, goals, ledger entries and unsent
records for every vehicle. Signing out keeps them.
