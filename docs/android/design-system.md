# Android design system

Scope: Compose UI in `app/src/main/kotlin/com/anpfuel/app`. The identity is
"black and green" (owner choice, 2026-11-11): the header, top app bars,
status bar band and bottom bar are one solid black chrome in both themes,
over warm off-white screens where every container is white (light) or
near-black screens with graphite cards (dark), with a single green accent.
The light theme is the default; the system night-mode setting does not select
the app theme. Perfil switches to dark for the session. Fuel icons, prices
and the map are the only colorful content. Typography is shared with the
landing page (`landing/static/assets/styles.css`). Containers keep the rules
in [UI_CONTAINER_GUIDELINES](ui-containers.md).

## Where the tokens live

| Token group | File |
| --- | --- |
| Foundation colors | `ui/theme/Color.kt` (`EnergiaLightTokens`, `EnergiaDarkTokens`) |
| Accent | `ui/theme/Color.kt` (`AbastevoAccent`) |
| Business surfaces | `ui/theme/AbastevoBusinessColors.kt` (`AbastevoBusiness`) |
| Chrome (header, bars, hero) | `ui/theme/Color.kt` (`AbastevoChrome`), `ui/theme/AbastevoChromeColors.kt` |
| Filled action colors | `ui/theme/AbastevoActionColors.kt` |
| Bottom bar colors | `ui/theme/AbastevoNavColors.kt` (derived from the chrome) |
| Typography | `ui/theme/Type.kt` |
| Shapes | `ui/theme/Shape.kt` |
| Spacing | `ui/theme/Spacing.kt` |
| Buttons, chips, selection | `ui/designsystem/` |

`AnpFuelTheme` wires all of them into `MaterialTheme`, so components read
`MaterialTheme.colorScheme`, `MaterialTheme.typography` and
`MaterialTheme.shapes` instead of literal values. Chrome colors are read from
`LocalAbastevoChromeColors`.

## Color

Foundation (every value is a near-neutral gray, at most a few steps warm):

| Role | Light | Dark |
| --- | --- | --- |
| `background` (screens) | `#F3F3F0` | `#0B0C0D` |
| `surface`, cards (`surfaceContainerLow`) | `#FFFFFF` | `#1A1B1E` |
| `surfaceContainer` / `High` / `Highest`, `primaryContainer` | `#FFFFFF` | `#1F2023` / `#26272A` / `#2F3033`, `#2F3033` |
| `surfaceVariant` (placeholders, skeletons, tracks) | `#EDEDE9` | `#2F3033` |
| `onSurface`, `primary` | `#000000` | `#F3F3F0` |
| `onSurfaceVariant` | `#5C5D5A` | `#B3B4B6` |
| `outline` / `outlineVariant` | `#858581` / `#DEDED8` | `#8B8C8F` / `#34353A` |
| filled button fill / label | `#000000` / `#FFFFFF` | `#F3F3F0` / `#000000` |

Every light container role is white, `surface` included (Material uses it
for list items, outlined cards and segmented buttons), so cards, lists,
panels, dialogs, menus and Material default cards all stand out from the
off-white screen; screens paint `background`, never `surface`; a gray fill
is never used for a container. Selection inside a list uses the accent
container, not a darker gray. `primary` is black, the same color as the
chrome: filled buttons, selected chips, the selected segmented button,
switches and large prices are black on light screens and off-white on dark
ones.

Chrome (`AbastevoChrome`):

| Role | Light | Dark |
| --- | --- | --- |
| `container` (header, top bars, status bar band, bottom bar) | `#000000` | `#000000` |
| `content` / `contentMuted` | `#FFFFFF` / `#B9BABC` | `#FFFFFF` / `#B9BABC` |
| `control` (round buttons, city field) | `#1F1F1F` | `#1F1F1F` |
| `accent` (location pin) | `#4ADE80` | `#4ADE80` |
| `selected` / `onSelected` (tab pill, week chip, action on hero) | `#F3F3F0` / `#000000` | `#F3F3F0` / `#000000` |
| `hero` (brand hero card) | `#000000` | `#232428` |

The dark hero is lifted above the dark cards so it does not melt into the
near-black screen.

