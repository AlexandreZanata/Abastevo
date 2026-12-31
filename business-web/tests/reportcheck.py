#!/usr/bin/env python3
"""Company PDF download and offline page comparison in a clean browser."""
import base64
import hashlib
import json
import threading
import zlib
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, ORG, Dist, session
from exports import BASE, EXPIRES, GRANT, REPORT, SUMMARY, Reports, encode


class PublicPages(Dist):
    def do_GET(self):
        if self.path in ("/empresas/verificar/", "/empresas/ajuda/"):
            self.path = self.path.removeprefix("/empresas") + "index.html"
            return super(Dist, self).do_GET()
        super().do_GET()


def sha(data):
    return hashlib.sha256(data).hexdigest()


def vectors(directory):
    if directory:
        source = json.loads((directory / "pdf-vectors.json").read_text())
        for name, proof in source.items():
            assert name in (SUMMARY, "rpt.trip_logbook.pdf", "rpt.fueling_statement.pdf")
            data = (directory / name).read_bytes()
            assert sha(data) == proof["sha256"] and len(data) == proof["bytes"]
            yield name, data, proof["pages"]
        return
    serial = "01ab" * 8
    text, rgb = b"Frota", bytes([110]) * (1190 * 1684 * 3)
    def stream(kind, page, raw):
        return f"\n%ABASTEVO-{kind} {page} {len(raw)}\nstream\n".encode() + raw + b"\nendstream\n"
    data = f"%PDF-1.4\n%ABASTEVO-REPORT 1 {serial} 2\n".encode()
    rows = []
    for page in (1, 2):
        data += stream("TEXT", page, text) + stream("IMAGE", page, zlib.compress(rgb))
        rows.append(dict(serial=serial, page=page, pages=2, issued_at="2026-12-20T17:25:06Z",
                         text_sha256=sha(text), image_sha256=sha(rgb)))
    yield SUMMARY, data + b"%%EOF\n", rows


class Issuer(Reports):
    def __init__(self, data, serial):
        super().__init__()
        self.permissions.extend(["trip.trip.read", "fuel.fueling.read"])
        self.data, self.serial = data, serial

    def answer(self, path, body, csrf):
        if path.startswith(BASE + "reports/exports/"):
            assert csrf
            if path.endswith("/request"):
                assert body["schema_version"] == 1 and body["kind"] == SUMMARY
                params = dict(period_start="2026-11-01", period_end="2026-11-30")
                assert body["parameters"] == params
                binding = encode(["orgexport.parameters.v1", ORG, SUMMARY, encode(params)]).encode()
                self.job.update(kind=SUMMARY, parameters=params, parameters_digest=sha(binding))
                return 202, dict(export=self.job, replayed=False)
            if path.endswith(f"/{REPORT}/read"):
                self.file.update(media_type="application/pdf", sha256=sha(self.data), byte_count=len(self.data))
                self.job.update(**self.file, state="READY", attempts=1, ready_at=AT, expires_at=EXPIRES,
                                report_serial=self.serial)
                return 200, self.job
            if path.endswith(f"/{REPORT}/content"):
                assert body == dict(capability=GRANT)
                return 200, dict(**self.file, content_base64=base64.b64encode(self.data).decode())
        return super().answer(path, body, csrf)


