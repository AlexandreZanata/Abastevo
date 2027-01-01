# Admin web

Static owner/staff panel for the backend admin API (`/v1/admin/*`): login,
accounts, grants and staff roles, contributors, station lookup, the visits of
[Abastevo Coins](../docs/product/community/coins.md) that wait for a person, forum and its agenda, audit,
the [help reports](../docs/product/helpdesk.md) of app accounts,
the daily usage funnel, the state of the data sources, the health of the modules, the owner's indicators, the [active defence](../docs/security/active-defense.md), the
[Pauta affiliate panel](../docs/product/pauta-affiliates.md), the companies waiting for the pilot and the company-approved support counts. It is served at `/admin/` from the
signed landing bundle, on its own host (staging: `admin.abastevo.com.br`, whose edge also proxies `/v1`), and
calls only same-origin relative `/v1/...` paths (`/v1/admin/*` plus public
station lookups). It is not the company app
(`business-web/`).

## Layout

| Path | Contents |
|------|----------|
| `src/api.ts` | Admin API client (DOM-free, unit-tested). |
| `src/session.ts` | Sign-in, invitation, the end of a session, its warning and the sign-out (BO-110, BO-111). |
| `src/forum.ts` | Forum: publications, the open one, comments that wait and the rights of the sources. |
| `src/contributors.ts` | Contributors: requests, the GitHub list, direct link and visibility of a profile. |
| `src/auditview.ts`, `src/audit.ts` | Audit page, and the Portuguese names of its actions. |
| `src/security.ts` | The optional second factor of the person signed in; in the menu only while the server has it. |
| `src/agenda.ts` | Forum agenda: waiting posts by day, drafts, and the desk that writes, previews and schedules a post in Brasília time. |
| `src/companies.ts` | Every company: state filter, name search, suspension and reactivation. |
| `src/pilots.ts` | Companies waiting for the pilot and their approval, cleared when the view closes. |
| `src/stations.ts` | Directory facts of one station. |
| `src/coins.ts` | Moedas: queue, photo and decision of coin visits, the account in the program and the totals. The photo is drawn on a canvas and has no address. |
| `src/defense.ts`, `src/defensewords.ts` | Defesa (owner only): state of the [active defence](../docs/security/active-defense.md), mode, incidents, measures, AI spending and notices, and the Portuguese words of the codes that the server sends. After an order it reads again for one minute, never on a standing timer. |
| `src/helpdesk.ts` | Chamados: queue by state, one report with diagnostics, messages and attachments, and the answers. An attachment is pointed at only after its audited opening. |
| `src/helpdeskparts.ts` | What the two views of Chamados, Conversa and Protocolo, are made of. One page serves both; the style sheet tells them apart. |
| `src/support.ts` | Support request and read state: one reference at a time, cleared when the view closes or the consent ends. |
| `src/validators.ts` | Form validation (DOM-free, unit-tested). |
| `src/affiliates.ts` | Pauta partner management and calculated commissions, separated by billing mode. Read-only while disabled. |
| `src/overview.ts` | First screen: the work waiting for the signed-in person, the last actions and the owner's month. |
| `src/indicators.ts` | Owner report: graphs, page and state breakdowns, product metrics and service health. |
| `src/accounts.ts` | Filtered cursor navigation, account details, grant history and staff roles. |
| `src/dom.ts` | Shared safe text and DOM helpers, commands and paged lists. |
| `src/usage.ts` | Usage funnel view: window choice, daily rows and the live paid count. |
| `src/sources.ts` | State of the data sources, with the Portuguese words for every code of `contracts/testdata/anp-source`. Read-only. |
| `src/modules.ts` | Saúde dos módulos (owner only): the modules with a problem, all of them with their checks, and the incidents of the [module contracts](../docs/operations/module-health.md). Read-only. |
| `src/app.ts` | Which page an address opens, and what the person may see. |
| `scripts/portal.mjs` | Menu of the panel, in the shared frame of the [portal design system](../docs/product/portal-design-system.md). |
| `static/app/index.html` | Single shell served for every admin route. |
| `static/assets/admin.css` | What the pages add to the shared frame. |
| `static/404.html`, `robots.txt`, `_headers` | Noindex fallback, disallow-all, CSP/cache rules. |
| `scripts/build.mjs`, `scripts/check.mjs` | Build (tsc, fingerprinting, landing styles/fonts/brand copy) and dist verification. |
| `tests/` | Node test runner suites. `tests/support/` has the page double and the check that a command repeats its operation. `dist/` is the gitignored output. |

## Commands

```sh
npm ci
npm run typecheck
npm run build
npm run check
npm test
```

`make quick-verify` runs these when `admin-web/` changes; `release-staging`
copies `dist/` into the landing bundle's `admin/` directory. The API mounts the
admin routes only when `ANPFUEL_ADMIN_KEY_SHA256` and `ANPFUEL_ADMIN_ORIGIN`
are set and, outside development, also the networks that may reach it
(`ANPFUEL_ADMIN_ALLOWED_CIDRS`); the raw key comes from `ops admin keygen` and
never enters Git.

## Rules

- Plain TypeScript `7.0.2` (strict), no framework and no runtime dependency.
- Every root-absolute reference starts with `/admin/`; build and check fail
  otherwise.
- The app shell hints only the statically imported JavaScript dependencies of
  its fingerprinted entry module. The browser still executes the original graph.
  The fallback page carries no module hints and no API is prefetched.
- Render data with `textContent`/`createElement` only.
- The CSRF token lives in a module variable, never in web storage. In-app
  navigation uses `history.pushState`; every full load starts at login and then
  opens the page it asked for. The first 401 of the open session returns to
  `/admin/login/` with a reason; one of an earlier session changes nothing.
- No request keeps a session alive on a timer. An answer that used the session
  starts its idle time again; 25 minutes later the page only warns.
- Every mutation sends `X-Admin-CSRF` and an `Idempotency-Key`.
- A form sends through `Commands` in `dom.ts` (BO-112): one command at a time, a
  status line, and the same operation again after a lost answer. A command and
  what undoes it share one instance.
- Each page has `leave()`, which drops its records and makes late answers write
  nothing, and is in `pages` of `app.ts`. One with `Commands`, or where a typed
  text or a chosen filter stays after that, also has `reset()` and is in
  `keepers`: it runs for another person and at `Sair` (BO-113).
- The admin key is never displayed, logged or stored; the input is a cleared
  `type=password` field with autocomplete off.

See [security and privacy](../docs/security/security-privacy.md) and the
[operations runbooks](../docs/operations/).

## Indicators and account operations

- **Indicadores** and **Afiliados** open only with the owner key. The server
  answers `403 admin.forbidden` to every employee.
- The indicators combine the day ranges returned by `GET /v1/admin/usage` and
  `GET /v1/admin/owner-overview`. Counters describe events. Play clicks, reported
  installations and first app activity are distinct. Missing measurements
  stay unknown, including partial Play windows. The geographic breakdown is
  aggregate and approximate. Never infer a person's location from it.
- Account listing is deliberate. An empty query lists all accounts. A search
  or status/access filter starts a new cursor chain. Account details and
  actions belong to the last selected account only. Leaving discards them.
  Benefits and badges show only with `accounts.benefits` and
  `accounts.badges`.
- A Premium grant by duration sends 1–1825 whole days for the server to date.
  Replacing an active grant requires an explicit choice. Each change has
  a reason, confirmation and history. Revocation affects the selected admin
  grant only. Store subscriptions and Pauta subscriptions stay independent.
