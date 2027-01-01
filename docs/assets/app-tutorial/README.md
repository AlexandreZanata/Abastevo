# Android app tutorial captures

Step-by-step screenshots of every Abastevo Android feature, taken on an
emulator for the public tutorials (`/como-usar/`, guides and tools pages on
`landing/`). Each folder is one feature; files are numbered in tutorial order
(`NN-step-slug.png`).

| File | Purpose |
|---|---|
| [`manifest.json`](manifest.json) | Machine-readable contract: capture conditions, every step with caption, the string resources and Compose sources that draw it, SHA-256 and landing pages |
| [`CAPTURE_CONTRACT.md`](CAPTURE_CONTRACT.md) | The rules and the step-by-step procedure to recapture a screen when the app changes and to update the site page or field that shows it |
| [`FABLE_LANDING_POLISH_PROMPT.md`](FABLE_LANDING_POLISH_PROMPT.md) | Self-contained prompt for the landing update that uses these captures |
| `<feature>/NN-*.png` | Lossless captures, opaque RGB, 1080 × 1920 |

For the redesigned station panel, see the [illustrated Android guide](../../android/station-panel/README.md).
The map captions follow the new controls. The public PNG masters below still
show the earlier panel from the November survey.

## Capture conditions (summary)

Debug builds use the commit in `manifest.json` for each step, defaulting
to `capture.appSourceCommit`. The app uses `https://abastevo.com.br`
on a dedicated API 36 emulator
(`google_apis` x86_64, Pixel 7 profile): system and app locale pt-BR, time zone
America/Sao_Paulo, light theme, System UI demo mode (10:00, full battery,
Wi-Fi only), `wm size 1080x1920` at 420 dpi, on-screen keyboard disabled.
Cities: São Paulo, SP and Sorriso, MT (map and route use Sorriso, where
stations are spread out). Full list and the reproduction commands:
[CAPTURE_CONTRACT.md](CAPTURE_CONTRACT.md).

## Privacy and data

- Prices, station names and addresses are public ANP records for the survey
  week 8–14 Nov 2026 (plus three earlier weeks downloaded in the app).
- Locations are synthetic emulator fixes on public city-centre points; no
  contributor GPS appears.
- The original signed-in steps used a throwaway account deleted through the
  app at the end. Premium status and Driver hub use synthetic Compose state
  on the emulator without an account or purchase. Comment, topic and price
  screens show unsent drafts.
- Screens protected with `FLAG_SECURE` (account key, account management,
  company mode, private quality reports) are never captured; their steps are
  described in text below.
- `contribute-price/05` and `06` show an illustrated price board supplied
  to the emulator camera. All prices on the board are fictional. Never use
  tutorial images as OCR training data.

## Landing derivatives

The site must not hot-link these masters. Generate WebP derivatives that keep
the stem, e.g. `forum/05-write-comment.png` →
`forum-05-write-comment-720w.webp`, so `tutorial_contract.py stale` can find
every page that shows a step (see the contract, rule C3).

## Steps

Generated from `manifest.json` by
`python3 scripts/app_tutorial/tutorial_contract.py render-readme --write`; do
not edit this section by hand.

<!-- BEGIN GENERATED STEPS: tutorial_contract.py render-readme -->

### First open: terms and welcome

Accept the Terms of Use and Privacy Policy. Start with prices or take the optional tour, then choose how to find the city.

