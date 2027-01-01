"""Printable fiscal rehearsals read back from the PDF that Chrome would print (B-BR-FIS-180 to 185)."""
import re
import subprocess
import tempfile
from pathlib import Path

from playwright.sync_api import expect

MARK = "SEM VALOR FISCAL"
ASSETS = Path(__file__).resolve().parents[1] / "dist/assets"
# Bytes of the Go serializer with 3 and 20 items (B-BR-FIS-274).
SAMPLES = Path(__file__).resolve().parents[2] / "contracts/testdata/enterprise/fiscal"
A4, ROLL80, ROLL58 = (210, 297), (80, 297), (58, 297)
# Labels of the workspace around the preview. None may reach the paper.
PANEL_ONLY = ("SHA-256", "Imprimir representação", "Fechar", "Rascunho", "Empresas", "Estoque", "Gerar prévia", "<infNFe", "<infDPS")
ADDRESS = re.compile(r"https?:|(?<!w)www\.\w|example|invalid|gov\.br|localhost|/empresas|\|3\|2", re.I)

FITS = """root => [...root.querySelectorAll('.fiscal-sheet')].every(sheet => {
  const box = sheet.getBoundingClientRect(), marks = sheet.querySelectorAll(':scope > .sheet-mark');
  const inside = el => { const r = el.getBoundingClientRect(); return r.left >= box.left - .5 && r.right <= box.right + .5 && r.bottom <= box.bottom + .5; };
  const across = getComputedStyle(sheet,'::before').content;
  return marks.length === 2 && (sheet.className.includes('sheet-roll') || across.includes('SEM VALOR FISCAL')) && [...marks].every(m => inside(m) && m.textContent.includes('SEM VALOR FISCAL') && getComputedStyle(m).display !== 'none') &&
    [...sheet.querySelectorAll('.sheet-part, dl > div, dd, dt, p, td, th')].every(el => inside(el) && el.scrollWidth <= el.clientWidth + 1);
})"""


def paper(page, size, count, wanted=(), absent=()):
    """Print with backgrounds off, as a browser does by default, and read each page on its own."""
    page.emulate_media(media="print")
    root = page.locator("#fiscal-print-root")
    expect(root).to_be_visible()
    assert page.evaluate("[...document.body.children].every(el => el.id === 'fiscal-print-root' || getComputedStyle(el).display === 'none')")
    assert root.evaluate(FITS), "content must stay inside its marked page"
    page.emulate_media(media="null")
    expect(root).to_be_hidden()
    with tempfile.TemporaryDirectory() as folder:
        file = Path(folder) / "paper.pdf"
        page.pdf(path=file, prefer_css_page_size=True, print_background=False)

        def tool(*command):
            return subprocess.run(command, capture_output=True, text=True, timeout=30, check=True).stdout

        info = tool("pdfinfo", "-f", "1", "-l", "999", str(file))
        assert int(re.search(r"^Pages:\s+(\d+)", info, re.M).group(1)) == count
        assert "/" not in re.search(r"^Title:(.*)$", info, re.M).group(1)
        sizes = re.findall(r"size:\s+([\d.]+) x ([\d.]+) pts", info)
        assert len(sizes) == count
        for measured in sizes:
            assert all(abs(float(points) / 72 * 25.4 - expected) < 1 for points, expected in zip(measured, size))
        # No raster or vector picture and no clickable address, only text and rules.
        assert len(tool("pdfimages", "-list", str(file)).splitlines()) == 2
        assert b"/URI" not in file.read_bytes()
        pages = [" ".join(tool("pdftotext", "-raw", "-f", str(n), "-l", str(n), str(file), "-").split()) for n in range(1, count + 1)]
    for number, text in enumerate(pages, 1):
        assert text.count("PRÉVIA SEM EMISSÃO · " + MARK) == 2, "each page needs both marks"
        assert f"Página {number} de {count}" in text and not ADDRESS.search(text)
        assert not any(value in text for value in (*PANEL_ONLY, *absent))
    whole = "".join("".join(pages).split())
    for value in wanted:
        assert "".join(value.split()) in whole, "missing printed field"
    return pages


