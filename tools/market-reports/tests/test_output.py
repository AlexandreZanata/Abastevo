"""Layout, keyboard, network and PDF checks on the generated files.

Builds the three examples once in a temporary directory. Set MARKET_REPORTS to
check an existing package instead. Needs the browser test requirements in
business-web/tests/requirements.txt and poppler-utils.
"""

import contextlib
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from playwright.sync_api import sync_playwright

TOOL = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(TOOL / "dev"))
from print import QUIET, reproducible
from verify import verify

EXAMPLES = ("norte-de-mt", "manaus-cuiaba", "cinco-ufs")
HARD = (
    "empate",
    "lacunas",
    "longos",
    "marcas-3-24",
    "marcas-4-25",
    "marcas-5-23",
    "marcas-5-28",
    "marcas-5-50",
    "milhoes",
    "notas",
    "quedas",
    "vazio",
)
# The group is the one character that changes in a sound report.
PLANTED = {
    "highlight": r'class="value">[^<]*(\d)',
    "note of a highlight": r'class="why">Queda[^<]*(\d)',
    "summary cell": r'data-label="Base[^<]*?(\d)</td>',
    "chart city": r"<figcaption>([A-Z])",
    "chart label": r'class="end"[^>]*>[^<]*(\d)',
    "city above a column": r'colspan="2"><span>([A-Z])',
    "city above the models": r"<div><table><caption><span>([A-Z])",
    "month of the source": r"competência de (\w)",
    "digest of the edition": r'<span class="url">(\w)',
}
MM = 72 / 25.4
# A zoom of 200% halves the CSS viewport: 1440 becomes 720 and 320 becomes 160.
# At 354 a table changes from whole cities to one half of a city at a time.
ZOOMED = (240, 215, 207, 206, 201, 195, 180, 160)
WIDTHS = (1920, 1440, 1024, 960, 768, 720, 512, 390, 384, 360, 354, 320, *ZOOMED)

# Text outside a scrolling region must stay inside the viewport, no cell text
# may leave its cell and no word or number may continue on a second line. Only
# an address and a digest may break anywhere.
OVERFLOW = """() => {
  const width = document.documentElement.clientWidth, bad = [];
  if (document.documentElement.scrollWidth > width) bad.push(['page', document.documentElement.scrollWidth]);
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let node; (node = walk.nextNode());) {
    if (!node.data.trim() || node.parentElement.closest('.skip, svg title')) continue;
    const head = node.parentElement.closest('thead');
    if (head && getComputedStyle(head).position === 'absolute') continue; // Only for a screen reader.
    const range = document.createRange(); range.selectNodeContents(node);
    const lines = new Set([...range.getClientRects()].map((box) => Math.round(box.top)));
    if (/^[\\s+−<\\d.,%]+$/.test(node.data) && lines.size > 1) bad.push(['broken number', node.data.trim()]);
    if (lines.size > 1 && !node.parentElement.closest('.url')) for (const word of node.data.matchAll(/[^\\s/-]+/g)) {
      const part = document.createRange(); part.setStart(node, word.index); part.setEnd(node, word.index + word[0].length);
      if (new Set([...part.getClientRects()].map((box) => Math.round(box.top))).size > 1) bad.push(['broken word', word[0]]);
    }
    for (const box of range.getClientRects()) {
      if (!box.width || (box.width <= 1 && box.height <= 1)) continue;
      const scroll = node.parentElement.closest('.scroll');
      if (!scroll && (box.right > width + 0.5 || box.left < -0.5)) bad.push([node.data.trim().slice(0, 60), box.left, box.right]);
      const cell = node.parentElement.closest('td, th');
      if (cell && getComputedStyle(cell.closest('table').tHead ?? cell).position !== 'absolute') {
        const own = cell.getBoundingClientRect();
        if (box.right > own.right + 0.5 || box.left < own.left - 0.5) bad.push(['cell', node.data.trim(), box.right - own.right]);
      }
    }
  }
  return bad.slice(0, 5);
}"""

CONTRAST = """() => {
  const light = (rgb) => { const [r, g, b] = rgb.map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
  const parse = (color) => color.match(/[\\d.]+/g).map(Number);
  const low = [];
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let node; (node = walk.nextNode());) {
    const element = node.parentElement;
    if (!node.data.trim() || element.closest('svg title')) continue;
    const style = getComputedStyle(element);
    const text = parse(element.closest('svg') ? style.fill : style.color);
    let back = [255, 255, 255];
    for (let e = element; e; e = e.parentElement) { const c = parse(getComputedStyle(e).backgroundColor); if (c.length === 3 || c[3] === 1) { back = c.slice(0, 3); break; } }
    const [a, b] = [light(text.slice(0, 3)), light(back)].sort((x, y) => y - x);
    const ratio = (a + 0.05) / (b + 0.05);
    if (ratio < 4.5) low.push([node.data.trim().slice(0, 40), ratio]);
  }
  return low.slice(0, 5);
}"""