Landing pages: `/como-usar/`, `/como-usar/conta-e-privacidade/`, `/termos/`, `/privacidade/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`first-open/01-terms-gate.png`](first-open/01-terms-gate.png) | On first open the app shows the Terms of Use and Privacy Policy before anything else. |
| 02 | [`first-open/02-accept-terms.png`](first-open/02-accept-terms.png) | Checking the acceptance box enables the button to continue. |
| 03 | [`first-open/03-welcome.png`](first-open/03-welcome.png) | The welcome page offers going straight to prices or taking the optional tour. |
| 04 | [`first-open/04-works-offline.png`](first-open/04-works-offline.png) | After the first sync the averages work without internet. |
| 05 | [`first-open/05-community-rules.png`](first-open/05-community-rules.png) | Share legible prices from a safe public place. The next page explains the free first vehicle and optional Premium plan. |
| 06 | [`first-open/06-choose-survey-week.png`](first-open/06-choose-survey-week.png) | On the city step, tap "Trocar semana" to use an earlier ANP survey instead of the newest one. |
| 07 | [`first-open/07-find-city.png`](first-open/07-find-city.png) | The newest ANP survey downloads on its own. Tap "Escolher minha cidade" or opt in to device location. |

### Choose the city

Pick a state and a municipality; the choice drives prices, stations and the map.

Landing pages: `/como-usar/escolher-cidade/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`choose-city/01-state-list.png`](choose-city/01-state-list.png) | The location picker lists the states; "Usar localização atual" detects the city instead. _(sao-paulo-sp)_ |
| 02 | [`choose-city/02-search-state.png`](choose-city/02-search-state.png) | Type part of a city or state name; tapping a city finishes the choice. _(sao-paulo-sp)_ |
| 03 | [`choose-city/03-municipality-list.png`](choose-city/03-municipality-list.png) | After choosing the state, the municipalities appear in alphabetical sections. _(sao-paulo-sp)_ |
| 04 | [`choose-city/04-search-municipality.png`](choose-city/04-search-municipality.png) | Search the municipality by name and tap it. _(sao-paulo-sp)_ |
| 05 | [`choose-city/05-home-with-city.png`](choose-city/05-home-with-city.png) | The home screen now shows the city and the active survey week at the top. _(sao-paulo-sp)_ |

### Fuel prices in the city

Read the ANP weekly average per fuel, sort the cards and switch to community prices.

Landing pages: `/como-usar/precos-anp/`, `/guias/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`fuel-prices/01-anp-average-cards.png`](fuel-prices/01-anp-average-cards.png) | Each card shows the ANP weekly average for a fuel, the number of surveyed stations and the source badge. _(sao-paulo-sp)_ |
| 02 | [`fuel-prices/02-more-fuels.png`](fuel-prices/02-more-fuels.png) | Scroll for diesel S500/S10, GNV and GLP (13 kg). _(sao-paulo-sp)_ |
| 03 | [`fuel-prices/03-home-shortcuts.png`](fuel-prices/03-home-shortcuts.png) | Shortcuts at the end of the list open the map, location, history, stations, vehicles and settings. _(sao-paulo-sp)_ |
| 04 | [`fuel-prices/04-sort-prices.png`](fuel-prices/04-sort-prices.png) | "Filtros" lets you order prices by average, lowest or highest. _(sao-paulo-sp)_ |
| 05 | [`fuel-prices/05-lowest-price.png`](fuel-prices/05-lowest-price.png) | With "Menor preço" each card shows the lowest surveyed price for that fuel. _(sao-paulo-sp)_ |
| 06 | [`fuel-prices/06-community-prices.png`](fuel-prices/06-community-prices.png) | The "Comunidade" toggle shows recent prices sent by drivers, kept apart from ANP data. _(sorriso-mt)_ |

### Stations, station page and route

List surveyed stations for a fuel, search by name, open the station page, check ANP and community prices and start a route.

Landing pages: `/como-usar/postos/`, `/como-usar/perfil-do-posto/`, `/como-usar/precos-do-posto/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`stations/01-stations-for-fuel.png`](stations/01-stations-for-fuel.png) | Tapping a fuel card opens the surveyed stations for that fuel, cheapest first. _(sao-paulo-sp)_ |
| 02 | [`stations/02-station-cards.png`](stations/02-station-cards.png) | Each station card shows the price, the brand, the public ANP address and the collection date. _(sao-paulo-sp)_ |
| 03 | [`stations/03-choose-fuel.png`](stations/03-choose-fuel.png) | Change the fuel from the selector at the top of the list. _(sao-paulo-sp)_ |
| 04 | [`stations/04-search-by-name.png`](stations/04-search-by-name.png) | Type part of a station name to filter the list. _(sao-paulo-sp)_ |
| 05 | [`stations/05-station-profile.png`](stations/05-station-profile.png) | The station page shows the name, brand, address and the main actions. _(sao-paulo-sp)_ |
| 06 | [`stations/06-community-and-anp-prices.png`](stations/06-community-and-anp-prices.png) | Choose a fuel chip; community prices (beta) and the ANP reference appear in separate cards. _(sao-paulo-sp)_ |
| 07 | [`stations/07-anp-reference-price.png`](stations/07-anp-reference-price.png) | The ANP reference price always shows the collection date and the survey week, with a warning when the survey is out of date. _(sao-paulo-sp)_ |
| 08 | [`stations/08-fuel-quality.png`](stations/08-fuel-quality.png) | "Consultar análises de qualidade" lists ANP quality sampling for the station, with its limits. _(sao-paulo-sp)_ |
| 09 | [`stations/09-allow-location-for-route.png`](stations/09-allow-location-for-route.png) | "Rota e ir" asks for the device location the first time (Android system dialog). _(sao-paulo-sp; Android system screen)_ |
| 10 | [`stations/10-driver-experience.png`](stations/10-driver-experience.png) | Ratings and comments live in "Experiência dos motoristas"; this build shows the verification notice because station feedback is behind a feature flag. _(sorriso-mt; signed in)_ |
| 11 | [`stations/11-suggest-correction.png`](stations/11-suggest-correction.png) | "Sugerir correção" sends a name, address or permanent-closure correction for review. _(sorriso-mt; signed in)_ |
| 12 | [`stations/12-represent-your-station.png`](stations/12-represent-your-station.png) | "Entender como funciona" explains how a business can represent its station; it is not available in the beta. _(sorriso-mt; signed in)_ |

