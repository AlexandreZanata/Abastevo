#!/usr/bin/env python3
"""Local-only Chromium check of the import of past fuelings: preview, refused lines, confirmation, a lost answer and the undo of a batch, with synthetic data."""
import argparse
import csv
import hashlib
import io
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, Dist, error, session, uid
from tripreviews import BASE, Reviews, viewport_checks
from panels import offered

STAMP, UNDONE = "2026-12-12T12:00:00Z", "2026-12-12T13:00:00Z"
VEHICLES = {"ABC1D23": ("Caminhão 12", "ABC1D23"), "FR-02": ("Van 7", "FR-02")}
SHEET = "\n".join([
    "Placa;Data;Hora;Combustível;Litros;Valor total;Tanque cheio;Km;Posto;Motorista",
    "ABC1D23;03/11/2025;07:30;Diesel S10;150,5;R$ 903,00;Sim;125.300;Posto Um;Nome Sintético",
    "ABC1D23;10/11/2025;;Diesel S10;140;840,70;Sim;12.590;Posto Um;Nome Sintético",
    "FR-02;11/11/2025;18:05;Gasolina comum;42,125;261,18;Não;;;Nome Sintético",
    "ZZZ9Z99;12/11/2025;;Diesel S10;80;480,00;;;;Nome Sintético",
    "FR-02;13/11/25;;Diesel;abc;1,234;talvez;;;Nome Sintético",
])


class History(Reviews):
    """Keeps batches as the server does. It answers only what the rules allow."""

    def __init__(self, permissions=("import.batch.run",)):
        super().__init__()
        self.permissions = list(permissions)
        self.batches, self.sent, self.lose, self.locked = {}, [], False, False

    def judge(self, lines):
        problems = [dict(line=v["line"], code="VEHICLE_UNKNOWN") for v in lines if v["vehicle"] not in VEHICLES]
        problems += [dict(line=v["line"], code="READING_IN_DOUBT") for v in lines if v.get("reading") == "12590"]
        problems += [dict(line=v["line"], code="ALREADY_IMPORTED") for v in lines if v["vehicle"] in VEHICLES and any(not b["undone"] for b in self.batches.values())]
        bad = {p["line"] for p in problems if p["code"] != "READING_IN_DOUBT"}
        good = [v for v in lines if v["line"] not in bad]
        doubts = {p["line"] for p in problems} - bad
        return good, doubts, sorted((p for p in problems if p["code"] != "READING_IN_DOUBT" or p["line"] not in bad), key=lambda p: p["line"])

    def view(self, batch):
        held = self.batches[batch]
        days = [v["day"] for v in held["lines"]]
        return dict(import_id=batch, source=held["source"], content_sha256=held["sha"], imported_at=STAMP, imported_by="Ana Sintética", lines=len(days), vehicles=len({v["vehicle"] for v in held["lines"]}),
                    doubts=len(held["doubts"]), first_day=min(days), last_day=max(days), quantity_milli=str(sum(int(v["quantity_milli"]) for v in held["lines"])),
                    paid_centavos=str(sum(int(v["paid_centavos"]) for v in held["lines"])), **(dict(undone=held["undone"]) if held["undone"] else {}))

    def answer(self, path, body, csrf):
        if not path.startswith(BASE + "fueling-imports/"):
            return super().answer(path, body, csrf)
        tail, mode = path[len(BASE + "fueling-imports/"):], dict(data_mode="SYNTHETIC")
        if tail == "list":
            return 200, dict(items=[self.view(b) for b in reversed(self.batches)], next_cursor="", **mode)
        if tail in ("preview", "confirm"):
            assert "revision" not in body and "Nome Sint" not in str(body), body
            self.sent.append((tail, body))
            if tail == "preview":
                good, doubts, problems = self.judge(body["lines"])
                return 200, dict(preview=dict(accepted=len(good), refused=len(body["lines"]) - len(good), doubts=len(doubts), problems=problems,
                                              quantity_milli=str(sum(int(v["quantity_milli"]) for v in good)), paid_centavos=str(sum(int(v["paid_centavos"]) for v in good))), preview_token="proof", **mode)
            batch, replayed = body["operation_id"], body["operation_id"] in self.batches
            if not replayed:
                good, doubts, _ = self.judge(body["lines"])
                self.batches[batch] = dict(source=body["source"], sha=body["content_sha256"], lines=good, doubts=doubts, undone=None)
            if self.lose:
                self.lose = False
                return error(503, "UNAVAILABLE")
            return 200, {"import": self.view(batch), "replayed": replayed, **mode}
        batch, command = tail.split("/")
        held = self.batches[batch]
        if command == "read":
            return 200, {"import": self.view(batch), "next_cursor": "", **mode, "lines": [
                dict(line=v["line"], asset_id=uid(400), vehicle=VEHICLES[v["vehicle"]][0], identifier=VEHICLES[v["vehicle"]][1], day=v["day"], product=v["product"], quantity_milli=int(v["quantity_milli"]),
                     paid_centavos=int(v["paid_centavos"]), fill=v["fill"], reading_in_doubt=v["line"] in held["doubts"], **{k: v[k] for k in ("time", "supplier_name", "note") if k in v},
                     **(dict(meter_kind="ODOMETER", reading=int(v["reading"]) * 1000) if "reading" in v else {})) for v in held["lines"]]}
        self.sent.append((command, body))
        if self.locked:
            self.locked = False
            return error(409, "PERIOD_LOCKED")
        held["undone"] = dict(reason=body["reason"], undone_at=UNDONE, undone_by="Ana Sintética")
        return 200, {"import": self.view(batch), "replayed": False, **mode}