# Counts every packet sent in a private network that has a route but no server.
# IPv6 stays off on the dummy link so that the kernel itself sends nothing.
PACKETS = """
ip link set lo up && ip link add dummy0 type dummy || exit 9
echo 1 > /proc/sys/net/ipv6/conf/dummy0/disable_ipv6
ip addr add 198.51.100.2/24 dev dummy0 && ip link set dummy0 up || exit 9
ip route add default via 198.51.100.1 dev dummy0
ip neigh add 198.51.100.1 lladdr 02:00:00:00:00:01 dev dummy0
"$@" > /dev/null || exit 1
awk 'NR > 2 {sent += $11} END {print sent}' /proc/net/dev
"""


def isolated(*command):
    return subprocess.run(
        ["unshare", "-rn", "bash", "-c", PACKETS, "packets", *map(str, command)],
        capture_output=True,
        text=True,
        timeout=120,
        check=False,
    )


def run(*command, **options):
    return subprocess.run(
        [str(part) for part in command],
        check=True,
        capture_output=True,
        timeout=120,
        **options,
    ).stdout


def setUpModule():
    global PACKAGE, HARD_CASES, PLAYWRIGHT, BROWSER
    temporary = tempfile.TemporaryDirectory(prefix="market-report-")
    unittest.addModuleCleanup(temporary.cleanup)
    work = Path(temporary.name)
    HARD_CASES = work / "hard"
    HARD_CASES.mkdir()
    run("node", TOOL / "tests/hard-case.mjs", HARD_CASES)
    PACKAGE = Path(os.getenv("MARKET_REPORTS") or work / "package").resolve()
    if not PACKAGE.exists():
        run("node", TOOL / "demo.mjs", "--output", PACKAGE)
    PLAYWRIGHT = sync_playwright().start()
    unittest.addModuleCleanup(PLAYWRIGHT.stop)
    BROWSER = PLAYWRIGHT.chromium.launch(
        executable_path=os.getenv("CHROME_BIN") or shutil.which("google-chrome"),
        args=QUIET,
    )
    unittest.addModuleCleanup(BROWSER.close)


def previews():
    yield from ((n, PACKAGE / n / "relatorio.html") for n in EXAMPLES)
    screens = [name for name in HARD if not name.startswith("marcas")]
    yield from ((n, HARD_CASES / f"{n}.html") for n in screens)
    yield "index", PACKAGE / "index.html"


def printed():
    yield from ((n, PACKAGE / n / "relatorio.pdf") for n in EXAMPLES)
    yield from ((n, HARD_CASES / f"{n}.pdf") for n in HARD)


