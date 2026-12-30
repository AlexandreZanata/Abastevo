#!/usr/bin/env python3
"""Local-only browser checks of approved integrations and private card imports."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, Dist, session, uid
from tripreviews import BASE, SECOND, Reviews, viewport_checks

ROOT = BASE + "integrations/connections/"
CONNECTION = uid(912)
SOURCE = uid(913)
TOKEN = "bound_preview-1"
HEADER = "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n"
CSV = HEADER + f"{uid(914)},,{AT},BRL,36500\n{uid(915)},{uid(916)},{AT},BRL,2300\n"
ROWS = [dict(row=1, paid_centavos=36500, status="REVIEW_REQUIRED"), dict(row=2, paid_centavos=2300, status="LINKED")]


class Cards(Reviews):
    def __init__(self, manager=True):
        super().__init__()
        self.permissions = ["import.batch.run", "fuel.fueling.review"]
        if manager:
            self.permissions.append("integ.connection.manage")
        self.operation = None
        self.attempts = 0

    def answer(self, path, body, csrf):
        if not path.startswith(ROOT):
            return super().answer(path, body, csrf)
        assert csrf
        self.calls.append(path)
        route = path[len(ROOT):]
        if route == "list":
            return 200, dict(next_cursor="", connections=[
                dict(id=CONNECTION, provider="synthetic-card", kind="FUEL_CARD_STATEMENT", label="Abastecimento da frota",
                     state="ACTIVE", approval_current=True, revision=2, changed_at=AT),
                dict(id=uid(917), provider="synthetic-telemetry", kind="TELEMATICS", label="Telemetria",
                     state="DEGRADED", approval_current=False, revision=4, changed_at=AT)])
        assert body["csv"] == CSV and body["schema_version"] == 1 and body["source_account_id"] == SOURCE
        if route == CONNECTION + "/fuel-card/preview":
            assert "preview_token" not in body
            self.operation = body["operation_id"]
            return 200, dict(rows=ROWS, replayed=False, preview_token=TOKEN)
        assert route == CONNECTION + "/fuel-card/confirm"
        self.attempts += 1
        assert body["operation_id"] == self.operation and body["preview_token"] == TOKEN
        if self.attempts == 1:
            return 503, dict(error=dict(code="UNAVAILABLE"))
        return 200, dict(rows=ROWS, replayed=True)


def upload(page, content):
    page.locator("#connections-source").fill(SOURCE)
    page.locator("#connections-file").set_input_files({"name": "synthetic.csv", "mimeType": "text/csv", "buffer": content.encode()})
    page.locator("#connections-preview").click()


def exercise(browser, origin, screenshots):
    api, errors = Cards(), []
    context, page = session(browser, origin, api, errors, section="connections")
    panel = page.locator("#connections-panel")
    expect(panel).to_be_visible()
    expect(page.locator("#trackers-panel")).to_be_hidden()
    assert not any(p.startswith(ROOT) for p in api.calls)
    page.locator("#connections-load").focus()
    page.keyboard.press("Enter")
    expect(panel).to_contain_text("A aprovação perdeu a validade")
    expect(panel.get_by_role("button", name="Ativar Telemetria", exact=True)).to_have_count(0)
    page.locator("#connections-choice").select_option(CONNECTION)
    upload(page, CSV.replace("BRL", "USD"))
    expect(page.locator("#connections-status")).to_contain_text("Confira o CSV")
    assert not api.operation
    page.locator("#connections-choice").select_option(CONNECTION)
    upload(page, CSV)
    expect(page.locator("#connections-result-title")).to_have_text("Prévia da conciliação")
    expect(panel).to_contain_text("388,00")
    expect(panel).to_contain_text("Vinculada a um abastecimento aprovado")
    assert not page.locator("#connections-file").input_value()
    assert not page.locator("#connections-source").input_value()
    assert not any(value in page.content() for value in (TOKEN, SOURCE, uid(914), uid(915), uid(916)))
    assert not api.attempts
    viewport_checks(page, "connections", screenshots)
    page.locator("#connections-confirm").click()
    retry = page.locator("#connections-retry")
    expect(retry).to_be_visible()
    expect(retry).to_be_enabled()
    retry.click()
    expect(page.locator("#connections-result-title")).to_have_text("Extrato confirmado")
    assert api.attempts == 2
    page.locator("#connections-discard").click()
    page.locator("#connections-choice").select_option(CONNECTION)
    upload(page, CSV)
    expect(page.locator("#connections-result")).to_be_visible()
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(panel).to_be_hidden()
    assert not any(value in page.content() for value in (SOURCE, CONNECTION, "Abastecimento da frota", "388,00"))
    assert not errors and page.evaluate("localStorage.length + sessionStorage.length") == 0
    context.close()
    api = Cards(manager=False)
    context, page = session(browser, origin, api, errors, section="connections")
    expect(page.locator("#connections-load")).to_be_hidden()
    expect(page.locator("#connections-new")).to_be_hidden()
    page.locator("#connections-id").fill(CONNECTION)
    upload(page, CSV)
    expect(page.locator("#connections-result")).to_be_visible()
    assert [p for p in api.calls if p.startswith(ROOT)] == [ROOT + CONNECTION + "/fuel-card/preview"]
    assert not errors
    context.close()


class TrackerFleet(Cards):
    def __init__(self):
        super().__init__()
        self.permissions.extend(["fleet.asset.read", "gps.location.read_live"])
        self.gps = dict(id=uid(928), provider="frota-sul", kind="TELEMATICS", label="Expresso",
                        state="ACTIVE", approval_current=True, revision=2, changed_at=AT)
        self.device = dict(id=uid(929), label="Expresso", provider="frota-sul", device_code="EZ-01",
                           expected_seconds=15, revision=1, changed_at=AT, last_received_at="2026-11-16T09:30:00Z",
                           asset_id=uid(920), asset_label="Caminhão Sul", connection=self.gps)
        self.added = None
        self.revoked = False

    def answer(self, path, body, csrf):
        if path == BASE + "fleet/assets/list":
            assert body == {"kind": "VEHICLE", "limit": 20, "state": "ACTIVE"} and csrf
            return 200, dict(items=[dict(id=uid(920 + n), name=name, kind="VEHICLE", state="ACTIVE", revision=1,
                                         data_mode="SYNTHETIC", unit_id=uid(942), category=dict(id=uid(944), label="Caminhão"),
                                         fleet_number=f"F-{n}", plate="", serial_number="", usage_basis="KM", tanks=[],
                                         expected_consumption=[]) for n, name in enumerate(("Caminhão Sul", "Baú Centro"))],
                             next_cursor="")
        if path == BASE + "integrations/trackers/quality":
            assert csrf and set(body["asset_ids"]) == {uid(920), uid(921)}
            assert set(body) == {"asset_ids", "starts_at", "ends_at"}

            def sample(device, expected, received, ratio):
                return dict(tracker_id=device["id"], asset_id=device["asset_id"], asset_label=device["asset_label"],
                            provider=device["provider"], expected=expected, received=received, missing=expected-received,
                            samples=received, sufficient=ratio is not None, coverage_permille=ratio,
                            mean_delay_ms=1700 if ratio else None, peak_delay_ms=2200 if ratio else None)

            return 200, dict(items=[sample(self.device, 10, 8, 800), sample(self.added, 0, 0, None)])
        if path == BASE + "integrations/trackers/list":
            assert csrf
            self.calls.append(path)
            if self.revoked:
                return 403, {"error": {"code": "FORBIDDEN"}}
            if "asset_id" in body:
                assert body == {"asset_id": uid(920), "limit": 1}
                self.device["last_received_at"] = AT
                return 200, dict(trackers=[self.device], next_cursor="")
            return 200, dict(trackers=[self.device] + ([self.added] if self.added else []), next_cursor="")
        if path == BASE + "integrations/trackers/save":
            assert csrf and body["asset_id"] == uid(921) and body["expected_seconds"] == 3
            assert body["label"] == "Central 02" and body["provider"] == "frota-sul"
            if "replace_connection_revision" in body:
                assert body["replace_connection_revision"] == 3 and self.added["connection"]["state"] == "DISABLED"
                assert body["revision"] == self.added["revision"] and body["tracker_id"] == self.added["id"]
                assert body["device_code"] == "EZ-03"
                self.added.update(id=body["operation_id"], revision=1, device_code="EZ-03", last_received_at=None)
                return 200, dict(tracker=self.added, replayed=False)
            assert body["device_code"] == "EZ-02"
            revision, link = 1, None
            if self.added:
                assert body["tracker_id"] == self.added["id"] and body["revision"] == 1
                assert body["binding_token"] == "c" * 64
                revision, link = 2, {**self.gps, "id": uid(931), "label": "Central 02", "state": "CONFIGURED", "revision": 1}
            self.added = dict(id=body.get("tracker_id", body["operation_id"]), asset_id=uid(921), asset_label="Baú Centro",
                              provider=body["provider"], device_code=body["device_code"], label=body["label"],
                              revision=revision, changed_at=AT, expected_seconds=3, last_received_at=None, connection=link)
            return 200, dict(tracker=self.added, replayed=False)
        if path == ROOT + uid(931) + "/activate":
            assert csrf and body["revision"] == 1
            self.added["connection"].update(revision=2, state="ACTIVE")
            return 200, dict(connection=self.added["connection"], replayed=False)
        if path == ROOT + uid(931) + "/disable":
            assert csrf and body["revision"] == 2
            self.added["connection"].update(revision=3, state="DISABLED")
            return 200, dict(connection=self.added["connection"], replayed=False)
        return super().answer(path, body, csrf)


def tracker_checks(browser, origin, screenshots, capture=None):
    api, errors = TrackerFleet(), []
    context, page = session(browser, origin, api, errors, now=AT, section="connections")
    assert not any("integrations/trackers" in p for p in api.calls)
    panel = page.locator("#trackers-panel")
    expect(panel).to_be_visible()
    assert "rastreador" in page.locator('#workspace-nav a[href="#connections"]').get_attribute("data-find")
    page.locator("#trackers-load").focus()
    page.keyboard.press("Enter")
    roster = page.locator("#trackers-list")
    expect(roster).to_contain_text("Acima do intervalo")
    if capture:
        capture(page, "signal", roster.get_by_role("button", name="Conferir sinal de Expresso"))
    roster.get_by_role("button", name="Conferir sinal de Expresso").click()
    expect(roster).to_contain_text("No intervalo")
    page.locator("#trackers-coverage").click()
    page.locator("#trackers-filter").select_option("missing")
    expect(roster).to_contain_text("Baú Centro")
    expect(roster).not_to_contain_text("Caminhão Sul")
    if capture:
        capture(page, "coverage", "#trackers-filter")
    roster.get_by_role("button", name="Cadastrar para Baú Centro").click()
    expect(page.locator("#trackers-asset")).to_have_value(uid(921))
    page.locator("#trackers-label").fill("Central 02")
    page.locator("#trackers-device").fill("EZ-02")
    page.locator("#trackers-provider").fill("frota-sul")
    page.locator("#trackers-seconds").fill("3")
    if capture:
        capture(page, "tracker", "#trackers-seconds")
    viewport_checks(page, "connections", screenshots and screenshots / "cadastro")
    page.locator("#trackers-save").click()
    expect(roster).to_contain_text("Aguardando aprovação")
    expect(roster.get_by_role("button", name="Confirmar vínculo de Central 02")).to_have_count(0)
    api.added["binding_token"] = "c" * 64
    page.locator("#trackers-load").click()
    confirm = roster.get_by_role("button", name="Confirmar vínculo de Central 02")
    expect(confirm).to_be_visible()
    if capture:
        capture(page, "tracker-approve", confirm)
    confirm.click()
    expect(roster).to_contain_text("Pronto para ativar")
    if capture:
        capture(page, "activate", roster.get_by_role("button", name="Ativar Central 02", exact=True))
    roster.get_by_role("button", name="Ativar Central 02", exact=True).click()
    expect(roster).to_contain_text("Sem recepção")
    page.locator("#trackers-quality summary").click()
    page.locator("#trackers-compare-vehicles input").last.check()
    page.locator("#trackers-compare-vehicles input").first.check()
    page.locator("#trackers-quality").get_by_role("button", name="Comparar sinal").click()
    expect(page.locator("#trackers-quality-list")).to_contain_text("80% de cobertura")
    expect(page.locator("#trackers-quality-list")).to_contain_text("Amostra insuficiente")
    # Neither the registry nor a fresh receipt can restore a different comparison.
    picks = page.locator("#trackers-compare-vehicles input")
    results = page.locator("#trackers-quality-list")
    page.locator("#trackers-quality-hours").select_option("8")
    expect(results).to_be_empty()
    roster.get_by_role("button", name="Conferir sinal de Expresso").click()
    expect(page.locator("#connections-status")).to_contain_text("Recepção consultada")
    expect(results).to_be_empty()
    page.locator("#trackers-quality").get_by_role("button", name="Comparar sinal").click()
    expect(results).to_contain_text("80% de cobertura")
    picks.last.uncheck()
    expect(results).to_be_empty()
    page.locator("#trackers-quality").get_by_role("button", name="Limpar seleção").click()
    roster.get_by_role("button", name="Conferir sinal de Expresso").click()
    expect(page.locator("#connections-status")).to_contain_text("Recepção consultada")
    expect(page.locator("#trackers-compare-vehicles input:checked")).to_have_count(0)
    expect(results).to_be_empty()
    page.locator("#trackers-quality summary").click()
    roster.get_by_role("button", name="Editar Central 02").click()
    expect(page.locator("#trackers-asset")).to_be_disabled()
    assert page.locator("#trackers-device").evaluate("e=>e.readOnly")
    page.locator("#trackers-cancel").click()
    page.locator("#trackers-search").fill("bau")
    expect(roster.locator("li")).to_have_count(1)
    page.locator("#trackers-search").fill("")
    page.locator("#connections-load").click()
    expect(page.locator("#connections-list")).to_contain_text("A aprovação perdeu a validade")
    page.locator("#connections-filter").select_option("attention")
    expect(page.locator("#connections-list li")).to_have_count(1)
    page.locator("#connections-provider").select_option("synthetic-card")
    expect(page.locator("#connections-match")).to_contain_text("Nenhuma")
    page.locator("#connections-filter").select_option("")
    expect(page.locator("#connections-list")).to_contain_text("Abastecimento da frota")
    page.locator("#connections-provider").select_option("")
    viewport_checks(page, "connections", screenshots and screenshots / "cobertura")
    replace = roster.get_by_role("button", name="Substituir aparelho de Central 02")
    expect(replace).to_have_count(0)
    roster.get_by_role("button", name="Desativar Central 02").click()
    if capture:
        capture(page, "replace", replace)
    replace.click()
    expect(page.locator("#trackers-asset")).to_be_disabled()
    assert page.locator("#trackers-provider").evaluate("e=>e.readOnly")
    page.locator("#trackers-device").fill("EZ-03")
    page.locator("#trackers-save").click()
    expect(roster).to_contain_text("EZ-03")
    expect(roster).not_to_contain_text("EZ-02")
    expect(roster).to_contain_text("Desativado")
    api.revoked = True
    page.locator("#trackers-load").click()
    expect(page.locator("#connections-status")).to_contain_text("Acesso negado")
    assert not any(v in page.content() for v in ("EZ-02", "EZ-03", "frota-sul", "Central 02", "synthetic-card"))
    assert not errors and page.evaluate("localStorage.length + sessionStorage.length") == 0
    context.close()


class DenseInventory(TrackerFleet):
    """Each pager describes a different collection, with no common ordering."""
    def __init__(self):
        super().__init__()
        self.empty = False

    def answer(self, path, body, csrf):
        if path == BASE + "fleet/assets/list":
            assert csrf and body["limit"] == 20 and body.get("cursor") in (None, "nextAssets")
            _, result = super().answer(path, {k: v for k, v in body.items() if k != "cursor"}, csrf)
            first = 20 if "cursor" in body else 0
            items = [] if self.empty else [
                {**result["items"][0], "id": uid(3000 + n), "name": f"Caminhão {n}", "fleet_number": f"N-{n}"}
                for n in range(first, first + 20)]
            return 200, dict(items=items, next_cursor="nextAssets" if items and not first else "")
        if path == BASE + "integrations/trackers/quality":
            assert csrf and set(body["asset_ids"]) == {uid(920), uid(921)}
            assert set(body) == {"asset_ids", "starts_at", "ends_at"}

            def sample(device, expected, received, ratio):
                return dict(tracker_id=device["id"], asset_id=device["asset_id"], asset_label=device["asset_label"],
                            provider=device["provider"], expected=expected, received=received, missing=expected-received,
                            samples=received, sufficient=ratio is not None, coverage_permille=ratio,
                            mean_delay_ms=1700 if ratio else None, peak_delay_ms=2200 if ratio else None)

            return 200, dict(items=[sample(self.device, 10, 8, 800), sample(self.added, 0, 0, None)])
        if path == BASE + "integrations/trackers/list":
            assert csrf and body["limit"] == 50 and body.get("cursor") in (None, "nextDevices")
            first = "cursor" not in body
            indexes = list(range(10, 60)) if first else list(range(5))
            items = [] if self.empty else [
                {**self.device, "id": uid(4000 + n), "asset_id": uid(3000 + n), "asset_label": f"Caminhão {n}",
                 "label": f"GPS {n}", "connection": {**self.gps, "id": uid(5000 + n)}, "device_code": f"TEST-{n}"}
                for n in indexes]
            return 200, dict(trackers=items, next_cursor="nextDevices" if items and first else "")
        return super().answer(path, body, csrf)


def dense_checks(browser, origin):
    api, errors = DenseInventory(), []
    context, page = session(browser, origin, api, errors, now=AT, section="connections")
    page.set_viewport_size({"width": 360, "height": 800})
    roster = page.locator("#trackers-list")
    page.locator("#trackers-load").click()
    expect(roster.locator("li")).to_have_count(50)
    title = page.locator("#trackers-title").bounding_box()
    update = page.locator("#trackers-load").bounding_box()
    assert update["y"] - title["y"] - title["height"] <= 24 and title["height"] < 80, "Oversized mobile header"
    page.locator("#trackers-coverage").click()
    page.locator("#trackers-filter").select_option("missing")
    expect(roster.locator("li")).to_have_count(0)
    expect(page.locator("#trackers-scope")).to_contain_text("Carregue os demais rastreadores")
    page.locator("#trackers-next").click()
    page.locator("#trackers-more").click()
    expect(roster.locator("li")).to_have_count(5)
    expect(roster).to_contain_text("Caminhão 9")
    page.locator("#trackers-filter").select_option("covered")
    expect(roster.locator("li")).to_have_count(35)
    fold = page.locator("#trackers-fold")
    fold.click()
    expect(roster).to_be_hidden()
    expect(fold).to_have_attribute("aria-expanded", "false")
    fold.click()
    expect(roster.locator("li")).to_have_count(35)
    api.empty = True
    page.locator("#trackers-load").click()
    expect(page.locator("#trackers-add")).to_be_hidden()
    expect(page.locator("#trackers-fleet")).to_be_visible()
    page.locator("#trackers-fleet").click()
    expect(page.locator("#fleet-title")).to_be_visible()
    assert not errors
    context.close()


def pilot_checks(browser, origin):
    api, errors = TrackerFleet(), []
    api.companies[0].update(state="ACTIVE", data_mode="PILOT")
    context, page = session(browser, origin, api, errors, section="connections")
    expect(page.locator("#session-mode")).to_have_text("Piloto gratuito")
    expect(page.locator("#trackers-panel")).to_be_hidden()
    assert "rastreador" not in page.locator('#workspace-nav a[href="#connections"]').get_attribute("data-find")
    page.locator("#trackers-load").evaluate("button => button.click()")
    page.locator("#connections-load").click()
    expect(page.locator("#connections-list")).to_contain_text("Abastecimento da frota")
    assert not any("integrations/trackers" in path for path in api.calls)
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
            pilot_checks(browser, f"http://127.0.0.1:{server.server_address[1]}")
            exercise(browser, f"http://127.0.0.1:{server.server_address[1]}", args.screenshots)
            tracker_checks(browser, f"http://127.0.0.1:{server.server_address[1]}", args.screenshots)
            dense_checks(browser, f"http://127.0.0.1:{server.server_address[1]}")
            browser.close()
    finally:
        server.shutdown()
    print("Connections and card statements browser check: PASS")


if __name__ == "__main__":
    main()
