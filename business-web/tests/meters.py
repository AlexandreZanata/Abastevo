#!/usr/bin/env python3
"""Local fleet meter inspection and correction using a synthetic organization."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, MEMBER, VEHICLE, Dist, session, uid
from tripreviews import BASE, DATA, SECOND, Reviews, viewport_checks

METER, SEGMENT, ANCHOR, ITEM, REPLACEMENT = (uid(i) for i in range(131, 136))
ASSET_PATH = BASE + f"fleet/assets/{VEHICLE}/"
METER_PATH = ASSET_PATH + f"meters/{METER}/"
REASON = "Valor conferido no painel do veículo"
HELD = uid(151)
REVIEW_PATH = BASE + "sync/reviews/meter-readings/"
DECLINE = "O veículo foi retirado de operação"


def neighbours(rows):
    """The closest valid reading on each side, as the server states it."""
    valid = [row for row in rows if row["state"] == "VALID"]
    near = lambda row: row and {key: row[key] for key in ("id", "value", "occurred_at")}
    order = lambda row: (row["occurred_at"], row["value"])
    return [dict(row, previous_valid=near(max((v for v in valid if order(v) < order(row)), key=order, default=None)),
                 next_valid=near(min((v for v in valid if order(v) > order(row)), key=order, default=None))) for row in rows]


def page(items):
    return 200, dict(**DATA, items=items, next_cursor="", evaluated_at=AT)


class MeterApi(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["fleet.asset.read", "meter.reading.correct"]
        self.asset = dict(**DATA, id=VEHICLE, state="ACTIVE", name="Caminhão de teste", usage_basis="DISTANCE", revision=3, kind="VEHICLE",
                          category=dict(id=uid(136), label="Caminhão"), unit_id=uid(137), fleet_number="FR-101", plate="", serial_number="",
                          expected_consumption=[], tanks=[])
        self.anchor = dict(id=ANCHOR, value="53000000", state="VALID", occurred_at="2026-11-14T14:32:00Z", received_at=AT, entry_zone="UTC",
                           device_offset_seconds=0, origin="METER_INSTALLATION", author_membership_id=MEMBER, operation_id=uid(138),
                           method="TYPED", capture=dict(kind="WEB_SESSION", id=uid(139)), revision=0, recorded_state="VALID", flags=[],
                           retroactive=False, superseded_by=None, supersedes=None, reason=None)
        self.meter = dict(**DATA, id=METER, label="Hodômetro principal", unit="m", asset_id=VEHICLE, installed_at=self.anchor["occurred_at"],
                          kind="ODOMETER", segments=1, segment_id=SEGMENT, opening_reading_id=ANCHOR, latest=self.anchor)
        self.item = {**self.anchor, "id": ITEM, "value": "50000000", "occurred_at": AT, "origin": "FUELING", "revision": 1,
                     "state": "SUSPECT", "recorded_state": "SUSPECT", "flags": ["READING_BELOW_PREVIOUS"]}
        self.rows = [self.anchor, self.item]
        self.held = dict(review_item_id=HELD, operation_id=uid(152), payload_digest="sha256:" + "a" * 64,
                         author_account_id=uid(153), author_membership_id=uid(154), author_employee_id=uid(155), enrollment_id=uid(156),
                         received_at=AT, expires_at="2027-02-16T12:00:00Z", code="ASSET_UNAVAILABLE", state="OPEN", revision=1, resolution=None,
                         fact=dict(operation_id=uid(152), asset_id=VEHICLE, meter_id=METER, segment_id=SEGMENT, reading_id=uid(157),
                                   kind="ODOMETER", value="53110000", occurred_at=AT, entry_zone="UTC", device_offset_seconds=0,
                                   origin="STANDALONE", method="TYPED"))
        self.installed = None
        self.raced = False

    def answer(self, path, body, csrf):
        self.calls.append(path)
        if path == BASE + "fleet/assets/list":
            return page([self.asset])
        if path == ASSET_PATH + "read":
            return 200, self.asset
        if path == ASSET_PATH + "meters/list":
            return page([self.meter] + ([self.installed] if self.installed else []))
        if path == ASSET_PATH + "assignments/list":
            return page([])
        if path == REVIEW_PATH + "list":
            return page([self.held] if not body.get("state") or body["state"] == self.held["state"] else [])
        if path == REVIEW_PATH + f"{HELD}/read":
            return 200, self.held
        if path == REVIEW_PATH + f"{HELD}/resolve":
            assert body["decision"] == "REFUSE" and body["revision"] == 1 and body["reason"] == DECLINE
            assert body["operation_id"] not in self.operations
            self.operations.add(body["operation_id"])
            answer = dict(schema_version=1, review_item_id=HELD, resolution_id=body["operation_id"], operation_id=self.held["operation_id"],
                          payload_digest=self.held["payload_digest"], review_revision=2, outcome="REFUSED", entity_revision=None, reason=DECLINE, resolved_at=AT)
            self.held.update(revision=2, resolution=answer, state="RESOLVED_REFUSED")
            return 200, dict(**DATA, resolution=answer, replayed=False)
        if path == METER_PATH + "change":
            assert body["operation_id"] not in self.operations and body["revision"] == self.meter["segments"]
            self.operations.add(body["operation_id"])
            old = self.meter["segment_id"]
            if body["change"] == "RESET":
                assert body["before_value"] == "53200000" and body["after_value"] == "5000"
                new = {**self.anchor, "id": uid(158), "value": "5000", "occurred_at": body["occurred_at"], "origin": "STANDALONE"}
                self.meter.update(segments=2, opening_reading_id=new["id"], segment_id=uid(159), latest=new)
                self.rows = [new]
                return 200, dict(**DATA, change="RESET", meter_id=METER, asset_id=VEHICLE, at=body["occurred_at"], closed_segment_id=old,
                                 segments=2, opened_segment_id=uid(159), opening_reading_id=new["id"], new_meter_id=None,
                                 opening_value="5000", closing_value="53200000", closing_reading_id=None, reevaluated=[], replayed=False,
                                 implied_usage=dict(status="OK", reason=None, value="99995"))
            assert body["change"] == "REPLACE" and body["label"] == "Hodômetro novo" and body["opening_value"] == "0"
            assert body["final_unknown"] and "final_value" not in body
            self.meter.update(removed_at=body["occurred_at"])
            new = {**self.anchor, "id": uid(162), "value": "0", "occurred_at": body["occurred_at"]}
            self.installed = dict(**DATA, id=uid(160), asset_id=VEHICLE, label=body["label"], kind="ODOMETER", unit="m", segments=1,
                                  installed_at=body["occurred_at"], segment_id=uid(161), opening_reading_id=new["id"], latest=new)
            return 200, dict(**DATA, change="REPLACE", meter_id=METER, asset_id=VEHICLE, at=body["occurred_at"], closed_segment_id=old,
                             segments=1, opened_segment_id=uid(161), opening_reading_id=new["id"], new_meter_id=uid(160),
                             opening_value="0", closing_value=None, closing_reading_id=None, reevaluated=[], replayed=False,
                             implied_usage=dict(status="INSUFFICIENT_DATA", reason="METER_GAP", value=None))
        if path == METER_PATH + "latest":
            return 200, self.meter
        if path == METER_PATH + "readings/list":
            return page([row for row in neighbours(self.rows) if not body.get("state") or body["state"] == row["state"]])
        if path == METER_PATH + "readings/suspect/list":
            return page([dict(row, previous_reading_id=ANCHOR, next_reading_id=None) for row in neighbours(self.rows) if row["state"] == "SUSPECT"])
        if path == METER_PATH + f"readings/{ITEM}/decide":
            assert body["decision"] == "SUPERSEDE" and body["value"] == "53100005"
            if not self.raced:
                self.raced = True
                return 409, dict(error=dict(code="CONFLICT", message="Changed.", details=[], request_id="r"))
            assert body["revision"] == 1 and body["kind"] == "ODOMETER" and body["reason"] == REASON
            assert body["operation_id"] not in self.operations
            self.operations.add(body["operation_id"])
            self.item.update(revision=2, flags=[], state="VOIDED", superseded_by=REPLACEMENT, reason=REASON)
            new = {**self.item, "id": REPLACEMENT, "value": body["value"], "state": "VALID", "recorded_state": "VALID",
                   "revision": 1, "superseded_by": None, "supersedes": ITEM}
            self.rows.append(new)
            self.meter.update(latest=new)
            return 200, dict(**DATA, asset_id=VEHICLE, meter_id=METER, decision="SUPERSEDE", replayed=False, reevaluated=[],
                             reading=dict(reading_id=ITEM, state="VOIDED", revision=2, flags=[]),
                             replacement=dict(reading_id=REPLACEMENT, state="VALID", revision=1, flags=[]))
        return super().answer(path, body, csrf)


def exercise(browser, origin, screenshots):
    errors = []
    api = MeterApi()
    context, surface = session(browser, origin, api, errors, section="fleet")
    surface.locator("#fleet-load").press("Enter")
    surface.locator("#fleet-list button").press("Enter")
    expect(surface.locator("#meters-panel")).to_be_visible()
    assert not any("/readings/list" in path for path in api.calls)
    surface.locator("#meters-load").press("Enter")
    expect(surface.locator("#meters-heading")).to_contain_text("53.000 km")
    expect(surface.locator("#meters-list button")).to_have_count(1)
    surface.locator("#meters-filter").select_option("QUEUE")
    expect(surface.locator("#meters-list > li")).to_have_count(1)
    expect(surface.locator("#meters-list")).to_contain_text("Abaixo da leitura anterior")
    surface.locator("#meters-list button").click()
    expect(surface.locator("#meters-action")).to_be_focused()
    expect(surface.locator('#meters-action option[value="CONFIRM"]')).to_have_count(0)
    surface.locator("#meters-action").select_option("SUPERSEDE")
    expect(surface.locator("#meters-neighbours")).to_contain_text("Válida anterior: 53.000 km")
    expect(surface.locator("#meters-neighbours")).to_contain_text("Não há leitura válida seguinte")
    surface.locator("#meters-value").fill("52000")
    expect(surface.locator("#meters-effect")).to_contain_text("abaixo da leitura anterior")
    surface.locator("#meters-value").fill("53100,005")
    expect(surface.locator("#meters-effect")).to_contain_text("100,005 km desde a anterior")
    surface.locator("#meters-apply").click()
    expect(surface.locator("#meters-reason")).to_be_focused()
    assert not api.operations
    surface.locator("#meters-reason").fill(REASON)
    viewport_checks(surface, "meters", screenshots)
    surface.locator("#meters-apply").click()
    # Another member was faster: the row is read again and nothing typed is lost.
    expect(surface.locator("#meters-status")).to_contain_text("O registro mudou")
    expect(surface.locator("#meters-reason")).to_have_value(REASON)
    expect(surface.locator("#meters-value")).to_have_value("53100,005")
    surface.locator("#meters-apply").click()
    expect(surface.locator("#meters-list")).to_contain_text("Nenhuma leitura")
    expect(surface.locator("#meters-heading")).to_contain_text("53.100,005 km")
    surface.locator("#meters-filter").select_option("VOIDED")
    expect(surface.locator("#meters-list")).to_contain_text(REASON)
    expect(surface.locator("#meters-list s")).to_have_count(1)
    expect(surface.locator("#meters-list")).to_contain_text("A leitura que a substituiu está em outra página ou filtro")
    expect(surface.locator("#meters-list button")).to_have_count(0)
    surface.locator("#meters-filter").select_option("")
    surface.get_by_role("button", name="Ver a leitura que a substituiu").click()
    expect(surface.locator("#meters-reading-" + REPLACEMENT)).to_be_focused()
    assert len(api.operations) == 1
    surface.locator("#meters-boundary summary").click()
    surface.locator("#meters-kind").select_option("RESET")
    surface.locator("#meters-event").fill("2026-11-20T10:00")
    surface.locator("#meters-before").fill("53200")
    surface.locator("#meters-after").fill("5")
    surface.locator("#meters-save").click()
    expect(surface.locator("#meters-status")).to_contain_text("99,995 km")
    expect(surface.locator("#meters-heading")).to_contain_text("5 km")
    expect(surface.locator("#meters-list button")).to_have_count(0)
    surface.locator("#meters-boundary summary").click()
    surface.locator("#meters-kind").select_option("REPLACE")
    surface.locator("#meters-event").fill("2026-11-21T10:00")
    surface.locator("#meters-unknown").check()
    expect(surface.locator("#meters-final")).to_be_disabled()
    surface.locator("#meters-opening").fill("0")
    surface.locator("#meters-label").fill("Hodômetro novo")
    surface.locator("#meters-save").click()
    expect(surface.locator("#fleet-fields")).to_contain_text("Hodômetro novo")
    expect(surface.locator("#fleet-status")).to_contain_text("insuficientes")
    expect(surface.locator("#meters-source option")).to_have_count(2)
    surface.locator("#held-load").click()
    surface.locator("#held-list button").click()
    expect(surface.locator("#held-heading")).to_be_focused()
    expect(surface.locator("#held-fields")).to_contain_text("Veículo indisponível")
    surface.locator("#held-action").select_option("REFUSE")
    surface.locator("#held-apply").click()
    expect(surface.locator("#held-reason")).to_be_focused()
    assert len(api.operations) == 3
    surface.locator("#held-reason").fill(DECLINE)
    viewport_checks(surface, "held", screenshots)
    surface.locator("#held-apply").click()
    expect(surface.locator("#held-fields")).to_contain_text("Recusada")
    expect(surface.locator("#held-fields")).to_contain_text(DECLINE)
    expect(surface.locator("#held-decision")).to_be_hidden()
    assert len(api.operations) == 4
    assert api.held["payload_digest"] not in surface.content() and api.held["enrollment_id"] not in surface.content()
    surface.locator("#organization-select").select_option(SECOND)
    surface.locator("#organization-open").click()
    expect(surface.locator("#meters-panel")).to_be_hidden()
    expect(surface.locator("#held-panel")).to_be_hidden()
    assert REASON not in surface.content() and DECLINE not in surface.content()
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
    print("Meter history browser check: PASS")


if __name__ == "__main__":
    main()
