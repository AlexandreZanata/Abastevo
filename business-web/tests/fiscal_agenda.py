"""Check the private Fiscal due calendar and installment editor on synthetic loopback data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from checkpanel import CSRF, DIST, Dist, session, uid
from fiscal import Ledger
from playwright.sync_api import expect, sync_playwright
from tripreviews import BASE, SECOND, viewport_checks

PATH = BASE + "fiscal/cash/"
ENTRY = uid(802)
TODAY = "2027-02-15"


class Calendar(Ledger):
    def __init__(self):
        super().__init__()
        self.permissions = ["fiscal.ledger.manage", "fin.payment.record"]
        self.item = {"entry_id": ENTRY, "kind": "SERVICE", "sku": "", "recorded_at": "2026-12-18T18:00:00Z",
                     "direction": "IN", "face_centavos": 10000, "paid_centavos": 2500, "due_centavos": 10000,
                     "balance_centavos": 7500, "state": "PARTIAL", "revision": 2, "unmatched": 1}
        self.revision = 1
        self.plan = [("2027-02-10", 5000), ("2027-03-10", 5000)]

    def installments(self):
        paid = 2500
        for number, (due, amount) in enumerate(self.plan, 1):
            used = min(amount, paid)
            paid -= used
            yield {"number": number, "due_date": due, "amount_centavos": amount, "paid_centavos": used,
                   "balance_centavos": amount - used, "state": "PAID" if used == amount else "OVERDUE" if due < TODAY else "UPCOMING"}

    def answer(self, path, body, csrf):
        if not path.startswith(PATH):
            return super().answer(path, body, csrf)
        assert csrf == CSRF
        if path == PATH + "agenda":
            assert body == {"period": "2027-02"}
            other = [{"entry_id": uid(803), "direction": "OUT", "kind": "PURCHASE", "sku": "FILTRO-01", "number": 2,
                      "due_date": TODAY, "state": "TODAY", "balance_centavos": 127000},
                     {"entry_id": uid(804), "direction": "IN", "kind": "SALE", "sku": "OLEO-01", "number": 1,
                      "due_date": "2027-02-19", "state": "UPCOMING", "balance_centavos": 350000}]
            own = [{"entry_id": ENTRY, "direction": "IN", "kind": "SERVICE", "sku": "", "number": line["number"],
                    "due_date": line["due_date"], "balance_centavos": line["balance_centavos"], "state": line["state"]}
                   for line in self.installments() if line["due_date"].startswith("2027-02")]
            return 200, {"period": "2027-02", "today": TODAY, "items": sorted(other + own, key=lambda v: v["due_date"]),
                         "receivable_centavos": str(350000 + sum(v["balance_centavos"] for v in own)), "payable_centavos": "127000",
                         "next_cursor": "", "more": False}
        if path == PATH + "history":
            assert body == {"entry_id": ENTRY}
            event = {"operation_id": uid(805), "kind": "SETTLE", "original_id": "", "amount_centavos": 2500, "method": "PIX",
                     "direction": "IN", "recorded_at": "2027-01-14T13:00:00Z", "matched": False, "reversed": False}
            return 200, {"item": self.item, "events": [event], "more": False, "next_cursor": ""}
        if path == PATH + "terms":
            assert body == {"entry_id": ENTRY}
            return 200, {"item": self.item, "today": TODAY, "schedule_revision": self.revision, "installments": list(self.installments())}
        assert path == PATH + "schedule" and self.revision in (1, 2)
        target = [("2027-01-31", 3334), ("2027-02-28", 3333), ("2027-03-31", 3333)] if self.revision == 1 else []
        assert body == {"entry_id": ENTRY, "schema_version": 1, "operation_id": body["operation_id"], "revision": 2,
                        "schedule_revision": self.revision, "installments": [{"due_date": due, "amount_centavos": n} for due, n in target]}
        self.revision += 1
        self.plan = target
        return 200, {"operation_id": body["operation_id"], "replayed": False}


def capture(page, section, path):
    if not path:
        return
    path.mkdir(parents=True, exist_ok=True)
    panel = page.locator("#fiscal-" + section)
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        top = round(page.locator(".portal-bar").bounding_box()["height"]) + 24
        page.set_viewport_size({"width": width, "height": panel.evaluate("p => p.offsetHeight") + top + 80})
        panel.evaluate("(p, top) => scrollBy(0, p.getBoundingClientRect().top - top)", top)
        box = panel.bounding_box()
        assert box["x"] >= 10 and box["y"] >= top - 2 and box["x"] + box["width"] <= width - 10
        label = "agenda" if section == "cash" else "parcelas"
        page.screenshot(path=path / f"empresas-fiscal-{label}-{width}.png", clip={
            "x": box["x"] - 10, "y": box["y"] - 10, "width": box["width"] + 20, "height": box["height"] + 20})


def exercise(browser, origin, screenshots):
    errors, api = [], Calendar()
    context, page = session(browser, origin, api, errors, section="fiscal", locale="pt-BR", timezone_id="America/Cuiaba")

    def field(key):
        return page.locator("#fiscal-" + key)

    field("load").click()
    page.locator("#fiscal-cash > summary").click()
    field("cash-view").select_option("MONTH")
    field("cash-month").fill("2027-02")
    field("cash-load").click()
    expect(field("agenda-items")).to_contain_text("Em atraso")
    expect(field("agenda-items")).to_contain_text("Vence hoje")
    expect(field("agenda-items")).to_contain_text("A vencer")
    expect(field("agenda-today")).to_contain_text("15/02/2027")
    expect(field("agenda-receivable")).to_have_text("R$ 3.525,00")
    expect(field("agenda-payable")).to_have_text("R$ 1.270,00")
    viewport_checks(page, "fiscal", None)
    capture(page, "cash", screenshots)
    field("agenda-items").locator("button").first.click()
    expect(field("terms-lines").locator("li")).to_have_count(2)
    expect(field("terms-lines")).to_contain_text("Saldo R$ 25,00")
    field("terms-edit").click()
    expect(field("cash-payment")).to_be_hidden()
    field("schedule-first").fill("2027-01-31")
    field("schedule-count").fill("3")
    field("schedule-generate").click()
    expect(field("schedule-date-2")).to_have_value("2027-02-28")
    expect(field("schedule-date-3")).to_have_value("2027-03-31")
    expect(field("schedule-amount-1")).to_have_value("33,34")
    field("schedule-date-2").fill("2027-01-31")
    field("schedule-save").click()
    expect(field("schedule-explanation")).to_contain_text("ordem crescente")
    field("schedule-date-2").fill("2027-02-28")
    field("schedule-amount-1").fill("33,35")
    field("schedule-save").click()
    expect(field("schedule-difference")).to_contain_text("Excede em R$ 0,01")
    assert api.revision == 1
    # A generator edit must not silently erase individual manual values
    # or submit the old proposal under the changed assumptions.
    field("schedule-count").fill("4")
    expect(field("schedule-amount-1")).to_have_value("33,35")
    expect(field("schedule-feedback")).to_contain_text("Gere novamente")
    field("schedule-count").fill("3")
    field("schedule-amount-1").fill("33,34")
    expect(field("schedule-difference")).to_contain_text("Total conferido")
    viewport_checks(page, "fiscal", None)
    field("schedule-title").focus()
    capture(page, "terms", screenshots)
    with page.expect_event("dialog") as prompt:
        field("schedule-save").click()
    assert "Revisão da conta 2" in prompt.value.message and "Revisão do plano 1" in prompt.value.message
    expect(field("terms-title")).to_contain_text("revisão 2")
    expect(field("terms-lines")).to_contain_text("Saldo R$ 8,34")
    expect(field("cash-payment")).to_be_visible()
    field("cash-back").click()
    expect(field("agenda-receivable")).to_have_text("R$ 3.533,33")
    field("agenda-items").locator("button").last.click()
    field("terms-remove").click()
    expect(field("terms-title")).to_contain_text("revisão 3")
    expect(field("terms-remove")).to_be_hidden()
    expect(field("terms-lines").locator("li")).to_have_count(0)
    field("terms-edit").click()
    field("schedule-first").fill("2027-12-30")
    field("schedule-generate").click()
    expect(field("schedule-amount-1")).to_have_value("100,00")
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(field("cash-view")).to_have_value("ORIGIN")
    expect(field("cash-month")).to_have_value("")
    expect(field("schedule-first")).to_have_value("")
    expect(field("schedule-amount-1")).to_have_count(0)
    for name in ("terms-title", "terms-lines", "agenda-items", "agenda-receivable", "agenda-payable", "agenda-today"):
        expect(field(name)).to_have_text("")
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
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: due calendar, responsive proposals, validation, replacement, explicit removal and company switch")


if __name__ == "__main__":
    main()
