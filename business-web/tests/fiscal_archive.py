"""Check the stored Fiscal documents, their holds and the closed switch on synthetic loopback data."""
import argparse
import hashlib
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from checkpanel import CSRF, DIST, Dist, session, uid
from fiscal import Ledger
from playwright.sync_api import expect, sync_playwright
from tripreviews import BASE, SECOND, viewport_checks

PATH = BASE + "fiscal/archive/"
XML = '<nfeProc versao="4.00"><xProd>Peça de teste</xProd></nfeProc>'
SHA = hashlib.sha256(XML.encode()).hexdigest()


class Archive(Ledger):
    def __init__(self):
        super().__init__()
        self.permissions = ["fiscal.ledger.manage", "fiscal.document.read", "fiscal.document.approve"]
        self.revision, self.asked = 0, []

    def answer(self, path, body, csrf):
        if not path.startswith(PATH):
            return super().answer(path, body, csrf)
        assert self.features and csrf == CSRF
        self.asked.append(path.removeprefix(PATH))
        if path == PATH + "list":
            assert body["month"] in ("2026-11", "2026-12") and not body.get("cursor")
            items = [{"document_id": uid(901), "model": "55", "series": 1, "number": 7, "starts_on": "2026-12-22", "sha256": SHA,
                      "bytes": len(XML.encode()), "hold_revision": self.revision, "retention_state": "HELD" if self.revision % 2 else "NO_TERM"},
                     {"document_id": uid(902), "model": "NFSE", "series": 70000, "number": 100000000000007, "starts_on": "2026-12-23", "sha256": SHA,
                      "bytes": 1 << 20, "hold_revision": 0, "retention_state": "NO_TERM"}]
            return 200, {"month": body["month"], "retention_months": 0, "items": items if body["month"] == "2026-12" else [], "more": False, "next_cursor": ""}
        if path == PATH + "open":
            assert body == {"document_id": uid(901)}
            return 200, {"document_id": uid(901), "file_name": f"55-001-000000007-{uid(901)}.xml", "sha256": SHA, "xml": XML}
        assert path == PATH + "hold" and body == {
            "schema_version": 1, "operation_id": body["operation_id"], "document_id": uid(901), "reason": "TAX_AUDIT",
            "action": "RELEASE" if self.revision % 2 else "PLACE", "expected_hold_revision": self.revision}
        self.revision += 1
        return 200, {"operation_id": body["operation_id"], "replayed": False}


class RepeatedNumbers(Archive):
    """Two issuers used the same series and number, possibly on separate pages."""

    def answer(self, path, body, csrf):
        if path != PATH + "list":
            return super().answer(path, body, csrf)
        assert not body.get("cursor") or body["cursor"] == "next"
        status, reply = super().answer(path, {"month": "2026-12"}, csrf)
        first = reply["items"][0]
        other = dict(first, document_id=uid(100000901), sha256="e" * 64, retention_state="NO_TERM", hold_revision=0)
        if not self.paged:
            reply["items"] = [first, other]
        elif body.get("cursor"):
            reply["items"] = [other]
        else:
            reply.update(more=True, next_cursor="next", items=[first] + [
                dict(first, document_id=uid(910 + i), number=100 + i) for i in range(49)])
        return status, reply


def repeated_numbers(browser, origin, screenshots, paged):
    api, errors = RepeatedNumbers(), []
    api.paged = paged
    context, page = session(browser, origin, api, errors, section="fiscalarchive", locale="pt-BR", timezone_id="America/Cuiaba")
    page.locator("#fiscalarchive-month").fill("2026-12")
    page.locator("#fiscalarchive-load").click()
    rows = page.locator("#fiscalarchive-list > li")
    expect(rows).to_have_count(50 if paged else 2)
    assert uid(901) in rows.first.inner_text()
    if paged:
        page.locator("#fiscalarchive-next").click()
        expect(rows).to_have_count(51)
    for row, doc in [(rows.first, uid(901)), (rows.last, uid(100000901))]:
        assert doc in row.inner_text()
        for action in ("Baixar XML", "Reter documento"):
            assert doc in row.get_by_role("button", name=action).get_attribute("aria-label")
    if not paged:
        for width in (390, 1440):
            page.set_viewport_size({"width": width, "height": 900})
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
            if screenshots:
                page.locator("#fiscalarchive-list").evaluate("e => e.scrollIntoView({block:'center'})")
                page.screenshot(path=screenshots / f"empresas-fiscal-emissores-{width}.png")
    page.locator("#fiscalarchive-reason").select_option("TAX_AUDIT")
    with page.expect_event("dialog") as prompt:
        rows.first.get_by_role("button", name="Reter documento").click()
    assert uid(901) in prompt.value.message and uid(100000901) not in prompt.value.message
    expect(rows.first).to_contain_text("Retido")
    assert api.revision == 1 and not errors
    context.close()


