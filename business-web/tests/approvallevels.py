#!/usr/bin/env python3
"""Local-only Chromium check of the approval limits and of a cost that needs two people, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, Dist, session
from tripreviews import BASE, FUEL, Reviews, viewport_checks
from panels import open_section

NOTE = "O frentista confirmou o total"


class Levels(Reviews):
    """The person of this browser approves first. Another one approves later."""

    def __init__(self):
        super().__init__()
        self.permissions = self.permissions + ["org.settings.manage"]
        self.policy, self.saved, self.given = dict(policy_revision=0, default_levels=1, second_from_centavos=0, third_from_centavos=0), [], []

    def answer(self, path, body, csrf):
        if path == BASE + "approvals/policy/read":
            return 200, self.policy
        if path == BASE + "approvals/policy/save":
            assert body["policy_revision"] == self.policy["policy_revision"], body
            self.saved.append((body["second_from_centavos"], body["third_from_centavos"]))
            self.policy = dict(self.policy, policy_revision=self.policy["policy_revision"] + 1, second_from_centavos=self.saved[-1][0],
                               third_from_centavos=self.saved[-1][1], changed_at=AT)
            return 200, dict(policy_revision=self.policy["policy_revision"], replayed=False)
        if path == BASE + f"fuelings/{FUEL}/review/decide" and body["decision"] == "APPROVE" and not self.given:
            self.given.append(dict(recorded_at=AT, reason=body["reason"], warning_notes=body["warning_notes"]))
            return 200, dict(sequence=self.fuel["sequence"], state="IN_REVIEW", approval_step=1, replayed=False)
        status, reply = super().answer(path, body, csrf)
        if path == BASE + f"fuelings/{FUEL}/review/read" and status == 200 and self.policy["second_from_centavos"]:
            pending = self.fuel["state"] in ("SUBMITTED", "IN_REVIEW")
            reply["approvals"] = dict(given=self.given, open_to_you=pending and not self.given, **(dict(required=2) if pending else {}))
        return status, reply


def exercise(browser, origin, screenshots):
    api, errors = Levels(), []
    api.corrected()
    context, page = session(browser, origin, api, errors, section="approvallimits")
    limits, second, third, status = (page.locator("#approvallimits-" + x) for x in ("panel", "second", "third", "status"))
    page.locator("#approvallimits-load").click()
    expect(page.locator("#approvallimits-now")).to_have_text("Por padrão, uma pessoa aprova.")
    expect(second).to_have_value("")
    save = limits.get_by_role("button", name="Salvar alçadas")
    third.fill("800")
    save.click()
    expect(status).to_contain_text("precisa ser maior")
    second.fill("1.000,00")
    save.click()
    expect(status).to_contain_text("Informe os valores")
    assert not api.saved, "a wrong amount was sent"
    second.fill("800,00")
    third.fill("5000")
    save.press("Enter")
    expect(status).to_contain_text("Alçadas salvas")
    expect(page.locator("#approvallimits-now")).to_contain_text("A partir de R$ 800,00, duas. A partir de R$ 5.000,00, três.")
    expect(third).to_have_value("5000,00")
    assert api.saved == [(80000, 500000)], api.saved
    viewport_checks(page, "approvallimits", screenshots)

    open_section(page, "fuels")
    page.locator("#fuels-load").click()
    page.locator("#fuels-list button").click()
    fields, decision, help_text = page.locator("#fuels-fields"), page.locator("#fuels-action"), page.locator("#fuels-approvals-help")
    expect(fields).to_contain_text("Aprovações0 de 2")
    page.locator("#fuels-begin").click()
    expect(help_text).to_contain_text("aprovação de 2 pessoas; ninguém aprovou ainda. Depois da sua, ainda faltará outra pessoa.")
    decision.select_option("APPROVE")
    page.locator("#fuels-note-ARITHMETIC_MISMATCH").fill(NOTE)
    page.locator("#fuels-decision").get_by_role("button").click()
    expect(page.locator("#fuels-status")).to_contain_text("depois da aprovação de outra pessoa")
    expect(fields).to_contain_text("Aprovações1 de 2")
    expect(help_text).to_contain_text("A próxima aprovação é de outra pessoa")
    assert page.locator("#fuels-approve").evaluate("(option) => option.disabled"), "the same person may approve again"
    history = page.locator("#fuels-history > li")
    expect(history.last).to_contain_text("1ª aprovação")
    expect(history.last).to_contain_text(NOTE)
    viewport_checks(page, "fuels", screenshots)
    # Another person closes the review, and the first approval stays in its place.
    values = {key: api.fuel[key] for key in ("quantity", "paid_centavos", "revision", "fill", "receipt_document_id")}
    api.fuel.update(state="APPROVED", sequence=api.fuel["sequence"] + 1)
    api.fuel_history.append(dict(sequence=api.fuel["sequence"], kind="APPROVE", state="APPROVED", reason="", recorded_at=AT.replace("Z", ".5Z") if "." not in AT else AT,
                                 warning_notes=dict(ARITHMETIC_MISMATCH=NOTE), fuel_entered_tank=None, **values))
    page.locator("#fuels-reload").click()
    expect(history.nth(-2)).to_contain_text("1ª aprovação")
    expect(history.last).to_contain_text("Aprovação")
    expect(help_text).to_be_hidden()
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
    print("PASS: approval limits, the first of two approvals and the last one from another person")


if __name__ == "__main__":
    main()
