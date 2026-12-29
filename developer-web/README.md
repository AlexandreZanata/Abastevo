# Abastevo Developer Web (`developer-web/`)

Self-hosted static portal for **Abastevo API** (`/developers/` — or mountable directly at `https://developers.abastevo.com.br/`). Zero external CDN requests; strict CSP (`default-src 'self'; script-src 'self'; style-src 'self'`).

## Commands

```sh
npm run build   # Builds dist/developers/ from contracts/openapi/commercial-v1.yaml
npm test        # Verifies routes, CSP, OpenAPI parity, first-call examples, sandbox, pricing and freight
python3 tests/first_call_browser.py  # Optional Chromium/Playwright check after build
python3 tests/console_browser.py     # Existing isolated console flow and the stations-only preset
```

## Documentation conventions

- **Contract-first OpenAPI 3.1.0:** generated directly from `contracts/openapi/commercial-v1.yaml` (validated with `vacuum v0.30.6`).
- **Interactive reference (SCR-DEV-03):** the build embeds the public fields displayed by the explorer in its versioned external script. Opening or filtering the reference makes no additional contract request. The complete OpenAPI JSON and YAML remain available as separate downloads.
- **Shared look (B-BR-SEO-67):** the header, tokens, buttons, fonts and brand files come from the home at build time through `landing/scripts/site-chrome.mjs`; `static/assets/developers.css` only holds what the portal adds. One light black-and-white theme, no inline styles. Assets carry `?v=<hash>` because the portal caches them for one hour.
- **Console frame:** after sign-in the console leaves the site header and uses the black strip, menu and search of the [portal design system](../docs/product/portal-design-system.md), one page at a time (`#consumo`, `#chaves`, `#plano`, `#frete`).
- **Diátaxis Framework:** Tutorials, How-to Guides, Reference and Explanation.
- **First call ([UC-API-01](../docs/enterprise/modules/commercial-api.md)):** the public Playground previews one of three synthetic reads locally and sends it only on request, without account credentials. Only successful JSON marked `sandbox: true` with an `items` array is displayed. The tutorial and the Console offer a `stations.read`-only starting point. The preset edits the selection without submitting the key form. Examples are public text for server-side execution with `ABASTEVO_API_KEY` set by a secret manager. Tests run the published Bash and Node.js snippets against offline substitutes.
- **Browser checks:** use Playwright's Chromium or set `CHROME_BIN` to a locally installed Chrome. Both scripts intercept requests before navigation and require no account or live services. The first-call check uses the OpenAPI examples and substitutes an in-memory clipboard.
- **Road costs:** `scripts/road-costs.mjs` owns the toll, trip and freight section, docs, call weights and the freight panel markup. The price per query is computed from `commercialapi/domain/plan.go`; the rules are in [road costs](../docs/product/road-costs.md).
- **Freight panel:** `static/assets/freight-panel.js` calls `GET /v1/data/freight/quote` with the API key typed in the console. The key stays in the form field, is cleared at sign-out and never appears in the URL or in the cURL example. City names come from the public `GET /v1/road-costs/cities`.
- **Changelog:** Keep a Changelog 1.1.0.
- **Agent discovery:** `/developers/llms.txt`, `/developers/openapi.yaml`, `/developers/openapi.json`.
- **Console forms ([B-BR-FORM-01/02](../docs/product/forms.md)):** `static/assets/console-forms.js` holds the pure checks, the message of each server refusal and the terms layout; `console.js` only wires them. Each field has its own error line. `/developers/terms/` shows the same terms.
- **Console privacy:** `/developers/console/` ships with `noindex, nofollow`, `Cache-Control: no-store`, and `Referrer-Policy: no-referrer`.