Accent (`AbastevoAccent`, mapped to the Material `secondary` roles): green,
`#0A7A46` on white screens and `#4ADE80` on black ones, with tonal containers
`#DDF5E6` and `#12331F`.

The accent marks text actions (`TextButton`, always inside a light outline),
the location pin and community elements. It is never the
fill of a primary button and never the color of a price.

Business (`AbastevoBusiness`, `ui/theme/AbastevoBusinessColors.kt`) uses
the black chrome in light mode and the elevated graphite surface in dark
mode. It borrows the chrome text, muted and inverted action colors.
Reserve it for one business call to action, such as the station owner card
or the company panel. Use a fixed public URL for the browser handoff.

Other fixed meanings:

- **Amber** (`tertiary`) is notice: stale data and operational notes.
- Fuel tints (`FuelProductTint`) and Premium colors (`PremiumColors`) are
  separate fixed palettes.

`BrandPaletteContrastTest` holds the contrast targets for both themes,
chrome and hero included: 4.5:1 for every text pair, 3:1 for control fills,
outlines and indicators.

## Chrome

- **Status bar band** (`AbastevoStatusBarBand`): drawn once at the app root,
  so every screen, the map included, has the solid chrome behind the status
  bar and light status icons.
- **Header** (`AbastevoHeader`): solid chrome under the status bar, no
  hairline. Logo and white name on the left, round `control` notification and
  profile buttons on the right. On Explorar and Comunidade one `control` pill
  field holds the city (green pin) and, as a light chip at its right end, the
  survey week. On Explore, the fuel cards identify ANP as the source. The
  full attribution is available in history and station details.
  While Abastevo Coins is on, Comunidade shows a `control` pill with the small
  coin and the balance ("Participar" before joining) instead of the profile
  button; the name gets smaller before it is cut.
- **Top app bar** (`AnpTopAppBar`): solid chrome with white title and icons.
- **Bottom bar** (`AbastevoBottomBar`): solid chrome extending under the
  gesture area, no hairline. The selected tab sits in a light pill with a
  filled icon and a bold graphite label; the others use outlined icons in
  `contentMuted`. Tab names are never cut: on a narrow phone or with large text
  the pill gives up its side padding, then the four labels shrink together.
- **Hero card** (`TankFillCostCard` on Explorar): at most one per screen,
  filled with `hero`, white text and a light `selected` action; no outline.
- **Entry cards** (Comunidade): contributing a price always comes first and
  is the screen's hero (`hero` fill, uppercase label, title, one line of
  explanation, a light filled action). The forum follows as one white
  tappable row card: black icon badge, title, one line and a chevron. No
  accent tint.
- **Abastevo Coins** (`ui/coins`): the coin is a drawing
  (`ic_abastevo_coin`, below 40dp `ic_abastevo_coin_small`), always beside a
  text that says the same. Gold belongs to the coin and the progress bar
  (`CoinsColors`); waiting coins use a clock and amber text. The nearest
  mission uses the dark green community hero, the balance and the invitation
  use `hero` black, everything else is a white outlined card. Without the
  program the app has none of this. A coin is drawn only where coins may still
  come: a price that earns none has a black round badge. Balances use the
  thousands separator of the language.
  - Mission marker: a black pill with a white border, larger when selected and
    with a green check after a price. On the dark map the white line also goes
    around its point.
  - Sheets over the map: the handle and the main actions stay, the text between
    them scrolls; a thin line above the actions says that there is more. A
    button with an icon starts its second line beside the icon. "Preço enviado"
    lower than 480dp, as on a phone on its side, scrolls its actions with the text.
  - Program off: a wallet keeps one white row of Comunidade, without the coin, the
    pill or a hero.
  - Monthly ranking: it keeps the bottom bar. Podium blocks are `primary`,
    white with the container outline where a place has no driver. The person has
    a 3dp `primary` ring around the photo on the podium, or a 2dp `primary`
    border on the row. The places of the list share one column width.
  - Station guardian: one quiet white row card below the community price of the
    station page, with the photo or the initials and a small black shield on
    it, the label, the name and the days. It takes no room without a guardian.
  - Large text: above 1.3 the coin of a mission goes below the station name,
    which grows up to 1.5 times and takes at most four lines. Letters in the
    goal ring, the podium, the markers and the map attribution stop at 1.3.
