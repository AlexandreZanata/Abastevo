#!/usr/bin/env python3
"""Local-only Chromium check of open trips and held trip records with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, VEHICLE, Dist, session, uid
from tripreviews import BASE, DATA, DRIVER as PEOPLE, SECOND, Reviews, viewport_checks
from panels import open_section

TRIP, LATER, DRIVER, RELIEF, HELD, STARTER = (uid(i) for i in range(200, 206))
DIGEST = "sha256:" + "a" * 64


class Trips(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["trip.trip.close_for_other", "trip.trip.review", "fleet.asset.read", "idn.employee.read"]
        self.open = [self.row(TRIP, "2026-11-14T08:00:00Z", "ENDED", "Caminhão 12 · FROTA-12 · ABC1D23"), self.row(LATER, "2026-11-15T08:00:00Z", "ACTIVE", "Van 3 · FROTA-03")]
        self.held = dict(review_item_id=HELD, operation_id=uid(210), operation_type="trip.start", payload_digest=DIGEST, code="ASSET_BUSY", state="OPEN", revision=1,
                         author_account_id=uid(211), author_membership_id=STARTER, author_employee_id=PEOPLE, enrollment_id=uid(212), received_at="2026-11-15T12:00:00Z",
                         expires_at="2099-12-15T12:00:00Z", resolution=None,
                         fact=dict(trip_id=uid(213), occurred_at="2026-11-15T08:00:00Z", entry_zone="America/Sao_Paulo", device_offset_seconds=0, asset_id=VEHICLE, driver_employee_id=PEOPLE,
                                   run_clock=None, reading=dict(meter_id=uid(214), segment_id=uid(215), reading_id=uid(216), kind="ODOMETER", value="184320000"),
                                   missing_reading_reason=None, event=None, submitted_revision=None, transition=None),
                         conflicting_trips=[dict(trip_id=TRIP, operational_state="IN_PROGRESS", started_at="2026-11-14T08:00:00Z", finished_at=None)])
        self.sent = []

    @staticmethod
    def row(trip, started, state, vehicle):
        return dict(trip_id=trip, asset_id=VEHICLE, driver_employee_id=PEOPLE, author_membership_id=DRIVER, started_at=started, reporting_day=started[:10],
                    operational_state="IN_PROGRESS", revision=1, author_membership_state=state, asset_label=vehicle, responsible_membership_id=DRIVER, responsible_name="Bruno Sintético")

    def answer(self, path, body, csrf):
        tail = path[len(BASE):] if path.startswith(BASE) else ""
        page = lambda items: (200, dict(**DATA, items=items, next_cursor=""))
        if tail == "trips/open/list":
            return page(self.open)
        if tail.endswith("/handover/receivers/list"):
            return page([dict(membership_id=RELIEF, display_name="Carla Sintética", registration_number="SYN-2")])
        if tail.startswith("sync/reviews/trips/"):
            if tail.endswith("/list"):
                return page([self.held] if not body.get("state") or body["state"] == self.held["state"] else [])
            if tail.endswith("/read"):
                return 200, dict(**DATA, **self.held)
            self.sent.append(body)
            assert body["revision"] == 1 and body["schema_version"] == 1
            answer = dict(schema_version=1, operation_id=self.held["operation_id"], payload_digest=DIGEST, review_item_id=HELD, resolution_id=body["operation_id"], review_revision=2,
                          outcome="REFUSED", reason=body["reason"], resolved_at=AT, entity_revision=None)
            self.held.update(state="RESOLVED_REFUSED", revision=2, resolution=answer)
            return 200, dict(**DATA, resolution=answer, replayed=False)
        if tail == f"trips/{LATER}/handover":
            self.sent.append(body)
            assert body["receiver_membership_id"] == RELIEF and body["revision"] == 1
            self.open[1].update(revision=2, responsible_membership_id=RELIEF, responsible_name="Carla Sintética")
            return 200, dict(**DATA, trip_id=LATER, operational_state="IN_PROGRESS", revision=2, replayed=False, handover=dict(to_membership_id=RELIEF))
        if tail == f"trips/{TRIP}/close":
            self.sent.append(body)
            assert "reading" not in body and body["missing_reading_reason"] == "Aparelho sem contato"
            self.open.pop(0)
            return 200, dict(**DATA, trip_id=TRIP, operational_state="COMPLETED", revision=2, final_reading=None, replayed=False)
        return super().answer(path, body, csrf)


def exercise(browser, origin, screenshots):
    api, errors = Trips(), []
    context, page = session(browser, origin, api, errors, section="running")
    expect(page.locator("#running-panel")).to_be_visible()
    page.locator("#running-load").press("Enter")
    expect(page.locator("#running-list > li")).to_have_count(2)
    expect(page.locator("#running-list > li").first).to_contain_text("acesso encerrado")
    expect(page.locator("#running-list .setup-notice").first).to_contain_text("Confirme com o motorista")
    viewport_checks(page, "running", screenshots)
    page.locator("#running-list button").nth(1).press("Enter")
    expect(page.locator("#running-heading")).to_be_focused()
    expect(page.locator("#running-send")).to_be_hidden()
    page.locator("#running-find").click()
    page.locator("#running-person").select_option(RELIEF)
    page.locator("#running-send").click()
    expect(page.locator("#running-why")).to_be_focused()
    page.locator("#running-why").fill("Troca de turno")
    viewport_checks(page, "running", screenshots)
    with page.expect_event("dialog") as prompt:
        page.locator("#running-send").click()
    for text in ["Transportes Exemplo", "Van 3", "De Bruno Sintético para Carla Sintética", "Troca de turno"]:
        assert text in prompt.value.message, prompt.value.message
    expect(page.locator("#running-status")).to_contain_text("Responsável alterado")
    expect(page.locator("#running-list > li").nth(1)).to_contain_text("Carla Sintética")
    page.locator("#running-list button").first.click()
    page.locator("#running-reason").fill("Motorista desligado")
    page.locator("#running-missing").fill("Aparelho sem contato")
    with page.expect_event("dialog") as prompt:
        page.locator("#running-close").click()
    assert "sem leitura final" in prompt.value.message and "não pode ser desfeita" in prompt.value.message
    expect(page.locator("#running-list > li")).to_have_count(1)
    expect(page.locator("#running-detail")).to_be_hidden()

    open_section(page, "heldtrips")
    page.locator("#heldtrips-load").press("Enter")
    page.locator("#heldtrips-list button").press("Enter")
    expect(page.locator("#heldtrips-heading")).to_be_focused()
    for text in ["O veículo já estava em outra viagem", "Motorista de teste", "Caminhão de teste", "184.320 km"]:
        expect(page.locator("#heldtrips-fields")).to_contain_text(text)
    expect(page.locator("#heldtrips-trips")).to_contain_text("ainda aberta")
    page.locator("#heldtrips-action").select_option("REFUSE")
    page.locator("#heldtrips-apply").click()
    expect(page.locator("#heldtrips-reason")).to_be_focused()
    page.locator("#heldtrips-reason").fill("Início repetido")
    viewport_checks(page, "heldtrips", screenshots)
    page.locator("#heldtrips-apply").click()
    expect(page.locator("#heldtrips-status")).to_contain_text("Recusa registrada")
    expect(page.locator("#heldtrips-list > li")).to_have_count(0)
    assert len(api.sent) == 3 and len({body["operation_id"] for body in api.sent}) == 3
    assert api.held["payload_digest"] not in page.content() and api.held["enrollment_id"] not in page.content()
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    for panel in ["running", "heldtrips"]:
        expect(page.locator(f"#{panel}-panel")).to_be_hidden()
    assert "Carla Sintética" not in page.content() and "Início repetido" not in page.content()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors, errors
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
    print("Open and held trips browser check: PASS")


if __name__ == "__main__":
    main()
