# Store material

Everything needed for the Google Play listing, plus the reference for a future
App Store release.

| Path | Contents |
|---|---|
| [PLAY_STORE_READINESS.md](play-readiness.md) | Play requirements checklist with verdicts (valid / fixed / blocking / to confirm) and sources |
| [coins-store-answers.md](coins-store-answers.md) | What to change in Play Console and App Store Connect before Abastevo Coins is turned on, screen by screen |
| [helpdesk-store-answers.md](helpdesk-store-answers.md) | What to declare in Play Console before help reports reach users, screen by screen |
| APPLE_APP_STORE_ASSETS.md | App Store Connect screenshot, preview and icon specs (the iOS app is not published yet) |
| [../play-store-listing.md](play-store-listing.md) | Listing text (pt-BR default, en-US), metadata, alt text, graphics map |
| `screenshots/raw/` | Unedited emulator captures, opaque RGB PNG |
| `cards/` | The photographic pt-BR phone and tablet kit, and the earlier HTML templates |
| `listing-assets/` | Earlier exports; only the icon is still current |

## Photographic kit for Portuguese (Brazil)

From the repository root, use Node.js, Fontconfig and Inkscape 1.2 or later on
Linux. Rendering works offline. Choose a fresh output directory to keep earlier
screenshots out of the upload.

```sh
node docs/store/cards/build_play_kit.mjs /tmp/abastevo-play-foto
```

The [captions and reading order](cards/play-pt-BR.json) give each card one
benefit, one real capture and, when it helps, an enlarged crop of a real capture
(`focus`) over the screen. The crop is never redrawn, and there is no device
frame: Play may limit the promotion of listings that use device imagery.

The `captures/` files come from the tutorial emulator under its
[frozen display conditions](../assets/app-tutorial/CAPTURE_CONTRACT.md#frozen-conditions),
guest session, app 3.1.96, ANP week 13–19 Dec 2026, in São Paulo and Sorriso.
Each `sha256` pins the capture, so replacing one means updating its hash, its alt
text and its `focus` rectangle. The enlarged crop must cover the whole original
detail and stop before the next line of text, or the card shows words twice or
cut in half. For the route, wait until the blue line is drawn: the time and
distance appear first.

The six tablet cards share their copy between 7 and 10 inches. Each size brings
its own capture, hash and `focus`, because the app lays out more on a wider
screen. Both are drawn on the phone canvas, and the 10-inch set is exported at
1440 × 2560. The captures use the same conditions with the tablet `wm size` and
`wm density` listed under [Screenshots](#screenshots). Set the display before the
System UI demo mode: changing the density afterwards duplicates the Wi-Fi icon.
Keep the OpenStreetMap credit readable on the map card.

The renderer uses the app's bundled Manrope ExtraBold and official mark. The
[cover](cards/abastevo-station-dusk.png) is an AI-generated advertising scene
with an unbranded car at a gas station at dusk. The
[six backdrops](cards/abastevo-backdrops.png) are also AI-generated. They
illustrate driving situations and do not depict particular stations. The script
checks dimensions, opaque RGB output, file sizes and alt-text lengths.

Review `preview.png` and `preview-tablet.png` and compare the screens with the released app before
submission. Card 1 shows the Home card of
[B-BR-HOME-SAVINGS-01](../product/official-prices.md) and card 3 the detour
simulator opened from it, so the kit must not go live before a release that
contains both.

In the [main store listing](https://support.google.com/googleplay/android-developer/answer/9866151?hl=en)
select Portuguese (Brazil). In Graphics, use `feature-graphic-1024x500.png` for
the feature graphic and the numbered `phone/`, `tablet-7in/` and `tablet-10in/`
files in order for each device.
Upload one file at a time and wait for it to finish, because a new upload cancels
the one in progress. In the review step, label the feature graphic and every card
as created with AI: the backdrops are. Copy the corresponding alt text from
`pt-BR.json` where the Console offers a field for it. The previews and JSON are for
review only. Keep the icon and other locales separate.

## Screenshots

Captured on 2026-11-15 from the debug build of `origin/main` `93f3a88d` (and the
same tree with targetSdk 36 for the tablets) talking to the production origin
`https://abastevo.com.br`, on the owned API 36 emulator (`sdk_gphone64_x86_64`):

- app locale pt-BR (`cmd locale set-app-locales`), light theme, System UI demo
  mode (10:00, full battery and Wi-Fi, no notifications);
- `wm size`/`wm density` overrides: phone 1080 × 1920 @ 420 dpi, 7-inch tablet
  1080 × 1920 @ 280 dpi (sw ≈ 617 dp), 10-inch tablet 1440 × 2560 @ 320 dpi
  (sw 720 dp); all 9:16 so they qualify for Play promotion;
- cities: São Paulo, SP and Sorriso, MT; synthetic emulator GPS; no account
  signed in; vehicle label "Meu carro"; offline map packs and five survey weeks
  downloaded through the app.

The prices are real production data for the week 8–14 Nov 2026. Station names
and addresses are public ANP records. No personal data, contributor location or
photos of people appear. Recapture after visible UI changes.

## Regenerating the earlier cards

```bash
python3 docs/store/cards/build_cards.py            # all sets + feature graphic + icon
python3 docs/store/cards/build_cards.py --only phone
```

Requirements (tooling only, not app dependencies): Python 3 with Pillow and a
local Google Chrome or Chromium (pass `--chrome PATH` if it is not on `PATH`).
The template uses the app's bundled Manrope font and the approved brand icon.
Captions live in `cards/cards.json`; `{braces}` mark the highlighted words. Keep
captions short (they must stay under 20 % of the image) and free of claims or
calls to action — see the readiness doc §4.6.

Design: brand navy gradient (`#0d1d57` → `#050b22`) with blue `#0052f7` and mint
`#63e7a4` glows, white Manrope ExtraBold captions with mint highlights, the real
screenshot with rounded corners and no device frame. The feature graphic keeps
the icon, name and tagline centered and puts decoration only at the edges, as
Play asks.