- **Week picker**: one card says what every week contains; each week is a
  white card with a calendar badge (black once downloaded), the date, an
  "Atual" tag for the latest week and a black "Baixar" action or an outlined
  "Baixada" state. The loading skeleton mirrors these cards.
- **Notifications** (header bell): white cards newest first, a round badge
  per kind (black while unread, outlined once read), bold title and a green
  unread dot while unread, body in muted text and the relative time. Top bar
  actions: mark all as read and app settings. Sign-in and
  "not refreshed" notices are white rows with a text action. When price
  notifications are off, use a weekly alert card with a price badge and a
  full-width action. It replaces the empty state or follows existing items
  so that reading a notice never requires enabling Android delivery.
  Weekly notices open a scrollable bottom sheet. Show the city, survey
  dates, local averages and units together. Distinguish a decrease from the
  current average with a labelled amount. Keep the close action reachable
  with large fonts and offer retry for a failed local read. The weather alerts
  card has a switch, says when no city was chosen and shows severity as text
  and icon, never as color alone.
- **Price contribution** (`capture/`): three steps, named by a bar with three
  segments under the top bar title (`ContributionSteps`). Reached segments use
  the chrome `accent`, the others a faded `contentMuted`; every segment has a
  numbered label. The bar is read as one phrase ("Etapa 1 de 3: Posto").
  - *Station*: the city is a `control` pill with the green pin on the top bar.
    With large text or on a narrow screen it moves below the title. The
    station where the driver is, or the one picked by hand, sits in a white
    card with a 2dp ink outline that holds the only filled button of the step.
    A green label says why it is there ("Mais perto de você · 40 m" or "Posto
    selecionado"). The other stations share one white card with divided rows:
    name, street and district, green distance when known and a chevron.
    Selection is never a tinted (green) fill. Without location, a white card
    with a black location badge, one short bold line and a full-width filled
    action ("Use my location" or "Open settings") takes the place of the
    highlighted card.
  - *Photo*: black header with the station, "Change station" below its name,
    the light and the step bar. The 3:4 picture comes next and the white
    shutter sits below it. On short screens the shutter overlaps the picture;
    with the phone lying down it sits beside it.
    Rounded corner guides turn green around a found board, with a green pill.
  - *Review*: a card with the board thumbnail and the photo actions, then one
    white card with a row per fuel: tinted icon, name, unit and the price in
    `headlineSmall` ink. The whole row edits the price; the pencil becomes a
    remove button while editing. A price without a name gets its own card with
    a 2dp ink outline and up to three outlined pills with the likely fuels. The
    send button stays fixed at the bottom, in place of the app's tabs, below
    anything that still blocks it.
- **Business card** uses a white title, muted body text and a light full-width
  action with dark text. Keep the station owner card's round badge and large
  shape. Use the standard outlined container and browser icon for the company
  panel handoff.
- **Onboarding intro** (first run, `ui/onboarding/OnboardingScreen.kt`):
  the first page reuses the local station photo and brand mark. Its filled
  button starts the weekly ANP and city flow directly, and the outlined
  button continues the optional tour. Five swipeable pages cover price and
  map discovery, offline averages, honest contributions, the free and
  Premium vehicle limits, and the city question. Secondary pages use the chrome
  accent icon on the hero circle. Text takes priority over illustrations,
  which shrink or disappear on short screens (`OnboardingHeroSizing`).
  The step counter and decorative dots share the top row with a bordered
  "Skip" action that jumps to the last page. Back returns to the previous
  page. The final "Skip for now" opens Home without downloading prices.
- **First price lookup** is one step that asks for the city. Manual city
  selection comes first and device location stays optional. Below them, a
  dated ANP card shows the survey being downloaded, ready or failed, with
  retry, and an outlined action expands the other weeks. "Skip for now"
  closes the step. It scrolls on short screens and with large text.
- **Empty states** (`EmptyState`): a white outlined card with a black icon
  badge, the message as title, an optional hint and an optional outlined
  action that leads out of the empty state.
- **Forum** (social feed): white screen under the black top bar, category
  underline tabs, posts edge to edge with hairlines between them. Each post
  has a round avatar (brand mark and verified badge for official Abastevo
  posts, initials for people), author line with relative time, kind and
  category, title, excerpt and icon actions (comment, share). The compose
  button is a round black FAB. Comments and replies follow the same layout.
- **Conversation** (post page, B-BR-FOR-17/18): an action bar under the post
  (replies, like, dislike, share); "Comentários" with a pink "Ao vivo" dot
  while the stream is connected and a sort menu (Mais relevantes, Mais
  recentes, Mais curtidas). Each reply links to its best answer with a 2dp
  thread line under the avatars; "Respostas (N)" opens the rest under the
  same line. Like is a heart that turns pink (`forumLikeColor`, 4.5:1 on
  white); dislike is a thumb that turns black; counts roll up or down. Live
  replies wait behind a black "N novas respostas" pill at the top.
- **Map**: controls float over the map with a shadow instead of sitting in a
  card: a search pill, then the city chip and the "fuel · source" chip, which moves
  below the city when both do not fit; details and status
  open in a panel below them. Round map buttons use the screen color with ink
  icons. The bottom sheet uses the screen color with pill actions. The station
  panel switches its details with one outlined pill segmented control: the
  selected segment is black with a white icon and label, the others use
  `onSurfaceVariant` on the white panel.

## Typography

| Material roles | Family | Weights |
| --- | --- | --- |
| display, headline, title, label | Manrope | 500, 600, 700, 800 |
| body | Source Sans 3 | 400, 600, 700 |

Titles and prices use Manrope with slightly negative tracking, as on the
landing headings. Body sizes sit 1sp above the Material defaults (17/15/13)
because Source Sans 3 has a smaller x-height than Roboto. All sizes are `sp`
and follow the user's font scale.

Characters outside the bundled Latin subset (Cyrillic, Japanese, Chinese,
arrows) fall back to the system font.

## Shape

| Token | Radius | Used by |
| --- | --- | --- |
| `extraSmall` | 8dp | menus and small marks |
| `small` | 12dp | buttons, text fields |
| `medium` | 16dp | cards and content containers (`AnpContainerDefaults.containerShape()`) |
| `large` | 20dp | large panels and the hero card |
| `extraLarge` | 28dp | dialogs and bottom sheets |

Pills (full radius) are for chips, segmented controls, the header field and
the floating map controls; circles for icon buttons and avatars.

## Spacing and size

`AbastevoSpacing` is a 4dp scale (`xs` 4, `sm` 8, `md` 12, `lg` 16, `xl` 24,
`xxl` 32). Screen content, cards and the header align on the 16dp
`screenGutter`. Buttons and tappable rows are at least 48dp tall
(`controlMinHeight`).

## Components

Import buttons and chips from `com.anpfuel.app.ui.designsystem`, not from
`androidx.compose.material3`. They take the same parameters as the Material
components and only change the defaults:

| Component | Defaults |
| --- | --- |
| `Button` | 12dp radius, 48dp minimum height, black fill (off-white fill in dark) |
| `OutlinedButton` | 12dp radius, 48dp minimum height, 1.5dp black border |
| `TextButton` | 12dp radius, 48dp minimum height, accent label inside a 1dp `outline` border over a transparent fill (see Buttons below) |
| `FilterChip` | pill; selected: solid black with inverse label |
| `AssistChip` | pill |

For a segmented control pass `AbastevoSelectionDefaults.segmentedButtonColors()`.

### Buttons: never text-only actions (owner rule, 2026-11-28)

An action is always a button with a visible container, never bare text:

- The main action of a card or screen section is one filled `Button`.
- Every other action next to it (above, below or beside) is an
  `OutlinedButton` with exactly the same proportions: the same width
  (`fillMaxWidth()` when the filled one is full width, or the same `weight`
  in a row), the same 48dp minimum height, the same 12dp `control` radius and
  padding, transparent fill and the standard 1.5dp ink border. Do not shrink
  it, swap the radius or drop the border.
- A secondary action on its own (no filled button nearby) is an
  `OutlinedButton` too.
- `TextButton` is the light text action: accent label inside a 1dp
  `outline` border with a transparent fill, 48dp minimum height and 16dp
  horizontal padding (owner request, 2026-12-05: green text never floats; it
  always sits inside a button). It serves `AlertDialog` action rows, small
  row actions and the onboarding "Skip". It is never an option stacked under
  a filled button ("Choose manually", "Skip for now", "Back", "Open
  settings"); those are `OutlinedButton`s of the same size.
- Never pass `border = null` to a `TextButton` and never call the Material
  `androidx.compose.material3.TextButton` directly: both bring back bare
  floating text.

Pair the map download dialog actions in one row. Split the available width
evenly after horizontal margins and spacing. Use the taller label to size
both buttons when text wraps.

### Sheets and dialogs

- Bottom sheets use `ModalBottomSheet` from `ui/designsystem`, never the
  material3 one. Material sets the sheet window's clock icons from the system
  theme, which makes them black over the app's black header, and lets a tall
  sheet slide under the status bar; the wrapper fixes both.
  `BottomSheetUsageTest` fails on a direct use.
- A `Dialog` or `AlertDialog` that uses `usePlatformDefaultWidth = false`
  takes `Modifier.fitsDialogWindow()`. Since Android 15 Compose sizes such a
  dialog by a screen height that includes the system bars, which cuts its
  bottom buttons.
- A choice out of a short list (fuel, sort order) is a `ChoiceSheet`: white,
  title with a close button, the current option on the accent container with a
  check. Choosing applies at once. No radio buttons in a tinted dialog.
- A short form (suggest a correction, filter the forum) is a `FormSheet`:
  title and close button on top, 24dp corners, 20dp margins, rows of at least
  56dp over quiet dividers, and a footer that stays above the keyboard. Nothing
  is sent or applied until its footer button. It cannot be closed while a send
  is in flight.

## Bundled fonts

- Need: user-requested Android typography matching the landing page; no
  runtime font download and no third-party font request.
- Files: `app/src/main/res/font/` (seven static TTF files and two OTF files).
- The seven TTF files use the Latin subsets already vendored for the landing
  (`landing/static/assets/fonts/`, provenance in `provenance.json` there).
  Each file is a static weight instance of that variable WOFF2, produced
  locally with fontTools 4.63.0 (`varLib.instancer`); nothing was downloaded.
- Those TTF files use the SIL Open Font License 1.1. The license texts ship in the APK at
  `app/src/main/assets/licenses/`.
- The games use TeX Gyre Bonum Bold and Bold Italic 2.004 from the
  [art library](../assets/games/road-classics-v1/README.md). Both OTF
  files ship with the [GUST Font License](../../app/src/main/assets/licenses/GUST-FONT-LICENSE.txt).
- The fonts are local data assets. Their hashes are listed below.
- Open item before a store release: Source Sans 3 carries the Reserved Font
  Name "Source". The bundled files are derived instances that keep that name.
  Replace them with the unmodified static files from the upstream release, or
  rename the derived family, before distributing a release build.

| File | SHA-256 |
| --- | --- |
| `manrope_medium.ttf` | `b59673b0e5846a8a65c6358bc484f7470131ca1d06a3fd804d8f4d951730ba7d` |
| `manrope_semibold.ttf` | `ebda9f776199665aa6021d51b978e156a78c00bef941ffcf1f2c0ee5fae10f49` |
| `manrope_bold.ttf` | `9c03dbe013ae7079e635de655c7a86f8a24a60576baf5f4abbebe5dac61ae653` |
| `manrope_extrabold.ttf` | `46b1b6028616506db24b507c80f40f167b8cfbbf9d125a81769cd2232d9d9910` |
| `source_sans_3_regular.ttf` | `51f286e2d5f3319fd694963b09828962d3d8c53794893d6ce1dbd9f4ae9f9d26` |
| `source_sans_3_semibold.ttf` | `a36ca3ecdffc9381a058966c498ffe54c49f8c9bac0e6a9b1cc858a9c4a7593b` |
| `source_sans_3_bold.ttf` | `99d6658a807675737956280bd04ef03d48186da031aa137609b42c49c5713783` |
| `texgyrebonum_bold.otf` | `173710158270252ec1ddd5e69a07fc71853680c7188d67a84d794a465a4dff81` |
| `texgyrebonum_bolditalic.otf` | `bd037941d21149ea0d650286537a3266fadfb03f91b4a5a78848ea5781befac9` |