### Offline map download

Download the offline map of the region so the map and routes work without internet.

Landing pages: `/como-usar/offline-e-recuperacao/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`map-offline/01-download-suggestion.png`](map-offline/01-download-suggestion.png) | Opening the map of a city without a pack offers "Baixar mapa de Mato Grosso"; tap "Baixar". _(sorriso-mt)_ |
| 02 | [`map-offline/02-download-progress.png`](map-offline/02-download-progress.png) | Downloads shows the total progress and each package (region, world base map, coastlines); Wi-Fi only by default. _(sorriso-mt)_ |
| 03 | [`map-offline/03-offline-pack-active.png`](map-offline/03-offline-pack-active.png) | When it finishes, the region pack is listed as active. _(sorriso-mt)_ |
| 04 | [`map-offline/04-offline-map-ready.png`](map-offline/04-offline-map-ready.png) | Back on the map, streets and stations render from the offline pack. _(sorriso-mt)_ |

### Map, station sheet and navigation

Explore stations on the map, filter by source and service, open a station, save it and navigate with turn-by-turn guidance.

Landing pages: `/como-usar/postos/`, `/como-usar/offline-e-recuperacao/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`map/01-stations-on-map.png`](map/01-stations-on-map.png) | The map shows fuel stations (orange) and EV chargers (teal) of the chosen city. _(sorriso-mt)_ |
| 02 | [`map/02-map-filters.png`](map/02-map-filters.png) | "Filtros" chooses the city, the price source (ANP or community), the service (fuel or charging), the product and whether tolls appear. _(sorriso-mt)_ |
| 03 | [`map/03-station-sheet.png`](map/03-station-sheet.png) | Tap one pin, or choose a station from a cluster. Check the fuel, price, date and source. “Detalhes” shows the address, payment conditions, other prices and “Informar preço”. _(sorriso-mt)_ |
| 04 | [`map/04-save-favorite.png`](map/04-save-favorite.png) | Use the bookmark beside the station name to save it on this device. Tap it again to remove it. _(sorriso-mt)_ |
| 05 | [`map/05-route-preview.png`](map/05-route-preview.png) | “Como chegar” opens directions. The map shows driving distance, time and the tolls on the way after calculation. Use the external navigation button to open just the station destination in another app. _(sorriso-mt)_ |
| 06 | [`map/06-route-maneuvers.png`](map/06-route-maneuvers.png) | "Manobras" opens a numbered list of every turn before you leave. _(sorriso-mt)_ |
| 07 | [`map/07-turn-by-turn-navigation.png`](map/07-turn-by-turn-navigation.png) | "Iniciar navegação" starts offline turn-by-turn guidance with voice, zoom and recentre controls. _(sorriso-mt)_ |
| 08 | [`map/08-ev-charger-sheet.png`](map/08-ev-charger-sheet.png) | EV chargers come from open sources; the sheet says ANP has no electricity tariffs. _(sorriso-mt)_ |

