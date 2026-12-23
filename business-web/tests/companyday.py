#!/usr/bin/env python3
"""Local-only Chromium check of the day of money records (B-BR-EMP-846): the company is in Manaus and the devices are not, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from advances import DRIVER, Ledger
from checkpanel import DIST, Dist, session, uid
from payables import Bills
from tripreviews import BASE, viewport_checks

# BUC-EMP-423: 00:50 of 23/12 in Brasília, 23:50 of 22/12 in Manaus. Twenty minutes
# later both are in 23/12, before the panel closes an idle session.
NIGHT, MIDNIGHT = "2026-12-23T03:50:00Z", "2026-12-23T04:10:00Z"
COST = uid(340)


class Zoned:
    """Names the zone of the company, as the server does, and refuses a day when asked to."""
    zone, refusal = "America/Manaus", None

    def answer(self, path, body, csrf):
        if self.refusal and path.endswith(("/give", "/return", "/pay")):
            field, reason = self.refusal
            return 422, dict(error=dict(code="VALIDATION_FAILED", details=[dict(field=field, code=reason)]))
        status, answer = super().answer(path, body, csrf)
        if path == "/v1/org-access/contexts/read" and self.zone:
            answer = dict(answer, time_zone=self.zone)
        return status, answer


class Advances(Zoned, Ledger):
    pass


class Payables(Zoned, Bills):
    pass


class Reimbursements(Zoned, Ledger):
    """One approved cost that the employee paid."""

    def __init__(self):
        super().__init__(["fin.payment.record"])
        self.payments = []

    def answer(self, path, body, csrf):
        tail = path.removeprefix(BASE + "reimbursements/")
        if tail == path or self.refusal and tail.endswith("/pay"):
            return super().answer(path, body, csrf)
        if tail.endswith("/pay"):
            self.sent.append(("pay", body))
            self.payments.append(dict(entry_id=body["operation_id"], kind="PAYMENT", amount_centavos=body["amount_centavos"], paid_on=body["paid_on"], method=body["method"], note="", recorded_at=NIGHT))
            return 200, dict(entry_id=body["operation_id"], revision=len(self.payments) + 1, replayed=False)
        paid = sum(int(p["amount_centavos"]) for p in self.payments)
        item = dict(expense_id=COST, source="DIRECT", category="TOLL", asset_id=uid(341), reporting_day="2026-12-20", employee_id=DRIVER, employee_name="João da Silva Sintético",
                    state="PARTIALLY_SETTLED" if paid else "OPEN", revision=len(self.payments) + 1, due_centavos="3250", paid_centavos=str(paid), remaining_centavos=str(3250 - paid))
        if tail.endswith("/read"):
            return 200, dict(item, entries=self.payments)
        return 200, dict(items=[item], open_records=1, open_centavos=item["remaining_centavos"], next_cursor="", data_mode="SYNTHETIC")


def explains(at, field, text):
    """The explanation is under its own field, tied to it, and the field has the focus."""
    error = at(field + "-error")
    expect(error).to_contain_text(text)
    expect(at(field)).to_be_focused()
    expect(at(field)).to_have_attribute("aria-invalid", "true")
    assert at(field).get_attribute("aria-describedby") == error.get_attribute("id")
    above, below = at(field).bounding_box(), error.bounding_box()
    assert 0 <= below["y"] - above["y"] - above["height"] < 24 and abs(below["x"] - above["x"]) < 4, (above, below)


def silent(at, field):
    expect(at(field + "-error")).to_be_hidden()
    assert at(field).get_attribute("aria-invalid") is None


def advances(browser, origin, screenshots, device):
    api, errors = Advances(), []
    context, page = session(browser, origin, api, errors, NIGHT, section="advances", timezone_id=device)
    at = lambda name: page.locator("#advances-" + name)
    at("start").click()
    expect(at("given-day")).to_have_value("2026-12-22")
    at("employee").select_option(DRIVER)
    at("given").fill("500,00")
    at("given-method").select_option("PIX")
    at("purpose").fill("Viagem a Santos")

    at("given-day").fill("2026-12-23")
    at("give-save").click()
    explains(at, "given-day", "Na empresa ainda é dia 22/12/2026. Escolha essa data ou uma anterior.")
    viewport_checks(page, "advances", screenshots / "late" if screenshots else None)
    at("given-day").fill("1999-12-31")
    silent(at, "given-day")
    at("give-save").click()
    explains(at, "given-day", "Confira o ano")
    at("given-day").fill("")
    at("give-save").click()
    explains(at, "given-day", "Informe a data")
    assert not api.sent, "a wrong day was sent"

    # The clock of the device is wrong: only the server knows, and nothing typed is lost.
    api.refusal = ("given_on", "AFTER_TODAY")
    at("given-day").fill("2026-12-22")
    at("give-save").click()
    explains(at, "given-day", "Na empresa ainda não é dia 22/12/2026. Escolha uma data anterior e confira a data e a hora deste aparelho.")
    expect(at("status")).to_contain_text("Nada foi registrado")
    assert [at(name).input_value() for name in ("employee", "given", "given-method", "purpose")] == [DRIVER, "500,00", "PIX", "Viagem a Santos"]
    viewport_checks(page, "advances", screenshots / "refused" if screenshots else None)
    api.refusal = None
    at("give-save").click()
    expect(at("status")).to_have_text("Adiantamento registrado.")
    assert [body["given_on"] for _, body in api.sent] == ["2026-12-22"], api.sent
    silent(at, "given-day")

    # The money that comes back is not older than the money that was given.
    expect(at("returned-day")).to_have_value("2026-12-22")
    at("returned-method").select_option("CASH")
    at("returned-day").fill("2026-12-21")
    at("return-save").click()
    explains(at, "returned-day", "O dinheiro foi entregue em 22/12/2026. A devolução não pode ter data anterior.")
    # Midnight passes in Manaus while the form is open.
    page.clock.set_fixed_time(MIDNIGHT)
    at("returned").focus()
    at("returned-day").fill("2026-12-23")
    at("return-save").click()
    expect(at("status")).to_have_text("Devolução registrada.")
    assert api.sent[-1][1]["returned_on"] == "2026-12-23", api.sent[-1]
    assert not errors, errors
    context.close()


def payment(browser, origin, api, panel, first, early, screenshots):
    errors = []
    context, page = session(browser, origin, api, errors, NIGHT, section=panel, timezone_id="America/Sao_Paulo")
    at = lambda name: page.locator(f"#{panel}-{name}")
    at("load").click()
    at("list").get_by_role("button").first.click()
    expect(at("heading")).to_be_focused()
    at("amount").fill("10,00")
    at("method").select_option("PIX")
    save = at("pay").locator("button[type=submit]")
    for day, text in (("2026-12-23", "ainda é dia 22/12/2026"), (first, early)):
        at("day").fill(day)
        save.click()
        explains(at, "day", text)
    viewport_checks(page, panel, screenshots / panel if screenshots else None)
    assert not api.sent, "a wrong day was sent"
    api.refusal = ("paid_on", "AFTER_TODAY")
    at("day").fill("2026-12-22")
    save.click()
    explains(at, "day", "Na empresa ainda não é dia 22/12/2026")
    expect(at("amount")).to_have_value("10,00")
    api.refusal = None
    save.click()
    expect(at("status")).to_have_text("Pagamento registrado.")
    assert api.sent[-1][1]["paid_on"] == "2026-12-22", api.sent[-1]
    silent(at, "day")
    assert not errors, errors
    context.close()


def older_server(browser, origin):
    """Without the zone the panel offers the day of the device, as before."""
    api, errors = Advances(), []
    api.zone = None
    context, page = session(browser, origin, api, errors, NIGHT, section="advances", timezone_id="America/Sao_Paulo")
    page.locator("#advances-start").click()
    expect(page.locator("#advances-given-day")).to_have_value("2026-12-23")
    assert not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    shots = parser.parse_args().screenshots
    for name in ("late", "refused", "payables", "reimbursements") if shots else ():
        (shots / name).mkdir(parents=True, exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    origin = f"http://127.0.0.1:{server.server_port}"
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch()
            for device in ("America/Sao_Paulo", "UTC", "America/Rio_Branco"):
                advances(browser, origin, shots if device == "America/Sao_Paulo" else None, device)
            payment(browser, origin, Payables(), "payables", "2026-11-19", "A despesa mais antiga desta conta é de 20/11/2026", shots)
            payment(browser, origin, Reimbursements(), "reimbursements", "2026-12-19", "A despesa é de 20/12/2026", shots)
            older_server(browser, origin)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: the day of the company is offered and explained in three device zones, past midnight, after a refusal and with an older server")


if __name__ == "__main__":
    main()
