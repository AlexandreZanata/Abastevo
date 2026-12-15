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

    def answer(self, path, body, csrf):
        self.calls.append(path)
        if path == BASE + "fleet/assets/list":
            return page([self.asset])
        if path == ASSET_PATH + "read":
            return 200, self.asset
        if path == ASSET_PATH + "meters/list":
            return page([self.meter])
        if path == ASSET_PATH + "assignments/list":
            return page([])
        if path == METER_PATH + "latest":
            return 200, self.meter
        if path == METER_PATH + "readings/list":
            return page([row for row in self.rows if not body.get("state") or body["state"] == row["state"]])
        if path == METER_PATH + "readings/suspect/list":
            return page([dict(row, previous_reading_id=ANCHOR, next_reading_id=None) for row in self.rows if row["state"] == "SUSPECT"])
        if path == METER_PATH + f"readings/{ITEM}/decide":
            assert body["decision"] == "SUPERSEDE" and body["value"] == "53100005"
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
    context, surface = session(browser, origin, api, errors)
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
    surface.locator("#meters-list summary").click()
    expect(surface.locator("#meters-list")).to_contain_text(ANCHOR)
    surface.locator("#meters-list button").click()
    expect(surface.locator("#meters-action")).to_be_focused()
    expect(surface.locator('#meters-action option[value="CONFIRM"]')).to_have_count(0)
    surface.locator("#meters-action").select_option("SUPERSEDE")
    surface.locator("#meters-value").fill("53100,005")
    surface.locator("#meters-apply").click()
    expect(surface.locator("#meters-reason")).to_be_focused()
    assert not api.operations
    surface.locator("#meters-reason").fill(REASON)
    viewport_checks(surface, "meters", screenshots)
    surface.locator("#meters-apply").click()
    expect(surface.locator("#meters-list")).to_contain_text("Nenhuma leitura")
    expect(surface.locator("#meters-heading")).to_contain_text("53.100,005 km")
    surface.locator("#meters-filter").select_option("VOIDED")
    expect(surface.locator("#meters-list")).to_contain_text(REASON)
    expect(surface.locator("#meters-list button")).to_have_count(0)
    assert len(api.operations) == 1
    surface.locator("#organization-select").select_option(SECOND)
    surface.locator("#organization-open").click()
    expect(surface.locator("#meters-panel")).to_be_hidden()
    assert REASON not in surface.content()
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