def issue(browser, origin, data, serial, capture):
    errors = []
    ctx, page = session(browser, origin, Issuer(data, serial), errors, section="exports")
    q = page.locator
    expect(q(".report-options button")).to_have_count(3)
    summary = q(f'.report-options button[value="{SUMMARY}"]')
    capture(page, "exports", summary)
    statement = q('.report-options button[value="rpt.fueling_statement.pdf"]')
    expect(statement).to_contain_text("dia de referência")
    statement.click()
    expect(q("#exports-help")).to_contain_text("dia de referência")
    expect(q("#exports-help")).not_to_contain_text("no horário da empresa")
    expect(q("#exports-period_start")).to_be_visible()
    expect(q("#exports-period_end")).to_be_visible()
    q("#exports-period_start").fill("2026-11-01")
    q("#exports-period_end").fill("2026-11-30")
    capture(page, "fueling-period", "#exports-help")
    summary.click()
    q("#exports-period_start").fill("2026-11-01")
    q("#exports-period_end").fill("2026-11-30")
    capture(page, "issue", "#exports-request")
    q("#exports-request").click()
    expect(q("#exports-detail")).to_contain_text("Na fila")
    q("#exports-refresh").click()
    expect(q("#exports-detail")).to_contain_text(serial)
    capture(page, "download", "#exports-download")
    with page.expect_download() as saved:
        q("#exports-download").click()
    assert saved.value.suggested_filename.endswith("resumo.pdf")
    assert Path(saved.value.path()).read_bytes() == data
    assert GRANT not in page.content()
    capture(page, "verify-link", "#exports-verify")
    q("#schedules-load").click()
    q("#schedules-kind").select_option(SUMMARY)
    q("#schedules-cadence").select_option("MONTHLY")
    q("#schedules-panel").get_by_label("Você").check()
    capture(page, "schedule", "#schedules-save")
    assert not errors, errors
    ctx.close()


def verify(browser, origin, data, rows, capture):
    page = browser.new_page(viewport={"width":1360, "height":900}, locale="pt-BR")
    serial = rows[0]["serial"]
    requests, errors = [], []
    page.context.add_cookies([{"name":"fixture", "value":"private", "url":origin}])
    page.on("pageerror", lambda err: errors.append(str(err)))

    def proof(route):
        r = route.request
        body = r.post_data_json
        assert r.method == "POST" and r.url == origin+"/v1/reports/verify"
        assert not ({"cookie","referer","authorization"} & r.all_headers().keys())
        assert len(r.post_data_buffer) < 256 and set(body) <= {"serial", "page", "sha256"}
        requests.append(body)
        headers = {"Cache-Control":"no-store"}
        if body["serial"] != serial or body["page"] > len(rows):
            return route.fulfill(status=404, json=dict(error=dict(code="NOT_FOUND")), headers=headers)
        status = "REGISTERED" if "sha256" not in body else "VERIFIED" if body["sha256"] == sha(data) else "MISMATCH"
        receipt = dict(rows[body["page"]-1], status=status)
        if status != "VERIFIED":
            del receipt["text_sha256"], receipt["image_sha256"]
        route.fulfill(json=receipt, headers=headers)

    page.route("**/v1/**", proof)
    page.goto(origin+"/empresas/verificar/#"+serial+"/1")
    q = page.locator
    state = q("#proof-state")
    expect(state).to_have_text("Emissão localizada")
    expect(q(".site-crumb")).to_have_text("Início / Abastevo Empresas / Verificar relatório", use_inner_text=True)
    fields = q("#proof-fields")
    expect(fields).to_contain_text(f"1 de {len(rows)}")
    expect(q("#proof-digests")).to_be_hidden()
    assert requests == [dict(serial=serial,page=1)]
    capture(page, "registered", "#document")
    def attach(raw):
        q("#document").set_input_files(dict(name="relatorio.pdf", mimeType="application/pdf", buffer=raw))
        expect(q("#proof-digests")).to_be_hidden()
    attach(data)
    for idx, row in enumerate(rows, 1):
        q("#page").fill(str(idx))
        q("#verify").click()
        expect(state).to_have_text("Arquivo íntegro")
        expect(q("#proof-fields")).to_contain_text("Pixels da página")
        expect(q("#proof-text")).to_have_text(row["text_sha256"])
        expect(q("#proof-image")).to_have_text(row["image_sha256"])
        expect(q("#proof-preview")).to_be_visible()
        assert q("canvas").evaluate("e => e.width === 1190 && e.height === 1684")
    capture(page, "verified", "#proof-state")
    q("#proof-preview summary").click()
    capture(page, "reference", "#proof-preview summary")
    # The skip link moves inside the page. It is not a QR Code and clears nothing.
    before = len(requests)
    q(".skip-link").press("Enter")
    page.wait_for_function("location.hash === '#conteudo'")
    page.wait_for_timeout(100)
    expect(state).to_have_text("Arquivo íntegro")
    expect(q("#serial")).to_have_value(serial)
    assert q("#document").evaluate("e => e.files.length") == 1 and len(requests) == before
    attach(data + b" ")
    q("#verify").click()
    expect(state).to_have_text("Arquivo diferente")
    expect(fields).to_contain_text("Arquivo completoDivergente")
    expect(fields).to_contain_text("Pixels da páginaNão comparado")
    expect(q("#proof-digests")).to_be_hidden()
    expect(q("#proof-preview")).to_be_hidden()
    capture(page, "mismatch", "#proof-state")
    for width in [320, 390, 768, 1440]:
        page.set_viewport_size({"width":width, "height":850})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), width
    q("#clear").click()
    assert "#" not in page.url and not q("#serial").input_value()
    page.goto(origin+"/empresas/verificar/#conteudo")
    page.reload()
    expect(state).to_have_text("Aguardando consulta")
    attach(data)
    q("#verify").click()
    expect(state).to_have_text("Arquivo íntegro")
    q("#serial").fill("0"*32)
    q("#verify").click()
    expect(q("#proof-note")).to_contain_text("Não localizamos")
    expect(q("#proof-fields")).to_be_empty()
    assert not errors, errors
    page.close()