### ANP survey weeks offline

Download earlier ANP survey weeks to read them offline and switch the active week.

Landing pages: `/como-usar/semanas-anp/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`survey-weeks/01-open-week-picker.png`](survey-weeks/01-open-week-picker.png) | Tap the week chip at the top to open "Semana de pesquisa". _(sorriso-mt)_ |
| 02 | [`survey-weeks/02-week-list.png`](survey-weeks/02-week-list.png) | Each week shows when it was updated and whether it is downloaded; "Baixar" saves it offline. _(sorriso-mt)_ |
| 03 | [`survey-weeks/03-downloading-week.png`](survey-weeks/03-downloading-week.png) | The download imports the ANP data in place and can be cancelled. _(sorriso-mt)_ |
| 04 | [`survey-weeks/04-week-downloaded.png`](survey-weeks/04-week-downloaded.png) | Downloaded weeks are marked "Baixada". _(sorriso-mt)_ |
| 05 | [`survey-weeks/05-older-week-active.png`](survey-weeks/05-older-week-active.png) | Tapping a downloaded week makes it active: the header shows the selected week and the ANP price cards update. _(sorriso-mt)_ |

### Price history

Compare the ANP average of a fuel across the downloaded weeks.

Landing pages: `/como-usar/historico/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`history/01-weekly-history.png`](history/01-weekly-history.png) | "Histórico" charts the city average for each downloaded week, newest first. _(sorriso-mt)_ |
| 02 | [`history/02-choose-fuel.png`](history/02-choose-fuel.png) | Change the fuel from the selector. _(sorriso-mt)_ |
| 03 | [`history/03-diesel-s10-trend.png`](history/03-diesel-s10-trend.png) | Diesel S10 history for the same weeks. _(sorriso-mt)_ |
| 04 | [`history/04-tap-a-week.png`](history/04-tap-a-week.png) | Tap a bar to read that week's value. _(sorriso-mt)_ |

### Vehicles, tank-fill cost and fuel log

Register one vehicle for free or up to three with Premium, check the cost to fill the tank, turn on price-drop alerts and log fill-ups.

