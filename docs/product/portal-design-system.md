# Portal design system

One look and one way to move for every signed-in portal of Abastevo: a black
strip on top, a black menu on the left, white pages and a search over every
function. Rule IDs: `B-BR-PORTAL-*`.

The frame lives in `landing/scripts/portal/`. A portal gives its menu and its
pages; it never copies the frame. Public pages follow another rule,
[B-BR-SEO-67](landing/search-quality.md).

## 1. Portals

| Portal | Address | Menu | First screen |
|---|---|---|---|
| Administration (`admin-web/`) | `/admin/` | Groups with one icon per link | Work waiting for this person |
| Company (`business-web/`) | `/empresas/` | Folding groups, one icon per group | Next steps and most used sections |
| API console (`developer-web/`) | `/developers/console/` | Four pages and the documentation | Usage of the month |
| Chat connections (`chat-web/`) | `/` on its own origin | Connections, budgets and setup | Authorized clients and pending reviews |

Pauta (`/pauta/`) and the dealer page (`/revendas/`) are public pages with a
small account box, not portals. They keep the header of the home. When one of
them grows into a work area with more than one page, it takes this frame.

## 2. Rules

- **B-BR-PORTAL-01 One frame.** The strip, menu, search, tabs and their
  styles come from `landing/scripts/portal/` at build time. A fix there
  reaches every portal in its next build. A portal's own stylesheet holds only
  what its pages add.
- **B-BR-PORTAL-02 Menu.** Up to sixteen destinations stay in view, each with
  its icon, in short groups. More than that go into folding groups that carry
  the icon; the group of the open page is the only one open. A link the
  person may not open is `hidden`, and an empty group disappears. The menu is
  a courtesy: the server still refuses. Its black column reaches the end of
  the page, also when the page is taller than the window.
- **B-BR-PORTAL-03 Search.** One field finds every section, action, filter,
  list and number of the portal, at any depth. It reads the pages once, before
  any record arrives. It sends, stores and logs nothing. It never offers what
  the permissions hide.
- **B-BR-PORTAL-04 One page at a time.** Each destination of the menu shows
  one page. Pages do not stack. Parts of one subject become tabs.
- **B-BR-PORTAL-05 Address and focus.** The address names the open page, by
  its path or after `#`. Reload and the back button return to it, and going back
  keeps what was already loaded. Opening a page moves the focus to its title and
  shows its top. The same address read again leaves both where they are. In the
  administration the browser tab begins with the name of the page.
- **B-BR-PORTAL-06 Sign-in.** Before sign-in there is no menu and no search.
  Company and API console show the header of the home; administration shows only
  the logo. Leaving, or changing company, empties the search and the pages.
- **B-BR-PORTAL-07 Small screens.** Up to 960 px wide the menu opens from a
  button and the search takes a second line. Nothing scrolls sideways except a
  wide table inside its own box.
- **B-BR-PORTAL-08 Access.** Text contrast is at least 4.5:1, a button is at least
  44 px high, every field has a label, the focus is visible, and text at 200%
  still fits. One title of level 1 is visible on each page.

## 3. Look

Black, white and lines. No gray cards, no shadows on the page, one light theme.

| Part | Value |
|---|---|
| Strip | `#000`, 72 px high, always in view |
| Menu | `#000`, 264 px wide; items 44 px high, radius 10 px |
| Open item | White background, black text |
| Page | `#fff`, side space 48 px, 32 px below 1184 px and 16 px on a phone |
| Page title | Manrope 800, 36 px, letter spacing −0.04em |
| Sentence under the title | Source Sans 3, 18 px, `#4b4b4b` |
| Section title | Manrope 700 |
| Lines | `#000` above a list or table, `#e2e2e2` between rows |
| Field border | `#7b7b7b`, radius 10 px |
| Main button | Black with white text; the second one white with a black border |
| Status chip | `portal-chip`; `data-tone="ok"` green, `data-tone="wait"` amber, no tone neutral |

