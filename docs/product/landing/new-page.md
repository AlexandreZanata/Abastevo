# Contract for a new public page

Every page under `landing/` follows this contract. A page that breaks a row
does not pass the check in its last column.

| Rule | How to follow it | Check |
|---|---|---|
| Shared shell | Render through `documentHtml` in `scripts/content/layouts.mjs`. An authored page uses the same `<main id="conteudo" class="legal-page">` and `<div class="shell">`. Do not copy the header or the footer. | `npm run check` |
| One breadcrumb, first in the shell | `breadcrumbNav(crumbs, locale)`, with the page itself as the last item. | `npm run check` |
| Standard distance to the title | Add no space above the first block. `styles.css` sets it for every page (B-BR-SEO-78). Open the page with one `<header>` inside the article. | `tests/page_contract_browser.py` |
| Search metadata | One `<h1>`, title, description, canonical, structured data and a manifest entry. | `npm run check` |
| Page counts | A new root folder or page kind changes the numbers and the folder list pinned in `content-manifest`, `i18n-build` and `navigation-a11y`. | `npm test` |
| Phone and desktop | Open it at 390, 768 and 1280 px. | `tests/page_contract_browser.py` and the browser test of the page |

**B-BR-SEO-78.** The distance between the breadcrumb and the first thing below
it is the same on every page. The shared stylesheet is the only place that sets
it. A kicker or a product name above the title counts as the first thing. A page
with its own layout, listed in `landing/page-contract.json`, keeps the distance
within the same limits. A new entry in that file needs the owner's approval.

**BUC-SEO-78.** Add a page whose opening block has a top padding. The shared
rule removes it from the block and from its `<header>`. When the space comes from
somewhere deeper, the browser test names the page, the width and the measured
distance. The test groups the built pages by body, stylesheets and opening tags,
so a new kind of page is measured without being added to a list.

Run both checks from `landing/`, after `npm run build`:

```sh
npm run check
python3 -B tests/page_contract_browser.py
```

The price portal has its own generator. Its shell in `portal.css` sets this
distance once for all of its pages.