def exercise(browser, origin, screenshots):
    api, errors, said = History(), [], []
    shots = lambda name: screenshots / name if screenshots else None
    context, page = session(browser, origin, api, errors, section="history")
    page.on("dialog", lambda dialog: said.append(dialog.message))
    at = lambda name: page.locator("#history-" + name)
    status = at("status")
    expect(page.get_by_role("heading", name="Histórico de abastecimentos")).to_be_visible()
    viewport_checks(page, "history", shots("start"))

    # BUC-EMP-414: cells pasted from a spreadsheet. The preview stores nothing.
    at("text").fill(SHEET)
    at("open").press("Enter")
    expect(at("heading")).to_be_focused()
    expect(status).to_have_text("3 abastecimentos podem ser importados. 2 linhas não entram. Nada foi gravado ainda.")
    command, body = api.sent[-1]
    assert command == "preview" and not api.batches and [v["line"] for v in body["lines"]] == [2, 3, 4, 5], body
    assert body["content_sha256"] == hashlib.sha256(SHEET.encode()).hexdigest(), body
    assert body["lines"][0] == dict(line=2, vehicle="ABC1D23", day="2025-11-03", time="07:30", product="DIESEL_S10", quantity_milli="150500", paid_centavos="90300", fill="FULL", reading="125300", supplier_name="Posto Um"), body
    expect(at("problems-title")).to_have_text("Não entram (2)")
    expect(at("problems-list").locator("li").first).to_contain_text("Não há veículo desta empresa com esta placa")
    for text in ("Linha 6 · FR-02", "Use a data como 31/12/2025", "combustível não reconhecido: “Diesel”", "litros não reconhecidos: “abc”", "sim ou não"):
        expect(at("problems-list").locator("li").last).to_contain_text(text)
    expect(at("doubts-title")).to_have_text("Entram sem usar a leitura do medidor (1)")
    expect(at("ready-list").locator("li")).to_have_count(2)
    expect(at("answers")).to_have_text("Quem importa responde pelo lote. Nenhuma outra pessoa aprova estas linhas.")
    viewport_checks(page, "history", shots("preview"))
    with page.expect_download() as download:
        at("report").click()
    rows = list(csv.reader(io.StringIO(Path(download.value.path()).read_text("utf-8-sig")), delimiter=";"))
    assert [r[:2] for r in rows] == [["Linha", "Situação"], ["3", "Leitura não usada"], ["5", "Não importada"], ["6", "Não importada"]], rows

    # A mapping changed by hand drops the preview until the lines are checked again.
    page.locator("#history-columns summary").press("Enter")
    at("column-supplier").select_option("-1")
    expect(at("save")).to_be_hidden()
    at("column-supplier").select_option(label="Posto")
    at("verify").click()
    # The hidden button keeps the text of the previous preview, so its text alone proves nothing.
    expect(at("save")).to_be_visible()
    expect(at("save")).to_have_text("Importar 3 abastecimentos")

    # The answer is lost after the server stored it. The same request finds it.
    api.lose = True
    at("save").press("Enter")
    expect(at("retry")).to_be_visible()
    assert "Você responde por este lote: ninguém mais aprova estas linhas." in said[-1] and "R$ 2.004,88" in said[-1].replace("\u00a0", " "), said[-1]
    at("retry").click()
    expect(status).to_have_text("3 abastecimentos importados.")
    confirms = [body for command, body in api.sent if command == "confirm"]
    assert len(confirms) == 2 and confirms[0] == confirms[1] and len(api.batches) == 1, confirms
    expect(at("heading")).to_have_text("Lote importado")
    expect(at("problems-title")).to_have_text("Não entraram (2)")
    expect(at("save")).to_be_hidden()
    expect(at("report")).to_be_visible()
    viewport_checks(page, "history", shots("stored"))
    at("other").click()
    expect(at("file")).to_be_focused()

    # BUC-EMP-416: the whole batch goes, once, with a reason.
    at("load").click()
    # The batch is already listed from the import. A press during the request would be ignored.
    expect(at("load")).to_be_enabled()
    expect(at("list").locator("li")).to_have_count(1)
    at("list").get_by_role("button").press("Enter")
    expect(at("detail-heading")).to_be_focused()
    expect(at("lines").locator("li")).to_have_count(3)
    expect(at("lines").locator("li").nth(1)).to_contain_text("em dúvida e não usada")
    expect(at("lines").locator("li").nth(2)).to_contain_text("Sem leitura do medidor")
    viewport_checks(page, "history", shots("batch"))
    api.locked = True
    at("reason").fill("Planilha do ano errado")
    at("undo-save").click()
    expect(status).to_contain_text("mês fechado")
    at("load").click()
    expect(at("load")).to_be_enabled()
    at("list").get_by_role("button").click()
    at("reason").fill("Planilha do ano errado")
    at("reason").press("Enter")
    expect(status).to_have_text("Lote desfeito. As linhas podem ser importadas de novo.")
    assert "vale para o lote inteiro" in said[-1] and api.sent[-1][1]["reason"] == "Planilha do ano errado", said[-1]
    expect(at("undo")).to_be_hidden()
    expect(at("detail-about")).to_contain_text("Desfeito em")
    expect(at("list").locator("li strong").first).to_contain_text("Desfeito · 03/11/2025 a 11/11/2025")
    viewport_checks(page, "history", shots("undone"))
    assert not errors, errors
    context.close()

    # Who does not hold the import for the company has no such panel.
    context, page = session(browser, origin, History(["kpi.dashboard.read"]), errors, section="history")
    assert offered(page, "consumption") and not offered(page, "history")
    assert not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        for name in ("start", "preview", "stored", "batch", "undone"):
            (args.screenshots / name).mkdir(parents=True, exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch()
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: a sheet checked, imported once after a lost answer, its refused lines saved, and the batch undone with a reason")


if __name__ == "__main__":
    main()
