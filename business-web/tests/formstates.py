#!/usr/bin/env python3
"""Local-only Chromium check of what each form says before and after a refusal."""
import argparse
import json
import mimetypes
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from missionboard import ACCOUNT, DIST, MEMBER, ORG
from panels import AUDIT, GROW, SHRINK, WIDE

ORIGIN = "http://127.0.0.1:41911"
KEY = "a" * 32
CSRF = "abv_company_csrf_" + "c" * 64
LOGIN, CREATE, CHANGE = "/v1/accounts/keys/login", "/v1/org-access/organizations/create", f"/v1/orgs/{ORG}/settings/change"
TERMS = {"version": "enterprise-free-pilot-v1", "digest": "0597f572941e5079298a99bcf170329a67a51335c4194679e1612ace6254fe78", "kind": "PILOT", "recorded": True}
PAIR = {"primary": "", "substitute": ""}


def snapshot(zone):
    return {"revision": 1, "root_revision": 1, "effective_at": "2026-11-13T12:00:00Z", "source": "ONBOARDING", "reason": "Organization creation", "data_mode": "PILOT",
            "values": {"time_zone": zone, "consumption_display": "KM_PER_L", "review_required": {"trips": True, "fuelings": True, "expenses": True}, "approval_levels_default": 1, "closure_period_days": 30,
                       "policies": {"intake_window_days": 15, "clock_skew_limit_seconds": "300", "delegation_maximum_days": 90, "invitation_validity_days": 7, "activation_validity_hours": 48},
                       "responsibilities": {k: PAIR for k in ("review_fallback", "platform_notices", "data_protection", "billing")}},
            "organization": {"id": ORG, "name": "Empresa sintética", "time_zone": zone, "kinds": ["OTHER"], "state": "ACTIVE", "revision": 1, "suspension_reason": ""},
            "setup": {"ready": True, "missing": [], "terms": TERMS},
            "context": {"account_id": ACCOUNT, "membership_id": MEMBER, "permissions": ["org.settings.read", "org.settings.manage"], "fresh": True, "capability_enabled": True}, "responsibility_members": []}


class Server:
    """Answers with the queued refusal of a path, else as an account without companies."""

    def __init__(self):
        self.next, self.calls = {}, []

    def route(self, route):
        request, path = route.request, urlparse(route.request.url).path
        assert request.url.startswith(ORIGIN + "/"), request.url
        if path.startswith("/empresas/"):
            name = path.removeprefix("/empresas/") if "/assets/" in path else "index.html"
            return route.fulfill(path=DIST / name, content_type=mimetypes.guess_type(name)[0])
        self.calls.append((path, request.post_data_json or {}))
        view = {"account_id": ACCOUNT, "authenticated_at": "2026-12-22T10:00:00Z", "expires_at": "2099-01-01T00:00:00Z"}
        status, headers, body = 200, {}, {
            LOGIN: {"account": {"account_id": ACCOUNT}, "session": {"family_id": ORG, "access_token": "synthetic"}},
            "/v1/org-access/session/login": {**view, "csrf_token": CSRF}, "/v1/org-access/session/read": view, "/v1/org-access/session/logout": {"logged_out": True},
            "/v1/org-access/contexts/list": {"account_id": ACCOUNT, "organizations": [], "next_after_org_id": ""},
            "/v1/org-access/organizations/setups/list": {"account_id": ACCOUNT, "setups": [], "next_after_org_id": ""},
            CREATE: {"organization_id": ORG, "unit_id": ORG, "membership_id": MEMBER, "state": "PENDING_SETUP", "revision": 1, "data_mode": "PILOT", "replayed": False},
            f"/v1/orgs/{ORG}/settings/read": snapshot("America/Recife"),
        }.get(path, {})
        if path == "/v1/org-access/session/read" and "x-csrf" not in request.headers:
            status, body = 401, {"error": {"code": "UNAUTHENTICATED"}}
        elif self.next.get(path):
            refusal = self.next[path].pop(0)
            if refusal is None:
                return route.abort("connectionfailed")
            status, code, headers, details = refusal
            body = {"error": {"code": code, "message": "PRIVATE-DETAIL", "details": details}}
        route.fulfill(status=status, headers={"Content-Type": "application/json", "Cache-Control": "no-store", **headers}, body=json.dumps(body))

    def sent(self, path):
        return [body for called, body in self.calls if called == path]


def refusal(status, code, wait=None, details=()):
    return status, code, {"Retry-After": str(wait)} if wait else {}, list(details)


def seen(page, field):
    """The field is marked, described by its own text and on screen with it."""
    expect(page.locator(field)).to_have_attribute("aria-invalid", "true")
    expect(page.locator(field)).to_be_focused()
    expect(page.locator(field)).to_be_in_viewport()


