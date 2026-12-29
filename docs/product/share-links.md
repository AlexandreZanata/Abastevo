# Share links and App Links

Owner request 2026-12-18 (growth: every share should bring a new user).
Implements SEO-34 of the [multilingual contract](landing/organic-growth-i18n-plan.md).

A shared link opens the app when it is installed and verified, otherwise a
public web page with the station or city prices and the Google Play button.

## Rules

- **B-BR-SHARE-01 — Canonical links.** The app shares only canonical web URLs
  on `https://abastevo.com.br`:
  - a station: `/postos/{station_id}/`, with the lowercase canonical UUID. A
    station known only by a legacy CNPJ identity has no share action;
  - the Home savings card: `/precos/{uf}/{slug}/`, the lowercase UF and the
    city name slug of D-SEO-01 (NFD, drop combining marks and apostrophes,
    lowercase, every run outside `[a-z0-9]` becomes one `-`, trim). Without a
    city, the card keeps the Google Play link.

  Links carry no query string, account, location or tracking parameter. The
  slug vectors are shared by the portal generator and the app in
  `contracts/testdata/share-links/slug-v1.psv`.
- **B-BR-SHARE-02 — Station share text.** Station name, then city and UF when
  known, then the link. It carries no price: prices change, and the page shows
  each price with its source and date.
- **B-BR-SHARE-03 — App Links.** `/.well-known/assetlinks.json` grants
  `delegate_permission/common.handle_all_urls` to `com.abastevo` (every Play
  app signing certificate of its lineage: the current key, its post-quantum
  companion and the key from before the 2026-11-17 upgrade, which older
  Android versions still see) and `com.anpfuel.app` (staging release
  certificate).
  The app declares a verified `https` filter for `abastevo.com.br/postos/`.
  An opened station link shows the app's station page, after the first-open
  terms gate; an identifier the station page does not accept shows its
  unavailable state. City links use B-BR-SHARE-05.
- **B-BR-SHARE-04 — Build gate.** The landing build rejects an
  `assetlinks.json` that is not a JSON array of `android_app` targets with the
  `handle_all_urls` relation, a known package name and colon-separated
  uppercase SHA-256 fingerprints.

Every station of the national directory has a portal page, indexed or not
(300 of 300 sampled in ten cities on 2026-12-18), so a shared station link never
lands on the not-found page. City pages exist for 389 of the 391 survey cities
of the week of 2026-12-06; the other two land on the not-found page, which links
back to the site.

## Use cases

- **BUC-SHARE-01 — Share a station.** The station page offers "Share station"
  next to its other actions. Android's share sheet receives the text of
  B-BR-SHARE-02.
- **BUC-SHARE-02 — Open a shared station.** A recipient with the app opens the
  station page in the app; without it, the portal station page with the Google
  Play button.

## B-BR-SHARE-05 / BUC-SHARE-03 — City handoff

A canonical city page or one of its eight fuel-specific pages opens the
municipality picker with the matching city
selected for confirmation, after the terms gate. Resolve a known state and
a unique slug against that state's catalog only. No match or ambiguity leaves
the picker usable. A link by itself never changes location preferences.

## B-BR-SHARE-06 / BUC-SHARE-04 — Public savings image

The Android share sheet receives a square graphic alongside the canonical city
text. Use only the public city, product, 50 L reference, surveyed prices and
ANP period. The editable simulation is private. Grant read access to one
random cache file only. Fall back to the text on an image failure. No automatic
posting to a social network or group.

## B-BR-SHARE-07 / BUC-SHARE-05 — Open ANP history

On the Android station page, regular gasoline at a canonical station has
a free action beside the city comparison. On tap open the web station's
`#anp-history` target in a browser, outside the app's verified link loop.
Use the portal language for English and Spanish and Brazilian Portuguese
otherwise. Offer a selectable link if no browser can open it. No request
is made before the tap. Use only the public UUID without query data.
Sharing keeps the original canonical URL. The web history has its own
survey dates, independent of the app's active survey. It may be incomplete
(see [B-BR-SEO-75](../enterprise/portal-routes.md)).
Premium city comparisons retain their existing entitlements.