def on_screen(page, prefix, screenshots=None, name=""):
    body = page.locator(prefix + "-print-body")
    assert body.locator("a,img,svg,canvas,iframe,object,video,script").count() == 0
    assert body.evaluate("el => [...el.querySelectorAll('*')].every(x => !getComputedStyle(x).backgroundImage.includes('url'))")
    sheets = body.locator("article")
    for index in range(sheets.count()):
        assert MARK in sheets.nth(index).inner_text() and sheets.nth(index).get_attribute("aria-label")
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        assert body.evaluate("""el => [...el.querySelectorAll('dt,dd,p,h6')].every(x => x.closest('.sheet-scroll') ||
            x.scrollWidth <= x.clientWidth + 1 && parseFloat(getComputedStyle(x).fontSize) >= 12.9)""")
        assert body.evaluate("el => [...el.querySelectorAll('th')].every(x => x.scrollWidth <= x.clientWidth)"), "headers keep whole words"
        if screenshots:
            sheet = sheets.first
            top = page.locator(".portal-bar").bounding_box()["height"] if page.locator(".portal-bar").is_visible() else 0
            page.set_viewport_size({"width": width, "height": int(sheet.bounding_box()["height"] + top + 80)})
            sheet.evaluate("(el, top) => scrollBy(0, el.getBoundingClientRect().top - top - 16)", top)
            sheet.screenshot(path=screenshots / f"empresas-fiscal-{name}-{width}.png")


def open_by_keyboard(page, prefix):
    trigger = page.locator(prefix + "-print-open")
    expect(trigger).to_have_attribute("aria-expanded", "false")
    trigger.focus()
    page.keyboard.press("Enter")
    expect(trigger).to_have_attribute("aria-expanded", "true")
    expect(page.locator(prefix + "-print-title")).to_be_focused()
    expect(page.locator(prefix + "-print-status")).to_have_attribute("role", "status")


def closed(page, prefix):
    expect(page.locator("#fiscal-print-root")).to_have_count(0)
    assert page.locator(prefix + "-print-sheets").evaluate("el => el.childElementCount") == 0
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0


def representation(page, prefix, variants, absent, screenshots=None):
    """Open one verified preview from the panel. `variants` maps the paper width to its checks."""
    closed(page, prefix)
    before = page.evaluate("location.href + history.length + document.title")
    page.evaluate("() => { window.printed = 0; window.print = () => { window.printed++; }; }")
    requests, messages = [], []
    page.on("request", lambda sent: requests.append(sent))
    page.on("console", lambda message: messages.append(message))
    open_by_keyboard(page, prefix)
    for width, (size, name, wanted) in variants.items():
        choice = page.locator(prefix + "-print-width")
        if width:
            choice.select_option(width)
        else:
            expect(choice).to_be_hidden()
        expect(page.locator(prefix + "-print-status")).to_contain_text("1 página")
        on_screen(page, prefix, screenshots, name)
        paper(page, size, 1, wanted, absent)
        page.locator(prefix + "-print-run").click()
    assert page.evaluate("window.printed") == len(variants)
    assert not requests and not messages
    assert page.evaluate("location.href + history.length + document.title") == before
    page.locator(prefix + "-print-close").click()
    expect(page.locator(prefix + "-print-open")).to_be_focused()
    closed(page, prefix)
    # Leave it open, so the caller proves that an edit discards it.
    open_by_keyboard(page, prefix)
    expect(page.locator("#fiscal-print-root")).to_have_count(1)


MOUNT = """async ([base, ui, panel, xml]) => {
  const {controls} = await import(base + ui), {mountFiscalPrint} = await import(base + panel);
  document.getElementById('sheet-test')?.remove();
  const host = document.createElement('div');
  host.id = 'sheet-test';
  document.getElementById('fiscal-panel').after(host);
  const built = controls(document, 'sheet', host);
  built.panel.hidden = false;
  mountFiscalPrint(built, built.panel, 'goods')(xml);
}"""