The colours are the `--portal-*` variables of `portal.css`. Fonts, logo and icon
come from the home through `landing/scripts/site-chrome.mjs`.

Page parts, in the order a page uses them:

1. Title and one sentence that says what the page is for.
2. Tabs, when the page has more than one subject.
3. Filters, on one line above the list they change.
4. The list or table. Use `portal-rows` when the whole row opens something.
5. The detail of the open record.
6. The form that creates a record, closed until someone asks for it.

A number that matters goes large and alone, with its label. An empty list says
what will appear there. An error says what to do next.

## 4. Markup contract

`shell.mjs` writes the strip (`portalBar`), the menu (`portalNav`) and its links
(`portalLink`). `<body>` carries the class `portal`, and `main` is its direct
child, next to the strip and the menu.

| Attribute | Where | Meaning |
|---|---|---|
| `data-view` | Menu link | Id of the element with the page of this link |
| `data-find` | Link, heading, field or box | Other words people use. `off` leaves the element out |
| `data-quick` | Link, heading or button | Position in the list shown by an empty search |
| `data-records` | Menu link | Id of the page's own record search; offers "search in the records" |
| `data-denied="true"` | Any part of a page | This person may not use it: the search leaves it out |
| `data-tabs` | Page element | Its direct `section` children become tabs |
| `data-tab` | `section` | Name of the tab. A section without it goes with the one before; `*` is always shown |
| `aria-current="page"` | Menu link | The open page. The portal sets it; the frame follows it |

The tab of a detail opens when its `hidden` goes away. A page that shows another
record in a detail already open hides it first (`openPart` in `admin-web`). A
link to a part in another tab of the same page presses that tab before it moves
the focus (`openTab`).

The answer to a command stays outside the tabs, or in the tab of its button. A
failure of an open form shows beside the button of that form.

| Event on `document` | The portal sends it |
|---|---|
| `portal:ready` | Once, when every page is in the document and no record is |
| `portal:reset` | When the person, the company or the permissions change |

Shortcuts: `Ctrl K`, `⌘ K` or `/` open the search, the arrows choose, `Enter`
opens and `Esc` closes. The search reads headings, buttons, labels, options of a
filter, terms of a list and column headers. So names matter: "Adicionar
funcionário" is found, "Novo" is not.

## 5. Put a portal in the frame

1. List the destinations. Name each one with the word the person uses, one to
   four words. Split them in groups by task, not by team.
2. Write `scripts/portal.mjs` with the menu, from `portalBar` and `portalNav`.
   Add a missing icon to `shell.mjs`: one line of 1.8, 24 by 24.
3. In the build, write the files of `PORTAL_FILES` next to the other assets and
   load `portal.css` before the portal's own stylesheet and `portal.js` before
   its own script. Put `fontHints` of `site-chrome.mjs` before the stylesheets:
   without it a first visit keeps the system font.
4. Give each page an element with an id, one title and one sentence. Show one
   page at a time and set `aria-current` on its link.
5. Hide the links the session may not open and mark the denied parts of a page
   with `data-denied`.
6. Send `portal:ready` after the pages exist and `portal:reset` when the person or
   the company changes.
7. Add `data-find` for the synonyms, then search for ten tasks with the words a
   new person would use. Each must be in the first three answers.
8. Add the portal to the table of section 1 and to the checks below.

## 6. Checks

- `admin-web`: `npm test`, `npm run check` and `business-web/tests/backoffice.py`.
- `business-web`: `tests/workspace.py` for the menu, the search, the back button
  and the phone; `tests/browser.py` walks every section at three widths, both
  colour schemes and 200% text.
- `developer-web`: `tests/console_browser.py`.
- `chat-web` uses [the loopback browser suite](chat-connect.md#local-verification).

Every portal keeps a test that the search calls no address, that a denied section
is not offered, and that no page scrolls sideways at 360, 768 and 1440 px.
