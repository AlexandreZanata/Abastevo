# Landing content, visual and decision contract

State: **LOCAL_DONE — APPROVED**, 2026-10-05. Scope: documentation and two static wireframe SVGs only; no website code, dependency, remote record or publication. Owner: [P25-T01](../../../ROADMAP.md#p25-t01) under the static landing plan (rules B-BR-L01–L07, use cases BUC-L01–L05). T01 wireframes and tokens approved by maintainer (D-L05).

This contract freezes what P25-T02–T05 build. Changing copy, section order, tokens or a claim class goes back through this document first.

## Typography amendment — user decision 2026-10-11

For the landing, use **Manrope** for headings, CTAs, navigation, cards, prices and
emphasis (700/800 for headings and 700 for prices); use **Source Sans 3** for
long text, descriptions, FAQ answers, legal copy and informational subtitles
(400/500). This supersedes the system-only family row below. Self-host official
variable WOFF2 subsets. Preload the Latin faces with `font-display: optional`
so a slow connection cannot shift an already visible page. Retain
`font-display: swap` on the less common Latin Extended faces, system
fallbacks, content-hash filenames and original SIL OFL 1.1 notices. Preserve the
approved vector wordmark; this does not authorize changing mobile typography.
Need/license/security provenance: `landing/static/assets/fonts/provenance.json`.
No runtime font CDN, new package or tracker is added. Include font bytes in
initial-transfer measurement and inspect layout/contrast after loading/fallback.

The follow-up visual/tutorial request uses branch `landing`; see the
bounded redesign plan.
The home opening introduces the genuine app gallery and tutorial section.
Only actual app captures may appear in mockups or step walkthroughs. Tutorial
captures come from [docs/assets/app-tutorial](../../assets/app-tutorial/README.md)
and follow its [capture contract](../../assets/app-tutorial/CAPTURE_CONTRACT.md):
derivatives keep the capture stem and quoted app labels match the current
pt-BR strings, so a changed app screen points at the page or field to update.

## Page inventory

| Path | Purpose | Indexed / sitemap | Notes |
|---|---|---|---|
| `/` | Product explanation, source distinction, links | Yes / Yes | One H1; six content sections plus footer |
| `/privacidade/` | Privacy statement (B-BR-L07) | Yes / Yes | Derived from maintained policy; see [Legal pages](#legal-pages-b-br-l07) |
| `/excluir-conta/` | Web path to request account/data deletion | Yes / Yes | Required by Google Play for apps with account creation |
| `/termos/` | Community terms | Yes / Yes | Reporting/moderation rules from the moderation policy |
| `/regulamento-abastevo-coins/` | Terms of the coins program | Yes / Yes | Portuguese only; the app links it before joining and from its rules |
| `/guias/` + 3 evergreen guides | Education (P26) | Yes / Yes | Retained unchanged by the redesign |
| `/ia/`, `/en/ai/`, `/es/ia/` | [Chat connection guide](../chat-connect.md), linked from the main menu and footer | Yes / Yes | Clearly label the offline example, local validation and provider limitations. No sign-in, credentials or live integration on the public site. |
| `/pesquisa-com-ia/` | Guide for research with AI: which page answers each question, how to read the dates and how to cite | Yes / Yes | Portuguese only; rules in [B-BR-SEO-79](#guide-for-research-with-ai) |
| `/como-usar/` | Tutorial hub: one list per subject with step counts, search, upcoming chapters | Yes / Yes | New in redesign (LR15); crawlable links, no placeholders |
| `/como-usar/<slug>/` | One chapter per catalog slug. TU01–TU35; TU18, TU24 and TU25 stay listed as planned until the app exposes them | Yes / Yes | Slugs are frozen; read one step at a time (all steps without JavaScript), step list beside, one capture or a written explanation per step. Screens that only exist after a server write are real app components rendered with a fictitious station and prices, labelled as such |
| `/billing/checkout/return/` and `/billing/checkout/cancel/` | Stripe return and recovery instructions | No / No | Static guidance only. Neither page reads a session identifier, confirms a payment or changes access. |
| `/404.html` | Real 404 | No / No | Short message with links to home and repository |

This contract does not cover a blog, dashboards, forms or a newsletter. Guides, city pages and translations are owned by the [organic growth and multilingual contract](organic-growth-i18n-plan.md), per decision 026.

### Guide for research with AI

- **B-BR-SEO-79 / BUC-SEO-79.** `/pesquisa-com-ia/` helps a person or an
  agent to find the page that answers a question about fuel in Brazil, read
  its dates and cite it. No account is needed. `/ia/` is the other page: it
  connects a chat to an account. Each one links to the other.
- The guide owns the full citation text, in two forms: with the sentence
  "Média calculada pelo Abastevo." for a mean, and without it for a single
  price or a range. Other pages state the rule in one sentence and link here.
- It names only addresses that answer: the public routes of the site, the
  catalog and the stable CSV of `/dados/`, the open toll base, the short
  answer `GET /v1/public/fuel-prices` and its OpenAPI file. A release that
  lacks one of them removes its line from the guide and from `llms.txt`.
- It says what a page shows below five stations. A summary row keeps the range
  without a mean. A city below five stations has no summary, only the prices of
  each station, so the text sends the reader to the station page, which names
  the fuel.
- It says that the weekly price is a reference for the surveyed week and not
  a live price, that the means are calculations of Abastevo, and that ANP does
  not endorse the site. It grants no licence: the note on `/dados/` rules the
  reuse. It never promises that an assistant cites the site.
- `llms.txt` opens with what the site is, how to cite and the data. Guides,
  tools and feeds come after. Translated tutorials enter as one hub line per
  language. The file stays below the limit in `scripts/check.mjs`.
- English and Spanish readers see the footer link marked as Portuguese, until
  a reviewed translation exists.

### Sources on the about page

- **B-BR-SEO-80 / BUC-SEO-80.** `/sobre/` lists the main sources of the whole
  site in one table: source, data, rhythm of the source and the page that uses
  it. Each source opens its original address, and a row with two data sets
  opens both. The rows come from the source
  registers ([general](../../architecture/sources/register.md) and
  [road costs](../../architecture/sources/road-costs.md)); a new source of a
  public page adds its row in the three languages.
- The rhythm is written only when a register states it. The others say
  "Conforme a publicação". No row promises a date.
- OpenStreetMap and Sem Parar are named as not being public bodies, each with
  its licence. A line says that other sources are named on the page that uses
  them, so the table never reads as complete. No logo of an agency is shown and
  the independence sentence stays.
- The editorial policy gives the citation rule in short and links the
  guide, which owns the text (B-BR-SEO-79).
- The app has paid features. A page says so in the present and repeats that no
  payment changes the trust of a price.

### Application cards

- **B-BR-WEB-04.** Only published homes mark Android available and use the
  verified `home_app` campaign. Keep the first vehicle free and the Premium
  limit of three on the same device. The iPhone card offers the local price
  search until the App Store release. It has no install URL or offer.
- **BUC-WEB-04.** After the gallery, readers can open Google Play, check
  prices online or view the repository and copy its address. Show success
  for two seconds only after a confirmed write. Otherwise offer manual copy.
  Retain visible credit to the project and its creator.

### Calculator download card

- **B-BR-WEB-03.** Only published calculators and their hub offer the map
  card. Encode the same verified Play URL and fixed calculator campaign in
  a local QR image at build time. Never include the page or form values.
- **BUC-WEB-03.** A desktop reader scans the code beside the description.
  On a phone the description fills the row. Both readers can use the same
  Play link without JavaScript. The result and sharing controls stay separate.

### Navigation and anonymous counts

- **B-BR-WEB-01.** Keep the HTML, canonical links, focus, browser history and
  native navigation intact. Never hide a readable page while waiting for
  another one or delay a navigation for animation. Show a transient status
  only on slow local page changes. Remove it after cancellation, restore
  from the back/forward cache and page exit. Support reduced motion, static
  reading without scripts and native controls when a request fails.
- **B-BR-WEB-02.** Count one visit per public document activation, never on
  hash changes or back/forward cache restores. Count actual Google Play
  activations for the Abastevo listing separately. Keep the event and one
  of five fixed categories only. Exclude private surfaces and account exits.
  Suppress both events with Do Not Track or Global Privacy Control. Never
  send a URL, input, identity, cookie or referrer to the measurement endpoint.
  Failure has no effect on the user action. Counts are neither unique people
  nor verified installations.
- **BUC-WEB-01.** A reader follows an internal link, sees immediate feedback
  when the response takes time and can go back normally. The editor reserves
  space for its asynchronous survey and replaces it with dates and coverage
  or a retry message. The optional contributors list has loading placeholders
  only during a real request. Success, an empty list, unavailable API and
  failed requests all end the loading state. Reading and account use require no
  telemetry permissions.

## Information architecture freeze (LR02) — 2026-10-11

Home section order for the redesign (plan §Visual direction): compact header →
text hero with an authentic Android-home mockup (LH01 amendment below) → quiet principles strip → app gallery
(`#aplicativo`, existing anchor kept) → feature stories → tutorial teaser
(`#tutoriais`, new) → source explanation (`#fontes`, new) → project/privacy
(`#o-projeto`, existing anchor kept) → FAQ (`#faq`, new) → availability
(`#disponibilidade`, new) → footer. Existing anchors `#como-funciona` and
`#aplicativo`/`#o-projeto` keep their names; new anchors land with their
sections (LR10–LR12/LR15), never as empty targets.

Chapter slugs are frozen to the parenthesized slug in each TU01–TU30 catalog
heading (e.g. TU02 → `/como-usar/escolher-cidade/`); never renumber chapters,
never add city/keyword doorway pages. Hub subjects: city and prices
(TU01–TU09), account and community (TU10–TU21), stations and settings
(TU22–TU28), help and offline use (TU29–TU30). Step counts come from each
`lesson.json`. Published chapters are listed as links; the others sit under a
closed "Próximos tutoriais" with `Em breve` (accepted capture, chapter
pending) or `Planejado` (gated per LR01). Chapter codes and development notes
are not shown. The prelaunch store notice stays
`Em breve na Google Play` (plain text, B-BR-L03) until a verified listing.

## Verified-feature inventory and claim classes

Public wording follows the class of each capability. Classes are checked against repository state on 2026-10-05; none of them is a production claim.

| Class | Meaning | Allowed wording |
|---|---|---|
| **E1** | Exists in the preserved Android code and was released earlier under the previous name (APK on the upstream repository) | Present tense, framed as the project's foundation; no download link to the older release (B-BR-L03) |
| **E2** | Integrated in this repository (backend and Android phases merged), not released, device validation owed | Future wording, or the real capture with its date. Never call the app itself “em desenvolvimento” ([store state](#store-state-wording)) |
| **P** | Planned only | “Planejado” wording, never present tense |

| Capability | Source | Class |
|---|---|---|
| Browse ANP weekly price surveys by fuel, state and city; works offline | README imported features | E1 |
| Up to 3 vehicle profiles and estimated full-tank cost | README imported features | E1 |
| Optional one-shot device location, navigation to Maps/Waze, local price-drop alerts | README imported features | E1 |
| Community price observations, source/date/condition display, “unknown/disputed” outcomes | [Product contract](../overview.md), PROGRESS P19–P24 | E2 |
| Photo contribution with private evidence limited to 24 hours | [Local media policy](../../security/media-location-policy.md), PROGRESS P21 | E2 |
| Free accounts (username + saved account key; provider/email paths code-present but device-gated, tutorials pending proof), ratings, 280-character comments, votes, reports | [Free account access](../../security/free-account-access.md), [moderation policy](../community/moderation.md), PROGRESS P22, LR01 route audit (`AuthViewModel`, `AnpNavGraph`) | E2 |
| Paid optional hosted benefits | Product contract (LATER) | P — not mentioned except the “payment never buys trust” commitment |
| Ethanol-versus-gasoline comparison | No verified feature | Excluded from copy and FAQ until a feature exists |
| “Cheapest near me”, savings figures, coverage claims, user counts, ratings | No evidence | Forbidden (B-BR-L01) |

## Copy deck (pt-BR)

Frozen strings for the home page. Section order matches the [wireframes](#visual-contract). Brackets show the store state.

**Title** `Preços de combustíveis no Brasil por cidade | Abastevo`
**Meta description** `Compare preços de gasolina, etanol e diesel no Brasil por cidade e posto, em reais por litro. Confira a data da pesquisa da ANP e os relatos da comunidade.`
**H1 (owner-approved):** `Mais informação para quem vive na estrada.` The visible heading comes from `home.hero.title` in each locale dictionary. The page title metadata retains the descriptive fuel-price wording.
**Language picker:** The shared header marks the current language and offers plain links to published translations, falling back to the corresponding locale home. Draft languages are omitted.
**Lead:** `Compare gasolina, etanol e diesel na sua cidade.`
**Guest search and Android installation.** The localized GET form precedes
both app actions. It works without JavaScript and never requests location.
The [national retail display](../../backend/anp-ingestion.md#weekly-national-retail-display)
uses the same inline vector pump at every width. The selector changes only
the search. Forum account instructions belong in the account FAQ.

- A published build places the verified `com.abastevo` Google Play link in
  the hero and again in the Android card after the gallery. Both use the
  same validated URL and translated labels. The outline action leads to
  `#aplicativo`. The GitHub card keeps its repository and copy actions.
- A prelaunch build keeps only the gallery link in the hero and a static
  availability notice on the Android card. It omits store links, installation
  metadata and Google sign-in instructions from the home.
- Published homes invite readers to create a free account **inside the
  Android app** for forum participation. The Android card explains the local
  vehicle limits. “Continue with Google” depends on the app configuration,
  so show it as an option when available and retain “Create account” as the
  alternative. The site collects no credentials or payment information.
- All three languages follow this flow without JavaScript. A shared template
  change updates the sitemap dates for all three homes. Keep price sources
  separate and avoid claims of guaranteed savings, coverage or rankings.

**Illustrative comparison** (heading `Comunidade e ANP, lado a lado`; label `Exemplo ilustrativo · dados fictícios`): two cards with the fictional place `Posto Exemplo` and the fictional value `R$ X,XX`; the community card reads `Observação enviada por pessoa · há algumas horas · apoio visível`; the ANP card reads `Levantamento publicado pela ANP · semana da pesquisa · não é preço da bomba agora`. Example values are always visibly fictional (no realistic price); text alternative: “Exemplo ilustrativo com dados fictícios: a mesma pergunta respondida pela comunidade e pela referência da ANP.”

**Explore.** The contribution card opens the localized price-photo tutorial.
It describes sending the observed pump price from the app. The other cards
lead to station search, methodology and official enforcement records.

**Audience.** Everyday drivers compare dated prices, rideshare drivers
estimate the cost of a fill-up and small fleet operators can compare cities
when planning fuel stops. The home makes no fleet management offer.

**O projeto:** `Código aberto, com fonte e data à vista. Participar da comunidade será gratuito; pagamento nunca aumenta a confiança de um preço (planejado).` plus link `Ver código no GitHub`.
**Privacidade em resumo** (each line must stay true at publication, see legal pages): `Consultar preços não exige conta nem localização.` · `Contamos visitas e cliques sem cookies de medição ou identificadores pessoais.` · `Fotos de comprovação serão privadas, apagadas em até 24 h (política do projeto).` · `Código aberto sob licença MIT.`

**FAQ.** Native `<details>` explain available station prices, the dated
[ANP survey](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas),
community reports and free guest access. A free account allows posting and
replying in the forum. Payment never improves price confidence or ranking.

**Footer:** links `GitHub · Privacidade · Excluir conta · Termos · Contato`; text `Código aberto sob licença MIT. Não afiliado à ANP. Dados de preços da ANP: gov.br/anp. Marcas e nomes citados pertencem a seus titulares.` and a pointer to [TRADEMARKS](../../../TRADEMARKS.md). The Google brand attribution is added only at store activation, copied from the guideline current then.

## Legal pages (B-BR-L07)

**Google Play check** (source and date recorded, as required): Play Console Help, [account deletion requirements](https://support.google.com/googleplay/android-developer/answer/13327111), read 2026-10-05: an app that lets users create an account must provide an in-app deletion path **and a web link where users can request account and data deletion**; this applies even if parts of the app work without an account; Data safety deletion questions must be completed. [User Data policy](https://support.google.com/googleplay/android-developer/answer/10144311), read 2026-10-05: a valid privacy policy is expected in the store listing and inside the app, and data practices must be disclosed in the Data safety section. This is a dated reading of Google's help pages, not legal advice or a compliance claim; it is repeated at listing time.

| Page | Content sources | Must state | Must not state |
|---|---|---|---|
| `/privacidade/` | [Security and privacy plan](../../security/security-privacy.md), [location/media policy](../../security/media-location-policy.md), [free accounts](../../security/free-account-access.md), [backend notice draft](../../security/privacy-notice.md) | Data categories (device contributor key, account email/provider identity, photos, location, price facts), purpose, retention, who can access, rights, backup aging, contact (D-L04), first-party counts and opt-outs | Legal approval, response deadlines (legal review sets them), shipped status of unreleased features |
| `/excluir-conta/` | Rights workflow in the privacy plan, account erasure rules | How to request deletion without the app (contact channel), what is deleted, what remains anonymized, backup delay up to the backup horizon | Automated deletion that does not exist; identity disclosure without proof |
| `/termos/` | Community moderation policy | Reporting, reviewed removals, no automatic deletion by votes, free participation, MIT software license vs. name/logo rights | Moderation powers that do not exist |
| `/regulamento-abastevo-coins/` | [Coins rules](../community/coins.md), compared by `landing/tests/coins-terms.test.mjs` | Every amount, limit and term that the code applies, that coins have no money value, and that the program is open only when the app shows it | Payment for work, a draw or a prize, an open program, a rule that the code does not have |

**Retention reconciliation (resolved).** The README and the media policy state that app-owned photos expire within **24 hours across all copies**. The retention table in the privacy plan lists sanitized evidence at 14 days; that line is the earlier v1 baseline, and the same document states that the P15 media target replaces it. The [media policy](../../security/media-location-policy.md) supersedes it and records the 14-day behavior as an implementation gap until forward changes pass tests. Decision: public wording uses 24 hours, labelled “política do projeto”, never as a guarantee for released software until the production release evidence exists.

**Documentation gap found (blocks T03 wording, not T02).** The backend privacy notice draft and the privacy plan inventory still say accounts and email are “not collected in MVP”, while the adopted [free account design](../../security/free-account-access.md) collects email-code, Google and Apple identity. The privacy page cannot be written from the older sentence. A bounded refresh of those two documents (or an explicit statement in T03 evidence of which text governs) must precede T03's legal pages.

## Owner decisions and observations

| ID | Status | Evidence (2026-10-05) |
|---|---|---|
| D-L01 | **Resolved by observation** | `github.com/AlexandreZanata/brazil-fuel-prices` returns HTTP 301 to `https://github.com/AlexandreZanata/abastevo`, which is public, MIT-licensed, default branch `main`; the repository description and website fields are empty. The canonical repository URL for the site is `https://github.com/AlexandreZanata/abastevo`. The local `origin` still uses the old name (works through the redirect; changing it is a separate local choice). The plan and ROADMAP are updated accordingly. |
| D-L02 | **PENDING — maintainer confirmation** | Public registry data shows `abastevo.com.br` registered on 2026-09-28 with Cloudflare name servers and no resolving address or web response at check time; the registrant is not disclosed. Ownership is **not verified**; the maintainer confirms whether it is theirs, or chooses another origin. This is not a trademark or availability clearance. |
| D-L03 | **Criteria frozen, choice PENDING** | See [Hosting criteria](#hosting-criteria). If D-L02 is the maintainer's domain on Cloudflare, Cloudflare Pages is the natural fit. |
| D-L04 | **PENDING** | Role mailbox or repository issue tracker. Needed before the legal pages and `security.txt`. |
| D-L05 | **APPROVED 2026-10-05** | Wireframes and tokens reviewed and approved by maintainer. |
| D-L06 | **Decided: default** | `landing/` in this repository under the existing gate; separate repository only on explicit request. |
| D-L07 | **PENDING (T04)** | Default direction: normal crawlers allowed; AI-crawler policy recorded at T04. |
| D-L08 | **PENDING (store publication)** | Public listing URL and package identity after the app exists. |

## Hosting criteria

Evaluate the chosen host against these before publication (document the verification at selection): custom response headers (security headers, preview `X-Robots-Tag`, per-path cache), redirects (HTTP→HTTPS, `www`→apex, trailing slash), real 404 status, automatic HTTPS, preview deployments, access-log privacy posture, cost/limits and rollback to a previous immutable artifact. Observation on 2026-10-05 from search summaries (re-verify at selection): GitHub Pages does not allow custom response headers (only in-document `meta robots` is possible); Cloudflare Pages and Netlify support a `_headers` file; Netlify marks its default deploy preview URLs `noindex`. The plan's artifact is host-neutral; only the headers/redirects source files depend on the choice.

## Visual contract

Maintainer-reviewable static artifacts: [375 px wireframe](../../assets/landing/wireframe-375.svg) and [1280 px wireframe](../../assets/landing/wireframe-1280.svg). They are low-fidelity (structure, hierarchy, copy), generated as plain SVG with no script, font file, image or external reference, and are **not** the final visual style. Layout decisions captured there:

- Mobile: one column; header logo plus three anchor links in a row (no JS); hero, comparison cards stacked, three step cards stacked, optional profiles as a list, project block with privacy summary card, app card, FAQ as full-width disclosures, quiet footer.
- Desktop: content width about 60 rem (960 px); hero with the illustrative comparison beside the introduction; three columns for “Como funciona” and “Para quem é”; project block as two columns; app and FAQ side by side.
- One primary outline link (“Ver no GitHub”) and one plain-text store notice; no sticky bar, popup, carousel, autoplay, countdown or repeated download banner.

**Frozen tokens** (names are contract, final CSS names follow):

| Token | Value | Use |
|---|---|---|
| `--ink` | `#0b1849` | Headings, primary text (taken from the approved wordmark fill) |
| `--text-muted` | `#44506b` | Body secondary text |
| `--link` / `--focus` | `#0042c5` | Links, outline control, focus ring (3 px, 2 px offset) |
| `--brand-blue` | `#0052f7` | Non-text brand accents only |
| `--green-text` | `#03664b` | ANP label text |
| `--surface` | `#f5f8fc` | Alternate section background |
| `--footer-bg` | `#eef2f9` | Footer |
| `--tint-blue` / `--tint-green` / `--tint-amber` | `#e9f0ff` / `#e8f6ef` / `#fff3dc` | Label pills (`--ink` or `#7a4b00` text on amber) |
| `--line` | `#c5cee0` decorative / `#7b87a3` interactive boundary | Card and control outlines |
| Type | System font stack; 16 px base, line height 1.6; H1 about 2–2.75 rem fluid; H2 1.5–1.75 rem; small 0.875 rem | No remote fonts |
| Spacing | 4 px base: 4, 8, 12, 16, 24, 32, 48, 64, 96 | Section padding 48–96 |
| Radius / shadow | 8 and 12 px, pill; no shadows except focus | Calm, flat |
| Breakpoints | 48 rem (three-column rows), 64 rem (two-column hero/project) | Plus 320 px minimum |
| Touch target | At least 44 × 44 CSS px | Links in header/footer get padding |

Contrast ratios computed from the WCAG relative-luminance formula on 2026-10-05:

| Foreground on background | Ratio | Target |
|---|---|---|
| `--ink` on white / surface | 16.92 / 15.89 | AA text 4.5 |
| `--text-muted` on white / surface / footer / blue tint / green tint | 8.06 / 7.57 / 7.18 / 7.05 / 7.24 | AA text 4.5 |
| `--link` on white / surface / footer | 8.12 / 7.63 / 7.23 | AA text 4.5 |
| `--green-text` on white / green tint | 6.99 / 6.27 | AA text 4.5 |
| `--link` on blue tint | 7.11 | AA text 4.5 |
| `#7a4b00` on amber tint | 6.74 | AA text 4.5 |
| `--brand-blue` on white (graphics) | 5.92 | Non-text 3 |
| `#7b87a3` interactive boundary on white | 3.60 | Non-text 3 |
| `#c5cee0` decorative outline on white | 1.58 | Decorative only; never the sole indicator of a control |

**Dark appearance (fused Codex grayscale, owner-authorized 2026-10-11/12):**
the site follows the OS scheme with a header toggle and persisted choice;
the navy wordmark is shown through a CSS presentation filter only in dark
mode because no light-background wordmark variant exists. Measured dark
pairs AA (body 19.08, muted 10.48, links 17.47, dark-text-on-button 16.13).

**New-tab policy:** store and GitHub CTA buttons open a new tab with
`rel="noopener"`; text and legal links keep same-tab navigation.

## Visual revision (LR03) — 2026-10-11

Composition reference: `docs/assets/landing/redesign-20261011/landing-reference-v2.html`
(authored HTML/CSS with unmodified app PNGs; the AI-generated concept is
superseded and excluded). It is a reference, not production markup.

Explicit supersessions of the P25 flat contract above:

| Old token | Revised value | Scope |
|---|---|---|
| Content width ~60 rem (960 px) | 1152 px max, 32 px gutters (measured from reference) | Desktop layout |
| System font stack | Manrope (headings/CTAs/nav/cards/prices, 700/800, 700 prices) + Source Sans 3 (prose/FAQ/legal, 400/500), self-hosted WOFF2, swap fallback (see Typography amendment) | Type |
| No shadows | One soft device-frame shadow only (`0 16px 24px #0b184915`); content cards stay flat | Gallery/tutorial phone frames |
| 8/12 px radii | 16 px gallery cards, 20 px tutorial visual, 23–29 px device frames | Frames |
| `--text-muted #44506b`, `--surface #f5f8fc` | Muted `#53617b`, pale `#f4f7fc`, line `#dce3ee`, teal `#03664b` (same as `--green-text`), red `#df231b` for tutorial overlays only | Palette |
| H1 2–2.75 rem fluid | H1 56 px desktop / 32–40 px mobile, body 18 px, section H2 30–36 px (measured from reference; verify at LR10–LR12) | Scale |

Measured WCAG contrast (relative-luminance formula, 2026-10-11): navy on
white 16.92 / on pale 15.76; muted on white 6.24 / on pale 5.81; blue on
white 8.12; teal on white 6.99 / on pale 6.51 / on `#edf6f2` 6.34; white CTA
text on blue 8.12. All meet AA text 4.5. Red `#df231b` is never body text.

Logo provenance: brand SVGs under `docs/assets/brand/` used verbatim (reference
`209 px` header / `145 px` footer wordmark widths are measured, not new
artwork). Prototype deviations kept out of production: red focus ring and
tutorial overlay red stay prototype-only; production keeps the 3 px `--link`
focus ring. No phone mockup in the hero; device frames only in gallery and
tutorial sections. Wireframes `wireframe-375.svg`/`wireframe-1280.svg` remain
the approved low-fi structure; this revision changes style tokens, not layout.

## Identity assets

Use only approved sources under `docs/assets/brand/`: [logo SVG](../../assets/brand/abastevo-logo.svg), [wordmark SVG](../../assets/brand/abastevo-wordmark.svg), [app icon SVG](../../assets/brand/abastevo-app-icon.svg) and [1024 px icon PNG](../../assets/brand/abastevo-app-icon-1024.png). T04 derives the favicon set (SVG, ICO, 180, 192, 512), `site.webmanifest` icons and the 1200×630 social image from them with recorded provenance; no new logo, lettering or illustration is created.

## Approvals and open inputs

Required before T02 opens: **D-L05** (maintainer reviews the wireframes, copy deck and tokens above) and confirmation of **D-L02**. Required before T03's legal pages: D-L04, the privacy-document refresh described above. Not required for T02: hosting choice (D-L03), crawler policy (D-L07), store listing (D-L08). No dates, traffic, costs or remote identifiers are invented.

## Validation record

Checks run for this docs-only task: local link and anchor check of this contract and the plan; SVG well-formedness and absence of script/image/external references in both wireframes; rendered-image inspection of both wireframes at their native widths; contrast computation as listed; character counts of title and description; repository, redirect, releases and registry observations dated above; `git diff --check` and scoped secret/private-data review. No browser acceptance, runtime or publication check is claimed.

## LH01 visual amendment — 2026-10-11

LH04 synchronization (2026-10-12, explicit user instruction): adopt the text,
GitHub/Google Play two-line action buttons and four-point hero strip from the
local 8099 preview (landing-refresh df2b992). Keep LH01–LH03 authentic mockup,
six illustrations, external source badges and grayscale theme. Header links
remain accessible through a native disclosure when the action buttons occupy
the header row. Prelaunch Play treatment is a non-link status; only the verified
published build state may turn it into a store link. GitHub opens a separate
tab with noopener and retains a usable accessible name at narrow widths.

The maintainer explicitly replaces the illustrative comparison in the opening
with a professional responsive Android mockup using the real home capture.
This supersedes the prior no-phone opening and illustrative comparison copy
for this block only. B-BR-L01/L02 and BUC-L01/L02 remain: original app pixels,
source/week context, explicit development status, no invented prices or live
map claims. Generated cartography is decorative and labelled illustrative;
ANP and community callouts remain semantic HTML. Since 2026-12-30 only a
prelaunch build states the development status. The existing source section
continues to explain the distinction. Theme preference stores only light/dark
locally, with system default and graceful storage-failure handling.


LH03 refinement (2026-10-12, explicit user instruction): replace dark navy/blue
theme surfaces and accents with black/grayscale surfaces and prominent white
text. Exactly one theme action icon is visible at any time on desktop/mobile.
Regenerate the check/clock and contribution-camera artwork, then normalize solid
ink and trace actual SVG geometry so alpha holes, dark smudges and blurred marks
cannot appear in the final pictograms. Original PNG inputs remain documented.

LH02 refinement (same user session): the desktop artwork occupies the same grid
row and exact height as the headline/description. Both semantic source badges
sit below the artwork, outside the phone screen. Background uses an artistic
Brazil silhouette with symbolic station lights, without asserting app coverage.
Six generated-then-traced SVG pictograms illustrate consult/check/contribute
and private driver/ride-hailing driver/small fleet cards; card text is retained.


## LH05 illustrated landing amendment — 2026-10-12

The owner requests the warm illustrated landscape composition of the supplied
reference: cream canvas, green emphasis, city, road, trees and sun around a real
Android home mockup. Generate a separate text-free landscape and six minimal
action/persona scenes, each with a unique dominant color (blue, green, orange,
violet, teal and rose). Keep copy semantic HTML and real app pixels untouched;
art is illustrative and never coverage or current price evidence. Keep existing
prelaunch/store semantics and neutral dark mode. Preserve OpenCode changes at
landing 41d1372: 12px gutters, revised brand scale, removed hero statistics and
its 404 recovery header. Only hero/cards and necessary responsive styling are
authorized. Ship responsive hash-named WebP derivatives with explicit dimensions,
lazy card loading and verified hashes/size budgets; keep masters out of dist.

LH05 follow-up: the owner rejects a contained illustration block and requests
an edge-to-edge, first-viewport hero using the supplied flat editorial landscape
reference, with a 3840×2160 master/export and reusable matching trees, skyline,
road and vehicle assets. The landscape belongs behind the whole hero, outside
the content-width container. Preserve a readable left copy area, authentic phone,
source/date disclosure, the completed six category scenes and OpenCode changes.
The full-height opening supersedes the earlier equal copy/art-height constraint.
Record generator-native dimensions separately from any 4K export dimensions.

## LH06 fleet action and Android framing amendment — 2026-10-12

The owner authorizes regenerating only the small-fleet illustration: a person
actively organizing fuel costs beside a few vehicles, in the same soft 3D family
as the other five cards and retaining the exclusive rose accent. The other five
artworks remain byte-identical. The landscape remains full bleed, while header
controls and hero foreground use the site's standard 72rem container and 12px
gutters. Refine the device as an Android handset with a centered small punch-hole
camera, subtle metal frame, narrow bezels and side controls; no iOS notch. Keep
the authentic Android screenshot untouched, selecting at least the existing
720px derivative for a sharper display. Keep source badges outside the screen.

## LH07 minimal opening amendment — 2026-10-12

The owner explicitly rejects the illustrated hero background and authorizes a
minimal professional opening instead. Remove the landscape from the homepage
and emitted runtime art manifest; retain generated masters for later reuse.
Use a clean neutral background, restrained geometric device support, balanced
typography/spacing and the existing authentic Android mockup. Header/foreground
keep the standard container. Preserve six card artworks, current buttons/copy,
source/date disclosures, prelaunch status and black/grayscale dark mode. The
latest instruction supersedes the LH05/LH06 landscape presentation requirements.

## LH08 minimal monochrome and light-only amendment — 2026-10-26

The owner requested a minimal, professional black/white presentation with one
green accent, borderless tiles, pill controls and a single quiet primary action,
applied to the landing and to the generated static portal pages. The owner then
removed dark mode: the site ships a single light theme with no theme toggle,
no dark palette and no theme script. This supersedes the LH01/LH07 dark-mode
requirements. Existing copy contracts, six card artworks, the authentic Android
mockup, source/date disclosures and prelaunch status are preserved.

## LH09 Uber-style home amendment — 2026-10-26

The owner selected the Uber-style alternative as the main home: black top bar
and footer, an illustrated road/car/city hero with a working search hand-off
to `/consultar/?uf=..&q=..`, suggestion cards, a persona feature, a black
open-data band and the authentic app gallery followed by Android/GitHub
channels. The "O projeto" panel and the open-data map image were removed at the
owner's request; independence, MIT and no-tracking statements moved to the
footer. The real Android captures remain in the gallery instead of the hero.
This supersedes the LH06/LH07 hero device requirement.

LH09 follow-up (same day): the open-data band became a mirrored feature with the
owner-supplied open-data scene ([brief](../../assets/landing/open-data-20261026/BRIEF.md))
and a three-item list. On desktop each feature's copy column, from title to
buttons, matches the height of its art tile.
The "Explore o que dá para fazer" cards then moved into a black band directly
under the hero, with larger art, one short line each and an arrow; on phones
they scroll horizontally with snap points.


## LH11 tutorial captures amendment — 2026-11-17

Owner scope: replace the 1220 × 2712 gallery and tutorial captures with the
17 Nov 2026 Android captures under the
[capture contract](../../assets/app-tutorial/CAPTURE_CONTRACT.md), finish every
published `/como-usar/` chapter, add in-app steps to every guide and
calculator, and polish sections inside the LH08–LH10 style.

- **Gallery.** `#aplicativo` shows six 9:16 captures in product order: ANP
  weekly prices, community and ANP on a station page, route to a station,
  tank-fill cost, survey weeks, forum. The section head is the title alone
  (owner request, 2026-11-17) and never names an app version; source and
  week stay visible in the captures, their captions and alt text, and the
  capture date in the tutorials and guides. On phones it is one snapping row;
  no script, autoplay or carousel control.
- **Derivatives.** Only files listed in
  `landing/static/assets/app/provenance.json` ship: WebP at 360, 720 and
  1080 px from the 1080 × 1920 masters with the recorded parameters, named
  `<feature>-<NN-slug>-<width>w.webp`. A 1080w file above the 120 KiB budget
  is not shipped. A derivative no page uses is removed with its entry.
  Captures marked `emulatorArtifact` or `knownIssue` in the manifest never
  ship.
- **Chapters.** A step quotes the exact pt-BR label and highlights the
  control on the master pixels. A screen that cannot be shown (protected
  against capture, emulator camera scene, known app defect) is a text-only
  step (`textOnly` in `lesson.json`) that says why; nothing is mocked up. The
  sixteen published chapters are `Disponível`; unpublished ones keep
  `Em breve`/`Planejado` without a link. Chapter text never states a store
  listing.
- **Guides and calculators.** Every guide has "Como fazer no aplicativo"
  (2–5 numbered steps, 2–4 captures, link to the chapter) and every calculator
  "No aplicativo". Wording follows the claim classes above: dated captures,
  dated ANP reference, community apart from ANP. Station ratings and
  comments stay "em breve" while the app keeps them behind its feature flag.
- <a id="store-state-wording"></a>**Store state wording (2026-12-30).** Guides,
  calculators and tutorials ship with the same text in both store states, so
  they never say that the app is in development. They say that the captures
  are real, when they were taken and which data is fictitious. Only the home
  names the store state, through its `prelaunch` and `published` messages. A
  correction of this kind changes no fact, so it keeps `dateModified` and the
  translations stay current.
- **Home refinements (owner request, 2026-11-17).** The heads of "Preços por
  estado", "Guias populares", "Ferramentas" and the gallery are the title
  alone, with no intro line. A secondary action is an outline button (1 px
  `--ink` border, no underline) beside the solid primary button. Guide and
  calculator cards are white with a 1 px `--line` outline: title, summary and
  an arrow at the foot, plus the category above the title where a list mixes
  categories (home, "Leia também", a calculator's related guides). The two
  feature art tiles are flat `--surface` with no gradient; from 80rem up they
  keep the LH09 equal height with the copy column, and between 64rem and
  80rem they stay square. The Android and "Código disponível" cards lead
  with icon and title, then the description, then the actions, with no
  divider; the prelaunch store notice is a plain white status row, never
  styled as a button, and "Copiar link" is white with an ink outline.
- **Tutorial pages (owner request, 2026-11-17).** On the hub, a published
  chapter is a white outlined card and the whole card is its link (one link
  per card, on the title); an unpublished chapter is a flat, quieter tile
  with no link, as B-BR-LH10-02 requires. Each card shows the TU number, the
  availability label, the title and the step summary. A chapter ends with two
  equal previous/next buttons, each a direction label over the chapter title,
  centred.
- **Enlarged captures (owner request, 2026-11-17).** With JavaScript, a
  click or Enter on any app capture (gallery, tutorial step, guide or
  calculator strip) opens it larger in a native modal dialog over a blurred,
  darkened page, with its alt text as caption. The close button, a click
  outside the capture or Escape closes it and returns focus. Without
  JavaScript the captures stay plain images; no dialog markup ships in HTML.
- **Hero art (owner request, 2026-11-17).** The road, car, skyline and trees
  scene of LH09 is replaced by one hand-authored SVG: the approved brand mark,
  unchanged, on a dotted field with two route ribbons in the mark colours,
  map pins and two abstract interface cards. It carries no text or numerals
  and is decorative (`alt=""`), never price or coverage evidence. Master and
  composing script: `docs/assets/landing/hero-mark-20261117/`.
- **Hero search and tab icon (owner request, 2026-11-17).** The two search
  fields carry their icons in small white chips joined by a hairline. With
  JavaScript the state field opens a listbox in the site style (UF badge and
  name, keyboard and type-ahead support) instead of the native popup; the
  native `select` still holds the value and is the whole control without
  JavaScript. The browser tab icon is the bare brand mark, cropped to the
  mark so it renders larger: coloured for the light scheme
  (`favicon.svg`) and white/light grey for the dark scheme
  (`favicon-dark.svg`), chosen with `media` on the icon links. The `.ico`
  and PNG icons keep their white square for launchers.
- **Polish.** Spacing, alignment, frames, hover/focus/pressed states and
  responsive fixes only. Tokens, fonts, brand, URLs, titles and structured
  data are unchanged; a chapter meta description changes only when the old
  one described the retired captures.

## Legal pages shared UI — 2026-11-05

Scope: the user-requested presentation alignment of `/privacidade/`,
`/excluir-conta/` and `/termos/` with the current home and learning pages.

- **B-BR-L07-UI01:** generate the three pages with the canonical home header
  and footer, including branding, desktop navigation, native mobile menu,
  consultation CTA and all footer groups. Nested home-section links use `/`.
- **B-BR-L07-UI02:** reuse the home color tokens, local fonts and shell, and
  the learning pages' readable article width, heading scale and spacing.
  Preserve legal copy, contact destinations, metadata and account behavior.
- **BUC-L07-UI01:** a reader opens any legal page from the footer, reads it
  on desktop or mobile and reaches the other public pages through the same
  navigation, including when JavaScript is unavailable.
- **Acceptance:** emitted header/footer parity with home, retained legal
  content and metadata, working home-section links, keyboard/native menu
  access and no horizontal overflow at 320, 390 and 1440 CSS pixels.

## LH10 Learning pages shared UI — 2026-10-26

Owner scope: align `/guias/` and `/como-usar/` with the existing home and
consultation UI, then publish the static update to `teste.abastevo.com.br`.
The learning hubs and their existing detail routes inherit the home header,
footer, local fonts, neutral surfaces, spacing, buttons and keyboard focus.

- **B-BR-LH10-01:** build learning chrome from the canonical home markup;
  home-section links resolve through `/` from every nested learning route.
- **B-BR-LH10-02:** keep educational claims, formulas, sources, canonical
  URLs, tutorial chapters and availability statuses intact. Unpublished
  chapters remain noninteractive. No new feature, tracking or dependency.
- **BUC-LH10-01:** a reader opens either hub, chooses a guide/journey,
  follows a published chapter and uses the same navigation/footer on every
  learning route, including mobile and without JavaScript.
- **Acceptance:** header/footer parity, working local and home-section
  links, all 30 chapter entries/statuses, responsive cards/readable article
  widths, existing metadata/noindex/CSP and content tests.
- **Delivery boundary:** static landing files only, atomic release switch
  with the old release retained. Portal data, API/worker images, migrations,
  other namespaces and the production apex domain are outside this update.

The fill calculator optionally compares the cost of buying that same volume
elsewhere under B-BR-HOME-SAVINGS-02. The driver's extra round-trip kilometres
and consumption are used locally. Missing comparison inputs keep the existing
fill-only path unless a comparison has been started.

On co-hosted city and fuel-city pages with a sufficient current sample,
pass the mean, minimum and week end in a local fragment. Show the source
date until a price is edited. Leave distance and consumption empty.
Only compare liquid prices with at most three decimal places.

## LH12 Road costs amendment — 2026-12-21

Owner scope: publish the road-cost data and calculators in the visual system
of LH08–LH11. The rules and the data contract are in
[road costs](../road-costs.md).

- **B-BR-LH12-01:** seven data pages, in pt-BR, `en` and `es`: tolls (with one
  page per state), free flow, highway phones, car consumption (with one page
  per brand, pt-BR only), home energy tariff, motor oil and freight floor.
  Each one shows its source, its date and the independence notice.
- **B-BR-LH12-02:** no price is estimated. "Não paga" is a published zero,
  "Não publicado" is an unknown value, and the status column says who
  published it. Weekend prices and charges by distance stay apart.
- **B-BR-LH12-03:** the trip calculator finds distance and tolls between two
  cities; the freight calculator adds tolls to the ANTT floor and says that
  profit and taxes are not in it; the ethanol calculator can start from the
  official consumption of one exact version. Typed values always work alone.
- **B-BR-LH12-04:** the toll base is a free download under the ODbL, with the
  attribution to keep. No rate, ranking or percentage is shown for a motor oil
  with fewer than five samples.
- **B-BR-LH12-05:** the pages reuse the tokens and components of the learning
  pages: white page, hairlines, one green accent, no fills in cards and no new
  art. `roads.css` and the `road-*` scripts load only where they are used.
- **B-BR-LH12-06:** a cell with a value and a detail line carries a separator
  between them that only the plain text shows, because a reader without styles
  joins the two ("4,1056460,59"). In the freight tables that text also names the
  units; the note under each table stays for everybody else.
- **B-BR-LH12-07:** a state page says before its tables when and where its data
  was gathered: the date of the toll file and its sources. OpenStreetMap is
  always one of them. ANTT is named only in a state where the file has a plaza
  of its list, a price of its table or a toll of a concession that its table
  covers: there the table also decides that a price does not exist
  (B-BR-ROAD-02). In the other states the first sentence, the source block and
  the JSON-LD citation name OpenStreetMap alone. No other body is named until
  its table is in the file. The JSON-LD of a page built from the data cites the
  sources of its parent page that apply to it, and the toll `Dataset` names its
  three price fields in centavos. The downloadable file does not change.
- **Acceptance:** the full lists are in the HTML and work without JavaScript;
  search, tables and forms work at 390 and 1440 CSS pixels and with the
  keyboard; `tests/roads.test.mjs`.

### Home guides and quick fuel comparison

The home shows one linked 70% guide, three more guides and three tool
shortcuts. Full indexes and individual calculators retain their routes.
The shortcut uses illustrative per-litre inputs in local format. Its
heuristic compares the unrounded price ratio against exactly 70%. The
full calculator keeps its own tie tolerance and vehicle consumption inputs.
Invalid or empty entries clear the verdict and the fill. Only the meter
is capped at 100%. No field value leaves the page.

### Home search alignment

B-BR-LH09-SEARCH. On wide screens the title, state and station fields,
download actions and pump stay within the same horizontal boundaries as
the header content. Keep the heading below 4.25rem and the two fields
between 44 and 56 CSS pixels high at the default text size.

BUC-LH09-SEARCH. A visitor can read the full hint, choose a state and open
prices at laptop and desktop sizes. Keep the stacked phone controls,
keyboard access and national source date visible.