Landing pages: `/como-usar/veiculos/`, `/ferramentas/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`vehicles/01-no-vehicles.png`](vehicles/01-no-vehicles.png) | The empty garage explains the free vehicle and Premium limit. Tap "Adicionar veículo" to start. _(sorriso-mt)_ |
| 02 | [`vehicles/02-name-and-tank.png`](vehicles/02-name-and-tank.png) | Give the vehicle a name, choose the propulsion and type the tank capacity in litres. _(sorriso-mt)_ |
| 03 | [`vehicles/03-fuel-and-price-alert.png`](vehicles/03-fuel-and-price-alert.png) | Add the consumption if you know it, choose the price reference, and switch on "Avisar quando o preço cair" for a local price-drop alert. _(sorriso-mt)_ |
| 04 | [`vehicles/04-vehicle-saved.png`](vehicles/04-vehicle-saved.png) | The saved vehicle lists its fuel, tank size and price reference. _(sorriso-mt)_ |
| 05 | [`vehicles/05-tank-fill-cost.png`](vehicles/05-tank-fill-cost.png) | The home screen shows the cost to fill the tank at the cheapest surveyed station and a shortcut to go there. _(sorriso-mt)_ |
| 06 | [`vehicles/06-fuel-log.png`](vehicles/06-fuel-log.png) | "Lançamentos" keeps the vehicle's fill-ups and expenses on the device. _(sorriso-mt)_ |
| 07 | [`vehicles/07-add-fill-up.png`](vehicles/07-add-fill-up.png) | Record litres, full or partial tank, total paid and odometer. _(sorriso-mt)_ |
| 08 | [`vehicles/08-fuel-log-entry.png`](vehicles/08-fuel-log-entry.png) | The entry appears in the log, stored locally. _(sorriso-mt)_ |

### Settings

Sync, automatic downloads, language, search distance, data retention, storage and account links.

Landing pages: `/como-usar/configuracoes/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`settings/01-sync-and-preferences.png`](settings/01-sync-and-preferences.png) | Sync now, change the survey week and choose background sync, Wi-Fi-only and mobile-data map rules. _(sorriso-mt)_ |
| 02 | [`settings/02-language-and-search-distance.png`](settings/02-language-and-search-distance.png) | Pick the app language and the radius of "Mais barato perto de mim". _(sorriso-mt)_ |
| 03 | [`settings/03-data-retention-and-city-directory.png`](settings/03-data-retention-and-city-directory.png) | Choose how many weeks of station data to keep and whether to keep the city's public directory offline. _(sorriso-mt)_ |
| 04 | [`settings/04-storage-account-and-about.png`](settings/04-storage-account-and-about.png) | See storage use, clear caches, open account and privacy, share the app and the official ANP page. _(sorriso-mt)_ |

### Profile and tools

The Profile tab groups account, tools, references, Premium status and project contributors.

Landing pages: `/como-usar/conta-e-privacidade/`, `/contribuidores/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`profile-and-tools/01-tools-list.png`](profile-and-tools/01-tools-list.png) | "Ferramentas e referências": settings, vehicles, contributions, ANP history, surveyed stations and survey week. _(sorriso-mt)_ |
| 02 | [`profile-and-tools/02-more-tools.png`](profile-and-tools/02-more-tools.png) | More tools: games, company access and invitations, help, privacy and project contributors. _(sorriso-mt)_ |
| 03 | [`profile-and-tools/03-premium-status.png`](profile-and-tools/03-premium-status.png) | Premium shows the status and subscription actions for an account without an active plan. Payment never affects trust. _(sorriso-mt; emulator test scene; signed in)_ |
| 04 | [`profile-and-tools/04-project-contributors.png`](profile-and-tools/04-project-contributors.png) | "Contribuidores do projeto" lists approved contributor profiles (fictional people in this capture). _(sorriso-mt; signed in)_ |
| 05 | [`profile-and-tools/05-premium-guest.png`](profile-and-tools/05-premium-guest.png) | The Premium screen asks a guest to sign in. _(sorriso-mt)_ |

> Not captured (after step 04): In "Perfil", "Entrar em uma empresa" opens "Abastevo Empresas" and "Meus relatos privados" opens "Meus relatos de qualidade". These screens and "Modo empresa" (when enabled) use FLAG_SECURE and are omitted from the screenshots.

### Help, rules and privacy

Community rules, reporting and appeals, privacy summary and the terms accepted on this device.

Landing pages: `/como-usar/ajuda-e-regras/`, `/como-usar/conta-e-privacidade/`, `/privacidade/`, `/termos/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`help-and-privacy/01-help-and-community-rules.png`](help-and-privacy/01-help-and-community-rules.png) | "Ajuda e regras da comunidade": how to contribute well, community rules, reports and appeals. _(sorriso-mt)_ |
| 02 | [`help-and-privacy/02-privacy-and-terms.png`](help-and-privacy/02-privacy-and-terms.png) | "Privacidade": community rules, the policy and terms with the version accepted on this device, privacy rights and web account deletion. _(sorriso-mt)_ |

