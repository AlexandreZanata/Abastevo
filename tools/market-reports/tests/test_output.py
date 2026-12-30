"""Layout, keyboard, network and PDF checks on the generated files.

Builds the three examples once in a temporary directory. Set MARKET_REPORTS to
check an existing package instead. Needs the browser test requirements in
business-web/tests/requirements.txt and poppler-utils.
"""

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
EXAMPLES = ("norte-de-mt", "manaus-cuiaba", "cinco-ufs")
HARD = ("empate", "lacunas", "quedas", "vazio")
MM = 72 / 25.4

# Text outside a scrolling region must stay inside the viewport, no cell text
# may leave its cell and no number may continue on a second line.
OVERFLOW = """() => {
  const width = document.documentElement.clientWidth, bad = [];
  if (document.documentElement.scrollWidth > width) bad.push(['page', document.documentElement.scrollWidth]);
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let node; (node = walk.nextNode());) {
    if (!node.data.trim() || node.parentElement.closest('.skip, svg title')) continue;
    const range = document.createRange(); range.selectNodeContents(node);
    const lines = new Set([...range.getClientRects()].map((box) => Math.round(box.top)));
    if (/^[\\s+−<\\d.,%]+$/.test(node.data) && lines.size > 1) bad.push(['broken number', node.data.trim()]);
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
    PACKAGE = Path(os.getenv("MARKET_REPORTS") or work / "package").resolve()
    if not PACKAGE.exists():
        run("node", TOOL / "demo.mjs", "--output", PACKAGE)
    PLAYWRIGHT = sync_playwright().start()
    unittest.addModuleCleanup(PLAYWRIGHT.stop)
    BROWSER = PLAYWRIGHT.chromium.launch(
        executable_path=os.getenv("CHROME_BIN") or shutil.which("google-chrome")
    )
    unittest.addModuleCleanup(BROWSER.close)


def previews():
    yield from ((n, PACKAGE / n / "relatorio.html") for n in EXAMPLES)
    yield from ((n, HARD_CASES / f"{n}.html") for n in HARD)
    yield "index", PACKAGE / "index.html"


def printed():
    yield from ((n, PACKAGE / n / "relatorio.pdf") for n in EXAMPLES)
    yield from ((n, HARD_CASES / f"{n}.pdf") for n in HARD)


class Preview(unittest.TestCase):
    def open(self, file, width):
        context = BROWSER.new_context(viewport={"width": width, "height": 900})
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
        # A zoom of 200% halves the CSS viewport: 1440 becomes 720, 768 becomes 384.
        for name, file in previews():
            page = self.open(file, 1440)
            for width in (1440, 768, 720, 384, 360, 320):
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
          document.querySelector('#tipos tbody td').style.cssText = 'max-width:1ch;white-space:nowrap';
          document.querySelector('#tipos table').style.cssText = 'table-layout:fixed;width:10rem;min-width:0';
        }""")
        self.assertEqual(page.evaluate(OVERFLOW)[0][0], "cell")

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
                  loose: [...document.querySelectorAll('th')].filter((t) => !t.scope).length,
                  images: [...document.querySelectorAll('svg')].filter((s) => s.getAttribute('role') !== 'img' || !s.getAttribute('aria-label')).length,
                  ids: document.querySelectorAll('[id]').length - new Set([...document.querySelectorAll('[id]')].map((e) => e.id)).size,
                })"""
            ),
            {"lang": "pt-BR", "h1": 1, "bare": 0, "loose": 0, "images": 0, "ids": 0},
        )


class Printed(unittest.TestCase):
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
                    # The running header and footer alone have fewer words.
                    self.assertGreater(len(words), 60, f"page {i} is almost empty")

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


if __name__ == "__main__":
    unittest.main()