class Preview(unittest.TestCase):
    def open(self, file, width, density=1):
        context = BROWSER.new_context(
            viewport={"width": width, "height": 900}, device_scale_factor=density
        )
        self.addCleanup(context.close)
        page = context.new_page()
        self.requests, self.errors = [], []
        page.on("request", lambda request: self.requests.append(request.url))
        page.on("console", lambda message: self.errors.append(message.text))
        page.on("pageerror", lambda error: self.errors.append(str(error)))
        page.goto(file.as_uri())
        page.evaluate("document.fonts.ready")
        return page

    def test_no_overflow_at_the_required_widths_and_zoom(self):
        for name, file in previews():
            page = self.open(file, 1440)
            for width in WIDTHS:
                with self.subTest(name=name, width=width):
                    page.set_viewport_size({"width": width, "height": 900})
                    self.assertEqual(page.evaluate("innerWidth"), width)
                    self.assertEqual(page.evaluate(OVERFLOW), [])
                    self.assertEqual(self.errors, [])

    def test_the_overflow_check_notices_a_planted_defect(self):
        page = self.open(PACKAGE / "cinco-ufs/relatorio.html", 360)
        page.evaluate("document.querySelector('.lead').style.whiteSpace = 'nowrap'")
        self.assertEqual(page.evaluate(OVERFLOW)[0][0], "page")
        page.evaluate("""() => {
          document.querySelector('.lead').style.whiteSpace = '';
          document.querySelector('#tipos tbody td').textContent = '9.999.999.999.999.999.999';
        }""")
        self.assertEqual(page.evaluate(OVERFLOW)[0][0], "cell")
        # A squeezed column that writes one letter on each line overflows nothing.
        page.reload()
        page.evaluate("""() => {
          document.querySelector('#modelos tbody th').innerHTML = '<div style="width:1ch;overflow-wrap:anywhere">HONDA</div>';
        }""")
        self.assertEqual(page.evaluate(OVERFLOW), [["broken word", "HONDA"]])

    def test_no_overflow_with_twice_the_default_letter_size(self):
        # The same reader may raise the letter size of the browser instead.
        browser = PLAYWRIGHT.chromium.launch(
            executable_path=os.getenv("CHROME_BIN") or shutil.which("google-chrome"),
            args=(*QUIET, "--blink-settings=defaultFontSize=32"),
        )
        self.addCleanup(browser.close)
        for name, file in previews():
            page = browser.new_page()
            page.goto(file.as_uri())
            page.evaluate("document.fonts.ready")
            root = "getComputedStyle(document.documentElement).fontSize"
            self.assertEqual(page.evaluate(root), "32px")
            for width in (430, 412, 360, 320):
                with self.subTest(name=name, width=width):
                    page.set_viewport_size({"width": width, "height": 900})
                    self.assertEqual(page.evaluate(OVERFLOW), [])
            page.close()

    def test_asks_to_slide_only_a_table_with_hidden_columns(self):
        for name, file in previews():
            page = self.open(file, 1440)
            for width in WIDTHS:
                with self.subTest(name=name, width=width):
                    page.set_viewport_size({"width": width, "height": 900})
                    tables = page.evaluate("""() => [...document.querySelectorAll('.scroll')]
                      .filter((box) => box.querySelector('.wide'))
                      .map((box) => [box.scrollWidth - box.clientWidth,
                        getComputedStyle(box.querySelector('.hint')).display !== 'none'])""")
                    self.assertEqual(len(tables), 0 if name == "index" else 4)
                    for hidden, hint in tables:
                        self.assertEqual(hint, hidden > 0)
                        self.assertFalse(0 < hidden < 24, f"slides only {hidden}px")

    def test_draws_no_shadow_beside_a_whole_table(self):
        # The edges round differently at each density, so a hairline could show.
        for width in (1009, 1440, 1920):
            for density in (1, 1.25, 1.5, 2, 2.625, 3):
                page = self.open(
                    PACKAGE / "norte-de-mt/relatorio.html", width, density=density
                )
                page.evaluate(
                    "document.querySelectorAll('table').forEach((t) => { t.style.visibility = 'hidden'; })"
                )
                with self.subTest(width=width, density=density):
                    self.assertGreater(page.locator(".scroll").count(), 4)
                    drawn = page.screenshot(full_page=True)
                    page.evaluate(
                        "document.querySelectorAll('.scroll').forEach((box) => { box.style.background = 'none'; })"
                    )
                    self.assertTrue(
                        drawn == page.screenshot(full_page=True), "it shows"
                    )

    def test_loads_nothing_but_itself(self):
        for name, file in previews():
            with self.subTest(name=name):
                page = self.open(file, 1440)
                page.wait_for_timeout(100)
                other = [u for u in self.requests if not u.startswith("data:")]
                self.assertEqual(other, [file.as_uri()])
                loaded = page.evaluate(
                    "[...document.fonts].map(f => f.family.replaceAll('\"', '') + ' ' + f.status).sort()"
                )
                self.assertEqual(loaded, ["Manrope loaded", "Source Sans 3 loaded"])

    def test_text_contrast(self):
        for name, file in previews():
            with self.subTest(name=name):
                self.assertEqual(self.open(file, 1440).evaluate(CONTRAST), [])

    def test_forced_colors_keep_charts_and_brand_visible(self):
        for scheme in ("light", "dark"):
            context = BROWSER.new_context(forced_colors="active", color_scheme=scheme)
            self.addCleanup(context.close)
            page = context.new_page()
            page.goto((PACKAGE / "cinco-ufs/relatorio.html").as_uri())
            colors = page.evaluate(
                """() => { const of = (s, p) => getComputedStyle(document.querySelector(s))[p];
                  return { page: of('body', 'backgroundColor'), text: of('body', 'color'), line: of('.panel .line', 'stroke'), label: of('.panel text', 'fill'),
                    end: of('.panel .end', 'fill'), halo: of('.panel .end', 'stroke'), dot: of('.panel circle', 'fill'), band: of('.band', 'backgroundColor'), bar: of('.bar i', 'backgroundColor') }; }"""
            )
            with self.subTest(scheme=scheme):
                for part in ("line", "label", "end", "dot", "bar"):
                    self.assertEqual(colors[part], colors["text"], part)
                self.assertEqual(colors["halo"], colors["page"])
                self.assertEqual(colors["band"], "rgb(0, 0, 0)")

    def test_a_cut_table_never_shows_part_of_a_number_as_another(self):
        # The five-city monthly table fits a tablet. Wider tables show a shadow
        # at the edge that hides columns.
        page = self.open(PACKAGE / "cinco-ufs/relatorio.html", 768)
        fits = "e => e.scrollWidth <= e.clientWidth"
        self.assertTrue(page.locator("#evolucao .scroll").evaluate(fits))
        self.assertFalse(page.locator("#tipos .scroll").evaluate(fits))
        self.assertIn(
            "local",
            page.locator("#tipos .scroll").evaluate(
                "e => getComputedStyle(e).backgroundAttachment"
            ),
        )
        for width in (768, 360):
            page.set_viewport_size({"width": width, "height": 900})
            cut = page.evaluate(
                """() => [...document.querySelectorAll('#tipos tbody td, #marcas tbody td')].filter((cell) => {
                  const range = document.createRange(); range.selectNodeContents(cell.firstChild);
                  const edge = cell.closest('.scroll').getBoundingClientRect().right, box = range.getBoundingClientRect();
                  return box.left < edge && box.right > edge; }).length"""
            )
            with self.subTest(width=width):
                self.assertEqual(cut, 0)

    def test_a_table_rests_where_the_numbers_are_whole(self):
        # Neither the fixed names on the left nor the frame on the right may
        # cut a number in half at any snap stop (130.845 as 0.845 or 13,78% as 78%).
        for name in ("norte-de-mt", "manaus-cuiaba", "cinco-ufs"):
            page = self.open(PACKAGE / name / "relatorio.html", 360)
            for width in (*WIDTHS, 412, 600, 1009):
                page.set_viewport_size({"width": width, "height": 900})
                rests = page.evaluate("""() => [...document.querySelectorAll('.scroll')].filter((box) => box.querySelector('.wide')).map((box) => {
                  const end = box.scrollWidth - box.clientWidth, leftStops = {}, rightStops = {}, clipped = {};
                  const frame = box.getBoundingClientRect();
                  for (let x = 0; x <= end + 40; x += 20) {
                    box.scrollLeft = x;
                    const at = Math.round(box.scrollLeft);
                    const edge = box.querySelector('tbody th').getBoundingClientRect().right;
                    let leftCut = 0, rightCut = 0;
                    for (const cell of box.querySelectorAll('tbody td')) {
                      const range = document.createRange(); range.selectNodeContents(cell.firstChild);
                      const text = range.getBoundingClientRect();
                      if (!text.width) continue;
                      if (text.left < edge - 1 && text.right > edge + 1) leftCut++;
                      if (text.left < frame.right - 1 && text.right > frame.right + 1) rightCut++;
                    }
                    leftStops[at] = leftCut;
                    rightStops[at] = rightCut;
                    clipped[at] = box.querySelector('caption > span').getBoundingClientRect().left < frame.left - 1 ? 1 : 0;
                  }
                  box.scrollLeft = 0;
                  return [end, leftStops, rightStops, clipped]; })""")
                for i, (end, left_stops, right_stops, clipped) in enumerate(rests):
                    with self.subTest(name=name, width=width, table=i):
                        self.assertAlmostEqual(max(map(int, left_stops)), end, delta=1)
                        self.assertEqual(
                            {at: c for at, c in left_stops.items() if c}, {}
                        )
                        self.assertEqual(
                            {at: c for at, c in right_stops.items() if c}, {}
                        )
                        self.assertEqual([at for at, c in clipped.items() if c], [])

    def test_caption_stays_inside_scroll_frame_at_420px(self):
        # At 420px (fractional container width) a sticky caption rounded left
        # by 0.8px outside its frame in norte-de-mt at the rightmost scroll stop.
        page = self.open(PACKAGE / "norte-de-mt/relatorio.html", 420)
        bad = page.evaluate("""() => [...document.querySelectorAll('.scroll')].flatMap((box, i) => {
          const end = box.scrollWidth - box.clientWidth;
          if (end <= 0) return [];
          box.scrollLeft = end;
          const f = box.getBoundingClientRect();
          const cap = box.querySelector('caption > span').getBoundingClientRect();
          const diff = f.left - cap.left;
          box.scrollLeft = 0;
          return diff > 0.6 ? [[i, diff]] : [];
        })""")
        self.assertEqual(bad, [])

    def test_long_model_code_stays_whole_at_320px_and_zoom(self):
        # ACTROS4844K8X4 wrapped its trailing "4" onto a third line between
        # 320 and 324px, and at 640px with twice the default letter size.
        large = PLAYWRIGHT.chromium.launch(
            executable_path=os.getenv("CHROME_BIN") or shutil.which("google-chrome"),
            args=(*QUIET, "--blink-settings=defaultFontSize=32"),
        )
        self.addCleanup(large.close)
        for browser, widths in ((BROWSER, (320, 324, 337)), (large, (640, 648, 674))):
            page = browser.new_page()
            self.addCleanup(page.close)
            page.goto((PACKAGE / "cinco-ufs/relatorio.html").as_uri())
            page.evaluate("document.fonts.ready")
            page.evaluate("""() => {
              document.querySelector('#modelos tbody th').textContent = 'I/M.BENZ ACTROS4844K8X4';
            }""")
            for width in widths:
                with self.subTest(width=width):
                    page.set_viewport_size({"width": width, "height": 900})
                    self.assertEqual(page.evaluate(OVERFLOW), [])

    def test_long_city_name_never_leaves_a_letter_alone(self):
        for width in (320, 360, 390):
            page = self.open(HARD_CASES / "longos.html", width)
            with self.subTest(width=width):
                self.assertEqual(page.evaluate(OVERFLOW), [])

    def test_every_resting_column_has_its_city_and_all_its_values(self):
        # A phone shows one half of a city at a time, so the name must follow it.
        for name in ("norte-de-mt", "manaus-cuiaba", "cinco-ufs"):
            page = self.open(PACKAGE / name / "relatorio.html", 320)
            for width in (160, 180, 206, 320, 354, 360, 768):
                page.set_viewport_size({"width": width, "height": 900})
                nameless = page.evaluate("""() => [...document.querySelectorAll('.wide.long')].flatMap((table) => {
                  const box = table.closest('.scroll'), frame = box.getBoundingClientRect(), bad = [];
                  const text = (cell) => {
                    const walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT), boxes = [];
                    for (let node; (node = walk.nextNode());) {
                      const range = document.createRange(); range.selectNodeContents(node); boxes.push(...range.getClientRects());
                    }
                    return [Math.min(...boxes.map((b) => b.left)), Math.max(...boxes.map((b) => b.right))]; };
                  const end = box.scrollWidth - box.clientWidth;
                  for (let x = 0; x <= end + 40; x += 40) {
                    box.scrollLeft = x;
                    const edge = table.querySelector('tbody th').getBoundingClientRect().right;
                    const whole = ([left, right]) => left > edge - 1 && right < frame.right + 1;
                    [...table.querySelectorAll('.units th')].forEach((unit, i) => {
                      const city = table.querySelectorAll('.cities .start')[i >> 1];
                      if (!whole(text(unit))) return;
                      if (!whole(text(city))) bad.push([Math.round(box.scrollLeft), city.textContent]);
                      // A note such as "fora das 10" spans both halves and must not leave one blank.
                      for (const row of table.tBodies[0].rows) {
                        let at = -1; const cell = [...row.cells].find((c) => (at += c.colSpan) > i);
                        if (!whole(text(cell))) bad.push([Math.round(box.scrollLeft), row.cells[0].textContent, city.textContent]);
                      } });
                  }
                  box.scrollLeft = 0;
                  return bad; })""")
                with self.subTest(name=name, width=width):
                    self.assertEqual(nameless, [])

    def test_key_numbers_need_no_scroll_on_a_phone(self):
        page = self.open(PACKAGE / "cinco-ufs/relatorio.html", 360)
        hidden = page.evaluate(
            """() => [...document.querySelectorAll('#resumo .scroll')]
              .filter((e) => e.scrollWidth > e.clientWidth).length"""
        )
        self.assertEqual(hidden, 0)
        label = page.evaluate(
            """() => getComputedStyle(document.querySelector('.summary td:last-child'), '::before').content"""
        )
        self.assertEqual(label, '"Variação em %"')
        # A city name uses the whole width of its block.
        widths = page.evaluate(
            """() => [...document.querySelectorAll('.cities-list tbody th')]
              .map((e) => e.offsetWidth - e.closest('.scroll').clientWidth)"""
        )
        self.assertEqual(set(widths), {0})

    def test_keyboard_reaches_every_control_and_region(self):
        page = self.open(PACKAGE / "cinco-ufs/relatorio.html", 360)
        total = page.evaluate(
            "document.querySelectorAll('a[href], [tabindex=\"0\"]').length"
        )
        seen = []
        for step in range(total):
            page.keyboard.press("Tab")
            state = page.evaluate(
                """() => { const e = document.activeElement, b = e.getBoundingClientRect(), s = getComputedStyle(e);
                  return { name: e.getAttribute('aria-label') ?? e.textContent, tall: b.height, top: b.top, outline: s.outlineStyle, scrolls: e.scrollWidth > e.clientWidth }; }"""
            )
            seen.append(state["name"])
            self.assertNotEqual(state["outline"], "none", state)
            if step == 0:
                page.wait_for_timeout(50)
                self.assertEqual(state["name"], "Ir para o resumo")
                self.assertGreaterEqual(state["top"], 0)
        self.assertEqual(len(set(seen)), total)
        region = page.locator("#tipos .scroll")
        region.focus()
        page.keyboard.press("ArrowRight")
        # The policy of the page forbids eval, so wait_for_function cannot poll.
        for _ in range(100):
            if page.evaluate("document.querySelector('#tipos .scroll').scrollLeft"):
                break
            page.wait_for_timeout(50)
        else:
            self.fail("the arrow key did not scroll the table")
        # The row name stays in place while the numbers scroll.
        page.evaluate("document.querySelector('#tipos .scroll').scrollLeft = 400")
        fixed = page.evaluate(
            "document.querySelector('#tipos tbody th').getBoundingClientRect().left"
        )
        self.assertAlmostEqual(fixed, 16, delta=1)

    def test_structure_for_assistive_technology(self):
        page = self.open(PACKAGE / "cinco-ufs/relatorio.html", 1440)
        self.assertEqual(
            page.evaluate(
                """() => ({
                  lang: document.documentElement.lang, h1: document.querySelectorAll('h1').length,
                  bare: [...document.querySelectorAll('table')].filter((t) => !t.caption || !t.tHead).length,
                  columns: [...document.querySelectorAll('.wide:has([scope=colgroup])')].filter((t) => [...t.querySelectorAll('colgroup')].reduce((n, g) => n + (g.span || 1), 0) !== t.rows[1].cells.length + 1).length,
                  levels: [...document.querySelectorAll('h1,h2,h3')].map((e) => Number(e.tagName[1])).filter((n, i, all) => i && n > all[i - 1] + 1).length,
                  loose: [...document.querySelectorAll('th')].filter((t) => !t.scope).length,
                  images: [...document.querySelectorAll('svg')].filter((s) => s.getAttribute('role') !== 'img' || !s.getAttribute('aria-label')).length,
                  ids: document.querySelectorAll('[id]').length - new Set([...document.querySelectorAll('[id]')].map((e) => e.id)).size,
                })"""
            ),
            {
                "lang": "pt-BR",
                "h1": 1,
                "columns": 0,
                "levels": 0,
                "bare": 0,
                "loose": 0,
                "images": 0,
                "ids": 0,
            },
        )