### Free account: create and delete

Create a free account with Google when available or with a verified email, see the signed-in profile and delete the account.

Landing pages: `/como-usar/conta-e-privacidade/`, `/excluir-conta/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`account/01-guest-profile.png`](account/01-guest-profile.png) | As a guest, read fuel prices without signing in. Profile offers "Entrar ou criar conta gratuita" and an optional Premium preview. _(sorriso-mt)_ |
| 02 | [`account/02-signed-in-profile.png`](account/02-signed-in-profile.png) | A signed-in Profile shows "Conectado" above the account’s Premium entry. _(sorriso-mt; signed in)_ |
| 03 | [`account/03-after-account-deletion.png`](account/03-after-account-deletion.png) | After account deletion, Profile shows the guest controls again. The Premium entry does not imply a subscription. _(sorriso-mt)_ |

> Not captured (after step 01): If "Continuar com o Google" is available, choose a Google Account. If prompted, confirm your public name with "Salvar nome". Already have a key? Choose "Entrar com a chave" first. To link Google, open "Perfil" → "Gerenciar conta" → "Vincular Google" when available and sign in again to confirm. For email signup, choose "Criar conta por e-mail", fill in "Nome público" and "E-mail", tap "Enviar código", enter the emailed "Código de 6 dígitos" and tap "Verificar código". To recover access, choose "Perdi minha chave" and use your recovery email. Verifying the recovery code replaces your key and signs out other devices. After signup by email or recovery, save the new key and tap "Continuar para o abastevo". FLAG_SECURE protects the account screens.

> Not captured (after step 02): To delete your account, open "Perfil" → "Gerenciar conta" → "Excluir minha conta" and confirm with "Sim, excluir". FLAG_SECURE protects this screen. For instructions without the app, visit /excluir-conta/.

### Driver hub

Quick fuel and charging expenses, shifts and earnings for app drivers.

Landing pages: `/como-usar/veiculos/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`driver-hub/01-driver-hub.png`](driver-hub/01-driver-hub.png) | "Central do motorista" shows the vehicle in use, quick expense entries and work tracking (Premium gate shown). _(sorriso-mt; emulator test scene; signed in)_ |
| 02 | [`driver-hub/02-shift-and-earnings.png`](driver-hub/02-shift-and-earnings.png) | "Turno e ganhos": start a shift with the odometer and record the day's net earnings. _(sorriso-mt; signed in)_ **Known issue:** Shift and earnings labels are hard-coded Portuguese in DriverWorkScreen.kt (not string resources). |
| 03 | [`driver-hub/03-guest-driver-hub.png`](driver-hub/03-guest-driver-hub.png) | The driver hub as a guest, with the vehicle in use. _(sorriso-mt)_ |

### Community tab

Contribute prices, browse the city feed, open the forum and compare validated contribution totals by city, state or Brazil.