def check(page, selector, shot):
    box = page.locator(selector)
    # The setup panel opens its sections with h3; this check is about the forms.
    issues = [issue for issue in box.evaluate(AUDIT) if not issue.startswith("heading jumps")]
    assert not issues, (selector, issues)
    assert not box.evaluate(WIDE), (selector, "overflow")
    box.evaluate(GROW)
    assert not box.evaluate(WIDE), (selector, "overflow at 200% text")
    box.evaluate(SHRINK)
    assert "PRIVATE" not in page.locator("body").inner_text() and "account." not in page.locator("body").inner_text(), "raw server text"
    if shot:
        page.screenshot(path=shot)


def sign_in(page):
    page.locator("#account-key").fill(KEY)
    page.locator("#account-key").press("Enter")


def exercise(browser, width, screenshots):
    api, errors = Server(), []
    context = browser.new_context(viewport={"width": width, "height": 860}, timezone_id="America/Recife")
    page = context.new_page()
    page.set_default_timeout(5000)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.route("**/*", api.route)
    shot = lambda name: screenshots / f"empresas-{name}-{width}.png" if screenshots else None
    page.goto(ORIGIN + "/empresas/criar/")
    key, refused = page.locator("#account-key"), page.locator("#login-error")

    # Nothing leaves the page while the key cannot be right.
    for value, text in [("", "Cole a chave"), ("a" * 20, "a digitada tem 20"), ("a" * 31 + "@", "só letras e números"), ("a" * 31 + "0", "nunca tem 0, 1, i, l nem o")]:
        key.fill(value)
        page.locator("#login-button").click()
        expect(refused).to_contain_text(text)
        seen(page, "#account-key")
        expect(key).to_have_value(value)
    assert not api.calls, api.calls
    key.fill("a" * 20)
    expect(refused).to_be_hidden()
    expect(key).not_to_have_attribute("aria-invalid", "true")
    page.locator("#login-button").click()
    check(page, "#login-view", shot("login-chave-curta"))

    # Only a key the server refused leaves the field.
    for answer, text, kept in [(refusal(401, "account.key-invalid"), "Nenhuma conta usa essa chave", False), (refusal(403, "account.account-suspended"), "suspensa", True),
                               (refusal(410, "account.account-deleted"), "excluída", True), (refusal(429, "account.session-budget-exhausted", 60), "aparelhos demais", True),
                               (refusal(429, "account.client-rate-limited", 200), "Espere 4 minutos", True), (refusal(503, "account.unavailable"), "fora do ar", True), (None, "Sem resposta do servidor", True)]:
        api.next[LOGIN] = [answer]
        sign_in(page)
        expect(refused).to_contain_text(text)
        expect(key).to_have_value(KEY if kept else "")
        expect(key).to_be_focused()
        assert (key.get_attribute("aria-invalid") == "true") is not kept, text
    check(page, "#login-view", shot("login-sem-resposta"))
    page.locator("#login-button").click()
    expect(page.locator("#setup-create-form")).to_be_visible()
    expect(key).to_have_value("")

    # The device zone is kept even when the list does not name it.
    expect(page.locator("#setup-time-zone")).to_have_value("America/Recife")
    submit = page.locator("#setup-create-submit")
    submit.click()
    seen(page, "#setup-name")
    for field, text in {"name": "Digite o nome da empresa", "unit-name": "primeira unidade", "kind-delivery": "pelo menos uma atividade", "terms": "marque o aceite"}.items():
        expect(page.locator(f"#setup-{field}-error")).to_contain_text(text)
        assert f"setup-{field}-error" in page.locator(f"#setup-{field}").get_attribute("aria-describedby")
    assert not api.sent(CREATE)
    check(page, "#setup-panel", shot("cadastro-campos"))
    if screenshots:
        page.locator("#setup-create").screenshot(path=shot("cadastro-formulario"))
    page.locator("#setup-name").fill("Transportes do Vale")
    expect(page.locator("#setup-name-error")).to_be_hidden()
    page.locator("#setup-unit-name").fill("Matriz \U0001F469\u200d\U0001F527")
    page.locator("#setup-kind-farm").check()
    expect(page.locator("#setup-kind-delivery-error")).to_be_hidden()
    page.locator("#setup-terms").check()
    expect(page.locator("#setup-unit-name-error")).to_contain_text("caracteres invisíveis")
    submit.click()
    seen(page, "#setup-unit-name")
    page.locator("#setup-unit-name").fill("Matriz Sa\u0303o Paulo")

    # A refusal answers beside the button and loses nothing.
    for answer, text in [(refusal(422, "VALIDATION_FAILED"), "não aceitou os dados"), (refusal(429, "RATE_LIMITED", 600), "Espere 10 minutos"), (refusal(429, "RATE_LIMITED"), "três empresas")]:
        api.next[CREATE] = [answer]
        submit.click()
        expect(page.locator("#setup-create-error")).to_contain_text(text)
        expect(page.locator("#setup-create-error")).to_be_in_viewport()
        expect(submit).to_be_focused()
        expect(page.locator("#setup-status")).to_have_text("")
        expect(page.locator("#setup-name")).to_have_value("Transportes do Vale")
    check(page, "#setup-panel", shot("cadastro-tres-empresas"))

    # An expired confirmation gives the draft back to the same account; the
    # terms are accepted again. An explicit sign-out discards it.
    api.next[CREATE] = [refusal(401, "FRESH_AUTH_REQUIRED")]
    submit.click()
    expect(refused).to_contain_text("Os dados da empresa foram mantidos")
    assert "Transportes do Vale" not in page.locator("body").inner_text() and page.locator("#setup-name").input_value() == "", "draft left in the closed form"
    if screenshots:
        page.screenshot(path=shot("login-confirmacao-expirada"))
    sign_in(page)
    expect(page.locator("#setup-status")).to_contain_text("Mantivemos os dados")
    for field, value in {"name": "Transportes do Vale", "unit-name": "Matriz Sa\u0303o Paulo", "time-zone": "America/Recife"}.items():
        expect(page.locator("#setup-" + field)).to_have_value(value)
    expect(page.locator("#setup-kind-farm")).to_be_checked()
    expect(page.locator("#setup-terms")).not_to_be_checked()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    page.locator("#logout-button").click()
    expect(key).to_be_visible()
    sign_in(page)
    expect(page.locator("#start-setup")).to_be_visible()
    page.locator("#start-setup").click()
    expect(page.locator("#setup-name")).to_be_enabled()
    expect(page.locator("#setup-name")).to_have_value("")
    expect(page.locator("#setup-status")).to_have_text("")

    # A lost answer offers the same operation, and only that.
    page.locator("#setup-name").fill("Transportes do Vale")
    page.locator("#setup-unit-name").fill("Matriz Sa\u0303o Paulo")
    page.locator("#setup-kind-other").check()
    page.locator("#setup-terms").check()
    api.next[CREATE] = [None]
    submit.click()
    expect(page.locator("#setup-status")).to_contain_text("pode ter sido concluída")
    expect(page.locator("#setup-retry")).to_be_focused()
    expect(page.locator("#setup-status")).to_be_in_viewport()
    expect(page.locator("#setup-refresh")).to_be_disabled()
    check(page, "#setup-panel", shot("cadastro-sem-resposta"))
    page.locator("#setup-retry").click()
    expect(page.locator("#setup-detail")).to_be_visible()
    assert api.sent(CREATE)[-1] == api.sent(CREATE)[-2] and api.sent(CREATE)[-1]["unit_name"] == "Matriz S\u00e3o Paulo"

    # Settings keep a stored zone outside the list and name the exact range.
    expect(page.locator("#setup-settings-time-zone")).to_have_value("America/Recife")
    page.locator("#setup-intake-days").fill("")
    page.locator("#setup-invitation-days").fill("31")
    page.locator("#setup-save").click()
    seen(page, "#setup-intake-days")
    expect(page.locator("#setup-intake-days-error")).to_contain_text("de 0 a 60")
    expect(page.locator("#setup-invitation-days-error")).to_contain_text("de 1 a 30")
    expect(page.locator("#setup-reason-error")).to_contain_text("Escreva o motivo")
    assert not api.sent(CHANGE)
    page.locator("#setup-intake-days").fill("10")
    page.locator("#setup-invitation-days").fill("30")
    page.locator("#setup-reason").fill("Ajuste sintético")
    api.next[CHANGE] = [refusal(422, "VALIDATION_FAILED", details=[{"field": "policies.invitation_validity_days", "code": "RANGE_1_30"}])]
    page.locator("#setup-save").click()
    seen(page, "#setup-invitation-days")
    expect(page.locator("#setup-invitation-days-error")).to_contain_text("de 1 a 30")
    expect(page.locator("#setup-reason")).to_have_value("Ajuste sintético")
    check(page, "#setup-panel", shot("configuracoes"))
    assert api.sent(CHANGE)[-1]["values"]["time_zone"] == "America/Recife"
    assert not errors, errors
    context.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    with sync_playwright() as playwright:
        instance = playwright.chromium.launch(headless=True)
        for size in (1280, 390):
            exercise(instance, size, args.screenshots)
        instance.close()
    print("PASS: sign-in, company creation and settings answer every refusal beside its field")
