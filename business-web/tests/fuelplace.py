#!/usr/bin/env python3
"""Local-only Chromium check of the supplier link of a fueling with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, Dist, session, uid
from tripreviews import BASE, DATA, FUEL, Reviews, viewport_checks

NORTH, SHOP, OLD = uid(250), uid(251), uid(252)


class Places(Reviews):
    def __init__(self):
        super().__init__()
        self.place, self.links, self.linkable = dict(typed_name="Posto da serra, km 40", link_revision=0), [], True

    def answer(self, path, body, csrf):
        if path == BASE + "fleet/suppliers/names/list":
            return 200, dict(**DATA, next_cursor="", items=[
                dict(supplier_id=SHOP, name="Oficina Alfa", kinds=["WORKSHOP"], archived=False),
                dict(supplier_id=OLD, name="Posto Antigo", kinds=["STATION"], archived=True),
                dict(supplier_id=NORTH, name="Posto Norte Combustíveis e Conveniência", kinds=["STATION"], archived=False)])
        if path == BASE + f"fuelings/{FUEL}/place/link":
            assert set(body) == {"schema_version", "operation_id", "link_revision", "supplier_id"} and body["link_revision"] == self.place["link_revision"], body
            self.links.append(body["supplier_id"])
            self.place = dict(typed_name=self.place["typed_name"], link_revision=self.place["link_revision"] + 1)
            if body["supplier_id"]:
                self.place.update(supplier_id=NORTH, supplier_name="Posto Norte Combustíveis e Conveniência")
            return 200, dict(fueling_id=FUEL, link_revision=self.place["link_revision"], replayed=False)
        status, reply = super().answer(path, body, csrf)
        if path == BASE + f"fuelings/{FUEL}/review/read" and status == 200:
            reply.update(place=self.place, place_linkable=self.linkable)
        return status, reply


def exercise(browser, origin, screenshots):
    api, errors = Places(), []
    context, page = session(browser, origin, api, errors, section="fuels")
    page.locator("#fuels-load").click()
    page.locator("#fuels-list button").click()
    fields, section, form = page.locator("#fuels-fields"), page.locator("#fuels-place"), page.locator("#fuels-place-form")
    for text in ["Posto da serra, km 40", "Fornecedor ligadoNenhum"]:
        expect(fields).to_contain_text(text)
    expect(form).to_be_hidden()
    page.locator("#fuels-place-choose").press("Enter")
    choice = page.locator("#fuels-place-supplier")
    expect(choice).to_be_focused()
    assert choice.locator("option").all_inner_texts() == ["Escolha um fornecedor", "Posto Norte Combustíveis e Conveniência", "Oficina Alfa"]
    form.get_by_role("button").click()
    assert not api.links, "an empty choice was sent"
    choice.select_option(NORTH)
    form.get_by_role("button").click()
    expect(page.locator("#fuels-status")).to_have_text("Local ligado ao fornecedor.")
    expect(fields).to_contain_text("Posto da serra, km 40")
    expect(fields).to_contain_text("Fornecedor ligadoPosto Norte Combustíveis e Conveniência")
    expect(choice).to_have_value(NORTH)
    viewport_checks(page, "fuels", screenshots)
    choice.select_option("")
    form.get_by_role("button").click()
    expect(page.locator("#fuels-status")).to_contain_text("Ligação removida")
    expect(fields).to_contain_text("Fornecedor ligadoNenhum")
    assert api.links == [NORTH, ""], api.links
    # A reviewer who does not maintain suppliers sees the place only.
    api.linkable = False
    page.locator("#fuels-list button").click()
    expect(fields).to_contain_text("Posto da serra, km 40")
    expect(section).to_be_hidden()
    assert not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch()
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: supplier link of a fueling, its removal and a reviewer without the right")


if __name__ == "__main__":
    main()