Landing pages: `/como-usar/comunidade/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`community/01-community-tab.png`](community/01-community-tab.png) | The Community tab opens with the action to report a price and the forum. _(sorriso-mt)_ |
| 02 | [`community/02-community-prices-empty.png`](community/02-community-prices-empty.png) | The feed filters by order and fuel; with no recent community price it invites a contribution. _(sorriso-mt)_ |

### Forum: read, comment, post and block

Read editorial posts, filter by category, react and comment, write a topic and manage blocked users.

Landing pages: `/como-usar/comunidade/`, `/como-usar/denunciar-abuso/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`forum/01-forum-feed.png`](forum/01-forum-feed.png) | "Fórum Abastevo" lists posts with author, category and time; the pencil starts a new topic. _(sorriso-mt)_ |
| 02 | [`forum/02-filter-by-category.png`](forum/02-filter-by-category.png) | Category tabs filter the feed (fuels, e-mobility, traffic law…). _(sorriso-mt; signed in)_ |
| 03 | [`forum/03-read-article.png`](forum/03-read-article.png) | Open a post to read it in full. _(sorriso-mt; signed in)_ |
| 04 | [`forum/04-reactions-and-comments.png`](forum/04-reactions-and-comments.png) | At the end: comment, like, dislike, share and the live comment list. _(sorriso-mt; signed in)_ |
| 05 | [`forum/05-write-comment.png`](forum/05-write-comment.png) | Write a comment of up to 280 characters and tap "Publicar" (new comments go through moderation). _(sorriso-mt; draft, not submitted; signed in)_ |
| 06 | [`forum/06-new-topic-draft.png`](forum/06-new-topic-draft.png) | "Novo tópico": title, category and content. _(sorriso-mt; draft, not submitted; signed in)_ **Known issue:** Category chips show internal codes (FUELS, ELECTRIC, TRAFFIC_RULES) instead of translated labels. |
| 07 | [`forum/07-new-topic-options.png`](forum/07-new-topic-options.png) | Optional state, IBGE municipality, fuel and public name, then "Publicar tópico". _(sorriso-mt; draft, not submitted; signed in)_ **Known issue:** Fuel chips show internal codes (GASOLINE_REGULAR, GASOLINE_PREMIUM). |
| 08 | [`forum/08-blocked-users.png`](forum/08-blocked-users.png) | "Gerenciar conta → Usuários bloqueados" lists blocked people; they are not notified and can be unblocked any time. _(sorriso-mt; signed in)_ |

> Not captured (after step 07): On someone else’s topic, open ⋮ ("Mais ações") and choose "Denunciar tópico". For a comment, choose "Denunciar comentário" from its menu. Both menus also offer "Denunciar usuário" and "Bloquear usuário". Official editorial posts have no topic menu. These dialogs were not captured.

### Contribute a price with a photo

Three steps: the station suggested by location or found by name, a photo of the board inside the app and the review before sending.

Landing pages: `/como-usar/fotografar-preco/`, `/como-usar/minhas-contribuicoes/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`contribute-price/01-choose-station.png`](contribute-price/01-choose-station.png) | With the location on, the station where the driver is comes first, with the camera button inside it. _(sorriso-mt; signed in)_ |
| 02 | [`contribute-price/02-search-station.png`](contribute-price/02-search-station.png) | Any other station of the city is found by part of its name. _(sorriso-mt; signed in)_ |
| 03 | [`contribute-price/03-station-selected.png`](contribute-price/03-station-selected.png) | A station chosen by hand takes the same place, with the camera button ready. _(sorriso-mt; signed in)_ |
| 04 | [`contribute-price/04-allow-camera.png`](contribute-price/04-allow-camera.png) | Android asks for camera permission the first time. _(sorriso-mt; Android system screen; signed in)_ |
| 05 | [`contribute-price/05-phone-camera.png`](contribute-price/05-phone-camera.png) | The camera opens inside the app: point it at the price board and tap the round button. _(sorriso-mt; signed in)_ |
| 06 | [`contribute-price/06-photo-attached.png`](contribute-price/06-photo-attached.png) | "Ampliar" shows the photo large: crop it to the prices or read it again. _(sorriso-mt; signed in)_ |
| 07 | [`contribute-price/07-type-price-and-send.png`](contribute-price/07-type-price-and-send.png) | Tap a price to correct it, then send. Nothing is sent before this button. _(sorriso-mt; signed in)_ |
| 08 | [`contribute-price/08-my-contributions.png`](contribute-price/08-my-contributions.png) | "Minhas contribuições" tracks sends, queue and cancellations on this device only. _(sorriso-mt; signed in)_ |

### Offline games

Five offline classic games with local records only.

Landing pages: `/como-usar/jogos/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`games/01-games-hub.png`](games/01-games-hub.png) | "Jogos" lists five offline games with local records. Tap "Jogar" to open 2048. _(sorriso-mt)_ |
| 02 | [`games/02-game-in-progress.png`](games/02-game-in-progress.png) | 2048 in progress with points, record, moves and the "Desfazer" control. _(sorriso-mt)_ |
| 03 | [`games/03-how-to-play.png`](games/03-how-to-play.png) | The "Como jogar" panel explains 2048. Tap "Entendi" to return to the game. _(sorriso-mt)_ |
| 04 | [`games/04-match-over.png`](games/04-match-over.png) | The "Fim de jogo" panel shows the score and offers "Jogar de novo" and "Ver todos os jogos". _(sorriso-mt)_ |