def capture(page, path, name):
    if not path:
        return
    path.mkdir(parents=True, exist_ok=True)
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        page.screenshot(path=path / f"empresas-{name}-{width}.png", full_page=True)


def exercise(browser, origin, screenshots):
    errors, api = [], Archive()
    context, page = session(browser, origin, api, errors, section="fiscalarchive", locale="pt-BR", timezone_id="America/Cuiaba")

    def field(key):
        return page.locator("#fiscalarchive-" + key)

    expect(field("title")).to_have_text("Notas guardadas")
    assert api.asked == [], "Nothing is asked before a month is chosen"
    field("month").fill("2026-11")
    field("load").click()
    expect(field("status")).to_have_text("Nenhum documento guardado neste mês.")
    field("month").fill("2026-12")
    expect(field("list")).to_be_hidden()
    field("load").click()
    rows = field("list").locator("> li")
    expect(rows).to_have_count(2)
    expect(rows.first).to_contain_text("NF-e · série 1 · número 7")
    expect(rows.first).to_contain_text("Recibo em 22/12/2026")
    expect(field("term")).to_contain_text("ainda não foi definido")
    viewport_checks(page, "fiscalarchive", None)
    with page.expect_download() as download:
        rows.first.get_by_role("button", name="Baixar XML").click()
    assert download.value.suggested_filename == f"55-001-000000007-{uid(901)}.xml"
    assert Path(download.value.path()).read_bytes() == XML.encode()
    expect(field("status")).to_contain_text("sem valor fiscal")

    hold = rows.first.get_by_role("button", name="Reter")
    hold.click()
    assert api.revision == 0, "A hold without a reason"
    field("reason").select_option("TAX_AUDIT")
    with page.expect_event("dialog") as prompt:
        hold.click()
    assert "Fiscalização" in prompt.value.message and "número 7" in prompt.value.message
    expect(rows.first).to_contain_text("Retido")
    expect(rows.last).to_contain_text("Sem prazo definido")
    capture(page, screenshots, "notas-guardadas")
    field("reason").select_option("TAX_AUDIT")
    with page.expect_event("dialog") as release:
        rows.first.get_by_role("button", name="Liberar").click()
    assert uid(901) in release.value.message
    expect(rows.first).to_contain_text("Sem prazo definido")
    assert api.revision == 2

    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(field("month")).to_have_value("")
    expect(field("list").locator("li")).to_have_count(0)
    assert not errors
    context.close()

    # B-BR-FIS-190: a server without Fiscal shows no entry and gets no request.
    api = Archive()
    api.features = []
    context, page = session(browser, origin, api, errors, locale="pt-BR", timezone_id="America/Cuiaba")
    expect(page.locator('#workspace-nav a[href="#exports"], #workspace-nav a').first).to_be_attached()
    expect(page.locator('#workspace-nav a[href="#fiscalarchive"]')).to_be_hidden()
    expect(page.locator("#fiscalarchive-panel")).to_be_hidden()
    assert not errors and not api.asked
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--chrome", action="store_true")
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel="chrome" if args.chrome else None, args=[
                "--disable-background-networking", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
            origin = f"http://127.0.0.1:{server.server_port}"
            exercise(browser, origin, args.screenshots)
            for paged in (False, True):
                repeated_numbers(browser, origin, args.screenshots, paged)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: month, exact download, reviewed hold and release, company switch and closed switch")


if __name__ == "__main__":
    main()
