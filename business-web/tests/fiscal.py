#!/usr/bin/env python3
"""Exercise the local company Fiscal beta with synthetic replies and no Stripe or tax authority traffic."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, CSRF, DIST, Dist, error, session, uid
from tripreviews import BASE, SECOND, Reviews, viewport_checks

SALE = uid(300)


class Ledger(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["fiscal.ledger.manage", "subs.plan.manage", "fin.payment.record", "exp.expense.review"]
        self.sent, self.drafts = [], []
        self.entries = [dict(operation_id=SALE, sku="OLEO-01", unit="L", kind="SALE", original_id="", recorded_at=AT,
                             quantity_delta_milli=-1500, value_delta_centavos=-975, revenue_centavos=1200,
                             expense_centavos=0, cost_centavos=975, adjustment_centavos=0)]
        self.billing = dict(state="DISABLED", can_write=True, sales=False, plan="", portal_url="")

    def answer(self, path, body, csrf):
        if not path.startswith(BASE + "fiscal/"):
            return super().answer(path, body, csrf)
        assert csrf == CSRF
        if path == BASE + "fiscal/report/read":
            assert body == {"month": "2026-12"}
            return 200, dict(month="2026-12", revenue_centavos="900719925474099312345",
                             cost_centavos="900719925474099312343", expense_centavos="7",
                             adjustment_centavos="-9", result_centavos="-14", entries=1000000000, sales=5, open_drafts=42)
        if path == BASE + "fiscal/overview/read":
            if body:
                assert body == {"cursor": "page-two"}
                return 200, dict(items=[], entries=[], billing=self.billing, drafts=[], more=False, next_cursor="")
            items = [dict(sku="OLEO-01", unit="L", quantity_milli=1875, value_centavos=985, revision=7)]
            return 200, dict(items=items, entries=self.entries, billing=self.billing, drafts=self.drafts, more=True, next_cursor="page-two")
        self.sent.append(body)
        assert body["schema_version"] == 1 and body["operation_id"] not in self.operations
        op = body["operation_id"]
        self.operations.add(op)
        if path == BASE + "fiscal/drafts/create":
            if body["sale_id"] == SALE:
                assert body["model"] == "55"
            else:
                assert body["model"] == "NFSE" and self.entries[0]["operation_id"] == body["sale_id"]
            self.drafts = [dict(operation_id=op, sale_id=body["sale_id"], model=body["model"], recorded_at=AT)]
        else:
            assert path == BASE + "fiscal/entries/post"
            if body["kind"] == "COUNT":
                # Claiming an off-page SKU as new must still fail at the server.
                assert body == dict(schema_version=1, operation_id=op, kind="COUNT", sku="OLEO-01", unit="L",
                                    quantity_milli=2000, amount_centavos=1500, expected_revision=0)
                return error(409, "CONFLICT")
            if body["kind"] == "SERVICE":
                assert body == dict(schema_version=1, operation_id=op, kind="SERVICE", amount_centavos=16500)
                self.entries.insert(0, dict(operation_id=op, sku="", unit="", kind="SERVICE", original_id="", recorded_at=AT,
                                            quantity_delta_milli=0, value_delta_centavos=0, revenue_centavos=16500,
                                            expense_centavos=0, cost_centavos=0, adjustment_centavos=0))
            elif body["kind"] == "EXPENSE":
                assert body == dict(schema_version=1, operation_id=op, kind="EXPENSE", amount_centavos=1015)
                self.entries.insert(0, dict(operation_id=op, sku="", unit="", kind="EXPENSE", original_id="", recorded_at=AT,
                                            quantity_delta_milli=0, value_delta_centavos=0, revenue_centavos=0,
                                            expense_centavos=1015, cost_centavos=0, adjustment_centavos=0))
            else:
                assert body == dict(schema_version=1, operation_id=op, kind="RETURN", original_id=SALE)
                self.entries.insert(0, dict(self.entries[-1], operation_id=op, kind="RETURN", original_id=SALE,
                                            quantity_delta_milli=1500, value_delta_centavos=975, revenue_centavos=-1200, cost_centavos=-975))
                self.drafts.clear()
        return 200, dict(operation_id=op, replayed=False)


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
    field("next").click()
    expect(field("page-number")).to_have_text("Página 2")
    expect(field("summary")).to_contain_text("Margem bruta de mercadoriasR$ 0,00")
    expect(field("coverage")).to_have_text("Valores apenas desta página")
    expect(field("report-values")).to_contain_text("R$ 9.007.199.254.740.993.123,45")
    expect(field("next")).to_be_hidden()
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
    field("documents").locator("summary").click()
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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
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
            browser.close()
    finally:
        server.shutdown()
    print("PASS: private beta, responsive ledger, initial count conflict, pagination, exact monthly report, draft, expense, return, test billing and access loss")


if __name__ == "__main__":
    main()
