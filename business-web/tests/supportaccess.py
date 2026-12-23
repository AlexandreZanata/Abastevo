#!/usr/bin/env python3
"""Company-approved support with both real panels, the API and disposable PostGIS.

Two separate Chromium sessions meet only through the server. The binding
commands come from docs/operations/enterprise-support.md, so the runbook is
exercised as written. Build business-web and admin-web first.
"""
import argparse
from pathlib import Path
import re
import subprocess
import uuid

import psycopg
from psycopg import sql
from playwright.sync_api import expect, sync_playwright

from browser import (ADMIN_DIST, ROOT, capture_panel_login, connector_checks, disposable_database,
                     enable_test_operator_capability, run, synthetic_client)
from panels import open_section
from tripreviews import viewport_checks

RUNBOOK = ROOT / "docs/operations/enterprise-support.md"
REFUSED = "Acesso indisponível"
SCREENSHOTS = None


def runbook(dsn, block, **variables):
    """Run one documented SQL block, resolving its psql variables with driver quoting."""
    statement = re.findall(r"<<'SQL'\n(.*?\n)SQL\n", RUNBOOK.read_text(), re.S)[block]
    with psycopg.connect(dsn, autocommit=True) as db:
        for name, value in variables.items():
            statement = statement.replace(":'" + name + "'", sql.Literal(value).as_string(db))
        assert not re.search(r":'[a-z]", statement), "Unresolved documented variable"
        cursor, rows = db.execute(statement), []
        while True:
            rows += cursor.fetchall() if cursor.description else []
            if not cursor.nextset():
                return rows


def company(context, page, origin, dsn):
    """An active synthetic company with one confirmed card statement."""
    created = context.request.post(origin + "/v1/accounts/keys", data={"username": "synsup" + uuid.uuid4().hex[:12]}, headers=synthetic_client())
    assert created.status == 201
    page.goto(origin + "/empresas/")
    page.locator("#account-key").fill(created.json()["account_key"])
    csrf = capture_panel_login(page, lambda: page.locator("#login-button").click())
    headers = {"Origin": origin, "X-CSRF": csrf}
    organizations = []
    for name in ("Transportes de suporte", "Entregas sem pedido"):
        body = {"schema_version": 1, "operation_id": str(uuid.uuid4()), "name": name, "time_zone": "America/Cuiaba", "kinds": ["OTHER"],
                "unit_name": "Unidade principal", "terms": {"version": "enterprise-synthetic-dpa-v1", "accepted": True,
                "digest": "590cc4cf31e1909ac9baacb76092897f3dba07b95719953b0f4588b51348f8b3"}}
        made = context.request.post(origin + "/v1/org-access/organizations/create", headers=headers, data=body)
        assert made.status == 201, made.status
        org = made.json()["organization_id"]
        enable_test_operator_capability(dsn, org)
        active = context.request.post(origin + "/v1/orgs/" + org + "/organization/activate", headers=headers,
                                      data={"schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": 1})
        assert active.status == 200 and active.json()["state"] == "ACTIVE"
        organizations.append(org)
    page.evaluate("dispatchEvent(new PopStateEvent('popstate'))")
    page.locator("#organization-select").select_option(organizations[0])
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Transportes de suporte")
    connector_checks(page, context, origin, headers, dsn, *organizations)
    return organizations


def administration(context, page, origin, key, staff):
    page.goto(origin + "/admin/login/")
    page.locator("#admin-key").fill(key)
    with page.expect_response(lambda reply: reply.url.endswith("/v1/admin/session") and reply.request.method == "POST") as signed:
        page.locator("#login-form button[type=submit]").click()
    session = signed.value.json()
    expect(page.locator("#main-nav")).to_be_visible()
    expect(page.locator("#admin-key")).to_have_value("")
    assigned = context.request.post(origin + "/v1/admin/accounts/" + staff + "/roles",
                                    headers={"Origin": origin, "X-Admin-CSRF": session["csrf_token"], "Idempotency-Key": str(uuid.uuid4())},
                                    data={"role": "support_agent", "end_at": None, "reason": "Atendimento sintético de importação"})
    assert assigned.status in (200, 201), assigned.status
    page.locator("#main-nav").get_by_role("link", name="Suporte", exact=True).click()
    expect(page.get_by_role("heading", name="Suporte a empresas", exact=True)).to_be_visible()


def admin_viewports(page):
    panel = page.locator("#view-support")
    assert not panel.evaluate("p => [...p.querySelectorAll('input, select')].some(e => !e.labels.length)")
    for width in (360, 768, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), width
        if SCREENSHOTS:
            page.screenshot(path=SCREENSHOTS / f"admin-support-{width}.png", full_page=True)
        page.evaluate("document.documentElement.style.fontSize = '200%'")
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), ("large text", width)
        page.evaluate("document.documentElement.style.removeProperty('font-size')")