### Suggest a station

Report a station missing from the city list.

Landing pages: `/como-usar/sugerir-posto/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`suggest/01-suggest-form.png`](suggest/01-suggest-form.png) | The form to suggest a station missing from the list, still empty. _(draft, not submitted)_ |

### Price alerts

Enable price alerts and set reminders.

Landing pages: `/como-usar/alertas/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`alerts/01-notifications.png`](alerts/01-notifications.png) | The notifications screen offers price alerts and INMET weather alerts for the chosen city. _(sorriso-mt)_ |
| 02 | [`alerts/02-reminders.png`](alerts/02-reminders.png) | The reminders panel, with the monthly review and the ethanol notice. _(sorriso-mt)_ |

### Review a price photo

Check the prices read from the photo, correct, name or add what is missing, then send.

Landing pages: `/como-usar/revisar-precos/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`photo-review/01-photo.png`](photo-review/01-photo.png) | The review opens with the station, the photo and one row per fuel read. _(sorriso-mt; signed in)_ |
| 02 | [`photo-review/02-values.png`](photo-review/02-values.png) | Tapping a price edits it; the button beside it removes the fuel. _(sorriso-mt; signed in)_ |
| 03 | [`photo-review/03-send.png`](photo-review/03-send.png) | Below the list, a missing fuel can be added or the station changed. The button counts the prices to send. _(sorriso-mt; signed in)_ |
| 04 | [`photo-review/04-choose-fuel.png`](photo-review/04-choose-fuel.png) | A price read without a name asks which fuel it is and stays out until answered. _(sorriso-mt; signed in)_ |

### Sending and refusals

What the app says after prices are sent.

Landing pages: `/como-usar/envio-e-fila/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`photo-send/01-saved.png`](photo-send/01-saved.png) | After sending, the app confirms the prices were saved and queued. _(sorriso-mt; signed in)_ |
| 02 | [`photo-send/02-sent.png`](photo-send/02-sent.png) | Received by the server, with validation still in progress. _(sorriso-mt; signed in)_ |
| 03 | [`photo-send/03-partial.png`](photo-send/03-partial.png) | When some prices are refused, the app gives the count and says what to do next. _(sorriso-mt; signed in)_ |

### Rate, confirm and report

The actions on a community price card.

Landing pages: `/como-usar/confirmar-ou-contestar/`, `/como-usar/utilidade-da-contribuicao/`

| Step | Image | Caption |
|---|---|---|
| 01 | [`price-actions/01-actions.png`](price-actions/01-actions.png) | A community price card with the actions to rate, confirm and report. |
| 02 | [`price-actions/02-confirmed.png`](price-actions/02-confirmed.png) | The seal filled after confirming the price. |
| 03 | [`price-actions/03-report.png`](price-actions/03-report.png) | The reasons offered to report a price. |
| 04 | [`price-actions/04-helpful.png`](price-actions/04-helpful.png) | The thumb up filled after marking the price as helpful. |
| 05 | [`price-actions/05-guest.png`](price-actions/05-guest.png) | Without an account the card asks to sign in before voting. |

<!-- END GENERATED STEPS -->