def issue_volume(browser, origin, capture):
    from checkpanel import uid
    kind, part_id = "rpt.trip_logbook.pdf", uid(887)
    class Period(Reports):
        def answer(self, path, body, csrf):
            if path.endswith("exports/request"):
                params = body["parameters"]
                assert csrf and body["kind"] == kind
                if "volume" in params:
                    assert params == dict(index_id=REPORT, volume=10)
                    job_id = part_id
                else:
                    assert params == dict(period_start="2026-12-01", period_end="2026-12-31")
                    job_id = REPORT
                digest = sha(encode(["orgexport.parameters.v1", ORG, kind, encode(params)]).encode())
                job = dict(self.job, kind=kind, parameters=params, parameters_digest=digest, export_id=job_id)
                if job_id == REPORT:
                    self.index = job
                return 202, dict(export=job, replayed=False)
            if path.endswith(f"/{REPORT}/read"):
                return 200, dict(self.index, media_type="application/pdf", sha256="c"*64, byte_count=128,
                                 row_count=10, state="READY", attempts=1, ready_at=AT, expires_at=EXPIRES,
                                 report_serial="b"*32)
            return super().answer(path, body, csrf)
    api, errors = Period(), []
    api.permissions.append("trip.trip.read")
    ctx, page = session(browser, origin, api, errors, section="exports")
    q = page.locator
    q(f'.report-options button[value="{kind}"]').click()
    q("#exports-period_start").fill("2026-12-01")
    q("#exports-period_end").fill("2026-12-31")
    q("#exports-request").click()
    expect(q("#exports-detail")).to_contain_text("Na fila")
    q("#exports-refresh").click()
    q("#exports-volume").select_option("10")
    capture(page, "volume", "#exports-volume-issue")
    q("#exports-volume-issue").click()
    expect(q("#exports-detail")).to_contain_text(part_id)
    q("#exports-index").click()
    expect(q("#exports-volume")).to_be_visible()
    assert not errors, errors
    ctx.close()


def run(directory=None, capture=lambda *_: None):
    server = ThreadingHTTPServer(("127.0.0.1",0), partial(PublicPages, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    origin = f"http://127.0.0.1:{server.server_address[1]}"
    try:
        expect.set_options(timeout=15000)
        with sync_playwright() as pw:
            browser = pw.chromium.launch()
            issue_volume(browser, origin, capture)
            for name, data, rows in vectors(directory):
                if name == SUMMARY:
                    issue(browser, origin, data, rows[0]["serial"], capture)
                verify(browser, origin, data, rows, capture if name == SUMMARY else lambda *_: None)
                print("PASS: issued bytes, QR reference, each text and RGB proof, mismatch and privacy", name, len(rows))
            browser.close()
    finally:
        server.shutdown()
        server.server_close()


if __name__ == "__main__":
    run()
