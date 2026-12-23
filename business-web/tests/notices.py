#!/usr/bin/env python3
"""Synthetic local inbox and preferences across two current memberships."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, MEMBER, Dist, session, uid
from tripreviews import BASE, DATA, SECOND, Reviews, viewport_checks
from panels import open_section

SELF = BASE + "memberships/" + MEMBER + "/"
CLOSURE = "org.lifecycle.closure_requested"
WATCH = "data.watch.changed"


class OwnInbox(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = []
        self.message = dict(id=uid(713), kind=WATCH, template=WATCH, created_at=AT, read_at=None,
                            params=dict(survey_end="2026-11-15", source="ANP", change="INCREASE"), link_path=None)
        self.choice = dict(kind=WATCH, mandatory=False, muted=False, revision=0)

    def answer(self, path, body, csrf):
        if not path.startswith(SELF):
            return super().answer(path, body, csrf)
        assert csrf
        self.calls.append(path)
        route = path[len(SELF):]
        if route == "notifications/self/list":
            assert body == dict(limit=20, unread_only=body["unread_only"])
            rows = [] if self.message["read_at"] and body["unread_only"] else [self.message]
            return 200, dict(**DATA, notices=rows, next_cursor="")
        if route == "notification-preferences/self/read":
            mandatory = dict(kind=CLOSURE, muted=False, mandatory=True, revision=0)
            return 200, dict(**DATA, preferences=[mandatory, self.choice])
        assert body["schema_version"] == 1 and body["operation_id"] not in self.operations
        self.operations.add(body["operation_id"])
        result = dict(**DATA, replayed=False, operation_id=body["operation_id"])
        if route == f"notifications/self/{self.message['id']}/read":
            self.message.update(read_at=AT)
            return 200, dict(**result, notice=self.message)
        if route == "notification-preferences/self/update":
            assert body["kind"] == WATCH and body.get("revision", 0) == self.choice["revision"]
            self.choice.update(revision=self.choice["revision"] + 1, muted=body["muted"])
            return 200, dict(**result, preference=self.choice)
        raise AssertionError("Unexpected self route")


def exercise(browser, origin, screenshots):
    api, errors = OwnInbox(), []
    context, page = session(browser, origin, api, errors, section="notices")
    panel = page.locator("#notices-panel")
    expect(panel).to_be_visible()
    assert not any(path.startswith(SELF) for path in api.calls)
    page.locator("#notices-unread").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#notices-list")).to_contain_text("alta no levantamento da ANP")
    page.locator("#notices-preferences").click()
    expect(page.locator("#notices-options")).to_contain_text("Obrigatório")
    expect(page.locator("#notices-options button")).to_have_count(1)
    viewport_checks(page, "notices", screenshots)
    page.locator("#notices-options button").click()
    expect(page.locator("#notices-options button")).to_have_text("Voltar a receber")
    page.locator("#notices-list button").click()
    expect(page.locator("#notices-list")).to_be_empty()
    page.locator("#notices-all").click()
    expect(page.locator("#notices-list")).to_contain_text("Lida em")
    assert len(api.operations) == 2
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    open_section(page, "notices")
    expect(panel).to_be_visible()
    expect(page.locator("#notices-list")).to_be_empty()
    expect(page.locator("#notices-options")).to_be_empty()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0 and not errors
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
    print("Personal notices browser check: PASS")


if __name__ == "__main__":
    main()
