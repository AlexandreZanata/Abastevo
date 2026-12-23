#!/usr/bin/env python3
"""Local template lifecycle with two organizations and synthetic records."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, VEHICLE, Dist, session, uid
from meters import MeterApi
from templates import create_departure_template
from tripreviews import BASE, DATA, SECOND, viewport_checks

ID = uid(181)
BASE_PATH = BASE + "checklists/templates/"


class Templates(MeterApi):
    def __init__(self):
        super().__init__()
        self.permissions = ["check.template.manage", "fleet.asset.read"]
        self.versions = []
        self.policy = {}
        self.revision = 0
        self.archived = False

    def answer(self, path, body, csrf):
        head = dict(template_id=ID, revision=self.revision, context="DEPARTURE", version=len(self.versions), policy_revision=self.policy.get("revision"),
                    state="ARCHIVED" if self.archived else "ACTIVE", created_at=AT)
        if self.archived:
            head.update(archived_at=AT)
        if path == BASE + f"checklists/assets/{VEHICLE}/applicable":
            if self.archived or body["context"] != "DEPARTURE":
                return 200, dict(**DATA, required=False, match="NONE", evaluated_at=AT, asset_id=VEHICLE, context=body["context"])
            version = self.versions[-1]
            return 200, dict(**DATA, required=True, match="CATEGORY", evaluated_at=AT, asset_id=VEHICLE, context="DEPARTURE", policy=self.policy,
                             template=dict(template_id=ID, version=version["version"], name=version["name"], items=version["items"], published_at=AT))
        if not path.startswith(BASE_PATH):
            return super().answer(path, body, csrf)
        tail = path[len(BASE_PATH):]
        if tail == "list":
            return 200, dict(next_cursor="", items=[dict(**head, name=self.versions[-1]["name"], target_kind=self.versions[-1]["target_kind"])]
                             if self.versions else [])
        if tail == f"{ID}/read":
            return 200, dict(**DATA, **head, policy=self.policy, selected_version=self.versions[body.get("version", len(self.versions)) - 1])
        assert not self.archived and body["operation_id"] not in self.operations
        self.operations.add(body["operation_id"])
        if self.revision:
            assert body["revision"] == self.revision
        if tail in ("create", f"{ID}/publish"):
            items = [dict(**item, position=i + 1) for i, item in enumerate(body["items"])]
            if tail == "create":
                assert body["context"] == "DEPARTURE" and body["target_kind"] == "ORGANIZATION" and not body.get("target_ids")
                assert body["policy"] == {"mode": "BLOCK", "validity_seconds": 43200}
                assert [(i["label"], i["optional"], i["critical"]) for i in items] == [
                    ("Luzes", True, False), ("Freios", False, True), ("Pneus", False, False)]
                self.policy = dict(**body["policy"], revision=1, effective_at=AT)
            else:
                assert body["target_kind"] == "CATEGORIES" and body["target_ids"] == [self.asset["category"]["id"]]
                assert "context" not in body and "policy" not in body and items[0]["label"] == "Freios" and items[0]["photo_on_not_ok"]
            self.versions.append(dict(name=body["name"], target_kind=body["target_kind"], target_ids=body.get("target_ids", []),
                                      version=len(self.versions) + 1, items=items, published_at=AT))
        elif tail == f"{ID}/policy":
            assert body["mode"] == "WARN" and body["validity_seconds"] == 7200
            self.policy.update(mode=body["mode"], validity_seconds=body["validity_seconds"], revision=2)
        else:
            assert tail == f"{ID}/archive"
            self.archived = True
        self.revision += 1
        return 201 if tail == "create" else 200, dict(**DATA, template_id=ID, revision=self.revision, version=len(self.versions),
                                                     policy_revision=self.policy["revision"], state="ARCHIVED" if self.archived else "ACTIVE", replayed=False)


def exercise(browser, origin, screenshots):
    errors = []
    api = Templates()
    context, page = session(browser, origin, api, errors, section="templates")
    expect(page.locator("#templates-panel")).to_be_visible()
    page.locator("#templates-load").click()
    expect(page.locator("#templates-status")).to_contain_text("Nenhum modelo")
    create_departure_template(page, accept_dialog=False)
    expect(page.locator("#templates-items")).to_contain_text("Crítico")
    expect(page.locator("#templates-items")).to_contain_text("Opcional")
    page.locator("#templates-publish").click()
    expect(page.locator("#templates-context")).to_be_disabled()
    page.locator("#templates-target").select_option("CATEGORIES")
    page.locator("#templates-targets input").check()
    page.locator("#templates-name").fill("Inspeção revisada")
    page.get_by_role("button", name="Subir item 2", exact=True).click()
    expect(page.locator("#templates-photo-1-limit")).to_be_hidden()
    page.locator("#templates-photo-1").check()
    expect(page.locator("#templates-photo-1-limit")).to_contain_text("não consegue concluir este item como Não OK")
    viewport_checks(page, "templates", None)
    page.locator("#templates-save").click()
    expect(page.locator("#templates-heading")).to_contain_text("versão 2 de 2")
    page.locator("#templates-version-load").click()
    expect(page.locator("#templates-heading")).to_contain_text("versão 1 de 2")
    expect(page.locator("#templates-publish")).to_be_hidden()
    page.locator("#templates-current").click()
    page.locator("#templates-policy").click()
    page.locator("#templates-mode").select_option("WARN")
    page.locator("#templates-hours").fill("2")
    page.locator("#templates-save").click()
    expect(page.locator("#templates-summary")).to_contain_text("Política atual 2")
    page.locator("#templates-asset").select_option(VEHICLE)
    page.locator("#templates-apply").click()
    expect(page.locator("#templates-match")).to_contain_text("Categoria")
    expect(page.locator("#templates-match")).to_contain_text("Inspeção revisada")
    viewport_checks(page, "templates", screenshots)
    page.locator("#templates-archive").click()
    expect(page.locator("#templates-summary")).to_contain_text("Arquivado")
    expect(page.locator("#templates-policy")).to_be_hidden()
    page.locator("#templates-apply").click()
    expect(page.locator("#templates-match")).to_contain_text("Sem modelo aplicável")
    assert len(api.operations) == 4
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#templates-panel")).to_be_hidden()
    assert "Inspeção revisada" not in page.content() and "Pneus" not in page.locator("#templates-panel").inner_html()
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
    print("Checklist templates browser check: PASS")


if __name__ == "__main__":
    main()