def exercise(origin, dsn, key):
    admin_origin = origin.replace("//localhost", "//admin.localhost")
    errors, questions = [], []
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        people = [browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                      timezone_id="America/Cuiaba") for _ in range(2)]
        owner, desk = [context.new_page() for context in people]
        for page in (owner, desk):
            page.on("pageerror", lambda error: errors.append(str(error)))
        owner.on("dialog", lambda dialog: (questions.append(dialog.message), dialog.accept()))
        org, other = company(people[0], owner, origin, dsn)
        questions.clear()
        agent = people[1].request.post(origin + "/v1/accounts/keys", data={"username": "synagent" + uuid.uuid4().hex[:10]}, headers=synthetic_client())
        identity = people[1].request.post(origin + "/v1/accounts/keys/login", data={"account_key": agent.json()["account_key"]})
        staff = identity.json()["account"]["account_id"]
        desk.clock.install()
        administration(people[1], desk, admin_origin, key, staff)
        panel = owner.locator("#support-panel")
        open_section(owner, "support")

        def ask(target=org):
            desk.locator("#support-company").fill(target)
            desk.locator("#support-company").press("Enter")

        def pending():
            ask()
            expect(desk.locator("#support-current")).to_be_visible()
            reference = desk.locator("#support-reference").inner_text()
            owner.locator("#support-load").click()
            card = panel.locator("article").filter(has_text=reference)
            expect(card).to_have_count(1)
            return reference, card

        def approve():
            reference, card = pending()
            card.get_by_label("Extrato com pendências").select_option(index=1)
            card.get_by_role("button", name=re.compile("Autorizar")).click()
            expect(panel.locator("article").filter(has_text=reference)).to_contain_text("Prazo de acesso")
            return reference, panel.locator("article").filter(has_text=reference)

        def refused():
            desk.locator("#support-read").click()
            expect(desk.locator("#support-error")).to_contain_text(REFUSED)
            expect(desk.locator("#support-result")).to_be_hidden()

        # The admin key and the role alone open nothing.
        ask()
        expect(desk.locator("#support-error")).to_contain_text(REFUSED)
        expect(desk.locator("#support-current")).to_be_hidden()
        rows = runbook(dsn, 0)
        sessions, assignments = ([r for r in rows if r[0] == kind] for kind in ("session", "assignment"))
        assert len(sessions) == 1 and len(assignments) == 1
        binding = str(uuid.uuid4())
        runbook(dsn, 1, org=org, grant=binding, session=str(sessions[0][1]), assignment=str(assignments[0][1]))
        print("PASS: the admin key and role are refused until the documented binding exists")

        ask(other)
        expect(desk.locator("#support-error")).to_contain_text(REFUSED)
        reference, card = pending()
        refused()
        expect(panel).to_contain_text(org)
        viewport_checks(owner, "support", SCREENSHOTS)
        owner.set_viewport_size({"width": 1440, "height": 1000})
        owner.emulate_media(color_scheme="light")
        card.get_by_label("Extrato com pendências").select_option(index=1)
        card.get_by_role("button", name=re.compile("Autorizar")).focus()
        owner.keyboard.press("Enter")
        card = panel.locator("article").filter(has_text=reference)
        expect(card).to_contain_text("Prazo de acesso")
        assert len(questions) == 1 and reference in questions[0] and "Transportes de suporte" in questions[0]
        desk.locator("#support-read").focus()
        desk.keyboard.press("Enter")
        expect(desk.locator("#support-total")).to_have_text("1")
        expect(desk.locator("#support-linked")).to_have_text("0")
        expect(desk.locator("#support-unmatched")).to_have_text("1")
        assert not re.search(r"9750|97,50|synthetic-card", desk.locator("body").inner_text())
        admin_viewports(desk)
        owner.locator("#support-load").click()
        expect(card).to_contain_text("Consultas registradas · 1")
        card.get_by_role("button", name=re.compile("Encerrar")).click()
        expect(card).to_contain_text("Encerrado")
        refused()
        print("PASS: one approved statement shows three counts, the company sees the read and ends the access")

        desk.locator("#support-end").click()
        reference, card = pending()
        card.get_by_role("button", name=re.compile("Recusar")).click()
        expect(panel.locator("article").filter(has_text=reference)).to_contain_text("Recusado")
        refused()

        approve()
        desk.locator("#support-read").click()
        expect(desk.locator("#support-total")).to_have_text("1")
        desk.locator("#main-nav").get_by_role("link", name="Auditoria", exact=True).click()
        assert desk.locator("#support-total").text_content() == "" and desk.locator("#support-reference").text_content() == ""
        desk.locator("#main-nav").get_by_role("link", name="Suporte", exact=True).click()
        approve()
        desk.locator("#support-read").click()
        expect(desk.locator("#support-total")).to_have_text("1")
        runbook(dsn, 2, org=org, grant=binding)
        refused()
        print("PASS: denial, leaving the view and the documented removal of the binding close the access")

        with psycopg.connect(dsn) as db:
            db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
            events = dict(db.execute("SELECT state,count(*) FROM org_support_events WHERE org_id=%s GROUP BY state", (org,)).fetchall())
            assert events == {"REQUESTED": 4, "APPROVED": 3, "DENIED": 1, "ENDED": 1}
            views = db.execute("SELECT count(*) FROM org_audit_events WHERE org_id=%s AND action='support.import.view'", (org,)).fetchone()[0]
            matching = db.execute("SELECT count(*) FROM admin_audit_events a WHERE a.action='admin.support.view' AND a.target_id IN "
                                  "(SELECT request_id::text FROM org_support_events WHERE org_id=%s)", (org,)).fetchone()[0]
            assert views == 3 and matching == 3, (views, matching)
        for page in (owner, desk):
            assert page.evaluate("localStorage.length + sessionStorage.length") == 0
        assert not errors, "Browser JavaScript errors occurred"
        browser.close()
    print("PASS: both audits hold the same three reads and no private value reached browser storage")


def main():
    global SCREENSHOTS
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    SCREENSHOTS = parser.parse_args().screenshots
    if not (ADMIN_DIST / "support/index.html").is_file():
        raise SystemExit("Build admin-web first")
    issued = subprocess.run(["go", "run", "./cmd/ops", "admin", "keygen"], cwd=ROOT / "backend", check=True, capture_output=True, text=True)
    key = dict(line.split("=", 1) for line in issued.stdout.split())
    with disposable_database() as dsn:
        run(dsn, checks=lambda origin, owned: exercise(origin, owned, key["key"]), admin_hash=key["sha256"])


if __name__ == "__main__":
    main()
