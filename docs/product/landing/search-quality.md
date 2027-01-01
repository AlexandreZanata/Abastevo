# International search quality

B-BR-SEO-61. Every public sitemap entry must resolve to one indexable page in the matching language. Check the actual exported documents for a descriptive title and description, mobile viewport, one main heading, self canonical, accessible images and reciprocal language alternatives. A translation set must point to its Portuguese original as the default. Preserve the existing policy for private routes, unlisted proposals, translated legal notices and incomplete translations. Private content must never be made public to satisfy an audit.

B-BR-SEO-62. Public HTML must reach readers without an intermediary adding an external analytics script blocked by the origin policy. Preserve revalidation, transfer compression, static asset caching, and the script policy. Content visible on first paint must remain readable while local fonts and scripts load. A dealership example remains useful without JavaScript. Its controls cannot submit until interactive. A shared proposal must never identify example values as the seller's.

B-BR-SEO-63. Keep the approved slogan in each language. Search snippets should explain where to find Brazilian prices, the survey date and currency per litre. State breakdowns must differ from municipal results. Preserve language and place when shortening a station name. Reserve space for a distinguishing address or public registry reference when stations would otherwise share a result.

BUC-SEO-61. Audit the landing and portal maps at a fixed published revision, including their Portuguese, English and Spanish groups. Check both mobile and desktop in Lighthouse using the normal public URLs, report scores by category, resolve actionable failures and repeat. A lab result describes one test run. It cannot predict ranking, acquisition or field performance.

B-BR-SEO-64. The trip calculator must reserve its actual controls before the module enables submissions. Without scripting the formula and worked example remain available. The independent ANP summary must stay reachable during the asynchronous station lookup. Keep a bounded, keyboard-accessible results area with a stable footprint as the initial results arrive. Empty and failed searches must leave no placeholder.

BUC-SEO-64. Exercise delayed scripts, a slow price response, no results and a failed lookup. Compare layout positions before and after initialization. Verify both mobile and desktop with Lighthouse for the trip calculator and the English price hub.

B-BR-SEO-65. Portal headers with a configured landing must preserve the dealer link from the main site. Use the configured landing origin and disclose the Portuguese destination in other languages. Standalone exports must not depend on that route.

BUC-SEO-65. Follow Consultar from the landing, then open Revendas from desktop navigation and the mobile menu. Verify localized search headers, narrow widths and the generated link graph.

B-BR-SEO-66. From 64rem up, the site and portal header shows its primary destinations on a single row in Portuguese, English and Spanish, without an overflow menu or wrapped labels: prices, app, tutorials, guides, tools, dealers, AI and API, then GitHub, language and the station search action. Labels stay short; a Portuguese-only destination keeps its note under the label. Below 64rem the same links live in the native disclosure menu.

BUC-SEO-66. Open the home, a guide, a price page and a search page in the three languages at 1024, 1280 and 1920 px and at a phone width. Check that no label wraps, nothing overflows and the menu opens without scripting.

B-BR-SEO-67. The developer portal and the company panel look like the main site. They use the home header with the same logo and links, the same fonts, the black and white palette, one light theme and a black tab icon, white on a dark browser. Header, tokens and buttons are read from the home at build time, so no site keeps its own copy. The portal keeps its own pages in a second bar below the header. After sign-in the company panel and the API console leave the site header and take the frame of the [portal design system](../portal-design-system.md). Abastevo Pauta follows the dealer page: same colours, headings, buttons, plan block and questions, and the artwork it generates is black and white too.

BUC-SEO-67. Open the home, the dealer page, Pauta, the developer portal and the company sign-in at 390, 768, 1024 and 1440 px. Check that the header is the same in all of them, that nothing overflows and that text, prices, links and forms did not change.

B-BR-SEO-76. Every public page shows the whole site header and says where the reader is. The entries, their order, labels, targets and language notes live in one contract, [`contracts/i18n/site-header.json`](../../../contracts/i18n/site-header.json). The price portal renders its header from a copy embedded in the Go binary, and the landing is checked against the same file. The entry of the current page carries `aria-current="page"`, the entry above a deeper page carries `aria-current="true"`, and both show a white line under the label, in the bar and in the mobile menu. The mark is written at build time and needs no script. The header stays on one row from 1024 px up in the three languages; in Spanish, whose labels are the longest, the GitHub link is only in the footer on a computer. Only the app is a section of the home, so it lights up while that section is being read. Every entry of the bar is also in the mobile menu. A portal exported without the site keeps only its own pages (B-BR-SEO-65).

BUC-SEO-76. To add, rename or reorder a header entry, edit the contract, run `go generate ./internal/modules/enterpriseexport/portalgen` from `backend/`, then change the home header and the localized header. `npm run check` in `landing/` and `TestEveryPageFollowsTheSiteHeaderContract` fail on any page that differs, and a page of the landing that fails is never packaged.

B-BR-SEO-77. The site has one breadcrumb, the one of the dealer page: underlined links separated by `/` and the current page in bold, at the same size and distance from the header. The markup is `<nav class="site-crumb">` and the rules are the `chrome:crumb` block of `styles.css`, repeated in `portal.css`. It is always visible, including on the price hub and on forum posts. No page draws its own.

BUC-SEO-77. Open a price page, a guide, a calculator, the AI page, the dealer page and Pauta at 390 and 1280 px. The breadcrumb must have the same font, colour, gap and distance from the bar above it. `site-contract.test.mjs`, `site_chrome_browser.py` and `TestEveryPageDrawsTheSharedBreadcrumb` check it on every page.

### B-BR-SEO-LOOKUP · Public lookup and enforcement

BUC-LOOKUP-1. A reader can switch fuel and area, compare the corresponding
survey sample and narrow a station search by city and public address. The page
keeps direct links to the states and national summary without scripting.

BUC-LOOKUP-2. A reader can filter public enforcement records by the source
status, place, company or CNPJ in pages of ten. Only confirmed links show a
station. The proceeding and payment due date must come from the same exported
record. The static directory remains available on script or data failure.
The publication disclosure preserves the source period, extraction precision,
association day and the full selectable provenance identifiers.

### Developer navigation

B-BR-SEO-78. Each developer document, including the console entry, uses
the shared breadcrumb with an absolute home link and a local API overview
link on child pages. Keep the current page as text. Public titles align
with the breadcrumb and header even when the docs sidebar collapses.

BUC-SEO-78. Open each of the nine routes on desktop and phone, follow
the links to the API and main site, and check the documentation index,
the API playground and the console without changing authentication.

On two-column calculator pages from 64rem, center the app invitation,
its Play link and the QR within the results column. Preserve shared
campaign targets, the original stacked layout and all other placements.
## B-BR-TOOLS-07 · Calculator workbench

UC-TOOLS-07. A visitor can switch among calculators, see a localized rule before entering anything and explicitly try a labeled example. The tool reads existing deep links and official vehicle or trip choices before enabling examples. Typing, a selection, a prefill, validation errors and a result hide the example. Editing removes its label. Reset restores the initial UI. Examples use the same submit and validation path as manual inputs. No formula, station link or road-service policy changes.

All seven routes keep real links, a single main heading, a mobile picker and the original no-script instructions. The optional official consumption search belongs next to the optional economy fields. Desktop results keep the centered station invitation. Only calculator pages request the four-size transparent illustration, workbench CSS and progressive enhancement module.