def many_pages(page, origin, goods, retail, service, screenshots=None):
    """The beta sale has one item. Repeat it with the widest fields inside the real module, in this local test only."""
    def module(name):
        (file,) = ASSETS.glob(name + ".*.js")
        return file.name

    def repeated(xml, count):
        start, end = xml.index("<det "), xml.index("</det>") + len("</det>")
        rows = []
        for n in range(1, count + 1):
            row = re.sub(r"<cProd>[^<]*", f"<cProd>X{n:04}X{'W' * 34}", xml[start:end])
            row = re.sub(r"<xProd>[^<]*", "<xProd>" + "W" * 120, row)
            rows.append(re.sub(r"<(vUnCom|vUnTrib)>[^<]*", r"<\1>99999999999.1234567891", row))
        # The page refuses items that do not add up to the totals.
        cents = count * int(re.search(r"<vProd>(\d+)\.(\d\d)<", xml).expand(r"\1\2"))
        rest = re.sub(r"<(vProd|vNF|vPag)>[^<]*", rf"<\g<1>>{cents // 100}.{cents % 100:02}", xml[end:])
        return xml[:start] + "".join(rows) + rest

    def named(xml):
        # The longest names and addresses the two declarations accept.
        xml = re.sub(r"(<emit>.*?<xNome>)[^<]*", lambda m: m.group(1) + "W" * 60, xml)
        return re.sub(r"<(xLgr|nro|xBairro)>[^<]*", r"<\1>" + "W" * 60, xml)

    wide = service.replace(re.search(r"<xDescServ>([^<]*)", service).group(1), "W" * 2000)
    wide = re.sub(r"(<toma>.*?<xNome>)[^<]*", lambda m: m.group(1) + "W" * 300, wide)
    wide = re.sub(r"<xLgr>[^<]*", "<xLgr>" + "W" * 255, wide)
    def sample(name):
        return (SAMPLES / f"goods-document-{name}.xml").read_text(encoding="utf-8")

    before = page.url
    for name, width, size, count, wanted in (
            ("55-3", None, A4, 1, ("0 - Remetente (CIF)", "192,21", "Cadeira 'B' \"sintética\"")),
            ("65-3", "80", ROLL80, 1, ("Desconto R$", "Valor a pagar R$", "184,44", "Cartão de crédito", "Pix")),
            ("65-3", "58", ROLL58, 1, ("Desconto R$", "Valor a pagar R$", "184,44", "Cartão de débito", "Pix")),
            ("55-20", None, A4, 2, ()), ("65-20", "80", ROLL80, 3, ("Valor a pagar R$",)), ("65-20", "58", ROLL58, 4, ("Valor a pagar R$",))):
        page.evaluate(MOUNT, [origin + "/empresas/assets/", module("privatepanel"), module("fiscalprintpanel"), sample(name)])
        page.locator("#sheet-goods-print-open").click()
        if width:
            page.locator("#sheet-goods-print-width").select_option(width)
        assert page.locator("#sheet-goods-print-sheets article").count() == count, f"pages of {name}"
        pages = paper(page, size, count, wanted, ("ZZADQUIRENTE", "SIMULADO"))
        if name.endswith("-20"):
            assert [int(n) for text in pages for n in re.findall(r"X(\d{4})X", "".join(text.split()))] == list(range(1, 21))
        on_screen(page, "#sheet-goods", screenshots, f"itens-{name}-{width or 'a4'}")
        page.locator("#sheet-goods-print-close").click()
    for xml, width, size, least in ((named(repeated(goods, 45)), None, A4, 3), (named(repeated(retail, 40)), "80", ROLL80, 3),
                                    (named(repeated(retail, 40)), "58", ROLL58, 4), (named(retail), "58", ROLL58, 1), (wide, None, A4, 1)):
        page.evaluate(MOUNT, [origin + "/empresas/assets/", module("privatepanel"), module("fiscalprintpanel"), xml])
        page.locator("#sheet-goods-print-open").click()
        if width:
            page.locator("#sheet-goods-print-width").select_option(width)
        count = page.locator("#sheet-goods-print-sheets article").count()
        assert count >= least if least > 1 else count == 1
        pages = paper(page, size, count)
        items = [int(n) for text in pages for n in re.findall(r"X(\d{4})X", "".join(text.split()))]
        if xml.count("<det ") > 1:
            assert items == list(range(1, xml.count("<det ") + 1)), "every item once and in order"
        on_screen(page, "#sheet-goods", screenshots, f"muitas-{width or ('a4' if least > 1 else 'danfse')}")
        page.locator("#sheet-goods-print-close").click()
    # A real, signed or unknown document opens no page and says so without its data.
    for bad in (goods.replace("<tpAmb>2", "<tpAmb>1"), goods.replace("</NFe>", "<Signature>x</Signature></NFe>"), "texto"):
        page.evaluate(MOUNT, [origin + "/empresas/assets/", module("privatepanel"), module("fiscalprintpanel"), bad])
        page.locator("#sheet-goods-print-open").click()
        expect(page.locator("#sheet-goods-print-status")).to_contain_text("Nenhuma página foi criada")
        expect(page.locator("#sheet-goods-print-run")).to_be_hidden()
        closed(page, "#sheet-goods")
    page.evaluate("document.getElementById('sheet-test').remove()")
    assert page.url == before
    print("PASS: many pages, whole items in order, mark on every page, refused XML opens nothing", flush=True)
