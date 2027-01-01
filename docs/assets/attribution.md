# Third-party attribution

This document lists open-source assets bundled with the ANP Fuel Prices app and their licenses.

## Fuel product icons (Phase 14)

### Source

Original glyphs drawn for this project by `scripts/assets/build-app-icons.py`. The SVG masters live in [fuel-icons](fuel-icons/README.md) and [home-icons](home-icons/README.md); the Android vector drawables in `app/src/main/res/drawable/` are written from the same shapes.

### Trademark policy (BR-014 / Phase 14.1.2)

Icons are **generic** fuel-industry symbols only. The app does **not** include:

- Petrobras, Ipiranga, Shell, or any retail brand logos
- Brand-specific pump artwork or trademarked color schemes tied to a distributor

### Icon mapping (`FuelProduct` → drawable)

| `FuelProduct` | Android drawable | Symbol |
|---------------|------------------|--------|
| `GASOLINE_REGULAR` | `ic_fuel_gasoline_regular` | Drop |
| `GASOLINE_PREMIUM` | `ic_fuel_gasoline_premium` | Drop with a spark |
| `GASOLINE_PREMIUM_GRADE` | `ic_fuel_gasoline_premium_grade` | Crown |
| `ETHANOL` | `ic_fuel_ethanol` | Leaf |
| `DIESEL_S10` | `ic_fuel_diesel_s10` | Lorry |
| `DIESEL_S500` | `ic_fuel_diesel_s500` | Tractor |
| `CNG` | `ic_fuel_cng` | Flame |
| `LPG_P13` | `ic_fuel_lpg_p13` | Cylinder |

The drawables carry their own colours; Compose renders them with `Color.Unspecified` tint.

### Legacy MDI icons

Previous generic icons from [Material Design Icons (Pictogrammers)](https://pictogrammers.com/library/mdi/) (Apache 2.0) remain archived under `docs/assets/icons/mdi/` for reference only.

### iOS copies

The iOS app uses the same fuel artwork, flags and 3D illustrations (pump, crown and contributors group, resized for 2x and 3x screens; `iosApp/Assets.xcassets/Artwork`), the Manrope and Source Sans 3 files in `app/src/main/res/font` with their OFL texts, and SVG outlines of [Material Icons](https://github.com/google/material-design-icons) by Google (Apache 2.0) in `iosApp/Assets.xcassets/Icons`.

## Games

The pictures of the five games were made for this project, from our own models,
scripts and drawings. The masters and the scripts are in
[road-classics-v1](games/road-classics-v1/README.md), and `kit/export.py` there
makes the `game_*.webp` files of `app/src/main/res/drawable-nodpi`. No picture
comes from a library or shows a brand, a card maker or a fuel company.

The lettering is TeX Gyre Bonum Bold and Bold Italic, version 2.004, by the GUST
e-foundry, in `app/src/main/res/font`. The files are unchanged. The app carries
their [GUST Font License](../../app/src/main/assets/licenses/GUST-FONT-LICENSE.txt).

The iPhone app bundles the same pictures, fonts and licence from these folders.

## ANP data source

Fuel price data originates from the Brazilian National Agency of Petroleum, Natural Gas and Biofuels (ANP). ANP datasets are public government information; see [docs/architecture/data-sources.md](../architecture/data-sources.md) for URLs and update cadence.

## Related documents

- [architecture.md](../architecture/android.md) — UI layer
- [glossary.md](../product/glossary.md) — `FuelProduct` domain terms

## Sign in with Google

The [Google Identity branding guidelines](https://developers.google.com/identity/branding-guidelines) supply the
[official full-color G](https://developers.google.com/static/identity/images/g-logo.png)
in [the Android drawable](../../app/src/main/res/drawable-nodpi/google_sign_in_g.png).
Google owns the mark. The button uses [Google Sans](https://github.com/googlefonts/googlesans)
at medium weight, subset to the localized button labels, and distributed under the bundled [SIL Open Font License 1.1](../../app/src/main/assets/licenses/google-sans-ofl.txt).
