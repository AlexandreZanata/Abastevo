"""Exercise the Fiscal owner UI on loopback with synthetic client metadata only."""
import argparse
import base64
import hashlib
import re
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from checkpanel import CSRF, DIST, Dist, error, session, uid
from fiscal import Ledger
from playwright.sync_api import expect, sync_playwright
from tripreviews import BASE, SECOND, viewport_checks

# RFC 8032 Ed25519 test 1 public verification bytes only.
PUBLIC = bytes.fromhex("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
ENCODED = "ed25519:" + base64.urlsafe_b64encode(PUBLIC).rstrip(b"=").decode()
DIGEST = hashlib.sha256(PUBLIC).hexdigest()
FIRST = uid(701)
OLD = hashlib.sha256(b"synthetic integration").hexdigest()
PATH = BASE + "fiscal/clients/"
UNOBSERVED = {"since": 0, "replays": 0, "refusals": 0, "quota_exceeded": 0, "rate_limited": 0}
ACTIVITY = {"since": 1797811210, "replays": 1234, "refusals": 8, "quota_exceeded": 0, "rate_limited": 3}


class Clients(Ledger):
    def __init__(self, owner=True):
        super().__init__()
        self.permissions = ["fiscal.ledger.manage"] + (["subs.plan.manage"] if owner else [])
        self.enabled, self.used = True, 20000
        self.activity = ACTIVITY
        self.clients = [{"client_id": FIRST, "fingerprint": OLD, "scopes": ["ledger.read", "cash.read"],
                         "created_at": "2026-12-20T12:30:00Z", "expires_at": "2027-01-31T12:30:00Z"}]
        self.actions = []
        self.granted = None

    def answer(self, path, body, csrf):
        if not path.startswith(PATH):
            return super().answer(path, body, csrf)
        assert csrf == CSRF and "subs.plan.manage" in self.permissions
        action = path[len(PATH):]
        self.actions.append(action)
        if action == "list":
            assert body == {"include_activity": True}
            if self.enabled:
                return 200, {"enabled": True, "plan": "STARTER", "term_start": 1797811200, "term_end": 1800489600,
                             "limit": 25000, "used": self.used, "clients": self.clients, "activity": self.activity}
            return 200, {"enabled": False, "plan": "", "term_start": 0, "term_end": 0,
                         "limit": 0, "used": 0, "clients": self.clients, "activity": UNOBSERVED}
        op = body["operation_id"]
        command = {"schema_version": 1, "operation_id": op}
        if action == "grant":
            assert self.enabled and body == dict(command, public_key=ENCODED, scopes=["ledger.read", "cash.write", "schedule.read", "schedule.write"], days=15)
            if self.granted is None:
                self.granted = op
                self.clients.append({"client_id": op, "fingerprint": DIGEST, "scopes": body["scopes"],
                                     "created_at": "2026-12-28T12:00:00Z", "expires_at": "2027-01-12T12:00:00Z"})
                # The command succeeded but its first acknowledgement never arrived.
                return error(503, "UNAVAILABLE")
            assert self.granted == op
            return 200, {"operation_id": op, "replayed": True}
        assert action == "revoke" and not self.enabled
        assert body == dict(command, client_id=FIRST) and op != self.granted
        self.clients = [item for item in self.clients if item["client_id"] != FIRST]
        return 200, {"operation_id": op, "replayed": False}


class Branches(Clients):
    """Two establishments, so a grant must say which ones it reaches."""

    def __init__(self):
        super().__init__()
        self.places = [{"establishment_id": uid(900 + i), "name": name, "cnpj_suffix": suffix, "role": "BRANCH", "legal_group": 1,
                        "default": i == 0, "active": True} for i, (name, suffix) in enumerate((("Centro", "000101"), ("Filial Norte", "000292")))]

    def answer(self, path, body, csrf):
        if path == BASE + "fiscal/establishments/read":
            assert body == {} and csrf == CSRF
            return 200, {"establishments": self.places, "required": True, "default_required": False, "company": True}
        if path == BASE + "fiscal/overview/read":
            if "establishment_id" not in body:
                return error(409, "ESTABLISHMENT_REQUIRED")
            assert body == {"establishment_id": self.places[0]["establishment_id"]}
            body = {}
        if path == PATH + "grant":
            self.granted = dict(body)
            self.clients.append({"client_id": body["operation_id"], "fingerprint": DIGEST, "scopes": body["scopes"], "establishment_ids": body["establishment_ids"],
                                 "created_at": "2026-12-28T12:00:00Z", "expires_at": "2027-01-12T12:00:00Z"})
            return 200, {"operation_id": body["operation_id"], "replayed": False}
        return super().answer(path, body, csrf)


def branches(browser, origin, screenshots):
    errors, api = [], Branches()
    context, page = session(browser, origin, api, errors, section="fiscal", locale="pt-BR", timezone_id="America/Cuiaba")

    def field(name):
        return page.locator("#fiscal-clients-" + name)

    page.locator("#fiscal-load").click()
    expect(page.locator("#fiscal-site")).to_have_value(api.places[0]["establishment_id"])
    page.locator("#fiscal-clients > summary").click()
    field("load").click()
    expect(field("list")).to_contain_text("Só o estabelecimento padrão")
    expect(field("sites").locator("input")).to_have_count(2)
    expect(field("sites").locator("input:checked")).to_have_count(0)
    field("key").fill(ENCODED)
    field("days").fill("15")
    field("scope-ledger-read").check()
    field("grant").click()
    expect(field("status")).to_contain_text("Escolha de um a 20 estabelecimentos")
    assert api.granted is None
    field("key").fill(ENCODED)
    field("site-2").check()
    if screenshots:
        capture(page, screenshots, "clientes-estabelecimentos")
    with page.expect_event("dialog") as consent:
        field("grant").click()
    assert "Filial Norte · CNPJ final 0002-92" in consent.value.message and "Centro" not in consent.value.message
    expect(field("list").locator("> li")).to_have_count(2)
    expect(field("list").locator("> li").last).to_contain_text("Filial Norte · CNPJ final 0002-92")
    assert api.granted["establishment_ids"] == [api.places[1]["establishment_id"]]
    page.set_viewport_size({"width": 360, "height": 800})
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    assert not errors
    context.close()


class SameName(Branches):
    """B-BR-FIS-204. Two roots declared the same trade name and CNPJ ending."""

    def __init__(self):
        super().__init__()
        self.permissions.append("fin.payment.record")
        first, other = self.places
        other.update(name=first["name"], cnpj_suffix=first["cnpj_suffix"], legal_group=2)

    def answer(self, path, body, csrf):
        if path == BASE + "fiscal/cash/read":
            assert body == {"month": "2026-12", "establishment_id": "ALL"} and csrf == CSRF
            openings = [{"establishment_id": row["establishment_id"], "entry_id": uid(920 + i),
                         "opening_day": "2026-12-01", "opening_centavos": value, "closing_centavos": str(value)}
                        for i, (row, value) in enumerate(zip(self.places, (1000, 2000)))]
            return 200, {"month": body["month"], "items": [], "more": False, "next_cursor": "", "unmatched": 0,
                         "receivable_centavos": "0", "payable_centavos": "0", "inflow_centavos": "0",
                         "outflow_centavos": "0", "net_centavos": "0", "balances": {"items": openings, "closing_centavos": "3000"}}
        return super().answer(path, body, csrf)


def same_name(browser, origin, screenshots):
    errors, api = [], SameName()
    context, page = session(browser, origin, api, errors, section="fiscal", locale="pt-BR", timezone_id="America/Cuiaba")
    field = lambda key: page.locator("#fiscal-" + key)
    field("load").click()
    expect(field("site")).to_have_value(api.places[0]["establishment_id"])
    labels = field("site").locator("option").all_text_contents()
    field("site-range").select_option("ALL")
    field("cash").locator("> summary").click()
    field("cash-month").fill("2026-12")
    field("cash-load").click()
    balance = field("cash-balance")
    expect(balance).to_be_visible()
    assert len(set(labels)) == 2
    expect(balance.locator("dt")).to_have_text([*labels, "Soma no fim do período"])
    expect(balance.locator("dd")).to_have_text(["R$ 10,00", "R$ 20,00", "R$ 30,00"])
    field("clients").locator("> summary").click()
    field("clients-load").click()
    for label in labels:
        expect(field("clients-sites")).to_contain_text(label)
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        if screenshots:
            balance.evaluate("e => e.scrollIntoView({block:'center'})")
            page.screenshot(path=screenshots / f"empresas-fiscal-saldos-{width}.png")
    assert not errors
    context.close()


def capture(page, directory, label="clientes"):
    directory.mkdir(parents=True, exist_ok=True)
    panel = page.locator("#fiscal-clients")
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        top = round(page.locator(".portal-bar").bounding_box()["height"]) + 24
        page.set_viewport_size({"width": width, "height": panel.evaluate("p => p.offsetHeight") + top + 80})
        panel.evaluate("(p, top) => scrollBy(0, p.getBoundingClientRect().top - top)", top)
        box = panel.bounding_box()
        assert box["x"] >= 10 and box["y"] >= top - 2 and box["x"] + box["width"] <= width - 10
        page.screenshot(path=directory / f"empresas-fiscal-{label}-{width}.png", clip={
            "x": box["x"] - 10, "y": box["y"] - 10, "width": box["width"] + 20, "height": box["height"] + 20})


def exercise(browser, origin, screenshots):
    errors, member = [], Clients(owner=False)
    context, page = session(browser, origin, member, errors, section="fiscal")
    expect(page.locator("#fiscal-clients")).to_be_hidden()
    search = page.locator("#portal-query")
    results = page.locator("#portal-results li").filter(has_text="Fiscal")
    for query in ("cadastrar cliente", "chave pública", "consultar caixa", "gerenciar assinatura de teste",
                  "clientes da api", "atividade da api", "contas a receber", "agenda por vencimento", "registrar baixas"):
        search.fill(query)
        expect(results).to_have_count(0)
    for query in ("nota fiscal", "notas fiscais", "nf-e", "nfe", "nfc-e", "nfce", "nfs-e", "nfse", "compras"):
        search.fill(query)
        expect(results.first.locator("strong")).to_have_text("Fiscal (beta)")
    search.press("Escape")
    page.locator("#fiscal-load").click()
    expect(page.locator("#fiscal-create")).to_be_visible()
    assert not member.actions and not errors
    context.close()

    api = Clients()
    # B-BR-FIS-237. Ten days before the key of this test ends.
    context, page = session(browser, origin, api, errors, now="2027-01-02T12:00:00Z", section="fiscal", locale="pt-BR", timezone_id="America/Cuiaba")
    # The test never touches the system clipboard.
    page.evaluate("Object.defineProperty(navigator, 'clipboard', {value:{writeText:async text=>{window.copied=text}}})")

    def field(name):
        return page.locator("#fiscal-clients-" + name)

    search = page.locator("#portal-query")
    search.fill("clientes da api fiscal")
    expect(page.locator("#portal-results li").first).to_contain_text("Clientes da API Fiscal")
    search.press("Enter")
    expect(page.locator("#fiscal-clients > summary")).to_be_focused()
    expect(field("create")).to_be_hidden()
    assert not api.actions
    field("load").click()
    expect(field("usage")).to_be_visible()
    expect(field("usage")).to_have_attribute("max", "25000")
    expect(field("usage")).to_have_attribute("value", "20000")
    expect(field("alert")).to_contain_text("Restam 5.000 chamadas")
    expect(field("count")).to_contain_text("80%")
    expect(field("since")).to_contain_text("20/12/2026")
    expect(field("since")).to_contain_text("20:00:10")
    expect(field("replays")).to_have_text("1.234")
    expect(field("refusals")).to_have_text("8")
    expect(field("rate-limited")).to_have_text("3")
    expect(field("quota-exceeded")).to_have_text("0")
    expect(field("other-refusals")).to_have_text("5")
    expect(field("ending")).to_be_hidden()
    expect(field("id-1")).to_have_value(FIRST)
    expect(field("list")).to_contain_text(OLD)
    expect(field("scopes").locator("input")).to_have_count(6)
    expect(field("scopes").locator("input:checked")).to_have_count(0)
    expect(field("list")).not_to_contain_text("agenda")
    expect(field("list")).not_to_contain_text("remover planos")
    viewport_checks(page, "fiscal", None)
    if screenshots:
        capture(page, screenshots)

    rows = page.locator("#fiscal-clients-list > li")
    rows.first.get_by_text("Copiar ID").click()
    expect(field("status")).to_contain_text("ID do cliente copiado")
    assert page.evaluate("window.copied") == FIRST
    rows.first.get_by_text("Trocar chave").click()
    expect(field("heading")).to_contain_text(FIRST)
    field("key").fill(ENCODED)
    page.locator("#fiscal-clients > summary").click()
    expect(field("key")).to_have_value("")
    page.locator("#fiscal-clients > summary").click()
    field("key").fill(ENCODED + "x")
    expect(field("key")).to_have_value("")
    field("days").fill("15")
    field("key").fill(ENCODED)
    field("grant").click()
    expect(field("status")).to_contain_text("pelo menos uma permissão")
    expect(field("key")).to_have_value("")
    assert api.actions == ["list"]
    field("key").fill(ENCODED)
    field("scope-ledger-read").check()
    field("scope-cash-write").check()
    expect(field("scope-schedule-read")).not_to_be_checked()
    expect(field("scope-schedule-write")).not_to_be_checked()
    field("scope-schedule-write").check()
    expect(field("scope-schedule-read")).not_to_be_checked()
    field("scope-schedule-read").check()
    with page.expect_event("dialog") as consent:
        field("grant").click()
    prompt = consent.value.message
    assert DIGEST in prompt and "15 dias" in prompt and ENCODED not in prompt
    assert "Consultar lançamentos" in prompt and "Registrar baixas" in prompt
    assert "Consultar agenda, parcelas e saldos" in prompt and "Criar, substituir e remover" in prompt
    assert "Consultar contas e histórico" not in prompt
    expect(page.locator("#fiscal-retry")).to_be_visible()
    expect(field("key")).to_have_value("")
    expect(field("grant")).to_be_disabled()
    page.locator("#fiscal-retry").click()
    expect(rows).to_have_count(2)
    expect(field("id-2")).to_have_value(api.granted)
    expect(field("status")).to_contain_text("Cliente cadastrado")
    expect(field("list")).to_contain_text(DIGEST)
    expect(field("ending")).to_contain_text("Uma chave termina nos próximos 14 dias")
    expect(field("ending").locator("li")).to_have_text(re.compile("^Cliente " + api.granted[:8] + r"… · 12/01/2027.*08:00$"))
    assert not any(value in field("ending").text_content() for value in (DIGEST, OLD, ENCODED, api.granted))
    if screenshots:
        capture(page, screenshots)
    expect(rows.last).to_contain_text("Consultar agenda, parcelas e saldos")
    expect(rows.last).to_contain_text("Criar, substituir e remover")
    assert api.actions == ["list", "grant", "grant", "list"]
    assert ENCODED not in page.content() and ENCODED not in page.url
    assert not page.evaluate("v => [localStorage,sessionStorage].some(store=>JSON.stringify(store).includes(v))", ENCODED)

    # A migration may leave a paid term partially consumed before any observation.
    api.activity = UNOBSERVED
    field("load").click()
    expect(field("since")).to_contain_text("Ainda não há dados")
    expect(field("usage")).to_have_attribute("value", "20000")
    expect(field("replays")).to_have_count(0)
    expect(field("refusals")).to_have_count(0)

    api.used, api.activity = 25000, dict(ACTIVITY, quota_exceeded=4)
    field("load").click()
    expect(field("alert")).to_contain_text("Limite atingido")
    expect(field("quota-exceeded")).to_have_text("4")
    expect(field("other-refusals")).to_have_text("1")
    api.enabled = False
    field("load").click()
    expect(field("limit")).to_contain_text("ainda não está aberta às empresas")
    expect(field("usage")).to_be_hidden()
    expect(field("activity")).to_be_empty()
    expect(field("create")).to_be_hidden()
    expect(rows.first.get_by_text("Trocar chave")).to_have_count(0)
    with page.expect_event("dialog") as consent:
        rows.first.get_by_text("Revogar acesso").click()
    assert FIRST in consent.value.message and OLD in consent.value.message
    expect(rows).to_have_count(1)
    expect(field("id-1")).to_have_value(api.granted)
    expect(field("status")).to_contain_text("Revogação confirmada")
    assert api.actions[-2:] == ["revoke", "list"]

    api.enabled, api.used, api.activity = True, 19999, ACTIVITY
    field("load").click()
    expect(field("usage")).to_be_visible()
    expect(field("alert")).to_be_hidden()
    expect(field("replays")).to_have_text("1.234")
    field("key").fill(ENCODED)
    field("days").fill("5")
    field("scope-cash-read").check()
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(field("key")).to_have_value("")
    expect(field("days")).to_have_value("")
    expect(field("scope-cash-read")).not_to_be_checked()
    expect(rows).to_have_count(0)
    expect(field("usage")).to_have_attribute("value", "0")
    expect(field("activity")).to_be_empty()
    expect(field("ending")).to_be_empty()
    expect(field("status")).to_have_text("")
    assert not errors and not api.sent
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--chrome", action="store_true")
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel="chrome" if args.chrome else None, args=[
                "--disable-background-networking", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
            for scenario in (exercise, branches, same_name):
                scenario(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: owner-only Fiscal clients, activity, consent, quota alerts, manual rotation, replay, expired billing, company change and establishments of a grant")


if __name__ == "__main__":
    main()
