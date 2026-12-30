"""Exercise the local company Fiscal beta with synthetic replies and no Stripe or tax authority traffic."""
import argparse
import re
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from checkpanel import AT, CSRF, DIST, Dist, error, session, uid
from playwright.sync_api import expect, sync_playwright
from tripreviews import BASE, SECOND, Reviews, viewport_checks

SALE = uid(300)


class Ledger(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["fiscal.ledger.manage", "subs.plan.manage", "fin.payment.record", "exp.expense.review"]
        self.features = ["fiscal"]
        self.sent, self.drafts = [], []
        self.delegated = False
        self.entries = [{"operation_id": SALE, "sku": "OLEO-01", "unit": "L", "kind": "SALE", "original_id": "", "recorded_at": AT,
                             "quantity_delta_milli": -1500, "value_delta_centavos": -975, "revenue_centavos": 1200,
                             "expense_centavos": 0, "cost_centavos": 975, "adjustment_centavos": 0}]
        self.billing = {"state": "DISABLED", "can_write": True, "sales": False, "plan": "", "portal_url": ""}

    def answer(self, path, body, csrf):
        if not path.startswith(BASE + "fiscal/"):
            status, answer = super().answer(path, body, csrf)
            if path == "/v1/org-access/contexts/read" and self.features:
                answer = dict(answer, features=self.features)
            return status, answer
        assert self.features, "The panel asked a server without Fiscal for " + path
        assert csrf == CSRF
        if path in (BASE + "fiscal/cash/read", BASE + "fiscal/cash/history", BASE + "fiscal/cash/terms"):
            assert "fin.payment.record" in self.permissions
            if self.delegated:
                return error(403, "FORBIDDEN")
            # 23:30 in Cuiabá on Dec 31, 00:30 in São Paulo on Jan 1.
            item = {"entry_id": SALE, "kind": "SALE", "sku": "OLEO-01", "recorded_at": "2027-01-01T03:30:00Z", "face_centavos": 1200, "due_centavos": 1200,
                        "paid_centavos": 0, "balance_centavos": 1200, "direction": "IN", "state": "OPEN", "revision": 1, "unmatched": 0}
            if path.endswith("terms"):
                assert body == {"entry_id": SALE}
                return 200, {"item": item, "today": "2027-01-01", "schedule_revision": 0, "installments": []}
            if path.endswith("history"):
                assert body == {"entry_id": SALE}
                return 200, {"item": item, "events": [], "more": False, "next_cursor": ""}
            assert body == {"month": "2026-12"}
            service = dict(item, entry_id=uid(301), kind="SERVICE", sku="", recorded_at="2026-12-19T14:20:00Z",
                           face_centavos=165000, due_centavos=165000, paid_centavos=100000, balance_centavos=65000,
                           state="PARTIAL", revision=2, unmatched=1)
            purchase = dict(item, entry_id=uid(302), kind="PURCHASE", sku="FILTRO-01", recorded_at="2026-12-12T13:40:00Z",
                            face_centavos=45000, due_centavos=45000, paid_centavos=15000, balance_centavos=30000,
                            state="PARTIAL", revision=3, direction="OUT")
            return 200, {"month": "2026-12", "items": [item, service, purchase], "more": False, "next_cursor": "", "receivable_centavos": "66200",
                             "payable_centavos": "30000", "inflow_centavos": "100000", "outflow_centavos": "15000", "net_centavos": "85000", "unmatched": 1}
        if path == BASE + "fiscal/report/read":
            assert body == {"month": "2026-12", "include_expenses": True}
            return 200, {"month": "2026-12", "expense_breakdown": [
                {"category": "RENT", "charges_centavos": "900719925474099312345",
                 "reversed_centavos": "900719925474099312338", "net_centavos": "7"}], "revenue_centavos": "900719925474099312345",
                             "cost_centavos": "900719925474099312343", "expense_centavos": "7",
                             "adjustment_centavos": "-9", "result_centavos": "-14", "entries": 1000000000, "sales": 5, "open_drafts": 42}
        if path == BASE + "fiscal/journal/read":
            assert body == {}
            none = {"preparing": 0, "sent": 0, "review": 0, "matched": 0, "rejected": 0, "abandoned": 0}
            return 200, {"goods": dict(none, sent=1, review=1, matched=1200, waiting_since="2027-01-01T03:30:00Z"), "service": none,
                             "term": {"enabled": True, "plan": "BUSINESS", "term_start": 1798761600, "term_end": 1801440000,
                                      "limit": 1000, "confirmed": 998, "pending": 2}}
        if path == BASE + "fiscal/overview/read":
            if body:
                assert body == {"cursor": "page-two"}
                service = dict(self.entries[-1], operation_id=uid(305), kind="SERVICE", sku="", unit="", quantity_delta_milli=0,
                               value_delta_centavos=0, cost_centavos=0, draft_model="NFSE")
                corrected = dict(service, operation_id=uid(306), corrected=True)
                return 200, {"items": [], "entries": [service, corrected], "billing": self.billing, "drafts": [], "more": False, "next_cursor": ""}
            items = [{"sku": "OLEO-01", "unit": "L", "quantity_milli": 1875, "value_centavos": 985, "revision": 7}]
            return 200, {"items": items, "entries": self.entries, "billing": self.billing, "drafts": self.drafts, "more": True, "next_cursor": "page-two"}
        self.sent.append(body)
        assert body["schema_version"] == 1 and body["operation_id"] not in self.operations
        op = body["operation_id"]
        self.operations.add(op)
        if path == BASE + "fiscal/drafts/create":
            if body["sale_id"] == SALE:
                assert body["model"] == "55"
            else:
                assert body["model"] == "NFSE" and self.entries[0]["operation_id"] == body["sale_id"]
            self.drafts = [{"operation_id": op, "sale_id": body["sale_id"], "model": body["model"], "recorded_at": AT}]
        else:
            assert path == BASE + "fiscal/entries/post"
            if body["kind"] == "COUNT":
                # Claiming an off-page SKU as new must still fail at the server.
                assert body == {"schema_version": 1, "operation_id": op, "kind": "COUNT", "sku": "OLEO-01", "unit": "L",
                                    "quantity_milli": 2000, "amount_centavos": 1500, "expected_revision": 0}
                return error(409, "CONFLICT")
            if body["kind"] == "SERVICE":
                assert body == {"schema_version": 1, "operation_id": op, "kind": "SERVICE", "amount_centavos": 16500}
                self.entries.insert(0, {"operation_id": op, "sku": "", "unit": "", "kind": "SERVICE", "original_id": "", "recorded_at": AT,
                                            "quantity_delta_milli": 0, "value_delta_centavos": 0, "revenue_centavos": 16500,
                                            "expense_centavos": 0, "cost_centavos": 0, "adjustment_centavos": 0})
            elif body["kind"] == "EXPENSE":
                assert body == {"schema_version": 1, "operation_id": op, "kind": "EXPENSE", "amount_centavos": 1015}
                self.entries.insert(0, {"operation_id": op, "sku": "", "unit": "", "kind": "EXPENSE", "original_id": "", "recorded_at": AT,
                                            "quantity_delta_milli": 0, "value_delta_centavos": 0, "revenue_centavos": 0,
                                            "expense_centavos": 1015, "cost_centavos": 0, "adjustment_centavos": 0})
            else:
                assert body == {"schema_version": 1, "operation_id": op, "kind": "RETURN", "original_id": SALE}
                self.entries.insert(0, dict(self.entries[-1], operation_id=op, kind="RETURN", original_id=SALE,
                                            quantity_delta_milli=1500, value_delta_centavos=975, revenue_centavos=-1200, cost_centavos=-975))
                self.drafts.clear()
        return 200, {"operation_id": op, "replayed": False}


def journal_status(page, field):
    """B-BR-FIS-246: counts on request, no identifier, and nothing kept after a new overview."""
    results = field("journal").locator("[role=status]")
    expect(results).to_be_hidden()
    field("journal-load").click()
    expect(field("journal")).to_contain_text("toda a empresa")
    expect(results).to_contain_text("NF-e e NFC-e")
    expect(results).to_contain_text("Enviados, aguardando resposta1")
    expect(results).to_contain_text("Confirmados no ensaio1.200")
    expect(results).to_contain_text("Nenhum documento de teste.")
    expect(results).to_contain_text("1.000 de 1.000 documentos de teste")
    expect(results).to_contain_text(re.compile(r"espera desde 01/01/(?:20)?27|espera desde 31/12/(?:20)?26"))
    assert not re.search(r"[0-9a-f]{8}-[0-9a-f]{4}-", results.inner_text())
    field("load").click()
    expect(results).to_be_hidden()
    field("journal-load").click()
    expect(results).to_be_visible()


def exercise(browser, origin, screenshots):
    errors, api = [], Ledger()
    context, page = session(browser, origin, api, errors, section="fiscal")

    def field(name):
        return page.locator("#fiscal-" + name)

    expect(field("panel")).to_be_visible()
    expect(field("beta")).to_contain_text("Sorriso")
    field("load").press("Enter")
    expect(field("summary")).to_contain_text("Margem bruta de mercadoriasR$ 2,25")
    field("monthly").locator("summary").click()
    field("month").fill("2026-12")
    field("report-load").click()
    expect(field("report-values")).to_contain_text("R$ 9.007.199.254.740.993.123,45")
    expect(field("report-values")).to_contain_text("Resultado gerencial após ajustes-R$ 0,14")
    expect(field("expense-totals").locator("dd")).to_have_text([
        "R$ 9.007.199.254.740.993.123,45", "R$ 9.007.199.254.740.993.123,38", "R$ 0,07"])
    field("next").click()
    expect(field("page-number")).to_have_text("Página 2")
    expect(field("summary")).to_contain_text("Margem bruta de mercadoriasR$ 0,00")
    expect(field("coverage")).to_have_text("Valores apenas desta página")
    expect(field("report-values")).to_contain_text("R$ 9.007.199.254.740.993.123,45")
    expect(field("next")).to_be_hidden()
    field("documents").locator(":scope > summary").click()
    expect(field("prepare")).to_be_hidden()
    expect(field("sale").locator("option")).to_have_count(1)
    field("history").locator("summary").click()
    rows = field("entries").locator("li")
    expect(rows.nth(0)).to_contain_text("Rascunho já preparado · NFS-e")
    expect(rows.nth(0).locator("button")).to_have_count(2)
    expect(rows.nth(1)).to_contain_text("Lançamento já corrigido")
    expect(rows.nth(1)).to_contain_text("Rascunho histórico · NFS-e")
    expect(rows.nth(1)).to_contain_text("SEM VALOR FISCAL")
    expect(rows.nth(1).locator("button")).to_have_count(0)
    field("history").locator("summary").click()
    field("documents").locator(":scope > summary").click()
    field("kind").select_option("COUNT")
    field("sku").fill("oleo-01")
    expect(field("available")).to_contain_text("localize")
    expect(field("initial")).to_be_visible()
    field("unit").select_option("L")
    field("quantity").fill("2")
    field("amount").fill("15,00")
    field("post").click()
    assert not api.sent
    field("initial").check()
    field("sku").fill("novo")
    expect(field("initial")).not_to_be_checked()
    field("initial").check()
    field("kind").select_option("SALE")
    expect(field("initial")).to_be_hidden()
    field("kind").select_option("COUNT")
    expect(field("initial")).not_to_be_checked()
    field("sku").fill("oleo-01")
    field("initial").check()
    with page.expect_event("dialog") as prompt:
        field("post").click()
    assert "revisão 0" in prompt.value.message
    expect(field("status")).to_contain_text("Atualize")
    expect(field("retry")).to_be_hidden()
    expect(field("create")).to_be_hidden()
    field("load").click()
    field("next").click()
    field("previous").click()
    expect(field("page-number")).to_have_text("Página 1")
    expect(field("previous")).to_be_hidden()
    expect(field("payables")).to_be_visible()
    expect(field("expenses")).to_be_visible()
    expect(field("checkout-STARTER")).to_have_count(0)
    field("inventory").locator("summary").click()
    expect(field("items")).to_contain_text("1,875 L")
    expect(field("items")).to_contain_text("revisão 7")
    field("documents").locator(":scope > summary").click()
    journal_status(page, field)
    field("history").locator("summary").click()
    viewport_checks(page, "fiscal", screenshots)
    field("sale").select_option(SALE)
    expect(field("model").locator("option[value=NFSE]")).to_have_count(0)
    field("model").select_option("55")
    field("draft").click()
    expect(field("drafts")).to_contain_text("SEM VALOR FISCAL")
    expect(field("prepare")).to_be_hidden()
    expect(field("report-values")).to_be_hidden()
    field("sku").fill("oleo-01")
    field("kind").select_option("COUNT")
    expect(field("available")).to_contain_text("1,875 L")
    expect(field("available")).to_contain_text("revisão 7")
    expect(field("initial")).to_be_hidden()
    expect(field("unit")).to_have_value("L")
    expect(field("unit")).to_be_disabled()
    field("kind").select_option("EXPENSE")
    expect(field("quantity")).to_be_hidden()
    field("amount").fill("10,15")
    field("post").click()
    expect(field("entries")).to_contain_text("R$ 10,15")
    field("entries").get_by_role("button", name="Devolver venda").click()
    expect(field("entries")).to_contain_text("Devolução de venda")
    expect(field("drafts").locator("li")).to_have_count(0)
    expect(field("summary")).to_contain_text("Margem bruta de mercadoriasR$ 0,00")
    field("kind").select_option("SERVICE")
    expect(field("sku")).to_be_hidden()
    field("amount").fill("165,00")
    field("post").click()
    expect(field("summary")).to_contain_text("Receita de serviçosR$ 165,00")
    expect(field("summary")).to_contain_text("Margem bruta de mercadoriasR$ 0,00")
    field("sale").select_option(api.entries[0]["operation_id"])
    expect(field("model").locator("option")).to_have_count(2)
    field("model").select_option("NFSE")
    field("draft").click()
    expect(field("drafts")).to_contain_text("NFS-e · serviços · SEM VALOR FISCAL")
    api.billing.update(state="UNPAID", sales=True, can_write=False)
    field("load").click()
    expect(field("checkout-STARTER")).to_be_visible()
    expect(field("create")).to_be_hidden()
    viewport_checks(page, "fiscal", None)

    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(field("panel")).to_be_hidden()
    expect(field("entries")).to_have_text("")
    expect(field("month")).to_have_value("")
    expect(field("report-values")).to_have_text("")
    expect(field("checkout-STARTER")).to_have_count(0)
    assert len(api.sent) == 6 and not errors, (api.sent, errors)
    context.close()


def cash_capture(page, directory):
    directory.mkdir(parents=True, exist_ok=True)
    panel = page.locator("#fiscal-cash")
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        top = round(page.locator(".portal-bar").bounding_box()["height"]) + 24
        page.set_viewport_size({"width": width, "height": panel.evaluate("p => p.offsetHeight") + top + 80})
        panel.evaluate("(p, top) => scrollBy(0, p.getBoundingClientRect().top - top)", top)
        box = panel.bounding_box()
        assert box["x"] >= 10 and box["y"] >= top - 2 and box["x"] + box["width"] <= width - 10
        page.screenshot(path=directory / f"empresas-fiscal-caixa-{width}.png", clip={
            "x": box["x"] - 10, "y": box["y"] - 10, "width": box["width"] + 20, "height": box["height"] + 20})


def cash_roles(browser, origin, captures):
    # Catalog v11 grants the whole ledger to ADMIN and FINANCE. Only
    # FINANCE holds the additional payment permission of these two roles.
    for finance, delegated in ((False, False), (True, False), (True, True)):
        errors, api = [], Ledger()
        api.delegated = delegated
        api.permissions = ["fiscal.ledger.manage"] + (["fin.payment.record"] if finance else [])
        context, page = session(browser, origin, api, errors, section="fiscal", timezone_id="America/Sao_Paulo", locale="pt-BR")
        page.locator("#fiscal-load").click()
        expect(page.locator("#fiscal-create")).to_be_visible()
        expect(page.locator("#fiscal-cash")).to_be_visible(visible=finance)
        query = page.locator("#portal-query")
        results = page.locator("#portal-results li").filter(has_text="Fiscal")
        for text in ("contas a receber", "parcelamento", "consultar caixa"):
            query.fill(text)
            if finance:
                expect(results.first).to_contain_text("Recebimentos e pagamentos")
            else:
                expect(results).to_have_count(0)
        query.press("Escape")
        if finance:
            page.locator("#fiscal-cash > summary").click()
            expect(page.locator("#fiscal-cash-access")).to_contain_text("delegação temporária")
            page.locator("#fiscal-cash-month").fill("2026-12")
            page.locator("#fiscal-cash-load").click()
        if delegated:
            expect(page.locator("#fiscal-status")).to_contain_text("Acesso ao caixa recusado")
            expect(page.locator("#fiscal-retry")).to_be_hidden()
            expect(page.locator("#fiscal-cash-month")).to_have_value("")
            query.fill("consultar caixa")
            expect(results).to_have_count(0)
            query.press("Escape")
            page.locator("#fiscal-load").click()
            expect(page.locator("#fiscal-create")).to_be_visible()
            expect(page.locator("#fiscal-cash")).to_be_hidden()
        elif finance:
            expect(page.locator("#fiscal-cash-period")).to_contain_text("12/2026")
            expect(page.locator("#fiscal-cash-zone")).to_contain_text("fuso deste dispositivo")
            expect(page.locator("#fiscal-cash-zone")).to_contain_text("mês da empresa")
            expect(page.locator("#fiscal-cash-items")).to_contain_text(re.compile(r"01/01/(?:20)?27.*00:30"))
            expect(page.locator("#fiscal-cash-flows")).to_contain_text("Fluxo líquidoR$ 850,00")
            viewport_checks(page, "fiscal", None)
            if captures:
                cash_capture(page, captures)
            page.locator("#fiscal-cash-items button").first.click()
            ref = page.locator("#fiscal-cash-reference")
            ref.fill("SYNTHETIC")
            page.locator("#organization-select").select_option(SECOND)
            page.locator("#organization-open").click()
            expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
            expect(ref).to_have_value("")
            expect(page.locator("#fiscal-cash-month")).to_have_value("")
            expect(page.locator("#fiscal-cash-items")).to_have_text("")
            expect(page.locator("#fiscal-cash-facts")).to_have_text("")
        assert not api.sent and not errors
        context.close()


def closed_server(browser, origin):
    """B-BR-FIS-190: without the announced surface there is no tab, no search result and no request."""
    errors, api = [], Ledger()
    api.features = []
    context, page = session(browser, origin, api, errors, section="expensereviews", timezone_id="America/Cuiaba", locale="pt-BR")
    expect(page.locator("#fiscal-panel")).to_be_hidden()
    assert not page.locator("#portal-nav a:visible, nav a:visible").filter(has_text=re.compile("^Fiscal")).count()
    query = page.locator("#portal-query")
    query.fill("nota fiscal")
    expect(page.locator("#portal-results li").filter(has_text=re.compile("^Fiscal"))).to_have_count(0)
    assert not api.sent and not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--cash-screenshots", type=Path)
    parser.add_argument("--chrome", action="store_true", help="Use an installed Chrome instead of Playwright Chromium")
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel="chrome" if args.chrome else None)
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            cash_roles(browser, f"http://127.0.0.1:{server.server_port}", args.cash_screenshots)
            closed_server(browser, f"http://127.0.0.1:{server.server_port}")
            browser.close()
    finally:
        server.shutdown()
    print("PASS: private beta, responsive ledger, initial count conflict, pagination, exact monthly report, draft, expense, return, test billing, cash permissions, access loss and a server without Fiscal")


if __name__ == "__main__":
    main()
