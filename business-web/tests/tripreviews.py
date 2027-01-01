#!/usr/bin/env python3
"""Local-only company review flows with synthetic data, no device or live host."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import ACCOUNT, AT, DIST, MEMBER, ORG, PHOTO, STORED, VEHICLE, Dist, Synthetic, error, session, uid
from panels import open_section

SECOND = uid(90)
DRIVER = uid(91)
TRIP = uid(92)
FUEL = uid(93)
BASE = f"/v1/orgs/{ORG}/"
DATA = {"data_mode": "SYNTHETIC"}
KEPT = "Duas viagens no mesmo dia"
VOIDED = "Registrado no veículo errado"


def event(sequence, kind, state, reason="", **extra):
    return dict(sequence=sequence, kind=kind, state=state, reason=reason, recorded_at=AT, **extra)


class Reviews(Synthetic):
    """A second organization has no review permissions, even for the same account."""

    def __init__(self):
        super().__init__(["trip.trip.review", "fuel.fueling.review", "doc.document.view_content", "meter.reading.correct",
                          "fleet.asset.read", "idn.employee.read"])
        self.matches = []
        self.companies = [{"id": ORG, "membership_id": MEMBER, "name": "Transportes Exemplo"},
                          {"id": SECOND, "membership_id": uid(94), "name": "Entregas Modelo"}]
        self.trip = dict(trip_id=TRIP, asset_id=VEHICLE, driver_employee_id=DRIVER, reporting_day="2026-11-16",
                         review_state="SUBMITTED", revision=1, submitted_at=AT)
        self.fuel = dict(fueling_id=FUEL, asset_id=VEHICLE, product="DIESEL_S10", quantity="150000", unit="L",
                         paid_centavos="97350", reporting_day="2026-11-16", sequence=1, state="SUBMITTED")
        self.trip_history = [event(1, "SUBMIT", "SUBMITTED", actor_membership_id=uid(95), revision=1)]
        self.fuel_history = [event(1, "SUBMIT", "SUBMITTED", warning_notes={}, fuel_entered_tank=None)]
        self.similar = []
        self.operations = set()
        self.track = dict(summary=None, points=[], simplified_lines=[], gaps=[])

    def corrected(self, cancel=False):
        before = dict(quantity="150000", paid_centavos="97350", revision=1, fill="FULL")
        after = dict(quantity="148000", paid_centavos="96052", revision=2, fill="PARTIAL", receipt_document_id=STORED)
        self.fuel_history = [
            event(i, kind, state, reason, warning_notes={}, fuel_entered_tank=None, **(before if i < 4 else after))
            for i, (kind, state, reason) in enumerate([
                ("SUBMIT", "SUBMITTED", ""), ("OPEN", "IN_REVIEW", ""),
                ("RETURN", "RETURNED", "Confira a quantidade"), ("RESUBMIT", "SUBMITTED", "")
            ], 1)
        ]
        self.fuel.update(after, state="SUBMITTED", sequence=4)
        if cancel:
            self.fuel.update(state="CANCELLED", sequence=5, reading_needs_check=True)
            self.fuel_history.append(event(5, "CANCEL", "CANCELLED", "Outro veículo", warning_notes={},
                                           fuel_entered_tank=None, reading_needs_check=True, **after))

    def answer(self, path, body, csrf):
        if path == "/v1/org-access/contexts/list":
            return 200, dict(account_id=ACCOUNT, organizations=self.companies, next_after_org_id="")
        if path == "/v1/org-access/contexts/read":
            org = next(o for o in self.companies if o["id"] == body["organization_id"])
            return 200, dict(account_id=ACCOUNT, organization=org, permissions=self.permissions if org["id"] == ORG else [],
                             invitation_grants=[], invitation_validity_days=7)
        if not path.startswith(BASE):
            return super().answer(path, body, csrf)
        self.calls.append(path)
        tail = path[len(BASE):]
        if tail == "trips/review/list":
            return 200, dict(**DATA, items=[self.trip] if self.trip["review_state"] == "SUBMITTED" else [], next_cursor="")
        if tail == f"trips/{TRIP}/review/read":
            return 200, dict(**DATA, **self.trip, history=self.trip_history, operational_state="COMPLETED",
                             started_at="2026-11-16T07:00:00Z", finished_at=AT, closure=None, effective_revision=0,
                             effective_usage=None, amendments=[])
        if tail == f"trips/{TRIP}/track/replay":
            return 200, dict(**DATA, trip_id=TRIP, trip_state="FINISHED", raw_expired=False, trimmed_count=0,
                             logbook=[dict(kind="TRIP_STARTED", occurred_at="2026-11-16T07:00:00Z", summary="Viagem iniciada"),
                                      dict(kind="TRIP_PAUSE", occurred_at="2026-11-16T08:00:00Z", summary="Transição PAUSE"),
                                      dict(kind="NOTE", occurred_at="2026-11-16T08:30:00Z", summary="Aguardando descarga")], **self.track)
        if tail == f"fleet/assets/{VEHICLE}/read":
            return 200, dict(id=VEHICLE, name="Caminhão de teste", fleet_number="FR-001")
        if tail == f"employees/{DRIVER}/read":
            return 200, dict(id=DRIVER, display_name="Motorista de teste")
        if tail == "fuelings/review/list":
            visible = body.get("history") or self.fuel["state"] in ("SUBMITTED", "IN_REVIEW")
            return 200, dict(**DATA, items=[self.fuel] if visible else [], next_cursor="")
        if tail == f"fuelings/{FUEL}/review/read":
            return 200, dict(**self.fuel, history=self.fuel_history, warnings=["ARITHMETIC_MISMATCH"],
                             voidable=self.fuel["state"] == "APPROVED",
                             suspected_duplicate=any(not pair["decided"] for pair in self.similar), duplicates=self.similar, attachments=[dict(document_id=STORED, storage_state="STORED")],
                             **(dict(receipt_matches=self.matches) if self.matches else {}))
        if not tail.endswith(("/review/decide", "/review/keep-both", "/void")):
            return super().answer(path, body, csrf)
        if body["operation_id"] in self.operations:
            return error(409, "OPERATION_ID_REUSED")
        self.operations.add(body["operation_id"])
        if tail == f"trips/{TRIP}/review/decide":
            assert body["revision"] == 1 and body["decision"] == "RETURN" and body["reason"]
            self.trip_history.extend([event(2, "OPEN", "IN_REVIEW", actor_membership_id=MEMBER, revision=1),
                                      event(3, "RETURN", "RETURNED", body["reason"], actor_membership_id=MEMBER, revision=1)])
            self.trip["review_state"] = "RETURNED"
            return 200, dict(**DATA, trip_id=TRIP, revision=1, decision="RETURN", review_state="RETURNED",
                             reason=body["reason"], recorded_at=AT, replayed=False)
        if tail == f"fuelings/{FUEL}/review/keep-both":
            assert body == dict(schema_version=1, operation_id=body["operation_id"], revision=self.fuel["sequence"],
                                other_fueling_id=self.similar[0]["fueling_id"], other_revision=1, reason=KEPT)
            self.similar[0].update(decided=True, reason=KEPT)
            return 200, dict(state=self.fuel["state"], sequence=self.fuel["sequence"], replayed=False)
        if tail == f"fuelings/{FUEL}/void":
            assert self.fuel["state"] == "APPROVED"
            assert body == dict(schema_version=1, operation_id=body["operation_id"], revision=self.fuel["sequence"],
                                reason=VOIDED, fuel_entered_tank=False)
            self.fuel.update(state="VOIDED", sequence=self.fuel["sequence"] + 1)
            values = {key: self.fuel[key] for key in ("quantity", "paid_centavos", "revision", "fill", "receipt_document_id")}
            self.fuel_history.append(event(self.fuel["sequence"], "VOID", "VOIDED", VOIDED, warning_notes={},
                                           fuel_entered_tank=False, **values))
            return 200, dict(state="VOIDED", sequence=self.fuel["sequence"], replayed=False)
        if tail == f"fuelings/{FUEL}/review/decide":
            assert body["revision"] == self.fuel["sequence"]
            kind = body["decision"]
            if kind == "APPROVE":
                assert body["warning_notes"]["ARITHMETIC_MISMATCH"]
            state = {"OPEN": "IN_REVIEW", "APPROVE": "APPROVED"}[kind]
            self.fuel.update(state=state, sequence=self.fuel["sequence"] + 1)
            values = {key: self.fuel[key] for key in ("quantity", "paid_centavos", "revision", "fill", "receipt_document_id")}
            self.fuel_history.append(event(self.fuel["sequence"], kind, state, warning_notes=body.get("warning_notes", {}),
                                           fuel_entered_tank=None, **values))
            return 200, dict(state=state, sequence=self.fuel["sequence"], replayed=False)
        return error(404, "NOT_FOUND")


def viewport_checks(page, scope, screenshots):
    panel = page.locator(f"#{scope}-panel")
    assert not panel.evaluate("(panel) => [...panel.querySelectorAll('input, select')].some(e => !e.labels.length)")
    assert not panel.evaluate("(panel) => [...panel.querySelectorAll('button')].some(e => !e.textContent.trim())")
    for width, scheme in [(360, "light"), (768, "dark"), (1440, "light")]:
        page.set_viewport_size({"width": width, "height": 900})
        page.emulate_media(color_scheme=scheme)
        assert panel.evaluate("(panel) => panel.scrollWidth <= panel.clientWidth && panel.getBoundingClientRect().right <= innerWidth"), f"{scope} {width}"
        if screenshots:
            # The search field wraps onto a second row on narrow screens.
            bar = page.locator(".portal-bar")
            top = round(bar.bounding_box()["height"]) + 16
            page.set_viewport_size({"width": width, "height": panel.evaluate("p => p.offsetHeight") + top + 80})
            panel.evaluate("(p, top) => scrollBy(0, p.getBoundingClientRect().top - top)", top)
            box = panel.bounding_box()
            assert box["y"] >= bar.bounding_box()["height"]
            page.screenshot(path=screenshots / f"{scope}-{width}-{scheme}.png", clip={
                "x": box["x"] - 12, "y": box["y"] - 8, "width": box["width"] + 24, "height": box["height"] + 16,
            })
        panel.evaluate("""panel => {
            const all = [panel, ...panel.querySelectorAll('*')];
            const sizes = all.map(e => parseFloat(getComputedStyle(e).fontSize));
            all.forEach((e,i) => e.style.fontSize = sizes[i] * 2 + 'px');
        }""")
        assert panel.evaluate("p => p.scrollWidth <= p.clientWidth"), f"large text {scope} {width}"
        panel.evaluate("p => [p, ...p.querySelectorAll('*')].forEach(e => e.style.removeProperty('font-size'))")


def exercise(browser, origin, screenshots):
    errors = []
    api = Reviews()
    context, page = session(browser, origin, api, errors, section="trips")
    trips, fuels = page.locator("#trips-panel"), page.locator("#fuels-panel")
    expect(trips).to_be_visible()
    expect(fuels).to_be_hidden()
    assert not any("/review/" in path for path in api.calls)
    page.locator("#trips-load").focus()
    page.keyboard.press("Enter")
    page.locator("#trips-list button").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#trips-heading")).to_be_focused()
    expect(page.locator("#trips-fields")).to_contain_text("Caminhão de teste")
    expect(page.locator("#trips-fields")).to_contain_text("Motorista de teste")
    page.locator("#trips-action").select_option("RETURN")
    page.locator("#trips-decision button").click()
    expect(page.locator("#trips-reason")).to_be_focused()
    assert not api.operations
    correction = "Informe o motivo da parada"
    page.get_by_label("Motivo", exact=True).and_(page.locator("#trips-reason")).fill(correction)
    page.locator("#trips-reason").press("Enter")
    expect(page.locator("#trips-history")).to_contain_text(correction)
    expect(page.locator("#trips-decision")).to_be_hidden()
    expect(page.locator("#trips-fields")).to_contain_text("Devolvida para correção")
    viewport_checks(page, "trips", screenshots)
    track = page.locator("#trips-track")
    expect(track).to_be_hidden()
    assert not any(path.endswith("/track/replay") for path in api.calls)

    # A finished trip is opened from its own record, with or without positions.
    api.permissions.append("gps.track.read")
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(trips).to_be_hidden()
    page.locator("#organization-select").select_option(ORG)
    page.locator("#organization-open").click()
    open_section(page, "trips")
    page.locator("details:has(#trips-search) > summary").click()
    page.locator("#trips-code").fill(TRIP)
    page.locator("#trips-code").press("Enter")
    expect(page.locator("#trips-fields")).to_contain_text("Motorista de teste")
    expect(track).to_be_enabled()
    track.press("Enter")
    expect(page.locator("#ops-replay-title")).to_be_focused()
    expect(page.locator("#ops-replay-summary")).to_contain_text("Nenhuma posição disponível")
    expect(page.locator("#ops-replay-timeline")).to_be_hidden()
    for text in ["Viagem pausada", "Anotação · Aguardando descarga"]:
        expect(page.locator("#ops-replay-logbook")).to_contain_text(text)
    assert "PAUSE" not in page.locator("#ops-panel").inner_text()
    api.track = dict(summary=dict(quality="GOOD", distance_m=12500), simplified_lines=[], gaps=[],
                     points=[dict(collected_at=AT, received_at=AT, lat_e7=10000000 + i, lon_e7=10000000 + i, accuracy_m=8, speed_cm_s=900, coarse=False) for i in range(3)])
    open_section(page, "trips")
    track.click()
    expect(page.locator("#ops-replay-summary")).to_contain_text("3 ponto(s) carregado(s) · Distância pelas posições: 12,5 km")
    expect(page.locator("#ops-replay-timeline")).to_be_visible()
    # EMP-GPS-009: a very long trip comes with fewer points, and the panel says so.
    api.track["omitted_count"] = 36002
    open_section(page, "trips")
    track.click()
    expect(page.locator("#ops-replay-summary")).to_contain_text("Viagem longa: 3 de 36.005 posições exibidas.")
    viewport_checks(page, "ops", screenshots)
    open_section(page, "fuels")
    page.locator("#fuels-load").click()
    page.locator("#fuels-list button").click()
    expect(page.locator("#fuels-heading")).to_be_focused()
    expect(page.locator("#fuels-fields")).to_contain_text("973,50")
    expect(page.locator("#fuels-fields")).to_contain_text("150 L")
    assert not any("/content/" in path for path in api.calls)
    with page.expect_download() as download:
        page.get_by_role("button", name="Baixar comprovante 1").click()
    assert download.value.suggested_filename == "comprovante-1.jpg"
    assert Path(download.value.path()).read_bytes() == b"\xff\xd8\xff\xd9"
    # B-BR-EMP-843: the same receipt on another cost is a signal, and only a cost this member reviews can be opened.
    same = page.locator("#fuels-receipt-matches")
    expect(same).to_be_hidden()
    api.matches = [dict(kind="EXPENSE", cost_id=uid(97), reporting_day="2026-11-17", state="IN_REVIEW", paid_centavos="97350", same_document=False),
                   dict(kind="FUELING", cost_id=uid(96), reporting_day="", state="APPROVED", paid_centavos="97350", same_document=True)]
    page.locator("#fuels-reload").click()
    expect(same).to_contain_text("Despesa · 17/11/2026 · R$ 973,50 · Em análise · Arquivo idêntico enviado de novo")
    expect(same).to_contain_text("Abastecimento · Data contábil pendente · R$ 973,50 · Aprovado · Mesmo arquivo ligado aos dois")
    expect(same.get_by_role("button")).to_have_text(["Abrir abastecimento"])
    api.matches = []
    page.locator("#fuels-reload").click()
    expect(same).to_be_hidden()
    # B-BR-EMP-842: a file that is no picture says so, a picture is drawn, and both openings are audited.
    receipt, see = page.locator("#fuels-receipt"), page.locator("#fuels-attachments").get_by_role("button", name="Ver comprovante 1")
    expect(receipt).to_be_hidden()
    see.click()
    expect(page.locator("#fuels-receipt-title")).to_be_focused()
    expect(receipt).to_contain_text("Não foi possível mostrar esta imagem")
    expect(receipt.locator("canvas")).to_be_hidden()
    api.photo = PHOTO
    see.click()
    expect(receipt).to_contain_text("Confira a foto com os valores informados")
    expect(receipt.get_by_role("img", name="Foto do comprovante 1")).to_be_visible()
    red, green, blue = receipt.locator("canvas").evaluate("(c) => [...c.getContext('2d').getImageData(c.width / 2, c.height / 2, 1, 1).data].slice(0, 3)")
    assert red > 150 and green < 90 and blue < 90, (red, green, blue)
    # Both layers of the synthetic API note a call it passes on, so each of the three openings counts twice.
    assert sum(path.endswith("/content/access") for path in api.calls) == 6, api.calls
    enlarge = receipt.get_by_role("button", name="Ampliar")
    enlarge.click()
    expect(receipt.get_by_role("button", name="Ajustar à largura")).to_have_attribute("aria-pressed", "true")
    viewport_checks(page, "fuels", screenshots and screenshots / "receipt")
    receipt.get_by_role("button", name="Fechar comprovante").click()
    expect(receipt).to_be_hidden()
    expect(page.locator("#fuels-heading")).to_be_focused()
    assert receipt.locator("canvas").evaluate("(c) => c.width") == 0, "a closed receipt leaves the page"
    see.click()
    expect(receipt).to_be_visible()
    api.corrected()
    page.locator("#fuels-list button").click()
    expect(receipt).to_be_hidden()
    expect(page.locator("#fuels-heading")).to_contain_text("versão 2")
    expect(page.locator("#fuels-list li")).to_contain_text("960,52")
    expect(page.locator("#fuels-history")).to_contain_text("973,50")
    expect(page.locator("#fuels-history")).to_contain_text("Confira a quantidade")
    expect(page.locator("#fuels-history li").last).to_contain_text("148 L")
    expect(page.locator("#fuels-history li").last).to_contain_text("Comprovante 1")
    expect(page.locator("#fuels-fields")).to_contain_text("Parcial")
    expect(page.locator("#fuels-similar-section")).to_be_hidden()
    api.similar = [dict(fueling_id=uid(96), revision=1, state="APPROVED", occurred_at=AT, quantity="148000",
                        paid_centavos="96052", decided=False, reason="")]
    page.locator("#fuels-begin").click()
    similar = page.locator("#fuels-similar li")
    expect(similar).to_contain_text("960,52")
    expect(page.locator("#fuels-approve")).to_be_disabled()
    viewport_checks(page, "fuels", screenshots and screenshots / "similar")
    similar.get_by_role("button", name="Manter os dois").click()
    expect(similar.locator("input")).to_be_focused()
    similar.locator("input").fill(KEPT)
    similar.get_by_role("button", name="Manter os dois").click()
    expect(similar).to_contain_text("Os dois são válidos — " + KEPT)
    expect(similar.locator("form")).to_have_count(0)
    page.locator("#fuels-action").select_option("APPROVE")
    page.locator("#fuels-decision button").click()
    note = page.locator("#fuels-note-ARITHMETIC_MISMATCH")
    expect(note).to_be_focused()
    note.fill("Total conferido no comprovante")
    page.locator("#fuels-decision button").click()
    expect(page.locator("#fuels-fields")).to_contain_text("Aprovado")
    expect(page.locator("#fuels-history")).to_contain_text("Total conferido no comprovante")
    page.locator("#fuels-all").click()
    page.locator("#fuels-list button").click()
    expect(page.locator("#fuels-fields")).to_contain_text("Aprovado")
    expect(page.locator("#fuels-decision")).to_be_hidden()
    assert len(api.operations) == 4
    viewport_checks(page, "fuels", screenshots)
    void = page.locator("#fuels-void")
    expect(void).to_be_visible()
    void.get_by_role("button").click()
    expect(page.locator("#fuels-void-reason")).to_be_focused()
    page.locator("#fuels-void-reason").fill(VOIDED)
    page.locator("#fuels-void-tank").select_option("no")
    void.get_by_role("button").click()
    expect(page.locator("#fuels-fields")).to_contain_text("Anulado")
    expect(page.locator("#fuels-history li").last).to_contain_text("Anulação")
    expect(page.locator("#fuels-history li").last).to_contain_text(VOIDED)
    expect(void).to_be_hidden()
    expect(page.locator("#fuels-begin")).to_be_hidden()
    assert len(api.operations) == 5
    api.corrected(cancel=True)
    page.locator("#fuels-all").click()
    expect(page.locator("#fuels-list li")).to_contain_text("Cancelado")
    page.locator("#fuels-list button").click()
    expect(page.locator("#fuels-fields")).to_contain_text("Confira a leitura")
    expect(page.locator("#fuels-history")).to_contain_text("Outro veículo")
    expect(page.locator("#fuels-begin")).to_be_hidden()
    expect(page.locator("#fuels-decision")).to_be_hidden()
    assert not any(raw in page.content() for raw in ["cap-synthetic-PRIVATE", "/9j/2Q=="])
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(trips).to_be_hidden()
    expect(fuels).to_be_hidden()
    assert correction not in page.content() and "Total conferido no comprovante" not in page.content()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors
    context.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--dist", type=Path, default=DIST)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(args.dist)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch(headless=True)
            exercise(browser, f"http://127.0.0.1:{server.server_address[1]}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("Trip and fueling review browser check: PASS")


if __name__ == "__main__":
    main()