class Links(unittest.TestCase):
    def test_every_file_is_linked_and_every_link_opens(self):
        linked = set()
        for page in PACKAGE.rglob("*.html"):
            for link in re.findall(r'href="([^"]*)"', page.read_text("utf-8")):
                if link.startswith(("#", "https://")):
                    continue
                target = (page.parent / link).resolve()
                self.assertTrue(target.is_relative_to(PACKAGE), link)
                self.assertTrue(target.is_file(), link)
                if page.parent == PACKAGE:
                    linked.add(target)
        files = {p for folder in EXAMPLES for p in (PACKAGE / folder).rglob("*.*")}
        self.assertEqual(files - linked, set())


class Printed(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        jobs = [
            {"html": str(HARD_CASES / f"{n}.html"), "pdf": str(HARD_CASES / f"{n}.pdf")}
            for n in HARD
        ]
        run(
            sys.executable,
            "-B",
            TOOL / "dev/print.py",
            input=json.dumps({"date": "2026-12-30", "jobs": jobs}).encode(),
        )

    def words(self, pdf):
        """Pages as lists of (left, top, right, bottom, text) in points."""
        page = run("pdftotext", "-bbox", pdf, "-").decode()
        number = r'="([\d.]+)"'
        pattern = (
            f"<word xMin{number} yMin{number} xMax{number} yMax{number}>(.*?)</word>"
        )
        return [
            [(*map(float, m[:4]), m[4]) for m in re.findall(pattern, part)]
            for part in page.split("<page ")[1:]
        ]

    def test_every_page_is_a4_with_text_source_and_number(self):
        for name, pdf in printed():
            with self.subTest(name=name):
                info = run("pdfinfo", "-f", "1", "-l", "-1", pdf).decode()
                sizes = re.findall(r"Page +\d+ size: +([\d.]+) x ([\d.]+)", info)
                pages = int(re.search(r"Pages: +(\d+)", info)[1])
                self.assertEqual(len(sizes), pages)
                for width, height in sizes:
                    self.assertAlmostEqual(float(width), 210 * MM, delta=0.7)
                    self.assertAlmostEqual(float(height), 297 * MM, delta=0.7)
                self.assertRegex(info, r"Tagged: +yes")
                self.assertRegex(info, r"JavaScript: +no")
                for i, words in enumerate(self.words(pdf), 1):
                    text = " ".join(word[4] for word in words)
                    self.assertIn(f"Página {i} de {pages}", text)
                    self.assertIn("Fonte: Senatran / Ministério dos Transportes", text)
                    self.assertIn("outubro de 2026", text)
                    # A heading, loose notes or the reading box alone have up to
                    # 90 words and 10 figures with the running header and footer.
                    figures = [w for w in words if re.search(r"\d", w[4])]
                    full = len(figures) > 12 or len(words) > 120
                    self.assertTrue(full, f"page {i} is almost empty")

    def test_no_text_is_cut_or_collides(self):
        for name, pdf in printed():
            for i, words in enumerate(self.words(pdf), 1):
                with self.subTest(name=name, page=i):
                    for left, top, right, bottom, text in words:
                        self.assertGreaterEqual(left, 14 * MM - 1, text)
                        self.assertLessEqual(right, 196 * MM + 1, text)
                        self.assertLessEqual(bottom, 297 * MM - 10, text)
                    # The box of a word spans the whole font height. The ink of
                    # capitals and digits is about the 44% in the middle.
                    ink = [
                        (
                            w[0],
                            w[1] + 0.28 * (w[3] - w[1]),
                            w[2],
                            w[3] - 0.28 * (w[3] - w[1]),
                            w[4],
                        )
                        for w in words
                    ]
                    clash = [
                        (a[4], b[4])
                        for n, a in enumerate(ink)
                        for b in ink[n + 1 :]
                        if min(a[2], b[2]) - max(a[0], b[0]) > 1
                        and min(a[3], b[3]) - max(a[1], b[1]) > 0.5
                    ]
                    self.assertEqual(clash, [])

    def test_the_first_page_holds_the_whole_summary(self):
        for name, pdf in printed():
            with self.subTest(name=name):
                first, second, *_ = (
                    " ".join(word[4] for word in page) for page in self.words(pdf)
                )
                for text in (
                    "Maior frota",
                    "Frota e variação por município",
                    "Perfil de cada cidade",
                    "Cálculos do Abastevo.",
                ):
                    self.assertIn(text, first)
                self.assertTrue(
                    second.startswith("Abastevo Mercado"), "no running header"
                )
                self.assertIn("Evolução da frota", second)

    def test_no_heading_is_left_at_the_end_of_a_page(self):
        titles = r"(Evolução da frota|Tipos de veículo|Variação por tipo em doze meses|Marcas|Modelos|Fontes e método)"
        for name, pdf in printed():
            pages = run("pdftotext", "-layout", pdf, "-").decode().split("\f")[:-1]
            for i, page in enumerate(pages, 1):
                with self.subTest(name=name, page=i):
                    lines = [line.strip() for line in page.splitlines() if line.strip()]
                    self.assertNotRegex(lines[-2], f"^{titles}$")

    def test_a_brand_table_starts_below_its_heading_and_explains_itself(self):
        for name, pdf in printed():
            with self.subTest(name=name):
                pages = run("pdftotext", "-layout", pdf, "-").decode().split("\f")
                first = next(
                    p for p in pages if re.search(r"^\s*Marcas$", p, re.MULTILINE)
                )
                self.assertIn("Não identificadas:", first)
                self.assertIn("Marcas na base do RENAVAM", first)
                # Every page that continues the table repeats its header.
                rows = [
                    p
                    for p in pages
                    if re.search(r"^\s*(Marca \d\d|Honda) ", p, re.MULTILINE)
                ]
                self.assertEqual(len(rows) > 1, name == "marcas-5-50")
                for page in rows:
                    self.assertRegex(page, r"Marca +Veículos +% da base|% da base")
                    self.assertRegex(page, r"(?m)^\s*(MT|AM|PR) +[A-Z]{2}")

    def test_a_model_table_never_continues_on_another_page(self):
        for name, pdf in printed():
            with self.subTest(name=name):
                pages = run("pdftotext", "-layout", pdf, "-").decode().split("\f")
                tables = [
                    (p.count("Nº"), p.count("Outros modelos"), p.count("% da base"))
                    for p in pages
                    if "Nº" in p or "Outros modelos" in p
                ]
                self.assertTrue(tables)
                for headers, ends, units in tables:
                    self.assertEqual((headers, ends), (units, units))

    def test_axis_labels_are_complete(self):
        for name, pdf in printed():
            with self.subTest(name=name):
                for page in self.words(pdf):
                    for word in page:
                        text = word[4].replace("&lt;", "<")
                        if text.endswith("%") and text != "%":
                            self.assertRegex(text, r"^[+−]?<?\d[\d.]*(,\d+)?%$")

    def test_fonts_are_embedded_and_metadata_is_clean(self):
        for name, pdf in printed():
            with self.subTest(name=name):
                rows = run("pdffonts", pdf).decode().splitlines()[2:]
                self.assertTrue(rows)
                for row in rows:
                    self.assertRegex(row, r"(Manrope|SourceSans3).* yes yes yes ")
                raw = pdf.read_bytes()
                for secret in (b"file:", b"/home/", b"/tmp/", b"market-report-"):
                    self.assertNotIn(secret, raw)
                self.assertEqual(raw.count(b"(D:20261230000000+00'00')"), 2)


class Verification(unittest.TestCase):
    def refusal(self, root):
        """What verify.py says about a package with an up to date manifest."""
        for place in (root / "cinco-ufs", root):
            record = json.loads((place / "manifesto.json").read_text("utf-8"))
            files = [f for f in record["arquivos"] if (place / f["caminho"]).exists()]
            for file in files:
                content = (place / file["caminho"]).read_bytes()
                file["bytes"] = len(content)
                file["sha256"] = hashlib.sha256(content).hexdigest()
            record["arquivos"] = files
            (place / "manifesto.json").write_text(json.dumps(record), "utf-8")
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                verify(root)
        except SystemExit as error:
            return str(error)
        return "not noticed"

    def test_notices_one_wrong_character_wherever_it_is(self):
        with tempfile.TemporaryDirectory(prefix="market-report-") as directory:
            work, root = Path(directory), Path(directory) / "package"
            shutil.copytree(PACKAGE / "cinco-ufs", root / "cinco-ufs")
            for name in ("index.html", "manifesto.json"):
                shutil.copy(PACKAGE / name, root)
            self.assertEqual(self.refusal(root), "not noticed")
            page, sheet = (root / f"cinco-ufs/relatorio.{e}" for e in ("html", "pdf"))
            right, jobs = page.read_text("utf-8"), []
            for i, (name, pattern) in enumerate(PLANTED.items()):
                spot = re.search(pattern, right)
                self.assertTrue(spot, name)
                wrong = str(9 - int(spot[1])) if spot[1].isdigit() else "X"
                html = work / f"{i}.html"
                html.write_text(
                    right[: spot.start(1)] + wrong + right[spot.end(1) :], "utf-8"
                )
                jobs.append({"html": str(html), "pdf": str(work / f"{i}.pdf")})
            run(
                sys.executable,
                "-B",
                TOOL / "dev/print.py",
                input=json.dumps({"date": "2026-12-30", "jobs": jobs}).encode(),
            )
            for name, job in zip(PLANTED, jobs, strict=True):
                with self.subTest(planted=name, form="PDF"):
                    page.write_text(right, "utf-8")
                    shutil.copy(job["pdf"], sheet)
                    self.assertRegex(self.refusal(root), "^PDF ")
                with self.subTest(planted=name, form="both"):
                    shutil.copy(job["html"], page)
                    self.assertRegex(self.refusal(root), "^(?!PDF |not noticed)")


class Generation(unittest.TestCase):
    def test_sends_no_packet_and_repeats_every_byte(self):
        probe = isolated("true")
        if probe.returncode:
            self.skipTest("no private network namespace here")
        control = isolated("bash", "-c", "echo x > /dev/udp/198.51.100.9/9")
        self.assertEqual(control.stdout.strip(), "1", control.stderr)
        with tempfile.TemporaryDirectory(prefix="market-report-") as directory:
            again = Path(directory) / "package"
            result = isolated("node", TOOL / "demo.mjs", "--output", again)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout.strip(), "0")

            def contents(root):
                return {
                    p.relative_to(root).as_posix(): p.read_bytes()
                    for p in root.rglob("*")
                    if p.is_file()
                }

            one, two = contents(PACKAGE), contents(again)
            self.assertEqual(set(one), set(two))
            self.assertEqual([n for n in one if one[n] != two[n]], [])

    def test_removes_only_what_changes_between_prints(self):
        def pdf(first, second, clock):
            stamp = b"(D:2026123" + clock + b"+00'00')"
            return (
                b"/CreationDate "
                + stamp
                + b"/ModDate "
                + stamp
                + b"/ID (node"
                + first
                + b")/Headers [(node"
                + first
                + b")]"
                + b"/ID (node"
                + second
                + b")(node1)"
            )

        one = reproducible(pdf(b"00000096", b"00000146", b"0101010"), "2026-12-30")
        two = reproducible(pdf(b"00000011", b"00000200", b"1232323"), "2026-12-30")
        self.assertEqual(one, two)
        self.assertEqual(
            one,
            b"/CreationDate (D:20261230000000+00'00')/ModDate (D:20261230000000+00'00')"
            b"/ID (node00000001)/Headers [(node00000001)]/ID (node00000002)(node1)",
        )
        with self.assertRaises(ValueError):
            reproducible(b"no dates", "2026-12-30")


if __name__ == "__main__":
    unittest.main()
